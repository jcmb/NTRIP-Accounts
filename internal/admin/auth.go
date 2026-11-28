package admin

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gkirk/NTRIP-Accounts/internal/store"
)

type ctxKey int

const (
	ctxEmailKey ctxKey = iota
	sessionCookieName      = "ntrip_accounts_session"
	rememberEmailCookieName = "ntrip_accounts_email"
	rememberEmailMaxAge     = 365 * 24 * 60 * 60 // 1 year
)

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		email, err := s.sessionEmail(r)
		if err != nil || email == "" {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), ctxEmailKey, email)
		next(w, r.WithContext(ctx))
	}
}

func emailFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxEmailKey).(string)
	return v
}

func (s *Server) sessionEmail(r *http.Request) (string, error) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return "", err
	}
	return s.mgr.Store().SessionEmail(r.Context(), c.Value)
}

func (s *Server) setCookie(w http.ResponseWriter, c *http.Cookie) {
	c.Secure = s.secureCookies
	if c.SameSite == 0 {
		c.SameSite = http.SameSiteLaxMode
	}
	http.SetCookie(w, c)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, sessionID string, expires time.Time) {
	s.setCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sessionID,
		Path:     "/",
		Expires:  expires,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	s.setCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) requireAccountMember(w http.ResponseWriter, r *http.Request, accountID int64) (email string, ok bool) {
	email = emailFromContext(r.Context())
	if email == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return "", false
	}
	if s.isConsoleAdmin(email) {
		return email, true
	}
	member, err := s.mgr.Store().IsAccountMember(r.Context(), accountID, email)
	if err != nil || !member {
		http.Error(w, "forbidden", http.StatusForbidden)
		return email, false
	}
	return email, true
}

func (s *Server) isConsoleAdmin(email string) bool {
	normalized, err := store.NormalizeEmail(email)
	if err != nil {
		return false
	}
	admin, err := store.NormalizeEmail(s.consoleAdminEmail)
	if err != nil || admin == "" {
		return false
	}
	return normalized == admin
}

func (s *Server) setRememberEmailCookie(w http.ResponseWriter, email string) {
	s.setCookie(w, &http.Cookie{
		Name:     rememberEmailCookieName,
		Value:    url.QueryEscape(email),
		Path:     "/",
		MaxAge:   rememberEmailMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) rememberedEmail(r *http.Request) string {
	c, err := r.Cookie(rememberEmailCookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	email, err := url.QueryUnescape(c.Value)
	if err != nil {
		return ""
	}
	normalized, err := store.NormalizeEmail(email)
	if err != nil {
		return ""
	}
	return normalized
}

func (s *Server) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	if email, err := s.sessionEmail(r); err == nil && email != "" {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	flash, flashErr := s.takeFlash(w, r)
	_ = loginTmpl.Execute(w, loginData{
		Version:  s.version,
		Flash:    flash,
		FlashErr: flashErr,
		Email:    s.rememberedEmail(r),
		CSRF:     s.ensureCSRFToken(w, r),
	})
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	if !s.requireCSRF(w, r) {
		return
	}
	email, err := store.NormalizeEmail(r.FormValue("email"))
	if err != nil {
		s.redirectFlash(w, r, "/login", err.Error(), true)
		return
	}
	s.setRememberEmailCookie(w, email)
	if err := s.mailer.CheckRateLimit(email); err != nil {
		s.redirectFlash(w, r, "/login", err.Error(), true)
		return
	}
	token, _, err := s.mgr.Store().CreateLoginToken(r.Context(), email)
	if err != nil {
		s.redirectFlash(w, r, "/login", err.Error(), true)
		return
	}
	base := strings.TrimRight(s.publicURL, "/")
	link := base + "/login/verify?token=" + url.QueryEscape(token)
	if err := s.mailer.SendMagicLink(email, link); err != nil {
		s.logger.Warn("magic link email failed", "email", email, "error", err)
		s.redirectFlash(w, r, "/login", "could not send login email: "+err.Error(), true)
		return
	}
	s.audit(r, email, "login_link_sent", email, 0)
	s.redirectFlash(w, r, "/login", "If that address can receive mail, a login link has been sent. Check your inbox.", false)
}

func (s *Server) handleLoginVerify(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	email, err := s.mgr.Store().ConsumeLoginToken(r.Context(), token)
	if err != nil {
		s.redirectFlash(w, r, "/login", err.Error(), true)
		return
	}
	sessionID, expires, err := s.mgr.Store().CreateSession(r.Context(), email)
	if err != nil {
		s.redirectFlash(w, r, "/login", err.Error(), true)
		return
	}
	s.setRememberEmailCookie(w, email)
	s.setSessionCookie(w, sessionID, expires)
	s.logger.Info("user logged in", "email", email)
	s.audit(r, email, "login", "", 0)
	s.redirectFlash(w, r, "/", "Signed in as "+email, false)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	email := ""
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		if e, err := s.mgr.Store().SessionEmail(r.Context(), c.Value); err == nil {
			email = e
		}
		_ = s.mgr.Store().DeleteSession(r.Context(), c.Value)
	}
	s.clearSessionCookie(w)
	if email != "" {
		s.audit(r, email, "logout", "", 0)
	}
	s.redirectFlash(w, r, "/login", "Signed out", false)
}

func (s *Server) audit(r *http.Request, email, action, detail string, accountID int64) {
	remote := ""
	if r != nil {
		remote = r.RemoteAddr
	}
	if err := s.mgr.Store().AppendAudit(r.Context(), email, action, detail, accountID, remote); err != nil {
		s.logger.Warn("audit log failed", "action", action, "error", err)
	}
}
