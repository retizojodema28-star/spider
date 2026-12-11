package site

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLegacyExternalLinksUseStableTwelveItemSet(t *testing.T) {
	external := make([]LegacyManagedLink, 0, 20)
	mainExternal := make([]LegacyManagedLink, 0, 20)
	for i := 0; i < 20; i++ {
		external = append(external, LegacyManagedLink{
			ID: uint(i + 1), Enabled: true, AnchorText: fmt.Sprintf("External %02d", i+1), TargetURL: fmt.Sprintf("https://external-%02d.example/", i+1),
		})
		mainExternal = append(mainExternal, LegacyManagedLink{
			ID: uint(i + 101), Enabled: true, Language: "id", AnchorText: fmt.Sprintf("Main %02d", i+1), TargetURL: fmt.Sprintf("https://main-%02d.example/", i+1),
		})
	}
	requestedRelated := 100
	dayOne := time.Date(2026, 11, 26, 1, 0, 0, 0, time.UTC)
	snapshot := LegacySnapshot{
		LanguageBank:      legacyTestBank(t),
		Apps:              legacyTestApps(),
		ShowExternalPanel: true,
		MaxRelatedLinks:   &requestedRelated,
		ExternalLinks:     external,
		MainExternalLinks: mainExternal,
		Now:               dayOne,
	}
	request := httptest.NewRequest("GET", "http://preview.example.test/apps/sample-app-one?lan=id", nil)
	request.RequestURI = "/apps/sample-app-one?lan=id"
	page, err := BuildLegacyPage(request, SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 12}, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(page.ExternalLinks), 12; got != want {
		t.Fatalf("ordinary external links = %d, want %d", got, want)
	}
	if got, want := len(page.MainExternalLinks), 12; got != want {
		t.Fatalf("main external links = %d, want %d", got, want)
	}
	if got := len(page.RelatedLinks); got > legacyMaxRelatedLinks {
		t.Fatalf("related links = %d, want at most %d", got, legacyMaxRelatedLinks)
	}
	html := legacyRenderForTest(t, page)
	if !strings.Contains(html, "Tautan eksternal") {
		t.Fatal("external section does not use the localized PHP-compatible heading")
	}
	if strings.Contains(html, "100 links") {
		t.Fatal("hard-coded English link count leaked into the page")
	}

	snapshot.Now = dayOne.AddDate(0, 0, 1)
	nextDay, err := BuildLegacyPage(request, SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 12}, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	firstSet := map[string]bool{}
	nextSet := map[string]bool{}
	for _, link := range page.ExternalLinks {
		firstSet[link.Path] = true
	}
	for _, link := range nextDay.ExternalLinks {
		nextSet[link.Path] = true
	}
	if len(firstSet) == 0 || !mapKeysEqual(firstSet, nextSet) {
		t.Fatal("external-link set changed for the same route on the next UTC day")
	}
}

func TestLegacyRecommendSelectsAllOrMatchingTier(t *testing.T) {
	external := make([]LegacyManagedLink, 0, 36)
	for i := 0; i < 36; i++ {
		external = append(external, LegacyManagedLink{
			ID:            uint(i + 1),
			Enabled:       true,
			AnchorText:    fmt.Sprintf("External %02d", i+1),
			TargetURL:     fmt.Sprintf("https://tier-%d-%02d.example/", i%3, i+1),
			RecommendTier: i % 3,
		})
	}
	snapshot := LegacySnapshot{LanguageBank: legacyTestBank(t), Apps: legacyTestApps(), ShowExternalPanel: true, ExternalLinks: external}
	build := func(target string) LegacyPage {
		t.Helper()
		request := httptest.NewRequest("GET", target, nil)
		request.RequestURI = strings.TrimPrefix(target, "http://preview.example.test")
		page, err := BuildLegacyPage(request, SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 200}, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	all := build("http://preview.example.test/apps/sample-app-one?lan=id&recommend=0")
	defaultSelection := build("http://preview.example.test/apps/sample-app-one?lan=id")
	tierOne := build("http://preview.example.test/apps/sample-app-one?lan=id&recommend=1")
	tierTwo := build("http://preview.example.test/apps/sample-app-one?lan=id&recommend=2")
	feedOnly := build("http://preview.example.test/apps/sample-app-one?lan=id&feed=1")
	bare := build("http://preview.example.test/apps/sample-app-one")
	bareZero := build("http://preview.example.test/apps/sample-app-one?recommend=0")
	bareFeed := build("http://preview.example.test/apps/sample-app-one?feed=1")
	if len(all.ExternalLinks) != 36 || len(tierOne.ExternalLinks) != 12 || len(tierTwo.ExternalLinks) != 12 {
		t.Fatalf("filtered links = all %d, tier1 %d, tier2 %d", len(all.ExternalLinks), len(tierOne.ExternalLinks), len(tierTwo.ExternalLinks))
	}
	if all.Hash != tierOne.Hash || all.Hash != tierTwo.Hash || all.Hash != feedOnly.Hash || all.Hash != defaultSelection.Hash {
		t.Fatal("recommend and feed must not change the page hash")
	}
	if bare.Hash != bareZero.Hash || bare.Hash != bareFeed.Hash {
		t.Fatal("recommend=0 or feed=1 changed a query-free page hash")
	}
	paths := func(page LegacyPage) []string {
		out := make([]string, 0, len(page.ExternalLinks))
		for _, link := range page.ExternalLinks {
			out = append(out, link.Path)
		}
		return out
	}
	if strings.Join(paths(all), "\n") != strings.Join(paths(defaultSelection), "\n") || strings.Join(paths(all), "\n") != strings.Join(paths(feedOnly), "\n") {
		t.Fatal("recommend=0 and feed=1 must retain the full external-link selection")
	}
	seenTiers := map[string]bool{}
	for _, link := range all.ExternalLinks {
		if strings.Contains(link.Path, "tier-0-") {
			seenTiers["0"] = true
		}
		if strings.Contains(link.Path, "tier-1-") {
			seenTiers["1"] = true
		}
		if strings.Contains(link.Path, "tier-2-") {
			seenTiers["2"] = true
		}
	}
	if !seenTiers["0"] || !seenTiers["1"] || !seenTiers["2"] {
		t.Fatal("recommend=0 must include the complete recommend_tier pool")
	}
	for _, link := range tierOne.ExternalLinks {
		if !strings.Contains(link.Path, "tier-1-") {
			t.Fatalf("recommend=1 returned a non-tier-1 link: %s", link.Path)
		}
	}
	for _, link := range tierTwo.ExternalLinks {
		if !strings.Contains(link.Path, "tier-2-") {
			t.Fatalf("recommend=2 returned a non-tier-2 link: %s", link.Path)
		}
	}
}

func TestLegacyRecommendFiltersBeforeTwoHundredRowCeiling(t *testing.T) {
	external := make([]LegacyManagedLink, 0, 210)
	for i := 0; i < 205; i++ {
		external = append(external, LegacyManagedLink{ID: uint(i + 1), Enabled: true, AnchorText: fmt.Sprintf("Tier two %03d", i+1), TargetURL: fmt.Sprintf("https://tier-2-%03d.example/", i+1), RecommendTier: 2, Weight: 1000})
	}
	for i := 0; i < 5; i++ {
		external = append(external, LegacyManagedLink{ID: uint(206 + i), Enabled: true, AnchorText: fmt.Sprintf("Tier one %03d", i+1), TargetURL: fmt.Sprintf("https://tier-1-%03d.example/", i+1), RecommendTier: 1, Weight: 0})
	}
	snapshot := LegacySnapshot{LanguageBank: legacyTestBank(t), Apps: legacyTestApps(), ShowExternalPanel: true, ExternalLinks: external}
	request := httptest.NewRequest("GET", "http://preview.example.test/apps/sample-app-one?lan=id&recommend=1", nil)
	request.RequestURI = "/apps/sample-app-one?lan=id&recommend=1"
	page, err := BuildLegacyPage(request, SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 12}, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.ExternalLinks) != 5 {
		t.Fatalf("tier 1 after 200-row ceiling = %d, want 5", len(page.ExternalLinks))
	}
	for _, link := range page.ExternalLinks {
		if !strings.Contains(link.Path, "tier-1-") {
			t.Fatalf("pre-limit filter leaked %s", link.Path)
		}
	}
}

func TestLegacyWeightedPoolBreaksTwoHundredRowMonopolyAndAvoidsChurn(t *testing.T) {
	external := make([]LegacyManagedLink, 0, 740)
	// 200 links from system 3 (weight 200) that previously monopolized 100% of top-200 slots.
	for i := 0; i < 200; i++ {
		external = append(external, LegacyManagedLink{
			ID: uint(i + 1), Enabled: true, AnchorText: fmt.Sprintf("Sys3 %03d", i+1),
			TargetURL: fmt.Sprintf("https://sys3-%03d.example/", i+1), RecommendTier: 3, Weight: 200,
		})
	}
	// 500 links from system 1 (weight 100) that previously got 0% exposure on home/detail pages.
	for i := 0; i < 500; i++ {
		external = append(external, LegacyManagedLink{
			ID: uint(201 + i), Enabled: true, AnchorText: fmt.Sprintf("Sys1 %03d", i+1),
			TargetURL: fmt.Sprintf("https://sys1-%03d.example/", i+1), RecommendTier: 1, Weight: 100,
		})
	}
	// 40 cold-start uncrawled new sites boosted to weight 300.
	for i := 0; i < 40; i++ {
		external = append(external, LegacyManagedLink{
			ID: uint(701 + i), Enabled: true, AnchorText: fmt.Sprintf("Boost %03d", i+1),
			TargetURL: fmt.Sprintf("https://boost-%03d.example/", i+1), RecommendTier: 4, Weight: 300,
		})
	}

	snapshot := LegacySnapshot{LanguageBank: legacyTestBank(t), Apps: legacyTestApps(), ShowExternalPanel: true, ExternalLinks: external}
	cfg := SiteConfig{SiteKey: "default", DefaultLanguage: "id", ExternalLinkLimit: 12}

	hitsSys1, hitsSys3, hitsBoost := 0, 0, 0
	for p := 0; p < 120; p++ {
		uri := fmt.Sprintf("/apps/app-route-%03d?lan=id", p)
		req := httptest.NewRequest("GET", "http://preview.example.test"+uri, nil)
		req.RequestURI = uri
		page, err := BuildLegacyPage(req, cfg, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.ExternalLinks) != 12 {
			t.Fatalf("page %d external links = %d, want 12", p, len(page.ExternalLinks))
		}
		for _, link := range page.ExternalLinks {
			switch {
			case strings.Contains(link.Path, "https://sys1-"):
				hitsSys1++
			case strings.Contains(link.Path, "https://sys3-"):
				hitsSys3++
			case strings.Contains(link.Path, "https://boost-"):
				hitsBoost++
			}
		}
	}
	if hitsSys1 == 0 || hitsSys3 == 0 || hitsBoost == 0 {
		t.Fatalf("expected all tiers to receive crawl exposure, got sys1=%d sys3=%d boost=%d", hitsSys1, hitsSys3, hitsBoost)
	}
	avgSys1 := float64(hitsSys1) / 500.0
	avgSys3 := float64(hitsSys3) / 200.0
	avgBoost := float64(hitsBoost) / 40.0
	if !(avgBoost > avgSys3 && avgSys3 > avgSys1) {
		t.Fatalf("per-link exposure did not scale with weight: boost=%.2f sys3=%.2f sys1=%.2f", avgBoost, avgSys3, avgSys1)
	}

	// Disabling one selected link on a route must keep the other 11 links intact (no full-page churn).
	req := httptest.NewRequest("GET", "http://preview.example.test/apps/churn-check?lan=id", nil)
	req.RequestURI = "/apps/churn-check?lan=id"
	before, err := BuildLegacyPage(req, cfg, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	removedURL := before.ExternalLinks[0].Path
	updated := append([]LegacyManagedLink(nil), external...)
	for i := range updated {
		if updated[i].TargetURL == removedURL {
			updated[i].Enabled = false
		}
	}
	snapshot.ExternalLinks = updated
	after, err := BuildLegacyPage(req, cfg, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	afterSet := map[string]bool{}
	for _, link := range after.ExternalLinks {
		afterSet[link.Path] = true
	}
	if afterSet[removedURL] {
		t.Fatalf("disabled link %s still rendered", removedURL)
	}
	kept := 0
	for _, link := range before.ExternalLinks[1:] {
		if afterSet[link.Path] {
			kept++
		}
	}
	if kept != 11 {
		t.Fatalf("disabling 1 link caused link churn: only %d/11 remaining links preserved", kept)
	}
}

func mapKeysEqual(left, right map[string]bool) bool {
	if len(left) != len(right) {
		return false
	}
	for key := range left {
		if !right[key] {
			return false
		}
	}
	return true
}
