# NTRIP-Accounts

NTRIP-Accounts is a per-account NTRIP proxy for **legacy clients that do not send a username and password**. It sits in front of Trimble IBSS (`share.ibss.trimble.com:2101`) and is designed to run on the same host as [NTRIP-Nearest](https://github.com/gkirk/NTRIP-Nearest).

**Current version:** 1.7.2

## User documentation

End-user guides (login, accounts, streams, clients, single-password mode, admin console):

- **[docs/README.md](docs/README.md)** — documentation index

## Why it exists

Some NTRIP clients request a sourcetable (or mountpoint) without an `Authorization` header. IBSS cannot authorize those requests. This proxy:

- Listens on a **separate TCP port per account** (auto-assigned from `3001`)
- Serves an unauthenticated sourcetable with a **CAS** record plus stored mountpoints
- Passes authenticated traffic through to IBSS (`share.ibss.trimble.com:2101`)
- Forwards unauthenticated mountpoint streams to IBSS as-is (the caster returns the error)
- Warns in the admin UI when a mountpoint format is **CMRx** (will not work with 3rd parties)

There is **no** `.NEAREST` virtual mountpoint in this application.

## Admin authentication

The configuration UI requires **email magic-link login** (no passwords):

1. Open the admin URL and enter an email address
2. Receive a one-time login link (15 minutes) via **Mailgun** (`login.trimbletools.com`)
3. After sign-in, select an account you belong to, or create a new one
4. An email can belong to **multiple accounts**
5. Any member of an account can **add or remove** other users; the **last user cannot be removed**

On startup, orphan accounts (no users yet) are automatically granted to `Geoffrey_Kirk@Trimble.com`.

### Mailgun API key (do not commit)

Set one of:

```bash
export MAILGUN_API_KEY='...'          # preferred
# or
cp secrets/mailgun_api_key.example secrets/mailgun_api_key
# put the key alone on the first line of secrets/mailgun_api_key
```

`secrets/mailgun_api_key` is gitignored. Never commit the key.

## Behavior

| Client request | Behavior |
|----------------|----------|
| Has `Authorization` | Pass through to IBSS (User-Agent `NTRIP-JCMBsoft-3rd-Party`) |
| No auth + sourcetable (`GET /`) | Build sourcetable from CAS + account database |
| No auth + mountpoint stream | Forward to IBSS without injecting credentials; return caster response |

### Single 3rd-party password (per account)

Optional account setting: one shared password for clients. The **org name** is the 3rd-party username (unique system-wide).

| Client auth | Sourcetable | Stream |
|-------------|-------------|--------|
| None | Local sourcetable | Passthrough to IBSS |
| Matches org name + password | Local sourcetable | If mountpoint is known, up, and has saved IBSS creds → connect with those creds; otherwise passthrough |
| Wrong | `401 invalid username/password` | `401 invalid username/password` |

If the option is on but the account password is empty, behavior stays legacy (client Auth forwarded).

**Online only:** local sourcetable lists only online bases that have a saved username. Mountpoints should save IBSS usernames/passwords for health checks and for the inject path above.

### Admin console

Configure with `--console-admin` or `CONSOLE_ADMIN_EMAIL` (default `geoffrey_kirk@trimble.com`). That user can open **Admin console** (`/console`) to see every account (bases loaded/active, last NTRIP access, primary email) plus a recent **audit log** of admin UI actions. Console admins can open or delete any account.

Admin UI POSTs require CSRF tokens; responses include security headers (`CSP`, `X-Frame-Options`, `Referrer-Policy`).

### CAS record

Unauthenticated sourcetables begin with:

```text
CAS;3rdParty.TrimbleTools.com;<account-port>;JCMBsoft 3rd Party <version>;JCMBsoft;1;NZL;0.0;0.0;share.ibss.trimble.com;2101;
```

### Per-stream credentials and health refresh

IBSS username/password can optionally be **saved on each stream** (usually one stream per credential; multiple are allowed). Adding another username/password adds or updates those streams without removing others. If the password is not saved, the stream is still listed but health checks are skipped for it.

On each unauthenticated sourcetable request, the proxy probes IBSS **in parallel** once per unique saved stream credential set:

- **Probe succeeds** (including a blank sourcetable body) — those streams stay/are marked up; last check time is updated
- **Probe fails** — those streams are marked down (omitted from the sourcetable); last check time is updated
- **No password saved** — stream is not probed; STR **Misc** is set to `Not monitored`

Mountpoints can be deleted individually from the admin UI.

## Defaults

| Setting | Default | Notes |
|---------|---------|-------|
| Configuration UI | `127.0.0.1:3000` | Requires login |
| Public URL | `https://3rdparty.trimbletools.com` | Used in magic login links |
| Account NTRIP ports | auto `3001`–`9999` | Firewall pool; create blocked with warning when exhausted |
| Admin console | `/console` | `--console-admin` / `CONSOLE_ADMIN_EMAIL` (default `geoffrey_kirk@trimble.com`) |
| Session TTL | 1 day | Magic-link browser sessions |
| Secure cookies | on by default | `--secure-cookies=false` for plain HTTP local admin |
| Upstream | `share.ibss.trimble.com:2101` | Shared IBSS caster |
| User-Agent | `NTRIP-JCMBsoft-3rd-Party` | Sent on all upstream calls |
| Database | `data/ntrip-accounts.db` | SQLite |
| Mailgun | `login.trimbletools.com` | Key via `MAILGUN_API_KEY` or `secrets/mailgun_api_key` |
| Bootstrap email | `Geoffrey_Kirk@Trimble.com` | Orphan accounts at startup |

## Quick start

Requires Go 1.26+.

```bash
cd /Users/gkirk/Documents/GitHub/NTRIP-Accounts
go run ./cmd/ntrip-accounts
```

Open http://127.0.0.1:3000/ — request a login link (check the process log if SMTP is not set), then create an account and import mountpoints.

## Build

```bash
./scripts/build.sh              # linux amd64 + linux arm64 + darwin arm64 -> dist/
./scripts/build.sh --all        # also darwin amd64
```

Binaries land in `dist/`:

| File | Target |
|------|--------|
| `dist/ntrip-accounts-linux-amd64` | Linux x86_64 |
| `dist/ntrip-accounts-linux-arm64` | Linux aarch64 |
| `dist/ntrip-accounts-darwin-arm64` | macOS Apple Silicon |

## Deploy (Linux + systemd)

Deploy the **compiled binary** from `dist/`, not `go run`.

1. Build on the build machine (or CI):

```bash
./scripts/build.sh
```

2. Copy the matching Linux binary and the unit file to the server, then install:

```bash
# amd64 example — use *-linux-arm64 on aarch64 hosts
sudo install -m 755 dist/ntrip-accounts-linux-amd64 /usr/local/bin/ntrip-accounts
sudo useradd --system --no-create-home --shell /usr/sbin/nologin ntrip-accounts
sudo install -m 644 scripts/ntrip-accounts.service /etc/systemd/system/
```

3. Optional `/etc/default/ntrip-accounts` (Mailgun key / console admin; override flags via `EXTRA_OPTS` if needed):

```bash
MAILGUN_API_KEY=key-...
CONSOLE_ADMIN_EMAIL=geoffrey_kirk@trimble.com
```

4. Enable and start:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now ntrip-accounts
sudo systemctl status ntrip-accounts
sudo journalctl -u ntrip-accounts -f
```

The unit (`scripts/ntrip-accounts.service`) runs `/usr/local/bin/ntrip-accounts` as user `ntrip-accounts` with:

- Admin UI: `127.0.0.1:3000`
- Public URL (login links): `https://3rdparty.trimbletools.com`
- Database: `/var/lib/ntrip-accounts/ntrip-accounts.db`
- Account NTRIP ports: auto from `3001` on `0.0.0.0`

### Upgrade

```bash
./scripts/build.sh
sudo install -m 755 dist/ntrip-accounts-linux-amd64 /usr/local/bin/ntrip-accounts
sudo systemctl restart ntrip-accounts
```

## Testing

```bash
go test ./...
```

## Project layout

```text
cmd/ntrip-accounts/     Main entry point
internal/admin/         Admin HTTP UI (auth + account management)
internal/config/        Defaults
internal/mail/          Magic-link email delivery
internal/ntrip/         NTRIP request/response helpers
internal/server/        Per-account listeners and handlers
internal/store/         SQLite accounts, members, sessions, mountpoints
internal/upstream/      IBSS TCP/HTTP client
scripts/                build.sh, ntrip-accounts.service
docs/                   User documentation
```
