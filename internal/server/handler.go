package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/gkirk/NTRIP-Accounts/internal/config"
	ntripproto "github.com/gkirk/NTRIP-Accounts/internal/ntrip"
	"github.com/gkirk/NTRIP-Accounts/internal/store"
	"github.com/gkirk/NTRIP-Accounts/internal/upstream"
)

// Handler serves NTRIP for a single account on that account's TCP port.
type Handler struct {
	cfg      config.Config
	store    *store.Store
	upstream *upstream.Client
	logger   *slog.Logger
	account  store.Account
	version  string
}

func NewHandler(cfg config.Config, st *store.Store, up *upstream.Client, logger *slog.Logger, account store.Account, version string) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{
		cfg:      cfg,
		store:    st,
		upstream: up,
		logger:   logger,
		account:  account,
		version:  version,
	}
}

func (h *Handler) ServeConn(rootCtx context.Context, conn net.Conn) {
	defer conn.Close()
	remote := conn.RemoteAddr().String()
	reader := bufio.NewReaderSize(conn, 32*1024)
	req, err := ntripproto.ReadRequest(reader)
	if err != nil {
		h.logger.Warn("client request parse failed",
			"account", h.account.Name,
			"port", h.account.Port,
			"remote", remote,
			"error", err,
		)
		return
	}

	h.logger.Info("client connected",
		"account", h.account.Name,
		"port", h.account.Port,
		"remote", remote,
		"mountpoint", req.Mountpoint,
		"path", req.Path,
		"has_auth", req.HasAuth,
		"user", req.Username,
		"ntrip_v1", req.IsV1,
	)
	if err := h.store.TouchAccountAccess(rootCtx, h.account.ID, time.Now().UTC()); err != nil {
		h.logger.Debug("touch account access failed", "account_id", h.account.ID, "error", err)
	}

	if req.Method != "GET" {
		h.logConnection(rootCtx, remote, "rejected", req, "method not implemented")
		ntripproto.WriteError(conn, 501, "Not Implemented", req.IsV1)
		return
	}

	if isSourcetablePath(req.Path) {
		h.handleSourcetable(rootCtx, conn, req, remote)
		return
	}

	h.handleStream(rootCtx, conn, reader, req, remote)
}

func (h *Handler) logConnection(ctx context.Context, remote, event string, req ntripproto.Request, detail string) {
	if err := h.store.AppendConnectionLog(ctx, h.account.ID, remote, event, req.Mountpoint, req.Path, req.Username, req.HasAuth, detail); err != nil {
		h.logger.Debug("connection log failed", "account_id", h.account.ID, "error", err)
	}
}

func (h *Handler) handleSourcetable(ctx context.Context, conn net.Conn, req ntripproto.Request, remote string) {
	acct, err := h.store.GetAccount(ctx, h.account.ID)
	if err != nil {
		h.logger.Warn("account load failed", "account_id", h.account.ID, "error", err)
		ntripproto.WriteError(conn, 500, "Account error", req.IsV1)
		return
	}
	h.account = acct

	if acct.SinglePasswordConfigured() {
		switch accountAuthStatus(acct, req) {
		case authWrong:
			h.logger.Info("sourcetable rejected: invalid 3rd-party password",
				"account", acct.Name, "remote", remote, "user", req.Username)
			h.logConnection(ctx, remote, "rejected", req, "invalid username/password")
			ntripproto.WriteError(conn, 401, "invalid username/password", req.IsV1)
			return
		case authNone, authMatch:
			h.serveLocalSourcetable(ctx, conn, acct, req, remote)
			return
		}
	}

	if req.HasAuth {
		// Authenticated sourcetable: pass through to IBSS unchanged (aside from User-Agent).
		cred := upstream.Credentials{Username: req.Username, Password: req.Password}
		body, er, err := h.upstream.FetchRaw(ctx, "/", cred, req.Headers)
		if err != nil {
			h.logger.Warn("upstream sourcetable failed",
				"account", h.account.Name, "remote", remote, "error", err)
			h.logConnection(ctx, remote, "sourcetable", req, "upstream error")
			ntripproto.WriteError(conn, 502, "Upstream sourcetable error", req.IsV1)
			return
		}
		if er != nil {
			h.logConnection(ctx, remote, "sourcetable", req, fmt.Sprintf("upstream HTTP %d", er.Code))
			_, _ = conn.Write(upstream.FormatErrorResponse(er))
			return
		}
		h.logConnection(ctx, remote, "sourcetable", req, "upstream passthrough")
		if err := ntripproto.WriteSourcetableResponse(conn, string(body), req.IsV1); err != nil {
			h.logger.Warn("sourcetable write error", "remote", remote, "error", err)
		}
		return
	}

	// Legacy clients: no Authorization — build sourcetable from the account database.
	h.serveLocalSourcetable(ctx, conn, acct, req, remote)
}

func (h *Handler) serveLocalSourcetable(ctx context.Context, conn net.Conn, acct store.Account, req ntripproto.Request, remote string) {
	h.refreshMountpointCredentials(ctx, acct)

	var mps []store.Mountpoint
	var err error
	// Single 3rd-party password mode always uses Online only filtering.
	onlineOnly := acct.OnlineOnly || acct.SinglePasswordConfigured()
	if onlineOnly {
		mps, err = h.store.ListUpMountpoints(ctx, acct.ID)
		if err == nil {
			filtered := mps[:0]
			for _, m := range mps {
				// Online only needs a saved username; single-password mode also
				// requires a saved password or the stream is omitted from the ST.
				if m.Username == "" {
					continue
				}
				if acct.SinglePasswordConfigured() && m.Password == "" {
					continue
				}
				filtered = append(filtered, m)
			}
			mps = filtered
		}
	} else {
		mps, err = h.store.ListUpMountpoints(ctx, acct.ID)
	}
	if err != nil {
		h.logger.Warn("mountpoint list failed", "account", acct.Name, "error", err)
		ntripproto.WriteError(conn, 500, "Database error", req.IsV1)
		return
	}

	body := buildSourcetable(acct.Port, h.version, mps)
	h.logger.Info("local sourcetable served",
		"account", acct.Name,
		"remote", remote,
		"port", acct.Port,
		"online_only", acct.OnlineOnly,
		"mountpoints", len(mps),
		"bytes", len(body),
	)
	h.logConnection(ctx, remote, "sourcetable", req, fmt.Sprintf("local %d mountpoints", len(mps)))
	if err := ntripproto.WriteSourcetableResponse(conn, body, req.IsV1); err != nil {
		h.logger.Warn("sourcetable write error", "remote", remote, "error", err)
	}
}

type accountAuthKind int

const (
	authNone accountAuthKind = iota
	authMatch
	authWrong
)

func accountAuthStatus(acct store.Account, req ntripproto.Request) accountAuthKind {
	if !req.HasAuth {
		return authNone
	}
	if req.Username == acct.ThirdPartyUsername() && req.Password == acct.Password {
		return authMatch
	}
	return authWrong
}

func (h *Handler) handleStream(ctx context.Context, conn net.Conn, reader *bufio.Reader, req ntripproto.Request, remote string) {
	acct, err := h.store.GetAccount(ctx, h.account.ID)
	if err != nil {
		h.logger.Warn("account load failed", "account_id", h.account.ID, "error", err)
		ntripproto.WriteError(conn, 500, "Account error", req.IsV1)
		return
	}
	h.account = acct

	if acct.SinglePasswordConfigured() {
		switch accountAuthStatus(acct, req) {
		case authWrong:
			h.logger.Info("stream rejected: invalid 3rd-party password",
				"account", acct.Name, "remote", remote, "user", req.Username, "mountpoint", req.Mountpoint)
			h.logConnection(ctx, remote, "rejected", req, "invalid username/password")
			ntripproto.WriteError(conn, 401, "invalid username/password", req.IsV1)
			return
		case authMatch:
			mp, mpErr := h.store.GetMountpointByName(ctx, acct.ID, req.Mountpoint)
			if mpErr == nil && mp.Up && mp.Password != "" {
				cred := upstream.Credentials{Username: mp.Username, Password: mp.Password}
				h.logger.Info("stream injecting mountpoint IBSS credentials",
					"account", acct.Name,
					"remote", remote,
					"mountpoint", mp.Mountpoint,
					"ibss_user", mp.Username,
				)
				h.logConnection(ctx, remote, "stream", req, "inject IBSS credentials")
				h.runUpstreamStream(ctx, conn, reader, req, remote, cred, stripAuthorization(req.Headers))
				return
			}
			h.logger.Info("stream match but passthrough (unknown, down, or no saved creds)",
				"account", acct.Name,
				"remote", remote,
				"mountpoint", req.Mountpoint,
				"known", mpErr == nil,
				"up", mpErr == nil && mp.Up,
				"has_saved_password", mpErr == nil && mp.Password != "",
			)
			h.logConnection(ctx, remote, "stream", req, "passthrough (unknown/down/no saved creds)")
			// Fall through to passthrough with client auth.
			h.runPassthrough(ctx, conn, reader, req, remote)
			return
		}
	}

	// Mountpoint stream: forward to IBSS. Client Authorization passed through when present.
	h.logConnection(ctx, remote, "stream", req, "passthrough")
	h.runPassthrough(ctx, conn, reader, req, remote)
}

func stripAuthorization(headers map[string][]string) map[string][]string {
	if headers == nil {
		return nil
	}
	out := make(map[string][]string, len(headers))
	for k, v := range headers {
		if strings.EqualFold(k, "Authorization") {
			continue
		}
		out[k] = v
	}
	return out
}

// refreshMountpointCredentials probes IBSS in parallel per unique saved credential set.
// Blank sourcetable bodies are success; failures mark those streams down.
// Streams without a saved password are not probed (reported as not monitored in Misc).
func (h *Handler) refreshMountpointCredentials(ctx context.Context, acct store.Account) {
	mps, err := h.store.ListMountpoints(ctx, acct.ID)
	if err != nil {
		h.logger.Warn("mountpoint list for refresh failed", "account", acct.Name, "error", err)
		return
	}

	type credKey struct {
		user string
		pass string
	}
	groups := make(map[credKey][]store.Mountpoint)
	for _, m := range mps {
		if !mountpointMonitored(m) {
			continue
		}
		k := credKey{user: m.Username, pass: m.Password}
		groups[k] = append(groups[k], m)
	}
	if len(groups) == 0 {
		return
	}

	now := time.Now().UTC()
	var wg sync.WaitGroup
	for k, group := range groups {
		k, group := k, group
		wg.Add(1)
		go func() {
			defer wg.Done()
			cred := upstream.Credentials{Username: k.user, Password: k.pass}
			h.logger.Info("stream credential health refresh",
				"account", acct.Name,
				"user", k.user,
				"streams", len(group),
			)
			err := h.upstream.ProbeSourcetable(ctx, cred)
			up := err == nil
			if err != nil {
				h.logger.Warn("stream credential health refresh failed",
					"account", acct.Name,
					"user", k.user,
					"error", err,
				)
			}
			for _, m := range group {
				if dbErr := h.store.SetMountpointStatus(ctx, m.ID, up, now); dbErr != nil {
					h.logger.Warn("failed to update mountpoint status",
						"account", acct.Name,
						"mountpoint", m.Mountpoint,
						"error", dbErr,
					)
				}
			}
		}()
	}
	wg.Wait()
}

func (h *Handler) runPassthrough(ctx context.Context, conn net.Conn, reader *bufio.Reader, req ntripproto.Request, remote string) {
	h.runUpstreamStream(ctx, conn, reader, req, remote, upstream.Credentials{}, req.Headers)
}

func (h *Handler) runUpstreamStream(ctx context.Context, conn net.Conn, reader *bufio.Reader, req ntripproto.Request, remote string, cred upstream.Credentials, headers map[string][]string) {
	path := req.Path
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	h.logger.Info("upstream stream connect",
		"account", h.account.Name,
		"remote", remote,
		"has_auth", req.HasAuth,
		"user", req.Username,
		"inject_user", cred.Username,
		"upstream", h.upstream.BaseURL,
		"upstream_path", path,
	)

	stream, er, err := h.upstream.Connect(ctx, path, cred, headers, nil)
	if err != nil {
		h.logger.Warn("upstream dial failed",
			"account", h.account.Name,
			"remote", remote,
			"upstream", h.upstream.BaseURL,
			"path", path,
			"error", err,
		)
		return
	}
	if er != nil {
		h.logger.Info("upstream error forwarded",
			"account", h.account.Name,
			"remote", remote,
			"upstream", h.upstream.BaseURL,
			"path", path,
			"http_code", er.Code,
		)
		_, _ = conn.Write(upstream.FormatErrorResponse(er))
		return
	}
	defer stream.Close()

	if err := ntripproto.WriteStreamOK(conn, req.IsV1); err != nil {
		return
	}

	var clientW io.Writer = conn
	var chunked *ntripproto.ChunkedWriter
	if !req.IsV1 {
		chunked = ntripproto.NewChunkedWriter(conn)
		clientW = chunked
	}

	done := make(chan error, 2)
	go func() {
		_, err := io.Copy(clientW, stream)
		if chunked != nil {
			_ = chunked.Close()
		}
		done <- err
	}()
	go func() {
		done <- pumpClientGGA(ctx, reader, stream, req.BodyPrefix)
	}()

	select {
	case <-ctx.Done():
	case err := <-done:
		if err != nil && !isClosed(err) {
			h.logger.Debug("upstream stream ended", "error", err)
		}
	}
}

func pumpClientGGA(ctx context.Context, reader *bufio.Reader, stream *upstream.Stream, prefix []byte) error {
	buf := make([]byte, 0, 4096)
	if len(prefix) > 0 {
		buf = append(buf, prefix...)
	}
	tmp := make([]byte, 2048)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		n, err := reader.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				idx := indexNMEALine(buf)
				if idx < 0 {
					break
				}
				line := string(buf[:idx])
				buf = buf[idx+1:]
				line = strings.TrimRight(line, "\r")
				if strings.Contains(line, "GGA") {
					_ = stream.WriteGGA(line)
				}
			}
			if len(buf) > 8192 {
				buf = buf[len(buf)-4096:]
			}
		}
		if err != nil {
			return err
		}
	}
}

func indexNMEALine(buf []byte) int {
	for i, b := range buf {
		if b == '\n' {
			return i
		}
	}
	return -1
}

func isClosed(err error) bool {
	return err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || strings.Contains(err.Error(), "use of closed network connection")
}

// ImportMountpoints fetches STR entries from IBSS and stores them on the account.
// When saveCredentials is true, username/password are kept on each stream for health checks.
func (h *Manager) ImportMountpoints(ctx context.Context, accountID int64, username, password string, saveCredentials bool) (int, error) {
	cred := upstream.Credentials{Username: username, Password: password}
	base := h.upstream.BaseURL
	ua := h.upstream.UserAgent
	h.logger.Info("import mountpoints starting",
		"account_id", accountID,
		"upstream", base,
		"user", username,
		"user_agent", ua,
		"save_credentials", saveCredentials,
	)
	streams, body, er, err := h.upstream.FetchSourcetableStreams(ctx, cred)
	if err != nil {
		h.logger.Warn("import mountpoints dial/fetch failed",
			"account_id", accountID,
			"upstream", base,
			"user", username,
			"password_len", len(password),
			"user_agent", ua,
			"error", err,
		)
		return 0, fmt.Errorf("could not reach upstream caster. See server log for details")
	}
	if er != nil {
		h.logger.Warn("import mountpoints upstream rejected",
			"account_id", accountID,
			"detail", er.Detail(),
			"request_sent", er.RequestExact,
			"request_wire", er.RequestWire,
			"response_body", strings.TrimSpace(string(er.Body)),
		)
		return 0, fmt.Errorf("%s", er.UserMessage())
	}
	mps := mountpointsFromStreams(streams)
	if len(mps) == 0 {
		preview := string(body)
		if len(preview) > 800 {
			preview = preview[:800] + "..."
		}
		preview = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(preview, "\r\n", "\\n"), "\n", "\\n"))
		h.logger.Warn("import returned no STR mountpoints",
			"account_id", accountID,
			"upstream", base,
			"user", username,
			"password_len", len(password),
			"user_agent", ua,
			"body_bytes", len(body),
			"body_preview", preview,
		)
		return 0, fmt.Errorf("no mountpoints returned from upstream. See server log for details")
	}
	now := time.Now().UTC()
	for i := range mps {
		if saveCredentials {
			mps[i].Username = username
			mps[i].Password = password
		} else {
			mps[i].Username = ""
			mps[i].Password = ""
		}
		mps[i].Up = true
		mps[i].LastCheckedAt = now
		mps[i].HasLastCheck = true
	}
	if err := h.store.UpsertMountpoints(ctx, accountID, mps); err != nil {
		return 0, err
	}
	return len(mps), nil
}
