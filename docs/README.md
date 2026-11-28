# NTRIP-Accounts user documentation

NTRIP-Accounts is a per-organization NTRIP caster for **third-party / legacy GNSS clients**. Each organization (account) gets its own listen port and sourcetable. Upstream corrections come from Trimble IBSS (`share.ibss.trimble.com`).

**Configuration UI:** [https://3rdparty.trimbletools.com](https://3rdparty.trimbletools.com)  
**NTRIP server name:** `3rdParty.TrimbleTools.com` (use the port shown for your account)

| Guide | Who it is for |
|-------|----------------|
| [Getting started](getting-started.md) | First login and creating an org |
| [Managing accounts](accounts.md) | Org settings, users, deleting an account |
| [Streams and mountpoints](streams.md) | Adding IBSS streams, health, CMRx warnings |
| [Client setup](client-setup.md) | Pointing a rover / NTRIP client at your port |
| [Single 3rd-party password](single-password.md) | Shared org username/password for clients |
| [Admin console](admin-console.md) | System-wide view (configured console admin only) |
| [Caddy reverse proxy](caddy.md) | HTTPS + real client IP for the admin UI |
| [FAQ](faq.md) | Common questions |

Operator build/deploy notes remain in the repository [README](../README.md).
