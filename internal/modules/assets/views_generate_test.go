package assets_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

func TestViewsGenerateFromOneUnassignedPhoto(t *testing.T) {
	f, _ := viewsAIFixture(t)
	if err := os.WriteFile(filepath.Join(f.c.Cfg.PromptDir, "商品-补视角.md"), []byte("Product {info}. Target {brief}. View {view}. Note {note}."), 0600); err != nil {
		t.Fatal(err)
	}
	pid := f.product(t, "单图补视角")
	source := f.upload(t, pid, imageBytes(t, 48, 32))
	f.req(t, "PATCH", fmt.Sprintf("/api/products/%d", pid), obj{"info": obj{"image_reference_ids": []int64{source}, "image_brief": "只做最右侧白色这一对"}}, 200)
	path := fmt.Sprintf("/api/products/%d/views", pid)
	out := f.req(t, "GET", path, nil, 200)
	if out["ready"] != true {
		t.Fatal("one unassigned photo must be ready", out)
	}
	j := viewJob(t, f, pid, "generate", obj{"codes": []string{"A2", "G1"}, "note": "背面为直针", "size": "1024x1024"})
	if len(j.Result["items"].([]any)) != 2 {
		t.Fatal(j)
	}
	out = f.req(t, "GET", path, nil, 200)
	if len(out["generated"].([]any)) != 2 || len(out["unassigned"].([]any)) != 1 {
		t.Fatal(out)
	}
	p, err := core.ScanPhoto(f.c.DB.QueryRow("SELECT "+core.PhotoColumns+" FROM assets WHERE id=?", source))
	if err != nil || p.Code != "" || p.Source != "original" || p.ParentID != nil {
		t.Fatal("original changed", p, err)
	}
	var candidate int64
	if err = f.c.DB.QueryRow("SELECT id FROM assets WHERE product_id=? AND code='A2_AI'", pid).Scan(&candidate); err != nil {
		t.Fatal(err)
	}
	p, err = core.ScanPhoto(f.c.DB.QueryRow("SELECT "+core.PhotoColumns+" FROM assets WHERE id=?", candidate))
	if err != nil || !media.AIMade(p) || p.ViewCode != "A2_AI" || p.ParentID == nil || *p.ParentID != source || p.Op["brief"] != "只做最右侧白色这一对" {
		t.Fatal(p, err)
	}
	// 再补同一视角保留历史；换回旧版也始终带 AI 标记。
	viewJob(t, f, pid, "generate", obj{"codes": []string{"A2"}})
	out = f.req(t, "GET", path, nil, 200)
	if len(out["generated"].([]any)) != 3 {
		t.Fatal(out)
	}
	f.req(t, "POST", fmt.Sprintf("/api/assets/%d/make-current", candidate), obj{}, 200)
	f.req(t, "PATCH", fmt.Sprintf("/api/assets/%d", candidate), obj{"code": "B2"}, 400)
	f.req(t, "POST", path+"/generate", obj{"codes": []string{"C1"}}, 400)
	f.req(t, "POST", path+"/generate", obj{"codes": []string{"A2"}, "size": "800x800"}, 400)
	f.assertAudit(t, "assets.views_generate", "assets.views.generate")
}

func TestViewsGenerateRejectsOtherProductReference(t *testing.T) {
	f := newFixture(t, nil)
	configureViews(t, f)
	pid, other := f.product(t, "目标"), f.product(t, "其他商品")
	source := f.upload(t, other, imageBytes(t, 48, 32))
	f.req(t, "PATCH", fmt.Sprintf("/api/products/%d", pid), obj{"info": obj{"image_reference_ids": []int64{source}}}, 200)
	f.req(t, "POST", fmt.Sprintf("/api/products/%d/views/generate", pid), obj{"codes": []string{"A2"}}, 400)
}
