# Embedding Guide: Forward Every Request to fengyun.cfd

> Applies to branch `claude/bot-only-content` (with `SEARCH_BOT_ONLY` on; not yet released). Chinese version: [EMBED.zh-CN.md](EMBED.zh-CN.md). Full usage guide: [INTEGRATION.en.md](INTEGRATION.en.md).

## 1. How it works

Your site forwards **every request** to us unchanged, and we decide what to return:

| Visitor                               | Our response                    | What you do                |
|---------------------------------------|---------------------------------|----------------------------|
| Search engine crawler (Google / Bing) | 200 + full page HTML            | Output our content as-is   |
| Anyone else (people, other programs)  | 200 + **empty body**            | Keep showing your own site |
| Assets such as images (`/assets/...`) | 200 + the image (every visitor) | Output it as-is            |

Human visitors keep seeing your original site, while search engines see our content. All detection happens on our side; you do not need to identify crawlers yourself.

## 2. Request requirements

```text
https://fengyun.cfd<the visitor's full path and query>, plus domain=<your-domain>
```

Example: a visitor opens `https://example.com/apps/xyz?page=2`; forward it as `https://fengyun.cfd/apps/xyz?page=2&domain=example.com`.

| Item             | Requirement                                                                              |
|------------------|------------------------------------------------------------------------------------------|
| Path and query   | The visitor's full request URI, unchanged                                                |
| `domain`         | **Required.** Your domain (no port); it decides the page content and the page's `og:url` |
| `User-Agent`     | **Forward the visitor's UA unchanged**; we use it to detect search crawlers              |
| Also recommended | `Accept-Language`, `Referer`                                                             |
| Timeouts         | 3 s to connect, 8 s total; treat a timeout like an empty body                            |

Detection rules:

- Only Google / Bing crawler user agents (Googlebot, Googlebot-Image, AdsBot-Google, bingbot, etc.) get content; everything else gets an empty body.
- curl, python and crawler-style user agents are rejected with 403; handle that the same way as an empty body.
- Empty responses carry a `Vary: User-Agent` header.

## 3. WordPress integration (recommended)

Create `wp-content/mu-plugins/fengyun-proxy.php` with the content below. Must-use plugins load automatically; no activation in the admin is needed:

```php
<?php
/**
 * Plugin Name: fengyun origin forwarding
 * Description: Forwards each request to fengyun.cfd first; outputs a non-empty response, otherwise lets this site render as usual.
 */
if (PHP_SAPI === 'cli' || !function_exists('curl_init')) {
    return;
}
$fy_uri = $_SERVER['REQUEST_URI'] ?? '/';
// Do not forward WordPress's own admin, login, cron and API endpoints
if (preg_match('#^/(wp-admin|wp-login\.php|wp-cron\.php|xmlrpc\.php|wp-json)#', $fy_uri)) {
    return;
}
$fy_host = strtolower(preg_replace('/:\d+$/', '', $_SERVER['HTTP_HOST'] ?? ''));
$fy_url  = 'https://fengyun.cfd' . $fy_uri . (strpos($fy_uri, '?') === false ? '?' : '&') . 'domain=' . rawurlencode($fy_host);
$fy_headers = [];
foreach (['HTTP_ACCEPT_LANGUAGE' => 'Accept-Language', 'HTTP_REFERER' => 'Referer'] as $fy_key => $fy_name) {
    if (!empty($_SERVER[$fy_key])) {
        $fy_headers[] = $fy_name . ': ' . $_SERVER[$fy_key];
    }
}
$fy_ch = curl_init($fy_url);
curl_setopt_array($fy_ch, [
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_CONNECTTIMEOUT => 3,
    CURLOPT_TIMEOUT        => 8,
    CURLOPT_USERAGENT      => $_SERVER['HTTP_USER_AGENT'] ?? '',   // forward the visitor's UA unchanged
    CURLOPT_HTTPHEADER     => $fy_headers,
]);
$fy_body = curl_exec($fy_ch);
$fy_code = (int) curl_getinfo($fy_ch, CURLINFO_RESPONSE_CODE);
$fy_type = (string) curl_getinfo($fy_ch, CURLINFO_CONTENT_TYPE);
curl_close($fy_ch);
if ($fy_code === 200 && is_string($fy_body) && $fy_body !== '') {
    header('Content-Type: ' . ($fy_type !== '' ? $fy_type : 'text/html; charset=utf-8'));
    header('Vary: User-Agent');
    echo $fy_body;
    exit;
}
// Empty body, 403, 429, timeout, etc.: do nothing and let WordPress render this site
```

Notes:

- Page-cache plugins (WP Super Cache, W3 Total Cache, etc.) and CDNs must **vary the cache by UA, or not cache these pages**. Otherwise the crawler's page gets served to people, or the other way round.
- For other PHP applications, put the same code at the very top of the entry file (for example `index.php`).

## 4. Fixing image 404s

Images in our pages use relative paths (such as `/assets/samples/xxx.png`), so visitors' browsers request `https://your-domain/assets/...`. Your server must hand `/assets/` to us:

1. **With the mu-plugin above**: `/assets/` requests reach WordPress, and the plugin forwards them to us and outputs the image.
2. **If nginx has a separate rule for image extensions** (for example `location ~* \.(png|jpg|css|js)$ { try_files $uri =404; }`), image requests never reach PHP and still return 404. Add this **before** that rule:

```nginx
location ^~ /assets/ {
    proxy_pass https://fengyun.cfd;
    proxy_ssl_server_name on;
    proxy_set_header Host fengyun.cfd;
    proxy_connect_timeout 3s;
    proxy_read_timeout 8s;
}
```

Whenever case 2 applies, add this nginx block; images are also served faster this way. Afterwards, `https://your-domain/assets/samples/monoposto-icon.png` should return 200 with the image.

## 5. Verification

```bash
# 1. Search crawler: should return our page (has a <title>)
curl -sS -A 'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)' https://your-domain/ | grep -o '<title>[^<]*'
# 2. Normal browser: should show your own site
curl -sS -A 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36' https://your-domain/ | grep -o '<title>[^<]*'
# 3. Image: should return 200 image/png
curl -sS -o /dev/null -w '%{http_code} %{content_type}\n' https://your-domain/assets/samples/monoposto-icon.png
```

## 6. Rate limits and caching

- Our origin limits each source IP to 10 requests/second (burst 40) and returns 429 above that. With the code above, a 429 falls back to your own page.
- Crawler pages and images are cached on our Cloudflare per day and cleared daily at 00:00 UTC; the empty responses for people are not cached.
