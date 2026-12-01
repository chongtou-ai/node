package kernel

import (
	"net"
	"strings"
)

// BindAddressFromListenIP returns a concrete bind/sendThrough address when the
// panel listen_ip is a specific host IP. Wildcard / unspecified listens return
// empty so the kernel keeps its default route selection.
//
// Multi-homed nodes should set listen_ip to the desired public IP; the kernel
// builders then bind egress to the same address (fixed sendThrough works more
// reliably than Xray's "origin" on many VPS setups).
func BindAddressFromListenIP(listenIP string) string {
	ip := strings.TrimSpace(listenIP)
	ip = strings.TrimPrefix(ip, "[")
	ip = strings.TrimSuffix(ip, "]")
	if ip == "" {
		return ""
	}
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.IsUnspecified() {
		return ""
	}
	return parsed.String()
}
