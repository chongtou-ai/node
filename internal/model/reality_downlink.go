package model

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// Reality downlink keys the panel stores inside network_settings.extra.
// They are server secrets and are removed before the map is given to xray.
const (
	realityDownlinkExtraKey    = "realityDownlink"
	realityDownlinkExtraKeyAlt = "xhttpRealityDownlink"
)

// RealityDownlinkFromNetwork reads the panel extra object.
// A missing object is not an error. enabled:false is ignored.
func RealityDownlinkFromNetwork(network map[string]any) *XHTTPRealityDownlink {
	extra, _ := network["extra"].(map[string]any)
	if extra == nil {
		return nil
	}
	raw, _ := extra[realityDownlinkExtraKey].(map[string]any)
	if raw == nil {
		raw, _ = extra[realityDownlinkExtraKeyAlt].(map[string]any)
	}
	if raw == nil {
		return nil
	}
	if v, ok := raw["enabled"]; ok && !boolValue(v) {
		return nil
	}
	dl := &XHTTPRealityDownlink{
		Enabled:     true,
		ListenIP:    stringValue(raw, "listen_ip", "listenIp"),
		Port:        intValue(raw, "port"),
		PrivateKey:  stringValue(raw, "private_key", "privateKey"),
		Dest:        stringValue(raw, "dest", "target"),
		Path:        stringValue(raw, "path"),
		ServerNames: stringList(raw, "server_name", "serverName", "server_names", "serverNames"),
		ShortIDs:    stringList(raw, "short_id", "shortId", "short_ids", "shortIds"),
	}
	if dl.PrivateKey == "" && dl.Port == 0 && len(dl.ServerNames) == 0 {
		return nil
	}
	return dl
}

// OmitRealityDownlinkExtra returns a copy of extra without the server secret.
func OmitRealityDownlinkExtra(extra map[string]any) map[string]any {
	if len(extra) == 0 {
		return nil
	}
	out := make(map[string]any, len(extra))
	for k, v := range extra {
		if k == realityDownlinkExtraKey || k == realityDownlinkExtraKeyAlt {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (d *XHTTPRealityDownlink) normalize() {
	if d == nil {
		return
	}
	d.ListenIP = strings.TrimSpace(d.ListenIP)
	d.PrivateKey = strings.TrimSpace(d.PrivateKey)
	d.Dest = strings.TrimSpace(d.Dest)
	d.Path = strings.TrimSpace(d.Path)
	names := d.ServerNames[:0]
	for _, name := range d.ServerNames {
		name = strings.TrimSpace(name)
		if name != "" {
			names = append(names, name)
		}
	}
	d.ServerNames = names
	ids := d.ShortIDs[:0]
	for _, id := range d.ShortIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			ids = append(ids, id)
		}
	}
	d.ShortIDs = ids
	if d.Dest == "" && len(d.ServerNames) > 0 {
		d.Dest = d.ServerNames[0] + ":443"
	}
	if d.Path == "" {
		d.Path = "/"
	}
}

// Validate checks the Reality downlink fields the listener needs.
func (d *XHTTPRealityDownlink) Validate() error {
	return d.validateShape()
}

func (d *XHTTPRealityDownlink) validateShape() error {
	if d == nil || !d.Enabled {
		return nil
	}
	d.normalize()
	if d.Port <= 0 || d.Port > 65535 {
		return fmt.Errorf("xhttp_reality_downlink.port must be between 1 and 65535")
	}
	if d.PrivateKey == "" {
		return fmt.Errorf("xhttp_reality_downlink.private_key is required")
	}
	key, err := base64.RawURLEncoding.DecodeString(d.PrivateKey)
	if err != nil || len(key) != 32 {
		return fmt.Errorf("xhttp_reality_downlink.private_key must be 32 bytes of raw url base64")
	}
	if len(d.ServerNames) == 0 {
		return fmt.Errorf("xhttp_reality_downlink.server_name is required")
	}
	if len(d.ShortIDs) == 0 {
		return fmt.Errorf("xhttp_reality_downlink.short_id is required")
	}
	for _, id := range d.ShortIDs {
		if _, err := decodeShortID(id); err != nil {
			return fmt.Errorf("xhttp_reality_downlink.short_id: %w", err)
		}
	}
	if !strings.Contains(d.Dest, ":") {
		return fmt.Errorf("xhttp_reality_downlink.dest must be host:port")
	}
	return nil
}

func decodeShortID(id string) ([]byte, error) {
	if len(id) > 16 || len(id)%2 != 0 {
		return nil, fmt.Errorf("invalid hex %q", id)
	}
	buf := make([]byte, 8)
	if _, err := hex.Decode(buf, []byte(id)); err != nil {
		return nil, fmt.Errorf("invalid hex %q", id)
	}
	return buf, nil
}

func stringValue(m map[string]any, keys ...string) string {
	for _, key := range keys {
		switch v := m[key].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func stringList(m map[string]any, keys ...string) []string {
	var out []string
	for _, key := range keys {
		switch v := m[key].(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				out = append(out, strings.TrimSpace(v))
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
				}
			}
		case []string:
			for _, s := range v {
				if strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
				}
			}
		}
	}
	return out
}

func intValue(m map[string]any, keys ...string) int {
	for _, key := range keys {
		switch v := m[key].(type) {
		case int:
			return v
		case int64:
			return int(v)
		case float64:
			return int(v)
		case string:
			n := 0
			for _, c := range strings.TrimSpace(v) {
				if c < '0' || c > '9' {
					n = 0
					break
				}
				n = n*10 + int(c-'0')
			}
			if n > 0 {
				return n
			}
		}
	}
	return 0
}

func boolValue(v any) bool {
	switch n := v.(type) {
	case bool:
		return n
	case string:
		switch strings.ToLower(strings.TrimSpace(n)) {
		case "1", "true", "yes", "on":
			return true
		default:
			return false
		}
	case float64:
		return n != 0
	case int:
		return n != 0
	default:
		return false
	}
}
