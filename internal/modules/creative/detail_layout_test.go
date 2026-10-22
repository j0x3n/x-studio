package creative

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func requireDetailChrome(t *testing.T, f *fixture) {
	t.Helper()
	path := detailChromePath(os.Getenv("CHROME_PATH"))
	if path == "" {
		t.Skip("未安装 Chromium，跳过本地 HTML 渲染")
	}
	f.c.Cfg.ChromePath = path
}

func TestDetailLayoutPhotoLocalRetextAndExport(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	f.source(t)
	edits := captureSceneEdits(t, f)
	tpl := testTemplate("redraw")
	layout := detailLayouts["cream"]
	layout.TextsFrozen = true
	tpl.DetailLayout = &layout
	tpl.Source = "file"
	set, _ := f.makeSet(t, tpl, 1)
	fullName := "三色单珠耳钉 · 粉紫、香槟与白色"
	texts := []ExpectedText{{Key: "name", Text: fullName}, {Key: "params", Text: "尺寸 12.345 mm\n金属成色未提供", Critical: true}}
	f.exec(t, "UPDATE creative_items SET texts=? WHERE set_id=?", core.JS(texts), set.ID)
	if err := f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, _ := f.a.currentItems(context.Background(), set.ID)
	old := items[0]
	if old.OutputAssetID == 0 || old.Hard.Layout == nil || !old.Hard.Layout.Pass || len(old.Hard.Text) != 2 || !old.Hard.Text[1].Pass {
		t.Fatal("layout failed", old.Error, old.Hard)
	}
	requests := edits()
	if len(requests) != 1 || strings.Contains(requests[0].prompt, fullName) || strings.Contains(requests[0].prompt, "12.345 mm") || !strings.Contains(requests[0].prompt, "photograph ONLY") {
		t.Fatal("typography leaked into image request", requests)
	}
	base, err := f.a.outputImage(old)
	if err != nil {
		t.Fatal(err)
	}
	composed, err := f.a.composedImage(old)
	if err != nil || composed.Rect.Dy() <= base.Rect.Dy() {
		t.Fatal("layout did not preserve full image and add text", err)
	}
	if _, w, h, err := f.a.exportImage(old, ExportSize{W: 750}); err != nil || w != 750 || h <= 750 {
		t.Fatal(w, h, err)
	}
	object, err := f.a.setObject(context.Background(), set.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	entry := object["items"].([]core.Object)[0]
	if !strings.Contains(stringValue(entry["output_url"]), "/files/listings/") || !strings.Contains(stringValue(entry["image_url"]), "/files/products/") {
		t.Fatal(entry)
	}
	images, textCalls, reviews := f.fake.images.Load(), f.fake.texts.Load(), f.fake.reviews.Load()
	f.exec(t, "UPDATE creative_sets SET images_used=images_allowance WHERE id=?", set.ID)
	used := f.scalar(t, "SELECT images_used FROM creative_sets WHERE id=?", set.ID)
	replacement := "耳钉 <script>window.BAD=1</script> & 12.345 mm"
	job := f.request(t, "POST", itemPath(old.ID, "retext"), core.Object{"key": "name", "text": replacement}, 202)
	if err = f.runJob(t, int64(number(job["job_id"]))); err != nil {
		t.Fatal(err)
	}
	items, _ = f.a.currentItems(context.Background(), set.ID)
	item := items[0]
	if item.ID == old.ID || item.Texts[0].Text != replacement || !item.Hard.Layout.Pass || item.Route != "manual" || f.scalar(t, "SELECT stale FROM assets WHERE id=?", old.OutputAssetID) != 1 {
		t.Fatal("local retext did not create reviewable version", item)
	}
	newBase, err := f.a.outputImage(item)
	if err != nil || !bytes.Equal(newBase.Pix, base.Pix) {
		t.Fatal("local retext changed source image", err)
	}
	if images != f.fake.images.Load() || textCalls != f.fake.texts.Load() || reviews != f.fake.reviews.Load() || used != f.scalar(t, "SELECT images_used FROM creative_sets WHERE id=?", set.ID) {
		t.Fatal("HTML retext used AI or allowance")
	}
	// 排版失败要保持当前版本和旧成品有效。
	f.c.Cfg.ChromePath = filepath.Join(t.TempDir(), "missing-chrome.exe")
	job = f.request(t, "POST", itemPath(item.ID, "retext"), core.Object{"key": "name", "text": "不应覆盖原成品"}, 202)
	if err = f.runJob(t, int64(number(job["job_id"]))); err == nil {
		t.Fatal("missing renderer unexpectedly succeeded")
	}
	current, _ := f.a.currentItems(context.Background(), set.ID)
	if current[0].ID != item.ID || f.scalar(t, "SELECT stale FROM assets WHERE id=?", item.OutputAssetID) != 0 {
		t.Fatal("failed retext invalidated original")
	}
}

func TestDetailLayoutPlanSnapshotAndTextOnlyAvoidAI(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE products SET plan_overrides=? WHERE id=?", `{"detail_layout":"blush"}`, f.productID)
	tpl := testTemplate("none")
	tpl.Slot = "d8"
	tpl.Texts = []TextSpec{{Key: "care", From: "literal:" + strings.Repeat("避免化学品接触，佩戴后用软布轻拭。\n", 8), Max: 6}}
	items := []Item{{ListingID: f.listingID, Slot: tpl.Slot, Seq: 1, ProductMode: "none", TemplateSnapshot: tpl}}
	if err = f.a.prepareDetailLayouts(context.Background(), product, items, Params{}); err != nil {
		t.Fatal(err)
	}
	if items[0].TemplateSnapshot.DetailLayout.Key != "blush" || len([]rune(items[0].Texts[0].Text)) < 100 {
		t.Fatal("plan or full text was not used", items[0])
	}
	set, _ := f.makeSet(t, items[0].TemplateSnapshot, 1)
	f.exec(t, "UPDATE creative_items SET texts=? WHERE set_id=?", core.JS(items[0].Texts), set.ID)
	f.exec(t, "UPDATE products SET plan_overrides=? WHERE id=?", `{"detail_layout":"navy"}`, f.productID)
	if err = f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	current, _ := f.a.currentItems(context.Background(), set.ID)
	item := current[0]
	if item.Hard.Layout == nil || item.Hard.Layout.Key != "blush" || !item.Hard.Layout.Pass || f.fake.images.Load() != 0 || f.fake.texts.Load() != 0 || f.fake.reviews.Load() != 0 || f.scalar(t, "SELECT images_used FROM creative_sets WHERE id=?", set.ID) != 0 {
		t.Fatal("text-only layout used AI or changed snapshot", item.Error, item.Hard)
	}
	if _, _, _, err = f.a.exportImage(item, ExportSize{W: 750}); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(f.c.ListingDir(item.ListingID))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err = root.WriteFile(item.Hard.Layout.File, []byte("corrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.a.exportImage(item, ExportSize{W: 750}); err == nil {
		t.Fatal("changed composed file escaped export")
	}
}

func TestDetailLayoutFiveStylesAndLongText(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	for key, layout := range detailLayouts {
		t.Run(key, func(t *testing.T) {
			tpl := testTemplate("none")
			tpl.DetailLayout = &layout
			item := Item{ID: 1, ListingID: f.listingID, Slot: "d8", ProductMode: "none", TemplateSnapshot: tpl, Texts: []ExpectedText{{Key: "care_title", Text: "保养与佩戴"}, {Key: "care", Text: strings.Repeat("使用后以柔软干布轻拭，避免与香水直接接触。\n", 12)}, {Key: "params", Text: "0.8 cm / 8 mm / <>&\"", Critical: true}}}
			base := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
			check, texts, err := f.a.composeDetail(context.Background(), item, base)
			if err != nil || check == nil || !check.Pass || len(texts) != 3 || !texts[2].Pass {
				t.Fatal(check, texts, err)
			}
			if dir := os.Getenv("XS_LAYOUT_QA_DIR"); dir != "" {
				data, err := os.ReadFile(filepath.Join(f.c.ListingDir(item.ListingID), filepath.FromSlash(check.File)))
				if err != nil {
					t.Fatal(err)
				}
				if err = os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s.png", key)), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDetailLayoutHeroStyles(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	for _, style := range []string{"vertical", "album", "window"} {
		t.Run(style, func(t *testing.T) {
			tpl := testTemplate("redraw")
			layout := detailLayouts["cream"]
			tpl.DetailLayout = &layout
			tpl.HeroStyle = style
			item := Item{ID: 2, ListingID: f.listingID, Slot: "d1", ProductMode: "redraw", TemplateSnapshot: tpl, Texts: []ExpectedText{{Key: "name", Text: "三色单珠耳钉 · 粉紫、香槟与白色"}, {Key: "one_liner", Text: "每只一颗珠，一对两只独立耳钉；珠种、金属成色与尺寸尚未提供。"}}}
			base := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
			check, checks, err := f.a.composeDetail(context.Background(), item, base)
			if err != nil || check == nil || !check.Pass || len(checks) != 2 {
				t.Fatal(check, err)
			}
			if dir := os.Getenv("XS_LAYOUT_QA_DIR"); dir != "" {
				data, err := os.ReadFile(filepath.Join(f.c.ListingDir(item.ListingID), filepath.FromSlash(check.File)))
				if err != nil {
					t.Fatal(err)
				}
				if err = os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, "hero-"+style+".png"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDetailLayoutProductPlanAndShopPrecedence(t *testing.T) {
	f := newFixture(t)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO template_prefs(shop_id,default_detail,disabled,updated_at) VALUES(1,'cream','[]',?)", core.Now())
	f.exec(t, "UPDATE listing_render SET detail_template='navy' WHERE listing_id=?", f.listingID)
	created := f.request(t, "POST", "/api/creative/plans", core.Object{"name": "排版方案", "detail_layout": "oriental"}, 201)
	planID := int64(number(created["plan"].(map[string]any)["id"]))
	for _, tc := range []struct {
		name      string
		plan      any
		overrides string
		want      string
	}{
		{"shop", nil, `{}`, "cream"},
		{"plan", planID, `{}`, "oriental"},
		{"product", planID, `{"detail_layout":"blush"}`, "blush"},
		{"explicit-shop", planID, `{"detail_layout":""}`, "cream"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.exec(t, "UPDATE products SET plan_id=?,plan_overrides=? WHERE id=?", tc.plan, tc.overrides, f.productID)
			tpl := testTemplate("none")
			tpl.Texts = []TextSpec{{Key: "about", From: "literal:真实文案"}}
			items := []Item{{ListingID: f.listingID, Slot: "d9", ProductMode: "none", TemplateSnapshot: tpl}}
			if err := f.a.prepareDetailLayouts(context.Background(), product, items, Params{}); err != nil {
				t.Fatal(err)
			}
			if items[0].TemplateSnapshot.DetailLayout.Key != tc.want {
				t.Fatal(items[0].TemplateSnapshot.DetailLayout)
			}
		})
	}
}
