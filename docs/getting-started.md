# Getting started

## Sign in

1. Open the configuration site: [https://3rdparty.trimbletools.com](https://3rdparty.trimbletools.com)
2. Enter your work email address
3. Check your inbox for a one-time **login link** (valid for **15 minutes**)
4. Click the link to sign in

There is no password for the web UI. Sessions last **one day**; after that, request a new login link.

### Tips

- The same email can belong to **several organizations**
- Login emails are rate-limited (about one per minute to the same address) to reduce abuse
- If you do not receive mail, wait a minute and try again, or check spam

## Create an organization

1. After sign-in you see **Your accounts**
2. Under **Create account**, enter a unique **Org name**
3. Click **Create**

You become the first user of that organization. A free NTRIP listen port is assigned automatically (from the server pool).

The org name:

- Must be unique across the whole system
- Is shown to clients as the caster identity for that account
- Is the **3rd-party username** if you enable [single 3rd-party password](single-password.md)

## Next steps

1. Open the new account
2. [Add streams from IBSS](streams.md)
3. [Configure rover clients](client-setup.md) with the host and port shown on the account page
