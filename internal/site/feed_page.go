package site

import (
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// FeedPage is the standalone upstream-style "Link Terkait" access page.
// The upstream fragment is sanitized by RecommendationFeed; recommend then
// replaces some of its list items with the site's own external links.
type FeedPage struct {
	Language string
	Title    string
	Domain   string
	Path     string
	FeedHTML template.HTML
}

func feedPageHandler(renderer pageRenderer, runtime *Runtime, opts RouterOptions) gin.HandlerFunc {
	return func(c *gin.Context) {
		if opts.SearchBotOnly {
			c.Header("Vary", "User-Agent")
			if !isVerifiedSearchBotRequest(c.Request, c.ClientIP()) {
				c.Data(http.StatusOK, "text/html; charset=utf-8", nil)
				return
			}
			c.Header("Cache-Control", "private, no-store, no-cache, must-revalidate")
			c.Header("Pragma", "no-cache")
			cdnCtrl := cdnCacheControlHeader(time.Now().UTC(), runtime)
			c.Header("CDN-Cache-Control", cdnCtrl)
			c.Header("Cloudflare-CDN-Cache-Control", cdnCtrl)
		}
		snapshot := runtime.Snapshot()
		if snapshot == nil {
			c.Status(http.StatusServiceUnavailable)
			return
		}

		raw := c.Request.RequestURI
		if raw == "" {
			raw = c.Request.URL.RequestURI()
		}
		query := legacyQuery(raw)

		domain := strings.TrimSpace(query["domain"])
		if domain == "" {
			domain = c.Request.Host
		}
		domain = normalizePHPHost(domain)
		if domain == "" {
			c.Status(http.StatusBadRequest)
			return
		}

		requestPath := strings.TrimSpace(query["path"])
		if requestPath == "" {
			requestPath = c.Request.URL.Path
		}
		if i := strings.IndexAny(requestPath, "?#"); i >= 0 {
			requestPath = requestPath[:i]
		}
		if requestPath == "" {
			requestPath = "/"
		}
		if !strings.HasPrefix(requestPath, "/") {
			requestPath = "/" + requestPath
		}

		cfg := snapshot.ConfigForHost(domain)
		rawLang := strings.TrimSpace(query["lan"])
		if rawLang == "" {
			rawLang = strings.TrimSpace(query["lang"])
		}
		explicitQueryLang := normalizeQueryLanguage(rawLang)
		lang := explicitQueryLang
		if lang == "" {
			lang = normalizeQueryLanguage(cfg.DefaultLanguage)
		}
		if lang == "" {
			lang = "id"
		}
		entryHost := normalizePHPHost(c.Request.Host)
		isBareIP := isLiteralIPHost(domain)
		tier, filtered := recommendTierFromRequest(c.Request)
		lang, tier, filtered = alignPartnerLanguageAndTier(domain, entryHost, lang, snapshot.DomainBindings, tier, filtered)
		regionAgnostic := shouldBypassRegionalLinkFilter(domain, entryHost, explicitQueryLang, lang, isBareIP, snapshot.DomainBindings)
		if isBareIP {
			tier = 0
			filtered = false
		}
		siteKey := cfg.SiteKey
		if siteKey == "" {
			siteKey = "default"
		}

		feedHTML := template.HTML("")
		if opts.RecommendationFeed != nil {
			fragment, err := opts.RecommendationFeed.Fetch(c.Request.Context(), domain, requestPath)
			if err != nil {
				log.Printf("feed page: %v", err)
			} else {
				feedHTML = fragment
			}
		}

		recommended := []SiteLink{}
		_, hasRecommend := query["recommend"]
		if hasRecommend {
			limit := cfg.ExternalLinkLimit
			if limit <= 0 || limit > 50 {
				limit = 12
			}
			for _, link := range snapshot.Links {
				if !link.Enabled || link.SiteKey != siteKey || link.Kind != "external" {
					continue
				}
				if !regionAgnostic && link.Language != lang {
					continue
				}
				if isExcludedFreePlatformLink(link.Domain, link.TargetURL) {
					continue
				}
				if link.Domain != "" && link.Domain != "global" && link.Domain != snapshotHost(domain) {
					continue
				}
				if !recommendTierMatches(link.RecommendTier, tier, filtered) {
					continue
				}
				recommended = append(recommended, link)
			}
			sortLinks(recommended)
			if len(recommended) > limit {
				recommended = recommended[:limit]
			}
		}
		if len(recommended) > 0 {
			feedHTML = mergeRecommendedLinks(feedHTML, recommended)
		}
		if opts.SearchBotOnly || isSearchBot(c.Request) {
			if exp := runtime.ExposureTracker(); exp != nil {
				exp.RecordBotVisitAndExposures(c.Request.UserAgent(), domain, spiderRouteFeed, extractExposedTargetHostsFromSiteLinks(recommended), time.Now().UTC())
			}
		}

		c.Header("X-Runtime-Revision", strconv.FormatUint(snapshot.Revision, 10))
		renderer.render(c, "feed.html", FeedPage{
			Language: lang,
			Title:    "Link Terkait - " + domain,
			Domain:   domain,
			Path:     requestPath,
			FeedHTML: feedHTML,
		})
	}
}

// mergeRecommendedLinks replaces the first N upstream list items that contain
// an anchor with the requested recommendations. The surrounding section,
// headings, and remaining upstream links stay intact, so the page keeps the
// upstream feed look instead of adding a second list at the bottom.
func mergeRecommendedLinks(fragment template.HTML, links []SiteLink) template.HTML {
	if len(links) == 0 {
		return fragment
	}
	if strings.TrimSpace(string(fragment)) == "" {
		return renderFeedLinks(links)
	}
	context := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(string(fragment)), context)
	if err != nil {
		return renderFeedLinks(links)
	}
	targets := []*html.Node{}
	for _, node := range nodes {
		collectLinkItems(node, &targets)
	}
	if len(targets) == 0 {
		return renderFeedLinks(links)
	}
	for i, link := range links {
		if i >= len(targets) {
			break
		}
		replaceLinkItem(targets[i], link)
	}
	var b strings.Builder
	for _, node := range nodes {
		if err := html.Render(&b, node); err != nil {
			return fragment
		}
	}
	return template.HTML(b.String())
}

func collectLinkItems(n *html.Node, out *[]*html.Node) {
	if n.Type == html.ElementNode && n.Data == "li" && hasAnchor(n) {
		*out = append(*out, n)
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		collectLinkItems(child, out)
	}
}

func hasAnchor(n *html.Node) bool {
	if n.Type == html.ElementNode && n.Data == "a" {
		return true
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if hasAnchor(child) {
			return true
		}
	}
	return false
}

func replaceLinkItem(li *html.Node, link SiteLink) {
	for li.FirstChild != nil {
		li.RemoveChild(li.FirstChild)
	}
	text := strings.TrimSpace(link.AnchorText)
	if text == "" {
		text = link.TargetURL
	}
	anchor := &html.Node{
		Type:     html.ElementNode,
		Data:     "a",
		DataAtom: atom.A,
		Attr: []html.Attribute{
			{Key: "href", Val: link.TargetURL},
			{Key: "target", Val: "_blank"},
			{Key: "rel", Val: "noopener"},
		},
	}
	anchor.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	li.AppendChild(anchor)
	if remark := strings.TrimSpace(link.Remark); remark != "" {
		li.AppendChild(&html.Node{Type: html.TextNode, Data: " — " + remark})
	}
}

func renderFeedLinks(links []SiteLink) template.HTML {
	section := &html.Node{Type: html.ElementNode, Data: "section", DataAtom: atom.Section}
	heading := &html.Node{Type: html.ElementNode, Data: "h2", DataAtom: atom.H2}
	heading.AppendChild(&html.Node{Type: html.TextNode, Data: "Link Terkait"})
	section.AppendChild(heading)
	list := &html.Node{Type: html.ElementNode, Data: "ul", DataAtom: atom.Ul}
	for _, link := range links {
		item := &html.Node{Type: html.ElementNode, Data: "li", DataAtom: atom.Li}
		replaceLinkItem(item, link)
		list.AppendChild(item)
	}
	section.AppendChild(list)
	var b strings.Builder
	if err := html.Render(&b, section); err != nil {
		return ""
	}
	return template.HTML(b.String())
}
