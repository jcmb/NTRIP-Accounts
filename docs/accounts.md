# Managing accounts

Each **account** is one organization: one NTRIP port, one sourcetable, and a list of members who can manage it in the web UI.

## Account page

Open an account from **Your accounts**. At the top you will see:

```text
Listen 3rdParty.TrimbleTools.com:<port>
```

Use that **server name** and **port** in NTRIP clients. The listen port cannot be changed; it is assigned when the account is created.

## Settings

### Org name

Unique name for the organization. Changing it also changes the 3rd-party username used when single-password mode is on.

### Use single 3rd-party password

Optional. When enabled, clients share one username (the org name) and one password you set here. See [Single 3rd-party password](single-password.md).

When this mode is on, **Online only** is required and locked on.

### Online only

When enabled, the local sourcetable lists only bases that are currently **up** and have a saved IBSS username. Mountpoints should have credentials saved for health checks.

## Users (membership)

- Any member can **add** another user by email
- Any member can **remove** another user
- The **last** remaining user cannot be removed
- One email can be a member of multiple accounts

Primary email for reporting (admin console) is the earliest member added to the account.

## Connection log

The account page shows a **Connection log** of recent NTRIP activity on that org’s port. See [Streams](streams.md#connection-log).

## Delete account

From the account list or the bottom of the account page, **Delete account** removes:

- The organization
- All stored mountpoints
- All memberships

The listen port is freed for a new account. This cannot be undone.
