package site

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// LegacySnapshot is an immutable, already loaded public-rendering snapshot. The
// caller owns DB refreshes; BuildLegacyPage performs no IO and never reads a UA.
// Apps supply image fixtures only, even when their slug matches the request.
type LegacySnapshot struct {
	LanguageBank         *LanguageBank
	Apps                 []App
	DomainBindings       []DomainBinding
	ImageBindings        []DomainImageBinding
	LocalImageFiles      map[string]bool // URL keys from IndexLegacyLocalImageFiles
	Links                []SiteLink
	InternalDomains      []LegacyManagedLink
	ExternalLinks        []LegacyManagedLink
	MainExternalLinks    []LegacyManagedLink
	TitleSuffixes        map[string][]string
	Categories           []string
	Hosts                []string
	AppNames             []string
	GlobalWords          []string
	FallbackLanguage     string
	MaxRelatedLinks      *int // nil = PHP's 6; a pointer preserves explicit zero
	ShowListPanel        bool
	ShowSubdomainPanel   bool
	ShowExternalPanel    bool
	HubEnabled           bool
	HubTrigger           string    // default "link"; detection only, no hub aggregation
	EntryScripts         []string  // nil = /index.php and /799lh.php
	Preview              bool      // explicit preview routes only; sample images do not imply noindex
	Now                  time.Time // optional injected clock, UTC by default like PHP
	ActivePartnerDomains int       // active external partner root domains observed in recent window
	ActivePartnerList    []string  // sorted active external partner root domains in recent window
	PartnerBotHits       uint64    // recent verified search-bot hits observed for the current partner root domain
	DormantPartners      []string  // active real-domain partners with human traffic but zero search-bot crawls
}

// LegacyManagedLink contains the normalized repository row. PHPJSON preserves
// the original object's field order for SHA1 sorting when importing PHP data;
// a Go map would sort the keys and silently change the selected links.
type LegacyManagedLink struct {
	ID            uint            `json:"id"`
	Domain        string          `json:"domain"`
	Title         string          `json:"title,omitempty"`
	Path          string          `json:"path,omitempty"`
	Language      string          `json:"lang"`
	AnchorText    string          `json:"anchor_text,omitempty"`
	TargetURL     string          `json:"target_url,omitempty"`
	Category      string          `json:"category"`
	RecommendTier int             `json:"recommend_tier"`
	Weight        int             `json:"weight"`
	Enabled       bool            `json:"enabled"`
	Remark        string          `json:"remark"`
	PHPJSON       json.RawMessage `json:"-"`
	extHashCache  []byte
	intHashCache  []byte
}

type LegacyLink struct {
	Title    string `json:"title"`
	Path     string `json:"path"`
	Context  string `json:"context,omitempty"`
	External bool   `json:"external,omitempty"`
	Source   string `json:"source,omitempty"`
	Pinned   int    `json:"pinned,omitempty"`
}

// Preserve PHP's literal href attribute (including Unicode/spacing). Escaping
// the full attribute avoids html/template's additional URL percent encoding.
func (l LegacyLink) Href() template.HTMLAttr { return legacyHref(l.Path) }
func (p LegacyPage) Href(raw string) template.HTMLAttr {
	return legacyHref(relativeSameHostURL(raw, p.RequestHost, p.EntryHost, p.Host))
}
func (LegacyPage) AbsoluteHref(raw string) template.HTMLAttr { return legacyHref(raw) }
func legacyHref(url string) template.HTMLAttr {
	return template.HTMLAttr(`href="` + html.EscapeString(url) + `"`)
}

// relativeSameHostURL keeps same-site anchors on the current browser origin,
// including local preview ports, while preserving genuinely cross-site URLs.
// Canonical/alternate metadata deliberately bypasses this helper.
func relativeSameHostURL(raw string, requestHosts ...string) string {
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" || target.User != nil ||
		(target.Scheme != "" && target.Scheme != "http" && target.Scheme != "https") {
		return raw
	}
	targetHost := strings.TrimSuffix(strings.ToLower(target.Hostname()), ".")
	if targetHost == "" {
		return raw
	}
	matched := false
	for _, requestHost := range requestHosts {
		if requestHost == "" {
			continue
		}
		request, parseErr := url.Parse("//" + requestHost)
		if parseErr != nil {
			continue
		}
		requestName := strings.TrimSuffix(strings.ToLower(request.Hostname()), ".")
		if requestName != targetHost {
			continue
		}
		// Generated PHP navigation omits the port; let it inherit the browser's
		// current port. An explicit different port denotes another service and
		// must remain intact. Managed external links bypass this helper entirely.
		requestPort, requestHasPort := request.Port(), request.Port() != ""
		targetPort, targetHasPort := target.Port(), target.Port() != ""
		if targetHasPort && (!requestHasPort || requestPort != targetPort) {
			continue
		}
		matched = true
		break
	}
	if !matched {
		return raw
	}
	// Cut only the authority, preserving PHP's literal path/query/fragment,
	// including Unicode, percent escapes, empty '?' and empty '#'. Rebuilding
	// from url.URL would silently re-encode some of those bytes.
	authority := raw
	if target.Scheme != "" {
		authority = raw[strings.Index(raw, ":")+1:]
	}
	authority = strings.TrimPrefix(authority, "//")
	i := strings.IndexAny(authority, "/?#")
	if i < 0 {
		return "/"
	}
	path := authority[i:]
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	// A literal // or /\ prefix is an authority in browsers. Keep it a path
	// on this origin, rather than accidentally turning it into an external URL.
	if strings.HasPrefix(path, "//") || strings.HasPrefix(path, `/\`) {
		path = "/." + path
	}
	return path
}

type LegacyFAQ struct {
	Question string `json:"q"`
	Answer   string `json:"a"`
}

type LegacyVersion struct{ Version, Size, Date string }
type LegacyField struct{ Name, Value string }
type LegacyLinkGroup struct {
	Heading string
	Links   []LegacyLink
}
type LegacyImages struct {
	Primary     string
	Screenshots []string
	SEO         []string
}

type LegacyPage struct {
	StatusCode                                                                            int
	Config                                                                                SiteConfig
	Host, EntryHost, RequestHost, Scheme, RequestURI, HashURI, ClientIP                   string
	NormalizedPath, ContentPath, DisplayPath, RoutePrefix, MountSubdir                    string
	RequestedLanguage, Language, PageType, Hash, ContentHash                              string
	RecommendTierFilter                                                                   int
	RecommendFiltered                                                                     bool
	HomeFallback, HubRoute, Preview, SuppressCanonical, IsExternalPartner, IsEditionPage  bool
	RegionAgnosticLinks                                                                   bool
	LayoutVariant, ShellVariant, SectionOrder                                             int
	EditorialIntro                                                                        string
	LeadEditorialParagraphs                                                               []LeadEditorialParagraph
	BodyExternalLinks, TopicSiloLinks                                                     []LegacyLink
	TechDigest                                                                            DailyFreshDigest
	Comparison                                                                            PartnerComparisonBlock
	Title, Brand, Description                                                             string
	Keywords, Paragraphs                                                                  []string
	FAQ                                                                                   []LegacyFAQ
	Canonical, CanonicalHref, RawCanonical, BaseURL, SEOBaseURL                           string
	HomeURL, SEOHomeURL, GameURL, CategoryURL, KeywordURL                                 string
	Navigation, RelatedLinks, ListLinks, SubdomainLinks, ExternalLinks, MainExternalLinks []LegacyLink
	KeywordChips                                                                          []string
	SocialLinks, LegalLinks                                                               []LegacyLink
	FooterGroups                                                                          []LegacyLinkGroup
	ShowListPanel, ShowSubdomainPanel, ShowExternalPanel                                  bool
	Labels                                                                                map[string]string
	Images                                                                                LegacyImages
	Version, FileSize, PackageName, SHA256                                                string
	OldVersions                                                                           []LegacyVersion
	Info                                                                                  []LegacyField
	UpdatedDate, UpdatedISO, Year                                                         string
	RatingValue                                                                           float64
	RatingText                                                                            string
	RatingCount                                                                           int
	DisplayTitle, SEOKeywords, OGLocale, Robots                                           string
	JSONLD                                                                                []template.JS
	RecommendedHeading                                                                    string
	RecommendedHTML                                                                       template.HTML
	PartnerSVGIcon                                                                        template.HTML
	PartnerSVGPreviews                                                                    []template.HTML
}

// BuildLegacyPage ports the default ApkDetailRenderer/SeoRenderer pipeline.
// Every public slug/category/home request is a generated page (200), including
// sample slugs. The caller must reserve admin, health, static assets and APKs.
// HubRoute identifies the separately scoped spider aggregator. If the parent
// elects to serve this model there, it is PHP's detail fallback, not a hub port.
func BuildLegacyPage(r *http.Request, config SiteConfig, snapshot LegacySnapshot) (LegacyPage, error) {
	if r == nil {
		return LegacyPage{}, errors.New("legacy render requires a request")
	}
	if snapshot.LanguageBank == nil {
		return LegacyPage{}, errors.New("legacy render requires a language-bank snapshot")
	}
	// 非 hub 的公开请求一律渲染首页内容，内容只随 domain + 请求 IP 变化。
	p := legacyRequest(r, config, snapshot, true)
	p.Config = config
	p.StatusCode = http.StatusOK
	p.Preview = snapshot.Preview
	p.Keywords = snapshot.LanguageBank.Words(p.Language, p.Hash, 80, 0)
	if len(p.Keywords) == 0 {
		p.Keywords = legacyPickWords(snapshot.GlobalWords, p.Hash, 80)
	}
	p.Brand = "android"
	if len(p.Keywords) > 0 {
		p.Brand = p.Keywords[0]
	}
	isExtPartner := p.Host != "" && p.Host != p.EntryHost && !isTestOrInternalHost(p.Host)
	spec := partnerPageUniverseSpec(p.Host, snapshot.PartnerBotHits)
	if isExtPartner {
		p.Brand = resolvePyramidFocusedBrand(p.Brand, p.Language, p.NormalizedPath, p.RoutePrefix, p.Keywords, &snapshot, spec)
	}
	p.Title = legacyTitle(p.Brand, p.Hash, p.Language, snapshot)
	sentences := snapshot.LanguageBank.Sentences(p.Language, p.Hash, 8, 0)
	p.Paragraphs = legacyParagraphs(sentences, p.Title, p.Brand, p.Keywords)
	p.FAQ = []LegacyFAQ{
		{"Is this page stable?", "Yes. The normalized URL maps to a deterministic hash and produces stable content."},
		{"Does every request read MySQL?", "No. Public rendering uses local snapshots and in-memory lan by default."},
	}
	if len(sentences) > 4 {
		p.FAQ[0].Answer = sentences[4]
	}
	if len(sentences) > 5 {
		p.FAQ[1].Answer = sentences[5]
	}
	p.Labels = legacyLabelsFor(p.Language).Detail
	// Share text must reflect the origin that served this request, including a
	// non-default preview port. p.Host is intentionally PHP-normalized for SEO
	// and has already had its port removed.
	shareHost := p.RequestHost
	if shareHost == "" || p.Host != p.EntryHost {
		// 带 domain 参数（合作方转发）时显示合作方域名，不暴露本站入口域名
		shareHost = p.Host
	}
	p.RawCanonical = p.Scheme + "://" + shareHost + p.DisplayPath
	p.Canonical = "https://" + p.Host + p.DisplayPath
	// Absolute self canonical, but built from the request host rather than the
	// PHP-normalized SEO host. Behind A.com -> B this is still A's URL; it never
	// points search engines back to B. This matches the upstream page's absolute
	// canonical format without breaking the reverse-proxy boundary.
	p.CanonicalHref = p.RawCanonical
	p.BaseURL = p.Scheme + "://" + p.Host
	p.SEOBaseURL = "https://" + p.Host
	p.IsExternalPartner = p.Host != "" && p.Host != p.EntryHost && !isTestOrInternalHost(p.Host)
	if p.IsExternalPartner {
		// 外部合作站常通过反向代理（如 X-Seo-Gate-Proxy / /ext/ 子路径 / www 前缀剥离）接入，
		// 抑制显式 canonical 与 og:url 标签可彻底防止代理层误将上游主控域名注入 canonical，同时让 Googlebot 原生将当前真实抓取 URL 认定为自权威网址。
		p.SuppressCanonical = true
		p.MountSubdir, _ = detectPartnerMountSubdir(p.NormalizedPath)
	}
	p.HomeURL = prependMountSubdir(p.internalURL("/", false), p.MountSubdir)
	p.SEOHomeURL = p.internalURL("/", true)
	if p.MountSubdir != "" {
		p.SEOHomeURL = p.SEOBaseURL + p.MountSubdir + "/"
	}
	p.GameURL = prependMountSubdir(p.internalURL("/category/game", false), p.MountSubdir)
	p.CategoryURL = prependMountSubdir(p.internalURL("/category/adventure", false), p.MountSubdir)
	p.KeywordURL = prependMountSubdir(ApplyLegacyPrefix("/apps/"+legacySlug(p.Brand), p.RoutePrefix), p.MountSubdir)
	p.KeywordChips = phpKeywordChips(p.Keywords, p.Hash, p.Brand)
	_, _, p.IsEditionPage = parseEditionDateFromPath(p.NormalizedPath)
	if !p.IsEditionPage && p.MountSubdir != "" {
		_, inner := detectPartnerMountSubdir(p.NormalizedPath)
		_, _, p.IsEditionPage = parseEditionDateFromPath(inner)
	}
	if p.IsExternalPartner {
		p.Title = decoratePyramidPageTitle(p.Title, p.Brand, p.Language, p.NormalizedPath, p.RoutePrefix, spec)
	}
	legacyBuildLinks(&p, snapshot)
	if p.IsExternalPartner && spec.HighAuthority && len(snapshot.DormantPartners) > 0 {
		injectDormantPartnerIgnitionLink(&p, snapshot.DormantPartners)
	}
	legacyMetadata(&p, snapshot.Now)
	p.LayoutVariant = partnerLayoutVariant(p.Host, p.EntryHost)
	p.ShellVariant = p.LayoutVariant % 4
	p.SectionOrder = (p.LayoutVariant / 4) % 4
	p.EditorialIntro = diversifiedEditorialIntro(p.Language, p.Brand, p.Version, p.FileSize, p.Hash)
	var extraSentences []string
	if p.IsExternalPartner {
		p.Paragraphs, extraSentences = buildPartnerCleanParagraphs(snapshot.LanguageBank, sentences, p.Language, p.Brand, p.Version, p.FileSize, p.Hash)
		p.FAQ = buildLocalizedPartnerFAQs(p.Language, p.Brand, p.Version, p.FileSize, p.Hash)
		p.PartnerSVGIcon = buildPartnerInlineSVGIcon(p.Brand, p.Hash)
		p.PartnerSVGPreviews = buildPartnerInlineSVGPreviews(p.Language, p.Brand, p.Version, p.FileSize, p.Hash)
		p.Comparison = buildPartnerComparisonBlock(p.Language, p.Brand, p.Version, p.FileSize, p.Hash)
	} else if snapshot.LanguageBank != nil {
		if ld, ok := snapshot.LanguageBank.languages[p.Language]; ok {
			extraSentences = ld.sentences
		}
	}
	p.LeadEditorialParagraphs, p.BodyExternalLinks = buildContextualEditorialParagraphs(p.Paragraphs, p.ExternalLinks, extraSentences, p.Language, p.Brand, p.Hash, p.IsExternalPartner)
	p.TopicSiloLinks = buildPartnerPyramidLinks(p.Host, p.EntryHost, p.NormalizedPath, p.RoutePrefix, p.MountSubdir, p.Language, p.Brand, p.Hash, p.Keywords, &snapshot, snapshot.PartnerBotHits, snapshot.Now)
	p.TechDigest = buildEvergreenActionGuide(p.Language, p.Brand, p.Version, p.FileSize, p.Hash)
	if p.IsExternalPartner {
		// 外部合作站彻底剥离假二级域名 DNS 死链与页脚 20 条无意义薄页内链陷阱
		p.SubdomainLinks = nil
		p.ListLinks = nil
		p.Navigation = nil
		p.SocialLinks = nil
		p.FooterGroups = nil
		p.LegalLinks = nil
		p.OldVersions = nil
	}
	// Build the description from app metadata instead of taking the first random
	// corpus sentence. The content hash includes the description, so it must be
	// computed after this assignment.
	p.Description = legacyDescription(p)
	content := struct {
		Title       string      `json:"title"`
		Description string      `json:"description"`
		Brand       string      `json:"primary_keyword"`
		Paragraphs  []string    `json:"paragraphs"`
		FAQ         []LegacyFAQ `json:"faq"`
	}{p.Title, p.Description, p.Brand, p.Paragraphs, p.FAQ}
	digest := sha256.Sum256(legacyJSON(content))
	p.ContentHash = hex.EncodeToString(digest[:])
	if p.IsExternalPartner {
		// 合作站自身服务器不存在 /assets/ 目录，不输出任何会导致 404 裂图的相对静态图片引用
		p.Images = LegacyImages{}
	} else {
		p.Images = legacyLocalImages(p, config, snapshot)
	}
	legacyBuildSEO(&p)
	return p, nil
}

// Legacy JSON uses PHP's JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES.
// Go's HTML escaping would change content and managed-link hashes.
func legacyJSON(v any) []byte {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return []byte(strings.TrimSuffix(b.String(), "\n"))
}

func legacyMetadata(p *LegacyPage, now time.Time) {
	seed := int(hashUint32(sha1Hex(p.Hash)))
	p.Version = fmt.Sprintf("6.%d.0_%d", seed%8+1, 30000000+seed%9000000)
	p.FileSize = fmt.Sprintf("%.1f MB", 28+float64(seed%6800)/10)
	p.PackageName = "com." + legacySlug(p.Brand) + ".android"
	digest := sha256.Sum256([]byte(p.Hash))
	p.SHA256 = hex.EncodeToString(digest[:])
	for i := 0; i < 4; i++ {
		date := time.Date(2026, 5, 6, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -20-i*42)
		p.OldVersions = append(p.OldVersions, LegacyVersion{
			fmt.Sprintf("6.%d.0_%d", max(0, 2-i), 30000000+seed%8000000-i*8317),
			fmt.Sprintf("%.1f MB", float64(420+seed%180-i*11)), date.Format("Jan 2, 2006"),
		})
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	pubTime := now
	if p.IsExternalPartner {
		pubTime = honestPageTimestamp(now, p.Hash, p.NormalizedPath, "")
	}
	p.UpdatedDate, p.UpdatedISO, p.Year = pubTime.Format("Jan 2, 2006"), pubTime.Format("2006-01-02"), pubTime.Format("2006")
	p.RatingValue = float64(46+int(hashUint32(sha1Hex("rating-value|"+p.Hash)))%5) / 10
	p.RatingText = fmt.Sprintf("%.1f", p.RatingValue)
	p.RatingCount = 85000 + int(hashUint32(sha1Hex("rating-count|"+p.Hash)))%165000
	for _, row := range [][2]string{{"latest_version", p.Version}, {"info_category", p.Labels["category"]}, {"android_os", "Android 6.0+"}, {"file_size", p.FileSize}, {"developer_prefix", p.Brand}, {"available_on", "APK"}, {"content_rating", p.Labels["content_rating_value"]}, {"package_name", p.PackageName}} {
		p.Info = append(p.Info, LegacyField{p.Labels[row[0]], row[1]})
	}
}
