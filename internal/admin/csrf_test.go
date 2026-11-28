package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireCSRF(t *testing.T) {
	s := &Server{secureCookies: false}
	req := httptest.NewRequest(http.MethodPost, "/account/update", nil)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	if s.requireCSRF(w, req) {
		t.Fatal("expected CSRF failure without token")
	}

	token := "abc123"
	req = httptest.NewRequest(http.MethodPost, "/account/update", nil)
	_ = req.ParseForm()
	req.Form.Set("csrf_token", token)
	req.AddCookie(&http.Cookie{Name: csrfCookieName, Value: token})
	w = httptest.NewRecorder()
	if !s.requireCSRF(w, req) {
		t.Fatal("expected CSRF success")
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("missing X-Frame-Options")
	}
	if w.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("missing CSP")
	}
	if w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("missing Referrer-Policy")
	}
}
