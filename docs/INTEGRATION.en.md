# Link Program: Usage and Integration Guide (fengyun.cfd)

> Applies to production build `d8a214a` (deployed 2026-12-01). Chinese version: [INTEGRATION.zh-CN.md](INTEGRATION.zh-CN.md).

## 1. What it is

A Vietnamese APK app-directory site. Every page carries an "external links" block, and there is a link hub page. All pages are server-rendered HTML. There is no JSON API and no JavaScript embed script.

| Item             | Address                                         |
|------------------|-------------------------------------------------|
| Public site      | `https://fengyun.cfd/`                          |
| Link hub         | `https://fengyun.cfd/link/`                     |
| Admin console    | `https://admin.fengyun.cfd/admin/`              |
| Health check     | `https://fengyun.cfd/healthz`                   |
| Origin server IP | `52.220.19.162` (behind Cloudflare, not public) |

## 2. Pages and link display rules

- **Every path renders a page**: `/`, `/apps`, `/game/xxx` and any unknown path return an app page with HTTP 200. The same "domain + path + query" always renders the same content; changing any of them changes the content.
- **External links block (Liên kết bên ngoài)**: 12 links per page, rotated per page. Data comes from the admin "External links" list. The switch is "Site settings → `show_external_panel`" (now on), and the count is `main_page_external_link_limit`.
- **Link hub `/link/`**: any path containing `link` opens the hub. Each hub page shows 80–120 links plus 6 at the bottom; if the pool has 80 links or fewer, all of them are shown.
- **The admin "Main page external links" list is not rendered anywhere.** Import links into "External links" instead.
- `robots.txt` and `sitemap.xml` return 404. Any other 404 (including missing images) returns the home page with HTTP 200.

## 3. Admin operations

Log in at `https://admin.fengyun.cfd/admin/`. Ask the administrator for an account.

### 3.1 Importing links

Go to "External links → Import". Two formats are accepted, one link per line:

```text
<a href="https://example.com">anchor text</a>
https://example.com,anchor text
```

Notes:

- Use the **append** strategy. "replace" deletes all existing links and every dated snapshot of the hub.
- Links are not filtered by language; all pages share one pool.
- The hub keeps snapshots by import date. Disabling or editing a link in the admin does not update existing snapshots; re-import to refresh the hub.
- Batch endpoint for scripts: `POST /admin/api/sites/links/import` with body `{"type":"external","format":"legacy","strategy":"append","lang":"vn","links":"<multi-line text>"}`. It requires a logged-in session and an `X-CSRF-Token` header.

### 3.2 Common settings

| Menu                    | Purpose                                                                                         |
|-------------------------|-------------------------------------------------------------------------------------------------|
| Site settings           | Default language (`vn`), external links switch `show_external_panel`, links per page            |
| Hub settings            | Hub on/off, trigger keyword (default `link`), links per hub page `external_min`/`external_max`  |
| Domain language binding | Fixes the language (`vn` / `id`) for a domain; overrides the `lan` parameter                    |
| Domain image binding    | Assigns an image directory to a domain                                                          |
| Internal domains        | Network domains for the detail page "subdomain" panel (shown when `show_subdomain_panel` is on) |

## 4. Integration options

There are two ways to integrate a main site, and both can be used at the same time.

### 4.1 Option A: point the domain to our server

Point the main domain (or a subdomain) to our server, and visitors who open that domain get pages rendered by our program.

> Note: once `SEARCH_BOT_ONLY` is on (branch `claude/bot-only-content`, not yet released), only Google/Bing crawlers see page content; people opening these domains directly get a blank page. Use Option B for domains that people must see.

**Register the domain with us first.** The server's nginx currently accepts `fengyun.cfd` only; any other domain would land on a different site. Send us the domain list. We add the domains to nginx and set up certificates, and only then should you switch DNS.

Recommended DNS (domain hosted on Cloudflare):

| Record            | Value           | Proxy             |
|-------------------|-----------------|-------------------|
| `@` (apex)        | `52.220.19.162` | On (orange cloud) |
| `www` (if needed) | CNAME to apex   | On (orange cloud) |

Confirm the SSL mode with us first. Whether the origin certificate covers your domain decides whether Full (strict) can be used.

Notes:

- Content is generated per domain: different domains get different content, and it stays stable over time.
- The program treats names with two dots, such as `www.xxx.com`, as subdomain pages. We recommend redirecting `www` to the apex with a 301.
- Pages are Vietnamese by default. For another language, set a domain language binding in the admin.

### 4.2 Option B: fetch our pages server-side and embed them

Your server requests our page HTML and serves it to visitors as the main content. For the request format, User-Agent rules, `/assets/` forwarding, nginx / PHP examples and error handling, see the standalone **[Embedding Guide](EMBED.en.md)**.

### 4.3 Optional parameters

| Parameter     | Purpose                                                                            |
|---------------|------------------------------------------------------------------------------------|
| `domain`      | Content domain; required for Option B                                              |
| `lan`         | Language: `vn` (default) / `id`; a domain language binding overrides it            |
| `feed=1`      | Shows the recommended sites block (external feed; up to 4 s extra on a cache miss) |
| `recommend=N` | Uses only links with recommend tier N; omitted or `0` uses all links               |
| `path`        | Overrides the content path; normally not needed                                    |

Apart from `feed` and `recommend`, every parameter (including `utm_*`) changes the page content, even a trailing `&`. Send only the parameters you need, and keep the parameter format unchanged once you go live.

## 5. Rate limits and caching (required reading for callers)

- Each source IP is limited to **10 requests/second with a burst of 40**; above that you get 429. With Option B, all of your visitors count against your server's IP.
- We cache pages per day on Cloudflare: each "path + parameters" hits the origin once a day and the cache is cleared daily at 00:00 UTC (07:00 Vietnam time), and cache hits do not count toward the rate limit. You may add your own cache too; keep it to 24 hours or less.
- The server blocks crawler and script requests by UA (403); see section 3 of the Embedding Guide.
- Status codes are not a reliable error signal: unknown paths and missing assets also return the home page with 200. Check the response length and that it contains `<title>`.
- Public pages can be embedded in an iframe, but server-side fetching is better for SEO.

## 6. Onboarding steps

1. Send us the list of domains, and whether each uses Option A or B.
2. Option A: wait for our notice that nginx and certificates are ready, then change DNS.
3. Option B: follow the [Embedding Guide](EMBED.en.md) and go through its checklist.
4. Acceptance test: open 3–5 paths and confirm the external links block (12 per page) and the images display correctly.
