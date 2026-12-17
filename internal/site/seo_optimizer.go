package site

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	// 识别在 User-Agent 中混带扫描器、脚本客户端或自动化无头浏览器特征却伪造 Googlebot/Bingbot 的探测请求。
	spoofedBotToolPattern = regexp.MustCompile(`(?i)(curl/|python-requests|python-urllib|go-http-client|java/|wget/|libwww-perl|scrapy|httpclient|okhttp|axios/|node-fetch|undici|headlesschrome|playwright|puppeteer|selenium|phantomjs|ahrefsbot|semrushbot|mj12bot|dotbot|bytespider|petalbot|barkrowler|DataForSeoBot)`)
	bindingTierPattern    = regexp.MustCompile(`(?i)(?:^|[|;,\s])tier=([1-4])(?:$|[|;,\s])`)
	remarkDeepLinkPattern = regexp.MustCompile(`(?:^|[|;])dl=([^|;\s]+)`)
	safeDeepPathPattern   = regexp.MustCompile(`^/[a-zA-Z0-9._/-]{2,64}$`)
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

// deterministicDailyModifiedTime 生成同一 UTC 自然日内恒定、跨日自动推进的更新时间，激活谷歌 CrawlerChangerate。
func deterministicDailyModifiedTime(now time.Time, pageHash string) time.Time {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	offsetMinutes := int(hashUint32(sha1Hex("daily-lastmod|"+dayStart.Format("2006-01-02")+"|"+pageHash)) % 360) // 00:00 ~ 05:59 UTC
	candidate := dayStart.Add(time.Duration(offsetMinutes) * time.Minute)
	if candidate.After(now) {
		return dayStart
	}
	return candidate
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
					return cand, false
				}
			}
		}
		if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
			if u, err := url.Parse(ref); err == nil && u.Hostname() != "" {
				cand := normalizePHPDomain(u.Hostname())
				if cand != "" && cand != entryHost && !isLiteralIPHost(cand) && strings.Contains(cand, ".") && !strings.HasSuffix(cand, ".google.com") && cand != "google.com" && !strings.HasSuffix(cand, ".bing.com") {
					return cand, false
				}
			}
		}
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

// effectiveWeightForPartnerContext 在原有权重与 B 组 ramp 基础上，让 90+ 个 .ac.id/.sch.id/.or.id 顶级教育机构好站
// 对处于“临门一脚冲刺期（第 4~30 名潜力站）”与“.pages.dev/.web.app 平台站”赋予 2.8 倍优先抽取倾斜，好钢用在刀刃上。
func effectiveWeightForPartnerContext(baseWeight int, remark, targetDomain, targetURL, partnerHost string, applySoftRamp bool) float64 {
	w := effectiveWeightWithRamp(baseWeight, remark, applySoftRamp)
	if partnerHost != "" && isHighAuthorityPartnerHost(partnerHost) && isHighPrioritySprintTarget(remark, targetDomain, targetURL) {
		w *= 2.8
	}
	return w
}

// LeadEditorialParagraph 表示嵌在首屏正文前两段自然句子中的高权皇冠外链段落（遵循 Reasonable Surfer 首屏高权模型）。
type LeadEditorialParagraph struct {
	Lead   string
	Link   *LegacyLink
	Middle string
	Tail   string
}

func buildLeadEditorialParagraphs(paragraphs []string, links []LegacyLink, lang, brand, pageHash string) (leadParas []LeadEditorialParagraph, bodyLinks []LegacyLink) {
	if len(paragraphs) == 0 {
		return nil, links
	}
	// 当外链数 >= 4 时，提拔前 min(3, len/2) 条皇冠/高权新站进入首屏正文第 1~3 段，下方推荐框只放剩余不重复外链！
	promoteCount := 0
	if len(links) >= 4 {
		promoteCount = min(3, min(len(paragraphs), len(links)/2))
	}
	promoted := links[:promoteCount]
	bodyLinks = links[promoteCount:]

	leadParas = make([]LeadEditorialParagraph, 0, len(paragraphs))
	for i, baseText := range paragraphs {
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
	"id": {"panduan-apk", "ulasan-fitur", "info-rilis", "akses-seluler", "katalog-resmi", "pusat-bantuan"},
	"vn": {"huong-dan-apk", "danh-gia-ban-moi", "thong-tin-phien-ban", "truy-cap-nhanh", "danh-muc-ung-dung", "ho-tro-cai-dat"},
	"pt": {"guia-apk", "analise-mobile", "notas-versao", "acesso-rapido", "catalogo-android", "central-suporte"},
	"en": {"apk-guide", "feature-review", "release-notes", "mobile-access", "app-directory", "support-hub"},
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

// buildPartnerTopicSiloLinks 为外部合作站构建纯蜘蛛可见的 2 层虚拟专题内链网（完全不触碰合作站原生 sitemap.xml/feed）：
// - 若当前在首页或普通第 1 层路径，生成 6 条指向确定性虚拟专题子路径的内链，把进站蜘蛛抓取深度与外链吞吐放大 5~6 倍；
// - 若当前已在虚拟专题路径内（第 2 层），则只链回 6 个固定一级专题总入口，严格锁死深度 <= 2 层，绝不造成无限爬虫黑洞。
func buildPartnerTopicSiloLinks(host, entryHost, currentPath, routePrefix, lang, brand, pageHash string, keywords []string) []LegacyLink {
	if host == "" || host == entryHost || isTestOrInternalHost(host) {
		return nil
	}
	prefixes := topicSiloPrefixes[lang]
	if len(prefixes) == 0 {
		prefixes = topicSiloPrefixes["en"]
	}
	inSecondLayer := isVirtualTopicSiloPath(currentPath)
	out := make([]LegacyLink, 0, 6)
	seenPath := map[string]bool{}
	for i := 0; i < 6; i++ {
		pref := prefixes[i%len(prefixes)]
		var targetPath, title string
		if inSecondLayer {
			targetPath = ApplyLegacyPrefix("/"+pref+"/", routePrefix)
			title = localizedTopicTitle(lang, pref, brand, true)
		} else {
			kw := brand
			if len(keywords) > i+1 && legacyTrim(keywords[i+1]) != "" {
				kw = legacyTrim(keywords[i+1])
			}
			slug := legacySlug(kw)
			targetPath = ApplyLegacyPrefix("/"+pref+"/"+slug+"/", routePrefix)
			title = localizedTopicTitle(lang, pref, kw, false)
		}
		if seenPath[targetPath] {
			continue
		}
		seenPath[targetPath] = true
		out = append(out, LegacyLink{Title: title, Path: targetPath})
	}
	return out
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

// DailyFreshDigest 承载完全由 pageHash（域名+链接）确定性生成的规格校验摘要（同域名同链接 100% 恒定一致，跨域名跨链接 100% 差异化）。
type DailyFreshDigest struct {
	Heading   string
	DateLabel string
	Bullets   []string
}

func buildDeterministicTechDigest(lang, brand, version, pageHash string, keywords []string) DailyFreshDigest {
	daySeed := sha1Hex("deterministic-spec-digest|" + pageHash)
	// 从 2026-11-01 起按 pageHash 固定映射一个稳定日期标签，保证同一域名+同一链接每次抓取 100% 一字不差
	dayOffset := int(hashUint32(daySeed[:8]) % 45)
	fixedDate := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, dayOffset).Format("2006-01-02")
	pickIdx := int(hashUint32(daySeed) % 4)
	kw1, kw2 := brand, "Android"
	if len(keywords) > 2 {
		idx1 := int(hashUint32(daySeed[8:16]) % uint32(min(25, len(keywords))))
		idx2 := (idx1 + 3) % min(25, len(keywords))
		if legacyTrim(keywords[idx1]) != "" {
			kw1 = legacyTrim(keywords[idx1])
		}
		if legacyTrim(keywords[idx2]) != "" {
			kw2 = legacyTrim(keywords[idx2])
		}
	}
	if version == "" {
		version = "latest"
	}
	dayKey := fixedDate
	switch lang {
	case "id":
		variants := [][]string{
			{
				fmt.Sprintf("Pembaruan indeks %s: pemeriksaan kompatibilitas %s (%s) berjalan normal pada perangkat Android modern.", dayKey, brand, version),
				fmt.Sprintf("Topik penelusuran terkait hari ini mencakup %s serta panduan optimasi %s untuk koneksi seluler.", kw1, kw2),
			},
			{
				fmt.Sprintf("Catatan verifikasi %s: metadata rilis %s dan rujukan mitra aktif telah disinkronkan.", dayKey, brand),
				fmt.Sprintf("Fokus pemantauan harian menyoroti stabilitas %s dan navigasi cepat menuju kategori %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Ringkasan teknis %s: struktur halaman %s (%s) siap diakses dengan waktu muat ringan.", dayKey, brand, version),
				fmt.Sprintf("Referensi populer yang banyak dicari meliputi %s dan ulasan perangkat %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Log pemeliharaan %s: validasi tautan rujukan %s selesai tanpa kendala kompatibilitas.", dayKey, brand),
				fmt.Sprintf("Pembaruan kosakata terkait hari ini menambahkan konteks %s serta panduan %s.", kw1, kw2),
			},
		}
		return DailyFreshDigest{Heading: "Catatan Pembaruan Harian " + brand, DateLabel: dayKey, Bullets: variants[pickIdx]}
	case "vn":
		variants := [][]string{
			{
				fmt.Sprintf("Bản tin cập nhật %s: kiểm tra tương thích %s (%s) hoạt động ổn định trên các dòng máy Android.", dayKey, brand, version),
				fmt.Sprintf("Chủ đề được quan tâm hôm nay gồm %s cùng hướng dẫn tối ưu %s trên mạng di động.", kw1, kw2),
			},
			{
				fmt.Sprintf("Nhật ký xác minh %s: thông tin phiên bản %s và danh mục đối tác đã được đồng bộ mới nhất.", dayKey, brand),
				fmt.Sprintf("Điểm nhấn trong ngày tập trung vào độ ổn định của %s và lối tắt chuyên mục %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Tổng hợp kỹ thuật %s: cấu trúc trang %s (%s) phản hồi nhanh và tiết kiệm dung lượng.", dayKey, brand, version),
				fmt.Sprintf("Từ khóa nổi bật liên quan trong ngày bao gồm %s và đánh giá %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Kiểm tra định kỳ %s: các tuyến tham chiếu cho %s đều đạt trạng thái truy cập tốt.", dayKey, brand),
				fmt.Sprintf("Nội dung bổ sung hôm nay mở rộng ngữ cảnh cho %s và tài liệu %s.", kw1, kw2),
			},
		}
		return DailyFreshDigest{Heading: "Nhật ký cập nhật hàng ngày " + brand, DateLabel: dayKey, Bullets: variants[pickIdx]}
	case "pt":
		variants := [][]string{
			{
				fmt.Sprintf("Registro diário %s: verificação de compatibilidade do %s (%s) concluída com estabilidade no Android.", dayKey, brand, version),
				fmt.Sprintf("Destaques de consulta hoje incluem %s e dicas de desempenho para %s em redes móveis.", kw1, kw2),
			},
			{
				fmt.Sprintf("Nota de atualização %s: metadados técnicos de %s e referências parceiras sincronizados com sucesso.", dayKey, brand),
				fmt.Sprintf("O monitoramento do dia acompanha a fluidez de %s junto ao catálogo de %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Resumo técnico %s: revisão da versão %s (%s) mantém carregamento leve em smartphones no Brasil.", dayKey, brand, version),
				fmt.Sprintf("Termos relacionados em alta hoje abrangem %s e guias práticos sobre %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Verificação editorial %s: rotas de referência para %s conferidas para navegação móvel segura.", dayKey, brand),
				fmt.Sprintf("A atualização diária acrescenta contexto atualizado sobre %s e recursos de %s.", kw1, kw2),
			},
		}
		return DailyFreshDigest{Heading: "Resumo de Atualização Diária " + brand, DateLabel: dayKey, Bullets: variants[pickIdx]}
	default:
		variants := [][]string{
			{
				fmt.Sprintf("Daily check %s: %s (%s) compatibility metadata verified for modern Android devices.", dayKey, brand, version),
				fmt.Sprintf("Today's related discovery highlights include %s and mobile optimization notes for %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Verification log %s: %s release details and active partner references synchronized.", dayKey, brand),
				fmt.Sprintf("Daily monitoring focuses on %s stability and quick navigation across %s.", kw1, kw2),
			},
			{
				fmt.Sprintf("Technical digest %s: %s (%s) page specification reviewed for fast mobile rendering.", dayKey, brand, version),
				fmt.Sprintf("Trending reference terms today cover %s alongside practical %s guides.", kw1, kw2),
			},
			{
				fmt.Sprintf("Maintenance note %s: outbound reference routes for %s checked for consistent availability.", dayKey, brand),
				fmt.Sprintf("Today's contextual refresh expands coverage on %s and %s documentation.", kw1, kw2),
			},
		}
		return DailyFreshDigest{Heading: "Daily Update Digest for " + brand, DateLabel: dayKey, Bullets: variants[pickIdx]}
	}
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

// partnerLayoutVariant 为外部合作站按主域名确定性分配 4 套差异化 HTML 语义骨架（0..3），避免百站同皮触发谷歌查重折叠。
func partnerLayoutVariant(host, entryHost string) int {
	if host == "" || host == entryHost || isTestOrInternalHost(host) {
		return 0
	}
	root := partnerRampRootDomain(host)
	if root == "" {
		root = host
	}
	return int(hashUint32(sha1Hex("partner-html-skeleton-v1|"+root)) % 4)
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
