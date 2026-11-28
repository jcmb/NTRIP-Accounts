package config

import (
	"fmt"
	"time"
)

const (
	DefaultAdminAddr    = "127.0.0.1:3000"
	DefaultListenHost   = "0.0.0.0"
	DefaultUpstreamHost = "share.ibss.trimble.com"
	DefaultUpstreamPort = 2101
	DefaultUserAgent    = "NTRIP-JCMBsoft-3rd-Party"
	DefaultDBPath       = "data/ntrip-accounts.db"
	DefaultDialTimeout  = 10 * time.Second
	DefaultPublicURL    = "https://3rdparty.trimbletools.com"
	ConfigPort          = 3000 // admin / configuration HTTP port
	FirstAccountPort    = 3001 // first auto-assigned NTRIP account port
	LastAccountPort     = 9999 // firewall allows 3001–9999 only
	CASHost             = "3rdParty.TrimbleTools.com"
	CASOperator         = "JCMBsoft"
	CASCountry          = "NZL"
	CASFallbackHost     = "share.ibss.trimble.com"
	CASFallbackPort     = 2101

	// BootstrapEmail is always granted membership on orphan accounts at startup.
	BootstrapEmail = "Geoffrey_Kirk@Trimble.com"

	// DefaultConsoleAdminEmail is the default --console-admin value.
	DefaultConsoleAdminEmail = "geoffrey_kirk@trimble.com"

	MailgunDomain       = "login.trimbletools.com"
	MailgunFrom         = "NTRIP-Accounts <noreply@login.trimbletools.com>"
	MailgunSecretsFile  = "secrets/mailgun_api_key"
)

// Config holds process-wide settings. NTRIP listen ports are per-account in the database.
type Config struct {
	AdminAddr         string
	ListenHost        string
	UpstreamHost      string
	UpstreamPort      int
	UserAgent         string
	DBPath            string
	UpstreamBaseURL   string
	DialTimeout       time.Duration
	VerboseLevel      int
	PublicURL         string
	MailgunAPIKey     string
	SecureCookies     bool
	ConsoleAdminEmail string
}

func Default() Config {
	c := Config{
		AdminAddr:         DefaultAdminAddr,
		ListenHost:        DefaultListenHost,
		UpstreamHost:      DefaultUpstreamHost,
		UpstreamPort:      DefaultUpstreamPort,
		UserAgent:         DefaultUserAgent,
		DBPath:            DefaultDBPath,
		DialTimeout:       DefaultDialTimeout,
		PublicURL:         DefaultPublicURL,
		SecureCookies:     true,
		ConsoleAdminEmail: DefaultConsoleAdminEmail,
	}
	c.UpstreamBaseURL = fmt.Sprintf("http://%s:%d", c.UpstreamHost, c.UpstreamPort)
	return c
}
