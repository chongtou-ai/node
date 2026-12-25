package xray

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cedar2025/xboard-node/internal/config"
	"github.com/cedar2025/xboard-node/internal/kernel"
	"github.com/cedar2025/xboard-node/internal/model"
)

func TestReloadStopsOldXHTTPListener(t *testing.T) {
	echo := newEcho(t)
	port := freePort(t, "tcp")
	spec := &model.NodeSpec{
		Protocol:   "vless",
		ListenIP:   "127.0.0.1",
		ServerPort: port,
		Network:    "xhttp",
		NetworkSettings: map[string]any{
			"path": "/",
			"mode": "packet-up",
		},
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
	users := []model.UserSpec{{ID: 1, UUID: "11111111-1111-4111-8111-111111111111"}}
	if err := core.Start(spec, users, kernel.TLSCert{}); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(core.Stop)

	if got := listenCount(t, port); got != 1 {
		t.Fatalf("listeners after start = %d, want 1", got)
	}

	// Keep one proxied session open so a delayed close would leave the old
	// listener accepting while the replacement is already bound.
	hold, err := openPacketUp(port, users[0].UUID, echo.Addr().(*net.TCPAddr).Port, "33333333-3333-4333-8333-333333333333")
	if err != nil {
		t.Fatalf("open session: %v", err)
	}
	defer hold.Close()
	if _, _, conns, err := core.GetUserTraffic(t.Context()); err != nil {
		t.Fatal(err)
	} else if conns < 1 {
		t.Fatalf("connCount = %d, want an open session before reload", conns)
	}

	// User-list changes rebuild the kernel hash and force a full restart.
	users = append(users, model.UserSpec{ID: 2, UUID: "22222222-2222-4222-8222-222222222222"})
	if err := core.Reload(spec, users, kernel.TLSCert{}); err != nil {
		t.Fatalf("reload: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for {
		got := listenCount(t, port)
		if got == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("listeners after reload = %d, want 1; old xhttp listener still accepting", got)
		}
		time.Sleep(50 * time.Millisecond)
	}

	next, err := openPacketUp(port, users[0].UUID, echo.Addr().(*net.TCPAddr).Port, "44444444-4444-4444-8444-444444444444")
	if err != nil {
		t.Fatalf("packet-up after reload: %v", err)
	}
	_ = next.Close()
}

func openPacketUp(xhttpPort int, userID string, echoPort int, session string) (io.Closer, error) {
	body, err := vlessTCP(userID, echoPort)
	if err != nil {
		return nil, err
	}
	padding := strings.Repeat("X", 200)
	postURL := fmt.Sprintf("http://127.0.0.1:%d/%s/0?x_padding=%s", xhttpPort, session, padding)
	req, err := http.NewRequest(http.MethodPost, postURL, bytes.NewReader(body))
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

	getURL := fmt.Sprintf("http://127.0.0.1:%d/%s?x_padding=%s", xhttpPort, session, padding)
	down, err := http.Get(getURL)
	if err != nil {
		return nil, err
	}
	if down.StatusCode != http.StatusOK {
		_ = down.Body.Close()
		return nil, fmt.Errorf("downlink GET status %d", down.StatusCode)
	}
	buf := make([]byte, 64)
	n, err := down.Body.Read(buf)
	if err != nil && n == 0 {
		_ = down.Body.Close()
		return nil, err
	}
	if !bytes.Contains(buf[:n], []byte("pong")) {
		_ = down.Body.Close()
		return nil, fmt.Errorf("downlink = %q", buf[:n])
	}
	return down.Body, nil
}

func listenCount(t *testing.T, port int) int {
	t.Helper()
	want := fmt.Sprintf("%04X", port)
	count := 0
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		if sc.Scan() {
			// header
		}
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 4 || fields[3] != "0A" {
				continue
			}
			_, portHex, ok := strings.Cut(fields[1], ":")
			if ok && strings.EqualFold(portHex, want) {
				count++
			}
		}
		_ = f.Close()
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
	}
	return count
}

func TestListenCountParsesHexPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if got := listenCount(t, port); got != 1 {
		t.Fatalf("listenCount = %d, want 1 for port %d", got, port)
	}
}
