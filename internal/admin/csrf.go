package admin

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
)

const (
	csrfCookieName = "ntrip_accounts_csrf"
	csrfFieldName  = "csrf_token"
	csrfMaxAge     = 24 * 60 * 60 // 1 day
)

func (s *Server) ensureCSRFToken(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookieName); err == nil && c.Value != "" {
		return c.Value
	}
	token, err := randomHex(32)
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   csrfMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   s.secureCookies,
	})
	return token
}

func (s *Server) requireCSRF(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		return true
	}
	_ = r.ParseForm()
	formToken := r.FormValue(csrfFieldName)
	c, err := r.Cookie(csrfCookieName)
	if err != nil || c.Value == "" || formToken == "" {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(c.Value), []byte(formToken)) != 1 {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) withCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireCSRF(w, r) {
			return
		}
		next(w, r)
	}
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
