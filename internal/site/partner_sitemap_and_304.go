package site

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

var partnerAPKSitemapPattern = regexp.MustCompile(`(?i)^(?:/([a-z0-9_-]{1,32}))?/apk-sitemap(?:-([1-9]|10))?\.xml$`)

func computePageETag(windowTag, pageHash string, rawLen int) string {
	h := sha1Hex("etag-v1|" + windowTag + "|" + pageHash + "|" + strconv.Itoa(rawLen))
	return `W/"` + h[:16] + `"`
}

func currentSnapshotWindowStart(now time.Time, rt *Runtime) time.Time {
	loc := time.FixedZone("UTC+7", 7*3600)
	if rt != nil {
		loc = rt.ReloadLocation()
	}
	local := now.In(loc)
	y, m, d := local.Date()
	if rt != nil && rt.DeferAdminReload() {
		if local.Hour() >= 12 {
			return time.Date(y, m, d, 12, 0, 0, 0, loc).UTC()
		}
	}
	return time.Date(y, m, d, 0, 0, 0, 0, loc).UTC()
}

// shouldReturnNotModified 判断蜘蛛复抓请求是否满足 HTTP 304 Not Modified 极速零包体响应条件：
// 1) 若携带 If-None-Match 且命中绑定当前 12 小时快照窗口与内容长度的 ETag，100% 安全返回 304；
// 2) 若仅携带 If-Modified-Since，仅当蜘蛛缓存时间晚于页面更新时间且晚于本轮快照发车窗口起点时返回 304，保证每次发车新外链第一时间送达。
func shouldReturnNotModified(r *http.Request, etag, lastModified string, windowStartUTC time.Time) bool {
	if r == nil || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && etag != "" {
		if inm == "*" {
			return true
		}
		cleanTarget := strings.TrimPrefix(etag, "W/")
		for _, part := range strings.Split(inm, ",") {
			cand := strings.TrimSpace(part)
			if cand == etag || strings.TrimPrefix(cand, "W/") == cleanTarget {
				return true
			}
		}
		return false
	}
	if imsRaw := strings.TrimSpace(r.Header.Get("If-Modified-Since")); imsRaw != "" && lastModified != "" {
		imsTime, err1 := http.ParseTime(imsRaw)
		lmTime, err2 := http.ParseTime(lastModified)
		if err1 == nil && err2 == nil {
			if !imsTime.Before(lmTime.Truncate(time.Second)) && !imsTime.Before(windowStartUTC.Truncate(time.Second)) {
				return true
			}
		}
	}
	return false
}

// tryServePartnerDynamicSitemap 为外部合作站提供零冲突、免配置的专属动态 XML 站点地图（/apk-sitemap.xml 及 /_zzasset/apk-sitemap.xml）。
// 绝不触碰 /sitemap.xml 与 /wp-sitemap.xml，避免干扰合作站自身 CMS 的原生地图。
func tryServePartnerDynamicSitemap(c *gin.Context, cfg SiteConfig, snapshot LegacySnapshot, nowUTC time.Time) bool {
	rawPath := c.Request.URL.Path
	m := partnerAPKSitemapPattern.FindStringSubmatch(rawPath)
	if m == nil {
		return false
	}
	req := legacyRequest(c.Request, cfg, snapshot, false)
	if req.Host == "" || req.Host == req.EntryHost || isTestOrInternalHost(req.Host) || isLiteralIPHost(req.Host) {
		return false
	}

	mountPrefix := ""
	if sub := strings.TrimSpace(m[1]); sub != "" {
		// 仅保留合法的合作站挂载子目录前缀（如 _zzasset、ext 等）
		mountPrefix = "/" + sub
	}
	shardNum := 1
	if m[2] != "" {
		if n, err := strconv.Atoi(m[2]); err == nil && n >= 1 && n <= 10 {
			shardNum = n
		}
	}

	// 若转发头或 Referer 中指明了 www. 前缀，保持与合作站真实公开主域名一致
	publicHost := req.Host
	for _, hdr := range []string{"X-Original-Host", "X-Forwarded-Host"} {
		if raw := strings.TrimSpace(c.Request.Header.Get(hdr)); raw != "" {
			first, _, _ := strings.Cut(raw, ",")
			first = strings.ToLower(strings.TrimSpace(first))
			if idx := strings.IndexByte(first, ':'); idx >= 0 {
				first = first[:idx]
			}
			if first == "www."+req.Host {
				publicHost = first
				break
			}
		}
	}
	baseURL := "https://" + publicHost + mountPrefix

	var botHits uint64
	if snapshot.PartnerBotHits > 0 {
		botHits = snapshot.PartnerBotHits
	}
	spec := partnerPageUniverseSpec(req.Host, botHits)
	var vocab []string
	if snapshot.LanguageBank != nil {
		vocab = snapshot.LanguageBank.Words(req.Language, sha1Hex("sitemap-vocab|"+req.Host), 64, 0)
	}
	for _, lk := range snapshot.ExternalLinks {
		if a := slugifyPHP(lk.Title); a != "" && !strings.Contains(a, "link") {
			vocab = append(vocab, a)
		}
	}
	if len(vocab) == 0 {
		vocab = []string{"panduan", "aplikasi", "android"}
	}

	type sitemapURL struct {
		XMLName xml.Name `xml:"url"`
		Loc     string   `xml:"loc"`
		LastMod string   `xml:"lastmod"`
	}
	type urlSet struct {
		XMLName xml.Name     `xml:"urlset"`
		Xmlns   string       `xml:"xmlns,attr"`
		URLs    []sitemapURL `xml:"url"`
	}

	const urlsPerShard = 100
	urls := make([]sitemapURL, 0, urlsPerShard+6)
	todayISO := honestPageTimestamp(nowUTC, sha1Hex(req.Host+"|sitemap"), "/link/", nowUTC.Format("2006-01-02")).Format("2006-01-02")

	if shardNum == 1 {
		urls = append(urls, sitemapURL{Loc: baseURL + "/link/", LastMod: todayISO})
		for d := 0; d < 3; d++ {
			dayStr := nowUTC.AddDate(0, 0, -d).Format("2006-01-02")
			urls = append(urls, sitemapURL{Loc: fmt.Sprintf("%s/link/%s/1", baseURL, dayStr), LastMod: dayStr})
		}
	}

	volCap := max(1, spec.TotalVolumes)
	grpCap := max(1, spec.GroupsPerVol)
	slotCap := max(1, spec.PagesPerGroup)
	baseOffset := (shardNum - 1) * urlsPerShard
	siloPref := "panduan-apk"
	if prefs := topicSiloPrefixes[req.Language]; len(prefs) > 0 {
		siloPref = prefs[0]
	}

	for i := 0; i < urlsPerShard; i++ {
		seq := baseOffset + i
		v := (seq % volCap) + 1
		g := ((seq / 7) % grpCap) + 1
		kw := slugifyPHP(vocab[int(hashUint32(sha1Hex(fmt.Sprintf("%s|sm|%d", req.Host, seq)))%uint32(len(vocab)))])
		if kw == "" || strings.Contains(kw, "link") {
			kw = "android"
		}
		if i < 20 {
			loc := fmt.Sprintf("%s/%s/%s-apk-vol-%d-g%d/", baseURL, siloPref, kw, v, g)
			lm := honestPageTimestamp(nowUTC, sha1Hex(req.Host+"|"+loc), loc, "").Format("2006-01-02")
			urls = append(urls, sitemapURL{Loc: loc, LastMod: lm})
			continue
		}
		pageIdx := ((v - 1) * spec.PagesPerVolume()) + ((g - 1) * slotCap) + ((seq % slotCap) + 1)
		loc := fmt.Sprintf("%s/%s/%s-apk-p-%d/", baseURL, siloPref, kw, pageIdx)
		lm := honestPageTimestamp(nowUTC, sha1Hex(req.Host+"|"+loc), loc, "").Format("2006-01-02")
		urls = append(urls, sitemapURL{Loc: loc, LastMod: lm})
	}

	payload := urlSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	if err := enc.Encode(payload); err != nil {
		return false
	}
	c.Header("Content-Type", "application/xml; charset=utf-8")
	c.Header("X-Robots-Tag", "noindex")
	c.Status(http.StatusOK)
	if c.Request.Method != http.MethodHead {
		_, _ = c.Writer.Write(buf.Bytes())
	}
	return true
}
