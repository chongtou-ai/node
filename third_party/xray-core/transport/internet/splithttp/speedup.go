package splithttp

import (
	"io"
	"net/http"
	"strconv"
	"strings"
)

// Cloudflare-compatible upload endpoint for raw link / camouflage speed tests.
// Example: POST /__up?bytes=104857600
const (
	defaultSpeedUpPath = "/__up"
	defaultSpeedUpSize = int64(1 << 20)   // 1 MiB when bytes= omitted
	maxSpeedUpBytes    = int64(5 << 30) // 5 GiB hard cap
	speedUpReadChunk   = 64 << 10       // 64 KiB discard chunks
)

// tryServeSpeedUp reads and discards up to N bytes from the request body, like
// speed.cloudflare.com/__up. Returns true when the request was handled.
func tryServeSpeedUp(writer http.ResponseWriter, request *http.Request, configuredPath string) bool {
	path := configuredPath
	if path == "" {
		path = defaultSpeedUpPath
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	path = strings.TrimSuffix(path, "/")
	reqPath := strings.TrimSuffix(request.URL.Path, "/")
	if reqPath != path {
		return false
	}

	switch request.Method {
	case http.MethodPost:
	case http.MethodOptions:
		writer.Header().Set("Access-Control-Allow-Origin", "*")
		writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		writer.Header().Set("Access-Control-Allow-Headers", "*")
		writer.WriteHeader(http.StatusNoContent)
		return true
	default:
		writer.WriteHeader(http.StatusMethodNotAllowed)
		return true
	}

	n := defaultSpeedUpSize
	if raw := request.URL.Query().Get("bytes"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			writer.WriteHeader(http.StatusBadRequest)
			return true
		}
		n = parsed
	}
	if n > maxSpeedUpBytes {
		n = maxSpeedUpBytes
	}

	writer.Header().Set("Access-Control-Allow-Origin", "*")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(http.StatusOK)

	if request.Body == nil {
		return true
	}
	defer request.Body.Close()

	buf := make([]byte, speedUpReadChunk)
	left := n
	for left > 0 {
		chunk := int64(len(buf))
		if chunk > left {
			chunk = left
		}
		got, err := request.Body.Read(buf[:chunk])
		if got > 0 {
			left -= int64(got)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return true
		}
	}
	return true
}