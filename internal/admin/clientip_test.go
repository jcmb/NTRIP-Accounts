package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIPBehindProxy(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:54886"
	req.Header.Set("X-Forwarded-For", "203.0.113.10, 127.0.0.1")
	if got := clientIP(req); got != "203.0.113.10" {
		t.Fatalf("got %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:54886"
	req.Header.Set("X-Forwarded-For", "127.0.0.1, 203.0.113.44")
	if got := clientIP(req); got != "203.0.113.44" {
		t.Fatalf("skip loopback in XFF: got %q", got)
	}
}

func TestClientIPDirect(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "198.51.100.20:44321"
	req.Header.Set("X-Forwarded-For", "spoofed")
	if got := clientIP(req); got != "198.51.100.20" {
		t.Fatalf("got %q want direct remote (do not trust XFF off-loopback)", got)
	}
}

func TestClientIPRealIP(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "[::1]:9999"
	req.Header.Set("X-Real-IP", "198.51.100.7")
	if got := clientIP(req); got != "198.51.100.7" {
		t.Fatalf("got %q", got)
	}
}
