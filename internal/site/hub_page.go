package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var ErrNotHubRoute = errors.New("request is not an enabled hub route")

type HubArticle struct {
	Heading string   `json:"heading"`
	Lead    string   `json:"lead"`
	Link    *HubLink `json:"link"`
	Tail    string   `json:"tail"`
}
type HubResource struct {
	Keyword   string `json:"keyword"`
	Anchor    string `json:"anchor"`
	URL       string `json:"url"`
	Domain    string `json:"domain"`
	Summary   string `json:"summary"`
	Paragraph string `json:"paragraph"`
	Website   string `json:"website"`
	Image     string `json:"image"`
}

func (r HubResource) Href() template.HTMLAttr        { return legacyHref(r.URL) }
func (r HubResource) WebsiteHref() template.HTMLAttr { return legacyHref(r.Website) }

type HubImages struct {
	Primary     string   `json:"primary"`
	Screenshots []string `json:"screenshots"`
	Alt         string   `json:"alt"`
}
type HubAlternate struct{ Language, URL string }

func (a HubAlternate) Href() template.HTMLAttr { return legacyHref(a.URL) }

type HubPage struct {
	StatusCode                                                   int
	Config                                                       HubConfig
	Scheme, Domain, RequestHost, Path, Language, Hash            string
	Brand, Title, Description, IntroText, PageURL, CanonicalHref string
	RequestedDate, NavigationDate, SnapshotDate, HonestModifiedISO string
	PoolSize                                                       int
	SuppressCanonical, IsExternalPartner                           bool
	Subdomains                                                   []HubSubdomain
	DateNavigation                                               []HubDateGroup
	LeftLinks, DisplayLeftLinks, BottomLinks                     []HubLink
	TopicSiloLinks                                               []LegacyLink
	ArticleBlocks, LeadArticles, RestArticles                    []HubArticle
	ResourceCards                                                []HubResource
	FAQ                                                          []LegacyFAQ
	RelatedPages, Breadcrumbs                                    []HubLink
	Labels, Sections                                             map[string]string
	Images                                                       HubImages
	Alternates                                                   []HubAlternate
	JSONLD                                                       []template.JS
	RecommendedHeading                                           string
	RecommendedHTML                                              template.HTML
	PartnerSVGBanner                                             template.HTML
}

func (p HubPage) Href(u string) template.HTMLAttr {
	return legacyHref(relativeSameHostURL(u, p.RequestHost, p.Domain))
}
func (HubPage) AbsoluteHref(u string) template.HTMLAttr { return legacyHref(u) }

type hubCopy struct {
	I18n     map[string]string `json:"i18n"`
	Intro    []string          `json:"intro"`
	Sections map[string]string `json:"sections"`
	Pack     struct {
		Related              []string     `json:"related"`
		ResourceDescriptions []string     `json:"resource_descriptions"`
		Article              []HubArticle `json:"article"`
		FAQ                  []LegacyFAQ  `json:"faq"`
	} `json:"pack"`
	Resource struct {
		Sentences  []string `json:"sentences"`
		Paragraphs []string `json:"paragraphs"`
	} `json:"resource"`
}

var hubCopies = func() map[string]hubCopy {
	var packs map[string]hubCopy
	if err := json.Unmarshal([]byte(hubCopyJSON), &packs); err != nil {
		panic(err)
	}
	return packs
}()
var hubBrandPath = regexp.MustCompile(`(?i)/([a-z0-9-]+)apk`)
var hubSlugPattern = regexp.MustCompile(`(?i)[^a-z0-9]+`)
var hubTLD = regexp.MustCompile(`(?i)\.[a-z0-9-]+$`)
var hubWebsite = regexp.MustCompile(`(?i)^https?://[^\s<>"']+$`)

// BuildHubPage resolves public hub requests using snapshot inputs only. It
// deliberately does not read User-Agent, use Redis/SQL, or request any APK.
// ErrNotHubRoute is the only signal to fall through to the detail renderer.
func BuildHubPage(r *http.Request, config SiteConfig, legacy LegacySnapshot, snapshot HubSnapshot) (HubPage, error) {
	if r == nil {
		return HubPage{}, errors.New("hub render requires a request")
	}
	if legacy.LanguageBank == nil {
		legacy.LanguageBank = &LanguageBank{}
	}
	req := legacyRequest(r, config, legacy, false)
	mountSubdir, innerHubPath := detectPartnerMountSubdir(req.NormalizedPath)
	if !ShouldHandleHub(req.NormalizedPath, snapshot.Config) && !(mountSubdir != "" && ShouldHandleHub(innerHubPath, snapshot.Config)) {
		return HubPage{}, ErrNotHubRoute
	}
	cfg := hubConfig(snapshot.Config)
	requestedLang := req.RequestedLanguage
	lang := requestedLang
	if _, ok := hubCopies[lang]; !ok {
		lang = "en"
	}
	hash := sha1Hex(req.Scheme + "|" + req.Host + "|" + req.ClientIP + "|" + lang + "|" + req.EntryHost + "|" + req.HashURI)
	brand := "APK Hub"
	if m := hubBrandPath.FindStringSubmatch(req.NormalizedPath); m != nil && strings.Trim(m[1], "-") != "" {
		brand = strings.ToUpper(strings.ReplaceAll(strings.Trim(m[1], "-"), "-", " "))
	} else {
		names := []string{}
		for _, name := range legacy.AppNames {
			if name != "" && name != "0" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			brand = names[int(hubHex(hash, 0, 8)%uint64(len(names)))]
		}
	}
	wordLang := legacy.LanguageBank.legacyEffectiveLanguage(lang, legacy.FallbackLanguage, config.DefaultLanguage)
	words := legacy.LanguageBank.Words(wordLang, hash, 1, 0)
	if len(words) == 0 {
		words = legacyPickWords(legacy.GlobalWords, hash, 1)
	}
	if len(words) > 0 && legacyTrim(words[0]) != "" {
		brand = legacyTrim(words[0])
	}
	brand = legacyTrim(brand)
	if brand == "" {
		brand = "APK"
	}
	now := legacy.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	date := ""
	q := legacyQuery(req.RequestURI)
	for _, key := range []string{"date", "d", "day"} {
		if v, ok := q[key]; ok {
			date = NormalizeHubDate(v)
			break
		}
	}
	if d, _, ok := ParseHubDateRoute(req.NormalizedPath, cfg.DateNavNumMax); ok {
		date = d
	} else if mountSubdir != "" {
		if d2, _, ok2 := ParseHubDateRoute(innerHubPath, cfg.DateNavNumMax); ok2 {
			date = d2
		}
	}
	images := hubLocalImages(req, config, legacy, brand, hash)
	recommendTier, recommendFiltered := req.RecommendTierFilter, req.RecommendFiltered
	partnerHost := ""
	if partnerRampRootDomain(req.Host) != "" && partnerRampRootDomain(req.Host) != partnerRampRootDomain(req.EntryHost) {
		partnerHost = req.Host
	}
	filterLang := requestedLang
	if req.RegionAgnosticLinks {
		filterLang = "*"
	}
	page := buildHubPage(req.Scheme, req.Host, req.NormalizedPath, lang, filterLang, hash, brand, date, now, cfg, legacy, snapshot, images, recommendTier, recommendFiltered, partnerHost)
	page.SuppressCanonical = page.SuppressCanonical || req.SuppressCanonical
	if page.SuppressCanonical {
		page.Alternates = nil
	}
	page.TopicSiloLinks = buildPartnerPyramidLinks(req.Host, req.EntryHost, req.NormalizedPath, req.RoutePrefix, mountSubdir, lang, brand, hash, nil, &legacy, legacy.PartnerBotHits, now)
	if mountSubdir != "" && page.IsExternalPartner {
		rewriteHubMountSubdir(&page, mountSubdir)
	}
	page.RequestHost = r.Host
	if page.RequestHost != "" && req.Host == req.EntryHost {
		page.CanonicalHref = page.Scheme + "://" + page.RequestHost + hubPageHref(page.Path, page.Language)
	}
	return page, nil
}

func buildHubPage(scheme, domain, path, lang, filterLang, hash, brand, date string, now time.Time, cfg HubConfig, legacy LegacySnapshot, snapshot HubSnapshot, images HubImages, recommendTier int, recommendFiltered bool, partnerHost ...string) HubPage {
	if normalized := NormalizeHubDomain(domain); normalized != "" {
		domain = normalized
	}
	copy := hubCopies[lang]
	p := HubPage{StatusCode: http.StatusOK, Config: cfg, Scheme: scheme, Domain: domain, Path: path, Language: lang, Hash: hash, Brand: brand, RequestedDate: date, Labels: map[string]string{}, Sections: map[string]string{}, Alternates: []HubAlternate{}, RelatedPages: []HubLink{}, Breadcrumbs: []HubLink{}, ArticleBlocks: []HubArticle{}, ResourceCards: []HubResource{}, FAQ: []LegacyFAQ{}}
	p.Title = legacyTrim(brand + copy.I18n["page.title_suffix"])
	if items := legacy.TitleSuffixes[lang]; len(items) > 0 {
		suffix := legacyTrim(items[int(hubHex(sha1Hex(legacyLower(lang)+"|title_suffix|"+hash), 0, 8)%uint64(len(items)))])
		if suffix != "" {
			p.Title = hubTitle(suffix, brand)
		}
	}
	for key, value := range copy.I18n {
		p.Labels[strings.ReplaceAll(key, ".", "_")] = strings.Replace(value, "%s", brand, 1)
	}
	p.Description = p.Labels["page_description"]
	for key, value := range copy.Sections {
		p.Sections[key] = strings.ReplaceAll(value, "{brand}", brand)
	}
	p.PageURL = hubPageURL(scheme, domain, path, lang)
	// Absolute fallback for direct callers and ?domain= forwarders. BuildHubPage
	// overrides this with RequestHost when serving direct/reverse-proxy requests.
	p.CanonicalHref = hubPageURL(scheme, domain, path, lang)
	today := now.Format("2006-01-02")
	pHost := ""
	if len(partnerHost) > 0 {
		pHost = partnerHost[0]
	}
	p.IsExternalPartner = pHost != "" && !isTestOrInternalHost(pHost)
	if p.IsExternalPartner {
		p.SuppressCanonical = true
	}
	if !p.IsExternalPartner {
		for _, language := range []string{"en", "th", "id", "vn", "pt", "x-default"} {
			target := language
			if target == "x-default" {
				target = "en"
			}
			p.Alternates = append(p.Alternates, HubAlternate{language, hubPageURL(scheme, domain, path, target)})
		}
	}
	sourceHost := pHost
	if sourceHost == "" {
		sourceHost = domain
	}
	if filterLang == "" {
		filterLang = lang
	}
	selectCfg := cfg
	if p.IsExternalPartner {
		// 外部合作站聚合专题页精简至 6 条以内高价值外链，100% 嵌进专题评测正文段落，彻底去目录化
		selectCfg.ExternalMin = min(6, max(4, cfg.ExternalMin))
		selectCfg.ExternalMax = 6
		selectCfg.BottomLinkCount = 0
	}
	p.LeftLinks, p.BottomLinks, p.SnapshotDate, p.PoolSize = hubSelectLinksForSourceWithLang(hash, date, today, filterLang, selectCfg, legacy, snapshot, recommendTier, recommendFiltered, pHost, sourceHost)
	langByURL := map[string]string{}
	for _, r := range legacy.ExternalLinks {
		if r.TargetURL != "" && r.Language != "" {
			langByURL[r.TargetURL] = r.Language
		}
	}
	for id, rec := range snapshot.ExternalRecords {
		if rec.TargetURL != "" {
			if l := snapshot.RecordLanguages[id]; l != "" {
				langByURL[rec.TargetURL] = l
			}
		}
	}
	for i := range p.LeftLinks {
		p.LeftLinks[i].Context = localizedExternalLinkContext(lang, langByURL[p.LeftLinks[i].URL], p.LeftLinks[i].Anchor, p.LeftLinks[i].Domain, p.LeftLinks[i].URL, brand, hash, i)
	}
	if p.IsExternalPartner {
		// 外部合作站绝不捏造不存在的假二级域名 DNS 死链
		p.Subdomains = nil
	} else {
		p.Subdomains = HubSubdomainNavigation(domain, cfg.SubdomainCount, hash, snapshot.Subdomains[NormalizeHubDomain(domain)])
	}
	p.NavigationDate = NormalizeHubDate(date)
	if p.NavigationDate == "" {
		p.NavigationDate = today
	}
	p.HonestModifiedISO = p.NavigationDate
	if p.IsExternalPartner {
		p.HonestModifiedISO = honestPageTimestamp(now, hash, path, date).Format("2006-01-02")
	}
	navMax := cfg.DateNavNumMax
	if p.IsExternalPartner && (navMax <= 0 || navMax > 4) {
		navMax = 3 // 精简近期新增日期专题归档入口，引导蜘蛛抓取每日新上皇冠站
	}
	p.DateNavigation = HubDateNavigation(scheme, domain, lang, p.NavigationDate, navMax, hash)
	all := append(append([]HubLink{}, p.LeftLinks...), p.BottomLinks...)
	replace := strings.NewReplacer("{brand}", brand, "{year}", p.HonestModifiedISO[:4], "{count}", fmt.Sprint(len(all)+len(p.Subdomains)))
	if len(copy.Intro) > 0 {
		p.IntroText = replace.Replace(copy.Intro[int(hubHex(hash, 24, 8)%uint64(len(copy.Intro)))])
	}
	if p.IsExternalPartner {
		p.Images = HubImages{}
		p.PartnerSVGBanner = buildPartnerInlineHubBanner(brand, p.HonestModifiedISO, hash)
	} else {
		p.Images = images
	}
	contentDate := p.SnapshotDate
	if contentDate == "" {
		contentDate = today
	}
	if p.IsExternalPartner {
		contentDate = p.HonestModifiedISO
	}
	if n := len(copy.Pack.Article); n > 0 {
		articleTarget := min(5, n)
		if p.IsExternalPartner && len(all) > articleTarget {
			articleTarget = min(6, len(all))
		}
		offset := int(hubHex(hash, 8, 8) % uint64(n))
		for i := 0; i < articleTarget; i++ {
			a := copy.Pack.Article[(offset+i)%n]
			d := brand
			if i < len(all) {
				link := all[i]
				if link.Domain != "" {
					d = link.Domain
				}
				// 保留真实品牌词作为正文首链锚文本，遵循 Google First-Link-Priority，在外部合作站按 6:2:2 黄金白帽比例自然变化锚文本。
				if legacyTrim(link.Anchor) == "" {
					link.Anchor = map[string]string{"id": "cek di sini", "en": "check here", "th": "ตรวจสอบที่นี่", "vn": "kiểm tra tại đây", "pt": "acesse aqui"}[lang]
				} else if p.IsExternalPartner {
					link.Anchor = diversifyPartnerAnchorText(link.Anchor, link.URL, lang, hash, i)
				}
				a.Link = &link
			}
			repl := strings.NewReplacer("{brand}", brand, "{domain}", d, "{date}", contentDate)
			a.Heading = strings.ReplaceAll(a.Heading, "{brand}", brand)
			if p.IsExternalPartner && i >= n {
				a.Heading = a.Heading + " — " + d
			}
			a.Lead = repl.Replace(a.Lead)
			a.Tail = repl.Replace(a.Tail)
			p.ArticleBlocks = append(p.ArticleBlocks, a)
		}
	}
	p.LeadArticles = p.ArticleBlocks[:min(3, len(p.ArticleBlocks))]
	p.RestArticles = p.ArticleBlocks[min(3, len(p.ArticleBlocks)):]
	if p.IsExternalPartner {
		// 外部真实合作站 100% 外链已全部嵌入 ArticleBlocks 专题正文中，彻底清空下方网格与底部裸链目录框
		p.DisplayLeftLinks = nil
		p.LeftLinks = nil
		p.BottomLinks = nil
	} else {
		// 额外用独立盐抽最多 8 条替补候选，补齐被顶部正文 ArticleBlocks 占用的前 5 个名额，使页面展示外链 100% 零同页重复
		extraCfg := cfg
		extraCfg.ExternalMin = min(max(len(p.LeftLinks)+8, 16), max(cfg.ExternalMax+8, 16))
		extraCfg.ExternalMax = extraCfg.ExternalMin
		extraLeft, _, _, _ := hubSelectLinksForSourceWithLang(sha1Hex(hash+"|dedup-refill"), date, today, filterLang, extraCfg, legacy, snapshot, recommendTier, recommendFiltered, pHost, sourceHost)
		for i := range extraLeft {
			extraLeft[i].Context = localizedExternalLinkContext(lang, langByURL[extraLeft[i].URL], extraLeft[i].Anchor, extraLeft[i].Domain, extraLeft[i].URL, brand, hash, len(p.LeftLinks)+i)
		}
		p.DisplayLeftLinks = deduplicateHubDisplayLinks(p.ArticleBlocks, p.LeftLinks, p.BottomLinks, extraLeft)
	}
	for i, link := range all[:min(12, len(all))] {
		image := p.Images.Primary
		if len(p.Images.Screenshots) > 0 {
			image = p.Images.Screenshots[i%len(p.Images.Screenshots)]
		}
		p.ResourceCards = append(p.ResourceCards, hubResource(copy, link, brand, hash, image))
	}
	for _, faq := range copy.Pack.FAQ {
		repl := strings.NewReplacer("{brand}", brand, "{date}", contentDate)
		p.FAQ = append(p.FAQ, LegacyFAQ{Question: repl.Replace(faq.Question), Answer: repl.Replace(faq.Answer)})
	}
	if !p.IsExternalPartner {
		for i, suffix := range []string{"resmi", "apk", "masuk", "unduh", "lokasi", "diskusi"} {
			p.RelatedPages = append(p.RelatedPages, HubLink{Anchor: strings.ReplaceAll(copy.Pack.Related[i], "{brand}", brand), URL: hubPageHref("/"+hubSlug(brand)+suffix+"/", lang)})
		}
	}
	for _, crumb := range [][2]string{{"Home", "/"}, {"APK Hub", "/apk/"}, {brand, "/" + hubSlug(brand) + "apk/"}} {
		p.Breadcrumbs = append(p.Breadcrumbs, HubLink{Anchor: crumb[0], URL: hubPageHref(crumb[1], lang)})
	}
	hubJSONLD(&p)
	return p
}

func hubTitle(suffix, brand string) string {
	if strings.Contains(suffix, "{keyword}") || strings.Contains(suffix, "{category}") {
		return legacyTrim(strings.NewReplacer("{keyword}", brand, "{category}", "").Replace(suffix))
	}
	if strings.Contains(suffix, "%s") {
		suffix = strings.Replace(suffix, "%s", brand, 1)
		suffix = strings.Replace(suffix, "%s", "", 1)
		return legacyTrim(strings.ReplaceAll(suffix, "%%", "%"))
	}
	return legacyTrim(brand + " " + suffix)
}
func hubSlug(s string) string {
	s = strings.Trim(legacyLower(hubSlugPattern.ReplaceAllString(foldLatinDiacritics(s), "-")), "-")
	if s == "" {
		return "apk"
	}
	return s
}

var ptLinkContextTemplates = []string{
	"Acesse a página oficial do {keyword} em {domain} para conferir informações atualizadas, guia rápido e compatibilidade no Android.",
	"Consulte os recursos verificados de {keyword} através de {domain}, com acesso direto, detalhes técnicos e suporte móvel.",
	"Portal dedicado ao aplicativo {keyword} ({domain}) com instruções de instalação segura, notas de versão e navegação otimizada.",
	"Explore a plataforma oficial {keyword} disponível em {domain} para dispositivos móveis Android com carregamento rápido e estável.",
	"Referência completa sobre {keyword} publicada em {domain}, reunindo perguntas frequentes, especificações e acesso oficial.",
	"Confira os detalhes mais recentes de {keyword} diretamente em {domain}, preparado para experiência móvel fluida no Brasil.",
}

func localizedExternalLinkContext(pageLang, linkLang, anchor, domain, targetURL, brand, hash string, index int) string {
	if domain == "" {
		domain = hubURLHost(targetURL)
	}
	keyword := legacyTrim(anchor)
	if keyword == "" {
		if domain != "" {
			keyword = hubTLD.ReplaceAllString(domain, "")
		} else {
			keyword = brand
		}
	}
	keyword = keyword[:min(120, len(keyword))]

	effectiveLang := legacyLower(legacyTrim(linkLang))
	if effectiveLang == "" || effectiveLang == "global" {
		effectiveLang = legacyLower(legacyTrim(pageLang))
	}
	var templates []string
	if effectiveLang == "pt" || strings.HasPrefix(effectiveLang, "pt-") {
		templates = ptLinkContextTemplates
	} else {
		c, ok := hubCopies[effectiveLang]
		if !ok {
			c, ok = hubCopies[legacyLower(legacyTrim(pageLang))]
		}
		if !ok {
			c = hubCopies["en"]
		}
		templates = make([]string, 0, len(c.Resource.Sentences)+len(c.Pack.ResourceDescriptions))
		templates = append(templates, c.Resource.Sentences...)
		templates = append(templates, c.Pack.ResourceDescriptions...)
	}
	if len(templates) == 0 {
		return ""
	}
	pickIdx := int((hubHex(sha1Hex(hash+"|link-ctx|"+targetURL), 0, 8) + uint64(index)) % uint64(len(templates)))
	repl := strings.NewReplacer("{keyword}", keyword, "{brand}", brand, "{domain}", domain)
	return legacyTrim(repl.Replace(templates[pickIdx]))
}

func hubLinkContext(copy hubCopy, link HubLink, brand, hash string, index int) string {
	domain := link.Domain
	if domain == "" {
		domain = hubURLHost(link.URL)
	}
	keyword := legacyTrim(link.Anchor)
	if keyword == "" {
		if domain != "" {
			keyword = hubTLD.ReplaceAllString(domain, "")
		} else {
			keyword = brand
		}
	}
	keyword = keyword[:min(120, len(keyword))]
	templates := make([]string, 0, len(copy.Resource.Sentences)+len(copy.Pack.ResourceDescriptions))
	templates = append(templates, copy.Resource.Sentences...)
	templates = append(templates, copy.Pack.ResourceDescriptions...)
	if len(templates) == 0 {
		return ""
	}
	pickIdx := int((hubHex(sha1Hex(hash+"|link-ctx|"+link.URL), 0, 8) + uint64(index)) % uint64(len(templates)))
	repl := strings.NewReplacer("{keyword}", keyword, "{brand}", brand, "{domain}", domain)
	return legacyTrim(repl.Replace(templates[pickIdx]))
}

func hubResource(copy hubCopy, link HubLink, brand, hash, image string) HubResource {
	domain := link.Domain
	if domain == "" {
		domain = hubURLHost(link.URL)
	}
	keyword := legacyTrim(link.Anchor)
	if keyword == "" {
		if domain != "" {
			keyword = hubTLD.ReplaceAllString(domain, "")
		} else {
			keyword = link.URL
		}
	}
	keyword = keyword[:min(120, len(keyword))]
	repl := strings.NewReplacer("{keyword}", keyword, "{brand}", brand, "{domain}", domain)
	pick := func(field string, items []string) string {
		if len(items) == 0 {
			return ""
		}
		return repl.Replace(items[int(hubHex(sha1Hex(hash+"|"+field+"|"+link.URL), 0, 8)%uint64(len(items)))])
	}
	website := legacyTrim(link.URL)
	if !hubWebsite.MatchString(website) {
		website = ""
	}
	return HubResource{Keyword: keyword, Anchor: keyword, URL: link.URL, Domain: domain, Summary: pick("summary", copy.Resource.Sentences), Paragraph: pick("paragraph", copy.Resource.Paragraphs), Website: website, Image: image}
}

func hubJSONLD(p *HubPage) {
	items := []any{}
	for _, r := range p.ResourceCards {
		item := map[string]any{"@type": "ListItem", "position": len(items) + 1, "name": r.Keyword, "url": r.URL}
		if r.Image != "" {
			item["image"] = r.Image
		}
		items = append(items, item)
	}
	for _, l := range p.LeftLinks[:min(len(p.LeftLinks), max(0, 20-len(p.ResourceCards)))] {
		items = append(items, map[string]any{"@type": "ListItem", "position": len(items) + 1, "name": l.Anchor, "url": l.URL})
	}
	crumbs := []any{}
	for i, c := range p.Breadcrumbs {
		item := c.URL
		if strings.HasPrefix(item, "/") {
			item = p.Scheme + "://" + p.Domain + item
		}
		crumbs = append(crumbs, map[string]any{"@type": "ListItem", "position": i + 1, "name": c.Anchor, "item": item})
	}
	faq := []any{}
	for _, f := range p.FAQ {
		faq = append(faq, map[string]any{"@type": "Question", "name": f.Question, "acceptedAnswer": map[string]any{"@type": "Answer", "text": f.Answer}})
	}
	if p.IsExternalPartner {
		// 外部合作站彻底移除暴露外链列表的 ItemList 与破损图片，只保留诚实恒定时间的标准 Article + BreadcrumbList + FAQPage
		pubISO := p.HonestModifiedISO
		if pubISO == "" {
			pubISO = p.NavigationDate
		}
		articleObj := map[string]any{"@context": "https://schema.org", "@type": "Article", "headline": p.Title, "inLanguage": htmlLanguage(p.Language), "description": p.Description, "datePublished": pubISO, "dateModified": pubISO}
		if !p.SuppressCanonical && p.CanonicalHref != "" {
			articleObj["mainEntityOfPage"] = p.CanonicalHref
		}
		nodes := []any{
			articleObj,
			map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": crumbs},
		}
		if len(faq) > 0 {
			nodes = append(nodes, map[string]any{"@context": "https://schema.org", "@type": "FAQPage", "mainEntity": faq})
		}
		for _, data := range nodes {
			b, _ := json.Marshal(data)
			p.JSONLD = append(p.JSONLD, template.JS(b))
		}
		return
	}
	for _, data := range []any{map[string]any{"@context": "https://schema.org", "@type": "CollectionPage", "name": p.Title, "inLanguage": htmlLanguage(p.Language), "url": p.PageURL, "description": p.Description, "dateModified": p.NavigationDate, "image": p.Images.Screenshots, "mainEntity": map[string]any{"@type": "ItemList", "numberOfItems": len(items), "itemListElement": items}}, map[string]any{"@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": crumbs}, map[string]any{"@context": "https://schema.org", "@type": "FAQPage", "mainEntity": faq}} {
		// Escape HTML delimiters while retaining identical parsed JSON values.
		b, _ := json.Marshal(data)
		p.JSONLD = append(p.JSONLD, template.JS(b))
	}
}

// RenderHubPage also supports callers without the server's pageRenderer.
func RenderHubPage(w io.Writer, page HubPage) error {
	return parsePageTemplates().ExecuteTemplate(w, "hub.html", page)
}
