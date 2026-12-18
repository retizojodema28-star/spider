package site

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDomainAndLinkDeterminismAndUniqueness(t *testing.T) {
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets", SearchBotOnly: true})
	gbotUA := "Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"

	fetchHTML := func(uri, partnerServerIP string) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, uri, nil)
		req.Host = "fengyun.cfd"
		req.RemoteAddr = "127.0.0.1:45678"
		req.Header.Set("X-Real-IP", partnerServerIP)
		req.Header.Set("User-Agent", gbotUA)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.Len() == 0 {
			t.Fatalf("expected 200 non-empty HTML for %s, got code=%d len=%d", uri, w.Code, w.Body.Len())
		}
		return w.Body.String()
	}

	// 1. 同一域名 + 同一链接：连续请求多次必须 100% 完全一致
	first := fetchHTML("/berita/teknologi-101?domain=stisipmrappang.ac.id", "103.241.192.27")
	for i := 0; i < 4; i++ {
		again := fetchHTML("/berita/teknologi-101?domain=stisipmrappang.ac.id", "103.241.192.27")
		if again != first {
			t.Fatalf("repeat request #%d for same domain+link produced different HTML!", i+1)
		}
	}

	// 2. 域名改变（链接路径相同）：不同合作站返回的页面必须完全不同，绝不返回同一个页面
	partners := []string{"stisipmrappang.ac.id", "sman1sekotong.sch.id", "elsaf.or.id", "the-border-reivers.co.uk"}
	seenByDomain := map[string]string{}
	for _, dom := range partners {
		body := fetchHTML("/berita/teknologi-101?domain="+dom, "103.241.192.27")
		for prevDom, prevBody := range seenByDomain {
			if body == prevBody {
				t.Fatalf("different partner domains %s and %s returned identical HTML!", dom, prevDom)
			}
		}
		seenByDomain[dom] = body
	}

	// 3. 链接改变（同一合作站域名）：不同内页链接返回的页面也必须完全不同
	paths := []string{"/", "/berita/teknologi-101", "/berita/teknologi-102", "/panduan-apk/demo-app/"}
	seenByPath := map[string]string{}
	for _, p := range paths {
		body := fetchHTML(p+"?domain=stisipmrappang.ac.id", "103.241.192.27")
		for prevPath, prevBody := range seenByPath {
			if body == prevBody {
				t.Fatalf("different paths %s and %s on same domain returned identical HTML!", p, prevPath)
			}
		}
		seenByPath[p] = body
	}
}

func TestSearchBotSafetyHeadersAndAntiSpoof(t *testing.T) {
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{AssetRoot: "../../assets", SearchBotOnly: true})
	gbotUA := "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"

	// 1. 正常合作站转发真蜘蛛 UA：必须带上防下游合作站缓存泄密响应头 Cache-Control: private, no-store...
	reqPartner := httptest.NewRequest(http.MethodGet, "/?domain=akjepara.ac.id", nil)
	reqPartner.Host = "fengyun.cfd"
	reqPartner.RemoteAddr = "127.0.0.1:12345"
	reqPartner.Header.Set("X-Real-IP", "107.149.105.134")
	reqPartner.Header.Set("User-Agent", gbotUA)
	wPartner := httptest.NewRecorder()
	router.ServeHTTP(wPartner, reqPartner)
	if wPartner.Body.Len() == 0 {
		t.Fatal("legitimate partner-forwarded Googlebot request was blocked")
	}
	cc := wPartner.Header().Get("Cache-Control")
	if !strings.Contains(cc, "no-store") || !strings.Contains(cc, "private") {
		t.Fatalf("missing anti-leak Cache-Control header, got %q", cc)
	}

	// 2. 同行用非谷歌公网 IP 直接扫蜘蛛池入口域名（未带外部合作站 domain）企图扒外链池：必须返回空正文
	reqDirectSpoof := httptest.NewRequest(http.MethodGet, "/link/", nil)
	reqDirectSpoof.Host = "fengyun.cfd"
	reqDirectSpoof.RemoteAddr = "127.0.0.1:12345"
	reqDirectSpoof.Header.Set("X-Real-IP", "1.1.1.1") // 非 Google/Bing 官方公网 IP
	reqDirectSpoof.Header.Set("User-Agent", gbotUA)
	wDirectSpoof := httptest.NewRecorder()
	router.ServeHTTP(wDirectSpoof, reqDirectSpoof)
	if wDirectSpoof.Code != http.StatusOK || wDirectSpoof.Body.Len() != 0 {
		t.Fatalf("direct spoofed non-Google public IP scan must return empty body, got len=%d", wDirectSpoof.Body.Len())
	}

	// 3. 真谷歌官方 IP (66.249.66.1) 直接抓入口域名：正常放行
	reqDirectReal := httptest.NewRequest(http.MethodGet, "/link/", nil)
	reqDirectReal.Host = "fengyun.cfd"
	reqDirectReal.RemoteAddr = "127.0.0.1:12345"
	reqDirectReal.Header.Set("X-Real-IP", "66.249.66.1")
	reqDirectReal.Header.Set("User-Agent", gbotUA)
	wDirectReal := httptest.NewRecorder()
	router.ServeHTTP(wDirectReal, reqDirectReal)
	if wDirectReal.Body.Len() == 0 {
		t.Fatal("official Googlebot IP 66.249.66.1 direct crawl should succeed")
	}

	// 4. 混带扫描器/脚本特征的伪造 UA（即使带了合作站 domain）也必须拦截为空正文
	reqToolSpoof := httptest.NewRequest(http.MethodGet, "/?domain=akjepara.ac.id", nil)
	reqToolSpoof.Host = "fengyun.cfd"
	reqToolSpoof.RemoteAddr = "127.0.0.1:12345"
	reqToolSpoof.Header.Set("X-Real-IP", "107.149.105.134")
	reqToolSpoof.Header.Set("User-Agent", "python-requests/2.31.0 (compatible; Googlebot/2.1)")
	wToolSpoof := httptest.NewRecorder()
	router.ServeHTTP(wToolSpoof, reqToolSpoof)
	if wToolSpoof.Body.Len() != 0 {
		t.Fatal("python-requests spoofed Googlebot UA should return empty body")
	}
}

func TestBareIPCanonicalSuppressionAndGeoTierAlignment(t *testing.T) {
	bank, err := LoadLanguageBank("../../data/lan", "vn", "id", "pt")
	if err != nil {
		t.Fatalf("load vn,id,pt bank: %v", err)
	}
	links := []LegacyManagedLink{
		{ID: 1, Domain: "idnew1.cc", Language: "id", RecommendTier: 1, Weight: 300, Enabled: true, AnchorText: "idnew1", TargetURL: "https://idnew1.cc"},
		{ID: 2, Domain: "idsprint2.org", Language: "id", RecommendTier: 2, Weight: 600, Enabled: true, AnchorText: "idsprint2", TargetURL: "https://idsprint2.org", Remark: "系统2;ab=direct;ramp=100;stage=traction_sprint"},
		{ID: 3, Domain: "vnnew3.cc", Language: "vn", RecommendTier: 3, Weight: 300, Enabled: true, AnchorText: "vnnew3", TargetURL: "https://vnnew3.cc"},
		{ID: 4, Domain: "brnew4.cc", Language: "pt", RecommendTier: 4, Weight: 600, Enabled: true, AnchorText: "brnew4", TargetURL: "https://brnew4.cc"},
		{ID: 5, Domain: "idnew5.cc", Language: "id", RecommendTier: 1, Weight: 300, Enabled: true, AnchorText: "idnew5", TargetURL: "https://idnew5.cc"},
		{ID: 6, Domain: "idnew6.cc", Language: "id", RecommendTier: 2, Weight: 300, Enabled: true, AnchorText: "idnew6", TargetURL: "https://idnew6.cc"},
		{ID: 7, Domain: "banned1.pages.dev", Language: "id", RecommendTier: 1, Weight: 900, Enabled: true, AnchorText: "bannedpages", TargetURL: "https://banned1.pages.dev"},
		{ID: 8, Domain: "banned2.web.app", Language: "id", RecommendTier: 1, Weight: 900, Enabled: true, AnchorText: "bannedwebapp", TargetURL: "https://banned2.web.app"},
	}
	snap := LegacySnapshot{
		LanguageBank:      bank,
		ShowExternalPanel: true,
		ExternalLinks:     links,
		DomainBindings: []DomainBinding{
			{Domain: "intl-br-feeder.com", Language: "pt", SiteKey: "default", Remark: "tier=4;brazil_icebreaker"},
		},
		Now: time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC),
	}
	cfg := SiteConfig{SiteKey: "default", DefaultLanguage: "vn", ExternalLinkLimit: 4}

	// 1. 裸 IP 节点（如 103.241.192.27）不输出指向裸 IP 的自残 canonical 和 og:url
	reqBare := httptest.NewRequest("GET", "http://fengyun.cfd/kost-malang?domain=103.241.192.27&recommend=3", nil)
	reqBare.RequestURI = "/kost-malang?domain=103.241.192.27&recommend=3"
	pageBare, err := BuildLegacyPage(reqBare, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if !pageBare.SuppressCanonical {
		t.Fatal("expected SuppressCanonical=true for bare IP partner domain")
	}
	htmlBare := legacyRenderForTest(t, pageBare)
	if strings.Contains(htmlBare, `rel="canonical"`) || strings.Contains(htmlBare, `property="og:url"`) {
		t.Fatal("bare IP page leaked self-sabotaging canonical or og:url tag")
	}

	// 2. 印尼大学站 (.ac.id) 即使误带了 recommend=3，也自动纠偏回印尼语正文 + 只挂印尼池外链，且首段嵌链无同页重复，并生成 2 层专题内链
	reqEdu := httptest.NewRequest("GET", "http://fengyun.cfd/artikel-kampus?domain=stisipmrappang.ac.id&recommend=3", nil)
	reqEdu.RequestURI = "/artikel-kampus?domain=stisipmrappang.ac.id&recommend=3"
	pageEdu, err := BuildLegacyPage(reqEdu, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pageEdu.Language != "id" {
		t.Fatalf("expected .ac.id partner to align to language=id, got %s", pageEdu.Language)
	}
	for _, lk := range pageEdu.ExternalLinks {
		if strings.Contains(lk.Path, "vnnew3.cc") || strings.Contains(lk.Path, "brnew4.cc") {
			t.Fatalf(".ac.id partner leaked cross-language link: %s", lk.Path)
		}
		if strings.Contains(lk.Path, "pages.dev") || strings.Contains(lk.Path, "web.app") {
			t.Fatalf("free platform link leaked onto partner page: %s", lk.Path)
		}
	}
	if len(pageEdu.TopicSiloLinks) < 20 {
		t.Fatalf("expected rich 3-tier pyramid links (>=20) on external partner entry page, got %d", len(pageEdu.TopicSiloLinks))
	}
	// 验证第 3 层叶子专题路径严格封顶为最多 2 段（/<silo>/<slug>/），绝不继续向下裂变第 4 层深层子目录陷阱
	reqLayerLeaf := httptest.NewRequest("GET", "http://fengyun.cfd"+pageEdu.TopicSiloLinks[0].Path+"?domain=stisipmrappang.ac.id", nil)
	reqLayerLeaf.RequestURI = pageEdu.TopicSiloLinks[0].Path + "?domain=stisipmrappang.ac.id"
	pageLayerLeaf, err := BuildLegacyPage(reqLayerLeaf, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, sl := range pageLayerLeaf.TopicSiloLinks {
		trimmed := strings.Trim(sl.Path, "/")
		if strings.Count(trimmed, "/") > 1 {
			t.Fatalf("leaf topic silo link spawned deeper than 2 segments %q", sl.Path)
		}
	}

	// 验证详情页渲染出的外部目标域名 100% 零同页重复（首屏正文嵌链 + 中部列表合起来正好等于选出的唯一集合）
	htmlEdu := legacyRenderForTest(t, pageEdu)
	if strings.Contains(htmlEdu, "pages.dev") || strings.Contains(htmlEdu, "web.app") {
		t.Fatalf("rendered HTML leaked excluded free platform host")
	}
	outMatches := regexp.MustCompile(`href="(https://(?:idnew1\.cc|idsprint2\.org|idnew5\.cc|idnew6\.cc))"`).FindAllStringSubmatch(htmlEdu, -1)
	seenOut := map[string]int{}
	for _, m := range outMatches {
		seenOut[m[1]]++
		if seenOut[m[1]] > 1 {
			t.Fatalf("duplicate external link %s rendered on detail page", m[1])
		}
	}
	if len(seenOut) != len(pageEdu.ExternalLinks) {
		t.Fatalf("rendered unique external links = %d, want %d", len(seenOut), len(pageEdu.ExternalLinks))
	}

	// 3. 后台绑定了 pt + tier=4 的国际老站：无需传参自动渲染纯正 pt-BR 葡语页并定向喂巴西 tier=4 外链
	reqBR := httptest.NewRequest("GET", "http://fengyun.cfd/?domain=intl-br-feeder.com", nil)
	reqBR.RequestURI = "/?domain=intl-br-feeder.com"
	pageBR, err := BuildLegacyPage(reqBR, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pageBR.Language != "pt" || len(pageBR.ExternalLinks) != 1 || pageBR.ExternalLinks[0].Path != "https://brnew4.cc" {
		t.Fatalf("expected pt+tier=4 binding to serve pure pt page with brnew4.cc, got lang=%s links=%+v", pageBR.Language, pageBR.ExternalLinks)
	}
	htmlBR := legacyRenderForTest(t, pageBR)
	if !strings.Contains(htmlBR, `<html lang="pt-BR">`) {
		t.Fatal("expected <html lang=\"pt-BR\"> for Portuguese page")
	}

	// 4. 验证外部合作站聚合页 Hub 精简去目录化（6 条唯一正文嵌链、0 目录按钮框、0 假二级域名、0 跨语种 hreflang、0 ItemList 卖链清单）
	manyRows := make([]LegacyManagedLink, 0, 30)
	for i := 1; i <= 30; i++ {
		manyRows = append(manyRows, LegacyManagedLink{
			ID: uint(i), Domain: fmt.Sprintf("brand%02d.cc", i), Language: "id", RecommendTier: 1,
			Weight: 300, Enabled: true, AnchorText: fmt.Sprintf("brand%02d", i), TargetURL: fmt.Sprintf("https://brand%02d.cc", i),
		})
	}
	snapHub := snap
	snapHub.ExternalLinks = manyRows
	hubCfg := DefaultHubConfig()
	hubCfg.ExternalMin = 12
	hubCfg.ExternalMax = 12
	hubCfg.BottomLinkCount = 3
	reqHub := httptest.NewRequest("GET", "http://fengyun.cfd/link/?domain=stisipmrappang.ac.id", nil)
	reqHub.RequestURI = "/link/?domain=stisipmrappang.ac.id"
	hp, err := BuildHubPage(reqHub, cfg, snapHub, HubSnapshot{Config: &hubCfg})
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := RenderHubPage(&sb, hp); err != nil {
		t.Fatal(err)
	}
	hubHTML := sb.String()
	hubOutMatches := regexp.MustCompile(`href="(https://brand[0-9]{2}\.cc)"`).FindAllStringSubmatch(hubHTML, -1)
	seenHubOut := map[string]int{}
	for _, m := range hubOutMatches {
		seenHubOut[m[1]]++
		if seenHubOut[m[1]] > 1 {
			t.Fatalf("duplicate external link %s rendered twice on Hub page!", m[1])
		}
	}
	if len(seenHubOut) < 4 || len(seenHubOut) > 6 {
		t.Fatalf("expected external partner hub page to embed 4..6 lean editorial links, got %d", len(seenHubOut))
	}
	for _, forbidden := range []string{"hub-link-button", `rel="alternate" hreflang=`, `"@type":"ItemList"`, `class="topnav"`, `/assets/`} {
		if strings.Contains(hubHTML, forbidden) {
			t.Fatalf("external partner hub page leaked derived spam footprint %q", forbidden)
		}
	}

	// 5. 验证 70% 首页 + 30% 已验活核心内页深链确定性分布，且同一 pageHash 恒定不变
	deepCount := 0
	for i := 0; i < 100; i++ {
		ph := sha1Hex(fmt.Sprintf("test-page-hash-%d", i))
		u1 := resolveDeterministicTargetURL("https://sl888apk.pages.dev", "系统2;ab=direct;ramp=100;stage=brand_new_crown;dl=/sl888-apk,/masuk-sl888", ph)
		u2 := resolveDeterministicTargetURL("https://sl888apk.pages.dev", "系统2;ab=direct;ramp=100;stage=brand_new_crown;dl=/sl888-apk,/masuk-sl888", ph)
		if u1 != u2 {
			t.Fatalf("deeplink resolution not deterministic: %s vs %s", u1, u2)
		}
		if u1 != "https://sl888apk.pages.dev" {
			if u1 != "https://sl888apk.pages.dev/sl888-apk" && u1 != "https://sl888apk.pages.dev/masuk-sl888" {
				t.Fatalf("unexpected deeplink URL: %s", u1)
			}
			deepCount++
		}
	}
	if deepCount < 15 || deepCount > 45 {
		t.Fatalf("expected ~30%% deep links across 100 page hashes, got %d", deepCount)
	}

	// 6. 验证「存量常青老页面 0 假刷日期（反 Fake Freshness）+ 0 外链闪断（反 Link Churn）+ 6 大衍生暗雷清零」
	day1Snap := snapHub
	day1Snap.Now = time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	day30Snap := snapHub
	day30Snap.Now = time.Date(2027, 1, 16, 8, 0, 0, 0, time.UTC)
	cfg8 := SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 8}
	rEvergreen := httptest.NewRequest("GET", "http://fengyun.cfd/artikel-utama?domain=stisipmrappang.ac.id", nil)
	rEvergreen.RequestURI = "/artikel-utama?domain=stisipmrappang.ac.id"
	pDay1, err := BuildLegacyPage(rEvergreen, cfg8, day1Snap)
	if err != nil {
		t.Fatal(err)
	}
	pDay30, err := BuildLegacyPage(rEvergreen, cfg8, day30Snap)
	if err != nil {
		t.Fatal(err)
	}
	if pDay1.UpdatedISO != pDay30.UpdatedISO || pDay1.UpdatedISO == "2026-12-17" || pDay30.UpdatedISO == "2027-01-16" {
		t.Fatalf("evergreen partner page triggered Fake Freshness date bump: day1=%s day30=%s", pDay1.UpdatedISO, pDay30.UpdatedISO)
	}
	if len(pDay1.ExternalLinks) > 5 || len(pDay1.BodyExternalLinks) != 0 {
		t.Fatalf("expected <=5 pure contextual links and 0 bottom directory links, got ext=%d body=%d", len(pDay1.ExternalLinks), len(pDay1.BodyExternalLinks))
	}
	for i := range pDay1.ExternalLinks {
		if pDay1.ExternalLinks[i].Path != pDay30.ExternalLinks[i].Path {
			t.Fatalf("evergreen partner page suffered Link Churn at slot %d: %s -> %s", i, pDay1.ExternalLinks[i].Path, pDay30.ExternalLinks[i].Path)
		}
	}
	evergreenHTML := legacyRenderForTest(t, pDay1)
	for _, forbidden := range []string{
		"AggregateRating", `"softwareVersion":"3.5.2"`, `class="legacy-link-button"`,
		"route-specific discovery", "data-core-page-type", "/assets/", "⚡",
		"//apps.stisipmrappang.ac.id",
	} {
		if strings.Contains(evergreenHTML, forbidden) {
			t.Fatalf("external partner page leaked derived spam footprint %q", forbidden)
		}
	}

	// 7. 验证「每次新上站点通过自动长出的新增期号文章页极速挂载并永久焊死」
	hasTodayEditionLink := false
	var editionPath string
	for _, sl := range pDay1.TopicSiloLinks {
		if strings.Contains(sl.Path, "edisi-20261217-1") {
			hasTodayEditionLink = true
			editionPath = sl.Path
			break
		}
	}
	if !hasTodayEditionLink {
		t.Fatalf("expected evergreen page to surface today's new edition entry link, got %+v", pDay1.TopicSiloLinks)
	}
	// 往池子里模拟新上线一颗 600 权重皇冠新站 crown999.net
	launchPool := append([]LegacyManagedLink(nil), manyRows...)
	launchPool = append(launchPool, LegacyManagedLink{
		ID: 999, Domain: "crown999.net", Language: "id", RecommendTier: 1,
		Weight: 600, Enabled: true, AnchorText: "CROWN999", TargetURL: "https://crown999.net",
		Remark: "系统1;ab=direct;ramp=100;stage=brand_new_crown",
	})
	launchSnap := day1Snap
	launchSnap.ExternalLinks = launchPool
	crownHitsInEditions := 0
	for slot := 1; slot <= 6; slot++ {
		ep := fmt.Sprintf("/panduan-apk/edisi-20261217-%d", slot)
		rEd := httptest.NewRequest("GET", "http://fengyun.cfd"+ep+"?domain=stisipmrappang.ac.id", nil)
		rEd.RequestURI = ep + "?domain=stisipmrappang.ac.id"
		pEd, err := BuildLegacyPage(rEd, cfg8, launchSnap)
		if err != nil {
			t.Fatal(err)
		}
		if pEd.UpdatedISO != "2026-12-17" {
			t.Fatalf("edition page %s should honestly use edition date 2026-12-17, got %s", ep, pEd.UpdatedISO)
		}
		for _, lk := range pEd.ExternalLinks {
			if lk.Path == "https://crown999.net" {
				crownHitsInEditions++
			}
		}
	}
	if crownHitsInEditions == 0 {
		t.Fatalf("newly launched 600-weight crown site crown999.net failed to appear in new edition pages (checked %s..6)!", editionPath)
	}
}
