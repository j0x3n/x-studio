package creative

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"xstudio/internal/core"
)

func heroTestItems(t *testing.T, f *fixture) (core.Product, []Item, Params) {
	t.Helper()
	id := f.source(t)
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"style": "耳钉", "colors": []string{"粉", "香槟", "白"}, "image_brief": "三色分别选购，每只一颗珠", "image_reference_ids": []int64{id}}), f.productID)
	p, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	tpl := testTemplate("redraw")
	tpl.Key, tpl.Slot, tpl.Kind, tpl.GenSize, tpl.Source = "main_hero_stone", "main1", "main", "1024x1536", "file"
	tpl.Export = []ExportSize{{Name: "1x1", W: 1440, H: 1440}, {Name: "3x4", W: 1440, H: 1920}}
	items := []Item{{Slot: "main1", TemplateKey: tpl.Key, TemplateSnapshot: tpl, ProductMode: "redraw", Variant: "A"}, {Slot: "main1", TemplateKey: tpl.Key, TemplateSnapshot: tpl, ProductMode: "redraw", Variant: "B"}}
	preparePhotography(p, items)
	params := Params{}
	if err := f.a.prepareHeroDesign(p, items, &params); err != nil {
		t.Fatal(err)
	}
	return p, items, params
}

func TestHeroDesignFreezesPrimaryColorAndReferences(t *testing.T) {
	f := newFixture(t)
	p, items, params := heroTestItems(t, f)
	for _, item := range items {
		if params.HeroColor != "白" || item.TemplateSnapshot.HeroDesign.PrimaryColor != "白" || len(item.Texts) != 1 || item.Texts[0].Text != "三色可选" || !item.Texts[0].Critical {
			t.Fatal(params, item)
		}
		design := item.TemplateSnapshot.HeroDesign
		if design.Version != 3 || design.Concept != heroScene || design.Display != "all" || !slices.Equal(design.VisibleColors, design.Colors) || heroOverridesScene(item) {
			t.Fatal("default hero no longer follows its scene and visible colors", design)
		}
	}
	frozen := core.JS(items[0].TemplateSnapshot.HeroDesign)
	p.Info["colors"], p.Info["image_brief"] = []string{"黑"}, "新的款式说明"
	if core.JS(items[0].TemplateSnapshot.HeroDesign) != frozen {
		t.Fatal("queued design changed")
	}
	photos, err := f.a.selectedItemPhotos(p, items[0])
	if err != nil || len(photos) != 1 {
		t.Fatal(photos, err)
	}
	photoID := photos[0].ID
	f.exec(t, "UPDATE assets SET crop='[0,0,0.5,1]' WHERE id=?", photoID)
	if _, err := f.a.selectedItemPhotos(p, items[0]); err == nil || !strings.Contains(err.Error(), "画面已变化") {
		t.Fatal("changed source was accepted", err)
	}
	f.exec(t, "UPDATE assets SET crop='null',stale=1 WHERE id=?", photoID)
	if _, err := f.a.selectedItemPhotos(p, items[0]); err == nil {
		t.Fatal("stale source was accepted")
	}
	if f.fake.images.Load() != 0 {
		t.Fatal("validation used AI")
	}
}

func TestHeroDesignPrimaryValidationAndSingleColor(t *testing.T) {
	f := newFixture(t)
	p, items, _ := heroTestItems(t, f)
	params := Params{HeroColor: "不存在"}
	if err := f.a.prepareHeroDesign(p, items, &params); err == nil {
		t.Fatal("accepted unknown color")
	}
	p.Info["colors"] = []string{"香槟"}
	items[0].Texts = nil
	params = Params{}
	if err := f.a.prepareHeroDesign(p, items[:1], &params); err != nil {
		t.Fatal(err)
	}
	if composedHero(items[0]) || params.HeroColor != "香槟" || len(items[0].Texts) != 0 || !slices.Equal(items[0].TemplateSnapshot.HeroDesign.VisibleColors, []string{"香槟"}) {
		t.Fatal(items[0], params)
	}
	// 普通 SKU 的最终景别也不能反过来要求展示所有颜色。
	sku := []Item{{Slot: "sku", ProductMode: "redraw", TemplateSnapshot: testTemplate("redraw")}}
	preparePhotography(p, sku)
	if !strings.Contains(shotPrompt(sku[0]), "single color") || strings.Contains(shotPrompt(sku[0]), "Preserve every pair and color") {
		t.Fatal(shotPrompt(sku[0]))
	}
	// 非耳饰款式（如手链）也能冻结多色首图设计，不再被写死成耳钉一对。
	p.Info["style"] = "手链"
	p.Info["colors"] = []string{"白", "紫"}
	bracelet := []Item{{Slot: "main1", TemplateKey: "main_hero_stone", TemplateSnapshot: items[0].TemplateSnapshot, ProductMode: "redraw", Variant: "A"}}
	params = Params{}
	if err := f.a.prepareHeroDesign(p, bracelet, &params); err != nil {
		t.Fatal(err)
	}
	if !composedHero(bracelet[0]) || params.HeroColor != "白" || len(bracelet[0].Texts) != 1 || bracelet[0].Texts[0].Text != "两色可选" || !strings.Contains(shotPrompt(bracelet[0]), "ONE single bracelet or bangle") || strings.Contains(shotPrompt(bracelet[0]), "PAIR of earrings") {
		t.Fatal(bracelet[0], shotPrompt(bracelet[0]))
	}
}

func TestHeroLocalCaptionExportAndRetext(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	_, planned, params := heroTestItems(t, f)
	set, _ := f.makeSet(t, planned[0].TemplateSnapshot, 1)
	f.exec(t, "UPDATE creative_items SET texts=? WHERE set_id=?", core.JS(planned[0].Texts), set.ID)
	f.exec(t, "UPDATE creative_sets SET params=? WHERE id=?", core.JS(params), set.ID)
	f.exec(t, "UPDATE creative_sets SET parts='[\"main\"]' WHERE id=?", set.ID)
	edits := captureSceneEdits(t, f)
	if err := f.run(t, "creative.main", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, _ := f.a.currentItems(context.Background(), set.ID)
	item := items[0]
	if item.OutputAssetID == 0 || item.Hard.Layout == nil || !item.Hard.Layout.Pass || !hardPass(item.Hard) {
		t.Fatal(item.Error, item.Hard)
	}
	requests := edits()
	if len(requests) != 1 || strings.Contains(requests[0].prompt, "三色可选") || !strings.Contains(requests[0].prompt, "photograph ONLY") {
		t.Fatal("caption was sent to image generator", requests)
	}
	for _, check := range item.Hard.Text {
		if !check.Pass || check.Expect != check.Found || !check.Critical {
			t.Fatal("local caption not checked", check)
		}
		box := check.Box
		if box[1] < 1.0/6 || box[1]+box[3] > 5.0/6 {
			t.Fatal("caption outside common square crop", box)
		}
	}
	for _, size := range item.TemplateSnapshot.Export {
		im, w, h, err := f.a.exportImage(item, size)
		if err != nil || w != size.W || h != size.H {
			t.Fatal(w, h, err)
		}
		if im.Rect.Dx() != w || im.Rect.Dy() != h {
			t.Fatal(im.Rect)
		}
	}
	base, err := f.a.outputImage(item)
	if err != nil {
		t.Fatal(err)
	}
	images, texts, reviews := f.fake.images.Load(), f.fake.texts.Load(), f.fake.reviews.Load()
	job := f.request(t, "POST", itemPath(item.ID, "retext"), core.Object{"key": "hero_colors", "text": "三种颜色可选"}, 202)
	if err := f.runJob(t, int64(number(job["job_id"]))); err != nil {
		t.Fatal(err)
	}
	items, _ = f.a.currentItems(context.Background(), set.ID)
	next := items[0]
	newBase, err := f.a.outputImage(next)
	if err != nil || !bytes.Equal(base.Pix, newBase.Pix) || images != f.fake.images.Load() || texts != f.fake.texts.Load() || reviews != f.fake.reviews.Load() {
		t.Fatal("local caption edit called AI or changed photo", err)
	}
	if err := os.WriteFile(filepath.Join(f.c.ListingDir(next.ListingID), next.Hard.Layout.File), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.a.exportImage(next, ExportSize{W: 1440, H: 1440}); err == nil {
		t.Fatal("export accepted changed caption file")
	}
	f.fake.mu.Lock()
	input := strings.Join(f.fake.reviewInputs, "\n")
	f.fake.mu.Unlock()
	if !strings.Contains(input, "hero_design") || !strings.Contains(input, fmt.Sprintf("\"primary_color\":\"%s\"", params.HeroColor)) {
		t.Fatal("review missing primary design")
	}
}
