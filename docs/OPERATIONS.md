# 运行与架构说明

## 交付范围

一期包含公开页面、中文管理后台、后台 API、语言数据刷新 Worker、本地图片和 MySQL 持久化。默认语言为越南语：未带 `lan` 参数且域名未绑定语言时输出越南语页面，`<html lang>`、`hreflang` 为 `vi-VN`，`og:locale` 为 `vi_VN`；印尼语仍可通过 `lan=id` 或域名绑定使用。

页面中的应用资料、文字和图片来自本地数据或本地资源索引。APK 文件本身不采集、不上传、不代理。外部链接是普通跳转地址，由后台管理并在页面的“相关链接”区域展示。

不启用 Redis、PV/UV/下载统计、组合文章池或外站资料图片采集器；外站采集器属于后续阶段。

## 架构

```text
浏览器 / 搜索爬虫
  ↓
Nginx：Bot 过滤、每 IP 限速、JSON 访问日志
  ↓
Gin 路由与页面控制器
  ↓
页面规则、SEO、链接和模板
  ↓ 读取只读快照
内存 Runtime Snapshot
  ↑ 启动加载 / revision 刷新
MySQL ← 后台 API / Worker
```

Web 启动时迁移数据库、导入必要的中性样例并加载运行时快照。后台修改配置、应用或链接后写入 MySQL，再发布新的快照；公开页面不会在每次请求中查询 MySQL。Worker 独立处理语言数据刷新，任务状态、重试和事件写入 MySQL。

## 页面与资源

- `/`、`/apps`、分类路径：应用目录页。
- `/apps/<slug>`：应用详情页，包含图标、截图、版本资料、关键词和“相关链接”页签。
- `/__preview/`：本地样例查看入口，使用 noindex 预览数据。
- `/assets/...`：本地 CSS、图标和截图。
- `/admin/`：中文管理后台。
- `/robots.txt`、`/sitemap.xml`：明确返回 404；未知普通路径仍按兼容规则生成页面。
- 普通 404 通过 Nginx 内部转到 `/index.php?__apk_home_fallback=1`，最终返回首页内容和 HTTP 200；`robots.txt`、`sitemap.xml` 不参与该兜底。

环境变量 `SEARCH_BOT_ONLY=true`（Compose 生产默认值）时，公开页面只对 User-Agent 属于 Google/Bing 搜索引擎蜘蛛的请求输出内容，名单与 `bot-filter-search-only.conf` 的放行名单一致；其他请求返回 HTTP 200 空正文并带 `Vary: User-Agent`，供合作方回落到自己的页面。同时，对于合作站原生协议与站点结构路径（如 `/ads.txt`、`/app-ads.txt`、`/llms.txt`、`*.xml` 站点地图、`/feed/`、`/?feed=rss2`、`/wp-json` 等），即使来自搜索引擎蜘蛛也同样返回 HTTP 200 空正文直通回落，避免覆盖合作站自身的站点地图与协议文件。`/healthz`、`/health/*`、`/admin` 和 `/assets` 不受影响。`prepare-env.py --preview` 写入 `false`，本地预览仍可用浏览器查看。前置缓存必须按“是否搜索蜘蛛”区分，否则会把空页面缓存给蜘蛛。

详情页图片由本地资源索引提供。缺失图片使用本地样例回退；公开请求不会访问外站图片地址。链接生成遵循既定兼容规则，页面链接使用相对路径或配置的外部完整地址，不写死本机端口。

## Docker

```sh
python3 scripts/prepare-env.py --preview
docker compose -f deployments/docker/docker-compose.yaml up -d --build
docker compose -f deployments/docker/docker-compose.yaml ps
curl -fsS http://127.0.0.1:18082/healthz
```

公开入口由 Nginx 使用宿主机 `18082`，Go Web 仅在 Compose 内部监听 `8080`；Worker 健康检查使用容器内部端口 `8081`；MySQL 不发布宿主机端口。Nginx 对 Google/Bing 搜索爬虫放行，对其他通用爬虫和采集器返回 403，并对每个 IP 使用 `10r/s`、`burst=40` 限速。访问日志写入 `nginx_logs` 卷，记录请求域名、路径、Referer、User-Agent、状态码和耗时。

外部转发工具必须在工程目录之外启动。Go 工程只提供本地 `18082` 端口，由 Nginx 接收入站请求，不保存转发服务端地址、认证信息或外部端口配置。

前置代理或转发工具必须做到三点：保留原始 `Host`、追加 `X-Forwarded-For`、传入 `X-Forwarded-Proto`。Nginx 只信任私网和本机来源的 `X-Forwarded-For`（`set_real_ip_from`），据此还原访客 IP，用于限速、访问日志和传给应用的 `X-Real-IP`。反向代理接入的合作方服务器 IP 要追加到 `set_real_ip_from`，否则该合作方的全部访客会共用一个限速额度。`X-Forwarded-Proto` 会原样传给应用，未传时按 `http` 处理；协议参与页面内容哈希，上线前就要确定。

站点配置（site_key、路由前缀、外链池）、语言和图片绑定按同一顺序解析：先看 `domain` 参数里的域名，没有绑定再看入口 `Host`。

配置 `ADMIN_ORIGIN` 后，`/admin` 只在该域名下提供，其他接入域名访问时按普通 404 处理（Nginx 转为首页兜底）。后台登录按访客 IP 限速：应用只采信私网 Nginx 传来的 `X-Real-IP`。

## 可选推荐内容 Feed

推荐内容地址固定为代码内置的 `https://idsite.vip/feed.php`，不再读取环境变量 `RECOMMEND_FEED_URL`。详情页或 `/link/` 追加 `feed=1` 才会启用，服务端会把当前内容域名和原始请求路径分别作为 `domain`、`path` 查询参数追加到 Feed 地址。

```text
/apps/example?lan=id&feed=1
/link/?lan=id&feed=1
```

Feed 返回的 HTML 片段会经过标签和链接白名单过滤，并在内存中短暂缓存；超时、状态码异常、跨主机重定向或内容过大时，页面主体仍正常返回，仅跳过推荐区块。

- 成功结果缓存 5 分钟，失败结果缓存 30 秒。
- 同一域名加路径的并发请求合并为一次上游请求。
- 上游连续 3 次不可用（网络错误、超时或 5xx）后熔断 30 秒。熔断期间所有页面直接跳过推荐区块，不再等待上游。

## Link Terkait 访问页

`/feed.php` 是独立的“Link Terkait”访问页，参数与上游 Feed 保持一致：

```text
/feed.php?domain=test.com&path=/a/b/c.html&recommend=1
```

- `domain`、`path` 透传给固定上游 Feed，并显示在页面标题和摘要中；
- 不带 `recommend` 时只渲染上游 Feed；
- 带 `recommend` 时用本站 `site_links` 外链替换上游 `Link Terkait` 列表前 N 条：缺省或 `0` 使用全量池，正整数 `N` 只使用 `recommend_tier=N`，最多 `external_link_limit` 条；
- 页面保留上游 Feed 的标题、描述和剩余链接，返回完整 HTML；上游 Feed 超时或失败时回退为本站外链列表。

## 后台操作

后台包括 Hub 设置、站点设置、语言/图片绑定、应用数据、首页与详情页链接、导入预览和语言刷新任务。保存后会刷新内存快照，无需重启服务。外部链接保存目标 URL、锚文本、语言、权重和启用状态等业务字段；公开 `/link/` 页面使用这些数据和按日期保存的外链快照生成聚合页。

外链请求参数 `recommend` 直接筛选 `recommend_tier`：正整数 `N` 只使用 `recommend_tier=N` 的记录（例如 `recommend=2` 只显示 tier 2）。当未传 `recommend`（或 `recommend=0`）时，公开详情页与 `/link/` 聚合页均**自动按当前页面生效语言（`lan`，如 `vn` / `id` / `pt`）优先筛选同语种及未标语种外链**，彻底杜绝印/越跨语种错位占坑；若池内尚无该语种记录则平滑回退全池。筛选发生在稳定排序和数量上限之前，不改变总数口径：详情页仍为 `main_page_external_link_limit`（默认 12），`/link/` 仍使用 `external_min`～`external_max` 加 `bottom_link_count`。

### 外链三档阶梯锚文本与 A/B 阶梯控域协议（`remark` 标签）

公开页面输出外链锚文本时，对全池所有记录统一执行与建站后台一致的**三档外链词阶梯规则**（按 `prior=N` 已知入链基数 + 当前源站根域在活跃源站集合中的一致性哈希次序 `slot`）：

1. **第一档（第 1～10 条，`slot 0..9`）**：`100%` 纯核心词；
2. **第二档（第 11～19 条，`slot 10..18`）**：`60%` 纯核心词 + `40%` 母语高转化长尾（如 `Tải xxx`、`xxx APK`、`xxx Resmi`、`Daftar xxx`），`0%` 裸域名；
3. **第三档（第 20 条起，`slot >= 19`）**：`60%` 纯核心词 + `25%` 母语高转化长尾 + `15%` 裸域名防作弊。

同时，`remark` 备注字段支持可选的合作商源站放量节奏标签：

- `ab=direct`（A 组：直接全源站开放组）：对 `100%` 全部外部合作商源站开放；
- `ab=gradual|ramp=<10..100>`（B 组：合作商源站阶梯放量组）：当近 24 小时活跃外部合作商根域数 `>= 5` 时，按目标域名与合作商根域的一致性哈希桶（`0..99`）严格筛选 `bucket < ramp` 的源站展示，使得 `ramp` 从 `60 -> 80 -> 100` 升级时既有源站与前排锚文本只增不改；当活跃合作商 `< 5` 个时，自动退化为按 `weight * ramp / 100` 温和缩放单域内页抽取权重；
- `prior=<N>`（可选跨系统入链累加基数）：当目标站在其他白链渠道已有 `N` 条入链时自动叠加进 `slot` 阶梯计数；
- `dl=</path1,/path2>`（可选已验活核心内页深链）：当目标站存在经站点地图验活的高转化内页时，页面按 `pageHash` 确定性以 **70% 推主站首页 + 30% 推核心内页深链** 输出目标地址。

### 合作源站零打扰安全与 SEO 增益机制

1. **零打扰防泄密与官方爬虫验身**：`SEARCH_BOT_ONLY=true` 下，对搜索引擎蜘蛛响应强制携带 `Cache-Control: private, no-store, no-cache, must-revalidate`（防止下游合作站本地缓存插件将蜘蛛页面误缓存给真人访客），同时通过 `CDN-Cache-Control: public, max-age=21600` 保持 Cloudflare 边缘 6 小时新鲜缓存；对直连入口或显式携带 `X-Forwarded-Client-IP` 的请求校验 Google/Bing 官方机房网段并拦截夹带扫描器特征的伪造 UA。
2. **裸 IP 节点自残标签抑制与同国语种纠偏**：当合作站误将 `domain=` 传为裸服务器 IP 时自动抑制指向裸 IP 的 `<link rel="canonical">` 与 `og:url`；对 `.ac.id / .sch.id / .or.id` 等强国别合作站自动对齐本土语种并赋予爬坡站及云平台站 `2.8x` 抽取助推权重；后台 `domain_bindings` 的 `remark` 支持 `tier=1..4` 静默定向分流（含原生 `pt-BR` 巴西葡语语言包）。
3. **首屏正文嵌链、聚合页去重、2 层虚拟专题内链与每日活水**：详情页将前排高权外链提拔入首屏正文自然段落、聚合页消除顶部正文与下方列表同页重复；外部合作站生成深度严格 `<= 2` 层的纯蜘蛛虚拟专题内链、按主域名切换 4 套差异化 HTML 语义骨架，并在保持 80% 主体与 70% 主力外链稳定的同时，按天微调 20% 动态摘要与 30% 每日新站轮换槽位。

## 检查命令

```sh
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go build ./cmd/site ./cmd/worker
go mod verify
go mod tidy -diff
```

后台和 Worker 验收脚本只能指向独立的临时 Compose 实例，不能指向本地预览端口。



## 10 亿级蜘蛛承载架构（零合作方改动版）运维配置

### 1. 每日 12:00 / 00:00 定时发车环境变量
生产容器（`deployments/docker/docker-compose.yaml`）默认启用：
- `SCHEDULED_RELOAD_ONLY=true`：后台逐条或批量录入外链只入库排队，不重刷前台蜘蛛内存快照、不引发缓存雪崩；
- `RELOAD_HOURS=0,12`：每天午夜 `00:00` 与中午 `12:00` 准点一次性发车切换前台内存快照并清空旧批次内存成品池；
- `RELOAD_TZ=UTC+7`：业务发车时区；
- 管理接口：
  - `GET /admin/api/runtime/schedule`：查看当前生效版本号、数据库排队版本号及下一次发车时刻；
  - `POST /admin/api/runtime/reload`：紧急手动立即发车刷新；
  - `GET /admin/api/stats/spiders`：零磁盘 IO 实时查看谷歌移动/桌面蜘蛛量、内存成品页缓存命中率、Top 50 合作站与待唤醒沉睡合作站。

### 2. Cloudflare 边缘两道关卡规则（非蜘蛛 0.005s 边缘直返 + 当日/当班缓存）
合作方无需修改任何代码：
1. **边缘直接返回空 200（拦截约 70% 非搜索引擎真人转发流量，零回源）**：
   - 在 Cloudflare -> **Security -> WAF -> Custom rules**（或 **Workers Routes**）对公开页面（排除 `/admin*`、`/healthz`）匹配非搜索引擎 UA：
     - 条件：`not http.request.uri.path starts_with "/admin" and not http.request.uri.path eq "/healthz" and not lower(http.user_agent) contains "googlebot" and not lower(http.user_agent) contains "google-inspectiontool" and not lower(http.user_agent) contains "adsbot-google" and not lower(http.user_agent) contains "googleother" and not lower(http.user_agent) contains "bingbot"`
     - 动作（Worker / Custom Response）：直接返回 `HTTP 200` + 空正文（`Content-Type: text/html; charset=utf-8`），合作方 PHP/Nginx 收到 0 字节 `200` 后在 `0.005s` 内无缝回退展示合作站自身原页面。
2. **蜘蛛请求边缘缓存对齐发车窗口（Cache Rules）**：
   - 条件：上述匹配的搜索引擎蜘蛛请求；
   - 动作：**Eligible for cache** -> **Origin Cache Control: On**（自动读取源站返回的 `Cloudflare-CDN-Cache-Control: public, max-age=<距下一个 12:00/00:00 秒数>`），到期准点自动刷新，无需每 30 分钟调 `purge_everything` 清全网缓存。

### 3. 宿主机前置 TLS Nginx 长连接池（仅修改我方服务器，合作方零改动）
宿主机 `/etc/nginx/conf.d/fengyun-cfd.conf` 建议同步配置内部 `upstream` 常驻长连接池指向本地容器端口 `127.0.0.1:18082`：
```nginx
upstream apk_spider_container {
    server 127.0.0.1:18082;
    keepalive 512;
    keepalive_requests 100000;
}
```
并在 `location /` 中启用 `proxy_http_version 1.1; proxy_set_header Connection ""; proxy_pass http://apk_spider_container;`。
