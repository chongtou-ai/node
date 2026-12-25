package xray

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet/reality"

	"github.com/cedar2025/xboard-node/internal/config"
	"github.com/cedar2025/xboard-node/internal/kernel"
	"github.com/cedar2025/xboard-node/internal/model"
	"github.com/cedar2025/xboard-node/internal/panel"
)

func TestRealityDownlinkSurvivesReload(t *testing.T) {
	const (
		userID  = "11111111-1111-4111-8111-111111111111"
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
	core := New(config.KernelConfig{
		Type:     "xray",
		LogLevel: "warning",
		CustomRoute: []map[string]any{{
			"type":        "field",
			"ip":          []any{"127.0.0.1/32"},
			"outboundTag": "direct",
		}},
	})
	users := []model.UserSpec{{ID: 1, UUID: userID}}
	if err := core.Start(spec, users, kernel.TLSCert{}); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(core.Stop)

	echoPort := echo.Addr().(*net.TCPAddr).Port
	hold, err := openRealitySession(xhttpPort, downPort, userID, echoPort, "33333333-3333-4333-8333-333333333333", priv.PublicKey().Bytes(), shortRaw)
	if err != nil {
		t.Fatalf("open before reload: %v", err)
	}
	defer func() {
		if hold != nil {
			_ = hold.Close()
		}
	}()

	users = append(users, model.UserSpec{ID: 2, UUID: "22222222-2222-4222-8222-222222222222"})
	if err := core.Reload(spec, users, kernel.TLSCert{}); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := listenCount(t, xhttpPort); got != 1 {
		t.Fatalf("xhttp listeners after reload = %d, want 1", got)
	}
	if got := listenCount(t, downPort); got != 1 {
		t.Fatalf("reality listeners after reload = %d, want 1", got)
	}

	if err := probeRealitySession(xhttpPort, downPort, userID, echoPort, "44444444-4444-4444-8444-444444444444", priv.PublicKey().Bytes(), shortRaw); err != nil {
		t.Fatalf("new session after reload: %v", err)
	}
	if err := probeRealitySession(xhttpPort, downPort, userID, echoPort, "33333333-3333-4333-8333-333333333333", priv.PublicKey().Bytes(), shortRaw); err != nil {
		t.Fatalf("session id reused after reload: %v", err)
	}
}

func probeRealitySession(xhttpPort, downPort int, userID string, echoPort int, session string, pub, shortRaw []byte) error {
	body, err := openRealitySession(xhttpPort, downPort, userID, echoPort, session, pub, shortRaw)
	if err != nil {
		return err
	}
	_ = body.Close()
	return nil
}

func openRealitySession(xhttpPort, downPort int, userID string, echoPort int, session string, pub, shortRaw []byte) (io.Closer, error) {
	payload, err := vlessTCP(userID, echoPort)
	if err != nil {
		return nil, err
	}
	padding := strings.Repeat("X", 200)
	uplinkURL := fmt.Sprintf("http://127.0.0.1:%d/%s/0?x_padding=%s", xhttpPort, session, padding)
	req, err := http.NewRequest(http.MethodPost, uplinkURL, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	respBody, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("uplink POST status %d body %q", resp.StatusCode, respBody)
	}

	down, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", downPort))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	secured, err := reality.UClient(down, &reality.Config{
		PublicKey:   pub,
		ShortId:     shortRaw,
		ServerName:  "www.cloudflare.com",
		Fingerprint: "chrome",
	}, ctx, xnet.TCPDestination(xnet.ParseAddress("www.cloudflare.com"), 443))
	cancel()
	if err != nil {
		_ = down.Close()
		return nil, fmt.Errorf("reality: %w", err)
	}
	_ = down.SetDeadline(time.Now().Add(12 * time.Second))
	if _, err := fmt.Fprintf(secured, "GET /%s HTTP/1.1\r\nHost: www.cloudflare.com\r\n\r\n", session); err != nil {
		_ = secured.Close()
		_ = down.Close()
		return nil, err
	}
	downResp, err := http.ReadResponse(bufio.NewReader(secured), nil)
	if err != nil {
		_ = secured.Close()
		_ = down.Close()
		return nil, err
	}
	buf := make([]byte, 64)
	n, err := downResp.Body.Read(buf)
	if err != nil && n == 0 {
		_ = downResp.Body.Close()
		_ = secured.Close()
		_ = down.Close()
		return nil, fmt.Errorf("read downlink status %d: %w", downResp.StatusCode, err)
	}
	if !bytes.Contains(buf[:n], []byte("pong")) {
		_ = downResp.Body.Close()
		_ = secured.Close()
		_ = down.Close()
		return nil, fmt.Errorf("downlink = %q status %d", buf[:n], downResp.StatusCode)
	}
	return closerFunc(func() error {
		_ = downResp.Body.Close()
		_ = secured.Close()
		return down.Close()
	}), nil
}

type closerFunc func() error

func (f closerFunc) Close() error { return f() }
