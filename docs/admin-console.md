# Admin console

The **Admin console** (`/console`) is for the configured system administrator email only.

## Who can open it

Default: `geoffrey_kirk@trimble.com`

Operators can change this with:

- Flag: `--console-admin`
- Environment: `CONSOLE_ADMIN_EMAIL`

Sign in with that email, then use **Admin console** in the navigation.

Console admins can open and manage **any** account (not only ones they belong to).

## What you see

### All accounts

| Column | Meaning |
|--------|---------|
| Org name | Account name |
| Port | NTRIP listen port |
| Bases loaded | Number of stored mountpoints |
| Active | Mountpoints currently marked up |
| Last access | Last time an NTRIP client connected to that account’s port |
| Primary email | Earliest account member |

Port pool usage (`3001`–`9999`) is shown here. When the pool is full, new accounts cannot be created until one is deleted.

### Audit log

Recent web UI actions (newest first), including:

- Login / logout / login link sent
- Account create, update, delete
- Stream import
- Mountpoint delete
- Member add / remove

Each row includes who, when, action, detail, account id, and remote address (from `X-Forwarded-For` / `X-Real-IP` when the UI is behind Caddy on localhost).

If Remote shows `127.0.0.1`, Caddy is not sending the client IP upstream—see [Caddy reverse proxy](caddy.md).
