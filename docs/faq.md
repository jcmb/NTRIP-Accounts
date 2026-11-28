# FAQ

## How is this different from connecting straight to IBSS?

NTRIP-Accounts gives each org its own port and can serve a **local sourcetable** for clients that omit Authorization. Optional single-password mode lets third parties use one shared login while streams keep their IBSS credentials on the server.

## Is there a `.NEAREST` mountpoint?

No. Use NTRIP-Nearest for nearest-base selection. This product lists stored mountpoints only.

## Why do I see a CMRx warning?

CMRx formats are not suitable for typical third-party NTRIP clients. Prefer RTCM (or other formats your client supports).

## Why is my stream “Not monitored”?

The IBSS password was not saved on that stream. It can still appear in some listings, but health probes are skipped.

## Can two orgs use the same org name?

No. Org names are unique system-wide.

## I enabled single-password mode but clients get 401

Username must be the **exact org name**. Password must match the 3rd-party password in settings. Empty account password disables the auth gate.

## Login email never arrives

Wait for the per-address rate limit (about one minute), check spam, confirm Mailgun is configured on the server, and confirm you used a valid email syntax.

## Who can delete my account?

Any member of the account, or the console admin from the admin console.

## Where do server logs go?

On Linux systemd installs: `journalctl -u ntrip-accounts -f`. Web audit events also appear under **Admin console → Audit log**.
