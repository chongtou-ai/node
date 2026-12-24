package xray

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/http2"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet/reality"

	"github.com/cedar2025/xboard-node/internal/config"
	"github.com/cedar2025/xboard-node/internal/kernel"
	"github.com/cedar2025/xboard-node/internal/model"
	"github.com/cedar2025/xboard-node/internal/panel"
)

func TestXHTTPRealityDownlinkEcho(t *testing.T) {
	const (
		userID  = "11111111-1111-4111-8111-111111111111"
		session = "33333333-3333-4333-8333-333333333333"
		shortID = "0123456789abcdef"
	)
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privText := base64.RawURLEncoding.EncodeToString(priv.Bytes())
	shortRaw, err := hex.DecodeString(shortID)
	if err != nil {
		t.Fatal(err)
	}

	echo := newEcho(t)
	dest := realityDest(t)
	xhttpPort := freePort(t, "tcp")
	downPort := freePort(t, "tcp")
	spec := testNodeSpec(&panel.NodeConfig{
		Protocol:   "vless",
		ListenIP:   "127.0.0.1",
		ServerPort: xhttpPort,
		Network:    "xhttp",
		NetworkSettings: map[string]any{
			"path": "/",
			"mode": "packet-up",
			"extra": map[string]any{
				"realityDownlink": map[string]any{
					"listen_ip":   "127.0.0.1",
					"port":        downPort,
					"private_key": privText,
					"short_id":    shortID,
					"server_name": "www.cloudflare.com",
					"dest":        dest,
				},
				"xPaddingBytes": "100-1000",
			},
		},
	})
	if spec.XHTTPRealityDownlink == nil || !spec.XHTTPRealityDownlink.Enabled {
		t.Fatal("panel extra.realityDownlink was not recognized")
	}
	rawCfg := buildConfig(config.KernelConfig{Type: "xray", LogLevel: "warning"}, spec, nil, kernel.TLSCert{})
	encoded, err := json.Marshal(rawCfg)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded, []byte(privText)) {
		t.Fatal("reality private key was copied into the xray config")
	}

	core := New(config.KernelConfig{
		Type:     "xray",
		LogLevel: "warning",
		CustomRoute: []map[string]any{{
			"type":        "field",
			"ip":          []any{"127.0.0.1/32"},
			"outboundTag": "direct",
		}},
	})
	err = core.Start(spec, []model.UserSpec{{ID: 1, UUID: userID}}, kernel.TLSCert{})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(core.Stop)

	body, err := vlessTCP(userID, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	padding := strings.Repeat("X", 200)
	uplinkURL := fmt.Sprintf("http://127.0.0.1:%d/%s/0?x_padding=%s", xhttpPort, session, padding)
	req, err := http.NewRequest(http.MethodPost, uplinkURL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	respBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("uplink POST status %d body %q", resp.StatusCode, respBody)
	}

	down, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", downPort))
	if err != nil {
		t.Fatal(err)
	}
	defer down.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	secured, err := reality.UClient(down, &reality.Config{
		PublicKey:   priv.PublicKey().Bytes(),
		ShortId:     shortRaw,
		ServerName:  "www.cloudflare.com",
		Fingerprint: "chrome",
	}, ctx, xnet.TCPDestination(xnet.ParseAddress("www.cloudflare.com"), 443))
	if err != nil {
		t.Fatalf("reality: %v", err)
	}
	defer secured.Close()
	_ = down.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := fmt.Fprintf(secured, "GET /%s HTTP/1.1\r\nHost: www.cloudflare.com\r\n\r\n", session); err != nil {
		t.Fatal(err)
	}
	downResp, err := http.ReadResponse(bufio.NewReader(secured), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer downResp.Body.Close()
	buf := make([]byte, 64)
	n, err := downResp.Body.Read(buf)
	if err != nil && n == 0 {
		t.Fatal(err)
	}
	if !bytes.Contains(buf[:n], []byte("pong")) {
		t.Fatalf("downlink = %q status %d", buf[:n], downResp.StatusCode)
	}

	// Xray Reality downloads use HTTP/2. After Reality unwraps TLS the
	// downlink server sees that preface as h2c.
	sessionH2 := "44444444-4444-4444-8444-444444444444"
	uplinkH2 := fmt.Sprintf("http://127.0.0.1:%d/%s/0?x_padding=%s", xhttpPort, sessionH2, padding)
	reqH2, err := http.NewRequest(http.MethodPost, uplinkH2, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	respH2, err := http.DefaultClient.Do(reqH2)
	if err != nil {
		t.Fatal(err)
	}
	respH2Body, _ := io.ReadAll(respH2.Body)
	_ = respH2.Body.Close()
	if respH2.StatusCode != http.StatusOK {
		t.Fatalf("h2 uplink POST status %d body %q", respH2.StatusCode, respH2Body)
	}

	downH2, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", downPort))
	if err != nil {
		t.Fatal(err)
	}
	defer downH2.Close()
	ctxH2, cancelH2 := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancelH2()
	securedH2, err := reality.UClient(downH2, &reality.Config{
		PublicKey:   priv.PublicKey().Bytes(),
		ShortId:     shortRaw,
		ServerName:  "www.cloudflare.com",
		Fingerprint: "chrome",
	}, ctxH2, xnet.TCPDestination(xnet.ParseAddress("www.cloudflare.com"), 443))
	if err != nil {
		t.Fatalf("reality h2: %v", err)
	}
	defer securedH2.Close()
	_ = downH2.SetDeadline(time.Now().Add(20 * time.Second))

	var dialed bool
	h2Client := &http.Client{Transport: &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(context.Context, string, string, *tls.Config) (net.Conn, error) {
			if dialed {
				return nil, fmt.Errorf("unexpected second dial")
			}
			dialed = true
			return securedH2, nil
		},
	}}
	h2Resp, err := h2Client.Get("http://www.cloudflare.com/" + sessionH2)
	if err != nil {
		t.Fatalf("h2 downlink GET: %v", err)
	}
	defer h2Resp.Body.Close()
	if h2Resp.ProtoMajor != 2 {
		t.Fatalf("downlink proto = %s", h2Resp.Proto)
	}
	n, err = h2Resp.Body.Read(buf)
	if err != nil && n == 0 {
		t.Fatal(err)
	}
	if !bytes.Contains(buf[:n], []byte("pong")) {
		t.Fatalf("h2 downlink = %q status %d", buf[:n], h2Resp.StatusCode)
	}
}

func realityDest(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"www.cloudflare.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{der},
			PrivateKey:  key,
		}},
		MinVersion: tls.VersionTLS13,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetReadDeadline(time.Now().Add(30 * time.Second))
				_, _ = io.Copy(io.Discard, c)
			}(c)
		}
	}()
	return ln.Addr().String()
}
