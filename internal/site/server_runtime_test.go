package site

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func testRuntime(t *testing.T) *Runtime {
	t.Helper()
	db := testSiteDB(t)
	if err := MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	if err := Seed(db, "../../data/seed/apps.json"); err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(context.Background(), db, RuntimeOptions{LanguageRoot: "../../data/lan"})
	if err != nil {
		t.Fatal(err)
	}
	return rt
}

func TestPublicSnapshotSurvivesDatabaseOutage(t *testing.T) {
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets"})
	queries := 0
	if err := rt.db.Callback().Query().Before("gorm:query").Register("test_public_no_queries", func(db *gorm.DB) { queries++ }); err != nil {
		t.Fatal(err)
	}
	fetch := func(method, path, ua string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Host = "preview.example.test:18443"
		r.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	a := fetch("GET", "/apps/not-in-database?lan=id", "Mozilla/5.0")
	b := fetch("GET", "/apps/not-in-database?lan=id", "Googlebot")
	if a.Code != 200 || a.Body.String() != b.Body.String() {
		t.Fatal("public route/UA differs")
	}
	if queries != 0 {
		t.Fatalf("public requests queried database %d times", queries)
	}
	conn, _ := rt.db.DB()
	_ = conn.Close()
	if w := fetch("GET", "/healthz", ""); w.Code != 503 {
		t.Fatalf("health after outage=%d", w.Code)
	}
	if w := fetch("GET", "/apps/not-in-database?lan=id", ""); w.Code != 200 || w.Body.String() != a.Body.String() {
		t.Fatal("snapshot not available during database outage")
	}
	if err := rt.Reload(context.Background()); err == nil {
		t.Fatal("reload unexpectedly worked with closed DB")
	}
	if w := fetch("GET", "/apps/not-in-database?lan=id", ""); w.Code != 200 || w.Body.String() != a.Body.String() {
		t.Fatal("failed reload replaced last known good snapshot")
	}
}

func TestPublicSnapshotConfigReloadAndReservedRoutes(t *testing.T) {
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets"})
	if err := UpdateRuntime(context.Background(), rt.db, func(tx *gorm.DB) error {
		return tx.Model(&SiteConfig{}).Where("site_key = ?", "default").Update("route_prefix", "test").Error
	}); err != nil {
		t.Fatal(err)
	}
	if err := rt.ReloadIfChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/testapps/demo?lan=id", nil)
	r.Host = "example.com:18443"
	router.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `href="/testcategory/game/"`) {
		t.Fatal("updated route prefix not reflected in public navigation")
	}
	for _, path := range []string{"/robots.txt", "/sitemap.xml", "/admin/api/stats/summary", "/assets/missing.png", "/.env", "/.git/config", "/__preview/missing"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Errorf("reserved %s = %d", path, w.Code)
		}
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/__preview/apps/sample-app-one", nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatal("sample preview must be noindex")
	}
	for _, path := range []string{"/robots.txt", "/sitemap.xml"} {
		w = httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("HEAD", path, nil))
		if w.Code != http.StatusNotFound || w.Body.Len() != 0 {
			t.Fatalf("HEAD %s = %d body=%d", path, w.Code, w.Body.Len())
		}
	}
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("HEAD", "/anything?lan=id", nil))
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Length") == "" {
		t.Fatal("HEAD representation headers/body mismatch")
	}
}

func TestRenderingErrorDoesNotWritePartialSuccess(t *testing.T) {
	renderer := pageRenderer{templates: template.Must(template.New("bad").Parse(`partial {{.DoesNotExist}}`))}
	router := gin.New()
	router.GET("/", func(c *gin.Context) { renderer.render(c, "bad", struct{}{}) })
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || strings.Contains(w.Body.String(), "partial") {
		t.Fatal("render returned partial success")
	}
}

func TestSampleLinksDoNotLeakIntoFormalHub(t *testing.T) {
	rt := testRuntime(t)
	s := rt.Snapshot()
	formal := publicSnapshot(s, s.Config)
	if len(formal.Links) != 0 {
		t.Fatal("sample fixture links leaked into formal PHP link collections")
	}
	if len(s.LinksFor("preview", "external", "sample-app-one", "id", "example.com")) == 0 {
		t.Fatal("sample links lost from explicit preview")
	}
	router := NewRouterWithRuntime(rt, RouterOptions{})
	req := httptest.NewRequest("GET", "/link/?lan=id", nil)
	req.Host = "preview.example.test:18443"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"@type":"CollectionPage"`) {
		t.Fatalf("live hub returned %d without CollectionPage", w.Code)
	}
	for _, sample := range []string{"https://1soft.com/", "sample-app-one"} {
		if strings.Contains(w.Body.String(), sample) {
			t.Fatalf("preview-only fixture leaked into formal Hub: %s", sample)
		}
	}
}

// 反代接入时入口 Host 是本站、domain 参数是对方域名：站点配置、语言与图片
// 绑定都必须按对方域名解析，未绑定时才回退入口 Host。
func TestConfigForHostPrefersDomainParameterBinding(t *testing.T) {
	s := &Snapshot{
		Config:         SiteConfig{SiteKey: "default", DefaultLanguage: "id", ImageBasePath: "/assets"},
		Configs:        []SiteConfig{{SiteKey: "default"}, {SiteKey: "partner", RoutePrefix: "apk"}, {SiteKey: "entry", RoutePrefix: "entry"}},
		DomainBindings: []DomainBinding{{Domain: "partner.example", SiteKey: "partner", Language: "en"}, {Domain: "entry.example", SiteKey: "entry", Language: "th"}},
		ImageBindings:  []DomainImageBinding{{Domain: "partner.example", ImageBasePath: "/assets/partner"}, {Domain: "entry.example", ImageBasePath: "/assets/entry"}},
	}
	for _, tc := range []struct {
		target, site, lang, images string
	}{
		{"http://entry.example:18082/apps/x?domain=Partner.Example", "partner", "en", "/assets/partner"},
		{"http://entry.example/apps/x?domain=unbound.example", "entry", "th", "/assets/entry"},
		{"http://entry.example/apps/x", "entry", "th", "/assets/entry"},
		{"http://other.example/apps/x", "default", "id", "/assets"},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.target, nil)
		cfg := s.ConfigForHost(legacyRequestHosts(r))
		if cfg.SiteKey != tc.site || cfg.DefaultLanguage != tc.lang || cfg.ImageBasePath != tc.images {
			t.Errorf("%s: site=%q lang=%q images=%q", tc.target, cfg.SiteKey, cfg.DefaultLanguage, cfg.ImageBasePath)
		}
		page := legacyRequest(r, cfg, LegacySnapshot{DomainBindings: s.DomainBindings, LanguageBank: &LanguageBank{}}, true)
		if page.RequestedLanguage != tc.lang {
			t.Errorf("%s: page language %q, config language %q", tc.target, page.RequestedLanguage, tc.lang)
		}
	}
}

// 越南语数据随仓库提供：词库与 F-Droid 句库都能加载，句子带越南语声调。
func TestVietnameseLanguageBankShipsWithRepository(t *testing.T) {
	bank, err := LoadLanguageBank("../../data/lan", "vn")
	if err != nil {
		t.Fatal(err)
	}
	data := bank.languages["vn"]
	if len(data.words) < 200 || len(data.sentences) < 19000 {
		t.Fatalf("vn bank too small: words=%d sentences=%d", len(data.words), len(data.sentences))
	}
	accented := 0
	for _, sentence := range data.sentences[:200] {
		if strings.ContainsAny(sentence, "ăâđêôơưạảấầẩẫậắằẳẵặẹẻẽếềểễệịỉĩọỏốồổỗộớờởỡợụủứừửữựỳỷỹỵ") {
			accented++
		}
	}
	if accented < 190 {
		t.Fatalf("only %d/200 vn sentences carry Vietnamese diacritics", accented)
	}
}

// 未指定 lan 时默认输出越南语页面：标准语言/地区标记，路径里的关键词去掉声调。
func TestPublicPagesDefaultToVietnamese(t *testing.T) {
	db := testSiteDB(t)
	if err := MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}
	if err := Seed(db, "../../data/seed/apps.json"); err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(context.Background(), db, RuntimeOptions{LanguageRoot: "../../data/lan", Languages: []string{"vn"}})
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouterWithRuntime(rt, RouterOptions{})
	fetch := func(path string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Host = "fengyun.example"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d", path, w.Code)
		}
		return w.Body.String()
	}
	detail := fetch("/apps/ghi-chu")
	for _, want := range []string{`<html lang="vi-VN">`, `content="vi_VN"`, "Tải APK", "Trang web này không lưu trữ"} {
		if !strings.Contains(detail, want) {
			t.Errorf("detail page missing %q", want)
		}
	}
	if strings.Contains(detail, "Informasi pada halaman") {
		t.Error("Vietnamese detail page still shows the Indonesian notice")
	}
	// 关键词进入 /apps/<slug> 与导航路径，链接里不应残留越南语声调字母。
	for _, href := range regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(detail, -1) {
		if strings.ContainsFunc(href[1], func(r rune) bool { return r > 127 }) {
			t.Errorf("link keeps non-ASCII letters: %s", href[1])
		}
	}
	hub := fetch("/link/")
	for _, want := range []string{`<html lang="vi-VN">`, `hreflang="vi-VN"`, `content="vi_VN"`, `"inLanguage":"vi-VN"`, "Trung tâm tải APK"} {
		if !strings.Contains(hub, want) {
			t.Errorf("hub page missing %q", want)
		}
	}
}

func TestSlugFoldsVietnameseDiacritics(t *testing.T) {
	for in, want := range map[string]string{
		"Ghi chú nhanh":    "ghi-chu-nhanh",
		"Đồng hồ báo thức": "dong-ho-bao-thuc",
		"free fire 2027":   "free-fire-2027",
		"แอป":              "",
	} {
		if got := slugifyPHP(in); got != want {
			t.Errorf("slugifyPHP(%q) = %q, want %q", in, got, want)
		}
	}
}

// 开启 SearchBotOnly 后：搜索引擎蜘蛛拿到与关闭时一致的完整页面，其他请求返回 200 空正文；
// 健康检查与静态资源不受影响。
func TestSearchBotOnlyServesContentToSearchBotsOnly(t *testing.T) {
	rt := testRuntime(t)
	gated := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets", SearchBotOnly: true})
	open := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets"})
	fetch := func(router http.Handler, path, ua string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "partner.example.test"
		r.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	const browser = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	bots := []string{
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm)",
	}
	for _, path := range []string{"/", "/apps/example?domain=partner.example.test", "/link/", "/index.php?__apk_home_fallback=1"} {
		for _, ua := range []string{browser, "", "curl/8.5", "WordPress/7.1.5; https://partner.example.test"} {
			w := fetch(gated, path, ua)
			if w.Code != 200 || w.Body.Len() != 0 {
				t.Fatalf("%s UA=%q: code=%d len=%d, want 200 empty", path, ua, w.Code, w.Body.Len())
			}
			if got := w.Header().Get("Vary"); got != "User-Agent" {
				t.Fatalf("%s UA=%q: Vary=%q", path, ua, got)
			}
		}
		for _, ua := range bots {
			w, want := fetch(gated, path, ua), fetch(open, path, ua)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>") || w.Body.String() != want.Body.String() {
				t.Fatalf("%s UA=%q: code=%d, bot page differs from ungated page", path, ua, w.Code)
			}
		}
	}
	if w := fetch(gated, "/healthz", browser); w.Code != 200 || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("healthz gated: code=%d body=%q", w.Code, w.Body.String())
	}
	if w := fetch(gated, "/health/live", browser); w.Code != 200 || w.Body.String() != "ok\n" {
		t.Fatalf("health/live gated: code=%d body=%q", w.Code, w.Body.String())
	}
	if w := fetch(gated, "/assets/site.css", browser); w.Code != 200 || w.Body.Len() == 0 {
		t.Fatalf("assets gated: code=%d len=%d", w.Code, w.Body.Len())
	}
}

// 公开页版式统一按完整详情/首页渲染（ContentPath="/"），内容哈希由 domain + 请求 IP + 规范化路径决定：
// 同一路径忽略 X-Forwarded-For 保持稳定，合作站不同内页路径生成差异化标题与外链组合防重复折叠。
func TestLegacyContentHashUsesDomainAndRequestIP(t *testing.T) {
	build := func(target, realIP, forwarded string) LegacyPage {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Host = "fengyun.cfd"
		r.RemoteAddr = "172.24.0.5:40000"
		if realIP != "" {
			r.Header.Set("X-Real-IP", realIP)
		}
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		return legacyRequest(r, SiteConfig{}, LegacySnapshot{LanguageBank: &LanguageBank{}}, true)
	}
	home := build("/?domain=a.example", "212.38.162.108", "")
	homeSpoofed := build("/?domain=a.example", "212.38.162.108", "9.9.9.9")
	inner := build("/apps/xyz/?domain=a.example", "212.38.162.108", "9.9.9.9")
	if home.Hash != homeSpoofed.Hash {
		t.Fatal("X-Forwarded-For 不应改变内容哈希")
	}
	if inner.ContentPath != "/" || inner.PageType != home.PageType {
		t.Fatalf("非 hub 路径应继续统一使用完整首页/详情版式: %+v", inner)
	}
	if inner.Hash == home.Hash {
		t.Fatal("合作站不同内页路径应生成不同内容与外链轮换哈希，避免全站重复页折叠")
	}
	if inner.DisplayPath != "/apps/xyz" {
		t.Fatalf("URL 应保留真实路径，got %q", inner.DisplayPath)
	}
	if build("/?domain=a.example", "64.225.30.39", "").Hash == home.Hash {
		t.Fatal("不同请求 IP 应得到不同内容哈希")
	}
	if build("/?domain=b.example", "212.38.162.108", "").Hash == home.Hash {
		t.Fatal("不同 domain 应得到不同内容哈希")
	}
	if got := build("/", "", "9.9.9.9").ClientIP; got != "172.24.0.5" {
		t.Fatalf("缺 X-Real-IP 时应退回 TCP 对端地址，got %q", got)
	}
}

func TestSearchBotOnlyPassthroughProtocolAndAnchorSEO(t *testing.T) {
	rt := testRuntime(t)
	gated := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets", SearchBotOnly: true})
	botUA := "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	for _, uri := range []string{
		"/ads.txt?domain=partner.example.test",
		"/wp-sitemap.xml?domain=partner.example.test",
		"/post-sitemap.xml?domain=partner.example.test",
		"/feed/?domain=partner.example.test",
		"/?feed=rss2&cat=6&domain=partner.example.test",
		"/favicon.ico?domain=partner.example.test",
		"/llms.txt?domain=partner.example.test",
	} {
		r := httptest.NewRequest("GET", uri, nil)
		r.Host = "fengyun.cfd"
		r.Header.Set("User-Agent", botUA)
		w := httptest.NewRecorder()
		gated.ServeHTTP(w, r)
		if w.Code != 200 || w.Body.Len() != 0 {
			t.Fatalf("protocol passthrough %s returned code=%d len=%d, want 200 empty body", uri, w.Code, w.Body.Len())
		}
	}

	// 验证普通页按页面语言（lan）自动严格匹配同语种外链 + 纯净品牌词锚文本（不含 ↗ 字符）+ 母语上下文句子；显式传 recommend=N 时仍可指定等级。
	ext := []LegacyManagedLink{
		{ID: 1, Domain: "idbrand.cc", Language: "id", RecommendTier: 1, AnchorText: "idbrand", TargetURL: "https://idbrand.cc", Weight: 300, Enabled: true},
		{ID: 2, Domain: "idbrand2.cc", Language: "id", RecommendTier: 2, AnchorText: "idbrand2", TargetURL: "https://idbrand2.cc", Weight: 280, Enabled: true},
		{ID: 3, Domain: "vnbrand.cc", Language: "vn", RecommendTier: 3, AnchorText: "vnbrand", TargetURL: "https://vnbrand.cc", Weight: 300, Enabled: true},
		{ID: 4, Domain: "brbrand.com", Language: "pt", RecommendTier: 4, AnchorText: "brbrand", TargetURL: "https://brbrand.com", Weight: 300, Enabled: true},
	}
	snap := LegacySnapshot{LanguageBank: rt.Snapshot().Bank, Apps: rt.Snapshot().Apps, ShowExternalPanel: true, ExternalLinks: ext}

	// 1) 默认/显式越南语页面（兼容 lan=vn / lang=vn / lang=vi / lan=vi-VN）：自动只出越南站，不混入印尼或巴西站
	for _, queryParam := range []string{"lan=vn", "lang=vn", "lang=vi", "lan=vi-VN"} {
		reqVN := httptest.NewRequest("GET", "http://fengyun.cfd/article-one/?domain=partner.example.test&"+queryParam, nil)
		reqVN.RequestURI = "/article-one/?domain=partner.example.test&" + queryParam
		pageVN, err := BuildLegacyPage(reqVN, SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 8}, snap)
		if err != nil {
			t.Fatal(err)
		}
		if pageVN.RequestedLanguage != "vn" || len(pageVN.ExternalLinks) != 1 || pageVN.ExternalLinks[0].Title != "vnbrand" {
			t.Fatalf("expected %s page to auto-filter Vietnamese links only, got lang=%q links=%+v", queryParam, pageVN.RequestedLanguage, pageVN.ExternalLinks)
		}
		if strings.Contains(pageVN.ExternalLinks[0].Title, "↗") || pageVN.ExternalLinks[0].Context == "" {
			t.Fatalf("invalid vn link rendering for %s: %+v", queryParam, pageVN.ExternalLinks[0])
		}
	}

	// 2) 印尼语页面（兼容 lan=id / lang=id / lang=id-ID / lan=in）：自动同时囊括系统1+系统2全部印尼站，不混入越南或巴西站
	for _, queryParam := range []string{"lan=id", "lang=id", "lang=id-ID", "lan=in"} {
		reqID := httptest.NewRequest("GET", "http://fengyun.cfd/article-one/?domain=partner.example.test&"+queryParam, nil)
		reqID.RequestURI = "/article-one/?domain=partner.example.test&" + queryParam
		pageID, err := BuildLegacyPage(reqID, SiteConfig{SiteKey: "default", DefaultLanguage: "vn", ExternalLinkLimit: 8}, snap)
		if err != nil {
			t.Fatal(err)
		}
		if pageID.RequestedLanguage != "id" || len(pageID.ExternalLinks) != 2 {
			t.Fatalf("expected %s page to auto-select both Indonesian links (tier 1 & 2), got lang=%q links=%+v", queryParam, pageID.RequestedLanguage, pageID.ExternalLinks)
		}
		for _, l := range pageID.ExternalLinks {
			if l.Title != "idbrand" && l.Title != "idbrand2" {
				t.Fatalf("%s page leaked non-Indonesian link: %+v", queryParam, l)
			}
		}
	}

	// 3) 显式传 recommend=4 时：仍尊重显式等级过滤并输出地道葡语上下文
	reqPT := httptest.NewRequest("GET", "http://fengyun.cfd/article-one/?domain=partner.example.test&lan=vn&recommend=4", nil)
	reqPT.RequestURI = "/article-one/?domain=partner.example.test&lan=vn&recommend=4"
	pagePT, err := BuildLegacyPage(reqPT, SiteConfig{SiteKey: "default", DefaultLanguage: "vn", ExternalLinkLimit: 8}, snap)
	if err != nil {
		t.Fatal(err)
	}
	if len(pagePT.ExternalLinks) != 1 || pagePT.ExternalLinks[0].Title != "brbrand" {
		t.Fatalf("explicit recommend=4 should return brbrand, got %+v", pagePT.ExternalLinks)
	}
	if ctx := strings.ToLower(pagePT.ExternalLinks[0].Context); !strings.Contains(ctx, "android") && !strings.Contains(ctx, "oficial") && !strings.Contains(ctx, "verificados") && !strings.Contains(ctx, "detalhes") {
		t.Fatalf("pt link did not receive Portuguese context: %q", pagePT.ExternalLinks[0].Context)
	}

	cfg := DefaultHubConfig()
	hubSnap := HubSnapshot{
		Config:         &cfg,
		ActiveDate:     "2026-12-12",
		SnapshotMaxIDs: map[string]int{"2026-12-12": 2},
		ExternalRecords: map[int]HubExternalRecord{
			1: {ID: 1, Domain: "apkrp66.cc", RecommendTier: 1, AnchorText: "rp66", TargetURL: "https://apkrp66.cc", Weight: 300, Enabled: true},
			2: {ID: 2, Domain: "88rikvip88.vip", RecommendTier: 3, AnchorText: "rikvip", TargetURL: "https://88rikvip88.vip", Weight: 300, Enabled: true},
		},
		RecordLanguages: map[int]string{1: "id", 2: "vn"},
	}
	hubReq := httptest.NewRequest("GET", "http://fengyun.cfd/link/?lan=id", nil)
	hubReq.RequestURI = "/link/?lan=id"
	hp, err := BuildHubPage(hubReq, SiteConfig{DefaultLanguage: "vn"}, LegacySnapshot{Now: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}, hubSnap)
	if err != nil {
		t.Fatal(err)
	}
	if hp.PoolSize != 1 || len(hp.LeftLinks) != 1 || hp.LeftLinks[0].Anchor != "rp66" {
		t.Fatalf("expected hub lan=id to auto-filter to Indonesian link 'rp66' only (pool=1), got pool=%d links=%+v", hp.PoolSize, hp.LeftLinks)
	}
	if len(hp.LeadArticles) == 0 || hp.LeadArticles[0].Link == nil || hp.LeadArticles[0].Link.Anchor != "rp66" {
		t.Fatalf("expected hub lead article first link to preserve brand anchor 'rp66', got %+v", hp.LeadArticles)
	}
	for _, qParam := range []string{"lan=vn", "lang=vn", "lang=vi", "lan=vi-VN"} {
		hubReqVN := httptest.NewRequest("GET", "http://fengyun.cfd/link/?"+qParam, nil)
		hubReqVN.RequestURI = "/link/?" + qParam
		hpVN, err := BuildHubPage(hubReqVN, SiteConfig{DefaultLanguage: "id"}, LegacySnapshot{Now: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}, hubSnap)
		if err != nil {
			t.Fatal(err)
		}
		if hpVN.Language != "vn" || hpVN.PoolSize != 1 || len(hpVN.LeftLinks) != 1 || hpVN.LeftLinks[0].Anchor != "rikvip" {
			t.Fatalf("expected hub %s to auto-filter to Vietnamese link 'rikvip' only (pool=1), got lang=%q pool=%d links=%+v", qParam, hpVN.Language, hpVN.PoolSize, hpVN.LeftLinks)
		}
	}
}

func TestTieredAnchorLadderAndPartnerRampMonotonicity(t *testing.T) {
	// A 组（ab=direct）：无论写了什么 ramp 参数，一律 100% 合作商源站全开放
	if got := parsePartnerRampPct("系统1|ab=direct|ramp=60"); got != 100 {
		t.Fatalf("ab=direct must enforce 100%% partner coverage, got %d", got)
	}

	allPartners := make([]string, 0, 200)
	for p := 0; p < 200; p++ {
		allPartners = append(allPartners, "partner-"+strconv.Itoa(p)+".com")
	}

	// 验证三档外链词阶梯与建站后台 PR #244 100% 对齐：
	// - 第 1~10 个源站（rank 0..9）：100% 纯核心词
	// - 第 11~19 个源站（rank 10..18）：60% 纯核心词 + 40% 高转化长尾，且 0% 裸域名
	// - 第 20 个源站起（rank >= 19）：60% 纯核心词 + 25% 高转化长尾 + 15% 裸域名
	tier1Exact := 0
	tier2Kinds := map[string]int{}
	tier3Kinds := map[string]int{}
	validVNModifiers := map[string]bool{
		"Tải sunwin":        true,
		"sunwin APK":        true,
		"Link sunwin":       true,
		"sunwin Chính Thức": true,
	}

	// 在多个不同目标站上聚合统计第 2 档与第 3 档大数比例，消除单站小样本方差同时逐站硬验第 1 档 100% 核心词与第 2 档 0 裸域
	for siteIdx := 0; siteIdx < 25; siteIdx++ {
		brand := "sunwin"
		tHost := "vipsunwin" + strconv.Itoa(siteIdx) + ".com"
		tURL := "https://" + tHost
		remark := "系统3|ab=direct|ramp=100"
		for _, pHost := range allPartners {
			rank := partnerLadderRank(remark, tHost, tURL, pHost, allPartners)
			a := tieredAnchorForTarget(brand, remark, "vn", "vn", tHost, tURL, pHost, allPartners, "h")
			kind := ""
			switch {
			case a == brand:
				kind = "exact"
			case a == tHost:
				kind = "domain"
			case validVNModifiers[a]:
				kind = "modifier"
			default:
				t.Fatalf("unexpected Vietnamese anchor variant: %q", a)
			}
			switch {
			case rank < 10:
				if kind != "exact" {
					t.Fatalf("tier 1 (slot %d) must be 100%% exact brand anchor, got %q on %s", rank, a, pHost)
				}
				tier1Exact++
			case rank < 19:
				if kind == "domain" {
					t.Fatalf("tier 2 (slot %d, 11..19) must have 0%% naked domain anchor, got %q", rank, a)
				}
				tier2Kinds[kind]++
			default:
				tier3Kinds[kind]++
			}
		}
	}
	if tier1Exact != 25*10 {
		t.Fatalf("expected 250 exact anchors in tier 1 (slots 0..9), got %d", tier1Exact)
	}
	if tier2Kinds["exact"] == 0 || tier2Kinds["modifier"] == 0 || tier2Kinds["domain"] != 0 {
		t.Fatalf("unexpected tier 2 distribution (want ~60%% exact + ~40%% modifier, 0 domain): %+v", tier2Kinds)
	}
	if tier3Kinds["exact"] == 0 || tier3Kinds["modifier"] == 0 || tier3Kinds["domain"] == 0 {
		t.Fatalf("unexpected tier 3 distribution (want ~60%% exact + ~25%% modifier + ~15%% domain): %+v", tier3Kinds)
	}

	// 验证 prior=N 跨系统已知外链累加：当后台已投 19 条（prior=19）时，蜘蛛池第 1 个源站自动直接进入第 3 档（允许裸域防作弊）
	priorDomainHits := 0
	for siteIdx := 0; siteIdx < 60; siteIdx++ {
		tHost := "priortest" + strconv.Itoa(siteIdx) + ".vip"
		a := tieredAnchorForTarget("8day", "系统3|prior=19", "vn", "vn", tHost, "https://"+tHost, "partner-0.com", []string{"partner-0.com"}, "h")
		if a == tHost {
			priorDomainHits++
		}
	}
	if priorDomainHits == 0 {
		t.Fatalf("expected prior=19 to shift first spider source directly into tier 3 (allowing 15%% naked domain)")
	}

	// B 组（ab=gradual）：60% -> 80% -> 100% 严格单调递增不掉链，且扩增新源站时前 10 个源站锚文本永久锁定不变
	stages := []int{60, 80, 100}
	allowedSets := make([]map[string]bool, len(stages))
	top10AnchorsAt60 := map[string]string{}
	for idx, stage := range stages {
		set := make(map[string]bool)
		remark := "系统3|ab=gradual|ramp=" + strconv.Itoa(stage)
		for _, pHost := range allPartners {
			if partnerAllowedInMultiMode(remark, "vipsunwin.com", "https://vipsunwin.com", pHost) {
				set[pHost] = true
				rank := partnerLadderRank(remark, "vipsunwin.com", "https://vipsunwin.com", pHost, allPartners)
				a := tieredAnchorForTarget("sunwin", remark, "vn", "vn", "vipsunwin.com", "https://vipsunwin.com", pHost, allPartners, "h")
				if idx == 0 && rank < 10 {
					top10AnchorsAt60[pHost] = a
				} else if prev, ok := top10AnchorsAt60[pHost]; ok && a != prev {
					t.Fatalf("partner %s shifted anchor from %q to %q during ramp=%d expansion", pHost, prev, a, stage)
				}
			}
		}
		allowedSets[idx] = set
	}
	if len(top10AnchorsAt60) != 10 {
		t.Fatalf("expected 10 top-ranked partners at ramp=60, got %d", len(top10AnchorsAt60))
	}
	for i := 0; i < len(stages)-1; i++ {
		for host := range allowedSets[i] {
			if !allowedSets[i+1][host] {
				t.Fatalf("monotonicity violated: partner %s present at ramp=%d but dropped at ramp=%d", host, stages[i], stages[i+1])
			}
		}
		if len(allowedSets[i]) >= len(allowedSets[i+1]) {
			t.Fatalf("expected strictly growing partner coverage from ramp=%d (%d) to ramp=%d (%d)", stages[i], len(allowedSets[i]), stages[i+1], len(allowedSets[i+1]))
		}
	}
	if c60 := len(allowedSets[0]); c60 < 98 || c60 > 142 {
		t.Fatalf("ramp=60 coverage out of expected ~60%% band on 200 partners: %d", c60)
	}
	if c80 := len(allowedSets[1]); c80 < 140 || c80 > 178 {
		t.Fatalf("ramp=80 coverage out of expected ~80%% band on 200 partners: %d", c80)
	}
	if len(allowedSets[2]) != 200 {
		t.Fatalf("ramp=100 must unlock 100%% (all 200 partners), got %d", len(allowedSets[2]))
	}

	// 单合作商过渡模式兜底验证：ramp=60 新站不饿死，ramp=100 曝光更高
	pool := []LegacyManagedLink{
		{ID: 1, Domain: "grad60.com", AnchorText: "grad60", TargetURL: "https://grad60.com", Weight: 220, Enabled: true, Remark: "sys|ab=gradual|ramp=60"},
		{ID: 2, Domain: "fire100.com", AnchorText: "fire100", TargetURL: "https://fire100.com", Weight: 220, Enabled: true, Remark: "sys|ab=direct|ramp=100"},
	}
	for k := 3; k <= 18; k++ {
		d := "other" + strconv.Itoa(k) + ".com"
		pool = append(pool, LegacyManagedLink{ID: uint(k), Domain: d, AnchorText: d, TargetURL: "https://" + d, Weight: 120, Enabled: true, Remark: "sys|ab=gradual|ramp=60"})
	}
	gradHits, fireHits := 0, 0
	for pageIdx := 0; pageIdx < 160; pageIdx++ {
		ph := sha1Hex("single-partner-ab-" + strconv.Itoa(pageIdx))
		picked := legacySelectExternalTargetsForPartner(pool, ph, 4, "the-border-reivers.co.uk", 1)
		for _, lk := range picked {
			if lk.Path == "https://grad60.com" {
				gradHits++
			}
			if lk.Path == "https://fire100.com" {
				fireHits++
			}
		}
	}
	if gradHits == 0 || fireHits <= gradHits {
		t.Fatalf("expected single-partner soft ramp to preserve grad60 (%d) while favoring fire100 (%d)", gradHits, fireHits)
	}
}
