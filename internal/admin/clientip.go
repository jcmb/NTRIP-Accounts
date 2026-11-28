package admin

import (
	"net"
	"net/http"
	"strings"
)

// clientIP returns the browser address for audit logging.
// When the admin UI is reverse-proxied (e.g. Caddy → 127.0.0.1:3000),
// RemoteAddr is the proxy; prefer X-Forwarded-For / X-Real-IP / Forwarded.
func clientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	if !isLoopbackHost(remoteHost) {
		return remoteHost
	}
	if ip := firstPublicForwardedIP(r.Header.Values("X-Forwarded-For")); ip != "" {
		return ip
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" && !isLoopbackHost(stripPort(xri)) {
		return stripPort(xri)
	}
	if ip := forwardedForIP(r.Header.Get("Forwarded")); ip != "" {
		return ip
	}
	return remoteHost
}

// firstPublicForwardedIP walks X-Forwarded-For values (may be repeated headers)
// and returns the first non-loopback address.
func firstPublicForwardedIP(values []string) string {
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			ip := stripPort(strings.TrimSpace(part))
			if ip == "" || isLoopbackHost(ip) {
				continue
			}
			return ip
		}
	}
	return ""
}

// forwardedForIP parses RFC 7239 Forwarded: for=...
func forwardedForIP(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	for _, part := range strings.Split(header, ",") {
		for _, field := range strings.Split(part, ";") {
			field = strings.TrimSpace(field)
			if len(field) < 4 || !strings.EqualFold(field[:4], "for=") {
				continue
			}
			val := strings.Trim(field[4:], `"`)
			val = strings.TrimPrefix(val, "[")
			val = strings.TrimSuffix(val, "]")
			ip := stripPort(val)
			if ip != "" && !isLoopbackHost(ip) {
				return ip
			}
		}
	}
	return ""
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
