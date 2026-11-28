package mail

import (
	"log/slog"
	"testing"
	"time"
)

func TestSendMagicLinkRateLimits(t *testing.T) {
	s := New(Config{}, slog.Default())
	if err := s.SendMagicLink("a@example.com", "http://x/1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SendMagicLink("b@example.com", "http://x/2"); err == nil {
		t.Fatal("expected global 1/sec rate limit")
	}
	s.mu.Lock()
	s.lastGlobal = time.Now().Add(-2 * time.Second)
	s.mu.Unlock()
	if err := s.SendMagicLink("a@example.com", "http://x/3"); err == nil {
		t.Fatal("expected per-address 1/min rate limit")
	}
	s.mu.Lock()
	s.lastGlobal = time.Now().Add(-2 * time.Second)
	s.lastPerEmail["a@example.com"] = time.Now().Add(-2 * time.Minute)
	s.mu.Unlock()
	if err := s.SendMagicLink("a@example.com", "http://x/4"); err != nil {
		t.Fatal(err)
	}
}
