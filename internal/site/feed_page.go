package site

import (
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// FeedPage is the standalone "Link Terkait" access page. The upstream
// recommendation fragment is sanitized by RecommendationFeed; the recommend
// query parameter adds the site's own external links filtered by
// recommend_tier.
type FeedPage struct {
	Language      string
	Title         string
	Domain        string
	Path          string
	Heading       string
	FeedHTML      template.HTML
	Recommended   []SiteLink
	ShowRecommend bool
}

func feedPageHandler(renderer pageRenderer, runtime *Runtime, opts RouterOptions) gin.HandlerFunc {
	return func(c *gin.Context) {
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
		lang := strings.ToLower(strings.TrimSpace(query["lan"]))
		if lang == "" {
			lang = strings.ToLower(cfg.DefaultLanguage)
		}
		if lang == "" {
			lang = "id"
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
			tier, filtered := recommendTierFromRequest(c.Request)
			limit := cfg.ExternalLinkLimit
			if limit <= 0 || limit > 50 {
				limit = 12
			}
			candidates := []SiteLink{}
			for _, link := range snapshot.Links {
				if !link.Enabled || link.SiteKey != siteKey || link.Kind != "external" || link.Language != lang {
					continue
				}
				if link.Domain != "" && link.Domain != "global" && link.Domain != snapshotHost(domain) {
					continue
				}
				candidates = append(candidates, link)
			}
			sortLinks(candidates)
			for _, link := range candidates {
				if !recommendTierMatches(link.RecommendTier, tier, filtered) {
					continue
				}
				recommended = append(recommended, link)
				if len(recommended) >= limit {
					break
				}
			}
		}

		c.Header("X-Runtime-Revision", strconv.FormatUint(snapshot.Revision, 10))
		renderer.render(c, "feed.html", FeedPage{
			Language:      lang,
			Title:         "Link Terkait - " + domain,
			Domain:        domain,
			Path:          requestPath,
			Heading:       recommendationHeading(lang),
			FeedHTML:      feedHTML,
			Recommended:   recommended,
			ShowRecommend: hasRecommend,
		})
	}
}
