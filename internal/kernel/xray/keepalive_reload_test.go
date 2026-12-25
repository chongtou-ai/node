package xray

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cedar2025/xboard-node/internal/config"
	"github.com/cedar2025/xboard-node/internal/kernel"
	"github.com/cedar2025/xboard-node/internal/model"
)

func TestReloadClosesOldXHTTPConnections(t *testing.T) {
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

	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	br := bufio.NewReader(conn)

	echoPort := echo.Addr().(*net.TCPAddr).Port
	if err := postOnConn(conn, br, port, users[0].UUID, echoPort, "33333333-3333-4333-8333-333333333333"); err != nil {
		t.Fatalf("post before reload: %v", err)
	}

	users = append(users, model.UserSpec{ID: 2, UUID: "22222222-2222-4222-8222-222222222222"})
	if err := core.Reload(spec, users, kernel.TLSCert{}); err != nil {
		t.Fatalf("reload: %v", err)
	}

	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if err := postOnConn(conn, br, port, users[0].UUID, echoPort, "66666666-6666-4666-8666-666666666666"); err == nil {
		t.Fatal("old connection still accepted a POST after reload")
	}

	fresh, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("fresh dial: %v", err)
	}
	defer fresh.Close()
	_ = fresh.SetDeadline(time.Now().Add(5 * time.Second))
	if err := postOnConn(fresh, bufio.NewReader(fresh), port, users[0].UUID, echoPort, "77777777-7777-4777-8777-777777777777"); err != nil {
		t.Fatalf("fresh post after reload: %v", err)
	}
}

func postOnConn(conn net.Conn, br *bufio.Reader, port int, userID string, echoPort int, session string) error {
	body, err := vlessTCP(userID, echoPort)
	if err != nil {
		return err
	}
	padding := strings.Repeat("X", 200)
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/%s/0?x_padding=%s", port, session, padding), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Connection", "keep-alive")
	if err := req.Write(conn); err != nil {
		return err
	}
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
