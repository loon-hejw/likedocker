package netutil

import "strings"

// ProxyEnv gives the isolation driver exclusive control of proxy routing in an egress sandbox.
func ProxyEnv(env []string, address string) []string {
	if address == "" {
		return env
	}
	out := make([]string, 0, len(env)+6)
	for _, pair := range env {
		key, _, _ := strings.Cut(pair, "=")
		switch strings.ToLower(key) {
		case "http_proxy", "https_proxy", "all_proxy", "no_proxy":
			continue
		}
		out = append(out, pair)
	}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		out = append(out, key+"="+address)
	}
	return out
}
