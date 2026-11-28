package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gkirk/NTRIP-Accounts/internal/admin"
	"github.com/gkirk/NTRIP-Accounts/internal/config"
	"github.com/gkirk/NTRIP-Accounts/internal/mail"
	"github.com/gkirk/NTRIP-Accounts/internal/server"
	"github.com/gkirk/NTRIP-Accounts/internal/store"
)

var version = "1.7.1"

func main() {
	cfg := config.Default()
	adminAddr := flag.String("admin", cfg.AdminAddr, "Configuration HTTP listen address (port 3000)")
	listenHost := flag.String("listen-host", cfg.ListenHost, "Host interface for per-account NTRIP ports")
	upstreamHost := flag.String("upstream-host", cfg.UpstreamHost, "Upstream caster hostname")
	upstreamPort := flag.Int("upstream-port", cfg.UpstreamPort, "Upstream caster port")
	dbPath := flag.String("db", cfg.DBPath, "SQLite database path")
	publicURL := flag.String("public-url", cfg.PublicURL, "Public base URL for magic login links")
	secureCookies := flag.Bool("secure-cookies", cfg.SecureCookies, "Set Secure flag on admin cookies (required for HTTPS)")
	consoleAdmin := flag.String("console-admin", cfg.ConsoleAdminEmail, "Email allowed to open /console (or CONSOLE_ADMIN_EMAIL)")
	verboseLevel := flag.Int("verbose", 0, "Log verbosity: 0=info, 1=debug, 2=wire")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "NTRIP-Accounts version %s\n\n", version)
		fmt.Fprintf(flag.CommandLine.Output(), "Per-account NTRIP proxy for legacy clients that omit Authorization.\n")
		fmt.Fprintf(flag.CommandLine.Output(), "Admin UI requires email magic-link login (Mailgun domain %s).\n", config.MailgunDomain)
		fmt.Fprintf(flag.CommandLine.Output(), "Configuration UI on port %d; account NTRIP ports auto-assigned %d–%d.\n\n",
			config.ConfigPort, config.FirstAccountPort, config.LastAccountPort)
		fmt.Fprintf(flag.CommandLine.Output(), "Mailgun API key: set MAILGUN_API_KEY or create %s (gitignored).\n\n", config.MailgunSecretsFile)
		fmt.Fprintf(flag.CommandLine.Output(), "Usage of %s:\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()

	cfg.AdminAddr = *adminAddr
	cfg.ListenHost = *listenHost
	cfg.UpstreamHost = *upstreamHost
	cfg.UpstreamPort = *upstreamPort
	cfg.DBPath = *dbPath
	cfg.PublicURL = *publicURL
	cfg.SecureCookies = *secureCookies
	cfg.ConsoleAdminEmail = *consoleAdmin
	if v := strings.TrimSpace(os.Getenv("CONSOLE_ADMIN_EMAIL")); v != "" {
		cfg.ConsoleAdminEmail = v
	}
	cfg.UpstreamBaseURL = fmt.Sprintf("http://%s:%d", cfg.UpstreamHost, cfg.UpstreamPort)
	cfg.VerboseLevel = *verboseLevel
	cfg.UserAgent = config.DefaultUserAgent
	cfg.MailgunAPIKey = mail.LoadAPIKey(config.MailgunSecretsFile)

	logLevel := slog.LevelInfo
	if cfg.VerboseLevel >= 1 {
		logLevel = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel}))

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		logger.Error("open database", "path", cfg.DBPath, "error", err)
		os.Exit(1)
	}
	defer st.Close()

	n, err := st.BootstrapOrphanAccounts(context.Background(), config.BootstrapEmail)
	if err != nil {
		logger.Error("bootstrap orphan accounts", "email", config.BootstrapEmail, "error", err)
		os.Exit(1)
	}
	if n > 0 {
		logger.Info("bootstrap orphan accounts", "email", config.BootstrapEmail, "accounts", n)
	}

	mgr := server.NewManager(cfg, st, logger, version)
	mailer := mail.New(mail.Config{
		APIKey: cfg.MailgunAPIKey,
		Domain: config.MailgunDomain,
		From:   config.MailgunFrom,
	}, logger)
	adminSrv := admin.New(mgr, admin.Options{
		ListenHost:        cfg.ListenHost,
		ServerName:        config.CASHost,
		Upstream:          fmt.Sprintf("ntrip://%s:%d", cfg.UpstreamHost, cfg.UpstreamPort),
		PublicURL:         cfg.PublicURL,
		Version:           version,
		Mailer:            mailer,
		Logger:            logger,
		SecureCookies:     cfg.SecureCookies,
		ConsoleAdminEmail: cfg.ConsoleAdminEmail,
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("starting NTRIP-Accounts",
		"version", version,
		"admin", cfg.AdminAddr,
		"public_url", cfg.PublicURL,
		"listen_host", cfg.ListenHost,
		"upstream", cfg.UpstreamBaseURL,
		"user_agent", cfg.UserAgent,
		"mailgun_domain", config.MailgunDomain,
		"mailgun_configured", mailer.Configured(),
		"bootstrap_email", config.BootstrapEmail,
		"console_admin", cfg.ConsoleAdminEmail,
		"secure_cookies", cfg.SecureCookies,
		"db", cfg.DBPath,
		"verbose", cfg.VerboseLevel,
	)

	httpSrv := &http.Server{
		Addr:    cfg.AdminAddr,
		Handler: adminSrv.Handler(),
	}

	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("admin server error", "error", err)
			stop()
		}
	}()

	go func() {
		if err := mgr.Run(ctx); err != nil && ctx.Err() == nil {
			logger.Error("ntrip manager error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
}
