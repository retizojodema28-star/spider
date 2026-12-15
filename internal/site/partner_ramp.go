package site

import (
	"net"
	"net/url"
	"regexp"
	"sort"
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

	// 三档外链词阶梯切档边界（与建站后台 TieredSupportAnchorMix 严格保持 100% 一致）：
	// - 第一档：第 1~10 条（slot 0..9）   -> 100% 纯核心词
	// - 第二档：第 11~19 条（slot 10..18） -> 60% 纯核心词 + 40% 核心词高转化长尾
	// - 第三档：第 20 条起（slot >= 19）   -> 60% 纯核心词 + 25% 核心词高转化长尾 + 15% 裸域名
	anchorLadderTier1End = 10
	anchorLadderTier2End = 19
)

var (
	partnerRampRemarkPattern = regexp.MustCompile(`(?i)(?:^|[|;,\s])ramp=(\d{1,3})(?:$|[|;,\s])`)
	partnerABModePattern     = regexp.MustCompile(`(?i)(?:^|[|;,\s])ab=(direct|gradual)(?:$|[|;,\s])`)
	partnerPriorLinksPattern = regexp.MustCompile(`(?i)(?:^|[|;,\s])prior=(\d{1,5})(?:$|[|;,\s])`)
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

func parsePartnerPriorLinks(remark string) int {
	if remark == "" {
		return 0
	}
	m := partnerPriorLinksPattern.FindStringSubmatch(remark)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// partnerLadderRank 计算当前源站根域名在该目标站已放行活跃源站集合中的确定性阶梯名次（0-based）。
// 按 partnerRampBucket 升序排列，使得当 ramp 从 60 -> 80 -> 100 扩增新源站时，前排源站名次与锚文本永久锁定不变。
func partnerLadderRank(remark, targetHost, targetURL, currentSourceHost string, activeSourceRoots []string) int {
	curRoot := partnerRampRootDomain(currentSourceHost)
	if curRoot == "" || len(activeSourceRoots) == 0 {
		return 0
	}
	uniq := make(map[string]struct{}, len(activeSourceRoots)+1)
	for _, r := range activeSourceRoots {
		if root := partnerRampRootDomain(r); root != "" {
			if partnerAllowedInMultiMode(remark, targetHost, targetURL, root) {
				uniq[root] = struct{}{}
			}
		}
	}
	uniq[curRoot] = struct{}{}
	if len(uniq) <= 1 {
		return 0
	}
	type rankedRoot struct {
		root   string
		bucket int
		tie    string
	}
	list := make([]rankedRoot, 0, len(uniq))
	for root := range uniq {
		list = append(list, rankedRoot{
			root:   root,
			bucket: partnerRampBucket(targetHost, root),
			tie:    sha1Hex(targetHost + "|ladder-tie|" + root),
		})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].bucket != list[j].bucket {
			return list[i].bucket < list[j].bucket
		}
		if list[i].tie != list[j].tie {
			return list[i].tie < list[j].tie
		}
		return list[i].root < list[j].root
	})
	for idx, item := range list {
		if item.root == curRoot {
			return idx
		}
	}
	return 0
}

func formatHighConversionBrandLongAnchor(base, lang string, variantSeed uint64) string {
	switch lang {
	case "id":
		variants := []string{base + " APK", base + " Resmi", "Daftar " + base, base + " Login"}
		return variants[variantSeed%uint64(len(variants))]
	case "vn":
		variants := []string{"Tải " + base, base + " APK", "Link " + base, base + " Chính Thức"}
		return variants[variantSeed%uint64(len(variants))]
	case "pt":
		variants := []string{base + " APK", base + " Oficial", "Baixar " + base, base + " Entrar"}
		return variants[variantSeed%uint64(len(variants))]
	default:
		variants := []string{base + " APK", base + " Official", "Download " + base, base + " App"}
		return variants[variantSeed%uint64(len(variants))]
	}
}

// tieredAnchorForTarget 按四套建站后台统一的三档外链词阶梯规则返回确定性展示锚文本：
// - 第一档（第 1~10 条，slot 0..9）：100% 纯核心词；
// - 第二档（第 11~19 条，slot 10..18）：60% 纯核心词 + 40% 核心词高转化长尾（0% 裸域名）；
// - 第三档（第 20 条起，slot >= 19）：60% 纯核心词 + 25% 核心词高转化长尾 + 15% 裸域名防作弊。
// slot = 备注可选已知外部入链基数 prior=N + 当前源站根域在活跃源站集合中的稳定排序名次。
func tieredAnchorForTarget(baseAnchor, remark, linkLang, pageLang, targetDomain, targetURL, sourceHost string, activeSourceRoots []string, pageHash string) string {
	base := strings.TrimSpace(baseAnchor)
	if base == "" {
		return baseAnchor
	}
	tHost := targetHostForRamp(targetDomain, targetURL)
	slot := parsePartnerPriorLinks(remark) + partnerLadderRank(remark, tHost, targetURL, sourceHost, activeSourceRoots)
	if slot < anchorLadderTier1End {
		return baseAnchor
	}

	seedKey := partnerRampRootDomain(sourceHost)
	if seedKey == "" {
		seedKey = pageHash
	}
	digest := sha1Hex(strings.ToLower(base) + "|" + tHost + "|anchor-ladder-v2|" + seedKey)
	val, _ := strconv.ParseUint(digest[:8], 16, 64)
	bucket := int(val % 100)

	// 第二档与第三档均稳守 60% 纯核心词（bucket 0..59）
	if bucket < 60 {
		return baseAnchor
	}

	// 第三档（slot >= 19）切出 15% 自然裸域名防作弊（bucket 85..99）
	if slot >= anchorLadderTier2End && bucket >= 85 && tHost != "" {
		return tHost
	}

	// 其余桶位（第二档 60..99 共 40%；第三档 60..84 共 25%）输出母语高转化长尾；
	// 若原锚文本已含空格或是裸域名本身则直接回退原词避免重复拼接。
	if strings.Contains(base, " ") || (tHost != "" && strings.EqualFold(base, tHost)) {
		return baseAnchor
	}
	lang := normalizeAnchorVariantLang(linkLang)
	if lang == "" {
		lang = normalizeAnchorVariantLang(pageLang)
	}
	return formatHighConversionBrandLongAnchor(base, lang, val/100)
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

func isTrackablePublicDomain(root string) bool {
	if root == "" || root == "localhost" || net.ParseIP(root) != nil {
		return false
	}
	for _, suffix := range []string{".test", ".invalid", ".localhost", ".example"} {
		if strings.HasSuffix(root, suffix) {
			return false
		}
	}
	return strings.Contains(root, ".")
}

// partnerDomainTracker 在内存中维护近 24 小时活跃的外部合作商根域名与全部公开承载源站根域名。
type partnerDomainTracker struct {
	mu          sync.RWMutex
	partnerSeen map[string]time.Time
	sourceSeen  map[string]time.Time
}

func newPartnerDomainTracker() *partnerDomainTracker {
	return &partnerDomainTracker{
		partnerSeen: make(map[string]time.Time),
		sourceSeen:  make(map[string]time.Time),
	}
}

func recordBoundedDomainMap(m map[string]time.Time, domain string, cutoff, now time.Time) {
	if len(m) >= partnerTrackerMaxEntries {
		for k, ts := range m {
			if ts.Before(cutoff) {
				delete(m, k)
			}
		}
	}
	if len(m) < partnerTrackerMaxEntries {
		m[domain] = now
	}
}

// ObserveAndSnapshot 同时返回：
// 1. activeExternalPartners：通过 ?domain= 接入的外部合作商根域数量（用于 ramp% 多合作商锁域判断）；
// 2. activeSourceRoots：近 24h 全部真实公开承载源站根域列表（涵盖方式 A 直接解析多域名与方式 B ?domain= 嵌入域名，用于计算三档外链词阶梯序号）。
func (t *partnerDomainTracker) ObserveAndSnapshot(requestDomain, entryHost string, now time.Time) (int, []string) {
	if t == nil {
		return 0, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	pRoot := partnerRampRootDomain(requestDomain)
	eRoot := partnerRampRootDomain(entryHost)
	isExternalPartner := isTrackablePublicDomain(pRoot) && pRoot != eRoot
	effectiveSource := pRoot
	if effectiveSource == "" {
		effectiveSource = eRoot
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	cutoff := now.Add(-partnerTrackerTTL)
	if isExternalPartner {
		recordBoundedDomainMap(t.partnerSeen, pRoot, cutoff, now)
	}
	if isTrackablePublicDomain(effectiveSource) {
		recordBoundedDomainMap(t.sourceSeen, effectiveSource, cutoff, now)
	}

	activePartners := 0
	for k, ts := range t.partnerSeen {
		if ts.Before(cutoff) {
			delete(t.partnerSeen, k)
			continue
		}
		activePartners++
	}
	sources := make([]string, 0, len(t.sourceSeen))
	for k, ts := range t.sourceSeen {
		if ts.Before(cutoff) {
			delete(t.sourceSeen, k)
			continue
		}
		sources = append(sources, k)
	}
	sort.Strings(sources)
	return activePartners, sources
}
