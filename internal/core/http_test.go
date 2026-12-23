package core

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouterRejectsUndeclaredAndUnknownAPIPermissions(t *testing.T) {
	for _, p := range []string{"", "unknown.permission"} {
		r := &Router{Core: &Core{mux: http.NewServeMux()}}
		r.Handle("GET /api/test", p, func(http.ResponseWriter, *http.Request) {})
		if r.err == nil {
			t.Fatal("未声明权限的接口被注册", p)
		}
	}
	r := &Router{Core: &Core{mux: http.NewServeMux()}}
	r.Raw("GET /api/test", func(http.ResponseWriter, *http.Request) {})
	if r.err == nil {
		t.Fatal("绕过权限声明的 API 被注册")
	}
}

func TestPersonalTokenOnlyWorksOnTokenRoutes(t *testing.T) {
	a := &Core{mux: http.NewServeMux()}
	a.TokenAuth = func(token, scope string) (User, error) {
		if token != "good" || scope != MarketIngest {
			return User{}, http.ErrNoCookie
		}
		return User{ID: 7, Role: Role{Key: "admin"}}, nil
	}
	r := &Router{Core: a}
	r.Handle("POST /api/market/ingest", MarketImport, func(w http.ResponseWriter, q *http.Request) { WriteJSON(w, 200, Object{"user": CurrentUser(q).ID}) })
	r.Handle("POST /api/other", LoggedIn, func(w http.ResponseWriter, q *http.Request) { WriteJSON(w, 200, Object{}) })
	call := func(path, token string) int {
		req := httptest.NewRequest("POST", path, nil)
		req.Header.Set("X-Requested-With", "fetch")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		a.serve(w, req)
		return w.Code
	}
	if c := call("/api/market/ingest", "good"); c != 200 {
		t.Fatal("token route rejected a valid token", c)
	}
	if c := call("/api/market/ingest", "bad"); c != 401 {
		t.Fatal("token route accepted a bad token", c)
	}
	if c := call("/api/other", "good"); c != 401 {
		t.Fatal("token worked outside TokenRoutes", c)
	}
}

func TestRegisterHostIsolation(t *testing.T) {
	a := &Core{mux: http.NewServeMux()}
	a.RegisterHost("Quote.LocalHost", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteJSON(w, 200, Object{"isolated": true, "method": r.Method, "path": r.URL.Path})
	}))
	r := &Router{Core: a}
	r.Handle("GET /api/private", LoggedIn, func(w http.ResponseWriter, _ *http.Request) { WriteJSON(w, 200, Object{}) })

	// Matching host (with port and mixed case) bypasses X-Requested-With and auth.
	req := httptest.NewRequest("PATCH", "/api/share/items/E1", nil)
	req.Host = "quote.localhost:8080"
	w := httptest.NewRecorder()
	a.serve(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"isolated":true`) {
		t.Fatalf("isolated host failed: code=%d body=%s", w.Code, w.Body.String())
	}

	// Non-matching host still enforces X-Requested-With and auth.
	req2 := httptest.NewRequest("POST", "/api/private", nil)
	req2.Host = "studio.xcc.im"
	w2 := httptest.NewRecorder()
	a.serve(w2, req2)
	if w2.Code != 403 {
		t.Fatalf("expected 403 without X-Requested-With, got %d", w2.Code)
	}
	req3 := httptest.NewRequest("GET", "/api/private", nil)
	req3.Host = "studio.xcc.im"
	w3 := httptest.NewRecorder()
	a.serve(w3, req3)
	if w3.Code != 401 {
		t.Fatalf("expected 401 without login, got %d", w3.Code)
	}
}
