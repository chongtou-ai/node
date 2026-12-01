package model

func OutboundSupportMatrix() map[string]KernelOutboundSupport {
	return map[string]KernelOutboundSupport{
		"xray": {
			Protocols: []string{
				"vmess",
				"vless",
				"trojan",
				"shadowsocks",
				"socks",
				"http",
				"wireguard",
				"freedom",
				"blackhole",
				"dns",
			},
			Features: []string{
				"tag",
				"protocol",
				"settings",
				"proxy_tag",
				"sendThrough",
			},
		},
		"singbox": {
			Protocols: []string{
				"vmess",
				"vless",
				"trojan",
				"shadowsocks",
				"socks",
				"http",
				"wireguard",
				"tuic",
				"hysteria2",
				"anytls",
				"naive",
				"mieru",
				"direct",
				"freedom",
				"block",
			},
			Features: []string{
				"tag",
				"protocol",
				"settings",
				"proxy_tag",
				"sendThrough",
			},
		},
	}
}

type KernelOutboundSupport struct {
	Protocols []string
	Features  []string
}
