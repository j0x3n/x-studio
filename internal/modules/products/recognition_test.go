package products

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"xstudio/internal/core"
)

func TestRecognitionConfirmAndSourceProtection(t *testing.T) {
	f := newCategoryFixture(t)
	p := f.req(t, "POST", "/api/products", core.Object{"name": "人工名称", "info": core.Object{"material": "人工材质"}}, 201)["product"].(map[string]any)
	pid := int64(p["id"].(float64))
	cat := int64(p["category_id"].(float64))
	dir := filepath.Join(f.c.Dir(pid), "原图")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "test.png"))
	if err != nil {
		t.Fatal(err)
	}
	im := image.NewRGBA(image.Rect(0, 0, 4, 4))
	im.Set(0, 0, color.White)
	if err = png.Encode(file, im); err != nil {
		t.Fatal(err)
	}
	file.Close()
	res, err := f.c.DB.Exec(`INSERT INTO assets(product_id,file,orig_name,width,height,created_by,created_at,updated_at) VALUES(?,'原图/test.png','test.png',4,4,1,?,?)`, pid, core.Now(), core.Now())
	if err != nil {
		t.Fatal(err)
	}
	aid, _ := res.LastInsertId()
	if _, err = f.c.DB.Exec("UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"material": "人工材质", "image_reference_ids": []int64{aid}}), pid); err != nil {
		t.Fatal(err)
	}
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		core.WriteJSON(w, 200, core.Object{"json": core.Object{
			"name": "AI建议", "names": []string{"AI建议"}, "image_brief": "可见外观",
			"info": core.Object{
				"material": "猜测材质", "colors": []string{"白色", "浅粉色", "紫色"},
				"color_variants": []colorVariant{{"白色", aid}, {"粉色", aid}, {"紫色", aid}, {"紫色", 0}},
			},
			"photos":               []core.Object{{"asset_id": aid, "role": "overview", "description": "全貌"}},
			"recommended_purposes": []string{"hero"}, "missing": []string{"材质"},
		}})
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL = bridge.URL
	f.c.Cfg.LocalCodexToken = "test"
	f.c.Cfg.AIKey = ""
	path := fmt.Sprintf("/api/products/%d/recognition", pid)
	queued := f.req(t, "POST", path, core.Object{}, 202)
	jobID := int64(queued["job_id"].(float64))
	job, err := core.ScanJob(f.c.DB.QueryRow("SELECT "+core.JobColumns+" FROM jobs WHERE id=?", jobID))
	if err != nil {
		t.Fatal(err)
	}
	if err = New(f.c).recognizeJob(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if _, err = f.c.DB.Exec("UPDATE jobs SET status='done' WHERE id=?", jobID); err != nil {
		t.Fatal(err)
	}
	got := f.req(t, "GET", path, nil, 200)
	rec := got["recognition"].(map[string]any)
	suggestions := rec["suggestions"].(map[string]any)
	suggestedInfo := suggestions["info"].(map[string]any)
	if len(suggestedInfo) != 2 || suggestedInfo["material"] != nil {
		t.Fatalf("guessed facts: %v", suggestions)
	}
	var variants []colorVariant
	if err = json.Unmarshal([]byte(core.JS(suggestedInfo["color_variants"])), &variants); err != nil || !slices.Equal(variants, []colorVariant{{"白色", aid}, {"浅粉色", 0}, {"紫色", 0}}) {
		t.Fatalf("unexpected partial color suggestions: %v (%v)", variants, err)
	}
	if missing := suggestions["missing"].([]any); !slices.Contains(missing, any(recognitionColorReviewNote)) || !slices.Contains(missing, any("材质")) {
		t.Fatalf("missing review status: %v", missing)
	}
	var name string
	var info string
	_ = f.c.DB.QueryRow("SELECT name,info FROM products WHERE id=?", pid).Scan(&name, &info)
	if name != "人工名称" || core.JSONObj(info)["material"] != "人工材质" || core.JSONObj(info)["colors"] != nil {
		t.Fatalf("recognition changed product: %s %s", name, info)
	}
	rid := int64(rec["id"].(float64))
	rev := got["revision"].(string)
	confirm := core.Object{"recognition_id": rid, "revision": "stale", "name": "确认名称", "category_id": cat, "info": core.Object{"image_brief": "人工说明"}}
	f.req(t, "POST", path+"/confirm", confirm, 409)
	confirm["revision"] = rev
	f.req(t, "POST", path+"/confirm", confirm, 200)
	_ = f.c.DB.QueryRow("SELECT name,info FROM products WHERE id=?", pid).Scan(&name, &info)
	if name != "确认名称" || core.JSONObj(info)["material"] != "人工材质" {
		t.Fatalf("merge failed %s %s", name, info)
	}
	var count int
	_ = f.c.DB.QueryRow("SELECT count(*) FROM audit_log WHERE action='product.recognition.confirm' AND target_id=?", pid).Scan(&count)
	if count != 1 {
		t.Fatal("missing audit", count)
	}
	// Removing the explicitly selected reference invalidates the old recognition.
	if _, err = f.c.DB.Exec("UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"material": "人工材质", "image_brief": "人工说明"}), pid); err != nil {
		t.Fatal(err)
	}
	got = f.req(t, "GET", path, nil, 200)
	confirm["revision"] = got["revision"]
	f.req(t, "POST", path+"/confirm", confirm, 409)
	if _, err = f.c.DB.Exec("UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"material": "人工材质", "image_brief": "人工说明", "image_reference_ids": []int64{aid}}), pid); err != nil {
		t.Fatal(err)
	}
	got = f.req(t, "GET", path, nil, 200)
	confirm["revision"] = got["revision"]
	if err = os.Remove(filepath.Join(dir, "test.png")); err != nil {
		t.Fatal(err)
	}
	f.req(t, "POST", path+"/confirm", confirm, 409)
	f.req(t, "POST", path, core.Object{"asset_ids": []int64{aid}}, 400)
}
func TestRecognitionRejectsOtherProductsAndRevokedPermission(t *testing.T) {
	f := newCategoryFixture(t)
	one := f.req(t, "POST", "/api/products", core.Object{"name": "一"}, 201)["product"].(map[string]any)
	two := f.req(t, "POST", "/api/products", core.Object{"name": "二"}, 201)["product"].(map[string]any)
	pid := int64(one["id"].(float64))
	other := int64(two["id"].(float64))
	now := core.Now()
	res, err := f.c.DB.Exec("INSERT INTO assets(product_id,file,orig_name,width,height,created_by,created_at,updated_at) VALUES(?,'other.png','other.png',1,1,1,?,?)", other, now, now)
	if err != nil {
		t.Fatal(err)
	}
	aid, _ := res.LastInsertId()
	path := fmt.Sprintf("/api/products/%d/recognition", pid)
	f.req(t, "POST", path, core.Object{"asset_ids": []int64{aid}}, 400)
	dir := f.c.Dir(pid)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "source.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(file, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	file.Close()
	res, err = f.c.DB.Exec("INSERT INTO assets(product_id,file,orig_name,width,height,created_by,created_at,updated_at) VALUES(?,'source.png','source.png',1,1,1,?,?)", pid, now, now)
	if err != nil {
		t.Fatal(err)
	}
	aid, _ = res.LastInsertId()
	queued := f.req(t, "POST", path, core.Object{"asset_ids": []int64{aid}}, 202)
	jobID := int64(queued["job_id"].(float64))
	same := f.req(t, "POST", path, core.Object{"asset_ids": []int64{aid}}, 202)
	if same["job_id"] != queued["job_id"] {
		t.Fatal("same input not reused")
	}
	if err = os.WriteFile(filepath.Join(dir, "source.png"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	f.req(t, "POST", path, core.Object{"asset_ids": []int64{aid}}, 400)
	job, err := core.ScanJob(f.c.DB.QueryRow("SELECT "+core.JobColumns+" FROM jobs WHERE id=?", jobID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.c.DB.Exec("UPDATE users SET disabled=1 WHERE id=?", job.UserID); err != nil {
		t.Fatal(err)
	}
	if err = New(f.c).recognizeJob(context.Background(), job); err == nil {
		t.Fatal("revoked account was accepted")
	}
}
func TestRecognitionConfirmAuditFailureRollsBack(t *testing.T) {
	f := newCategoryFixture(t)
	product := f.req(t, "POST", "/api/products", core.Object{"name": "原名", "info": core.Object{"material": "已确认"}}, 201)["product"].(map[string]any)
	pid := int64(product["id"].(float64))
	path := fmt.Sprintf("/api/products/%d/recognition", pid)
	got := f.req(t, "GET", path, nil, 200)
	if _, err := f.c.DB.Exec(`CREATE TRIGGER reject_recognition_audit BEFORE INSERT ON audit_log WHEN NEW.action='product.recognition.confirm' BEGIN SELECT RAISE(ABORT,'audit failed'); END`); err != nil {
		t.Fatal(err)
	}
	f.req(t, "POST", path+"/confirm", core.Object{"revision": got["revision"], "name": "新名", "category_id": product["category_id"], "info": core.Object{"material": "更改"}}, 500)
	var name, info string
	if err := f.c.DB.QueryRow("SELECT name,info FROM products WHERE id=?", pid).Scan(&name, &info); err != nil {
		t.Fatal(err)
	}
	if name != "原名" || core.JSONObj(info)["material"] != "已确认" {
		t.Fatalf("audit failure did not roll back: %s %s", name, info)
	}
}

func TestGeneralCategoryAcceptsColorsArray(t *testing.T) {
	f := newCategoryFixture(t)
	p := f.req(t, "POST", "/api/products", core.Object{"name": "收纳盒", "info": core.Object{"colors": []string{"白色", "蓝色"}}}, 201)["product"].(map[string]any)
	info := p["info"].(map[string]any)
	if len(info["colors"].([]any)) != 2 {
		t.Fatal(info)
	}
	for _, key := range []string{"general", "apparel", "home", "electronics", "accessories"} {
		c, err := f.c.CategoryByKey(key)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, attr := range c.Attrs {
			if attr.Key == "colors" {
				found = attr.Type == "multi" && attr.Free
			}
		}
		if !found {
			t.Fatalf("invalid colors schema: %s", key)
		}
	}
}
