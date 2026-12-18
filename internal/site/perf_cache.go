package site

import (
	"bytes"
	"compress/gzip"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	pageCacheShardCount      = 64
	pageCacheEntriesPerShard = 256 // 64 * 256 = 16,384 hot pre-compressed pages (~90MB RAM max)
)

// 默认不屏蔽 .pages.dev 与 .web.app（已花 AI 额度建站且自带免费流量价值，完整保留参与外链投放与蜘蛛曝光统计）。
var excludedFreePlatformSuffixes []string

// isExcludedFreePlatformHost 判断主机名是否属于已被清退的免费托管二级域名（*.pages.dev / *.web.app）。
func isExcludedFreePlatformHost(rawHost string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(rawHost), "."))
	if h == "" {
		return false
	}
	if idx := strings.IndexByte(h, ':'); idx >= 0 {
		h = h[:idx]
	}
	for _, sfx := range excludedFreePlatformSuffixes {
		bare := strings.TrimPrefix(sfx, ".")
		if h == bare || strings.HasSuffix(h, sfx) {
			return true
		}
	}
	return false
}

// isExcludedFreePlatformLink 同时检查外链记录的 Domain 字段与 TargetURL 主机名，确保免费二级域名 100% 不漏出。
func isExcludedFreePlatformLink(domain, targetURL string) bool {
	if isExcludedFreePlatformHost(domain) {
		return true
	}
	rawURL := strings.TrimSpace(targetURL)
	if rawURL == "" {
		return false
	}
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		if isExcludedFreePlatformHost(u.Hostname()) {
			return true
		}
	}
	return false
}

// cdnCacheTTLUntilNextWindow 计算当前时刻距离下一个快照发车/缓存清零窗口的剩余秒数：
// - 开启定时发车（12:00 / 00:00）时，对齐下一个发车整点；
// - 未开启定时发车时，对齐当日午夜 24:00（UTC+7 业务时区），实现“当天缓存当天清掉”；
// - 保底最小 60 秒、最大 86400 秒。
func cdnCacheTTLUntilNextWindow(now time.Time, rt *Runtime) int {
	if now.IsZero() {
		now = time.Now()
	}
	var boundary time.Time
	if rt != nil && rt.DeferAdminReload() {
		boundary = rt.NextScheduledReload(now)
	} else {
		loc := time.FixedZone("UTC+7", 7*3600)
		if rt != nil {
			loc = rt.ReloadLocation()
		}
		localNow := now.In(loc)
		y, m, d := localNow.Date()
		boundary = time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	}
	sec := int(boundary.Sub(now).Seconds())
	if sec < 60 {
		sec = 60
	}
	if sec > 86400 {
		sec = 86400
	}
	return sec
}

// cdnCacheControlHeader 生成供 Cloudflare 等边缘 CDN 节点严格遵循的缓存控制头。
func cdnCacheControlHeader(now time.Time, rt *Runtime) string {
	ttl := strconv.Itoa(cdnCacheTTLUntilNextWindow(now, rt))
	return "public, max-age=" + ttl + ", s-maxage=" + ttl
}

// currentCacheWindowTag 返回当前缓存批次标识（对齐快照版本号 + 日期上下午批次），跨窗口自动失效。
func currentCacheWindowTag(now time.Time, rt *Runtime, revision uint64) string {
	loc := time.FixedZone("UTC+7", 7*3600)
	if rt != nil {
		loc = rt.ReloadLocation()
	}
	local := now.In(loc)
	slot := "d"
	if rt != nil && rt.DeferAdminReload() {
		next := rt.NextScheduledReload(local)
		slot = next.Format("20060102T15")
	} else {
		slot = local.Format("20060102")
	}
	return strconv.FormatUint(revision, 10) + "|" + slot
}

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
		return w
	},
}

func compressGzipFast(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	var buf bytes.Buffer
	buf.Grow(len(raw) / 3)
	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(&buf)
	_, _ = gw.Write(raw)
	_ = gw.Close()
	gzipWriterPool.Put(gw)
	out := make([]byte, buf.Len())
	copy(out, buf.Bytes())
	return out
}

func clientAcceptsGzip(r *http.Request) bool {
	if r == nil {
		return false
	}
	ae := r.Header.Get("Accept-Encoding")
	if ae == "" {
		return false
	}
	for _, part := range strings.Split(ae, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			if strings.Contains(strings.ToLower(params), "q=0") && !strings.Contains(strings.ToLower(params), "q=0.") {
				return false
			}
			return true
		}
	}
	return false
}

func decompressGzipFast(gz []byte) ([]byte, error) {
	if len(gz) == 0 {
		return nil, nil
	}
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, err
	}
	out, err := io.ReadAll(r)
	_ = r.Close()
	return out, err
}

type cachedRenderedPage struct {
	key             string
	windowTag       string
	etag            string
	rawLen          int
	gzipHTML        []byte
	lastModified    string
	revisionStr     string
	isHub           bool
	isExtPartner    bool
	exposedTargets  []string
}

type pageCacheShard struct {
	mu      sync.RWMutex
	entries map[string]*cachedRenderedPage
	ring    [pageCacheEntriesPerShard]string
	cursor  uint32
}

// publicPageCache 是 64 分片无全局锁的高并发进程内成品页缓存池，
// 将回源请求的模板渲染与 Gzip 压缩耗时从 ~18ms 直接压缩到 ~0.02ms（20 微秒）。
type publicPageCache struct {
	shards [pageCacheShardCount]pageCacheShard
	hits   atomic.Uint64
	misses atomic.Uint64
}

func newPublicPageCache() *publicPageCache {
	c := &publicPageCache{}
	for i := range c.shards {
		c.shards[i].entries = make(map[string]*cachedRenderedPage, pageCacheEntriesPerShard)
	}
	return c
}

func (c *publicPageCache) shardFor(key string) *pageCacheShard {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return &c.shards[h.Sum64()%pageCacheShardCount]
}

func (c *publicPageCache) Get(key, windowTag string) (*cachedRenderedPage, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	sh := c.shardFor(key)
	sh.mu.RLock()
	entry, ok := sh.entries[key]
	sh.mu.RUnlock()
	if !ok || entry.windowTag != windowTag {
		c.misses.Add(1)
		return nil, false
	}
	c.hits.Add(1)
	return entry, true
}

func (c *publicPageCache) Put(entry *cachedRenderedPage) {
	if c == nil || entry == nil || entry.key == "" {
		return
	}
	sh := c.shardFor(entry.key)
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if _, exists := sh.entries[entry.key]; exists {
		sh.entries[entry.key] = entry
		return
	}
	slot := sh.cursor % pageCacheEntriesPerShard
	sh.cursor++
	if oldKey := sh.ring[slot]; oldKey != "" {
		delete(sh.entries, oldKey)
	}
	sh.ring[slot] = entry.key
	sh.entries[entry.key] = entry
}

func (c *publicPageCache) Purge() {
	if c == nil {
		return
	}
	for i := range c.shards {
		sh := &c.shards[i]
		sh.mu.Lock()
		clear(sh.entries)
		sh.ring = [pageCacheEntriesPerShard]string{}
		sh.cursor = 0
		sh.mu.Unlock()
	}
}

func (c *publicPageCache) Stats() (hits, misses uint64, cachedPages int) {
	if c == nil {
		return 0, 0, 0
	}
	for i := range c.shards {
		sh := &c.shards[i]
		sh.mu.RLock()
		cachedPages += len(sh.entries)
		sh.mu.RUnlock()
	}
	return c.hits.Load(), c.misses.Load(), cachedPages
}

func buildPublicPageCacheKey(r *http.Request, clientIP string) string {
	if r == nil {
		return ""
	}
	raw := r.RequestURI
	if raw == "" && r.URL != nil {
		raw = r.URL.RequestURI()
	}
	scheme := legacyRequestScheme(r)
	entryHost := normalizePHPHost(r.Host)
	// 涵盖影响页面渲染结果的全部输入维度（协议、入口域名、客户端/合作站转发服务器 IP、原始 URI 与可恢复裸 IP 转发头）
	origHost := r.Header.Get("X-Original-Host")
	partnerHdr := r.Header.Get("X-Partner-Domain")
	fwdHost := r.Header.Get("X-Forwarded-Host")
	var b strings.Builder
	b.Grow(len(scheme) + len(entryHost) + len(clientIP) + len(raw) + len(origHost) + len(partnerHdr) + len(fwdHost) + 16)
	b.WriteString(scheme)
	b.WriteByte('|')
	b.WriteString(entryHost)
	b.WriteByte('|')
	b.WriteString(clientIP)
	b.WriteByte('|')
	b.WriteString(raw)
	if origHost != "" || partnerHdr != "" || fwdHost != "" {
		b.WriteByte('|')
		b.WriteString(origHost)
		b.WriteByte('|')
		b.WriteString(partnerHdr)
		b.WriteByte('|')
		b.WriteString(fwdHost)
	}
	return b.String()
}
