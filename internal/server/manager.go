package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"

	"github.com/gkirk/NTRIP-Accounts/internal/config"
	"github.com/gkirk/NTRIP-Accounts/internal/store"
	"github.com/gkirk/NTRIP-Accounts/internal/upstream"
)

// Manager runs one TCP listener per account port and reloads when accounts change.
type Manager struct {
	cfg      config.Config
	store    *store.Store
	upstream *upstream.Client
	logger   *slog.Logger
	version  string

	mu        sync.Mutex
	rootCtx   context.Context
	listeners map[int64]*accountListener // account ID -> listener
}

type accountListener struct {
	account store.Account
	cancel  context.CancelFunc
	ln      net.Listener
}

func NewManager(cfg config.Config, st *store.Store, logger *slog.Logger, version string) *Manager {
	if logger == nil {
		logger = slog.Default()
	}
	up := &upstream.Client{
		BaseURL:     cfg.UpstreamBaseURL,
		UserAgent:   cfg.UserAgent,
		DialTimeout: cfg.DialTimeout,
		Logger:      logger,
		LogWire:     cfg.VerboseLevel >= 2,
	}
	return &Manager{
		cfg:       cfg,
		store:     st,
		upstream:  up,
		logger:    logger,
		version:   version,
		listeners: make(map[int64]*accountListener),
	}
}

func (m *Manager) Upstream() *upstream.Client {
	return m.upstream
}

func (m *Manager) Store() *store.Store {
	return m.store
}

// RefreshMountpointStatus probes IBSS for all monitored streams on the account
// and updates up/down + last-check times.
func (m *Manager) RefreshMountpointStatus(ctx context.Context, accountID int64) error {
	acct, err := m.store.GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	h := NewHandler(m.cfg, m.store, m.upstream, m.logger, acct, m.version)
	h.refreshMountpointCredentials(ctx, acct)
	return nil
}

// Run loads accounts and keeps listeners alive until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) error {
	m.mu.Lock()
	m.rootCtx = ctx
	m.mu.Unlock()

	if err := m.Reload(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	m.stopAll()
	return nil
}

// Reload starts, updates, or stops listeners to match the database.
// Listener lifetimes follow the manager root context from Run, not the caller's context.
func (m *Manager) Reload(ctx context.Context) error {
	accounts, err := m.store.ListAccounts(ctx)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	listenCtx := m.rootCtx
	if listenCtx == nil {
		listenCtx = ctx
	}

	wanted := make(map[int64]store.Account, len(accounts))
	for _, a := range accounts {
		wanted[a.ID] = a
	}

	for id, al := range m.listeners {
		a, ok := wanted[id]
		if !ok {
			m.logger.Info("stopping account listener", "account", al.account.Name, "port", al.account.Port)
			al.cancel()
			_ = al.ln.Close()
			delete(m.listeners, id)
			continue
		}
		if a.Port != al.account.Port || a.Name != al.account.Name {
			m.logger.Info("restarting account listener",
				"account", a.Name,
				"old_port", al.account.Port,
				"new_port", a.Port,
			)
			al.cancel()
			_ = al.ln.Close()
			delete(m.listeners, id)
			if err := m.startLocked(listenCtx, a); err != nil {
				m.logger.Error("failed to restart listener", "account", a.Name, "port", a.Port, "error", err)
			}
		} else {
			al.account = a
		}
	}

	for id, a := range wanted {
		if _, ok := m.listeners[id]; ok {
			continue
		}
		if err := m.startLocked(listenCtx, a); err != nil {
			m.logger.Error("failed to start listener", "account", a.Name, "port", a.Port, "error", err)
			return fmt.Errorf("listen account %s port %d: %w", a.Name, a.Port, err)
		}
	}
	return nil
}

func (m *Manager) startLocked(ctx context.Context, account store.Account) error {
	addr := net.JoinHostPort(m.cfg.ListenHost, fmt.Sprintf("%d", account.Port))
	network, listenAddr := resolveListenAddr(addr)
	ln, err := net.Listen(network, listenAddr)
	if err != nil {
		return err
	}
	lctx, cancel := context.WithCancel(ctx)
	al := &accountListener{account: account, cancel: cancel, ln: ln}
	m.listeners[account.ID] = al

	handler := NewHandler(m.cfg, m.store, m.upstream, m.logger, account, m.version)
	m.logger.Info("ntrip account listening",
		"account", account.Name,
		"port", account.Port,
		"network", network,
		"addr", listenAddr,
	)

	go func() {
		defer ln.Close()
		for {
			conn, err := ln.Accept()
			if err != nil {
				select {
				case <-lctx.Done():
					return
				default:
					m.logger.Warn("accept error", "account", account.Name, "port", account.Port, "error", err)
					continue
				}
			}
			go handler.ServeConn(lctx, conn)
		}
	}()
	return nil
}

func (m *Manager) stopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, al := range m.listeners {
		al.cancel()
		_ = al.ln.Close()
		delete(m.listeners, id)
	}
}

// ListeningPorts returns currently active account ports.
func (m *Manager) ListeningPorts() map[int64]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[int64]int, len(m.listeners))
	for id, al := range m.listeners {
		out[id] = al.account.Port
	}
	return out
}
