# Streams and mountpoints

Streams (mountpoints) are imported from Trimble IBSS and stored on your account. They appear in the sourcetable your clients download from your account port.

## Add a stream from IBSS

1. Open the account
2. Under **Add stream from IBSS**, enter an IBSS **username** and **password**
3. Optionally check **Save username and password with the stream** (needed for health monitoring and for single-password inject)
4. Click **Add Stream**

Usually one stream is returned; if several are returned, each is stored. Adding another IBSS credential set **adds or updates** those streams without removing streams that belong to other credentials.

## Saved credentials

| Saved password? | Sourcetable | Health check |
|-----------------|-------------|--------------|
| Yes | Included when up (subject to Online only) | Probed against IBSS |
| No | May still be listed; Misc = `Not monitored` | Skipped |

For [single 3rd-party password](single-password.md) mode, streams you want to serve via the shared org password should have IBSS username/password **saved**.

## Refresh connection status

On the account page, **Refresh connection status** probes IBSS for every mountpoint that has a saved password and updates up/down plus last-check time. Use this when you want an immediate status update without waiting for a client sourcetable request.

## Status columns

- **Up / down** — last health probe result (when monitored)
- **Last check** — when the probe last ran
- **Format** — from the IBSS STR record
- **CMRx warning** — CMRx will not work with typical third-party clients

## Connection log

Below the mountpoint table, **Connection log** lists recent NTRIP clients that hit this account’s port (sourcetable, stream, rejected, etc.), with remote address, mountpoint, user, and detail. The newest entries are shown first.

## Delete a mountpoint

Use **Delete** on the mountpoint row. This only removes it from your account’s list; it does not change IBSS itself.

## How the sourcetable is built

When a client requests the sourcetable **without** valid single-password credentials (or when that mode is off):

1. The service refreshes health for streams that have saved passwords (in parallel)
2. It builds a local sourcetable: CAS line + stored STR entries
3. Down streams are omitted when using Online only / up-only listing

Authenticated non–single-password traffic can still be passed through to IBSS for a live sourcetable.
