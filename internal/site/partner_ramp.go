package site

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// partnerRampMinMultiDomains 是从「单合作站内页控频模式」自动升级为「跨合作商域名 80/20 硬门控锁域模式」的活跃源站阈值。
	partnerRampMinMultiDomains = 5
	partnerTrackerTTL          = 24 * time.Hour
	partnerTrackerMaxEntries   = 5000
)

var (
	partnerRampRemarkPattern = regexp.MustCompile(`(?i)(?:^|[|;,\s])ramp=(\d{1,3})(?:$|[|;,\s])`)
	partnerABModePattern     = regexp.MustCompile(`(?i)(?:^|[|;,\s])ab=(direct|gradual)(?:$|[|;,\s])`)
)

var multiLabelPublicSuffixes = map[string]bool{
	"co.uk": true, "org.uk": true, "ac.uk": true, "gov.uk": true,
	"com.br": true, "net.br": true, "org.br": true,
	"com.vn": true, "net.vn": true, "org.vn": true,
	"co.id": true, "or.id": true, "ac.id": true, "web.id": true,
	"com.au": true, "co.jp": true, "co.kr": true, "co.th": true, "in.th": true,
	"com.sg": true, "com.my": true, "com.ph": true, "com.mx": true, "com.tr": true,
}

func parsePartnerABMode(remark string) string {
	if remark == "" {
		return ""
	}
	m := partnerABModePattern.FindStringSubmatch(remark)
	if m == nil {
		return ""
	}
	return strings.ToLower(m[1])
}

// parsePartnerRampPct 从外链备注解析允许开放的合作商源站覆盖百分比（10..100）。
// ab=direct 组恒为 100；ab=gradual 组读取 ramp=NN（缺省 60）；无标签历史记录默认 100（向后兼容）。
func parsePartnerRampPct(remark string) int {
	mode := parsePartnerABMode(remark)
	if mode == "direct" {
		return 100
	}
	if remark != "" {
		if m := partnerRampRemarkPattern.FindStringSubmatch(remark); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				if n < 10 {
					return 10
				}
				if n > 100 {
					return 100
				}
				return n
			}
		}
	}
	if mode == "gradual" {
		return 60
	}
	return 100
}

// partnerRampRootDomain 归一化合作商域名到主注册根域，避免 www.partner.co.uk 与 ipv4.partner.co.uk 被误计为两个独立合作站。
func partnerRampRootDomain(rawHost string) string {
	h := strings.TrimSpace(strings.ToLower(rawHost))
	if h == "" {
		return ""
	}
	if strings.Contains(h, "://") {
		if u, err := url.Parse(h); err == nil {
			h = u.Hostname()
		}
	} else if idx := strings.IndexByte(h, ':'); idx >= 0 {
		h = h[:idx]
	}
	h = strings.Trim(h, ".")
	if h == "" {
		return ""
	}
	parts := strings.Split(h, ".")
	if len(parts) <= 2 {
		return h
	}
	lastTwo := parts[len(parts)-2] + "." + parts[len(parts)-1]
	if multiLabelPublicSuffixes[lastTwo] && len(parts) >= 3 {
		return parts[len(parts)-3] + "." + lastTwo
	}
	return lastTwo
}

func targetHostForRamp(domain, targetURL string) string {
	d := strings.TrimSpace(strings.ToLower(domain))
	if d != "" && !strings.Contains(d, "/") {
		return strings.Trim(d, ".")
	}
	if u, err := url.Parse(targetURL); err == nil && u.Hostname() != "" {
		return strings.Trim(strings.ToLower(u.Hostname()), ".")
	}
	return strings.Trim(strings.ToLower(targetURL), "/")
}

// partnerRampBucket 计算目标站与合作商源站根域之间的固定一致性哈希桶（0..99）。
// 当目标站 ramp 从 60 -> 80 -> 100 递增时，已挂载的旧合作商集合严格只增不删。
func partnerRampBucket(targetHost, partnerHost string) int {
	t := strings.TrimSpace(strings.ToLower(targetHost))
	p := partnerRampRootDomain(partnerHost)
	if t == "" || p == "" {
		return 0
	}
	digest := sha1Hex(t + "|partner-firewood-ramp|" + p)
	val, _ := strconv.ParseUint(digest[:8], 16, 64)
	return int(val % 100)
}

func partnerAllowedInMultiMode(remark, targetDomain, targetURL, partnerHost string) bool {
	ramp := parsePartnerRampPct(remark)
	if ramp >= 100 {
		return true
	}
	tHost := targetHostForRamp(targetDomain, targetURL)
	return partnerRampBucket(tHost, partnerHost) < ramp
}

func effectiveWeightWithRamp(baseWeight int, remark string, applySoftRamp bool) float64 {
	w := float64(max(10, min(2000, baseWeight)))
	if !applySoftRamp {
		return w
	}
	ramp := parsePartnerRampPct(remark)
	if ramp >= 100 {
		return w
	}
	scaled := w * float64(ramp) / 100.0
	if scaled < 10.0 {
		return 10.0
	}
	return scaled
}

// variedAnchorForAB 根据 A/B 分组返回最终展示锚文本：
// - A 组（ab=direct）或未标记记录：100% 保持原单一纯品牌锚文本不变；
// - B 组（ab=gradual）：按合作源站根域（无外部源站时回退页面哈希）确定性生成 60% 纯品牌词 + 25% 母语品牌修饰词 + 15% 裸域名，
//   在保持语义精准匹配（不触发 anchorMismatchDemotion）的同时降低 IndexingDocjoinerAnchorPhraseSpamInfo.phraseAnchorSpamFraq。
func variedAnchorForAB(baseAnchor, remark, linkLang, pageLang, targetDomain, targetURL, partnerHost, pageHash string) string {
	base := strings.TrimSpace(baseAnchor)
	if base == "" || parsePartnerABMode(remark) != "gradual" {
		return baseAnchor
	}
	tHost := targetHostForRamp(targetDomain, targetURL)
	seedKey := partnerRampRootDomain(partnerHost)
	if seedKey == "" {
		seedKey = pageHash
	}
	digest := sha1Hex(strings.ToLower(base) + "|" + tHost + "|ab-gradual-anchor|" + seedKey)
	val, _ := strconv.ParseUint(digest[:8], 16, 64)
	bucket := int(val % 100)

	// 60% 主力纯品牌词
	if bucket < 60 {
		return base
	}
	// 15% 自然裸域名（85..99）
	if bucket >= 85 && tHost != "" {
		return tHost
	}
	// 25% 母语品牌修饰短语（60..84）；若原锚文本已是带空格词组或本身就是域名则直接回退原品牌词避免堆叠
	if strings.Contains(base, " ") || (tHost != "" && strings.EqualFold(base, tHost)) {
		return base
	}
	lang := normalizeAnchorVariantLang(linkLang)
	if lang == "" {
		lang = normalizeAnchorVariantLang(pageLang)
	}
	even := (val/100)%2 == 0
	switch lang {
	case "id":
		if even {
			return base + " APK"
		}
		return base + " Resmi"
	case "vn":
		if even {
			return base + " APK"
		}
		return "Tải " + base
	case "pt":
		if even {
			return base + " APK"
		}
		return base + " Oficial"
	default:
		if even {
			return base + " APK"
		}
		return base + " Official"
	}
}

func normalizeAnchorVariantLang(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.HasPrefix(l, "id"):
		return "id"
	case strings.HasPrefix(l, "vn"), strings.HasPrefix(l, "vi"):
		return "vn"
	case strings.HasPrefix(l, "pt"):
		return "pt"
	case strings.HasPrefix(l, "th"):
		return "th"
	case strings.HasPrefix(l, "en"):
		return "en"
	default:
		return ""
	}
}

// partnerDomainTracker 在内存中维护近 24 小时活跃的外部合作商根域名集合。
type partnerDomainTracker struct {
	mu       sync.RWMutex
	lastSeen map[string]time.Time
}

func newPartnerDomainTracker() *partnerDomainTracker {
	return &partnerDomainTracker{
		lastSeen: make(map[string]time.Time),
	}
}

func (t *partnerDomainTracker) ObserveAndCount(requestDomain, entryHost string, now time.Time) int {
	if t == nil {
		return 0
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	pRoot := partnerRampRootDomain(requestDomain)
	eRoot := partnerRampRootDomain(entryHost)
	isExternalPartner := pRoot != "" && pRoot != eRoot && pRoot != "localhost"

	t.mu.Lock()
	defer t.mu.Unlock()

	cutoff := now.Add(-partnerTrackerTTL)
	if isExternalPartner {
		if len(t.lastSeen) >= partnerTrackerMaxEntries {
			for k, ts := range t.lastSeen {
				if ts.Before(cutoff) {
					delete(t.lastSeen, k)
				}
			}
		}
		if len(t.lastSeen) < partnerTrackerMaxEntries {
			t.lastSeen[pRoot] = now
		}
	}
	active := 0
	for k, ts := range t.lastSeen {
		if ts.Before(cutoff) {
			delete(t.lastSeen, k)
			continue
		}
		active++
	}
	return active
}
