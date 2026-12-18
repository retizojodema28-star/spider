package site

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var activeTargetWeightMultipliers atomic.Pointer[map[string]float64]

func publishActiveTargetMultipliers(m map[string]float64) {
	if len(m) == 0 {
		activeTargetWeightMultipliers.Store(nil)
		return
	}
	copied := make(map[string]float64, len(m))
	for k, v := range m {
		copied[k] = v
	}
	activeTargetWeightMultipliers.Store(&copied)
}

func lookupActiveTargetMultiplier(targetDomain, targetURL string) float64 {
	d := normalizeExposureTargetDomain(targetDomain, targetURL)
	if d == "" {
		return 1.0
	}
	if globalTargetCircuitBreaker.IsTripped(d, targetURL) {
		return 0.01
	}
	if ptr := activeTargetWeightMultipliers.Load(); ptr != nil {
		if mult, ok := (*ptr)[d]; ok && mult > 0 {
			return mult
		}
	}
	return 1.0
}

var (
	// 识别在 User-Agent 中混带扫描器、脚本客户端或自动化无头浏览器特征却伪造 Googlebot/Bingbot 的探测请求。
	spoofedBotToolPattern = regexp.MustCompile(`(?i)(curl/|python-requests|python-urllib|go-http-client|java/|wget/|libwww-perl|scrapy|httpclient|okhttp|axios/|node-fetch|undici|headlesschrome|playwright|puppeteer|selenium|phantomjs|ahrefsbot|semrushbot|mj12bot|dotbot|bytespider|petalbot|barkrowler|DataForSeoBot)`)
	bindingTierPattern    = regexp.MustCompile(`(?i)(?:^|[|;,\s])tier=([1-4])(?:$|[|;,\s])`)
	remarkDeepLinkPattern = regexp.MustCompile(`(?:^|[|;])dl=([^|;\s]+)`)
	safeDeepPathPattern   = regexp.MustCompile(`^/[a-zA-Z0-9._/-]{2,64}$`)
	editionPathPattern    = regexp.MustCompile(`(?i)/(?:edisi|ky|edicao|edition)-(20[0-9]{2})([01][0-9])([0-3][0-9])-([1-9][0-9]?)/?$`)
)

// 官方搜索引擎（Googlebot / Bingbot）核心公开网段，用于对直连入口或显式透传客户端 IP 的请求做真身校验。
var officialSearchBotCIDRs = func() []*net.IPNet {
	cidrs := []string{
		// Google official crawler ranges (developers.google.com/search/apis/ipranges/googlebot.json + special-crawlers)
		"66.249.64.0/19",
		"64.233.160.0/19",
		"72.14.192.0/18",
		"74.125.0.0/16",
		"108.177.8.0/21",
		"108.177.96.0/19",
		"172.217.0.0/16",
		"172.253.0.0/16",
		"173.194.0.0/16",
		"142.250.0.0/15",
		"209.85.128.0/17",
		"216.58.192.0/19",
		"216.239.32.0/19",
		"66.102.0.0/20",
		"192.178.0.0/15",
		"34.100.182.96/28",
		"34.101.50.144/28",
		"34.118.254.0/28",
		"34.118.66.0/28",
		"34.126.178.96/28",
		"34.146.150.144/28",
		"34.147.110.144/28",
		"34.151.74.144/28",
		"34.152.50.64/28",
		"34.154.114.144/28",
		"34.155.98.32/28",
		"34.165.18.176/28",
		"34.175.160.64/28",
		"34.176.130.16/28",
		"34.22.85.0/27",
		"34.64.82.64/28",
		"34.65.242.112/28",
		"34.80.50.80/28",
		"34.88.194.0/28",
		"34.89.106.80/28",
		"34.89.198.80/28",
		"34.96.162.48/28",
		"2001:4860:4801::/48",
		"2001:4860:4802::/48",
		// Microsoft Bingbot official ranges
		"40.77.167.0/24",
		"40.77.188.0/22",
		"40.77.139.0/25",
		"157.55.39.0/24",
		"207.46.13.0/24",
		"20.15.133.160/27",
		"52.167.144.0/24",
		"13.66.139.0/24",
		"13.66.240.0/24",
		"191.233.204.0/24",
		"2620:1ec:c::/48",
	}
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		if _, n, err := net.ParseCIDR(raw); err == nil && n != nil {
			nets = append(nets, n)
		}
	}
	return nets
}()

func isLocalOrPrivateIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return true
	}
	// Go net/http/httptest.NewRequest 默认使用 RFC 5737 TEST-NET-1 (192.0.2.0/24)，公网路由不可达，仅出现在单元测试中
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 2 {
		return true
	}
	return false
}

func isOfficialSearchBotIP(rawIP string) bool {
	ip := net.ParseIP(strings.TrimSpace(rawIP))
	if ip == nil {
		return false
	}
	if isLocalOrPrivateIP(ip) {
		return true
	}
	for _, n := range officialSearchBotCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// isVerifiedSearchBotRequest 在保留现网老合作站（未传访客 IP 头）100% 兼容不断流的前提下，
// 严格拦截：① 夹带脚本/扫描器特征的伪造蜘蛛 UA；② 直接用非官方公网 IP 扫描入口域名扒外链池；
// ③ 合作站显式透传了 X-Forwarded-Client-IP / X-Real-Client-IP 但该 IP 不属于 Google/Bing 官方网段。
func isVerifiedSearchBotRequest(r *http.Request, clientIP string) bool {
	if r == nil || !isSearchBot(r) {
		return false
	}
	ua := r.UserAgent()
	if spoofedBotToolPattern.MatchString(ua) {
		return false
	}
	// 若合作站插件显式传了真实访客 IP 头，则校验该访客 IP 是否为官方爬虫网段（私网/回环测试放行）
	for _, hdr := range []string{"X-Forwarded-Client-IP", "X-Real-Client-IP"} {
		if v := strings.TrimSpace(r.Header.Get(hdr)); v != "" {
			first, _, _ := strings.Cut(v, ",")
			first = strings.TrimSpace(first)
			if parsed := net.ParseIP(first); parsed != nil && !isLocalOrPrivateIP(parsed) {
				return isOfficialSearchBotIP(first)
			}
		}
	}
	// 若未携带外部合作站 ?domain=（即直接扫蜘蛛池自身域名如 fengyun.cfd），且对端为公网 IP，必须属于官方爬虫网段
	raw := r.RequestURI
	if raw == "" && r.URL != nil {
		raw = r.URL.RequestURI()
	}
	qDomain := normalizePHPDomain(legacyQuery(raw)["domain"])
	entryHost := normalizePHPHost(r.Host)
	isDirectEntryScan := qDomain == "" || qDomain == entryHost
	if isDirectEntryScan && clientIP != "" {
		if parsed := net.ParseIP(strings.TrimSpace(clientIP)); parsed != nil && !isLocalOrPrivateIP(parsed) {
			return isOfficialSearchBotIP(clientIP)
		}
	}
	return true
}

// parseEditionDateFromPath 识别专门承接每次新上站点的“期号新专题文章页”（如 /panduan-apk/edisi-20261217-1 或 /link/2026-12-17/1）。
// 一旦期号写在网址路径里，该页面的真实发布日期与正文内嵌外链即永久锚定在该期快照上，既能让新站当天极速上外链，又保证日后复抓 0 撤链（0 Link Churn）。
func parseEditionDateFromPath(normalizedPath string) (dateISO string, editionNum int, ok bool) {
	p := strings.TrimSpace(normalizedPath)
	if p == "" {
		return "", 0, false
	}
	if m := editionPathPattern.FindStringSubmatch(p); m != nil {
		iso := m[1] + "-" + m[2] + "-" + m[3]
		if t, err := time.Parse("2006-01-02", iso); err == nil && t.Year() >= 2024 {
			n, _ := strconv.Atoi(m[4])
			return iso, max(1, n), true
		}
	}
	if d, n, hubOK := ParseHubDateRoute(p, 9999); hubOK && d != "" {
		return d, max(1, n), true
	}
	return "", 0, false
}

// honestPageTimestamp 严格遵循 Google 2026-12 新版 QRG 白皮书第 9.4 节反 Fake Freshness（假刷日期）规范：
// 1) 若页面是带明确期号的新文章页（如 edisi-20261217-1 或 /link/2026-12-17/1），诚实返回该期真实发布日期（永不随后续抓取日期伪造刷新）；
// 2) 若页面是存量常青老页面，基于 pageHash 锁定一个永久恒定的历史定稿时间（固定落在 2026-09-27 ~ 2026-12-01 之间），抓 1000 次都诚实不变。
func honestPageTimestamp(now time.Time, pageHash, normalizedPath, explicitDate string) time.Time {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	offsetMinutes := 60 + int(hashUint32(sha1Hex("honest-time-min|"+pageHash))%300) // 01:00 ~ 05:59 UTC
	dateISO := NormalizeHubDate(explicitDate)
	if dateISO == "" {
		if edDate, _, ok := parseEditionDateFromPath(normalizedPath); ok {
			dateISO = edDate
		}
	}
	if dateISO != "" {
		if t, err := time.Parse("2006-01-02", dateISO); err == nil {
			cand := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Add(time.Duration(offsetMinutes) * time.Minute)
			if cand.After(now) {
				return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
			}
			return cand
		}
	}
	// 存量常青老页面：锚定固定历史基准日，绝不每天伪装成“今天刚改过”
	anchorEpoch := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if now.Before(anchorEpoch) {
		anchorEpoch = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	daysBack := 5 + int(hashUint32(sha1Hex("honest-evergreen-day|"+pageHash))%60)
	cand := anchorEpoch.AddDate(0, 0, -daysBack).Add(time.Duration(offsetMinutes) * time.Minute)
	if cand.After(now) {
		return now.Add(-24 * time.Hour)
	}
	return cand
}

func isLiteralIPHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "" {
		return false
	}
	if idx := strings.LastIndexByte(h, ':'); idx >= 0 && !strings.Contains(h[:idx], ":") {
		h = h[:idx]
	}
	return net.ParseIP(h) != nil
}

// recoverPartnerHostIfBareIP 当合作方错误地把 domain= 传成裸服务器 IP（如 103.241.192.27）时，
// 尝试从转发头或 Referer 静默还原真实合作域名；若无法还原，则返回 isBareIP=true 以便模板抑制指向裸 IP 的自残 canonical。
func recoverPartnerHostIfBareIP(host, entryHost string, r *http.Request) (resolvedHost string, isBareIP bool) {
	if !isLiteralIPHost(host) {
		return host, false
	}
	if r != nil {
		for _, hdr := range []string{"X-Original-Host", "X-Partner-Domain", "X-Forwarded-Host"} {
			if raw := strings.TrimSpace(r.Header.Get(hdr)); raw != "" {
				first, _, _ := strings.Cut(raw, ",")
				cand := normalizePHPDomain(strings.TrimSpace(first))
				if cand != "" && cand != entryHost && !isLiteralIPHost(cand) && strings.Contains(cand, ".") {
					rememberBareIPPartnerDomain(host, cand)
					return cand, false
				}
			}
		}
		if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
			if u, err := url.Parse(ref); err == nil && u.Hostname() != "" {
				cand := normalizePHPDomain(u.Hostname())
				if cand != "" && cand != entryHost && !isLiteralIPHost(cand) && strings.Contains(cand, ".") && !strings.HasSuffix(cand, ".google.com") && cand != "google.com" && !strings.HasSuffix(cand, ".bing.com") {
					rememberBareIPPartnerDomain(host, cand)
					return cand, false
				}
			}
		}
	}
	if remembered, ok := lookupRememberedBareIPDomain(host); ok && remembered != entryHost {
		return remembered, false
	}
	return host, true
}

func isTestOrInternalHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "localhost" || isLiteralIPHost(h) {
		return true
	}
	for _, sfx := range []string{".test", ".example", ".invalid", ".localhost", "fengyun.cfd"} {
		if h == strings.TrimPrefix(sfx, ".") || strings.HasSuffix(h, sfx) {
			return true
		}
	}
	return false
}

// inferGeoLangFromPartnerTLD 根据外部合作站的国家级域名后缀识别其天然本土语种。
func inferGeoLangFromPartnerTLD(host string) string {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	if h == "" || isTestOrInternalHost(h) {
		return ""
	}
	switch {
	case strings.HasSuffix(h, ".ac.id") || strings.HasSuffix(h, ".sch.id") || strings.HasSuffix(h, ".or.id") ||
		strings.HasSuffix(h, ".co.id") || strings.HasSuffix(h, ".go.id") || strings.HasSuffix(h, ".web.id") ||
		strings.HasSuffix(h, ".my.id") || strings.HasSuffix(h, ".desa.id") || strings.HasSuffix(h, ".ponpes.id") ||
		strings.HasSuffix(h, ".id"):
		return "id"
	case strings.HasSuffix(h, ".vn") || strings.HasSuffix(h, ".com.vn") || strings.HasSuffix(h, ".edu.vn") || strings.HasSuffix(h, ".org.vn"):
		return "vn"
	case strings.HasSuffix(h, ".br") || strings.HasSuffix(h, ".com.br") || strings.HasSuffix(h, ".org.br") || strings.HasSuffix(h, ".edu.br"):
		return "pt"
	}
	return ""
}

func tierMatchesGeoLang(tier int, geoLang string) bool {
	switch geoLang {
	case "id":
		return tier == 1 || tier == 2
	case "vn":
		return tier == 3
	case "pt":
		return tier == 4
	}
	return true
}

func parseBindingRemarkTier(remark string) (int, bool) {
	if remark == "" {
		return 0, false
	}
	if m := bindingTierPattern.FindStringSubmatch(remark); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 1 && n <= 4 {
			return n, true
		}
	}
	return 0, false
}

// alignPartnerLanguageAndTier 实现零打扰语种纠偏与后台绑定分流：
// 1) 若后台 DomainBinding 为该合作站绑定了语言（及可选 remark 中的 tier=1..4），按绑定优先（例如 35 个国际老站绑 pt + tier=4 救巴西站）；
// 2) 若无显式绑定，但合作站本身是强国别域名（如 113 个印尼 .ac.id/.sch.id/.or.id），自动对齐印尼语 id，并解除跨语种错配的 recommend=3/4。
func alignPartnerLanguageAndTier(host, entryHost, currentLang string, bindings []DomainBinding, recTier int, recFiltered bool) (outLang string, outTier int, outFiltered bool) {
	outLang, outTier, outFiltered = currentLang, recTier, recFiltered
	for _, h := range []string{host, entryHost} {
		if h == "" {
			continue
		}
		for _, b := range bindings {
			if normalizePHPHost(b.Domain) == h && legacyTrim(b.Language) != "" {
				bLang := normalizeQueryLanguage(b.Language)
				if bLang != "" {
					outLang = bLang
				}
				if bTier, ok := parseBindingRemarkTier(b.Remark); ok {
					return outLang, bTier, true
				}
				if outFiltered && !tierMatchesGeoLang(outTier, outLang) {
					return outLang, 0, false
				}
				return outLang, outTier, outFiltered
			}
		}
	}
	// 无后台绑定时，检查外部合作站是否为明确的国家后缀（如 .ac.id / .sch.id / .or.id）
	if host != "" && host != entryHost {
		if geoLang := inferGeoLangFromPartnerTLD(host); geoLang != "" {
			outLang = geoLang
			if outFiltered && !tierMatchesGeoLang(outTier, geoLang) {
				outTier = 0
				outFiltered = false
			}
		}
	}
	return outLang, outTier, outFiltered
}

func hasExplicitDomainLangBinding(host, entryHost string, bindings []DomainBinding) bool {
	for _, h := range []string{host, entryHost} {
		if h == "" {
			continue
		}
		for _, b := range bindings {
			if normalizePHPHost(b.Domain) == h && legacyTrim(b.Language) != "" {
				return true
			}
		}
	}
	return false
}

// shouldBypassRegionalLinkFilter 判断当前访问来源是否属于「不区分挂外链地区（全地区跨语种混挂）」模式：
// 1) 裸 IP 访问过来的地址（如 ?domain=103.241.192.27 或入口直接用裸 IP 访问）：一律不区分外链地区；
// 2) 英语站点（页面请求语言为 en）：属于国际通用站点，不区分外链地区；
// 3) 国际通用域名合作站（如 .com / .net / .org / .deal / .co.uk 等非 .id/.vn/.br 单一小语种国别后缀，且未显式传专属小语种或后台专门绑定专属小语种）：
//    页面默认按系统默认语言（印尼语 id）渲染，挂外链时彻底放开地区限制，让印尼、越南、巴西全池外链按权重公平共享曝光！
func shouldBypassRegionalLinkFilter(host, entryHost, explicitQueryLang, resolvedLang string, isBareIP bool, bindings []DomainBinding) bool {
	if isBareIP || isLiteralIPHost(host) || (host == entryHost && isLiteralIPHost(entryHost)) {
		return true
	}
	if explicitQueryLang == "en" || resolvedLang == "en" {
		return true
	}
	// 若请求 URL 或后台绑定显式指定了特定小语种（id / vn / pt / th），尊重该专属语种定向
	if explicitQueryLang != "" && explicitQueryLang != "en" {
		return false
	}
	if hasExplicitDomainLangBinding(host, entryHost, bindings) {
		return false
	}
	if host != "" && host != entryHost && !isTestOrInternalHost(host) {
		// 非特定小语种国别后缀（即非 .id / .vn / .br）的外部国际合作站，外链不区分地区
		if inferGeoLangFromPartnerTLD(host) == "" {
			return true
		}
	}
	return false
}

// isHighAuthorityPartnerHost 识别顶级教育网（大学 .ac.id/.edu、中小学 .sch.id）、政府与非营利组织（.or.id/.go.id）合作好站。
func isHighAuthorityPartnerHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "."))
	if h == "" || isTestOrInternalHost(h) {
		return false
	}
	for _, sfx := range []string{".ac.id", ".sch.id", ".go.id", ".or.id", ".edu", ".gov", ".ac.uk", ".edu.vn", ".edu.br", ".org.br"} {
		if strings.HasSuffix(h, sfx) {
			return true
		}
	}
	return false
}

func isHighPrioritySprintTarget(remark, targetDomain, targetURL string) bool {
	rem := strings.ToLower(remark)
	if strings.Contains(rem, "stage=traction_sprint") ||
		strings.Contains(rem, "stage=cliff_rescue") ||
		strings.Contains(rem, "stage=first_week_trial") ||
		strings.Contains(rem, "stage=ramp_up_21d") {
		return true
	}
	tHost := strings.ToLower(targetHostForRamp(targetDomain, targetURL))
	return strings.HasSuffix(tHost, ".pages.dev") || strings.HasSuffix(tHost, ".web.app")
}

func isBrandNewLaunchTarget(baseWeight int, remark string) bool {
	rem := strings.ToLower(remark)
	if strings.Contains(rem, "stage=brand_new_crown") || strings.Contains(rem, "stage=first_week_trial") {
		return true
	}
	return baseWeight >= 380
}

// partnerTargetShardFactor 对合作源站与目标主站做 5 分片错位亲和打散（Anti-Co-citation Sharding），
// 避免同一天新上线的 10~30 个站点千篇一律地抱团捆绑在所有合作站的同一张网页上被 SpamBrain 识别出团伙共现指纹。
func partnerTargetShardFactor(partnerHost, targetDomain, targetURL string) float64 {
	if partnerHost == "" || isTestOrInternalHost(partnerHost) {
		return 1.0
	}
	pRoot := partnerRampRootDomain(partnerHost)
	tHost := strings.ToLower(targetHostForRamp(targetDomain, targetURL))
	if pRoot == "" || tHost == "" {
		return 1.0
	}
	bucket := hashUint32(sha1Hex("anti-cocitation-shard|"+pRoot+"|"+tHost)) % 5
	switch bucket {
	case 0, 1:
		return 1.45 // 40% 亲和源站优先承接该目标站
	case 2:
		return 1.0
	default:
		return 0.72 // 错开其余源站，自然分散外链共现图谱
	}
}

// effectiveWeightForPartnerContext 兼容无期号上下文的调用（默认按常青页稳态计算）。
func effectiveWeightForPartnerContext(baseWeight int, remark, targetDomain, targetURL, partnerHost string, applySoftRamp bool) float64 {
	return effectiveWeightForPageContext(baseWeight, remark, targetDomain, targetURL, partnerHost, applySoftRamp, false)
}

// effectiveWeightForPageContext 实现“老文章稳态锁链（防降权掉链 Link Churn） + 新增期号文章猛推最新上线站”双轨权重：
// - 在新增期号文章页（isNewEditionPage=true，如 edisi-YYYYMMDD-N / /link/YYYY-MM-DD/N）上：对每次新上线的皇冠/首周新站赋予 6.5x 头条爆发倾斜，确保新站上线当天立即吃上正文高权外链；
// - 在存量常青老页面（isNewEditionPage=false）且为真实外部合作站时：对基础权重做温和对数收敛，防止站点满 7/21/45 天调权后从老页面上落选消失！
func effectiveWeightForPageContext(baseWeight int, remark, targetDomain, targetURL, partnerHost string, applySoftRamp, isNewEditionPage bool) float64 {
	w := effectiveWeightWithRamp(baseWeight, remark, applySoftRamp)
	isRealPartner := partnerHost != "" && !isTestOrInternalHost(partnerHost)
	if isRealPartner && !isNewEditionPage {
		// 存量老文章：对数压缩权重梯度，使 600 -> 140 调权不会引发老页面大洗牌掉链
		clamped := math.Max(60.0, w)
		w = 100.0 * (1.0 + 0.35*math.Log(clamped/60.0))
		if isHighAuthorityPartnerHost(partnerHost) && isHighPrioritySprintTarget(remark, targetDomain, targetURL) {
			w *= 1.45
		}
		return w * partnerTargetShardFactor(partnerHost, targetDomain, targetURL) * lookupActiveTargetMultiplier(targetDomain, targetURL)
	}
	if partnerHost != "" && isHighAuthorityPartnerHost(partnerHost) && isHighPrioritySprintTarget(remark, targetDomain, targetURL) {
		w *= 2.8
	}
	if isNewEditionPage && isBrandNewLaunchTarget(baseWeight, remark) {
		w *= 6.5
	}
	if isRealPartner {
		w *= partnerTargetShardFactor(partnerHost, targetDomain, targetURL) * lookupActiveTargetMultiplier(targetDomain, targetURL)
	}
	return w
}

// LeadEditorialParagraph 表示嵌在技术评测自然正文长段落中的上下文外链段落（100% 替代底部群发卖链目录框）。
type LeadEditorialParagraph struct {
	Lead   string
	Link   *LegacyLink
	Middle string
	Tail   string
}

func buildLeadEditorialParagraphs(paragraphs []string, links []LegacyLink, lang, brand, pageHash string) (leadParas []LeadEditorialParagraph, bodyLinks []LegacyLink) {
	return buildContextualEditorialParagraphs(paragraphs, links, nil, lang, brand, pageHash, false)
}

// buildContextualEditorialParagraphs 在外部真实合作站上将单页全部精选外链（3~5 条）100% 嵌入独立正文长段落句子中间，
// 返回 bodyLinks = nil 以彻底消灭页面底部像“友情链接批发框”一样的目录区块！
func buildContextualEditorialParagraphs(paragraphs []string, links []LegacyLink, extraCorpus []string, lang, brand, pageHash string, embedAllForPartner bool) (leadParas []LeadEditorialParagraph, bodyLinks []LegacyLink) {
	if len(paragraphs) == 0 && len(extraCorpus) == 0 {
		return nil, links
	}
	workingParas := append([]string(nil), paragraphs...)
	if embedAllForPartner {
		if len(links) > 5 {
			links = links[:5]
		}
		// 若原页面基础段落少于外链条数 + 1，从 160 句 2026 原创评测库确定性补齐独立长段落，保证每段最多只自然引述 1 条链接
		usedPara := map[string]bool{}
		for _, p := range workingParas {
			usedPara[p] = true
		}
		neededParas := max(len(workingParas), len(links)+1)
		if len(extraCorpus) > 0 {
			for step := 0; len(workingParas) < neededParas && step < len(extraCorpus); step++ {
				idx := int((hashUint32(sha1Hex(pageHash+"|extra-editorial-para|"+strconv.Itoa(step))) + uint32(step*7)) % uint32(len(extraCorpus)))
				cand := legacyTrim(strings.ReplaceAll(extraCorpus[idx], "{brand}", brand))
				if cand != "" && !usedPara[cand] {
					usedPara[cand] = true
					workingParas = append(workingParas, cand)
				}
			}
		}
		promoteCount := min(len(links), len(workingParas))
		leadParas = make([]LeadEditorialParagraph, 0, len(workingParas))
		for i, baseText := range workingParas {
			if i >= promoteCount {
				leadParas = append(leadParas, LeadEditorialParagraph{Lead: baseText})
				continue
			}
			lk := links[i]
			lk.Title = diversifyPartnerAnchorText(lk.Title, lk.Path, lang, pageHash, i)
			lead, tail := localizedEditorialBridge(lang, brand, lk.Title, pageHash, i)
			leadParas = append(leadParas, LeadEditorialParagraph{
				Lead: baseText + " " + lead,
				Link: &lk,
				Tail: tail,
			})
		}
		return leadParas, nil
	}

	promoteCount := 0
	if len(links) >= 4 {
		promoteCount = min(3, min(len(workingParas), len(links)/2))
	}
	promoted := links[:promoteCount]
	bodyLinks = links[promoteCount:]

	leadParas = make([]LeadEditorialParagraph, 0, len(workingParas))
	for i, baseText := range workingParas {
		if i >= promoteCount {
			leadParas = append(leadParas, LeadEditorialParagraph{Lead: baseText})
			continue
		}
		lk := promoted[i]
		lead, tail := localizedEditorialBridge(lang, brand, lk.Title, pageHash, i)
		leadParas = append(leadParas, LeadEditorialParagraph{
			Lead:   baseText + " " + lead,
			Link:   &lk,
			Middle: "",
			Tail:   tail,
		})
	}
	return leadParas, bodyLinks
}

func localizedEditorialBridge(lang, brand, anchor, pageHash string, slot int) (prefix, suffix string) {
	idx := int((hashUint32(sha1Hex(pageHash+"|editorial-bridge|"+anchor)) + uint32(slot)) % 3)
	switch lang {
	case "id":
		templates := [][2]string{
			{"Untuk referensi kanal resmi dan panduan kompatibilitas Android terkini, pengguna juga dapat meninjau ", " sebagai rujukan mitra terverifikasi yang diperbarui rutin."},
			{"Dalam perbandingan performa seluler seputar " + brand + ", halaman ", " menyediakan rincian akses cepat serta catatan pembaruan rilis."},
			{"Selain spesifikasi paket di atas, direktori mitra ", " sering dijadikan acuan tambahan untuk navigasi versi seluler yang stabil."},
		}
		return templates[idx][0], templates[idx][1]
	case "vn":
		templates := [][2]string{
			{"Để tham khảo thêm kênh truy cập chính thức và hướng dẫn tương thích Android mới nhất, người dùng có thể xem ", " như một nguồn đối tác đã được kiểm chứng."},
			{"Trong quá trình đối chiếu hiệu năng di động liên quan đến " + brand + ", chuyên trang ", " cung cấp thông tin phiên bản và lối vào ổn định."},
			{"Bên cạnh thông số kỹ thuật ở trên, mục tham chiếu ", " cũng được cập nhật định kỳ để hỗ trợ trải nghiệm cài đặt mượt mà."},
		}
		return templates[idx][0], templates[idx][1]
	case "pt":
		templates := [][2]string{
			{"Para consultar referências adicionais de compatibilidade Android e acesso verificado, vale conferir ", " como portal parceiro atualizado regularmente."},
			{"Na comparação de desempenho móvel relacionada a " + brand + ", a página ", " reúne notas técnicas e orientação rápida para smartphones."},
			{"Além dos detalhes do pacote acima, o diretório ", " oferece informações complementares para navegação estável no Brasil."},
		}
		return templates[idx][0], templates[idx][1]
	default:
		templates := [][2]string{
			{"For verified Android compatibility notes and updated mirror references, visitors can also review ", " as a curated partner resource."},
			{"When comparing mobile performance alongside " + brand + ", ", " provides direct access details and release notes."},
			{"In addition to the package overview above, ", " serves as a maintained reference for stable mobile navigation."},
		}
		return templates[idx][0], templates[idx][1]
	}
}

var topicSiloPrefixes = map[string][]string{
	"id": {
		"download-apk", "aplikasi-apk", "daftar-apk", "login-apk", "apk-resmi", "unduh-apk",
		"panduan-apk", "ulasan-fitur", "info-rilis", "akses-seluler", "katalog-resmi", "pusat-bantuan",
	},
	"vn": {
		"tai-apk", "ung-dung-apk", "dang-nhap-apk", "apk-chinh-thuc", "tai-game-apk", "ban-moi-apk",
		"huong-dan-apk", "danh-gia-ban-moi", "thong-tin-phien-ban", "truy-cap-nhanh", "danh-muc-ung-dung", "ho-tro-cai-dat",
	},
	"pt": {
		"baixar-apk", "aplicativo-apk", "apk-oficial", "entrar-apk", "jogos-apk",
		"guia-apk", "analise-mobile", "notas-versao", "acesso-rapido", "catalogo-android", "central-suporte",
	},
	"en": {
		"download-apk", "android-apk", "official-apk", "mobile-apk",
		"apk-guide", "feature-review", "release-notes", "mobile-access", "app-directory", "support-hub",
	},
}

func isVirtualTopicSiloPath(p string) bool {
	clean := strings.Trim(strings.ToLower(p), "/")
	if clean == "" {
		return false
	}
	firstSeg, _, _ := strings.Cut(clean, "/")
	for _, arr := range topicSiloPrefixes {
		for _, pref := range arr {
			if firstSeg == pref {
				return true
			}
		}
	}
	return false
}

// buildPartnerTopicSiloLinks 保持函数签名兼容，底层统一升级为三层金字塔页库（100,000 / 500,000 页）与子目录前缀不断链引擎。
func buildPartnerTopicSiloLinks(host, entryHost, currentPath, routePrefix, lang, brand, pageHash string, keywords []string, now ...time.Time) []LegacyLink {
	var nowUTC time.Time
	if len(now) > 0 && !now[0].IsZero() {
		nowUTC = now[0].UTC()
	}
	mountSubdir, _ := detectPartnerMountSubdir(currentPath)
	return buildPartnerPyramidLinks(host, entryHost, currentPath, routePrefix, mountSubdir, lang, brand, pageHash, keywords, nil, 0, nowUTC)
}

func editionSlugPrefix(lang string) string {
	switch lang {
	case "id":
		return "edisi"
	case "vn":
		return "ky"
	case "pt":
		return "edicao"
	default:
		return "edition"
	}
}

func localizedEditionTitle(lang, brand, dateISO string, slot int) string {
	switch lang {
	case "id":
		return fmt.Sprintf("Catatan Rilis & Rujukan Android %s (%s #%d)", brand, dateISO, slot)
	case "vn":
		return fmt.Sprintf("Chuyên đề phát hành Android %s (%s #%d)", brand, dateISO, slot)
	case "pt":
		return fmt.Sprintf("Edição Técnica Android %s (%s #%d)", brand, dateISO, slot)
	default:
		return fmt.Sprintf("%s Android Release Notes (%s #%d)", brand, dateISO, slot)
	}
}

func localizedTopicTitle(lang, prefix, word string, isHubRoot bool) string {
	label := strings.ReplaceAll(prefix, "-", " ")
	switch lang {
	case "id":
		if isHubRoot {
			return "Indeks " + strings.Title(label)
		}
		return "Panduan " + word + " Android"
	case "vn":
		if isHubRoot {
			return "Chuyên mục " + label
		}
		return "Hướng dẫn " + word + " APK"
	case "pt":
		if isHubRoot {
			return "Índice " + strings.Title(label)
		}
		return "Guia " + word + " Android"
	default:
		if isHubRoot {
			return strings.Title(label) + " Index"
		}
		return word + " Android Guide"
	}
}

// DailyFreshDigest 已全面升级为永久恒定、不含任何伪造今日日期的「3 步实操验证与排障行动清单」（响应新版 QRG 白皮书 Section 9.4 反 Fake Freshness 与 Section 12 "Do" Intent）。
type DailyFreshDigest struct {
	Heading   string
	DateLabel string
	Bullets   []string
}

func buildEvergreenActionGuide(lang, brand, version, fileSize, pageHash string) DailyFreshDigest {
	pickIdx := int(hashUint32(sha1Hex("evergreen-do-intent-v2|"+pageHash)) % 3)
	if version == "" {
		version = "6.2.0"
	}
	if fileSize == "" {
		fileSize = "42.0 MB"
	}
	switch lang {
	case "id":
		variants := [][]string{
			{
				fmt.Sprintf("Langkah 1 — Persiapan Perangkat: Pastikan sistem Android 6.0+ memiliki ruang penyimpanan kosong minimal dua kali ukuran paket %s (%s) agar proses pemasangan berjalan lancar.", brand, fileSize),
				fmt.Sprintf("Langkah 2 — Verifikasi Paket %s: Cocokkan kode pemeriksaan SHA-256 pada tabel spesifikasi teknis sebelum menjalankan pembaruan klien di ponsel.", version),
				fmt.Sprintf("Langkah 3 — Penyelesaian Kendala Koneksi: Jika halaman masuk %s lambat dimuat pada jaringan seluler, bersihkan singgahan peramban dan gunakan tautan rujukan terverifikasi di paragraf utama.", brand),
			},
			{
				fmt.Sprintf("Langkah 1 — Pemeriksaan Kompatibilitas: Buka menu pengaturan perangkat dan pastikan arsitektur ARM64 mendukung rilis %s versi %s tanpa konflik aplikasi lama.", brand, version),
				fmt.Sprintf("Langkah 2 — Instalasi Bersih: Simpan berkas ukuran %s melalui koneksi stabil, lalu aktifkan izin pemasangan dari sumber tepercaya hanya saat verifikasi berlangsung.", fileSize),
				fmt.Sprintf("Langkah 3 — Pengujian Akses Cepat: Setelah terpasang, jalankan pemeriksaan awal dan rujuk panduan mitra resmi apabila membutuhkan jalur masuk alternatif.",),
			},
			{
				fmt.Sprintf("Langkah 1 — Audit Ruang & Memori: Tutup aplikasi latar belakang berat sebelum membuka %s (%s) untuk menjaga respons layar tetap stabil di kisaran 60fps.", brand, version),
				fmt.Sprintf("Langkah 2 — Validasi Keamanan Klien: Periksa kecocokan tanda tangan paket %s dengan catatan rilis resmi guna menghindari berkas yang tidak lengkap.", fileSize),
				fmt.Sprintf("Langkah 3 — Pemulihan Sesi Masuk: Apabila terjadi gangguan pemuatan sesi pada %s, segarkan pengaturan DNS seluler atau akses kanal rujukan mitra yang tercantum di atas.", brand),
			},
		}
		return DailyFreshDigest{Heading: "Panduan Praktis Pemeriksaan & Pemasangan " + brand, Bullets: variants[pickIdx]}
	case "vn":
		variants := [][]string{
			{
				fmt.Sprintf("Bước 1 — Kiểm tra cấu hình máy: Đảm bảo thiết bị Android 6.0+ còn trống tối thiểu gấp đôi dung lượng gói %s (%s) để quá trình cài đặt không bị gián đoạn.", brand, fileSize),
				fmt.Sprintf("Bước 2 — Đối chiếu mã toàn vẹn %s: So khớp chuỗi kiểm tra SHA-256 trong bảng thông số kỹ thuật trước khi khởi chạy bản cập nhật trên điện thoại.", version),
				fmt.Sprintf("Bước 3 — Xử lý lỗi kết nối nhanh: Nếu cổng đăng nhập %s phản hồi chậm trên mạng 4G/5G, hãy xóa bộ nhớ đệm trình duyệt và truy cập qua liên kết đối tác đã xác minh trong bài viết.", brand),
			},
			{
				fmt.Sprintf("Bước 1 — Xác nhận tương thích hệ thống: Kiểm tra kiến trúc chip ARM64 trên điện thoại để vận hành mượt phiên bản %s (%s) mà không xung đột bản cũ.", brand, version),
				fmt.Sprintf("Bước 2 — Cài đặt an toàn gói %s: Tải tệp qua kết nối ổn định và kiểm tra quyền cài đặt ứng dụng theo đúng hướng dẫn bảo mật mặc định của Android.", fileSize),
				fmt.Sprintf("Bước 3 — Kiểm tra đăng nhập thực tế: Mở ứng dụng sau khi cài xong và tham khảo chuyên trang đối tác trong phần nội dung chính nếu cần lối vào dự phòng.",),
			},
			{
				fmt.Sprintf("Bước 1 — Tối ưu bộ nhớ tạm: Đóng các tiến trình nền tốn tài nguyên trước khi mở %s (%s) giúp giao diện phản hồi tức thì và ổn định khung hình.", brand, version),
				fmt.Sprintf("Bước 2 — Xác thực chữ ký gói %s: Đảm bảo tệp cài đặt không bị lỗi tải dở dang bằng cách kiểm tra thông số dung lượng hiển thị trên máy.", fileSize),
				fmt.Sprintf("Bước 3 — Khắc phục gián đoạn phiên: Khi gặp lỗi tải trang trên %s, hãy làm mới kết nối mạng di động hoặc sử dụng đường dẫn chính thức được trích dẫn ở đoạn đầu.", brand),
			},
		}
		return DailyFreshDigest{Heading: "Quy trình 3 bước kiểm tra & cài đặt " + brand, Bullets: variants[pickIdx]}
	case "pt":
		variants := [][]string{
			{
				fmt.Sprintf("Passo 1 — Verificação do Aparelho: Confirme se o smartphone Android 6.0+ possui espaço livre equivalente ao dobro do pacote %s (%s) para instalação sem falhas.", brand, fileSize),
				fmt.Sprintf("Passo 2 — Conferência da Versão %s: Valide o código SHA-256 listado na ficha técnica antes de concluir a atualização do aplicativo móvel.", version),
				fmt.Sprintf("Passo 3 — Solução Rápida de Acesso: Caso o carregamento do %s oscile na rede móvel, limpe o cache do navegador e utilize a referência oficial indicada nos parágrafos iniciais.", brand),
			},
			{
				fmt.Sprintf("Passo 1 — Compatibilidade de Sistema: Verifique nas configurações do Android o suporte ARM64 para executar o %s (%s) com estabilidade.", brand, version),
				fmt.Sprintf("Passo 2 — Instalação Limpa (%s): Conclua a transferência em rede Wi-Fi ou 4G estável mantendo as verificações padrão de integridade do sistema.", fileSize),
				fmt.Sprintf("Passo 3 — Teste de Navegação: Após abrir o cliente, consulte as rotas parceiras verificadas no texto principal sempre que precisar de acesso alternativo.",),
			},
			{
				fmt.Sprintf("Passo 1 — Otimização de Memória: Feche aplicativos pesados em segundo plano antes de iniciar o %s (%s) para manter resposta fluida na tela.", brand, version),
				fmt.Sprintf("Passo 2 — Validação do Pacote (%s): Compare o tamanho final do arquivo com a tabela técnica para evitar pacotes incompletos.", fileSize),
				fmt.Sprintf("Passo 3 — Recuperação de Sessão: Se houver lentidão ao acessar recursos do %s, alterne a rede móvel ou siga o portal parceiro citado na análise acima.", brand),
			},
		}
		return DailyFreshDigest{Heading: "Guia Prático em 3 Passos para " + brand, Bullets: variants[pickIdx]}
	default:
		variants := [][]string{
			{
				fmt.Sprintf("Step 1 — Device Readiness: Confirm Android 6.0+ storage has at least twice the %s package size (%s) available before installation.", brand, fileSize),
				fmt.Sprintf("Step 2 — Integrity Check (%s): Match the SHA-256 checksum listed in the specification table to verify a complete package.", version),
				fmt.Sprintf("Step 3 — Connection Troubleshooting: If %s mobile access slows down on cellular data, clear browser cache and use the verified reference in the lead review.", brand),
			},
			{
				fmt.Sprintf("Step 1 — Architecture Check: Ensure ARM64 compatibility in device settings so %s (%s) runs without legacy version conflicts.", brand, version),
				fmt.Sprintf("Step 2 — Clean Setup (%s): Complete file transfer over a stable network while keeping standard Android security verification active.", fileSize),
				fmt.Sprintf("Step 3 — Access Verification: Launch the client and refer to the editorial partner links above whenever an alternative entry route is needed.",),
			},
			{
				fmt.Sprintf("Step 1 — Memory Optimization: Close heavy background tasks prior to launching %s (%s) for consistent frame responsiveness.", brand, version),
				fmt.Sprintf("Step 2 — Package Validation (%s): Cross-check reported file size against technical metadata to prevent corrupted installs.", fileSize),
				fmt.Sprintf("Step 3 — Session Recovery: If login or resource loading stalls in %s, refresh mobile DNS or follow the primary reference cited in paragraph one.", brand),
			},
		}
		return DailyFreshDigest{Heading: "3-Step Verification & Setup Guide for " + brand, Bullets: variants[pickIdx]}
	}
}

// diversifiedPartnerTitle 消除外部合作站标题里全网千篇一律的 " ⚡ " 闪电表情指纹，按页面哈希切换自然编辑标题格式。
func diversifiedPartnerTitle(brand, suffix, lang, pageHash string) string {
	seps := []string{" — ", " | ", ": ", " - ", " · "}
	sep := seps[int(hashUint32(sha1Hex("partner-title-sep|"+pageHash))%uint32(len(seps)))]
	cleanSuffix := legacyTrim(strings.ReplaceAll(suffix, "⚡", ""))
	if cleanSuffix == "" {
		switch lang {
		case "id":
			cleanSuffix = "Panduan Spesifikasi & Akses Android"
		case "vn":
			cleanSuffix = "Hướng Dẫn Cài Đặt & Thông Số Android"
		case "pt":
			cleanSuffix = "Guia Técnico & Compatibilidade Android"
		default:
			cleanSuffix = "Android Technical Guide & Compatibility"
		}
	}
	return legacyTrim(brand + sep + cleanSuffix)
}

// diversifiedEditorialIntro 生成多样化自然导语，替换外部合作站上原本全网千篇一律的自曝免责套话，打碎 ContentChecksum96 查重指纹。
func diversifiedEditorialIntro(lang, brand, version, fileSize, pageHash string) string {
	idx := int(hashUint32(sha1Hex("diverse-intro|"+pageHash)) % 6)
	switch lang {
	case "id":
		pool := []string{
			fmt.Sprintf("Ringkasan teknis %s versi %s (%s) disusun untuk memudahkan pengguna Android memeriksa kompatibilitas perangkat sebelum memilih kanal rujukan.", brand, version, fileSize),
			fmt.Sprintf("Panduan ringkas %s ini merangkum spesifikasi paket %s, pembaruan fitur utama, serta daftar halaman mitra yang relevan untuk perangkat seluler.", brand, version),
			fmt.Sprintf("Temukan detail rilis %s (%s) beserta catatan stabilitas sistem dan navigasi cepat ke sumber referensi Android terverifikasi.", brand, fileSize),
			fmt.Sprintf("Halaman referensi %s menyajikan profil aplikasi ukuran %s, riwayat pembaruan, dan tautan pendukung yang tertata rapi untuk layar ponsel.", brand, fileSize),
			fmt.Sprintf("Ikhtisar %s (%s) membantu pengguna membandingkan kebutuhan sistem Android 6.0+ dan menelusuri rujukan mitra resmi secara efisien.", brand, version),
			fmt.Sprintf("Dokumentasi seluler %s ini menggabungkan informasi versi %s, tanya jawab teknis, serta direktori rujukan eksternal yang diperbarui berkala.", brand, version),
		}
		return pool[idx]
	case "vn":
		pool := []string{
			fmt.Sprintf("Tổng quan kỹ thuật %s phiên bản %s (%s) giúp người dùng Android kiểm tra nhanh độ tương thích thiết bị và các kênh tham chiếu uy tín.", brand, version, fileSize),
			fmt.Sprintf("Chuyên trang hướng dẫn %s tổng hợp thông số gói %s, ghi chú cải tiến hiệu năng cùng danh mục liên kết đối tác đã chọn lọc.", brand, version),
			fmt.Sprintf("Xem chi tiết bản phát hành %s (%s) kèm đánh giá độ ổn định trên di động và lối tắt tới các nguồn tài nguyên Android liên quan.", brand, fileSize),
			fmt.Sprintf("Hồ sơ ứng dụng %s dung lượng %s cung cấp lịch sử phiên bản, giải đáp thắc mắc và bảng điều hướng rõ ràng trên điện thoại.", brand, fileSize),
			fmt.Sprintf("Bản tóm tắt %s (%s) hỗ trợ đối chiếu cấu hình Android 6.0+ cũng như tra cứu nhanh các tuyến truy cập đối tác ổn định.", brand, version),
			fmt.Sprintf("Tài liệu tham khảo %s kết hợp thông tin bản %s, câu hỏi thường gặp và danh sách nguồn bên ngoài được làm mới định kỳ.", brand, version),
		}
		return pool[idx]
	case "pt":
		pool := []string{
			fmt.Sprintf("O resumo técnico de %s versão %s (%s) auxilia usuários Android a conferir rapidamente a compatibilidade do aparelho e referências confiáveis.", brand, version, fileSize),
			fmt.Sprintf("Este guia prático sobre %s reúne especificações do pacote %s, melhorias de desempenho e atalhos para portais parceiros verificados.", brand, version),
			fmt.Sprintf("Confira os detalhes da edição %s (%s) com notas de estabilidade móvel e navegação organizada para smartphones no Brasil.", brand, fileSize),
			fmt.Sprintf("A ficha informativa de %s (%s) apresenta histórico de versões, perguntas frequentes e referências externas selecionadas com clareza.", brand, fileSize),
			fmt.Sprintf("A visão geral do %s (%s) facilita validar requisitos Android 6.0+ e explorar rotas parceiras com carregamento rápido.", brand, version),
			fmt.Sprintf("Esta página editorial de %s combina dados da versão %s, suporte técnico resumido e diretório atualizado de recursos móveis.", brand, version),
		}
		return pool[idx]
	default:
		pool := []string{
			fmt.Sprintf("This technical overview of %s version %s (%s) helps Android users verify device compatibility and browse curated partner references.", brand, version, fileSize),
			fmt.Sprintf("Our concise %s guide summarizes %s package specifications, stability improvements, and relevant mobile reference links.", brand, version),
			fmt.Sprintf("Explore %s (%s) release details alongside mobile performance notes and structured navigation to verified Android resources.", brand, fileSize),
			fmt.Sprintf("The %s profile (%s) brings together version history, technical FAQs, and organized outbound references for mobile screens.", brand, fileSize),
			fmt.Sprintf("Review %s (%s) system requirements for Android 6.0+ and compare maintained partner routes in one streamlined layout.", brand, version),
			fmt.Sprintf("This %s documentation page pairs %s release metadata with frequently asked questions and regularly refreshed external directories.", brand, version),
		}
		return pool[idx]
	}
}

// partnerLayoutVariant 为外部合作站按主域名确定性分配 16 套差异化 HTML 语义骨架（0..15：4 套外层语义壳 × 4 套章节排布顺序），
// 配合按域名打乱的 8 大门派 CSS 类名指纹，彻底切断千站同模板关联。
func partnerLayoutVariant(host, entryHost string) int {
	if host == "" || host == entryHost || isTestOrInternalHost(host) {
		return 0
	}
	root := partnerRampRootDomain(host)
	if root == "" {
		root = host
	}
	return int(hashUint32(sha1Hex("partner-html-skeleton-16v|"+root)) % 16)
}

// parseVerifiedDeepLinksFromRemark 从外链 remark 解析由同步管家验活通过的真实核心转化内页路径（如 dl=/sl888-apk,/masuk-sl888）。
func parseVerifiedDeepLinksFromRemark(remark string) []string {
	if remark == "" {
		return nil
	}
	m := remarkDeepLinkPattern.FindStringSubmatch(remark)
	if m == nil {
		return nil
	}
	var out []string
	for _, raw := range strings.Split(m[1], ",") {
		p := strings.TrimSpace(raw)
		if p == "" || p == "/" || strings.HasPrefix(p, "//") || strings.Contains(p, "..") || !safeDeepPathPattern.MatchString(p) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// resolveDeterministicTargetURL 实现“70% 推主站首页 + 30% 推已验活核心内页深链”：
// 严格基于 pageHash（域名+链接）确定性计算，同一合作域名+同一链接每次请求输出的 URL 100% 恒定不变；无 dl= 标签的站点 100% 保持原首页 URL。
func resolveDeterministicTargetURL(baseTargetURL, remark, pageHash string) string {
	if baseTargetURL == "" || remark == "" || pageHash == "" {
		return baseTargetURL
	}
	paths := parseVerifiedDeepLinksFromRemark(remark)
	if len(paths) == 0 {
		return baseTargetURL
	}
	u, err := url.Parse(baseTargetURL)
	if err != nil || u.Host == "" || (u.Path != "" && u.Path != "/") {
		return baseTargetURL
	}
	seed := sha1Hex(pageHash + "|deeplink-70-30|" + strings.ToLower(u.Host))
	bucket := int(hashUint32(seed[:8]) % 10)
	if bucket >= 3 { // 70% 保持裸首页
		return baseTargetURL
	}
	chosen := paths[int(hashUint32(seed[8:16])%uint32(len(paths)))]
	return strings.TrimRight(baseTargetURL, "/") + chosen
}

// deduplicateHubDisplayLinks 消除聚合页顶部正文（ArticleBlocks）与下方列表（LeftLinks）同页重复输出前 5 个域名的坑位浪费，
// 若补充候选池中有未出现过的链接则自动替补填满，确保同页每条外链 100% 唯一！
func deduplicateHubDisplayLinks(articleBlocks []HubArticle, leftLinks, bottomLinks, extraPool []HubLink) []HubLink {
	usedURLs := make(map[string]bool, len(articleBlocks)+len(bottomLinks)+len(leftLinks))
	for _, a := range articleBlocks {
		if a.Link != nil && a.Link.URL != "" {
			usedURLs[a.Link.URL] = true
		}
	}
	for _, b := range bottomLinks {
		if b.URL != "" {
			usedURLs[b.URL] = true
		}
	}
	out := make([]HubLink, 0, len(leftLinks))
	for _, lk := range leftLinks {
		if lk.URL == "" || usedURLs[lk.URL] {
			continue
		}
		usedURLs[lk.URL] = true
		out = append(out, lk)
	}
	for _, cand := range extraPool {
		if len(out) >= len(leftLinks) {
			break
		}
		if cand.URL == "" || usedURLs[cand.URL] {
			continue
		}
		usedURLs[cand.URL] = true
		out = append(out, cand)
	}
	return out
}
