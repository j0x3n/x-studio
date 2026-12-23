package accounts

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"xstudio/internal/core"
)

func TestAIEndpointsAdminLifecycleAndSecurity(t *testing.T) {
	f := newShopFixture(t)

	// Mock relay server for /api/ai-endpoints/test
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1beta/models":
			core.WriteJSON(w, 200, core.Object{
				"models": []core.Object{
					{"name": "models/gemini-2.5-pro"},
					{"name": "models/gemini-nano-banana-3"},
				},
			})
		case "/v1beta/models/gemini-nano-banana-3:generateContent":
			// 1x1 valid PNG inside inlineData
			pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="
			core.WriteJSON(w, 200, core.Object{
				"candidates": []core.Object{{
					"content": core.Object{
						"parts": []core.Object{{"inlineData": core.Object{"mimeType": "image/png", "data": pngB64}}},
					},
				}},
			})
		default:
			w.WriteHeader(404)
		}
	}))
	defer relay.Close()

	// Create non-admin operator and verify 403 on all ai-endpoints routes
	var opRoleID int64
	if err := f.db.QueryRow("SELECT id FROM roles WHERE key='operator'").Scan(&opRoleID); err != nil {
		t.Fatal(err)
	}
	f.call(t, "POST", "/api/users", map[string]any{
		"username": "staff1", "password": "password123", "display_name": "运营1", "role_id": opRoleID, "shop_ids": []int64{1},
	}, 201)

	adminClient := f.client
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar}
	f.call(t, "POST", "/api/login", map[string]any{"username": "staff1", "password": "password123"}, 200)
	f.call(t, "GET", "/api/ai-endpoints", nil, 403)
	f.call(t, "POST", "/api/ai-endpoints", map[string]any{"name": "x"}, 403)
	f.call(t, "POST", "/api/ai-endpoints/test", map[string]any{"name": "x"}, 403)

	// Switch back to admin
	f.client = adminClient

	list := f.call(t, "GET", "/api/ai-endpoints", nil, 200)
	if items, ok := list["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("expected empty list, got %+v", list)
	}

	rawKey := "AIzaSyTestSecretKey9876wxyz"
	created := f.call(t, "POST", "/api/ai-endpoints", map[string]any{
		"name":          "Gemini 中转",
		"protocol":      "gemini",
		"base_url":      relay.URL,
		"api_key":       rawKey,
		"text_model":    "gemini-2.5-pro",
		"image_model":   "gemini-nano-banana-3",
		"image_size":    "2K",
		"enabled":       true,
	}, 201)
	item := created["item"].(map[string]any)
	if _, leaked := item["api_key"]; leaked {
		t.Fatal("raw api_key leaked in create response")
	}
	if item["has_api_key"] != true || item["api_key_preview"] != "AIza****wxyz" {
		t.Fatalf("unexpected key metadata: %+v", item)
	}
	id := int64(item["id"].(float64))
	path := "/api/ai-endpoints/" + itoa(id)

	// Partial PATCH with empty api_key preserves saved key
	updated := f.call(t, "PATCH", path, map[string]any{
		"name":    "Gemini 正式渠道",
		"api_key": "",
	}, 200)["item"].(map[string]any)
	if updated["name"] != "Gemini 正式渠道" || updated["api_key_preview"] != "AIza****wxyz" {
		t.Fatalf("unexpected patch result: %+v", updated)
	}

	// Test saved endpoint via /api/ai-endpoints/test without re-sending api_key
	pingRes := f.call(t, "POST", "/api/ai-endpoints/test", map[string]any{"id": id, "mode": "ping"}, 200)
	if pingRes["ok"] != true {
		t.Fatalf("ping test failed: %+v", pingRes)
	}
	imgRes := f.call(t, "POST", "/api/ai-endpoints/test", map[string]any{"id": id, "mode": "image"}, 200)
	if imgRes["ok"] != true || imgRes["image_size"] != "1x1" {
		t.Fatalf("image test failed: %+v", imgRes)
	}

	// Bind endpoint in settings.ai_providers; invalid custom id fails with 400
	f.call(t, "PATCH", "/api/settings", map[string]any{
		"ai_providers": map[string]any{"text": "custom:999", "image": "api"},
	}, 400)
	ref := core.ProviderRef(id)
	f.call(t, "PATCH", "/api/settings", map[string]any{
		"ai_providers": map[string]any{"text": ref, "image": ref, "apply_to_workbench": true},
	}, 200)

	// Cannot disable or delete an active endpoint
	f.call(t, "PATCH", path, map[string]any{"enabled": false}, 409)
	f.call(t, "DELETE", path, nil, 409)

	// Audit log must never contain raw key
	rows, err := f.db.Query("SELECT detail FROM audit_log WHERE action LIKE 'ai_endpoint.%'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var detail string
		_ = rows.Scan(&detail)
		if strings.Contains(detail, rawKey) {
			t.Fatalf("raw key leaked into audit_log: %s", detail)
		}
	}

	// Unbind and delete
	f.call(t, "PATCH", "/api/settings", map[string]any{
		"ai_providers": map[string]any{"text": "api", "image": "api", "apply_to_workbench": false},
	}, 200)
	del := f.call(t, "DELETE", path, nil, 200)
	if del["deleted"] != true {
		t.Fatalf("delete failed: %+v", del)
	}

	// Sanity check unused imports aren't introduced
	_ = base64.StdEncoding
	_ = json.Marshal
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
