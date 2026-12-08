# Deploying WarpDrop

One container does everything: the web app, signaling, the encrypted relay and `/api/config`. You bring a reverse proxy (Caddy or Nginx) for HTTPS.

## The stack

| Service | Bound to | What it is |
|---|---|---|
| `warpdrop` | `127.0.0.1:8080` | The app: web UI, `/ws`, `/relay/`, `/api/config`, `/healthz`, and the CLI installer at `/install.sh` (`curl -fsSL https://your.domain/install.sh \| bash`) |
| `coturn` | host network | **Optional** TURN server, only with `--profile turn` |

Nothing binds a public port: a same-host proxy is the only way in.

## Prerequisites

1. A server with Docker and Docker Compose.
2. A domain pointing at it (browsers need HTTPS for WebRTC and the download service worker).
3. Caddy or Nginx on the host, serving 443.

## 1. Run it

```bash
git clone https://github.com/BioHazard786/warpdrop.git && cd warpdrop
cp .env.example .env          # optional: every setting has a working default
docker compose up -d
curl -s http://127.0.0.1:8080/healthz        # ok
curl -s http://127.0.0.1:8080/api/config     # {"v":2,"iceServers":[...],"relay":true,...}
```

To pin a release instead of `latest`, set `WARPDROP_VERSION=2.0.0` in `.env`.

## 2. Hook up your proxy

### Caddy

[`deploy/Caddyfile.sample`](deploy/Caddyfile.sample): already uses `drop.warplabs.info` (change it if you host elsewhere), then reload Caddy. It gets certificates itself and handles the WebSocket upgrades on `/ws` and `/relay/` without extra settings.

### Nginx

[`deploy/nginx.conf.sample`](deploy/nginx.conf.sample): domains are `drop.warplabs.info` (change it if you host elsewhere), add your certificate paths (certbot works), then `nginx -t && systemctl reload nginx`. Two parts matter and must stay:

- `/ws` and `/relay/` need the `Upgrade`/`Connection` headers, or signaling and the relay silently break.
- `proxy_buffering off` on those locations, so relayed file data streams instead of piling up in Nginx.

### Anything else

Proxy everything on your domain to `127.0.0.1:8080` with WebSocket upgrade support, set `Host` and `X-Forwarded-For`, and give relay connections a long read timeout (an hour is fine).

Both samples were validated with `caddy validate` / `nginx -t`, and a transfer through the Nginx sample over TLS was byte-verified.

### A different domain (fork or rebrand)

The stock host appears in a few build-time places that a server setting cannot change:

- `apps/android/app/src/main/AndroidManifest.xml` — the verified `https://` app-link host. Change it to your domain and serve `ANDROID_CERT_SHA256` so tapping `/r/` links opens the app.
- `cli/internal/config/config.go` — `DefaultServer`. Either change it or rely on `WARPDROP_SERVER` / `warpdrop config set server`.
- `README.md` examples and the install command.
- Your Turnstile widget's hostname (the site key is public; the secret stays on the server).

Native clients send no `Origin`; they keep working on a captcha-enabled host. Set `NATIVE_TOKEN` and `WARPDROP_TOKEN` if you also want to require a shared header from them.

## 3. Settings

All optional. Set them in `.env` (compose passes them to the container).

| Variable | Default | What it does |
|---|---|---|
| `RELAY` | `on` | The encrypted WebSocket relay used when direct WebRTC fails. `off` disables it. |
| `RELAY_MAX_MBPS` | `0` | Per-connection relay speed cap in megabits per second. `0` = unlimited. |
| `RELAY_MAX_CONNS` | `200` | Simultaneous relayed transfers (each is two sockets). |
| `ALLOWED_ORIGINS` | empty | Extra browser origins allowed to open `/ws`, comma separated. The site's own host is always allowed. The CLI sends no origin and is always allowed. |
| `TRUSTED_PROXIES` | `127.0.0.0/8,::1/128,172.16.0.0/12` | Peers whose `X-Forwarded-For` is trusted, so rate limits and the Nearby list see the real client IP. The default covers a host proxy reaching the container through Docker's bridge. **Set this to your proxy's address if it isn't on this host.** |
| `RATE_LIMIT_SCALE` | `1` | Multiplies the per-IP limits (below). Raise it when many people share one address. |
| `ANDROID_CERT_SHA256`, `ANDROID_PACKAGE` | empty, `com.biohazard786.warpdrop` | Only if you publish your own build of the Android app: its signing-certificate SHA-256 fingerprint(s), comma separated. The server then serves `/.well-known/assetlinks.json` so your share links open the app instead of the browser. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `LOG_FORMAT` | `json` | `json` for production, `text` for plain key=value lines, `color` for tinted local output (no colors when not a terminal). |
| `STUN_URLS` | Google (two) + Cloudflare + Nextcloud (443) | STUN servers, comma separated. Several give redundancy when one is blocked or slow; the 443 one works where 19302/3478 are filtered. |
| `TURN_URLS`, `TURN_SECRET` | empty | Self-hosted (coturn) TURN. Offered to clients only when **both** are set. |
| `TURN_KEY_ID`, `TURN_KEY_API_TOKEN` | empty | Cloudflare Realtime TURN. The server mints short-lived credentials; wins over coturn when both are set. |
| `TURN_BUDGET_GB`, `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN` | empty | Optional Cloudflare TURN egress cap in GB over a rolling 30-day window. Needs an API token with Account Analytics read; the server stops TURN at 95% and falls back to the relay. |
| `TURNSTILE_SITE_KEY`, `TURNSTILE_SECRET` | empty | Cloudflare Turnstile human check. Set **both** to require a challenge from browsers before `/ws` (room creation and joins). One pass lasts 12 hours per browser. Native clients send no `Origin` and keep working; set `NATIVE_TOKEN` to require a header from them too. Leave empty and the site stays open. |
| `NATIVE_TOKEN` | empty | When set, non-browser clients must send `X-Warpdrop-Token` (CLI/desktop read `WARPDROP_TOKEN` from their environment). |
| `STATS_TOKEN` | empty | Exposes `GET /api/stats` with rooms, lobby peers, WebSocket counts, and relay tickets to `Authorization: Bearer <token>`. Empty keeps it 404. |

### Rate limits

Per client IP: **10 new rooms per minute (burst 5)**, 30 joins per minute (burst 10), 30 relay requests per minute (burst 10), and 20 simultaneous connections. They exist so room numbers can't be guessed or the server flooded. If an office, school or carrier-grade NAT puts hundreds of users behind one address, they share these limits: set `RATE_LIMIT_SCALE=5` (or more).

Behind a proxy, rate limiting is only per real user if `TRUSTED_PROXIES` is correct. If it is wrong, everyone appears to come from the proxy's address and shares one limit.

**The Nearby list depends on this too.** It groups browsers and apps by public IP, and treats private addresses as one shared "home network". If `TRUSTED_PROXIES` doesn't match your proxy, every visitor looks like the proxy's private address and **strangers will see each other in the Nearby list** (up to 50 per list). Check it after deploying: open the site from two networks (for example Wi-Fi and a phone on mobile data) and confirm they do not list each other. Nearby sockets use `/ws?lobby=1`, the same path as signaling, so no proxy change is needed.

**Behind Cloudflare's proxy (orange cloud).** Cloudflare puts its own edge address in front of your proxy, so the logs show `104.x` / `172.64-71.x` addresses and Nearby sees nobody on your Wi-Fi. Add Cloudflare's ranges to `TRUSTED_PROXIES` (keep the defaults), so the server walks past them to the real client in `X-Forwarded-For`:

```bash
# .env, then `docker compose up -d`. The current list is at https://www.cloudflare.com/ips-v4 and /ips-v6
TRUSTED_PROXIES=127.0.0.0/8,::1/128,172.16.0.0/12,173.245.48.0/20,103.21.244.0/22,103.22.200.0/22,103.31.4.0/22,141.101.64.0/18,108.162.192.0/18,190.93.240.0/20,188.114.96.0/20,197.234.240.0/22,198.41.128.0/17,162.158.0.0/15,104.16.0.0/13,104.24.0.0/14,172.64.0.0/13,131.0.72.0/22,2400:cb00::/32,2606:4700::/32,2803:f800::/32,2405:b500::/32,2405:8100::/32,2a06:98c0::/29,2c0f:f248::/32
```

Your host proxy must keep the incoming `X-Forwarded-For` and append to it: nginx's `$proxy_add_x_forwarded_for` (see `deploy/nginx.conf.sample`) does. Caddy replaces it unless Cloudflare is trusted, so add this to the top of the Caddyfile:

```
{
	servers {
		trusted_proxies static 173.245.48.0/20 103.21.244.0/22 103.22.200.0/22 103.31.4.0/22 141.101.64.0/18 108.162.192.0/18 190.93.240.0/20 188.114.96.0/20 197.234.240.0/22 198.41.128.0/17 162.158.0.0/15 104.16.0.0/13 104.24.0.0/14 172.64.0.0/13 131.0.72.0/22 2400:cb00::/32 2606:4700::/32 2803:f800::/32 2405:b500::/32 2405:8100::/32 2a06:98c0::/29 2c0f:f248::/32
	}
}
```

Only let Cloudflare (or your proxy) reach the origin, or anyone could forge `X-Forwarded-For`. Check with `docker compose logs`: the `ip` in `nearby joined` should now be your real public address, the same for two devices on one Wi-Fi.

## 4. TURN (optional)

You usually don't need it: when a direct connection fails, WarpDrop automatically relays through the app itself, with the same end-to-end encryption. Run TURN only if you want to keep transfers peer-to-peer across strict NATs, or to take relay bandwidth off the app server.

### Cloudflare Realtime TURN

No coturn, no open ports. Create a TURN key and let the server mint short-lived credentials:

1. In the Cloudflare dashboard go to **Realtime > TURN Server** and create a key. Save the **key ID** and **secret** (the secret is shown once). From the CLI: `npx cf realtime turn keys create --name production`.
2. Create an API token with **Account Analytics: Read** (My Profile > API Tokens). Note your account ID from the dashboard URL or the account overview.
3. In `.env`:
   ```
   TURN_KEY_ID=<the key id>
   TURN_KEY_API_TOKEN=<the key secret>
   TURN_BUDGET_GB=1000
   CLOUDFLARE_ACCOUNT_ID=<your account id>
   CLOUDFLARE_API_TOKEN=<the analytics token>
   ```
4. `docker compose up -d`
5. Check `/about` shows `TURN server: on`.

The server calls Cloudflare's `generate-ice-servers` endpoint, caches the result for half the credential TTL, and gives each client the short-lived `iceServers`. Cloudflare lists TURN on UDP/TCP 3478, TLS 5349, and also 443/80 for networks that block the usual ports.

**Egress budget guard.** With `TURN_BUDGET_GB` set, the server polls Cloudflare's TURN analytics every 30 seconds and sums account-wide TURN egress over a rolling 30-day window, matching Cloudflare's 30-day billing period. At 95% of the budget it stops issuing credentials, revokes every credential it issued, and falls back to the built-in relay. It stays off until the older usage falls out of the window. The 5% margin covers the analytics delay and the poll interval: a 1 TB budget stops at 950 GB, leaving room for roughly a minute of traffic even at multi-gigabit speeds. If the budget is set but the account ID or analytics token is missing, Cloudflare TURN is disabled and an error is logged rather than running unmetered. `TURN_BUDGET_GB=0` disables the guard.

This is best-effort, not a Cloudflare-side hard cap: Cloudflare has no spending limit for Realtime TURN, analytics can lag about 30 seconds, and traffic already in flight can briefly exceed the threshold before the revoke takes effect. A graceful shutdown revokes everything, but after a crash the previous process's credentials remain valid until their TTL (24 hours by default). The margin makes an overage very unlikely, but only not using Cloudflare TURN guarantees none.

Pricing: 1 TB/month free (shared with Cloudflare's SFU), then $0.05/GB egress; STUN is free. With Turnstile enabled, a browser gets TURN credentials from `/api/config` only after passing the challenge; a native client (no `Origin`, or `NATIVE_TOKEN`) can still mint them, as can the built-in relay. The cache limits API calls, not relay usage; watch the Cloudflare analytics if the instance is public.

If an unexpected bill is unacceptable, do not set `TURN_KEY_ID`/`TURN_KEY_API_TOKEN`: leave the built-in relay on (`RELAY=on`, the default) and strict NATs are handled through your own server instead.

Cloudflare wins if both it and coturn are configured.

### Self-hosted coturn

1. Pick a secret: `openssl rand -hex 32`.
2. In `.env`:
   ```
   TURN_SECRET=<the secret>
   TURN_REALM=turn.example.com
   TURN_EXTERNAL_IP=203.0.113.10                    # the server's public IP
   TURN_URLS=turn:turn.example.com:3478?transport=udp,turn:turn.example.com:3478?transport=tcp
   ```
3. Open **3478 (TCP and UDP)** and **49160-49200 (UDP)** in your firewall, and point `turn.example.com` at the server.
4. `docker compose --profile turn up -d`

There are no static TURN users. The app hands every client a **time-limited credential** (24 hours) derived from `TURN_SECRET`, so nothing secret ships in the web bundle.

The shipped `deploy/turnserver.conf` is hardened and was tested against a real coturn: the relay **refuses to connect to private, loopback, link-local (including cloud metadata `169.254.169.254`) and CGNAT addresses**, so a TURN credential can't be used to reach your internal network. It also caps concurrent allocations (100), allocations per user (12) and per-session speed (100 Mbit/s). Wrong or expired credentials are rejected. `docker compose --profile turn up` refuses to start without `TURN_SECRET`, `TURN_REALM` and `TURN_EXTERNAL_IP`.

TLS (`turns:` on 5349) is off by default because it needs certificates. To enable it, mount your certificate and key, remove `no-tls`/`no-dtls` from `deploy/turnserver.conf`, and add `cert=` and `pkey=` lines.

## 5. Updating

```bash
docker compose pull && docker compose up -d
```

v2 is not compatible with v1: update the server and the CLI together.

## Troubleshooting

- **Transfers connect but never move / "WebSocket disconnects immediately"**: the proxy isn't forwarding upgrade headers on `/ws` and `/relay/`.
- **`rate_limited` for everyone**: many users behind one IP (raise `RATE_LIMIT_SCALE`), or `TRUSTED_PROXIES` doesn't match your proxy so all users look like one.
- **"A direct connection could not be made and the relay is disabled"**: you set `RELAY=off` and the peers need relaying. Re-enable it or add TURN.
- **Works on Wi-Fi, fails on mobile data**: that's what the relay (on by default) and TURN are for. Check `/api/config` shows `"relay":true`.
- **Browser console shows `Content Security Policy` errors**: something in front is rewriting responses or stripping headers. The app sets its own CSP; don't override it.
- **Downloads of large files fail in Safari**: Safari buffers in memory; use Chrome, Firefox, Edge or the CLI.
- **`connection refused` from your proxy on a different host**: the ports bind to `127.0.0.1` only. If the proxy lives elsewhere, change the `ports:` mapping and firewall it so only the proxy can reach it, and set `TRUSTED_PROXIES` to the proxy's address.
- **Logs**: structured JSON on stdout (`docker compose logs warpdrop`). Room codes and secrets are never logged.
