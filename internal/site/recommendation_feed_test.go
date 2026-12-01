package site

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sony/gobreaker/v2"
)

func TestPublicRecommendationFeedAddsOriginalDomainAndPath(t *testing.T) {
	var requests atomic.Int32
	var gotDomain, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		gotDomain, gotPath = r.URL.Query().Get("domain"), r.URL.Query().Get("path")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<h2>Link Terkait</h2><ul><li><a href="https://partner.example/path?x=1&amp;y=2" onclick="alert(1)" title="Partner">Partner</a></li></ul><script>alert(1)</script><a href="javascript:alert(2)">Unsafe</a>`)
	}))
	defer upstream.Close()

	feed, err := NewRecommendationFeed(upstream.URL+"/feed.php?source=test", upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{RecommendationFeed: feed})

	request := func(extra string) *httptest.ResponseRecorder {
		t.Helper()
		path := "/apps/example-app?domain=content.example&path=%2FNews%2FItem.html&lan=id" + extra
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Host = "outside.example"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}

	without := request("")
	if without.Code != http.StatusOK || strings.Contains(without.Body.String(), "Situs Rekomendasi") {
		t.Fatal("recommendation section rendered without the feed parameter")
	}
	if requests.Load() != 0 {
		t.Fatal("feed was requested without the feed parameter")
	}

	recommendOnly := request("&recommend=1")
	if strings.Contains(recommendOnly.Body.String(), "Situs Rekomendasi") || requests.Load() != 0 {
		t.Fatal("recommend parameter must not enable the feed")
	}

	with := request("&feed=1")
	if with.Code != http.StatusOK {
		t.Fatalf("recommendation request status = %d", with.Code)
	}
	if gotDomain != "content.example" || gotPath != "/News/Item.html" {
		t.Fatalf("feed parameters = %q / %q", gotDomain, gotPath)
	}
	body := with.Body.String()
	if !strings.Contains(body, "Situs Rekomendasi") || !strings.Contains(body, "Link Terkait") {
		t.Fatal("recommended section missing from the rendered page")
	}
	if !strings.Contains(body, `href="https://partner.example/path?x=1&amp;y=2"`) || !strings.Contains(body, `rel="noopener noreferrer"`) {
		t.Fatal("safe feed link was not preserved")
	}
	for _, unsafe := range []string{"onclick=", "javascript:", "<script>alert"} {
		if strings.Contains(body, unsafe) {
			t.Fatalf("unsafe feed content leaked: %s", unsafe)
		}
	}

	_ = request("&feed=1")
	if requests.Load() != 1 {
		t.Fatalf("feed cache miss count = %d", requests.Load())
	}
}

func TestRecommendationFeedRejectsNonHTTPURLsAndDifferentHostRedirects(t *testing.T) {
	if _, err := NewRecommendationFeed("file:///etc/passwd", nil); err == nil {
		t.Fatal("non-HTTP recommendation feed URL accepted")
	}
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.invalid/feed", http.StatusFound)
	}))
	defer redirect.Close()
	feed, err := NewRecommendationFeed(redirect.URL, redirect.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = feed.Fetch(context.Background(), "example.com", "/apps/example"); err == nil {
		t.Fatal("cross-host recommendation redirect was followed")
	}
}

func TestHubRecommendationFeedUsesSameFixedEndpoint(t *testing.T) {
	var gotDomain, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotDomain, gotPath = r.URL.Query().Get("domain"), r.URL.Query().Get("path")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<h2>Hub Recommendation</h2><a href="https://partner.example/hub">Partner</a>`)
	}))
	defer upstream.Close()
	feed, err := NewRecommendationFeed(upstream.URL+"/feed.php", upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{RecommendationFeed: feed})
	request := httptest.NewRequest(http.MethodGet, "/link/?lan=id&feed=1", nil)
	request.Host = "outside.example"
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Situs Rekomendasi") || !strings.Contains(response.Body.String(), "Hub Recommendation") {
		t.Fatalf("Hub recommendation missing: status=%d", response.Code)
	}
	if gotDomain != "outside.example" || gotPath != "/link/" {
		t.Fatalf("Hub feed parameters = %q / %q", gotDomain, gotPath)
	}
}

func TestRecommendationRequestPathPreservesOriginalCase(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "http://outside.example/index.php?domain=content.example&path="+url.QueryEscape(`/News/Item.html`)+"&feed=1", nil)
	if got := recommendationRequestPath(r); got != "/News/Item.html" {
		t.Fatalf("recommendation path = %q", got)
	}
	r = httptest.NewRequest(http.MethodGet, "http://outside.example/Apps/MixedCase.html?feed=1", nil)
	if got := recommendationRequestPath(r); got != "/Apps/MixedCase.html" {
		t.Fatalf("direct recommendation path = %q", got)
	}
}

// 失败结果按 key 缓存 30 秒；4xx 属于内容问题，不触发熔断。
func TestRecommendationFeedCachesFailuresBriefly(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	feed, err := NewRecommendationFeed(upstream.URL, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	feed.now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		if _, err := feed.Fetch(context.Background(), "example.com", "/same"); err == nil {
			t.Fatal("404 feed returned no error")
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("failed result not cached: %d upstream hits", hits.Load())
	}
	now = now.Add(recommendationFeedFailureTTL + time.Second)
	_, _ = feed.Fetch(context.Background(), "example.com", "/same")
	if hits.Load() != 2 {
		t.Fatalf("failed result cached past its TTL: %d upstream hits", hits.Load())
	}
	for i := 0; i < recommendationFeedTripFailures+2; i++ {
		_, _ = feed.Fetch(context.Background(), "example.com", fmt.Sprintf("/other-%d", i))
	}
	if want := int32(2 + recommendationFeedTripFailures + 2); hits.Load() != want {
		t.Fatalf("4xx tripped the breaker: %d upstream hits, want %d", hits.Load(), want)
	}
}

// 同一 key 的并发请求只打一次上游，且共享结果。
func TestRecommendationFeedMergesConcurrentRequests(t *testing.T) {
	var hits atomic.Int32
	entered, release := make(chan struct{}, 1), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		entered <- struct{}{}
		<-release
		w.Header().Set("Content-Type", "text/html")
		_, _ = fmt.Fprint(w, `<p>Shared</p>`)
	}))
	defer upstream.Close()
	feed, err := NewRecommendationFeed(upstream.URL, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	const callers = 5
	results := make(chan string, callers)
	var wg sync.WaitGroup
	fetch := func() {
		defer wg.Done()
		body, err := feed.Fetch(context.Background(), "example.com", "/merged")
		if err != nil {
			results <- "error: " + err.Error()
			return
		}
		results <- string(body)
	}
	wg.Add(callers)
	go fetch()
	<-entered
	for i := 1; i < callers; i++ {
		go fetch()
	}
	time.Sleep(100 * time.Millisecond) // 让其余调用方加入同一次请求
	close(release)
	wg.Wait()
	close(results)
	for body := range results {
		if body != "<p>Shared</p>" {
			t.Fatalf("merged caller result = %q", body)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("concurrent requests not merged: %d upstream hits", hits.Load())
	}
}

// 上游连续不可用后熔断：新路径不再逐个等待上游，而是立即跳过。
func TestRecommendationFeedOpensBreakerWhenUpstreamUnavailable(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer upstream.Close()
	feed, err := NewRecommendationFeed(upstream.URL, upstream.Client())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < recommendationFeedTripFailures; i++ {
		if _, err := feed.Fetch(context.Background(), "example.com", fmt.Sprintf("/down-%d", i)); !errors.Is(err, errRecommendationUnavailable) {
			t.Fatalf("5xx not classified as unavailable: %v", err)
		}
	}
	_, err = feed.Fetch(context.Background(), "example.com", "/new-path")
	if !errors.Is(err, gobreaker.ErrOpenState) {
		t.Fatalf("breaker not open after consecutive failures: %v", err)
	}
	if hits.Load() != recommendationFeedTripFailures {
		t.Fatalf("open breaker still requested upstream: %d hits", hits.Load())
	}
}
