package admin

import (
	"net"
	"net/http"
	"strings"
)

// clientIP returns the browser address for audit logging.
// When the admin UI is reverse-proxied (e.g. Caddy → 127.0.0.1:3000),
// RemoteAddr is the proxy; prefer X-Forwarded-For / X-Real-IP in that case.
func clientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	if isLoopbackHost(remoteHost) {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			// Left-most is the original client when proxies append.
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[0]); ip != "" {
				return stripPort(ip)
			}
		}
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			return stripPort(xri)
		}
	}
	return remoteHost
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(host)
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func stripPort(hostport string) string {
	hostport = strings.TrimSpace(hostport)
	if host, _, err := net.SplitHostPort(hostport); err == nil {
		return host
	}
	return hostport
}
