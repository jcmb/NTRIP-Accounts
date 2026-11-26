package mail

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	DefaultDomain  = "login.trimbletools.com"
	DefaultFrom    = "NTRIP-Accounts <noreply@login.trimbletools.com>"
	DefaultAPIBase = "https://api.mailgun.net"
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
		cfg:    cfg,
		logger: logger,
		client: &http.Client{Timeout: 20 * time.Second},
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

func (s *Sender) SendMagicLink(toEmail, link string) error {
	subject := "Your NTRIP-Accounts login link"
	body := fmt.Sprintf("Click this link to sign in to NTRIP-Accounts:\n\n%s\n\nThis link expires in 15 minutes. If you did not request it, ignore this email.\n", link)

	if !s.Configured() {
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
	return nil
}
