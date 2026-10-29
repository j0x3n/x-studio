package studio_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"xstudio/internal/core"
	"xstudio/internal/modules/accounts"
	"xstudio/internal/modules/assets"
	"xstudio/internal/modules/copywriting"
	"xstudio/internal/modules/pipeline"
	"xstudio/internal/modules/products"
	"xstudio/internal/modules/studio"
)

type Object = core.Object

type testEnv struct {
	c      *core.Core
	s      *httptest.Server
	client *http.Client
}

func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newTestEnv(t *testing.T, cfgFn func(*core.Config)) *testEnv {
	t.Helper()
	dir := t.TempDir()
	cfg := core.Config{
		Listen:        "127.0.0.1:0",
		DataDir:       filepath.Join(dir, "data"),
		PromptDir:     filepath.Join(dir, "prompts"),
		TemplateDir:   filepath.Join(dir, "templates"),
		AdminUser:     "admin",
		AdminPassword: "AdminPassword123!",
		SessionSecret: "0123456789abcdef0123456789abcdef",
		AIKey:         "fake-key",
		VisionModel:   "vision",
		TextModel:     "text",
		ChromePath:    pipeline.ChromePath(os.Getenv("CHROME_PATH")),
		Workers:       2,
	}
	copyDir(t, filepath.Join("..", "..", "..", "templates"), cfg.TemplateDir)
	if err := os.MkdirAll(cfg.PromptDir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"分拣.md":   "按编号分拣",
		"文案.md":   "生成文案",
		"违禁词.txt": "保证招财\n",
	} {
		_ = os.WriteFile(filepath.Join(cfg.PromptDir, name), []byte(content), 0600)
	}
	if cfgFn != nil {
		cfgFn(&cfg)
	}
	web := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}}
	slots := []byte(`{"A1":{"cat":"white","desc":"白底主图"},"B1":{"cat":"ear","desc":"上耳实拍"},"C4_8mm":{"cat":"size","desc":"尺寸图"}}`)
	c, err := core.New(cfg, web, slots)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(accounts.New(c), products.New(c), assets.New(c), pipeline.New(c), copywriting.New(c), studio.New(c)); err != nil {
		_ = c.Close()
		t.Fatal(err)
	}
	s := httptest.NewServer(c.Handler())
	c.SetBaseURL(s.URL)
	t.Cleanup(func() {
		s.Close()
		_ = c.Close()
	})
	jar, _ := cookiejar.New(nil)
	return &testEnv{
		c:      c,
		s:      s,
		client: &http.Client{Jar: jar, Timeout: 60 * time.Second},
	}
}

func (e *testEnv) req(t *testing.T, method, path string, body any, wantStatus int) Object {
	t.Helper()
	var rBody *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rBody = bytes.NewReader(b)
	} else {
		rBody = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, e.s.URL+path, rBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", "fetch")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out Object
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != wantStatus {
		t.Fatalf("%s %s: status=%d want=%d body=%v", method, path, res.StatusCode, wantStatus, out)
	}
	return out
}

func (e *testEnv) login(t *testing.T, username, password string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	e.client.Jar = jar
	e.req(t, "POST", "/api/login", Object{"username": username, "password": password}, 200)
}

func (e *testEnv) roleIDByKey(t *testing.T, key string) int64 {
	t.Helper()
	roles := e.req(t, "GET", "/api/roles", nil, 200)["items"].([]any)
	for _, item := range roles {
		m := item.(Object)
		if m["key"] == key {
			return int64(m["id"].(float64))
		}
	}
	t.Fatalf("role %q not found", key)
	return 0
}

func (e *testEnv) waitJob(t *testing.T, jobID int64) Object {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		res := e.req(t, "GET", fmt.Sprintf("/api/jobs/%d", jobID), nil, 200)
		job, _ := res["job"].(Object)
		st, _ := job["status"].(string)
		if st == "done" || st == "failed" {
			return job
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("job %d timed out", jobID)
	return nil
}

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetNRGBA(x, y, color.NRGBA{210, 190, 175, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (e *testEnv) uploadPhoto(t *testing.T, productID int64, filename string) int64 {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(makePNG(t, 120, 160))
	_ = mw.Close()
	req, err := http.NewRequest("POST", fmt.Sprintf("%s/api/products/%d/assets", e.s.URL, productID), &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", "fetch")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 201 {
		t.Fatalf("upload status=%d", res.StatusCode)
	}
	var out Object
	_ = json.NewDecoder(res.Body).Decode(&out)
	photos := out["items"].([]any)
	return int64(photos[0].(Object)["id"].(float64))
}

func TestMigrationUpgradeExistingOutputsApproved(t *testing.T) {
	dir := t.TempDir()
	cfg := core.Config{
		Listen:        "127.0.0.1:0",
		DataDir:       filepath.Join(dir, "data"),
		PromptDir:     filepath.Join(dir, "prompts"),
		TemplateDir:   filepath.Join(dir, "templates"),
		AdminUser:     "admin",
		AdminPassword: "AdminPassword123!",
		SessionSecret: "0123456789abcdef0123456789abcdef",
		AIKey:         "fake-key",
		VisionModel:   "vision",
		TextModel:     "text",
		Workers:       1,
	}
	copyDir(t, filepath.Join("..", "..", "..", "templates"), cfg.TemplateDir)
	_ = os.MkdirAll(cfg.PromptDir, 0700)
	web := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html>")}}
	slots := []byte(`{"A1":{"cat":"white","desc":"白底"}}`)

	// Phase 1: Start base database WITHOUT studio module
	c1, err := core.New(cfg, web, slots)
	if err != nil {
		t.Fatal(err)
	}
	if err := c1.Start(accounts.New(c1), products.New(c1), assets.New(c1), pipeline.New(c1)); err != nil {
		_ = c1.Close()
		t.Fatal(err)
	}
	ts := core.Now()
	_, _ = c1.DB.Exec("INSERT INTO products(id,name,created_by,created_at,updated_at) VALUES(1,'老商品',1,?,?)", ts, ts)
	_, _ = c1.DB.Exec("INSERT INTO listings(id,product_id,shop_id,status,created_by,created_at,updated_at) VALUES(1,1,1,'ready',1,?,?)", ts, ts)
	// Create 导出.zip on disk for listing 1
	if err := os.MkdirAll(c1.ListingDir(1), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c1.ListingDir(1), "导出.zip"), []byte("PK\x03\x04dummy"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = c1.Close()

	// Phase 2: Upgrade database WITH studio module registered
	c2, err := core.New(cfg, web, slots)
	if err != nil {
		t.Fatal(err)
	}
	if err := c2.Start(accounts.New(c2), products.New(c2), assets.New(c2), pipeline.New(c2), copywriting.New(c2), studio.New(c2)); err != nil {
		_ = c2.Close()
		t.Fatal(err)
	}
	s := httptest.NewServer(c2.Handler())
	c2.SetBaseURL(s.URL)
	defer func() {
		s.Close()
		_ = c2.Close()
	}()
	jar, _ := cookiejar.New(nil)
	env := &testEnv{
		c:      c2,
		s:      s,
		client: &http.Client{Jar: jar, Timeout: 15 * time.Second},
	}
	env.login(t, "admin", "AdminPassword123!")

	ren := env.req(t, "GET", "/api/listings/1/render", nil, 200)
	if ren["review_status"] != "approved" {
		t.Fatalf("expected upgraded ready listing to have review_status=approved, got %v", ren)
	}
	if ren["mode"] != "ai" {
		t.Fatalf("expected upgraded listing_render mode=ai, got %v", ren)
	}
	dlRes, err := env.client.Get(s.URL + "/api/listings/1/download")
	if err != nil {
		t.Fatal(err)
	}
	_ = dlRes.Body.Close()
	if dlRes.StatusCode != 200 {
		t.Fatalf("expected upgraded ready listing download to return 200, got %d", dlRes.StatusCode)
	}
}
