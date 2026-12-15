package site

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAdminUpsertExternalLinksIdempotentAndWeightUpdate(t *testing.T) {
	h := newAdminHarness(t, nil)
	h.login()

	// 1. 首次入池：新建 1 个正常新站 + 自动拦截 2 个 *4d/*toto 低首存彩票词站
	first := h.call("POST", "/admin/api/external-links/upsert", map[string]any{
		"source_file": "auto-init-test",
		"items": []map[string]any{
			{
				"domain":         "freshbrand.cc",
				"lang":           "id",
				"anchor_text":    "freshbrand",
				"target_url":     "https://freshbrand.cc",
				"category":       "system1",
				"recommend_tier": 1,
				"weight":         600,
				"enabled":        true,
				"remark":         "系统1;ab=gradual;ramp=60;stage=brand_new_crown",
			},
			{
				"domain":         "lucky4d.cc",
				"lang":           "id",
				"anchor_text":    "lucky4d",
				"target_url":     "https://lucky4d.cc",
				"recommend_tier": 1,
				"weight":         600,
			},
			{
				"domain":         "megatoto88.com",
				"lang":           "id",
				"anchor_text":    "megatoto88",
				"target_url":     "https://megatoto88.com",
				"recommend_tier": 1,
				"weight":         600,
			},
		},
	}, 200)["data"].(map[string]any)

	if int(first["created"].(float64)) != 1 || int(first["updated"].(float64)) != 0 {
		t.Fatalf("expected 1 created, got: %+v", first)
	}
	if len(first["rejected"].([]any)) != 2 {
		t.Fatalf("expected 2 lottery sites rejected, got: %+v", first["rejected"])
	}

	revAfterCreate := h.rt.Snapshot().Revision

	// 2. 二次幂等调用（哪怕改了 target_url 尾斜杠或锚文本大小写，只要域名一致且 update_existing=false 绝不重复挂，且不跳版本号）
	second := h.call("POST", "/admin/api/external-links/upsert", map[string]any{
		"update_existing": false,
		"items": []map[string]any{
			{
				"domain":      "FRESHBRAND.CC",
				"lang":        "id",
				"anchor_text": "FreshBrand APK",
				"target_url":  "https://freshbrand.cc/",
				"weight":      100,
			},
		},
	}, 200)["data"].(map[string]any)

	if int(second["created"].(float64)) != 0 || int(second["skipped"].(float64)) != 1 {
		t.Fatalf("expected strict idempotent skip, got: %+v", second)
	}
	if h.rt.Snapshot().Revision != revAfterCreate {
		t.Fatalf("noop upsert unnecessarily bumped runtime revision: %d -> %d", revAfterCreate, h.rt.Snapshot().Revision)
	}

	// 3. 冒头提权调权模式（update_existing=true）：原地升级 ramp=100 且同步刷新 RuntimeExternalRecord，库里始终只有 1 条
	third := h.call("POST", "/admin/api/external-links/upsert", map[string]any{
		"update_existing": true,
		"domain":          "freshbrand.cc",
		"weight":          260,
		"remark":          "系统1;ab=gradual;ramp=100;stage=traction_sprint",
	}, 200)["data"].(map[string]any)

	if int(third["created"].(float64)) != 0 || int(third["updated"].(float64)) != 1 {
		t.Fatalf("expected 1 updated, got: %+v", third)
	}

	var rows []SiteLink
	if err := h.db.Where("kind = ?", "external").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Weight != 260 || !strings.Contains(rows[0].Remark, "ramp=100") {
		t.Fatalf("unexpected external rows after upsert: %+v", rows)
	}
	var snap RuntimeExternalRecord
	if err := h.db.First(&snap, "link_id = ?", rows[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.Payload, "ramp=100") || !strings.Contains(snap.Payload, `"weight":260`) {
		t.Fatalf("snapshot payload was not synced on upsert update: %s", snap.Payload)
	}

	// 4. 重复调权无变化 -> skipped，版本号不变
	revAfterUpdate := h.rt.Snapshot().Revision
	fourth := h.call("POST", "/admin/api/external-links/upsert", map[string]any{
		"update_existing": true,
		"domain":          "freshbrand.cc",
		"weight":          260,
		"remark":          "系统1;ab=gradual;ramp=100;stage=traction_sprint",
	}, 200)["data"].(map[string]any)
	if int(fourth["skipped"].(float64)) != 1 || h.rt.Snapshot().Revision != revAfterUpdate {
		t.Fatalf("unchanged update should skip without bumping revision: %+v", fourth)
	}
}

func TestAdminBearerAPITokenValidationAndAuth(t *testing.T) {
	h := newAdminHarness(t, nil)

	// 1. 未配置 APIToken 时，带 Bearer Token 必须被拒收（401）
	r1 := httptest.NewRequest(http.MethodPost, "http://preview.test/admin/api/external-links/upsert", bytes.NewBufferString(`{"domain":"a.cc"}`))
	r1.Header.Set("Content-Type", "application/json")
	r1.Header.Set("Authorization", "Bearer 0123456789abcdef0123456789abcdef")
	w1 := httptest.NewRecorder()
	h.router.ServeHTTP(w1, r1)
	if w1.Code != 401 {
		t.Fatalf("expected 401 when APIToken unset, got %d: %s", w1.Code, w1.Body.String())
	}

	// 2. 环境变量校验：短于 32 字节必须报错
	t.Setenv("ADMIN_API_TOKEN", "too-short-token")
	if err := ValidateAdminEnvironment(); err == nil {
		t.Fatal("expected short ADMIN_API_TOKEN to fail validation")
	}

	// 3. 配置 32+ 字节强 Token 后，可用单步 Bearer 直调（无需 Cookie/CSRF）
	validToken := "spider-auto-token-0123456789abcdef0123456789"
	t.Setenv("ADMIN_API_TOKEN", validToken)
	if err := ValidateAdminEnvironment(); err != nil {
		t.Fatalf("valid ADMIN_API_TOKEN rejected: %v", err)
	}
	opts, err := AdminOptionsFromEnv()
	if err != nil || opts.APIToken != validToken {
		t.Fatalf("unexpected AdminOptionsFromEnv: %+v err=%v", opts, err)
	}

	router2 := gin.New()
	if err := RegisterAdminRoutes(router2, h.rt, opts); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"domain": "bearer-init.cc", "lang": "vn", "weight": 600, "recommend_tier": 3})
	r2 := httptest.NewRequest(http.MethodPost, "http://preview.test/admin/api/external-links/upsert", bytes.NewReader(body))
	r2.Header.Set("Content-Type", "application/json")
	r2.Header.Set("Authorization", "Bearer "+validToken)
	w2 := httptest.NewRecorder()
	router2.ServeHTTP(w2, r2)
	if w2.Code != 200 {
		t.Fatalf("expected 200 with valid Bearer token, got %d: %s", w2.Code, w2.Body.String())
	}

	// 错误 Bearer token 必须被 401 拒绝
	r3 := httptest.NewRequest(http.MethodPost, "http://preview.test/admin/api/external-links/upsert", bytes.NewReader(body))
	r3.Header.Set("Content-Type", "application/json")
	r3.Header.Set("Authorization", "Bearer wrong-token-0123456789abcdef0123456789")
	w3 := httptest.NewRecorder()
	router2.ServeHTTP(w3, r3)
	if w3.Code != 401 {
		t.Fatalf("expected 401 with wrong Bearer token, got %d", w3.Code)
	}
}
