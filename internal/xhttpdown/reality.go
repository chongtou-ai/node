package xhttpdown

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	goreality "github.com/xtls/reality"
	"github.com/xtls/xray-core/transport/internet/reality"
	"github.com/xtls/xray-core/transport/internet/splithttp"

	"github.com/cedar2025/xboard-node/internal/model"
	"github.com/cedar2025/xboard-node/internal/nlog"
)

// RealityServer is the Reality listener for an xhttp packet-up downlink.
// The client GETs the xhttp session over Reality. The response body is the
// proxy download. Upload bytes stay on the plaintext xhttp POST.
type RealityServer struct {
	ln     net.Listener
	httpLn net.Listener
	srv    *http.Server
}

// ListenReality binds the Reality downlink described by the node.
func ListenReality(nc *model.NodeSpec) (*RealityServer, error) {
	if nc == nil || nc.XHTTPRealityDownlink == nil || !nc.XHTTPRealityDownlink.Enabled {
		return nil, nil
	}
	dl := nc.XHTTPRealityDownlink
	if err := dl.Validate(); err != nil {
		return nil, err
	}
	priv, err := base64.RawURLEncoding.DecodeString(dl.PrivateKey)
	if err != nil || len(priv) != 32 {
		return nil, fmt.Errorf("xhttp_reality_downlink.private_key must be 32 bytes of raw url base64")
	}
	shortIDs := make([][]byte, len(dl.ShortIDs))
	for i, id := range dl.ShortIDs {
		buf := make([]byte, 8)
		if _, err := decodeHexPrefix(buf, id); err != nil {
			return nil, fmt.Errorf("xhttp_reality_downlink.short_id: %w", err)
		}
		shortIDs[i] = buf
	}
	xcfg := &reality.Config{
		Dest:        dl.Dest,
		Type:        "tcp",
		PrivateKey:  priv,
		ServerNames: append([]string(nil), dl.ServerNames...),
		ShortIds:    shortIDs,
	}
	listenIP := dl.ListenIP
	if listenIP == "" {
		listenIP = "0.0.0.0"
	}
	raw, err := net.Listen("tcp", net.JoinHostPort(listenIP, fmt.Sprintf("%d", dl.Port)))
	if err != nil {
		return nil, fmt.Errorf("xhttp_reality_downlink listen %s:%d: %w", listenIP, dl.Port, err)
	}
	wrapped := goreality.NewListener(raw, xcfg.GetREALITYConfig())
	xhttpCfg := xhttpConfig(nc)
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	srv := &http.Server{
		Handler:           &realityHandler{xhttp: xhttpCfg, host: xhttpHost(nc)},
		ReadHeaderTimeout: 4 * time.Second,
		Protocols:         protocols,
	}
	out := &RealityServer{ln: raw, httpLn: wrapped, srv: srv}
	go func() {
		if err := srv.Serve(wrapped); err != nil && err != http.ErrServerClosed {
			nlog.Core().Error("xhttp reality downlink stopped", "error", err)
		}
	}()
	nlog.Core().Info("xhttp reality downlink listening", "addr", raw.Addr().String(), "dest", dl.Dest)
	return out, nil
}

// Close stops the Reality listener.
func (s *RealityServer) Close() error {
	if s == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := s.srv.Shutdown(ctx)
	if s.httpLn != nil {
		_ = s.httpLn.Close()
	}
	if s.ln != nil {
		_ = s.ln.Close()
	}
	return err
}

type realityHandler struct {
	xhttp *splithttp.Config
	host  string
}

func (h *realityHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	base := h.xhttp.GetNormalizedPath()
	if len(r.URL.Path) < len(base) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if h.host != "" && !strings.EqualFold(r.Host, h.host) && !strings.EqualFold(stripPort(r.Host), h.host) {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	sessionID, _ := h.xhttp.ExtractMetaFromRequest(r, base)
	if sessionID == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Cache-Control", "no-store")
	if !h.xhttp.NoSSEHeader {
		w.Header().Set("Content-Type", "text/event-stream")
	}
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	if flusher != nil {
		flusher.Flush()
	}
	// Stay on the ResponseWriter. Hijacking the Reality conn drops bytes that
	// the HTTP server has not flushed yet, so the client sees a header and then
	// nothing.
	_ = splithttp.ServeDownlink(r.Context(), sessionID, &bodyConn{
		writer:  w,
		flusher: flusher,
		remote:  tcpAddr(r.RemoteAddr),
		local:   tcpAddr(r.Context().Value(http.LocalAddrContextKey)),
	})
}

// bodyConn lets ServeDownlink write the proxy download into the HTTP body.
type bodyConn struct {
	writer  io.Writer
	flusher http.Flusher
	remote  net.Addr
	local   net.Addr
}

func (c *bodyConn) Read([]byte) (int, error) { return 0, io.EOF }
func (c *bodyConn) Write(p []byte) (int, error) {
	n, err := c.writer.Write(p)
	if c.flusher != nil {
		c.flusher.Flush()
	}
	return n, err
}
func (c *bodyConn) Close() error                     { return nil }
func (c *bodyConn) LocalAddr() net.Addr              { return c.local }
func (c *bodyConn) RemoteAddr() net.Addr             { return c.remote }
func (c *bodyConn) SetDeadline(time.Time) error      { return nil }
func (c *bodyConn) SetReadDeadline(time.Time) error  { return nil }
func (c *bodyConn) SetWriteDeadline(time.Time) error { return nil }

func tcpAddr(v any) net.Addr {
	switch a := v.(type) {
	case net.Addr:
		if tcp, ok := a.(*net.TCPAddr); ok {
			return tcp
		}
		if s := a.String(); s != "" {
			if tcp, err := net.ResolveTCPAddr("tcp", s); err == nil {
				return tcp
			}
		}
	}
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
}

func xhttpConfig(nc *model.NodeSpec) *splithttp.Config {
	cfg := &splithttp.Config{Path: "/"}
	if nc == nil || nc.NetworkSettings == nil {
		return cfg
	}
	if p, ok := nc.NetworkSettings["path"].(string); ok && strings.TrimSpace(p) != "" {
		cfg.Path = strings.TrimSpace(p)
	}
	if nc.XHTTPRealityDownlink != nil && nc.XHTTPRealityDownlink.Path != "" && nc.XHTTPRealityDownlink.Path != "/" {
		cfg.Path = nc.XHTTPRealityDownlink.Path
	}
	extra, _ := nc.NetworkSettings["extra"].(map[string]any)
	if extra == nil {
		return cfg
	}
	if s := firstString(extra, "sessionPlacement", "sessionIDPlacement"); s != "" {
		cfg.SessionPlacement = s
	}
	if s := firstString(extra, "sessionKey", "sessionIDKey"); s != "" {
		cfg.SessionKey = s
	}
	if s := firstString(extra, "seqPlacement"); s != "" {
		cfg.SeqPlacement = s
	}
	if s := firstString(extra, "seqKey"); s != "" {
		cfg.SeqKey = s
	}
	if v, ok := extra["noSSEHeader"].(bool); ok {
		cfg.NoSSEHeader = v
	}
	return cfg
}

func xhttpHost(nc *model.NodeSpec) string {
	if nc == nil || nc.NetworkSettings == nil {
		return ""
	}
	host, _ := nc.NetworkSettings["host"].(string)
	return strings.TrimSpace(host)
}

func firstString(m map[string]any, keys ...string) string {
	for _, key := range keys {
		if s, ok := m[key].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func stripPort(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		return h
	}
	return host
}

func decodeHexPrefix(dst []byte, src string) (int, error) {
	if len(src) > len(dst)*2 || len(src)%2 != 0 {
		return 0, fmt.Errorf("invalid hex %q", src)
	}
	n := 0
	for i := 0; i < len(src); i += 2 {
		v, err := hexByte(src[i], src[i+1])
		if err != nil {
			return 0, fmt.Errorf("invalid hex %q", src)
		}
		dst[n] = v
		n++
	}
	return n, nil
}

func hexByte(a, b byte) (byte, error) {
	hi, ok := fromHex(a)
	if !ok {
		return 0, fmt.Errorf("bad")
	}
	lo, ok := fromHex(b)
	if !ok {
		return 0, fmt.Errorf("bad")
	}
	return hi<<4 | lo, nil
}

func fromHex(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}
