package site

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLegacyShareURLKeepsRequestPort(t *testing.T) {
	bank := &LanguageBank{languages: map[string]languageData{
		"id": {
			words: []string{"Lucky", "Slot", "Android"},
			sentences: []string{
				"Halaman ini menyediakan informasi aplikasi Android yang stabil.",
				"Detail aplikasi disusun dari data lokal yang sudah dimuat.",
				"Navigasi halaman tetap menggunakan alamat yang sedang dibuka.",
				"Informasi versi dan gambar ditampilkan secara konsisten.",
				"Pengunjung dapat membuka bagian informasi APK dengan mudah.",
				"Tautan terkait ditampilkan terpisah dari kata kunci utama.",
			},
		},
	}}
	req := httptest.NewRequest("GET", "http://127.0.0.1:18082/apps/falcon-squad?lan=id", nil)
	req.RequestURI = "/apps/falcon-squad?lan=id"
	page, err := BuildLegacyPage(req, SiteConfig{DefaultLanguage: "id"}, LegacySnapshot{LanguageBank: bank})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := page.RawCanonical, "http://127.0.0.1:18082/apps/falcon-squad"; got != want {
		t.Fatalf("share URL = %q, want %q", got, want)
	}
	if got, want := page.Canonical, "https://127.0.0.1/apps/falcon-squad"; got != want {
		t.Fatalf("SEO canonical = %q, want %q", got, want)
	}
	if got, want := page.CanonicalHref, "http://127.0.0.1:18082/apps/falcon-squad"; got != want {
		t.Fatalf("canonical link = %q, want %q", got, want)
	}
	if page.Description == page.Paragraphs[0] {
		t.Fatal("description must not reuse the first random corpus sentence")
	}
	if strings.Contains(strings.ToLower(page.Description), "contoh lokal") || !strings.Contains(page.Description, page.Brand) {
		t.Fatalf("description should be app-specific, got %q", page.Description)
	}
	if got, want := string(page.Href(page.DisplayPath)), `href="/apps/falcon-squad"`; got != want {
		t.Fatalf("share href = %q, want %q", got, want)
	}
}

// 合作方带 domain 参数转发时，分享区块显示合作方域名，页面任何位置都不出现本站入口域名。
func TestLegacyShareURLUsesDomainParameter(t *testing.T) {
	rt := testRuntime(t)
	router := NewRouterWithRuntime(rt, RouterOptions{})
	fetch := func(target string) string {
		r := httptest.NewRequest("GET", target, nil)
		r.Host = "fengyun.cfd"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: code=%d", target, w.Code)
		}
		return w.Body.String()
	}
	body := fetch("/apps/xyz?domain=partner.example.test")
	if !strings.Contains(body, ">http://partner.example.test/apps/xyz</a>") {
		t.Fatal("share block should show the partner domain from the domain parameter")
	}
	if strings.Contains(body, "fengyun.cfd") {
		t.Fatal("page served for a partner domain must not mention the entry host")
	}
	// 不带 domain 参数时保持原行为：显示入口域名
	if body := fetch("/apps/xyz"); !strings.Contains(body, ">http://fengyun.cfd/apps/xyz</a>") {
		t.Fatal("share block without domain parameter should keep the entry host")
	}
}
