package site

import (
	"context"
	"html/template"
	"net/http"
	"net/http/httptest"
	"regexp"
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

	// 验证普通页纯净品牌词锚文本（不含 ↗ 字符）+ 按目标站语种生成母语上下文句子，且 Hub 首段保留品牌锚文本。
	ext := []LegacyManagedLink{
		{ID: 1, Domain: "idbrand.cc", Language: "id", AnchorText: "idbrand", TargetURL: "https://idbrand.cc", Weight: 300, Enabled: true},
		{ID: 2, Domain: "vnbrand.cc", Language: "vn", AnchorText: "vnbrand", TargetURL: "https://vnbrand.cc", Weight: 300, Enabled: true},
		{ID: 3, Domain: "brbrand.com", Language: "pt", AnchorText: "brbrand", TargetURL: "https://brbrand.com", Weight: 300, Enabled: true},
	}
	snap := LegacySnapshot{LanguageBank: rt.Snapshot().Bank, Apps: rt.Snapshot().Apps, ShowExternalPanel: true, ExternalLinks: ext}
	req := httptest.NewRequest("GET", "http://fengyun.cfd/article-one/?domain=partner.example.test", nil)
	req.RequestURI = "/article-one/?domain=partner.example.test"
	page, err := BuildLegacyPage(req, SiteConfig{SiteKey: "default", DefaultLanguage: "vn", ExternalLinkLimit: 8}, snap)
	if err != nil {
		t.Fatal(err)
	}
	byAnchor := map[string]string{}
	for _, l := range page.ExternalLinks {
		if strings.Contains(l.Title, "↗") {
			t.Fatalf("anchor text polluted with arrow: %q", l.Title)
		}
		if l.Context == "" {
			t.Fatalf("missing context sentence for %s", l.Title)
		}
		byAnchor[l.Title] = l.Context
	}
	if !strings.Contains(strings.ToLower(byAnchor["brbrand"]), "android") && !strings.Contains(strings.ToLower(byAnchor["brbrand"]), "oficial") {
		t.Fatalf("pt link did not receive Portuguese context: %q", byAnchor["brbrand"])
	}

	cfg := DefaultHubConfig()
	hubSnap := HubSnapshot{
		Config:         &cfg,
		ActiveDate:     "2026-12-12",
		SnapshotMaxIDs: map[string]int{"2026-12-12": 1},
		ExternalRecords: map[int]HubExternalRecord{
			1: {ID: 1, Domain: "apkrp66.cc", AnchorText: "rp66", TargetURL: "https://apkrp66.cc", Weight: 300, Enabled: true},
		},
		RecordLanguages: map[int]string{1: "id"},
	}
	hubReq := httptest.NewRequest("GET", "http://fengyun.cfd/link/?lan=id", nil)
	hubReq.RequestURI = "/link/?lan=id"
	hp, err := BuildHubPage(hubReq, SiteConfig{DefaultLanguage: "id"}, LegacySnapshot{Now: time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)}, hubSnap)
	if err != nil {
		t.Fatal(err)
	}
	if len(hp.LeadArticles) == 0 || hp.LeadArticles[0].Link == nil || hp.LeadArticles[0].Link.Anchor != "rp66" {
		t.Fatalf("expected hub lead article first link to preserve brand anchor 'rp66', got %+v", hp.LeadArticles)
	}
}
