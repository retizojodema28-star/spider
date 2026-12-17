# 嵌入式接入文档：整请求转发到 fengyun.cfd

> 适用版本：分支 `claude/bot-only-content`（开启 `SEARCH_BOT_ONLY`，尚未发布）。英文版见 [EMBED.en.md](EMBED.en.md)，完整使用文档见 [INTEGRATION.zh-CN.md](INTEGRATION.zh-CN.md)。

## 1. 工作方式

合作方网站把**每一个请求**原样转发给我们，由我们决定返回什么：

| 访问者                   | 我们的返回           | 合作方的处理      |
|-----------------------|-----------------|-------------|
| 搜索引擎蜘蛛（Google / Bing） | 200 + 完整页面 HTML | 直接输出我们的内容   |
| 其他访客（真人、其他程序）         | 200 + **空正文**   | 继续显示你们自己的网站 |
| 图片等资源（`/assets/...`）  | 200 + 图片（所有访客）  | 直接输出        |

所以真人访客看到的仍是你们原来的网站，搜索引擎看到的是我们的内容；判断全部在我们这边完成，你们不需要自己识别蜘蛛。

## 2. 请求要求

```text
https://fengyun.cfd<访客请求的完整路径和参数>，再追加 domain=<你们的域名>
```

例：访客访问 `https://example.com/apps/xyz?page=2`，转发为 `https://fengyun.cfd/apps/xyz?page=2&domain=example.com`。

| 项目           | 要求                                      |
|--------------|-----------------------------------------|
| 路径和参数        | 访客请求的完整 URI，原样保留                        |
| `domain`     | **必填**，你们的域名（不带端口），决定页面内容和页面中的 `og:url` |
| `User-Agent` | **必须原样转发访客的 UA**，我们靠它判断是否为搜索蜘蛛          |
| 建议同时转发       | `Accept-Language`、`Referer`             |
| 超时           | 连接 3 秒、总计 8 秒；超时按“空正文”处理                |

判断规则：

- 我们只认 Google / Bing 系蜘蛛的 UA（Googlebot、Googlebot-Image、AdsBot-Google、bingbot 等），其他一律返回空正文。
- curl、python、爬虫类 UA 会被直接返回 403，同样按“空正文”处理即可。
- 返回空正文时带 `Vary: User-Agent` 响应头。

## 3. WordPress 接入（推荐）

新建文件 `wp-content/mu-plugins/fengyun-proxy.php`，内容如下。必用插件（mu-plugins）会自动启用，不需要在后台激活：

```php
<?php
/**
 * Plugin Name: fengyun 源站转发
 * Description: 每个请求先转发给 fengyun.cfd；返回非空内容就直接输出，返回空内容就继续显示本站。
 */
if (PHP_SAPI === 'cli' || !function_exists('curl_init')) {
    return;
}
$fy_uri = $_SERVER['REQUEST_URI'] ?? '/';
// WordPress 自己的后台、登录、定时任务和接口不转发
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
if (!empty($_SERVER['REMOTE_ADDR'])) {
    $fy_headers[] = 'X-Forwarded-Client-IP: ' . $_SERVER['REMOTE_ADDR'];
}
$fy_ch = curl_init($fy_url);
curl_setopt_array($fy_ch, [
    CURLOPT_RETURNTRANSFER => true,
    CURLOPT_CONNECTTIMEOUT => 3,
    CURLOPT_TIMEOUT        => 8,
    CURLOPT_USERAGENT      => $_SERVER['HTTP_USER_AGENT'] ?? '',   // 原样转发访客 UA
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
// 空正文、403、429、超时等：什么都不做，WordPress 继续显示本站页面
```

注意：

- 页面缓存插件（WP Super Cache、W3 Total Cache 等）和 CDN 必须**按 UA 区分缓存，或者不缓存这些页面**，否则会把蜘蛛看到的页面缓存给真人访客，或者反过来。
- 其他 PHP 程序可以把同一段代码放在入口文件（如 `index.php`）的最前面。

## 4. 图片 404 的解决

页面中的图片是相对路径（如 `/assets/samples/xxx.png`），访客浏览器会请求 `https://你们的域名/assets/...`，所以你们的服务器必须把 `/assets/` 交给我们处理：

1. **用了上面的 mu-plugin**：`/assets/` 请求会进入 WordPress，插件会转发给我们并输出图片。
2. **如果 nginx 对图片后缀有单独规则**（例如 `location ~* \.(png|jpg|css|js)$ { try_files $uri =404; }`），图片请求到不了 PHP，仍然会 404。请在该规则**之前**加上：

```nginx
location ^~ /assets/ {
    proxy_pass https://fengyun.cfd;
    proxy_ssl_server_name on;
    proxy_set_header Host fengyun.cfd;
    proxy_connect_timeout 3s;
    proxy_read_timeout 8s;
}
```

只要对方站点存在第 2 种情况的规则，就推荐直接加这段 nginx 配置，图片会走得更快。配置后访问 `https://你们的域名/assets/samples/monoposto-icon.png`，应返回 200 和图片。

## 5. 验证方法

```bash
# 1. 搜索蜘蛛：应返回我们的页面（有 <title>）
curl -sS -A 'Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)' https://你们的域名/ | grep -o '<title>[^<]*'
# 2. 普通浏览器：应显示你们自己的网站
curl -sS -A 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36' https://你们的域名/ | grep -o '<title>[^<]*'
# 3. 图片：应返回 200 image/png
curl -sS -o /dev/null -w '%{http_code} %{content_type}\n' https://你们的域名/assets/samples/monoposto-icon.png
```

## 6. 限速与缓存

- 我们的源站对每个来源 IP 限速 10 次/秒（突发 40 次），超出返回 429。按上面的代码处理，429 会回落到你们自己的页面。
- 搜索蜘蛛的页面和图片在我们的 Cloudflare 上按日期缓存，每天 UTC 0 点清空；真人访客的空响应不缓存。
