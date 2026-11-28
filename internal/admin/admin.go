package admin

import (
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gkirk/NTRIP-Accounts/internal/config"
	"github.com/gkirk/NTRIP-Accounts/internal/mail"
	"github.com/gkirk/NTRIP-Accounts/internal/server"
	"github.com/gkirk/NTRIP-Accounts/internal/store"
)

const sharedCSS = `
body { font-family: system-ui, sans-serif; margin: 2rem; color: #1a1a1a; max-width: 960px; }
h1 { font-size: 1.4rem; margin-bottom: 0.25rem; }
h2 { font-size: 1.1rem; margin-top: 1.75rem; }
p.meta { color: #555; margin-top: 0; }
table { border-collapse: collapse; width: 100%; margin-top: 0.75rem; font-size: 0.9rem; }
th, td { border: 1px solid #ccc; padding: 0.4rem 0.55rem; text-align: left; vertical-align: top; }
th { background: #f4f4f4; }
tr:nth-child(even) { background: #fafafa; }
.ok { color: #0a7; }
.down { color: #c33; }
.warn { color: #a60; }
.flash { background: #eef6ff; border: 1px solid #bcd; padding: 0.75rem 1rem; margin: 1rem 0; }
.err { background: #fff0f0; border-color: #e99; }
.warning { background: #fff8e6; border: 1px solid #e0c36a; padding: 0.75rem 1rem; margin: 1rem 0; }
form.inline { display: inline; }
form.block { margin: 1rem 0; padding: 1rem; border: 1px solid #ddd; background: #fafafa; }
label { display: block; margin: 0.4rem 0 0.15rem; font-size: 0.9rem; }
label.inline { display: inline-flex; align-items: center; gap: 0.4rem; margin-top: 0.35rem; }
input[type=text], input[type=password], input[type=email], input[type=number] { padding: 0.35rem 0.5rem; min-width: 14rem; }
.pw-row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.75rem; }
button, .btn { margin-top: 0.5rem; padding: 0.35rem 0.75rem; cursor: pointer; }
.muted { color: #666; font-size: 0.9rem; }
code { background: #f0f0f0; padding: 0.1rem 0.3rem; }
a { color: #06c; }
.nav { margin-bottom: 1rem; }
.settings-section { margin: 1rem 0; padding: 0.85rem 1rem; border: 1px solid #ddd; background: #fff; border-radius: 4px; }
.settings-section.grouped { border-left: 4px solid #06c; background: #f7fafe; }
.settings-section h3 { font-size: 0.95rem; margin: 0 0 0.5rem; }
.settings-section > .muted:first-of-type { margin-top: 0.35rem; }
`

var loginTmpl = template.Must(template.New("login").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Sign in — NTRIP-Accounts</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<h1>NTRIP-Accounts</h1>
<p class="meta">v{{.Version}} · sign in with an email login link</p>
{{if .Flash}}<p class="flash {{if .FlashErr}}err{{end}}">{{.Flash}}</p>{{end}}
<form class="block" method="post" action="/login">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<label>Email</label>
<input type="email" name="email" value="{{.Email}}" required autocomplete="username" autofocus>
<button type="submit">Email me a login link</button>
</form>
<p class="muted">No password. We email a one-time link that expires in 15 minutes.</p>
</body>
</html>`))

var pageTmpl = template.Must(template.New("admin").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>NTRIP-Accounts</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<p class="nav">Signed in as <code>{{.Email}}</code>{{if .IsConsoleAdmin}} · <a href="/console">Admin console</a>{{end}} · <a href="/logout">Sign out</a></p>
<h1>Your accounts</h1>
<p class="meta">v{{.Version}} · upstream {{.Upstream}}</p>
{{if .Flash}}<p class="flash {{if .FlashErr}}err{{end}}">{{.Flash}}</p>{{end}}
{{if .PortPoolExhausted}}<p class="warning"><strong>Warning:</strong> All NTRIP account ports are in use ({{.PortsUsed}}/{{.PortsCapacity}}). Delete an account before creating another.</p>{{end}}

<h2>Accounts</h2>
{{if .Accounts}}
<table>
<thead>
<tr>
<th>Org name</th>
<th>Port</th>
<th>Mountpoints</th>
<th></th>
</tr>
</thead>
<tbody>
{{range .Accounts}}
<tr>
<td><a href="/account?id={{.ID}}">{{.Name}}</a></td>
<td><code>{{.Port}}</code></td>
<td>{{.MountCount}} up / {{.MountTotal}}{{if .DownCount}} <span class="down">({{.DownCount}} down)</span>{{end}}</td>
<td>
<form class="inline" method="post" action="/account/delete" onsubmit="return confirm('Delete account {{.Name}}?');">
<input type="hidden" name="csrf_token" value="{{$.CSRF}}">
<input type="hidden" name="id" value="{{.ID}}">
<button type="submit">Delete</button>
</form>
</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}
<p class="muted">No accounts yet for this email. Create one below.</p>
{{end}}

<form class="block" method="post" action="/account/create">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<h2 style="margin-top:0">Create account</h2>
<label>Org name</label>
<input type="text" name="name" required placeholder="Customer A" {{if .PortPoolExhausted}}disabled{{end}}>
<p class="muted">Org name must be unique. It is also the 3rd-party username when single-password mode is enabled. NTRIP listen port is assigned automatically. You become the first user of the account.</p>
<button type="submit" {{if .PortPoolExhausted}}disabled{{end}}>Create</button>
</form>
</body>
</html>`))

var accountTmpl = template.Must(template.New("account").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>{{.Account.Name}} — NTRIP-Accounts</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<p class="nav"><a href="/">&larr; Your accounts</a>{{if .IsConsoleAdmin}} · <a href="/console">Admin console</a>{{end}} · Signed in as <code>{{.Email}}</code> · <a href="/logout">Sign out</a></p>
<h1>{{.Account.Name}}</h1>
<p class="meta">Listen <code>{{.ServerName}}:{{.Account.Port}}</code></p>
{{if .Flash}}<p class="flash {{if .FlashErr}}err{{end}}">{{.Flash}}</p>{{end}}
{{if .HasCMRx}}<p class="warning"><strong>Warning:</strong> One or more mountpoints use CMRx format. CMRx will not work with 3rd parties.</p>{{end}}

<form class="block" method="post" action="/account/update">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="id" value="{{.Account.ID}}">
<h2 style="margin-top:0">Settings</h2>
<label>Org name</label>
<input type="text" name="name" value="{{.Account.Name}}" required>
<p class="muted">Must be unique across the system. Listen port <code>{{.Account.Port}}</code> is assigned automatically and cannot be changed.</p>

<div class="settings-section grouped">
<h3>Use single 3rd-party password</h3>
<label class="inline"><input type="checkbox" name="single_password" value="1" {{if .Account.SinglePassword}}checked{{end}} id="single-password" onchange="syncOnlineOnly()"> Enable</label>
<p class="muted">When enabled, clients authenticate with one shared username/password.</p>
<p class="muted">3rd-party username is the org name: <code>{{.Account.Name}}</code></p>
<label>3rd-party password</label>
<div class="pw-row">
<input type="password" id="account-password" name="account_password" value="{{.Account.Password}}" autocomplete="off">
<label class="inline"><input type="checkbox" id="show-account-password" onclick="toggleAccountPassword()"> Show password</label>
</div>
{{if .WarnMissingStreamCreds}}<p class="warning">Single 3rd-party password requires every mountpoint has a saved IBSS username and password. Some streams are missing credentials and will not be included in the source table.</p>{{end}}
</div>

<div class="settings-section">
<h3>Online only</h3>
<label class="inline"><input type="checkbox" name="online_only" value="1" {{if or .Account.OnlineOnly .Account.SinglePassword}}checked{{end}} id="online-only"> Enable</label>
<p class="muted">When checked, the local sourcetable lists only online bases. Mountpoints need saved usernames (and passwords for health checks). Required (and locked) when single 3rd-party password is enabled.</p>
{{if .WarnOnlineOnlyCreds}}<p class="warning">Online only requires saved usernames on mountpoints. Some streams have no saved username.</p>{{end}}
</div>

<button type="submit">Save</button>
</form>

<form class="block" method="post" action="/account/import">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="id" value="{{.Account.ID}}">
<h2 style="margin-top:0">Add stream from IBSS</h2>
<p class="muted">Enter a username and password to fetch stream details from <code>share.ibss.trimble.com</code>. Usually one stream is returned; if multiple are returned, each is stored. Credentials are stored on each stream only if you choose to save them (needed for health checks).</p>
<label>Username</label>
<input type="text" name="username" value="{{.ImportUsername}}" autocomplete="off" required>
<label>Password</label>
<div class="pw-row">
<input type="password" id="import-password" name="password" value="{{.ImportPassword}}" autocomplete="off" required>
<label class="inline"><input type="checkbox" id="show-password" onclick="togglePassword()"> Show password</label>
</div>
<label><input type="checkbox" name="save_credentials" value="1" {{if .ImportSave}}checked{{end}}> Save username and password with the stream</label>
<button type="submit">Add Stream</button>
</form>

<h2>Users</h2>
<p class="muted">Any user of this account can add or remove others. The last user cannot be removed.</p>
{{if .Members}}
<table>
<thead><tr><th>Email</th><th></th></tr></thead>
<tbody>
{{range .Members}}
<tr>
<td>{{.Email}}</td>
<td>
{{if $.CanRemoveMembers}}
<form class="inline" method="post" action="/account/member/remove" onsubmit="return confirm('Remove {{.Email}} from this account?');">
<input type="hidden" name="csrf_token" value="{{$.CSRF}}">
<input type="hidden" name="account_id" value="{{$.Account.ID}}">
<input type="hidden" name="email" value="{{.Email}}">
<button type="submit">Remove</button>
</form>
{{else}}
<span class="muted">last user</span>
{{end}}
</td>
</tr>
{{end}}
</tbody>
</table>
{{end}}
<form class="block" method="post" action="/account/member/add">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="account_id" value="{{.Account.ID}}">
<label>Add user by email</label>
<input type="email" name="email" required placeholder="colleague@example.com">
<button type="submit">Add user</button>
</form>

<h2>Mountpoints ({{len .Mountpoints}})</h2>
<form class="inline" method="post" action="/account/refresh-status" style="margin-bottom:0.75rem">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="id" value="{{.Account.ID}}">
<button type="submit">Refresh connection status</button>
</form>
<p class="muted">Probes IBSS for every mountpoint with a saved password and updates up/down status.</p>
{{if .Mountpoints}}
<table>
<thead><tr><th>Mountpoint</th><th>Server name</th><th>Format</th><th>User</th><th>Password</th><th>Status</th><th>Notes</th><th></th></tr></thead>
<tbody>
{{range .Mountpoints}}
<tr>
<td><code>{{.Mountpoint}}</code></td>
<td>{{if .ServerName}}{{.ServerName}}{{else}}—{{end}}</td>
<td>{{.Format}}</td>
<td>{{if .Username}}{{.Username}}{{else}}—{{end}}</td>
<td>{{if .PasswordSaved}}saved{{else}}not saved{{end}}</td>
<td>
{{if .Up}}<span class="ok">up</span>{{else}}<span class="down">down</span>{{end}}
{{if .LastChecked}} · last check {{.LastChecked}}{{else}} · never checked{{end}}
</td>
<td>{{if .IsCMRx}}<span class="warn">Warning: CMRx will not work with 3rd parties</span>{{else}}—{{end}}</td>
<td>
<form class="inline" method="post" action="/mountpoint/delete" onsubmit="return confirm('Delete mountpoint {{.Mountpoint}}?');">
<input type="hidden" name="csrf_token" value="{{$.CSRF}}">
<input type="hidden" name="account_id" value="{{$.Account.ID}}">
<input type="hidden" name="id" value="{{.ID}}">
<button type="submit">Delete</button>
</form>
</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}
<p class="muted">No mountpoints stored. Add a stream from IBSS above.</p>
{{end}}

<h2>Connection log</h2>
<p class="muted">Recent NTRIP client activity on this account’s port (newest first).</p>
{{if .Connections}}
<table>
<thead><tr><th>When</th><th>Remote</th><th>Event</th><th>Mountpoint</th><th>User</th><th>Auth</th><th>Detail</th></tr></thead>
<tbody>
{{range .Connections}}
<tr>
<td>{{.When}}</td>
<td><code>{{.Remote}}</code></td>
<td><code>{{.Event}}</code></td>
<td>{{if .Mountpoint}}<code>{{.Mountpoint}}</code>{{else}}—{{end}}</td>
<td>{{if .Username}}{{.Username}}{{else}}—{{end}}</td>
<td>{{if .HasAuth}}yes{{else}}no{{end}}</td>
<td>{{if .Detail}}{{.Detail}}{{else}}—{{end}}</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}
<p class="muted">No connections recorded yet.</p>
{{end}}

<form class="block" method="post" action="/account/delete" onsubmit="return confirm('Delete account {{.Account.Name}}? This cannot be undone.');">
<input type="hidden" name="csrf_token" value="{{.CSRF}}">
<input type="hidden" name="id" value="{{.Account.ID}}">
<h2 style="margin-top:0">Delete account</h2>
<p class="muted">Removes this account, its mountpoints, and memberships. The listen port is freed for reuse.</p>
<button type="submit">Delete account</button>
</form>
<script>
function togglePassword() {
  var input = document.getElementById('import-password');
  var show = document.getElementById('show-password');
  if (!input || !show) return;
  input.type = show.checked ? 'text' : 'password';
}
function toggleAccountPassword() {
  var input = document.getElementById('account-password');
  var show = document.getElementById('show-account-password');
  if (!input || !show) return;
  input.type = show.checked ? 'text' : 'password';
}
function syncOnlineOnly() {
  var single = document.getElementById('single-password');
  var online = document.getElementById('online-only');
  if (!single || !online) return;
  if (single.checked) {
    online.checked = true;
    online.disabled = true;
  } else {
    online.disabled = false;
  }
}
syncOnlineOnly();
</script>
</body>
</html>`))

var consoleTmpl = template.Must(template.New("console").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Admin console — NTRIP-Accounts</title>
<style>` + sharedCSS + `</style>
</head>
<body>
<p class="nav"><a href="/">&larr; Your accounts</a> · Signed in as <code>{{.Email}}</code> · <a href="/logout">Sign out</a></p>
<h1>Admin console</h1>
<p class="meta">v{{.Version}} · all accounts · ports {{.FirstPort}}–{{.LastPort}} ({{.PortsUsed}}/{{.PortsCapacity}} used)</p>
{{if .Flash}}<p class="flash {{if .FlashErr}}err{{end}}">{{.Flash}}</p>{{end}}
{{if .PortPoolExhausted}}<p class="warning"><strong>Warning:</strong> Port pool {{.FirstPort}}–{{.LastPort}} is fully used. Delete an account to free a port.</p>{{end}}

{{if .Accounts}}
<table>
<thead>
<tr>
<th>Org name</th>
<th>Port</th>
<th>Bases loaded</th>
<th>Active</th>
<th>Last access</th>
<th>Primary email</th>
<th></th>
</tr>
</thead>
<tbody>
{{range .Accounts}}
<tr>
<td><a href="/account?id={{.ID}}">{{.Name}}</a></td>
<td><code>{{.Port}}</code></td>
<td>{{.BasesLoaded}}</td>
<td>{{.BasesActive}}</td>
<td>{{if .LastAccess}}{{.LastAccess}}{{else}}—{{end}}</td>
<td>{{if .PrimaryEmail}}{{.PrimaryEmail}}{{else}}—{{end}}</td>
<td>
<form class="inline" method="post" action="/account/delete" onsubmit="return confirm('Delete account {{.Name}}?');">
<input type="hidden" name="csrf_token" value="{{$.CSRF}}">
<input type="hidden" name="id" value="{{.ID}}">
<input type="hidden" name="return" value="/console">
<button type="submit">Delete</button>
</form>
</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}
<p class="muted">No accounts on this server.</p>
{{end}}

<h2>Audit log</h2>
<p class="muted">Recent admin UI actions (newest first).</p>
{{if .Audit}}
<table>
<thead><tr><th>When</th><th>Who</th><th>Action</th><th>Detail</th><th>Account</th><th>Remote</th></tr></thead>
<tbody>
{{range .Audit}}
<tr>
<td>{{.When}}</td>
<td>{{.Email}}</td>
<td><code>{{.Action}}</code></td>
<td>{{if .Detail}}{{.Detail}}{{else}}—{{end}}</td>
<td>{{if .AccountID}}{{.AccountID}}{{else}}—{{end}}</td>
<td>{{if .Remote}}{{.Remote}}{{else}}—{{end}}</td>
</tr>
{{end}}
</tbody>
</table>
{{else}}
<p class="muted">No audit entries yet.</p>
{{end}}
</body>
</html>`))

type Server struct {
	mgr               *server.Manager
	mailer            *mail.Sender
	listenHost        string
	serverName        string
	upstream          string
	publicURL         string
	version           string
	logger            *slog.Logger
	secureCookies     bool
	consoleAdminEmail string
}

type Options struct {
	ListenHost        string
	ServerName        string
	Upstream          string
	PublicURL         string
	Version           string
	Mailer            *mail.Sender
	Logger            *slog.Logger
	SecureCookies     bool
	ConsoleAdminEmail string
}

func New(mgr *server.Manager, opts Options) *Server {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Mailer == nil {
		opts.Mailer = mail.New(mail.Config{}, opts.Logger)
	}
	if opts.PublicURL == "" {
		opts.PublicURL = config.DefaultPublicURL
	}
	if opts.ServerName == "" {
		opts.ServerName = config.CASHost
	}
	if opts.ConsoleAdminEmail == "" {
		opts.ConsoleAdminEmail = config.DefaultConsoleAdminEmail
	}
	return &Server{
		mgr:               mgr,
		mailer:            opts.Mailer,
		listenHost:        opts.ListenHost,
		serverName:        opts.ServerName,
		upstream:          opts.Upstream,
		publicURL:         opts.PublicURL,
		version:           opts.Version,
		logger:            opts.Logger,
		secureCookies:     opts.SecureCookies,
		consoleAdminEmail: opts.ConsoleAdminEmail,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			s.handleLoginPost(w, r)
			return
		}
		s.handleLoginGet(w, r)
	})
	mux.HandleFunc("/login/verify", s.handleLoginVerify)
	mux.HandleFunc("/logout", s.handleLogout)

	mux.HandleFunc("/", s.withAuth(s.handleIndex))
	mux.HandleFunc("/console", s.withAuth(s.handleConsole))
	mux.HandleFunc("/account", s.withAuth(s.handleAccount))
	mux.HandleFunc("/account/create", s.withAuth(s.withCSRF(s.handleCreate)))
	mux.HandleFunc("/account/update", s.withAuth(s.withCSRF(s.handleUpdate)))
	mux.HandleFunc("/account/delete", s.withAuth(s.withCSRF(s.handleDelete)))
	mux.HandleFunc("/account/import", s.withAuth(s.withCSRF(s.handleImport)))
	mux.HandleFunc("/account/refresh-status", s.withAuth(s.withCSRF(s.handleRefreshStatus)))
	mux.HandleFunc("/account/member/add", s.withAuth(s.withCSRF(s.handleMemberAdd)))
	mux.HandleFunc("/account/member/remove", s.withAuth(s.withCSRF(s.handleMemberRemove)))
	mux.HandleFunc("/mountpoint/delete", s.withAuth(s.withCSRF(s.handleDeleteMountpoint)))
	return securityHeaders(mux)
}

type loginData struct {
	Version  string
	Flash    string
	FlashErr bool
	Email    string
	CSRF     string
}

type accountRow struct {
	ID         int64
	Name       string
	Port       int
	MountCount int
	MountTotal int
	DownCount  int
}

type indexData struct {
	Email             string
	Version           string
	Upstream          string
	Accounts          []accountRow
	Flash             string
	FlashErr          bool
	FirstPort         int
	LastPort          int
	ConfigPort        int
	PortsUsed         int
	PortsCapacity     int
	PortPoolExhausted bool
	IsConsoleAdmin    bool
	CSRF              string
}

type consoleAccountRow struct {
	ID           int64
	Name         string
	Port         int
	BasesLoaded  int
	BasesActive  int
	LastAccess   string
	PrimaryEmail string
}

type auditRow struct {
	When      string
	Email     string
	Action    string
	Detail    string
	AccountID int64
	Remote    string
}

type consoleData struct {
	Email             string
	Version           string
	Accounts          []consoleAccountRow
	Audit             []auditRow
	Flash             string
	FlashErr          bool
	FirstPort         int
	LastPort          int
	PortsUsed         int
	PortsCapacity     int
	PortPoolExhausted bool
	CSRF              string
}

type mountpointRow struct {
	ID            int64
	Mountpoint    string
	ServerName    string
	Format        string
	Username      string
	PasswordSaved bool
	Up            bool
	LastChecked   string
	IsCMRx        bool
}

type connectionRow struct {
	When       string
	Remote     string
	Event      string
	Mountpoint string
	Username   string
	HasAuth    bool
	Detail     string
}

type memberRow struct {
	Email string
}

type accountData struct {
	Email                  string
	Version                string
	ListenHost             string
	ServerName             string
	Account                store.Account
	Mountpoints            []mountpointRow
	Members                []memberRow
	CanRemoveMembers       bool
	HasCMRx                bool
	WarnMissingStreamCreds bool
	WarnOnlineOnlyCreds    bool
	IsConsoleAdmin         bool
	Flash                  string
	FlashErr               bool
	ImportUsername         string
	ImportPassword         string
	ImportSave             bool
	CSRF                   string
	Connections            []connectionRow
}

type importForm struct {
	Username string
	Password string
	Save     bool
}

func strField(strLine string, index int) string {
	parts := strings.Split(strLine, ";")
	if index < 0 || index >= len(parts) {
		return ""
	}
	return strings.TrimSpace(parts[index])
}

// strServerName returns the Identifier field from an NTRIP STR line (index 2).
func strServerName(strLine string) string {
	return strField(strLine, 2)
}

func strFormat(strLine string) string {
	return strField(strLine, 3)
}

func isCMRxFormat(format string) bool {
	return strings.EqualFold(strings.TrimSpace(format), "CMRx")
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	email := emailFromContext(r.Context())
	ctx := r.Context()
	accounts, err := s.mgr.Store().ListAccountsForEmail(ctx, email)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	rows := make([]accountRow, 0, len(accounts))
	for _, a := range accounts {
		mps, _ := s.mgr.Store().ListMountpoints(ctx, a.ID)
		down := 0
		for _, m := range mps {
			if !m.Up {
				down++
			}
		}
		rows = append(rows, accountRow{
			ID:         a.ID,
			Name:       a.Name,
			Port:       a.Port,
			MountCount: len(mps) - down,
			MountTotal: len(mps),
			DownCount:  down,
		})
	}
	used, capacity, exhausted, _ := s.mgr.Store().PortPoolStats(ctx, config.FirstAccountPort, config.LastAccountPort, config.ConfigPort)
	flash, flashErr := s.takeFlash(w, r)
	_ = pageTmpl.Execute(w, indexData{
		Email:             email,
		Version:           s.version,
		Upstream:          s.upstream,
		Accounts:          rows,
		Flash:             flash,
		FlashErr:          flashErr,
		FirstPort:         config.FirstAccountPort,
		LastPort:          config.LastAccountPort,
		ConfigPort:        config.ConfigPort,
		PortsUsed:         used,
		PortsCapacity:     capacity,
		PortPoolExhausted: exhausted,
		IsConsoleAdmin:    s.isConsoleAdmin(email),
		CSRF:              s.ensureCSRFToken(w, r),
	})
}

func (s *Server) requireConsoleAdmin(w http.ResponseWriter, r *http.Request) (email string, ok bool) {
	email = emailFromContext(r.Context())
	if !s.isConsoleAdmin(email) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return email, false
	}
	return email, true
}

func (s *Server) handleConsole(w http.ResponseWriter, r *http.Request) {
	email, ok := s.requireConsoleAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	summaries, err := s.mgr.Store().ListAccountSummaries(ctx)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	rows := make([]consoleAccountRow, 0, len(summaries))
	for _, sum := range summaries {
		lastAccess := ""
		if sum.HasLastAccess {
			lastAccess = sum.LastAccessAt.Local().Format("2006-01-02 15:04:05")
		}
		rows = append(rows, consoleAccountRow{
			ID:           sum.ID,
			Name:         sum.Name,
			Port:         sum.Port,
			BasesLoaded:  sum.BasesLoaded,
			BasesActive:  sum.BasesActive,
			LastAccess:   lastAccess,
			PrimaryEmail: sum.PrimaryEmail,
		})
	}
	used, capacity, exhausted, _ := s.mgr.Store().PortPoolStats(ctx, config.FirstAccountPort, config.LastAccountPort, config.ConfigPort)
	auditEntries, _ := s.mgr.Store().ListAuditRecent(ctx, 100)
	auditRows := make([]auditRow, 0, len(auditEntries))
	for _, e := range auditEntries {
		when := ""
		if !e.At.IsZero() {
			when = e.At.Local().Format("2006-01-02 15:04:05")
		}
		auditRows = append(auditRows, auditRow{
			When:      when,
			Email:     e.Email,
			Action:    e.Action,
			Detail:    e.Detail,
			AccountID: e.AccountID,
			Remote:    e.Remote,
		})
	}
	flash, flashErr := s.takeFlash(w, r)
	_ = consoleTmpl.Execute(w, consoleData{
		Email:             email,
		Version:           s.version,
		Accounts:          rows,
		Audit:             auditRows,
		Flash:             flash,
		FlashErr:          flashErr,
		FirstPort:         config.FirstAccountPort,
		LastPort:          config.LastAccountPort,
		PortsUsed:         used,
		PortsCapacity:     capacity,
		PortPoolExhausted: exhausted,
		CSRF:              s.ensureCSRFToken(w, r),
	})
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", 400)
		return
	}
	if _, ok := s.requireAccountMember(w, r, id); !ok {
		return
	}
	flash, flashErr := s.takeFlash(w, r)
	s.renderAccount(w, r, id, importForm{Save: true}, flash, flashErr)
}

func (s *Server) renderAccount(w http.ResponseWriter, r *http.Request, id int64, form importForm, flash string, flashErr bool) {
	email := emailFromContext(r.Context())
	ctx := r.Context()
	acct, err := s.mgr.Store().GetAccount(ctx, id)
	if err != nil {
		http.Error(w, "account not found", 404)
		return
	}
	mps, err := s.mgr.Store().ListMountpoints(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	rows := make([]mountpointRow, 0, len(mps))
	hasCMRx := false
	missingStreamCreds := false
	missingUsername := false
	for _, m := range mps {
		format := strFormat(m.STRLine)
		cmrx := isCMRxFormat(format)
		if cmrx {
			hasCMRx = true
		}
		if m.Username == "" || m.Password == "" {
			missingStreamCreds = true
		}
		if m.Username == "" {
			missingUsername = true
		}
		lastChecked := ""
		if m.HasLastCheck {
			lastChecked = m.LastCheckedAt.Local().Format("2006-01-02 15:04:05")
		}
		rows = append(rows, mountpointRow{
			ID:            m.ID,
			Mountpoint:    m.Mountpoint,
			ServerName:    strServerName(m.STRLine),
			Format:        format,
			Username:      m.Username,
			PasswordSaved: m.Password != "",
			Up:            m.Up,
			LastChecked:   lastChecked,
			IsCMRx:        cmrx,
		})
	}
	members, _ := s.mgr.Store().ListAccountMembers(ctx, id)
	memberRows := make([]memberRow, 0, len(members))
	for _, m := range members {
		memberRows = append(memberRows, memberRow{Email: m})
	}
	connEntries, _ := s.mgr.Store().ListConnectionLog(ctx, id, 100)
	connRows := make([]connectionRow, 0, len(connEntries))
	for _, e := range connEntries {
		when := ""
		if !e.At.IsZero() {
			when = e.At.Local().Format("2006-01-02 15:04:05")
		}
		connRows = append(connRows, connectionRow{
			When:       when,
			Remote:     e.Remote,
			Event:      e.Event,
			Mountpoint: e.Mountpoint,
			Username:   e.Username,
			HasAuth:    e.HasAuth,
			Detail:     e.Detail,
		})
	}
	_ = accountTmpl.Execute(w, accountData{
		Email:                  email,
		Version:                s.version,
		ListenHost:             s.listenHost,
		ServerName:             s.serverName,
		Account:                acct,
		Mountpoints:            rows,
		Members:                memberRows,
		CanRemoveMembers:       len(members) > 1,
		HasCMRx:                hasCMRx,
		WarnMissingStreamCreds: acct.SinglePassword && len(mps) > 0 && missingStreamCreds,
		WarnOnlineOnlyCreds:    (acct.OnlineOnly || acct.SinglePassword) && len(mps) > 0 && missingUsername,
		IsConsoleAdmin:         s.isConsoleAdmin(email),
		Flash:                  flash,
		FlashErr:               flashErr,
		ImportUsername:         form.Username,
		ImportPassword:         form.Password,
		ImportSave:             form.Save,
		CSRF:                   s.ensureCSRFToken(w, r),
		Connections:            connRows,
	})
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	email := emailFromContext(r.Context())
	name := strings.TrimSpace(r.FormValue("name"))
	acct, err := s.mgr.Store().CreateAccountWithOwner(r.Context(), name, email, config.FirstAccountPort, config.LastAccountPort, config.ConfigPort)
	if err != nil {
		s.redirectFlash(w, r, "/", err.Error(), true)
		return
	}
	s.audit(r, email, "account_create", name, acct.ID)
	if err := s.mgr.Reload(r.Context()); err != nil {
		s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", acct.ID), "Created but listen failed: "+err.Error(), true)
		return
	}
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", acct.ID),
		fmt.Sprintf("Account created on port %d", acct.Port), false)
}

func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if _, ok := s.requireAccountMember(w, r, id); !ok {
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	singlePassword := r.FormValue("single_password") == "1"
	onlineOnly := r.FormValue("online_only") == "1"
	if singlePassword {
		// Single 3rd-party password mode always requires Online only.
		onlineOnly = true
	}
	password := r.FormValue("account_password")
	email := emailFromContext(r.Context())
	if err := s.mgr.Store().UpdateAccountSettings(r.Context(), id, name, singlePassword, onlineOnly, password); err != nil {
		s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", id), err.Error(), true)
		return
	}
	s.audit(r, email, "account_update", name, id)
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", id), "Account updated", false)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	email := emailFromContext(r.Context())
	ret := strings.TrimSpace(r.FormValue("return"))
	if ret != "/console" {
		ret = "/"
	}
	if ret == "/console" {
		if !s.isConsoleAdmin(email) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	} else if _, ok := s.requireAccountMember(w, r, id); !ok {
		return
	}
	ctx := r.Context()
	if err := s.mgr.Store().DeleteAccount(ctx, id); err != nil {
		s.redirectFlash(w, r, ret, err.Error(), true)
		return
	}
	s.audit(r, email, "account_delete", "", id)
	_ = s.mgr.Reload(ctx)
	s.redirectFlash(w, r, ret, "Account deleted", false)
}

func (s *Server) handleRefreshStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	email, ok := s.requireAccountMember(w, r, id)
	if !ok {
		return
	}
	if err := s.mgr.RefreshMountpointStatus(r.Context(), id); err != nil {
		s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", id), err.Error(), true)
		return
	}
	s.audit(r, email, "mountpoint_refresh_status", "", id)
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", id), "Mountpoint connection status refreshed", false)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if _, ok := s.requireAccountMember(w, r, id); !ok {
		return
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	save := r.FormValue("save_credentials") == "1"
	form := importForm{Username: username, Password: password, Save: save}
	if username == "" || password == "" {
		s.renderAccount(w, r, id, form, "username and password required", true)
		return
	}
	n, err := s.mgr.ImportMountpoints(r.Context(), id, username, password, save)
	if err != nil {
		s.renderAccount(w, r, id, form, err.Error(), true)
		return
	}
	msg := fmt.Sprintf("Added %d stream", n)
	if n != 1 {
		msg = fmt.Sprintf("Added %d streams", n)
	}
	if save {
		msg += " (password saved)"
	} else {
		msg += " (password not saved)"
	}
	s.audit(r, emailFromContext(r.Context()), "stream_import", fmt.Sprintf("%d streams user=%s save=%v", n, username, save), id)
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", id), msg, false)
}

func (s *Server) handleDeleteMountpoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	accountID, _ := strconv.ParseInt(r.FormValue("account_id"), 10, 64)
	if _, ok := s.requireAccountMember(w, r, accountID); !ok {
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	if err := s.mgr.Store().DeleteMountpoint(r.Context(), accountID, id); err != nil {
		s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", accountID), err.Error(), true)
		return
	}
	s.audit(r, emailFromContext(r.Context()), "mountpoint_delete", fmt.Sprintf("id=%d", id), accountID)
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", accountID), "Mountpoint deleted", false)
}

func (s *Server) handleMemberAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	accountID, _ := strconv.ParseInt(r.FormValue("account_id"), 10, 64)
	if _, ok := s.requireAccountMember(w, r, accountID); !ok {
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	actor := emailFromContext(r.Context())
	if err := s.mgr.Store().AddAccountMember(r.Context(), accountID, email); err != nil {
		s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", accountID), err.Error(), true)
		return
	}
	s.audit(r, actor, "member_add", email, accountID)
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", accountID), "User added", false)
}

func (s *Server) handleMemberRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", 405)
		return
	}
	accountID, _ := strconv.ParseInt(r.FormValue("account_id"), 10, 64)
	if _, ok := s.requireAccountMember(w, r, accountID); !ok {
		return
	}
	email := strings.TrimSpace(r.FormValue("email"))
	actor := emailFromContext(r.Context())
	if err := s.mgr.Store().RemoveAccountMember(r.Context(), accountID, email); err != nil {
		s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", accountID), err.Error(), true)
		return
	}
	s.audit(r, actor, "member_remove", email, accountID)
	s.redirectFlash(w, r, fmt.Sprintf("/account?id=%d", accountID), "User removed", false)
}

func (s *Server) redirectFlash(w http.ResponseWriter, r *http.Request, path, msg string, isErr bool) {
	s.setCookie(w, &http.Cookie{
		Name:     "flash",
		Value:    url.QueryEscape(msg),
		Path:     "/",
		MaxAge:   60,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	if isErr {
		s.setCookie(w, &http.Cookie{Name: "flash_err", Value: "1", Path: "/", MaxAge: 60, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	} else {
		s.setCookie(w, &http.Cookie{Name: "flash_err", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

func (s *Server) takeFlash(w http.ResponseWriter, r *http.Request) (string, bool) {
	c, err := r.Cookie("flash")
	if err != nil || c.Value == "" {
		return "", false
	}
	isErr := false
	if e, err := r.Cookie("flash_err"); err == nil && e.Value == "1" {
		isErr = true
	}
	s.setCookie(w, &http.Cookie{Name: "flash", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	s.setCookie(w, &http.Cookie{Name: "flash_err", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	msg, _ := url.QueryUnescape(c.Value)
	return msg, isErr
}
