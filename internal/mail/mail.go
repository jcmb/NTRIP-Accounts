package mail

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	DefaultDomain  = "login.trimbletools.com"
	DefaultFrom    = "NTRIP-Accounts <noreply@login.trimbletools.com>"
	DefaultAPIBase = "https://api.mailgun.net"

	minIntervalGlobal = time.Second
	minIntervalPerAddr = time.Minute
)

// Config holds Mailgun settings. APIKey must come from the environment or a
// gitignored secrets file — never from committed source.
type Config struct {
	APIKey  string
	Domain  string
	From    string
	APIBase string
}

// Sender delivers magic-link email via Mailgun.
type Sender struct {
	cfg    Config
	logger *slog.Logger
	client *http.Client

	mu           sync.Mutex
	lastGlobal   time.Time
	lastPerEmail map[string]time.Time
}

func New(cfg Config, logger *slog.Logger) *Sender {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Domain == "" {
		cfg.Domain = DefaultDomain
	}
	if cfg.From == "" {
		cfg.From = DefaultFrom
	}
	if cfg.APIBase == "" {
		cfg.APIBase = DefaultAPIBase
	}
	return &Sender{
		cfg:          cfg,
		logger:       logger,
		client:       &http.Client{Timeout: 20 * time.Second},
		lastPerEmail: make(map[string]time.Time),
	}
}

// LoadAPIKey reads MAILGUN_API_KEY from the environment, or from secretsPath
// (typically secrets/mailgun_api_key) if the env var is unset.
func LoadAPIKey(secretsPath string) string {
	if key := strings.TrimSpace(os.Getenv("MAILGUN_API_KEY")); key != "" {
		return key
	}
	if secretsPath == "" {
		return ""
	}
	b, err := os.ReadFile(secretsPath)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (s *Sender) Configured() bool {
	return strings.TrimSpace(s.cfg.APIKey) != ""
}

// CheckRateLimit reports whether a magic-link email may be sent now.
func (s *Sender) CheckRateLimit(toEmail string) error {
	return s.checkRateLimit(strings.TrimSpace(strings.ToLower(toEmail)))
}

func (s *Sender) SendMagicLink(toEmail, link string) error {
	toEmail = strings.TrimSpace(strings.ToLower(toEmail))
	if err := s.checkRateLimit(toEmail); err != nil {
		s.logger.Warn("magic login email rate limited", "to", toEmail, "error", err)
		return err
	}

	subject := "Your NTRIP-Accounts login link"
	body := fmt.Sprintf("Click this link to sign in to NTRIP-Accounts:\n\n%s\n\nThis link expires in 15 minutes. If you did not request it, ignore this email.\n", link)

	if !s.Configured() {
		s.recordSend(toEmail)
		s.logger.Warn("magic login link (Mailgun API key not set; link logged only)",
			"to", toEmail,
			"link", link,
			"hint", "set MAILGUN_API_KEY or secrets/mailgun_api_key",
		)
		return nil
	}

	endpoint := strings.TrimRight(s.cfg.APIBase, "/") + "/v3/" + s.cfg.Domain + "/messages"
	form := url.Values{}
	form.Set("from", s.cfg.From)
	form.Set("to", toEmail)
	form.Set("subject", subject)
	form.Set("text", body)

	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth("api", s.cfg.APIKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	s.logger.Info("sending magic login email via Mailgun",
		"to", toEmail,
		"domain", s.cfg.Domain,
		"from", s.cfg.From,
	)
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("mailgun request: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("mailgun HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	s.recordSend(toEmail)
	return nil
}

func (s *Sender) checkRateLimit(toEmail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !s.lastGlobal.IsZero() {
		if wait := minIntervalGlobal - now.Sub(s.lastGlobal); wait > 0 {
			return fmt.Errorf("please wait a moment before requesting another login email")
		}
	}
	if last, ok := s.lastPerEmail[toEmail]; ok {
		if wait := minIntervalPerAddr - now.Sub(last); wait > 0 {
			secs := int(wait.Seconds()) + 1
			return fmt.Errorf("please wait %d seconds before requesting another login email for this address", secs)
		}
	}
	return nil
}

func (s *Sender) recordSend(toEmail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.lastGlobal = now
	s.lastPerEmail[toEmail] = now
	// Drop stale per-address entries to bound map growth.
	cutoff := now.Add(-2 * minIntervalPerAddr)
	for email, t := range s.lastPerEmail {
		if t.Before(cutoff) {
			delete(s.lastPerEmail, email)
		}
	}
}
