# Client setup

Point the rover or NTRIP software at your organization’s caster port—not directly at IBSS—when you want the local sourcetable / single-password behavior.

## Connection settings

| Setting | Value |
|---------|--------|
| Host / server | `3rdParty.TrimbleTools.com` |
| Port | The port on your account page (e.g. `3001`) |
| Protocol | NTRIP (TCP) |
| Mountpoint | A stream name from your sourcetable, or leave blank / request sourcetable per client docs |

There is **no** `.NEAREST` mountpoint in NTRIP-Accounts.

## Authentication modes

### No username/password (legacy clients)

- Sourcetable: built from your account’s stored mountpoints
- Stream request: forwarded to IBSS without injecting credentials (IBSS decides the result)

### Single 3rd-party password enabled

Configure the client with:

- **Username:** exact **org name**
- **Password:** the 3rd-party password set in account settings

See [Single 3rd-party password](single-password.md) for match / mismatch behavior.

### Other IBSS credentials

If single-password mode is **off**, a client that sends IBSS Basic auth is generally passed through to IBSS.

## Checking the sourcetable

Many clients have a “download sourcetable” or “get source table” action. You should see:

- A **CAS** line for `3rdParty.TrimbleTools.com` and your port
- **STR** lines for your stored mountpoints (filtered by Online only / up status when those apply)

## Troubleshooting

| Symptom | What to check |
|---------|----------------|
| Cannot connect | Port, host name, firewall, account still exists |
| Empty sourcetable | Import streams; Online only may hide down / unsaved streams |
| 401 | Wrong org name/password when single-password mode is on |
| No corrections | Mountpoint name; stream up; CMRx vs client capability |
| CMRx warning in UI | Use a non-CMRx stream for third-party rovers |
