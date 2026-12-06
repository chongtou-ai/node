package splithttp_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/testing/servers/tcp"
	"github.com/xtls/xray-core/transport/internet"
	. "github.com/xtls/xray-core/transport/internet/splithttp"
	"github.com/xtls/xray-core/transport/internet/stat"
)

func TestSpeedUpEndpoint(t *testing.T) {
	listenPort := tcp.PickPort()
	streamSettings := &internet.MemoryStreamConfig{
		ProtocolName: "splithttp",
		ProtocolSettings: &Config{
			Path:        "/xhttp",
			SpeedUpPath: "/__up",
		},
	}
	listen, err := ListenXH(context.Background(), net.LocalHostIP, listenPort, streamSettings, func(conn stat.Connection) {
		go func() { _ = conn.Close() }()
	})
	common.Must(err)
	defer listen.Close()

	base := "http://" + net.LocalHostIP.String() + ":" + listenPort.String()
	body := strings.Repeat("a", 8192)
	req, err := http.NewRequest(http.MethodPost, base+"/__up?bytes=8192", strings.NewReader(body))
	common.Must(err)
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := http.DefaultClient.Do(req)
	common.Must(err)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if _, err := io.ReadAll(resp.Body); err != nil {
		t.Fatal(err)
	}

	resp2, err := http.Get(base + "/__up?bytes=1024")
	common.Must(err)
	resp2.Body.Close()
	if resp2.StatusCode != 405 {
		t.Fatalf("GET __up status=%d want 405", resp2.StatusCode)
	}
}

func TestSpeedUpCapsAt5GiB(t *testing.T) {
	listenPort := tcp.PickPort()
	streamSettings := &internet.MemoryStreamConfig{
		ProtocolName: "splithttp",
		ProtocolSettings: &Config{
			Path:        "/xhttp",
			SpeedUpPath: "/__up",
		},
	}
	listen, err := ListenXH(context.Background(), net.LocalHostIP, listenPort, streamSettings, func(conn stat.Connection) {
		go func() { _ = conn.Close() }()
	})
	common.Must(err)
	defer listen.Close()

	base := "http://" + net.LocalHostIP.String() + ":" + listenPort.String()
	// Server caps read at 5 GiB even when bytes= is huge; send a small body.
	req, err := http.NewRequest(http.MethodPost, base+"/__up?bytes=999999999999", bytes.NewReader(make([]byte, 64)))
	common.Must(err)
	resp, err := http.DefaultClient.Do(req)
	common.Must(err)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}

func TestSpeedUpDisabled(t *testing.T) {
	listenPort := tcp.PickPort()
	streamSettings := &internet.MemoryStreamConfig{
		ProtocolName: "splithttp",
		ProtocolSettings: &Config{
			Path:        "/xhttp",
			SpeedUpPath: "off",
		},
	}
	listen, err := ListenXH(context.Background(), net.LocalHostIP, listenPort, streamSettings, func(conn stat.Connection) {
		go func() { _ = conn.Close() }()
	})
	common.Must(err)
	defer listen.Close()

	base := "http://" + net.LocalHostIP.String() + ":" + listenPort.String()
	req, err := http.NewRequest(http.MethodPost, base+"/__up?bytes=1024", strings.NewReader("x"))
	common.Must(err)
	resp, err := http.DefaultClient.Do(req)
	common.Must(err)
	defer resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("disabled __up status=%d want 404", resp.StatusCode)
	}
}