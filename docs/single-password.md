# Single 3rd-party password

Use this when many field clients should share **one** username and password for your organization’s caster, while each stream still uses its own saved IBSS credentials behind the scenes.

## Enable

1. Open the account **Settings**
2. In **Use single 3rd-party password**, check **Enable**
3. Set the **3rd-party password** (you can show it in the UI)
4. Save

- **Username for clients** = **org name** (not a separate field)
- **Online only** is forced on in this mode

Save IBSS username/password on each stream you want to serve this way (see [Streams](streams.md)).

## Behavior

Assumes the account password is set. If the option is on but the password is empty, behavior stays like legacy passthrough.

### Sourcetable

| Client auth | Result |
|-------------|--------|
| None | Local sourcetable (online bases with saved usernames) |
| Org name + password correct | Local sourcetable (same) |
| Wrong password | `401 invalid username/password` |

### Stream (mountpoint)

| Client auth | Result |
|-------------|--------|
| None | Forward to IBSS as-is |
| Wrong password | `401 invalid username/password` |
| Correct, and mountpoint is **known**, **up**, with **saved IBSS password** | Connect to IBSS using that mountpoint’s IBSS credentials |
| Correct, but mountpoint unknown, down, or no saved password | Forward to IBSS with the client’s Authorization |

## Client configuration example

- Server: `3rdParty.TrimbleTools.com`
- Port: your account port
- Username: `Acme Survey` (exact org name)
- Password: the 3rd-party password from settings
- Mountpoint: one of your STR names
