package site

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

//go:embed templates/*.html
var templateFiles embed.FS

type pageRenderer struct{ templates *template.Template }

// Render into a buffer before writing headers, never return a partial 200 on a
// template error. HEAD retains the same headers but has no response body.
func (p pageRenderer) render(c *gin.Context, name string, data any) {
	var body bytes.Buffer
	if err := p.templates.ExecuteTemplate(&body, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Content-Length", strconv.Itoa(body.Len()))
	c.Status(http.StatusOK)
	if c.Request.Method != http.MethodHead {
		_, _ = c.Writer.Write(body.Bytes())
	}
}

type PublicPage struct {
	PageType        string
	Title           string
	Paragraphs      []string
	Config          SiteConfig
	Canonical       string
	LegacyBaseURL   string
	RequestHost     string
	Apps            []App
	RelatedApps     []App
	InternalLinks   []SiteLink
	ExternalLinks   []SiteLink
	NavigationLinks []SiteLink
}

func (p PublicPage) Href(raw string) template.HTMLAttr {
	return legacyHref(relativeSameHostURL(raw, p.RequestHost))
}

func (PublicPage) AbsoluteHref(raw string) template.HTMLAttr { return legacyHref(raw) }

type DetailPage struct {
	Config        SiteConfig
	Canonical     string
	LegacyBaseURL string
	RequestHost   string
	App           App
	KeywordBrand  string
	KeywordURL    string
	KeywordChips  []string
	RelatedApps   []App
	InternalLinks []SiteLink
	ExternalLinks []SiteLink
}

func (p DetailPage) Href(raw string) template.HTMLAttr {
	return legacyHref(relativeSameHostURL(raw, p.RequestHost))
}

func (DetailPage) AbsoluteHref(raw string) template.HTMLAttr { return legacyHref(raw) }

type RouterOptions struct {
	AssetRoot          string
	Admin              *AdminOptions
	RecommendationFeed *RecommendationFeed
	// SearchBotOnly 为真时，公开页面只对搜索引擎蜘蛛输出内容，其他请求返回 200 空正文，
	// 由合作方据此回落到自己的页面。健康检查、后台和 /assets 不受影响。
	SearchBotOnly bool
}

// searchBotUserAgent 与 deployments/docker/nginx/bot-filter-search-only.conf 的搜索引擎放行名单保持一致。
var searchBotUserAgent = regexp.MustCompile(`(?i)(Googlebot|Google-InspectionTool|AdsBot-Google|Mediapartners-Google|GoogleOther|APIs-Google|Storebot-Google|Google-Extended|FeedFetcher-Google|Google-Safety|bingbot|BingPreview|AdIdxBot|MicrosoftPreview)`)

// isSearchBot 按 User-Agent 判断是否为搜索引擎蜘蛛。
func isSearchBot(r *http.Request) bool {
	return searchBotUserAgent.MatchString(r.UserAgent())
}

// isPassthroughProtocolRequest 识别合作站原生的协议文件、XML 站点地图与 RSS/Atom 订阅源，
// 避免在反代模式下把 /ads.txt、/wp-sitemap.xml、/?feed=rss2 等请求渲染成 HTML 页面。
func isPassthroughProtocolRequest(r *http.Request) bool {
	path := strings.ToLower(strings.TrimSpace(r.URL.Path))
	switch path {
	case "/ads.txt", "/app-ads.txt", "/llms.txt", "/llms-full.txt", "/humans.txt",
		"/security.txt", "/.well-known/security.txt", "/.well-known/assetlinks.json",
		"/.well-known/apple-app-site-association", "/favicon.ico", "/favicon.png",
		"/apple-touch-icon.png", "/apple-touch-icon-precomposed.png", "/manifest.json",
		"/wlwmanifest.xml", "/wp-login.php", "/wp-cron.php", "/xmlrpc.php":
		return true
	}
	if strings.HasPrefix(path, "/wp-json/") || path == "/wp-json" || strings.HasPrefix(path, "/wp-admin/") || path == "/wp-admin" {
		return true
	}
	if partnerAPKSitemapPattern.MatchString(path) {
		return false
	}
	if strings.HasSuffix(path, ".xml") || strings.HasSuffix(path, ".xml.gz") || strings.HasSuffix(path, ".rss") || strings.HasSuffix(path, ".atom") {
		return true
	}
	if path == "/feed" || strings.HasPrefix(path, "/feed/") || strings.HasSuffix(path, "/feed") || strings.HasSuffix(path, "/feed/") {
		return true
	}
	if feedParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("feed"))); feedParam != "" {
		// 本程序自身的推荐区块开关固定为 feed=1/true；其余如 feed=rss2/atom 均为合作站原生订阅源。
		switch feedParam {
		case "1", "0", "true", "false":
		default:
			return true
		}
	}
	return false
}

// Compatibility constructors for embedding/tests; production explicitly starts
// the runtime's revision watcher in cmd/site. Initial failures are fail-closed.
func NewRouter(db *gorm.DB) *gin.Engine { return NewRouterWithLanguageBank(db, nil) }
func NewRouterWithLanguageBank(db *gorm.DB, bank *LanguageBank) *gin.Engine {
	var err error
	if bank == nil {
		bank, err = LoadLanguageBank(envOr("LANGUAGE_DATA_DIR", "data/lan"), "id")
		if err != nil {
			panic(err)
		}
	}
	if err = MigrateAdmin(db); err != nil {
		panic(err)
	}
	runtime, err := NewRuntime(context.Background(), db, RuntimeOptions{})
	if err != nil {
		panic(err)
	}
	runtime.Snapshot().Bank = bank // before publishing the router to any caller
	return NewRouterWithRuntime(runtime, RouterOptions{})
}

// parsePageTemplates 解析公开页面与后台模板，路由和测试共用同一套模板函数。
func parsePageTemplates() *template.Template {
	return template.Must(template.New("pages").Funcs(template.FuncMap{
		"requestImage": func(path string) string { return "/assets/" + strings.TrimPrefix(path, "/") },
		"htmlLang":     htmlLanguage,
		"ogLocale":     func(lang string) string { return legacyLabelsFor(lang).SEO.OGLocale },
		"json":         func(value any) template.JS { data, _ := json.Marshal(value); return template.JS(data) },
	}).ParseFS(templateFiles, "templates/*.html"))
}

func NewRouterWithRuntime(runtime *Runtime, opts RouterOptions) *gin.Engine {
	renderer := pageRenderer{templates: parsePageTemplates()}
	partnerTracker := newPartnerDomainTracker()
	pageCache := newPublicPageCache()
	metrics := newSpiderMetrics()
	if runtime != nil {
		runtime.RegisterReloadHook(func(*Snapshot) {
			pageCache.Purge()
		})
	}
	router := gin.New()
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	trustLocalProxies(router)
	router.Use(gin.Recovery(), func(c *gin.Context) { c.Header("X-Content-Type-Options", "nosniff"); c.Next() })
	health := func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		conn, err := runtime.db.DB()
		if err != nil || conn.PingContext(ctx) != nil || runtime.Snapshot() == nil {
			c.JSON(503, gin.H{"ok": false})
			return
		}
		diskRoot, _ := ReadDiskUsageStat("/")
		c.JSON(200, gin.H{"ok": true, "revision": runtime.Snapshot().Revision, "disk_used_pct": diskRoot.UsedPct, "disk_free_gb": diskRoot.FreeGB, "disk_status": diskRoot.Status})
	}
	router.GET("/healthz", health)
	missingSpecialFile := func(c *gin.Context) {
		c.Data(http.StatusNotFound, "text/plain; charset=utf-8", nil)
	}
	for _, specialPath := range []string{"/robots.txt", "/sitemap.xml"} {
		router.GET(specialPath, missingSpecialFile)
		router.HEAD(specialPath, missingSpecialFile)
	}
	if opts.AssetRoot != "" {
		router.Static("/assets", opts.AssetRoot)
	}
	if opts.Admin != nil {
		adminOpts := *opts.Admin
		adminOpts.spiderStatsHandler = func(c *gin.Context) {
			adminOK(c, metrics.Summary(pageCache, partnerTracker))
		}
		adminOpts.exposureStatsHandler = buildExposureStatsHandler(runtime, metrics, partnerTracker, false)
		adminOpts.exposureCSVHandler = buildExposureStatsHandler(runtime, metrics, partnerTracker, true)
		adminOpts.partnerHealthHandler = func(c *gin.Context) {
			adminOK(c, buildPartnerHealthDiagnostics(metrics, partnerTracker))
		}
		if err := RegisterAdminRoutes(router, runtime, adminOpts); err != nil {
			panic(err)
		}
	}

	// Samples are an explicit noindex fixture preview, not an alternative
	// implementation of public /apps/* content or links.
	router.GET("/__preview/", func(c *gin.Context) {
		s := runtime.Snapshot()
		if s == nil {
			c.Status(503)
			return
		}
		c.Header("X-Robots-Tag", "noindex, nofollow")
		renderer.render(c, "index.html", PublicPage{Config: s.Config, Apps: s.ActiveApps(), Canonical: phpCanonicalURL(c.Request.Host, c.Request.URL.Path), LegacyBaseURL: phpPublicBaseURL(requestScheme(c), c.Request.Host), RequestHost: c.Request.Host})
	})
	router.GET("/__preview/apps/:slug", func(c *gin.Context) {
		s := runtime.Snapshot()
		if s == nil {
			c.Status(503)
			return
		}
		app, ok := s.FindApp(c.Param("slug"))
		if !ok {
			c.Status(404)
			return
		}
		c.Header("X-Robots-Tag", "noindex, nofollow")
		renderer.render(c, "detail.html", DetailPage{Config: s.Config, App: app, RelatedApps: s.ActiveApps(), Canonical: phpCanonicalURL(c.Request.Host, c.Request.URL.Path), LegacyBaseURL: phpPublicBaseURL(requestScheme(c), c.Request.Host), RequestHost: c.Request.Host, InternalLinks: s.LinksFor("preview", "internal", app.Slug, app.Language, c.Request.Host), ExternalLinks: s.LinksFor("preview", "external", app.Slug, app.Language, c.Request.Host)})
	})
	feedPage := feedPageHandler(renderer, runtime, opts)
	// Keep the reference-style /feed.php endpoint. Do not shadow /feed or
	// /feed/, which are cooperative-site RSS passthrough paths.
	router.GET("/feed.php", feedPage)
	public := func(c *gin.Context) {
		path := strings.ToLower(c.Request.URL.Path)
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
			c.Status(404)
			return
		}
		for _, prefix := range []string{"/admin", "/assets", "/healthz", "/__preview", "/api", "/.git", "/.env"} {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				c.Status(404)
				return
			}
		}
		// Only the three known PHP health paths may fall through to public
		// HTML (encoded/case variants or explicit home fallback). Keep the
		// rest of /health reserved; query overrides never select a handler.
		healthPath := path == "/health/live" || path == "/health/ready" || path == "/health/startup"
		if (path == "/health" || strings.HasPrefix(path, "/health/")) && !healthPath {
			c.Status(404)
			return
		}
		raw := c.Request.RequestURI
		if raw == "" {
			raw = c.Request.URL.RequestURI()
		}
		if legacyQuery(raw)["__apk_home_fallback"] != "1" {
			rawPath := legacyURLPath(raw)
			switch rawPath {
			case "/health/live", "/health/ready", "/health/startup":
				// Retain the existing GET-only operational endpoint boundary.
				if c.Request.Method != http.MethodGet {
					c.Status(404)
					return
				}
				if rawPath == "/health/live" {
					c.String(200, "ok\n")
				} else {
					health(c)
				}
				return
			}
		}
		nowUTC := time.Now().UTC()
		reqDomain := legacyQuery(raw)["domain"]
		clientIP := c.ClientIP()
		isVerifiedBot := true
		if opts.SearchBotOnly {
			// 页面内容随 UA 变化，同时禁止下游合作站本地缓存插件缓存蜘蛛 HTML 防止对真人泄密
			c.Header("Vary", "User-Agent")
			isVerifiedBot = isVerifiedSearchBotRequest(c.Request, clientIP)
			if !isVerifiedBot || isPassthroughProtocolRequest(c.Request) {
				metrics.RecordFilteredHuman(reqDomain, nowUTC)
				if exp := runtime.ExposureTracker(); exp != nil {
					exp.RecordHumanFiltered(nowUTC)
				}
				c.Data(http.StatusOK, "text/html; charset=utf-8", nil)
				return
			}
			c.Header("Cache-Control", "private, no-store, no-cache, must-revalidate")
			c.Header("Pragma", "no-cache")
			cdnCtrl := cdnCacheControlHeader(nowUTC, runtime)
			c.Header("CDN-Cache-Control", cdnCtrl)
			c.Header("Cloudflare-CDN-Cache-Control", cdnCtrl)
		}
		s := runtime.Snapshot()
		if s == nil {
			c.Status(503)
			return
		}
		activePartners, activeSources, partnerBotHits, dormantPartners := partnerTracker.ObserveRequest(reqDomain, c.Request.Host, isVerifiedBot, nowUTC)
		useFeed := recommendationFeedEnabled(c.Request) && opts.RecommendationFeed != nil
		windowTag := currentCacheWindowTag(nowUTC, runtime, s.Revision)
		windowStartUTC := currentSnapshotWindowStart(nowUTC, runtime)
		var cacheKey string
		if !useFeed && !partnerAPKSitemapPattern.MatchString(path) {
			cacheKey = buildPublicPageCacheKey(c.Request, clientIP)
			if hit, ok := pageCache.Get(cacheKey, windowTag); ok {
				metrics.RecordVerifiedBot(c.Request.UserAgent(), reqDomain, hit.isHub, true, nowUTC)
				if opts.SearchBotOnly || isSearchBot(c.Request) {
					if exp := runtime.ExposureTracker(); exp != nil {
						rk := spiderRouteDetail
						if hit.isHub {
							rk = spiderRouteHub
						}
						exp.RecordBotVisitAndExposures(c.Request.UserAgent(), reqDomain, rk, hit.exposedTargets, nowUTC)
					}
				}
				if hit.etag != "" {
					c.Header("ETag", hit.etag)
				}
				if (opts.SearchBotOnly || hit.isExtPartner) && hit.lastModified != "" {
					c.Header("Last-Modified", hit.lastModified)
				}
				c.Header("X-Runtime-Revision", hit.revisionStr)
				c.Header("X-Page-Cache", "HIT")
				if shouldReturnNotModified(c.Request, hit.etag, hit.lastModified, windowStartUTC) {
					c.Status(http.StatusNotModified)
					return
				}
				c.Header("Content-Type", "text/html; charset=utf-8")
				if clientAcceptsGzip(c.Request) && len(hit.gzipHTML) > 0 {
					if opts.SearchBotOnly {
						c.Header("Vary", "User-Agent, Accept-Encoding")
					} else {
						c.Header("Vary", "Accept-Encoding")
					}
					c.Header("Content-Encoding", "gzip")
					c.Header("Content-Length", strconv.Itoa(len(hit.gzipHTML)))
					c.Status(http.StatusOK)
					if c.Request.Method != http.MethodHead {
						_, _ = c.Writer.Write(hit.gzipHTML)
					}
					return
				}
				rawOut, decErr := decompressGzipFast(hit.gzipHTML)
				if decErr == nil {
					c.Header("Content-Length", strconv.Itoa(len(rawOut)))
					c.Status(http.StatusOK)
					if c.Request.Method != http.MethodHead {
						_, _ = c.Writer.Write(rawOut)
					}
					return
				}
			}
		}

		cfg := s.ConfigForHost(legacyRequestHosts(c.Request))
		snapshot := publicSnapshot(s, cfg)
		snapshot.LocalImageFiles = s.LocalImageFiles
		snapshot.MaxRelatedLinks = &cfg.MaxRelatedLinks
		snapshot.ShowListPanel = cfg.ShowListPanel
		snapshot.ShowSubdomainPanel = cfg.ShowSubdomainPanel
		snapshot.ShowExternalPanel = cfg.ShowExternalPanel
		snapshot.ActivePartnerDomains = activePartners
		snapshot.ActivePartnerList = activeSources
		snapshot.PartnerBotHits = partnerBotHits
		snapshot.DormantPartners = dormantPartners
		revStr := strconv.FormatUint(s.Revision, 10)

		if tryServePartnerDynamicSitemap(c, cfg, snapshot, nowUTC) {
			metrics.RecordVerifiedBot(c.Request.UserAgent(), reqDomain, true, false, nowUTC)
			return
		}

		writeAndCachePage := func(templateName string, data any, pageHash, partnerHost, lastMod string, isHub, isExtPartner bool, exposedTargets []string) {
			var body bytes.Buffer
			body.Grow(24576)
			if err := renderer.templates.ExecuteTemplate(&body, templateName, data); err != nil {
				log.Printf("render %s: %v", templateName, err)
				c.AbortWithStatus(http.StatusInternalServerError)
				return
			}
			var rawBytes []byte
			if isExtPartner && partnerHost != "" {
				rawBytes = obfuscatePartnerHTML(body.Bytes(), partnerHost)
			} else {
				rawBytes = make([]byte, body.Len())
				copy(rawBytes, body.Bytes())
			}
			etag := computePageETag(windowTag, pageHash, len(rawBytes))
			var gzBytes []byte
			if !useFeed && cacheKey != "" {
				gzBytes = compressGzipFast(rawBytes)
				pageCache.Put(&cachedRenderedPage{
					key:            cacheKey,
					windowTag:      windowTag,
					etag:           etag,
					rawLen:         len(rawBytes),
					gzipHTML:       gzBytes,
					lastModified:   lastMod,
					revisionStr:    revStr,
					isHub:          isHub,
					isExtPartner:   isExtPartner,
					exposedTargets: exposedTargets,
				})
				c.Header("X-Page-Cache", "MISS")
			}
			metrics.RecordVerifiedBot(c.Request.UserAgent(), reqDomain, isHub, false, nowUTC)
			if opts.SearchBotOnly || isSearchBot(c.Request) {
				if exp := runtime.ExposureTracker(); exp != nil {
					rk := spiderRouteDetail
					if isHub {
						rk = spiderRouteHub
					}
					exp.RecordBotVisitAndExposures(c.Request.UserAgent(), reqDomain, rk, exposedTargets, nowUTC)
				}
			}
			if etag != "" {
				c.Header("ETag", etag)
			}
			if (opts.SearchBotOnly || isExtPartner) && lastMod != "" {
				c.Header("Last-Modified", lastMod)
			}
			c.Header("X-Runtime-Revision", revStr)
			if shouldReturnNotModified(c.Request, etag, lastMod, windowStartUTC) {
				c.Status(http.StatusNotModified)
				return
			}
			c.Header("Content-Type", "text/html; charset=utf-8")
			if clientAcceptsGzip(c.Request) {
				if len(gzBytes) == 0 {
					gzBytes = compressGzipFast(rawBytes)
				}
				if opts.SearchBotOnly {
					c.Header("Vary", "User-Agent, Accept-Encoding")
				} else {
					c.Header("Vary", "Accept-Encoding")
				}
				c.Header("Content-Encoding", "gzip")
				c.Header("Content-Length", strconv.Itoa(len(gzBytes)))
				c.Status(http.StatusOK)
				if c.Request.Method != http.MethodHead {
					_, _ = c.Writer.Write(gzBytes)
				}
				return
			}
			c.Header("Content-Length", strconv.Itoa(len(rawBytes)))
			c.Status(http.StatusOK)
			if c.Request.Method != http.MethodHead {
				_, _ = c.Writer.Write(rawBytes)
			}
		}

		hubPage, hubErr := BuildHubPage(c.Request, cfg, snapshot, s.Hub)
		if hubErr == nil {
			if useFeed {
				fragment, feedErr := opts.RecommendationFeed.Fetch(c.Request.Context(), hubPage.Domain, recommendationRequestPath(c.Request))
				if feedErr != nil {
					log.Printf("hub recommendation feed skipped: %v", feedErr)
				} else if fragment != "" {
					hubPage.RecommendedHeading = recommendationHeading(hubPage.Language)
					hubPage.RecommendedHTML = fragment
				}
			}
			lastMod := ""
			if opts.SearchBotOnly || hubPage.IsExternalPartner {
				lastMod = honestPageTimestamp(nowUTC, hubPage.Hash, hubPage.Path, hubPage.RequestedDate).Format(http.TimeFormat)
			}
			writeAndCachePage("hub.html", hubPage, hubPage.Hash, hubPage.Domain, lastMod, true, hubPage.IsExternalPartner, extractExposedTargetHostsFromHub(hubPage))
			return
		}
		if !errors.Is(hubErr, ErrNotHubRoute) {
			log.Printf("build public hub page: %v", hubErr)
			c.Status(500)
			return
		}
		page, err := BuildLegacyPage(c.Request, cfg, snapshot)
		if err != nil {
			log.Printf("build public page: %v", err)
			c.Status(500)
			return
		}
		if useFeed {
			fragment, feedErr := opts.RecommendationFeed.Fetch(c.Request.Context(), page.Host, recommendationRequestPath(c.Request))
			if feedErr != nil {
				log.Printf("recommendation feed skipped: %v", feedErr)
			} else if fragment != "" {
				page.RecommendedHeading = recommendationHeading(page.Language)
				page.RecommendedHTML = fragment
			}
		}
		lastMod := ""
		if opts.SearchBotOnly || page.IsExternalPartner {
			lastMod = honestPageTimestamp(nowUTC, page.Hash, page.NormalizedPath, "").Format(http.TimeFormat)
		}
		writeAndCachePage("legacy.html", page, page.Hash, page.Host, lastMod, false, page.IsExternalPartner, extractExposedTargetHostsFromLegacy(page))
	}
	// Gin matches decoded URL.Path. The shared dispatcher rechecks the raw
	// PHP path without rewriting the request or entering admin/static routes.
	router.GET("/health/live", public)
	router.GET("/health/ready", public)
	router.GET("/health/startup", public)
	router.NoRoute(public)
	return router
}

// trustLocalProxies 让 c.ClientIP() 只采用同机/私网 Nginx 传来的 X-Real-IP
// （Nginx 总是用 realip 之后的 $remote_addr 覆盖该头）；公网对端自带的转发头
// 一律忽略。网段与 deployments/docker/nginx/default.conf 的 set_real_ip_from 一致。
func trustLocalProxies(router *gin.Engine) {
	router.RemoteIPHeaders = []string{"X-Real-IP"}
	if err := router.SetTrustedProxies([]string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}); err != nil {
		panic(err)
	}
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
func requestScheme(c *gin.Context) string {
	return legacyRequestScheme(c.Request)
}
func sortLinks(links []SiteLink) {
	sort.SliceStable(links, func(i, j int) bool {
		if links[i].Weight == links[j].Weight {
			return links[i].ID < links[j].ID
		}
		return links[i].Weight > links[j].Weight
	})
}

// Site keys are the Go persistence namespace, not PHP language/domain filters.
// Generic seed examples remain in the explicit preview namespace.
func publicSnapshot(s *Snapshot, cfg SiteConfig) LegacySnapshot {
	return LegacySnapshotFromRuntimeForSite(s, cfg.SiteKey)
}
