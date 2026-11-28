# Caddy reverse proxy (admin UI)

The configuration UI listens on `127.0.0.1:3000`. Put Caddy in front for HTTPS and real client IPs in the audit log.

## Recommended site block

```caddyfile
3rdparty.trimbletools.com {
	reverse_proxy 127.0.0.1:3000 {
		# Explicit client IP for the Go app (audit log).
		# Caddy normally sets X-Forwarded-For already; these make it obvious.
		header_up X-Real-IP {remote_host}
		header_up X-Forwarded-For {remote_host}
		header_up X-Forwarded-Proto {scheme}
		header_up Host {host}
	}
}
```

`{remote_host}` is the browser (or CDN edge) that connected to Caddy—not `127.0.0.1`.

## If something else sits in front of Caddy (CDN)

Trust that proxy and preserve inbound forwarded headers:

```caddyfile
{
	servers {
		trusted_proxies static private_ranges
		# or: trusted_proxies static <cdn-egress-cidrs...>
		trusted_proxies_strict
	}
}

3rdparty.trimbletools.com {
	reverse_proxy 127.0.0.1:3000 {
		header_up X-Real-IP {http.request.header.X-Real-IP}
		header_up X-Forwarded-For {http.request.header.X-Forwarded-For}
		header_up X-Forwarded-Proto {scheme}
	}
}
```

## Verify headers reach ntrip-accounts

On the server, while loading the admin UI from a browser:

```bash
sudo journalctl -u caddy -n 50 --no-pager
# or temporarily log upstream headers from a debug build
```

From another host you can also:

```bash
curl -sS -D- -o /dev/null https://3rdparty.trimbletools.com/login
```

After a login or save, a **new** audit row should show your public IP—not `127.0.0.1:…`. Old rows are unchanged.

## Checklist

1. Redeploy **ntrip-accounts ≥ 1.7.3** (reads `X-Forwarded-For` / `X-Real-IP` when the peer is localhost)
2. Apply the Caddy `header_up` lines above and reload Caddy
3. Perform a new admin action and check the audit log
