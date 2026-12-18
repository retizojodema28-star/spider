package site

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// 普通合作站页库容量：100,000 页（250 册分卷 × 8 组/册 × 50 篇/组）
	ordinaryPartnerTotalPages   = 100_000
	ordinaryPartnerTotalVolumes = 250
	ordinaryPartnerGroupsPerVol = 8
	pyramidPagesPerGroup        = 50

	// 高权/活跃合作大站页库容量：500,000 页（1,000 册分卷 × 10 组/册 × 50 篇/组）
	highAuthPartnerTotalPages   = 500_000
	highAuthPartnerTotalVolumes = 1_000
	highAuthPartnerGroupsPerVol = 10

	// 日蜘蛛抓取量达到该阈值的普通域名合作站自动晋升为 50 万页高活跃档
	highActivityPartnerBotThreshold = 500
)

var (
	// 识别合作方在自身 Nginx/Apache/PHP 配置的常见隐藏反代子目录挂载点（如 /_zzasset/...、/_apk/...、/_seo/...），
	// 严格排除系统自身保留的 /__preview 路由。
	partnerMountSubdirPattern = regexp.MustCompile(`^/(_[a-zA-Z0-9][a-zA-Z0-9_-]{1,31})(/|$)`)

	// 第 2 层分卷目录路由：支持带关键词+APK前缀的语义化分卷（如 /download-apk/18hoki-apk-vol-12-g2/）及纯 /vol-12/
	pyramidVolumeSegPattern = regexp.MustCompile(`^(?:([a-z0-9][a-z0-9-]{0,64})-)?vol-([1-9][0-9]{0,5})(?:-g([1-9][0-9]?))?$`)

	// 第 3 层底层专题详情页路由：支持带关键词+APK关联词的语义化内页（如 /tai-apk/tai-jun88-apk-chinh-thuc-p-125/）及纯 /p-125/
	pyramidArticleSegPattern = regexp.MustCompile(`^(?:([a-z0-9][a-z0-9-]{0,72})-)?p-([1-9][0-9]{0,6})$`)

	slugStripModifiers = []string{
		"download-", "daftar-", "unduh-", "akses-", "aplikasi-", "panduan-",
		"tai-game-", "tai-", "dang-nhap-", "trang-chu-", "cai-dat-", "ung-dung-",
		"baixar-", "entrar-", "instalar-", "aplicativo-",
		"-apk-resmi", "-login-apk", "-apk-terbaru", "-apk-chinh-thuc", "-apk-moi-nhat",
		"-apk-oficial", "-apk-atualizado", "-android", "-apk",
	}
)

// PartnerUniverseSpec 描述单个合作站被分配到的确定性三层金字塔页库容量规格。
type PartnerUniverseSpec struct {
	HighAuthority bool
	TotalPages    int
	TotalVolumes  int
	GroupsPerVol  int
	PagesPerGroup int
}

func (s PartnerUniverseSpec) PagesPerVolume() int {
	return s.GroupsPerVol * s.PagesPerGroup
}

// partnerPageUniverseSpec 根据合作站域名权重属性（如 .ac.id/.sch.id/.go.id/.or.id/.edu/.org/.gov）与近期真实蜘蛛活跃度，
// 返回 500,000 页（高权活跃大站）或 100,000 页（普通合作站）的金字塔规格。
func partnerPageUniverseSpec(partnerHost string, recentBotHits uint64) PartnerUniverseSpec {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(partnerHost), "."))
	high := isHighAuthorityPartnerHost(h) || strings.HasSuffix(h, ".org") || recentBotHits >= highActivityPartnerBotThreshold
	if high {
		return PartnerUniverseSpec{
			HighAuthority: true,
			TotalPages:    highAuthPartnerTotalPages,
			TotalVolumes:  highAuthPartnerTotalVolumes,
			GroupsPerVol:  highAuthPartnerGroupsPerVol,
			PagesPerGroup: pyramidPagesPerGroup,
		}
	}
	return PartnerUniverseSpec{
		HighAuthority: false,
		TotalPages:    ordinaryPartnerTotalPages,
		TotalVolumes:  ordinaryPartnerTotalVolumes,
		GroupsPerVol:  ordinaryPartnerGroupsPerVol,
		PagesPerGroup: pyramidPagesPerGroup,
	}
}

// detectPartnerMountSubdir 自动从请求路径识别合作方的子目录反代挂载前缀（例如 /_zzasset/mari777diskusi/ -> mount="/_zzasset", inner="/mari777diskusi/"）。
func detectPartnerMountSubdir(normalizedPath string) (mountSubdir, innerPath string) {
	p := strings.TrimSpace(normalizedPath)
	if p == "" || !strings.HasPrefix(p, "/") {
		return "", p
	}
	lower := strings.ToLower(p)
	if strings.HasPrefix(lower, "/__preview") {
		return "", p
	}
	m := partnerMountSubdirPattern.FindStringSubmatch(p)
	if m == nil {
		return "", p
	}
	seg := m[1]
	if strings.HasPrefix(seg, "__") {
		return "", p
	}
	mountSubdir = "/" + seg
	rest := p[len(mountSubdir):]
	if rest == "" {
		innerPath = "/"
	} else if !strings.HasPrefix(rest, "/") {
		innerPath = "/" + rest
	} else {
		innerPath = rest
	}
	return mountSubdir, innerPath
}

// prependMountSubdir 将合作方子目录挂载前缀安全拼接到站内相对路径前（幂等，不触碰外部绝对 URL）。
func prependMountSubdir(targetPath, mountSubdir string) string {
	if mountSubdir == "" || targetPath == "" {
		return targetPath
	}
	if strings.HasPrefix(targetPath, "//") || strings.HasPrefix(targetPath, "#") || legacyScheme.MatchString(targetPath) {
		return targetPath
	}
	cleanMount := "/" + strings.Trim(mountSubdir, "/")
	if cleanMount == "/" {
		return targetPath
	}
	if targetPath == cleanMount || strings.HasPrefix(targetPath, cleanMount+"/") ||
		strings.HasPrefix(targetPath, cleanMount+"?") || strings.HasPrefix(targetPath, cleanMount+"#") {
		return targetPath
	}
	if !strings.HasPrefix(targetPath, "/") {
		targetPath = "/" + targetPath
	}
	if targetPath == "/" {
		return cleanMount + "/"
	}
	return cleanMount + targetPath
}

type pyramidRouteKind int

const (
	pyramidRouteEntry   pyramidRouteKind = iota // 第 1 层：合作站首页、任意原始入口页或一级栏目总页 /<silo>/
	pyramidRouteVolume                          // 第 2 层：分卷目录页 /<silo>/<kw>-apk-vol-<V>(-g<G>)/
	pyramidRouteArticle                         // 第 3 层：底层专题文章页 /<silo>/<kw-apk>-p-<N>/、期号页或常青词条页
)

type parsedPyramidRoute struct {
	Kind        pyramidRouteKind
	SiloPrefix  string
	KeywordSlug string // URL 中携带的语义化关键词（用于与页面标题和正文对齐主题相关性）
	Volume      int    // 1-based, clamped to 1..TotalVolumes
	Group       int    // 1-based, clamped to 1..GroupsPerVol
	Article     int    // 1-based, clamped to 1..TotalPages
}

func parsePartnerPyramidRoute(innerPath, routePrefix string, spec PartnerUniverseSpec) parsedPyramidRoute {
	unprefixed := RemoveLegacyPrefix(innerPath, routePrefix)
	clean := strings.Trim(strings.ToLower(unprefixed), "/")
	if clean == "" {
		return parsedPyramidRoute{Kind: pyramidRouteEntry}
	}
	if _, _, isEd := parseEditionDateFromPath(unprefixed); isEd {
		firstSeg, _, _ := strings.Cut(clean, "/")
		return parsedPyramidRoute{Kind: pyramidRouteArticle, SiloPrefix: firstSeg, Volume: 1, Group: 1, Article: 1}
	}
	firstSeg, rest, hasSecond := strings.Cut(clean, "/")
	if !isKnownTopicSiloSegment(firstSeg) {
		return parsedPyramidRoute{Kind: pyramidRouteEntry}
	}
	if !hasSecond || strings.Trim(rest, "/") == "" {
		return parsedPyramidRoute{Kind: pyramidRouteEntry, SiloPrefix: firstSeg}
	}
	secondSeg, _, _ := strings.Cut(strings.Trim(rest, "/"), "/")
	if m := pyramidVolumeSegPattern.FindStringSubmatch(secondSeg); m != nil {
		rawVol, _ := strconv.Atoi(m[2])
		vol := ((max(1, rawVol) - 1) % spec.TotalVolumes) + 1
		grp := 1
		if m[3] != "" {
			rawGrp, _ := strconv.Atoi(m[3])
			grp = ((max(1, rawGrp) - 1) % spec.GroupsPerVol) + 1
		}
		return parsedPyramidRoute{
			Kind:        pyramidRouteVolume,
			SiloPrefix:  firstSeg,
			KeywordSlug: extractCoreKeywordFromSearchSlug(m[1]),
			Volume:      vol,
			Group:       grp,
		}
	}
	if m := pyramidArticleSegPattern.FindStringSubmatch(secondSeg); m != nil {
		rawArt, _ := strconv.Atoi(m[2])
		art := ((max(1, rawArt) - 1) % spec.TotalPages) + 1
		pagesPerVol := spec.PagesPerVolume()
		vol := ((art - 1) / pagesPerVol) + 1
		grp := (((art - 1) % pagesPerVol) / spec.PagesPerGroup) + 1
		return parsedPyramidRoute{
			Kind:        pyramidRouteArticle,
			SiloPrefix:  firstSeg,
			KeywordSlug: extractCoreKeywordFromSearchSlug(m[1]),
			Volume:      vol,
			Group:       grp,
			Article:     art,
		}
	}
	artSeed := int(hashUint32(sha1Hex("leaf-article-map|"+clean))%uint32(spec.TotalPages)) + 1
	vol := ((artSeed - 1) / spec.PagesPerVolume()) + 1
	return parsedPyramidRoute{
		Kind:        pyramidRouteArticle,
		SiloPrefix:  firstSeg,
		KeywordSlug: extractCoreKeywordFromSearchSlug(secondSeg),
		Volume:      vol,
		Group:       1,
		Article:     artSeed,
	}
}

func isKnownTopicSiloSegment(seg string) bool {
	for _, arr := range topicSiloPrefixes {
		for _, pref := range arr {
			if seg == pref {
				return true
			}
		}
	}
	return false
}

// sanitizeKeywordTokenForPyramidPath 清理关键词为 URL 安全的短词根，并主动避开连续 "link" 子串（防止误触发 /link/ Hub 聚合路由）。
func sanitizeKeywordTokenForPyramidPath(raw string) string {
	slug := strings.Trim(legacySlug(strings.ToLower(strings.TrimSpace(raw))), "-")
	if slug == "" {
		return "android"
	}
	if strings.Contains(slug, "link") {
		slug = strings.ReplaceAll(slug, "link", "akses")
		slug = strings.Trim(slug, "-")
	}
	if len(slug) > 36 {
		slug = strings.Trim(slug[:36], "-")
	}
	if slug == "" {
		return "android"
	}
	return slug
}

func extractCoreKeywordFromSearchSlug(searchSlug string) string {
	s := strings.Trim(strings.ToLower(strings.TrimSpace(searchSlug)), "-")
	if s == "" {
		return ""
	}
	for _, mod := range slugStripModifiers {
		if strings.HasPrefix(mod, "-") && strings.HasSuffix(s, mod) && len(s) > len(mod) {
			s = strings.TrimSuffix(s, mod)
		} else if strings.HasSuffix(mod, "-") && strings.HasPrefix(s, mod) && len(s) > len(mod) {
			s = strings.TrimPrefix(s, mod)
		}
	}
	return strings.Trim(s, "-")
}

// collectLanguageKeywordCorpus 汇总当前语种的全量关键词池：
// 1) 优先纳入线上在库同语种外链的所有真实品牌锚文本（如印尼/越南当日主推站品牌词）；
// 2) 完整纳入 data/lan/<lang>/word.txt 全量词库（印尼 2,091 词 + 越南 296 词 + 葡语词库）；
// 3) 兜底纳入当前页抽样词，确保所有关键词都能在 10万/50万金字塔页的 URL 与标题中获得高关联度覆盖！
func collectLanguageKeywordCorpus(lang string, pageKeywords []string, snapshot *LegacySnapshot) []string {
	out := make([]string, 0, 512)
	seen := make(map[string]bool, 512)
	push := func(w string) {
		w = legacyTrim(w)
		if w == "" || len(w) < 2 || len(w) > 40 {
			return
		}
		// 跳过纯网址形式的裸域名锚文本，保留品牌词与搜索词
		if strings.Contains(w, "://") || strings.Contains(w, "/") {
			return
		}
		key := strings.ToLower(w)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, w)
	}
	if snapshot != nil {
		normLang := normalizeAnchorVariantLang(lang)
		for _, lk := range snapshot.ExternalLinks {
			if !lk.Enabled {
				continue
			}
			if normLang != "" && normalizeAnchorVariantLang(lk.Language) != normLang {
				continue
			}
			if lk.AnchorText != "" && !strings.Contains(lk.AnchorText, ".") {
				push(lk.AnchorText)
			}
		}
		if snapshot.LanguageBank != nil {
			if ld, ok := snapshot.LanguageBank.languages[lang]; ok && len(ld.words) > 0 {
				// 倒序+正序穿插：印尼词库尾部（品牌核心词）与头部（技术热词）均匀铺满全站
				n := len(ld.words)
				for i := 0; i < n; i++ {
					push(ld.words[n-1-i])
					if i < n {
						push(ld.words[i])
					}
				}
			}
		}
	}
	for _, kw := range pageKeywords {
		push(kw)
	}
	if len(out) == 0 {
		out = append(out, "android")
	}
	return out
}

// buildSearchableAPKSlug 将核心关键词包装为印尼、越南、巴西当地用户最常搜索的「关键词 + APK 关联词」URL 词根
// （严禁包含 "link" 子串以免误触发 /link/ 聚合路由）。
func buildSearchableAPKSlug(lang, rawKeyword string, variantIdx int) string {
	kw := sanitizeKeywordTokenForPyramidPath(rawKeyword)
	switch lang {
	case "id":
		patterns := []string{
			kw + "-apk",
			kw + "-apk-resmi",
			"download-" + kw + "-apk",
			"daftar-" + kw + "-apk",
			kw + "-login-apk",
			"unduh-" + kw + "-android",
			kw + "-apk-terbaru",
			"akses-" + kw + "-apk",
		}
		return patterns[variantIdx%len(patterns)]
	case "vn":
		patterns := []string{
			kw + "-apk",
			"tai-" + kw + "-apk",
			kw + "-apk-chinh-thuc",
			"dang-nhap-" + kw + "-apk",
			"tai-game-" + kw + "-apk",
			kw + "-apk-moi-nhat",
			"trang-chu-" + kw + "-apk",
			"cai-dat-" + kw + "-android",
		}
		return patterns[variantIdx%len(patterns)]
	case "pt":
		patterns := []string{
			kw + "-apk",
			"baixar-" + kw + "-apk",
			kw + "-apk-oficial",
			"entrar-" + kw + "-apk",
			"instalar-" + kw + "-android",
			kw + "-apk-atualizado",
		}
		return patterns[variantIdx%len(patterns)]
	default:
		patterns := []string{
			kw + "-apk",
			"download-" + kw + "-apk",
			kw + "-official-apk",
			kw + "-android-apk",
		}
		return patterns[variantIdx%len(patterns)]
	}
}

// buildSearchableAPKAnchor 生成与 URL 热搜词根一一对应的自然可读搜索短语标题（如 "Download 18HOKI APK Resmi"、"Tải JUN88 APK Chính Thức"）。
func buildSearchableAPKAnchor(lang, rawKeyword string, variantIdx, articleNum int) string {
	kw := legacyTrim(rawKeyword)
	if kw == "" {
		kw = "Android"
	}
	switch lang {
	case "id":
		patterns := []string{
			fmt.Sprintf("%s APK — Panduan & Spesifikasi (#%d)", kw, articleNum),
			fmt.Sprintf("%s APK Resmi Android (#%d)", kw, articleNum),
			fmt.Sprintf("Download %s APK Versi Stabil (#%d)", kw, articleNum),
			fmt.Sprintf("Daftar %s APK & Akses Seluler (#%d)", kw, articleNum),
			fmt.Sprintf("%s Login APK Android 6.0+ (#%d)", kw, articleNum),
			fmt.Sprintf("Unduh %s Android Paket Resmi (#%d)", kw, articleNum),
			fmt.Sprintf("%s APK Terbaru & Catatan Rilis (#%d)", kw, articleNum),
			fmt.Sprintf("Akses %s APK Cepat & Aman (#%d)", kw, articleNum),
		}
		return patterns[variantIdx%len(patterns)]
	case "vn":
		patterns := []string{
			fmt.Sprintf("%s APK — Cấu hình & Hướng dẫn (#%d)", kw, articleNum),
			fmt.Sprintf("Tải %s APK Cho Android (#%d)", kw, articleNum),
			fmt.Sprintf("%s APK Chính Thức Bản Ổn Định (#%d)", kw, articleNum),
			fmt.Sprintf("Đăng Nhập %s APK Di Động (#%d)", kw, articleNum),
			fmt.Sprintf("Tải Game %s APK Dung Lượng Nhẹ (#%d)", kw, articleNum),
			fmt.Sprintf("%s APK Mới Nhất & Ghi Chú (#%d)", kw, articleNum),
			fmt.Sprintf("Trang Chủ %s APK Truy Cập Nhanh (#%d)", kw, articleNum),
			fmt.Sprintf("Cài Đặt %s Android An Toàn (#%d)", kw, articleNum),
		}
		return patterns[variantIdx%len(patterns)]
	case "pt":
		patterns := []string{
			fmt.Sprintf("%s APK — Ficha & Guia Android (#%d)", kw, articleNum),
			fmt.Sprintf("Baixar %s APK Versão Estável (#%d)", kw, articleNum),
			fmt.Sprintf("%s APK Oficial para Android (#%d)", kw, articleNum),
			fmt.Sprintf("Entrar %s APK Acesso Móvel (#%d)", kw, articleNum),
			fmt.Sprintf("Instalar %s Android Verificado (#%d)", kw, articleNum),
			fmt.Sprintf("%s APK Atualizado & Notas (#%d)", kw, articleNum),
		}
		return patterns[variantIdx%len(patterns)]
	default:
		return fmt.Sprintf("Download %s APK Official Android Guide (#%d)", kw, articleNum)
	}
}

// resolvePyramidFocusedBrand 当请求落在带明确关键词词根的金字塔页面（如 /download-apk/daftar-18hoki-apk-p-384/）时，
// 从全量词库中匹配还原该词作为页面的主角 Brand，使页面的 URL、Title、H1、导语、评测正文围绕同一个「关键词+APK」深度展开，
// 显著提升谷歌对承载页与导出外链的主题相关性评分（Topic-Sensitive PageRank）。
func resolvePyramidFocusedBrand(defaultBrand, lang, normalizedPath, routePrefix string, pageKeywords []string, snapshot *LegacySnapshot, spec PartnerUniverseSpec) string {
	_, innerPath := detectPartnerMountSubdir(normalizedPath)
	route := parsePartnerPyramidRoute(innerPath, routePrefix, spec)
	if route.KeywordSlug == "" {
		return defaultBrand
	}
	corpus := collectLanguageKeywordCorpus(lang, pageKeywords, snapshot)
	for _, w := range corpus {
		if sanitizeKeywordTokenForPyramidPath(w) == route.KeywordSlug {
			return w
		}
	}
	return strings.ToUpper(strings.ReplaceAll(route.KeywordSlug, "-", " "))
}

// buildPartnerPyramidLinks 构建融合「全量印尼/越南关键词 + APK 热搜关联词」的三层金字塔内部链接网络
// （普通合作站 100,000 页 / 高权活跃大站 500,000 页，保留贡献 43.8% 蜘蛛流量的 /link/ 聚合总枢纽）：
func buildPartnerPyramidLinks(host, entryHost, normalizedPath, routePrefix, mountSubdir, lang, brand, pageHash string, keywords []string, snapshot *LegacySnapshot, recentBotHits uint64, now time.Time) []LegacyLink {
	if host == "" || host == entryHost || isTestOrInternalHost(host) {
		return nil
	}
	nowUTC := now.UTC()
	if now.IsZero() {
		nowUTC = time.Now().UTC()
	}
	prefixes := topicSiloPrefixes[lang]
	if len(prefixes) == 0 {
		prefixes = topicSiloPrefixes["en"]
	}
	spec := partnerPageUniverseSpec(host, recentBotHits)
	var innerPath string
	if mountSubdir == "" {
		mountSubdir, innerPath = detectPartnerMountSubdir(normalizedPath)
	} else {
		_, innerPath = detectPartnerMountSubdir(normalizedPath)
	}
	route := parsePartnerPyramidRoute(innerPath, routePrefix, spec)
	corpus := collectLanguageKeywordCorpus(lang, keywords, snapshot)
	pickCorpusWord := func(n int) string {
		if len(corpus) == 0 {
			return brand
		}
		w := corpus[(max(1, n)-1)%len(corpus)]
		if w == "" {
			return brand
		}
		return w
	}

	formatInternal := func(rawPath string) string {
		withPrefix := ApplyLegacyPrefix(rawPath, routePrefix)
		return prependMountSubdir(withPrefix, mountSubdir)
	}

	seenPath := make(map[string]bool, 68)
	out := make([]LegacyLink, 0, 24)
	addLink := func(title, rawPath string) {
		finalPath := formatInternal(rawPath)
		if finalPath == "" || seenPath[finalPath] {
			return
		}
		seenPath[finalPath] = true
		out = append(out, LegacyLink{Title: title, Path: finalPath})
	}

	edWord := editionSlugPrefix(lang)
	todayCompact := nowUTC.Format("20060102")
	todayISO := nowUTC.Format("2006-01-02")
	yestCompact := nowUTC.AddDate(0, 0, -1).Format("20060102")
	yestISO := nowUTC.AddDate(0, 0, -1).Format("2006-01-02")

	volPathFor := func(vol, grp int) (title, path string) {
		silo := prefixes[(vol-1)%len(prefixes)]
		kw := pickCorpusWord(vol * 7)
		kwSlug := sanitizeKeywordTokenForPyramidPath(kw) + "-apk"
		if grp > 1 {
			return localizedPyramidVolumeTitle(lang, kw, vol, grp), fmt.Sprintf("/%s/%s-vol-%d-g%d/", silo, kwSlug, vol, grp)
		}
		return localizedPyramidVolumeTitle(lang, kw, vol, 1), fmt.Sprintf("/%s/%s-vol-%d/", silo, kwSlug, vol)
	}

	articlePathFor := func(artNum int) (title, path string) {
		silo := prefixes[(artNum-1)%len(prefixes)]
		kw := pickCorpusWord(artNum)
		searchSlug := buildSearchableAPKSlug(lang, kw, artNum)
		return buildSearchableAPKAnchor(lang, kw, artNum, artNum), fmt.Sprintf("/%s/%s-p-%d/", silo, searchSlug, artNum)
	}

	switch route.Kind {
	case pyramidRouteVolume:
		silo := route.SiloPrefix
		if silo == "" {
			silo = prefixes[0]
		}
		// 1) 当前分卷分组所辖的 50 篇「关键词+APK」语义化详情页（100% 覆盖 10万/50万页）
		baseOffset := (route.Volume-1)*spec.PagesPerVolume() + (route.Group-1)*spec.PagesPerGroup
		for idx := 1; idx <= spec.PagesPerGroup; idx++ {
			artNum := baseOffset + idx
			if artNum > spec.TotalPages {
				break
			}
			t, p := articlePathFor(artNum)
			addLink(t, p)
		}
		// 2) 同卷其他分组切换导航（1 跳连通同卷 400/500 页）
		for g := 1; g <= spec.GroupsPerVol; g++ {
			if g == route.Group {
				continue
			}
			t, p := volPathFor(route.Volume, g)
			addLink(t, p)
		}
		// 3) 跨卷倍增接力跳转
		for _, step := range []int{1, 5, 23, 97} {
			nextVol := ((route.Volume - 1 + step) % spec.TotalVolumes) + 1
			t, p := volPathFor(nextVol, 1)
			addLink(t, p)
		}
		// 4) 返回一级栏目总页、当日新期号与 /link/ 聚合总枢纽
		addLink(localizedTopicTitle(lang, silo, brand, true), "/"+silo+"/")
		addLink(localizedEditionTitle(lang, brand, todayISO, 1), fmt.Sprintf("/%s/%s-%s-1", prefixes[0], edWord, todayCompact))
		addLink(localizedHubEntryTitle(lang, brand), "/link/")
		return out

	case pyramidRouteArticle:
		// 第 3 层底层叶子文章页：严格封顶路径深度，绝不继续向下衍生第 4 层子目录
		for i := 0; i < 4; i++ {
			pref := prefixes[i%len(prefixes)]
			addLink(localizedTopicTitle(lang, pref, brand, true), "/"+pref+"/")
		}
		tVol, pVol := volPathFor(route.Volume, route.Group)
		addLink(tVol, pVol)
		nextVol := (route.Volume % spec.TotalVolumes) + 1
		tNextVol, pNextVol := volPathFor(nextVol, 1)
		addLink(tNextVol, pNextVol)
		for _, step := range []int{1, 2, 3, 7, 19, 61} {
			nextArt := ((max(1, route.Article) - 1 + step) % spec.TotalPages) + 1
			tArt, pArt := articlePathFor(nextArt)
			addLink(tArt, pArt)
		}
		addLink(localizedEditionTitle(lang, brand, todayISO, 1), fmt.Sprintf("/%s/%s-%s-1", prefixes[0], edWord, todayCompact))
		addLink(localizedHubEntryTitle(lang, brand), "/link/")
		return out

	default:
		// 第 1 层入口页：输出 24 条融合「核心关键词 + APK 关联热搜词」的金字塔导读网格
		// 1) 3 条高关联「关键词+APK」常青专题页
		for i := 0; i < 3; i++ {
			pref := prefixes[i%len(prefixes)]
			kw := pickCorpusWord(int(hashUint32(sha1Hex(pageHash+"|evergreen-kw|"+strconv.Itoa(i)))) + i + 1)
			slug := buildSearchableAPKSlug(lang, kw, i)
			addLink(localizedTopicTitle(lang, pref, kw+" APK", false), "/"+pref+"/"+slug+"/")
		}
		// 2) 3 条最新期号专题文章（2 条今日 + 1 条昨日，极速推当日新上皇冠站）
		editions := []struct {
			pref, compact, iso string
			slot               int
		}{
			{prefixes[0], todayCompact, todayISO, 1},
			{prefixes[1%len(prefixes)], todayCompact, todayISO, 2},
			{prefixes[2%len(prefixes)], yestCompact, yestISO, 1},
		}
		for _, ed := range editions {
			addLink(localizedEditionTitle(lang, brand, ed.iso, ed.slot), fmt.Sprintf("/%s/%s-%s-%d", ed.pref, edWord, ed.compact, ed.slot))
		}
		// 3) 1 条 /link/ 聚合总枢纽（承接并放大 43.8% 历史主力蜘蛛池）
		addLink(localizedHubEntryTitle(lang, brand), "/link/")
		// 4) 12 条带核心品牌词+APK的分卷目录入口
		baseSeed := int(hashUint32(sha1Hex("pyramid-entry-vol|" + pageHash)))
		stride := max(1, spec.TotalVolumes/10)
		volCandidates := make([]int, 0, 12)
		volCandidates = append(volCandidates, 1, min(2, spec.TotalVolumes))
		for i := 0; i < 10; i++ {
			v := ((baseSeed + i*stride + i*7) % spec.TotalVolumes) + 1
			volCandidates = append(volCandidates, v)
		}
		for _, v := range volCandidates {
			tVol, pVol := volPathFor(v, 1)
			addLink(tVol, pVol)
		}
		// 5) 5 条带核心词+APK热搜长尾的底层详情页直通车
		artStride := max(1, spec.TotalPages/5)
		for i := 0; i < 5; i++ {
			artNum := ((baseSeed*13 + i*artStride + 37) % spec.TotalPages) + 1
			tArt, pArt := articlePathFor(artNum)
			addLink(tArt, pArt)
		}
		return out
	}
}

func localizedHubEntryTitle(lang, brand string) string {
	switch lang {
	case "id":
		return "Indeks Direktori APK Resmi & Rujukan " + brand
	case "vn":
		return "Tổng Hợp Chuyên Mục Tải APK " + brand
	case "pt":
		return "Diretório Geral APK Oficial " + brand
	default:
		return brand + " Official APK Reference Directory"
	}
}

func localizedPyramidVolumeTitle(lang, brand string, vol, group int) string {
	switch lang {
	case "id":
		if group > 1 {
			return fmt.Sprintf("Katalog %s APK Resmi — Seri #%d (Bagian %d)", brand, vol, group)
		}
		return fmt.Sprintf("Katalog Download %s APK Android — Seri #%d", brand, vol)
	case "vn":
		if group > 1 {
			return fmt.Sprintf("Danh Mục Tải %s APK — Tập #%d (Phần %d)", brand, vol, group)
		}
		return fmt.Sprintf("Danh Mục Tải %s APK Chính Thức — Tập #%d", brand, vol)
	case "pt":
		if group > 1 {
			return fmt.Sprintf("Catálogo Baixar %s APK — Volume #%d (Parte %d)", brand, vol, group)
		}
		return fmt.Sprintf("Catálogo %s APK Oficial Android — Volume #%d", brand, vol)
	default:
		if group > 1 {
			return fmt.Sprintf("Download %s APK Catalog — Vol. #%d (Part %d)", brand, vol, group)
		}
		return fmt.Sprintf("Download %s APK Android Catalog — Vol. #%d", brand, vol)
	}
}

// decoratePyramidPageTitle 为分卷目录页和「关键词+APK」详情页生成强主题相关性标题，且保证 10万/50万页零重复标题。
func decoratePyramidPageTitle(baseTitle, brand, lang, normalizedPath, routePrefix string, spec PartnerUniverseSpec) string {
	_, innerPath := detectPartnerMountSubdir(normalizedPath)
	route := parsePartnerPyramidRoute(innerPath, routePrefix, spec)
	switch route.Kind {
	case pyramidRouteVolume:
		return localizedPyramidVolumeTitle(lang, brand, route.Volume, route.Group)
	case pyramidRouteArticle:
		clean := strings.Trim(strings.ToLower(RemoveLegacyPrefix(innerPath, routePrefix)), "/")
		_, rest, ok := strings.Cut(clean, "/")
		if ok {
			seg, _, _ := strings.Cut(strings.Trim(rest, "/"), "/")
			if pyramidArticleSegPattern.MatchString(seg) {
				return buildSearchableAPKAnchor(lang, brand, route.Article, route.Article)
			}
		}
	}
	return baseTitle
}

// injectDormantPartnerIgnitionLink 在高权合作大站的金字塔子页（或外链未满 5 条的页面）上，
// 确定性地引出 1 条尚未来过谷歌蜘蛛的“沉睡真实域名合作站”首页链接，借高权站的充沛蜘蛛池把沉睡合作站唤醒。
func injectDormantPartnerIgnitionLink(p *LegacyPage, dormantPartners []string) {
	if p == nil || len(dormantPartners) == 0 {
		return
	}
	curRoot := partnerRampRootDomain(p.Host)
	candidates := make([]string, 0, len(dormantPartners))
	for _, d := range dormantPartners {
		d = strings.Trim(strings.ToLower(strings.TrimSpace(d)), ".")
		if d == "" || partnerRampRootDomain(d) == curRoot || isTestOrInternalHost(d) {
			continue
		}
		candidates = append(candidates, d)
	}
	if len(candidates) == 0 {
		return
	}
	if hashUint32(sha1Hex("dormant-ignite-gate|"+p.Hash))%4 != 0 {
		return
	}
	_, innerPath := detectPartnerMountSubdir(p.NormalizedPath)
	spec := partnerPageUniverseSpec(p.Host, 0)
	route := parsePartnerPyramidRoute(innerPath, p.RoutePrefix, spec)
	isPyramidSubpage := route.Kind == pyramidRouteVolume || route.Kind == pyramidRouteArticle
	if len(p.ExternalLinks) >= 5 && !isPyramidSubpage {
		return
	}
	chosen := candidates[int(hashUint32(sha1Hex("dormant-ignite-pick|"+p.Hash))%uint32(len(candidates)))]
	targetURL := "https://" + chosen + "/"
	for _, existing := range p.ExternalLinks {
		if strings.EqualFold(strings.TrimRight(existing.Path, "/"), "https://"+chosen) {
			return
		}
	}
	igniteLink := LegacyLink{
		Title:    chosen,
		Path:     targetURL,
		External: true,
	}
	if len(p.ExternalLinks) < 5 {
		p.ExternalLinks = append(p.ExternalLinks, igniteLink)
	} else {
		p.ExternalLinks[len(p.ExternalLinks)-1] = igniteLink
	}
}

// rewriteHubMountSubdir 当合作站通过 /_zzasset/ 等子目录挂载访问 /_zzasset/link/ 聚合页时，
// 自动将该聚合页上的日期归档翻页与面包屑链接补齐子目录前缀，保证蜘蛛在聚合页内继续点击 100% 不断链。
func rewriteHubMountSubdir(page *HubPage, mountSubdir string) {
	if page == nil || mountSubdir == "" {
		return
	}
	cleanMount := "/" + strings.Trim(mountSubdir, "/")
	if cleanMount == "/" {
		return
	}
	rewriteURL := func(raw string) string {
		if raw == "" {
			return raw
		}
		if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
			return prependMountSubdir(raw, cleanMount)
		}
		prefixHTTPS := "https://" + page.Domain
		prefixHTTP := "http://" + page.Domain
		for _, origin := range []string{prefixHTTPS, prefixHTTP} {
			if strings.HasPrefix(strings.ToLower(raw), strings.ToLower(origin)) {
				rest := raw[len(origin):]
				if rest == "" {
					rest = "/"
				}
				if strings.HasPrefix(rest, "/") {
					return origin + prependMountSubdir(rest, cleanMount)
				}
			}
		}
		return raw
	}
	for i := range page.DateNavigation {
		for j := range page.DateNavigation[i].Links {
			page.DateNavigation[i].Links[j].URL = rewriteURL(page.DateNavigation[i].Links[j].URL)
		}
	}
	for i := range page.Breadcrumbs {
		page.Breadcrumbs[i].URL = rewriteURL(page.Breadcrumbs[i].URL)
	}
}
