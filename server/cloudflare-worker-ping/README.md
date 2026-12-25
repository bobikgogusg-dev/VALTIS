# VALTIS Custom Cloudflare Worker Ping Endpoint

A minimal zero-dependency Cloudflare Worker for honest proxy latency and availability checks in **VALTIS v1.2.0+** (`custom_cloudflare` mode, Top #5).

## Why Use Your Own Cloudflare Worker?

1. **Zero false positives:** Returns a strict `HTTP 204 No Content` with `Cache-Control: no-store` and no redirects. Captive portals or ISP block pages returning `302` or `403` fail immediately.
2. **Global Anycast routing:** Reaches the closest Cloudflare edge POP to your exit VPN server (Frankfurt, Amsterdam, Stockholm, Warsaw, Helsinki, etc.), measuring real tunnel latency without hitting rate limits on public Google/Cloudflare URLs.
3. **Optional POP trace:** Calling `/trace` returns `colo=FRA` / `loc=DE` in plain text, compatible with VALTIS Cloudflare Trace parsing.
4. **Free tier:** Cloudflare Workers Free includes 100,000 requests/day with no VPS required.

## 1-Minute Deploy

1. Open [Cloudflare Dashboard -> Workers & Pages](https://dash.cloudflare.com/) and create a new Worker (e.g., `valtis-ping`).
2. Paste the contents of [`worker.js`](./worker.js) and click **Deploy**.
3. Copy your Worker URL, for example:
   - `https://valtis-ping.your-subdomain.workers.dev/204` (fastest zero-byte 204 check)
   - `https://valtis-ping.your-subdomain.workers.dev/trace` (returns `colo` POP tag)
4. Open **VALTIS -> Настройки -> Пинг и пробы**:
   - Select mode **Свой Cloudflare Worker / Custom URL** (or **Топ #5 · Свой CF** in the main toolbar).
   - Paste your Worker URL into **Свой Cloudflare Worker URL (Топ #5)**.
5. Providers can also push `customPingUrl` globally via remote provider config.

## CLI Deploy (Wrangler)

```bash
npx wrangler deploy worker.js --name valtis-ping --compatibility-date 2026-01-01
```
