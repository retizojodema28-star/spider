package site

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPyramidUniverseKeywordsSubdirAndLinkHub(t *testing.T) {
	bank, err := LoadLanguageBank("../../data/lan", "vn", "id", "pt")
	if err != nil {
		t.Fatalf("load language bank: %v", err)
	}

	// 1. 验证容量分档：普通合作站 100,000 页 vs 高权大学站/高蜘蛛活跃站 500,000 页
	ordSpec := partnerPageUniverseSpec("ordinary-partner-blog.com", 10)
	if ordSpec.TotalPages != 100_000 || ordSpec.TotalVolumes != 250 || ordSpec.PagesPerVolume() != 400 {
		t.Fatalf("unexpected ordinary partner spec: %+v", ordSpec)
	}
	eduSpec := partnerPageUniverseSpec("akperpantirapih.ac.id", 0)
	if !eduSpec.HighAuthority || eduSpec.TotalPages != 500_000 || eduSpec.TotalVolumes != 1_000 || eduSpec.PagesPerVolume() != 500 {
		t.Fatalf("unexpected high-authority edu spec: %+v", eduSpec)
	}
	promotedSpec := partnerPageUniverseSpec("hot-news-portal.com", 650)
	if !promotedSpec.HighAuthority || promotedSpec.TotalPages != 500_000 {
		t.Fatalf("expected active bot partner (>=500 hits) to promote to 500k tier, got %+v", promotedSpec)
	}

	snap := LegacySnapshot{
		LanguageBank:      bank,
		ShowExternalPanel: true,
		ExternalLinks: []LegacyManagedLink{
			{ID: 1, Domain: "garuda88.org", Language: "id", RecommendTier: 1, Weight: 500, Enabled: true, AnchorText: "GARUDA88", TargetURL: "https://garuda88.org"},
			{ID: 2, Domain: "jun88vip.net", Language: "vn", RecommendTier: 3, Weight: 500, Enabled: true, AnchorText: "JUN88", TargetURL: "https://jun88vip.net"},
		},
		Now: time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC),
	}
	cfg := SiteConfig{SiteKey: "default", DefaultLanguage: "vn", ExternalLinkLimit: 4}

	// 2. 验证带 /_zzasset/ 子目录挂载的印尼大学站（零合作方改动）：
	//    - 自动识别印尼语 id；
	//    - 生成 24 条金字塔导读链接（含印尼词库/外链关键词 + apk 热搜词根 + /_zzasset/link/ 聚合总表）；
	//    - 所有站内链接 100% 保留 /_zzasset/ 前缀不断链！
	reqSubdir := httptest.NewRequest("GET", "http://fengyun.cfd/_zzasset/mari777diskusi/?domain=akperpantirapih.ac.id", nil)
	reqSubdir.RequestURI = "/_zzasset/mari777diskusi/?domain=akperpantirapih.ac.id"
	pageSubdir, err := BuildLegacyPage(reqSubdir, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pageSubdir.Language != "id" {
		t.Fatalf("expected .ac.id partner without ?lan= to auto-detect id, got %s", pageSubdir.Language)
	}
	if pageSubdir.MountSubdir != "/_zzasset" || !strings.HasPrefix(pageSubdir.HomeURL, "/_zzasset/") {
		t.Fatalf("expected MountSubdir=/_zzasset and HomeURL under /_zzasset/, got mount=%q home=%q", pageSubdir.MountSubdir, pageSubdir.HomeURL)
	}
	if len(pageSubdir.TopicSiloLinks) < 22 {
		t.Fatalf("expected >=22 pyramid links on entry page, got %d", len(pageSubdir.TopicSiloLinks))
	}
	hasLinkHub := false
	var sampleVolPath, sampleArtPath string
	for _, sl := range pageSubdir.TopicSiloLinks {
		if !strings.HasPrefix(sl.Path, "/_zzasset/") {
			t.Fatalf("internal link dropped /_zzasset/ prefix and would 404 on partner site: %s", sl.Path)
		}
		if sl.Path == "/_zzasset/link/" {
			hasLinkHub = true
		}
		if strings.Contains(sl.Path, "-apk-vol-") && sampleVolPath == "" {
			sampleVolPath = sl.Path
		}
		if strings.Contains(sl.Path, "-p-") && strings.Contains(sl.Path, "apk") && sampleArtPath == "" {
			sampleArtPath = sl.Path
		}
	}
	if !hasLinkHub || sampleVolPath == "" || sampleArtPath == "" {
		t.Fatalf("missing expected pyramid links (hasLinkHub=%v vol=%q art=%q) in %+v", hasLinkHub, sampleVolPath, sampleArtPath, pageSubdir.TopicSiloLinks)
	}

	// 3. 验证点进第 2 层分卷目录页：输出 50 篇「关键词+APK」详情页 + 分组与跨卷导航，全部保留 /_zzasset/
	reqVol := httptest.NewRequest("GET", "http://fengyun.cfd"+sampleVolPath+"?domain=akperpantirapih.ac.id", nil)
	reqVol.RequestURI = sampleVolPath + "?domain=akperpantirapih.ac.id"
	pageVol, err := BuildLegacyPage(reqVol, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if len(pageVol.TopicSiloLinks) < 55 {
		t.Fatalf("expected volume catalog page to expose 50+ article & group links, got %d", len(pageVol.TopicSiloLinks))
	}
	for _, sl := range pageVol.TopicSiloLinks {
		if !strings.HasPrefix(sl.Path, "/_zzasset/") {
			t.Fatalf("volume page link dropped /_zzasset/ prefix: %s", sl.Path)
		}
	}

	// 4. 验证点进第 3 层「越南关键词+APK」专题详情页：URL 里的品牌词与页面 Brand / Title 100% 对齐！
	vnPath := "/tai-apk/tai-jun88-apk-chinh-thuc-p-125/"
	reqVN := httptest.NewRequest("GET", "http://fengyun.cfd"+vnPath+"?domain=truonghoc.edu.vn", nil)
	reqVN.RequestURI = vnPath + "?domain=truonghoc.edu.vn"
	pageVN, err := BuildLegacyPage(reqVN, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pageVN.Language != "vn" || !strings.EqualFold(pageVN.Brand, "JUN88") || !strings.Contains(strings.ToUpper(pageVN.Title), "JUN88") || !strings.Contains(strings.ToUpper(pageVN.Title), "APK") {
		t.Fatalf("expected Vietnamese keyword+APK URL to align Brand=JUN88 and Title containing JUN88 APK, got lang=%s brand=%q title=%q", pageVN.Language, pageVN.Brand, pageVN.Title)
	}

	// 5. 验证 /_zzasset/link/ 聚合总枢纽在子目录挂载下正常命中且归档链接保留 /_zzasset/
	hubSnap := HubSnapshot{
		Config:         &HubConfig{Enabled: true, TriggerKeyword: "link", ExternalMin: 4, ExternalMax: 6, DateNavNumMax: 10, SubdomainCount: 4, SubdomainDSL: "a4", IntroMinWords: 60},
		ActiveDate:     "2026-12-18",
		SnapshotMaxIDs: map[string]int{"2026-12-18": 1},
		ExternalRecords: map[int]HubExternalRecord{
			1: {ID: 1, Domain: "garuda88.org", AnchorText: "GARUDA88", TargetURL: "https://garuda88.org", RecommendTier: 1, Weight: 500, Enabled: true},
		},
		RecordLanguages: map[int]string{1: "id"},
	}
	reqHub := httptest.NewRequest("GET", "http://fengyun.cfd/_zzasset/link/?domain=akperpantirapih.ac.id", nil)
	reqHub.RequestURI = "/_zzasset/link/?domain=akperpantirapih.ac.id"
	hubPage, err := BuildHubPage(reqHub, cfg, snap, hubSnap)
	if err != nil {
		t.Fatalf("expected /_zzasset/link/ to resolve as HubPage, got err=%v", err)
	}
	for _, grp := range hubPage.DateNavigation {
		for _, lk := range grp.Links {
			if !strings.Contains(lk.URL, "/_zzasset/link") {
				t.Fatalf("hub DateNavigation URL dropped /_zzasset prefix: %s", lk.URL)
			}
		}
	}
}

func TestScheduledNoonMidnightReloadAndSubMillisecondCache(t *testing.T) {
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "sched.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}

	loc := time.FixedZone("UTC+7", 7*3600)
	var clockUnix atomic.Int64
	// 初始时间：10:30:00 UTC+7（距离中午 12:00 发车还有 1.5 小时 = 5400 秒）
	t1030 := time.Date(2026, 12, 18, 10, 30, 0, 0, loc)
	clockUnix.Store(t1030.Unix())

	rt, err := NewRuntime(context.Background(), db, RuntimeOptions{
		LanguageRoot:         "../../data/lan",
		AssetRoot:            "../../assets",
		Languages:            []string{"vn", "id", "pt"},
		DeferAdminReload:     true,
		ScheduledReloadHours: []int{0, 12},
		ReloadLocation:       loc,
		NowFunc:              func() time.Time { return time.Unix(clockUnix.Load(), 0).In(loc) },
	})
	if err != nil {
		t.Fatal(err)
	}

	next := rt.NextScheduledReload(t1030)
	wantNoon := time.Date(2026, 12, 18, 12, 0, 0, 0, loc)
	if !next.Equal(wantNoon) {
		t.Fatalf("NextScheduledReload from 10:30 = %v, want %v", next, wantNoon)
	}
	t1305 := time.Date(2026, 12, 18, 13, 5, 0, 0, loc)
	wantMidnight := time.Date(2026, 12, 19, 0, 0, 0, 0, loc)
	if gotMid := rt.NextScheduledReload(t1305); !gotMid.Equal(wantMidnight) {
		t.Fatalf("NextScheduledReload from 13:05 = %v, want %v", gotMid, wantMidnight)
	}

	adminOpts := AdminOptions{APIToken: "test-secret-token-1234567890-abcdefghijk"}
	router := NewRouterWithRuntime(rt, RouterOptions{
		AssetRoot:     "../../assets",
		Admin:         &adminOpts,
		SearchBotOnly: true,
	})
	gbotUA := "Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X) AppleWebKit/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"

	// 1. 首次蜘蛛请求：MISS，生成预压缩 Gzip 成品页，且动态 CDN-Cache-Control 严格小于等于剩余窗口秒数
	doBotFetch := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/?domain=akperpantirapih.ac.id", nil)
		req.Host = "fengyun.cfd"
		req.RemoteAddr = "127.0.0.1:23456"
		req.Header.Set("X-Real-IP", "103.241.192.27")
		req.Header.Set("User-Agent", gbotUA)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w1 := doBotFetch()
	if w1.Code != http.StatusOK || w1.Header().Get("X-Page-Cache") != "MISS" || w1.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected first request to MISS and return gzip, got code=%d cache=%q enc=%q", w1.Code, w1.Header().Get("X-Page-Cache"), w1.Header().Get("Content-Encoding"))
	}
	cdnHdr := w1.Header().Get("Cloudflare-CDN-Cache-Control")
	if !strings.Contains(cdnHdr, "public, max-age=") || strings.Contains(cdnHdr, "21600") {
		t.Fatalf("expected dynamic window-aligned Cloudflare-CDN-Cache-Control, got %q", cdnHdr)
	}
	gr, err := gzip.NewReader(bytes.NewReader(w1.Body.Bytes()))
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	unzipped1, _ := io.ReadAll(gr)
	_ = gr.Close()
	if len(unzipped1) < 1000 {
		t.Fatalf("unexpected short HTML body len=%d", len(unzipped1))
	}

	// 2. 第二次请求及连续 200 次高并发复抓：100% 命中内存预压缩池（HIT），单次平均响应耗时必须远低于 0.1s（实测 < 1ms）
	start := time.Now()
	const burstN = 200
	for i := 0; i < burstN; i++ {
		wh := doBotFetch()
		if wh.Header().Get("X-Page-Cache") != "HIT" || wh.Body.Len() != w1.Body.Len() {
			t.Fatalf("iteration %d expected memory cache HIT with identical gzip bytes", i)
		}
	}
	avgLatency := time.Since(start) / burstN
	if avgLatency > 5*time.Millisecond {
		t.Fatalf("memory cache hit average latency %v exceeded 5ms target (goal << 100ms)", avgLatency)
	}
	t.Logf("200 cached gzip spider responses avg latency = %v (target < 100ms)", avgLatency)

	// 3. 模拟平时分批录入新外链：前台内存快照 Revision 与页面缓存绝不重载抖动，但后台列表实时可见！
	initialRev := rt.Snapshot().Revision
	for i := 0; i < 5; i++ {
		payload := map[string]any{
			"domain":         "batchsite" + string(rune('a'+i)) + ".org",
			"lang":           "id",
			"anchor_text":    "BATCH" + string(rune('A'+i)),
			"target_url":     "https://batchsite" + string(rune('a'+i)) + ".org",
			"recommend_tier": 1,
			"weight":         500,
			"enabled":        true,
		}
		rawBody, _ := json.Marshal(payload)
		reqPost := httptest.NewRequest(http.MethodPost, "/admin/api/external-links", bytes.NewReader(rawBody))
		reqPost.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
		reqPost.Header.Set("Content-Type", "application/json")
		wPost := httptest.NewRecorder()
		router.ServeHTTP(wPost, reqPost)
		if wPost.Code != http.StatusOK || wPost.Header().Get("X-Runtime-Reload") != "scheduled" {
			t.Fatalf("batch write #%d failed: code=%d reloadHdr=%q body=%s", i, wPost.Code, wPost.Header().Get("X-Runtime-Reload"), wPost.Body.String())
		}
	}
	if rt.Snapshot().Revision != initialRev {
		t.Fatalf("public runtime snapshot reloaded prematurely during batch writes! got rev=%d want=%d", rt.Snapshot().Revision, initialRev)
	}
	// 前台缓存依然稳稳 HIT，没有被批量写入冲刷
	if wDuring := doBotFetch(); wDuring.Header().Get("X-Page-Cache") != "HIT" {
		t.Fatal("public page cache was unexpectedly invalidated during deferred admin writes")
	}
	// 后台管理查询接口立即可见刚刚写入的 5 条新外链
	reqList := httptest.NewRequest(http.MethodGet, "/admin/api/external-links?q=batchsite", nil)
	reqList.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusOK || !strings.Contains(wList.Body.String(), "batchsitee.org") {
		t.Fatalf("admin list should immediately reflect newly queued links, got %s", wList.Body.String())
	}

	// 4. 到达中午 12:00 发车时刻（模拟定时器的 ReloadIfChanged 触发）：一次性原子切换到最新 Revision 并清空旧缓存池！
	if err := rt.ReloadIfChanged(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rt.Snapshot().Revision <= initialRev {
		t.Fatalf("expected scheduled 12:00 reload to publish new revision > %d, got %d", initialRev, rt.Snapshot().Revision)
	}
	if wAfterNoon := doBotFetch(); wAfterNoon.Header().Get("X-Page-Cache") != "MISS" {
		t.Fatal("expected page cache to refresh cleanly right after 12:00 scheduled snapshot publication")
	}

	// 5. 验证内存蜘蛛实时统计仪接口 /admin/api/stats/spiders 与实时硬盘水位监测正常工作
	reqStats := httptest.NewRequest(http.MethodGet, "/admin/api/stats/spiders", nil)
	reqStats.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
	wStats := httptest.NewRecorder()
	router.ServeHTTP(wStats, reqStats)
	if wStats.Code != http.StatusOK || !strings.Contains(wStats.Body.String(), "googlebot_mobile_hits") || !strings.Contains(wStats.Body.String(), "disk_health") {
		t.Fatalf("spider stats endpoint failed: code=%d body=%s", wStats.Code, wStats.Body.String())
	}
	diskStat, ok := ReadDiskUsageStat("/")
	if !ok || diskStat.TotalBytes == 0 {
		t.Fatalf("expected valid ReadDiskUsageStat for /, got ok=%v stat=%+v", ok, diskStat)
	}
}

func TestSpiderLinkExposureTrackingAndSiteBuilderComparison(t *testing.T) {
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(dir, "exposure.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := MigrateAdmin(db); err != nil {
		t.Fatal(err)
	}

	rt, err := NewRuntime(context.Background(), db, RuntimeOptions{
		LanguageRoot: "../../data/lan",
		AssetRoot:    "../../assets",
		Languages:    []string{"vn", "id", "pt"},
	})
	if err != nil {
		t.Fatal(err)
	}

	adminOpts := AdminOptions{APIToken: "test-exposure-token-1234567890-abcdefghij"}
	router := NewRouterWithRuntime(rt, RouterOptions{
		AssetRoot:     "../../assets",
		Admin:         &adminOpts,
		SearchBotOnly: true,
	})

	// 0. 开启外链面板（与线上生产配置一致）
	cfgPayload, _ := json.Marshal(map[string]any{"site_key": "default", "show_external_panel": true})
	reqCfg := httptest.NewRequest(http.MethodPost, "/admin/api/sites/config", bytes.NewReader(cfgPayload))
	reqCfg.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
	reqCfg.Header.Set("Content-Type", "application/json")
	wCfg := httptest.NewRecorder()
	router.ServeHTTP(wCfg, reqCfg)
	if wCfg.Code != http.StatusOK {
		t.Fatalf("enable show_external_panel failed: %d %s", wCfg.Code, wCfg.Body.String())
	}

	// 1. 写入代表不同建站系统与试飞阶段的在库外链站点
	seedLinks := []map[string]any{
		{
			"domain":         "crown168.org",
			"lang":           "id",
			"anchor_text":    "CROWN168",
			"target_url":     "https://crown168.org",
			"recommend_tier": 1,
			"weight":         600,
			"enabled":        true,
			"remark":         "系统1;ab=direct;ramp=100;stage=brand_new_crown",
		},
		{
			"domain":         "trial88.org",
			"lang":           "id",
			"anchor_text":    "TRIAL88",
			"target_url":     "https://trial88.org",
			"recommend_tier": 1,
			"weight":         420,
			"enabled":        true,
			"remark":         "系统2;ab=gradual;ramp=80;stage=first_week_trial",
		},
		{
			"domain":         "idlezero.org",
			"lang":           "vn",
			"anchor_text":    "IDLEZERO",
			"target_url":     "https://idlezero.org",
			"recommend_tier": 3,
			"weight":         200,
			"enabled":        true,
			"remark":         "系统1;ab=direct;ramp=100;stage=evergreen",
		},
	}
	for _, item := range seedLinks {
		raw, _ := json.Marshal(item)
		req := httptest.NewRequest(http.MethodPost, "/admin/api/external-links", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("seed external link failed: code=%d body=%s", w.Code, w.Body.String())
		}
	}

	gbotMobile := "Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X) AppleWebKit/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	humanChrome := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"

	sendVisit := func(uri, ua string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, uri, nil)
		req.Host = "fengyun.cfd"
		req.RemoteAddr = "127.0.0.1:34567"
		req.Header.Set("X-Real-IP", "103.241.192.27")
		req.Header.Set("User-Agent", ua)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 2. 模拟合作站 1 连续两次 Googlebot 抓取（第 1 次 MISS，第 2 次内存缓存 HIT，两次都必须精准累加曝光！）+ 合作站 2 抓取 1 次 + 普通真人 2 次（不计曝光）
	wMiss := sendVisit("/?domain=akperpantirapih.ac.id", gbotMobile)
	wHit := sendVisit("/?domain=akperpantirapih.ac.id", gbotMobile)
	if wMiss.Header().Get("X-Page-Cache") != "MISS" || wHit.Header().Get("X-Page-Cache") != "HIT" {
		t.Fatalf("expected MISS then HIT, got %q then %q", wMiss.Header().Get("X-Page-Cache"), wHit.Header().Get("X-Page-Cache"))
	}
	sendVisit("/?domain=stisipmrappang.ac.id", gbotMobile)
	sendVisit("/?domain=akperpantirapih.ac.id", humanChrome)
	sendVisit("/?domain=stisipmrappang.ac.id", humanChrome)

	// 强制刷盘（无视 1 秒防抖）验证持久化与报表聚合
	if err := rt.ExposureTracker().Flush(context.Background()); err != nil {
		t.Fatalf("flush exposure tracker: %v", err)
	}

	// 3. 验证可视化看板 HTML 页面正常渲染
	reqHTML := httptest.NewRequest(http.MethodGet, "/admin/exposures", nil)
	wHTML := httptest.NewRecorder()
	router.ServeHTTP(wHTML, reqHTML)
	if wHTML.Code != http.StatusOK || !strings.Contains(wHTML.Body.String(), "谷歌蜘蛛与外链站点曝光配比看板") {
		t.Fatalf("expected /admin/exposures HTML page, got code=%d", wHTML.Code)
	}

	// 4. 验证 JSON 配比报表 API：总蜘蛛 = 3，拦截真人 = 2，crown168.org 曝光 = 3 次且覆盖 2 个独立合作源站！
	reqAPI := httptest.NewRequest(http.MethodGet, "/admin/api/stats/exposures?range=today", nil)
	reqAPI.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
	wAPI := httptest.NewRecorder()
	router.ServeHTTP(wAPI, reqAPI)
	if wAPI.Code != http.StatusOK {
		t.Fatalf("exposures API failed: code=%d body=%s", wAPI.Code, wAPI.Body.String())
	}
	var resp struct {
		OK   bool `json:"ok"`
		Data struct {
			Overview struct {
				GooglebotTotalHits  uint64 `json:"googlebot_total_hits"`
				FilteredHumanHits   uint64 `json:"filtered_human_hits"`
				GoogleLinkExposures uint64 `json:"google_link_exposures"`
				TotalPoolSites      int    `json:"total_pool_sites"`
				ExposedSites        int    `json:"exposed_sites"`
				ZeroExposureSites   int    `json:"zero_exposure_sites"`
			} `json:"overview"`
			Comparisons struct {
				BySystem []ExposureComparisonBucket `json:"by_system"`
				ByStage  []ExposureComparisonBucket `json:"by_stage"`
			} `json:"comparisons"`
			Sites []SiteExposureRow `json:"sites"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wAPI.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode exposures API: %v", err)
	}
	if resp.Data.Overview.GooglebotTotalHits != 3 || resp.Data.Overview.FilteredHumanHits != 2 {
		t.Fatalf("unexpected overview hits: %+v", resp.Data.Overview)
	}
	if resp.Data.Overview.TotalPoolSites != 3 || resp.Data.Overview.ExposedSites != 2 || resp.Data.Overview.ZeroExposureSites != 1 {
		t.Fatalf("expected 3 total pool sites (2 exposed id sites, 1 zero vn site), got %+v", resp.Data.Overview)
	}
	foundCrown := false
	for _, s := range resp.Data.Sites {
		if s.TargetDomain == "crown168.org" {
			foundCrown = true
			if s.PeriodGoogleExposures != 3 || s.PartnerCount != 2 || s.SystemGroup != "系统1" {
				t.Fatalf("unexpected crown168.org exposure stats: %+v", s)
			}
		}
	}
	if !foundCrown || len(resp.Data.Comparisons.BySystem) < 2 || len(resp.Data.Comparisons.ByStage) < 2 {
		t.Fatalf("missing site or comparison buckets: sites=%+v cmp=%+v", resp.Data.Sites, resp.Data.Comparisons)
	}

	// 5. 验证 CSV 导出带 UTF-8 BOM 且包含目标域名与曝光列
	reqCSV := httptest.NewRequest(http.MethodGet, "/admin/api/stats/exposures.csv?range=today", nil)
	reqCSV.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
	wCSV := httptest.NewRecorder()
	router.ServeHTTP(wCSV, reqCSV)
	if wCSV.Code != http.StatusOK || !strings.HasPrefix(wCSV.Body.String(), "\xEF\xBB\xBF") || !strings.Contains(wCSV.Body.String(), "crown168.org") {
		t.Fatalf("unexpected CSV export: code=%d body=%q", wCSV.Code, wCSV.Body.String())
	}
}

func TestDefaultIndonesianAndInternationalBareIPRegionAgnosticLinks(t *testing.T) {
	bank, err := LoadLanguageBank("../../data/lan", "id", "vn", "pt")
	if err != nil {
		t.Fatal(err)
	}
	ext := []LegacyManagedLink{
		{ID: 1, Domain: "idtop1.org", Language: "id", RecommendTier: 1, Weight: 500, Enabled: true, AnchorText: "IDTOP1", TargetURL: "https://idtop1.org"},
		{ID: 2, Domain: "vntop2.org", Language: "vn", RecommendTier: 3, Weight: 500, Enabled: true, AnchorText: "VNTOP2", TargetURL: "https://vntop2.org"},
		{ID: 3, Domain: "brtop3.org", Language: "pt", RecommendTier: 4, Weight: 500, Enabled: true, AnchorText: "BRTOP3", TargetURL: "https://brtop3.org"},
	}
	snap := LegacySnapshot{
		LanguageBank:      bank,
		ShowExternalPanel: true,
		ExternalLinks:     ext,
		Now:               time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
	}
	// 默认空 DefaultLanguage 验证系统兜底默认语言为印尼语 id
	cfg := SiteConfig{SiteKey: "default", ExternalLinkLimit: 5}

	// 1. 国际站点（如 klick.deal）：默认输出印尼语页面，但挂外链不区分地区（id + vn + pt 三地区全部参选上榜！）
	reqIntl := httptest.NewRequest("GET", "http://fengyun.cfd/?domain=klick.deal", nil)
	reqIntl.RequestURI = "/?domain=klick.deal"
	pIntl, err := BuildLegacyPage(reqIntl, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pIntl.Language != "id" || !pIntl.RegionAgnosticLinks || len(pIntl.ExternalLinks) != 3 {
		t.Fatalf("expected international domain klick.deal to default to lang=id with all 3 regional links, got lang=%s agnostic=%v links=%+v", pIntl.Language, pIntl.RegionAgnosticLinks, pIntl.ExternalLinks)
	}

	// 2. 英语站点（显式 lan=en）：不区分挂外链地区，三地区外链全部上榜
	reqEN := httptest.NewRequest("GET", "http://fengyun.cfd/?domain=ushopandhra.com&lan=en", nil)
	reqEN.RequestURI = "/?domain=ushopandhra.com&lan=en"
	pEN, err := BuildLegacyPage(reqEN, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if !pEN.RegionAgnosticLinks || len(pEN.ExternalLinks) != 3 {
		t.Fatalf("expected English international site to include all 3 regional links, got agnostic=%v links=%+v", pEN.RegionAgnosticLinks, pEN.ExternalLinks)
	}

	// 3. 裸 IP 访问过来的地址（如 ?domain=103.241.155.10，哪怕带了旧 recommend=3）：默认印尼语 + 不区分挂外链地区！
	reqIP := httptest.NewRequest("GET", "http://fengyun.cfd/page-a?domain=103.241.155.10&recommend=3", nil)
	reqIP.RequestURI = "/page-a?domain=103.241.155.10&recommend=3"
	pIP, err := BuildLegacyPage(reqIP, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pIP.Language != "id" || !pIP.RegionAgnosticLinks || len(pIP.ExternalLinks) != 3 {
		t.Fatalf("expected bare IP request to default to id and bypass regional filter (all 3 links), got lang=%s agnostic=%v links=%+v", pIP.Language, pIP.RegionAgnosticLinks, pIP.ExternalLinks)
	}
	if gotRoot := partnerRampRootDomain("103.241.155.10"); gotRoot != "103.241.155.10" {
		t.Fatalf("bare IP must not be truncated by partnerRampRootDomain, got %q", gotRoot)
	}

	// 4. 验证 /link/ 聚合页在国际站与裸 IP 上同样不区分外链地区（PoolSize == 3）
	hubSnap := HubSnapshot{
		Config:         &HubConfig{Enabled: true, TriggerKeyword: "link", ExternalMin: 3, ExternalMax: 6, DateNavNumMax: 10, SubdomainCount: 4, SubdomainDSL: "a4", IntroMinWords: 60},
		ActiveDate:     "2026-12-18",
		SnapshotMaxIDs: map[string]int{"2026-12-18": 3},
		ExternalRecords: map[int]HubExternalRecord{
			1: {ID: 1, Domain: "idtop1.org", AnchorText: "IDTOP1", TargetURL: "https://idtop1.org", RecommendTier: 1, Weight: 500, Enabled: true},
			2: {ID: 2, Domain: "vntop2.org", AnchorText: "VNTOP2", TargetURL: "https://vntop2.org", RecommendTier: 3, Weight: 500, Enabled: true},
			3: {ID: 3, Domain: "brtop3.org", AnchorText: "BRTOP3", TargetURL: "https://brtop3.org", RecommendTier: 4, Weight: 500, Enabled: true},
		},
		RecordLanguages: map[int]string{1: "id", 2: "vn", 3: "pt"},
	}
	for _, hubURI := range []string{"/link/?domain=klick.deal", "/link/?domain=103.241.155.10"} {
		rHub := httptest.NewRequest("GET", "http://fengyun.cfd"+hubURI, nil)
		rHub.RequestURI = hubURI
		hp, err := BuildHubPage(rHub, cfg, snap, hubSnap)
		if err != nil {
			t.Fatalf("%s hub error: %v", hubURI, err)
		}
		if hp.PoolSize != 3 {
			t.Fatalf("%s expected region-agnostic hub PoolSize=3, got %d", hubURI, hp.PoolSize)
		}
	}

	// 5. 验证专属国别域名（如印尼大学站 .ac.id）依然精准挂本地区外链（不混入 vn/pt）
	reqEduID := httptest.NewRequest("GET", "http://fengyun.cfd/?domain=akperpantirapih.ac.id", nil)
	reqEduID.RequestURI = "/?domain=akperpantirapih.ac.id"
	pEduID, err := BuildLegacyPage(reqEduID, cfg, snap)
	if err != nil {
		t.Fatal(err)
	}
	if pEduID.RegionAgnosticLinks || len(pEduID.ExternalLinks) != 1 || pEduID.ExternalLinks[0].Path != "https://idtop1.org" {
		t.Fatalf("expected .ac.id national site to remain scoped to Indonesian links, got agnostic=%v links=%+v", pEduID.RegionAgnosticLinks, pEduID.ExternalLinks)
	}
}

func TestVesselsrentPartnerFixes(t *testing.T) {
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{})

	for _, uri := range []string{
		"/huong-dan-apk/88bet/?domain=vesselsrent.com",
		"/?domain=vesselsrent.com",
		"/link/?domain=vesselsrent.com",
	} {
		req := httptest.NewRequest(http.MethodGet, "http://fengyun.cfd"+uri, nil)
		req.Host = "fengyun.cfd"
		req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.6778.69 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d", uri, w.Code)
		}
		htmlBody := w.Body.String()

		// 1. 外部合作站抑制显式 canonical 与 og:url，且 JSON-LD 不含 /index.html 或主控域名泄露
		for _, forbidden := range []string{
			`rel="canonical"`,
			`property="og:url"`,
			`fengyun.cfd`,
			`/index.html`,
			`Does every request read MySQL`,
			`Is this page stable`,
			`LessPass`,
			`TrovePass`,
			`AdAway`,
			`PCAPdroid`,
			`F-Droid`,
		} {
			if strings.Contains(htmlBody, forbidden) {
				t.Fatalf("GET %s leaked forbidden footprint %q", uri, forbidden)
			}
		}

		if !strings.HasPrefix(uri, "/link/") {
			// 2. 详情页包含原生高清矢量图标 <svg、打乱后的合作站专属 CSS 类名、对比表格以及 BreadcrumbList 面包屑卡片
			prof := getPartnerObfuscationProfile("vesselsrent.com")
			obfSVGCls := prof.mapClass("partner-svg-icon")
			obfGridCls := prof.mapClass("partner-single-grid")
			for _, must := range []string{
				`<svg `,
				obfSVGCls,
				obfGridCls,
				`<table `,
				`"BreadcrumbList"`,
				`<meta name="robots" content="index, follow">`,
				`<meta name="twitter:card" content="summary">`,
				`/apk-sitemap.xml`,
			} {
				if !strings.Contains(htmlBody, must) {
					t.Fatalf("GET %s missing expected partner fix marker %q", uri, must)
				}
			}
			// 原始模板通用类名已被彻底打乱消除
			for _, rawCls := range []string{`class="detail-grid`, `class="app-hero`, `partner-single-grid`, `partner-svg-icon`} {
				if strings.Contains(htmlBody, rawCls) {
					t.Fatalf("GET %s still exposed un-obfuscated template class %q", uri, rawCls)
				}
			}
		}
	}
}

func TestAllTenSEOOptimizationDirections(t *testing.T) {
	rt := testRuntime(t)
	adminOpts := &AdminOptions{
		APIToken: "0123456789abcdef0123456789abcdef01234567",
	}
	router := NewRouterWithRuntime(rt, RouterOptions{Admin: adminOpts})
	botUA := "Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"

	// 1. 方向 4：验证 16 套差异化语义骨架分布 & 不同合作站 CSS 类名 100% 互不重合
	seenVariants := map[int]bool{}
	for i := 0; i < 96; i++ {
		dom := fmt.Sprintf("partner-site-%d.co.id", i)
		v := partnerLayoutVariant(dom, "fengyun.cfd")
		if v < 0 || v >= 16 {
			t.Fatalf("unexpected layout variant %d", v)
		}
		seenVariants[v] = true
	}
	if len(seenVariants) < 12 {
		t.Fatalf("expected wide coverage across 16 skeleton variants, got only %d distinct variants", len(seenVariants))
	}
	profA := getPartnerObfuscationProfile("alpha-news.co.id")
	profB := getPartnerObfuscationProfile("bravo-portal.vn")
	if profA.mapClass("detail-grid") == profB.mapClass("detail-grid") {
		t.Fatal("different partner domains must never share the same obfuscated CSS class")
	}

	// 2. 方向 1：验证 ETag + If-None-Match 命中智能 HTTP 304 Not Modified 零字节极速响应（含缓存前与缓存后）
	req1 := httptest.NewRequest(http.MethodGet, "http://fengyun.cfd/panduan-apk/test-304?domain=vesselsrent.com", nil)
	req1.Host = "fengyun.cfd"
	req1.Header.Set("User-Agent", botUA)
	w1 := httptest.NewRecorder()
	router.ServeHTTP(w1, req1)
	etag := w1.Header().Get("ETag")
	if w1.Code != http.StatusOK || etag == "" {
		t.Fatalf("expected 200 with ETag on initial crawl, got code=%d etag=%q", w1.Code, etag)
	}
	req304 := httptest.NewRequest(http.MethodGet, "http://fengyun.cfd/panduan-apk/test-304?domain=vesselsrent.com", nil)
	req304.Host = "fengyun.cfd"
	req304.Header.Set("User-Agent", botUA)
	req304.Header.Set("If-None-Match", etag)
	w304 := httptest.NewRecorder()
	router.ServeHTTP(w304, req304)
	if w304.Code != http.StatusNotModified || w304.Body.Len() != 0 {
		t.Fatalf("expected 304 Not Modified with 0-byte body on repeat Googlebot crawl, got code=%d len=%d", w304.Code, w304.Body.Len())
	}

	// 3. 方向 7：验证合作站专属 /apk-sitemap.xml 与挂载子目录 /_zzasset/apk-sitemap.xml 动态输出合法 XML 地图
	for _, smURI := range []string{"/apk-sitemap.xml?domain=vesselsrent.com", "/_zzasset/apk-sitemap-2.xml?domain=akperpantirapih.ac.id"} {
		rSM := httptest.NewRequest(http.MethodGet, "http://fengyun.cfd"+smURI, nil)
		rSM.Host = "fengyun.cfd"
		rSM.Header.Set("User-Agent", botUA)
		wSM := httptest.NewRecorder()
		router.ServeHTTP(wSM, rSM)
		if wSM.Code != http.StatusOK || !strings.Contains(wSM.Header().Get("Content-Type"), "application/xml") || !strings.Contains(wSM.Body.String(), "<urlset") {
			t.Fatalf("GET %s expected valid XML sitemap, got code=%d ct=%q body=%s", smURI, wSM.Code, wSM.Header().Get("Content-Type"), wSM.Body.String())
		}
	}

	// 4. 方向 9：验证 6:2:2 自然锚文本黄金比例多样化（确定性不抖动且包含三类自然形态）
	exactCnt, modCnt, domCnt := 0, 0, 0
	for i := 0; i < 100; i++ {
		h := sha1Hex(fmt.Sprintf("page-%d", i))
		got := diversifyPartnerAnchorText("TAIF168", "https://taif168.org", "id", h, 0)
		switch {
		case got == "TAIF168":
			exactCnt++
		case strings.Contains(got, "taif168.org"):
			domCnt++
		default:
			modCnt++
		}
	}
	if exactCnt < 45 || modCnt < 10 || domCnt < 10 {
		t.Fatalf("expected ~60/20/20 natural anchor distribution, got exact=%d mod=%d dom=%d", exactCnt, modCnt, domCnt)
	}

	// 5. 方向 2 & 3：验证死链自动熔断器（连续 3 次 502 熔断、403 Cloudflare 免误伤、200 自动恢复）与曝光缺口补量乘数
	cb := &targetLinkCircuitBreaker{}
	now := time.Now().UTC()
	for i := 0; i < 3; i++ {
		cb.RecordProbeResult("deadtarget.org", "https://deadtarget.org", false, 502, "HTTP 502", now)
	}
	if !cb.IsTripped("deadtarget.org", "") {
		t.Fatal("expected deadtarget.org to trip after 3 consecutive 502 failures")
	}
	// 403 Cloudflare 盾视为存活并立刻解除熔断
	cb.RecordProbeResult("deadtarget.org", "https://deadtarget.org", !isDeadHTTPStatus(403), 403, "", now)
	if cb.IsTripped("deadtarget.org", "") {
		t.Fatal("403 Cloudflare challenge must be treated as alive and clear circuit breaker")
	}

	// 6. 方向 8 & 10：验证裸 IP 合作站自动认领记忆库 & 后台合作商健康体检榜 API
	rLearn := httptest.NewRequest(http.MethodGet, "http://fengyun.cfd/?domain=198.51.100.77", nil)
	rLearn.Header.Set("Referer", "https://www.kampus-mitra.ac.id/artikel-1")
	resolvedHost, isBare := recoverPartnerHostIfBareIP("198.51.100.77", "fengyun.cfd", rLearn)
	if isBare || resolvedHost != "www.kampus-mitra.ac.id" {
		t.Fatalf("expected initial Referer to resolve bare IP, got host=%q isBare=%v", resolvedHost, isBare)
	}
	// 后续无 Referer 的纯蜘蛛请求也能从记忆库自动还原出 www.kampus-mitra.ac.id！
	rNextBot := httptest.NewRequest(http.MethodGet, "http://fengyun.cfd/?domain=198.51.100.77", nil)
	resolvedAgain, isBareAgain := recoverPartnerHostIfBareIP("198.51.100.77", "fengyun.cfd", rNextBot)
	if isBareAgain || resolvedAgain != "www.kampus-mitra.ac.id" {
		t.Fatalf("expected bare IP memory dictionary to auto-recover domain without Referer, got host=%q isBare=%v", resolvedAgain, isBareAgain)
	}

	rHealth := httptest.NewRequest(http.MethodGet, "/admin/api/stats/partner-health", nil)
	rHealth.Header.Set("Authorization", "Bearer "+adminOpts.APIToken)
	wHealth := httptest.NewRecorder()
	router.ServeHTTP(wHealth, rHealth)
	if wHealth.Code != http.StatusOK || !strings.Contains(wHealth.Body.String(), "circuit_breaker") || !strings.Contains(wHealth.Body.String(), "vesselsrent.com") {
		t.Fatalf("partner-health endpoint failed: code=%d body=%s", wHealth.Code, wHealth.Body.String())
	}

	// 7. 验证零损耗内联手机应用截图画廊（详情页 1 个图标 + 3 张界面预览图 = 4 个 <svg>，聚合页 1 张宽屏专题矢量图）
	if svgCnt := strings.Count(w1.Body.String(), "<svg "); svgCnt < 4 {
		t.Fatalf("expected detail partner page to contain hero SVG icon + 3 UI screenshot SVGs (>=4), got %d", svgCnt)
	}
	gzDetail := compressGzipFast(w1.Body.Bytes())
	if len(gzDetail) > 14336 {
		t.Fatalf("expected gzipped partner page with inline SVG gallery to remain ultra-compact (<14KB), got %d bytes", len(gzDetail))
	}
}

func BenchmarkPartnerSVGPreviewsGeneration(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = buildPartnerInlineSVGIcon("88BET APK", "abcdef0123456789abcdef0123456789abcdef01")
		_ = buildPartnerInlineSVGPreviews("id", "88BET APK", "6.4.0", "41.8 MB", "abcdef0123456789abcdef0123456789abcdef01")
	}
}
