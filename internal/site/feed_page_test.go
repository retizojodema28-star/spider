package site

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFeedPageReplacesUpstreamLinksByTier(t *testing.T) {
	var gotDomain, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDomain, gotPath = r.URL.Query().Get("domain"), r.URL.Query().Get("path")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<h2>Link Terkait</h2><ul><li><a href="https://upstream.example/one">Upstream One</a> — first</li><li><a href="https://upstream.example/two">Upstream Two</a> — second</li></ul>`)
	}))
	defer upstream.Close()

	feed, err := NewRecommendationFeed(upstream.URL+"/feed.php", upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	rt := testRuntime(t)
	for _, link := range []SiteLink{
		{SiteKey: "default", Kind: "external", AppSlug: "falcon-squad", Language: "id", Domain: "global", AnchorText: "Tier One", TargetURL: "https://tier1.example/", RecommendTier: 1, Enabled: true, Weight: 10},
		{SiteKey: "default", Kind: "external", AppSlug: "falcon-squad", Language: "id", Domain: "global", AnchorText: "Tier Two", TargetURL: "https://tier2.example/", RecommendTier: 2, Enabled: true, Weight: 20},
	} {
		if err := rt.db.Create(&link).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := rt.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	router := NewRouterWithRuntime(rt, RouterOptions{RecommendationFeed: feed})

	get := func(extra string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/feed.php?domain=content.example&path=%2Fa%2Fb%2Fc.html&lan=id"+extra, nil)
		req.Host = "outside.example"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	without := get("")
	body := without.Body.String()
	if without.Code != http.StatusOK || !strings.Contains(body, "Link Terkait") {
		t.Fatalf("feed page status=%d", without.Code)
	}
	if !strings.Contains(body, "Upstream One") || !strings.Contains(body, "Upstream Two") {
		t.Fatal("upstream links missing without recommend")
	}
	if strings.Contains(body, "Tier One") || strings.Contains(body, "Tier Two") {
		t.Fatal("recommended links rendered without recommend parameter")
	}

	one := get("&recommend=1")
	body = one.Body.String()
	if one.Code != http.StatusOK || !strings.Contains(body, "Tier One") {
		t.Fatalf("tier 1 link missing: status=%d", one.Code)
	}
	if strings.Contains(body, "Tier Two") {
		t.Fatal("recommend=1 returned a tier 2 link")
	}
	if strings.Contains(body, "Upstream One") {
		t.Fatal("recommend=1 did not replace the first upstream list item")
	}
	if !strings.Contains(body, "Upstream Two") {
		t.Fatal("recommend=1 removed more upstream links than requested")
	}
	if !strings.Contains(body, `target="_blank" rel="noopener"`) {
		t.Fatal("recommended link should be crawlable and open in a new tab")
	}
	if strings.Contains(body, "Situs Rekomendasi") {
		t.Fatal("recommend must remain inside the upstream Link Terkait layout")
	}

	two := get("&recommend=2")
	body = two.Body.String()
	if !strings.Contains(body, "Tier Two") || strings.Contains(body, "Tier One") {
		t.Fatal("recommend=2 tier filter mismatch")
	}
	if strings.Contains(body, "Upstream One") {
		t.Fatal("recommend=2 did not replace the first upstream list item")
	}

	all := get("&recommend=0")
	body = all.Body.String()
	if !strings.Contains(body, "Tier One") || !strings.Contains(body, "Tier Two") {
		t.Fatal("recommend=0 should include the whole tier pool")
	}
	if strings.Contains(body, "Upstream One") || strings.Contains(body, "Upstream Two") {
		t.Fatal("recommend=0 should replace both upstream list items")
	}

	if gotDomain != "content.example" || gotPath != "/a/b/c.html" {
		t.Fatalf("feed parameters = %q / %q", gotDomain, gotPath)
	}
}
