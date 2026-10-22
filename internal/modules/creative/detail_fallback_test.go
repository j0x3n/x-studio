package creative

import (
	"testing"
	"xstudio/internal/core"
)

func TestSparsePhotosSupportRedrawAndInferredDetail(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.exec(t, "UPDATE assets SET code='',view_code='' WHERE product_id=?", f.productID)
	p, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	delete(p.Info, "size") // 本例不提供尺寸资料，尺寸证据位置仍然不能推测。
	tpl := testTemplate("redraw")
	tpl.PhotoCodes = []string{"B2", "B5"}
	photos, err := f.a.selectedPhotos(p, tpl)
	if err != nil || len(photos) != 1 {
		t.Fatal("unassigned source must work", photos, err)
	}
	items := []Item{}
	for _, slot := range []string{"main3", "d3", "main4", "d2", "d7"} {
		tpl.Slot, tpl.ProductMode = slot, "pixel_lock"
		items = append(items, Item{Slot: slot, ProductMode: "pixel_lock", TemplateSnapshot: tpl})
	}
	if err = f.a.adaptDetailItems(p, items); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		inferred := item.Slot == "main3" || item.Slot == "d3"
		if item.TemplateSnapshot.Inferred != inferred || (inferred && (item.ProductMode != "redraw" || len(item.TemplateSnapshot.Texts) != 0)) {
			t.Fatal(item)
		}
	}
	// AI 补图不能满足实拍证据的要求。
	f.exec(t, "INSERT INTO assets(product_id,file,orig_name,width,height,code,ai_generated,source,created_by,created_at) VALUES(?,?,?,160,120,'B5_AI',1,'ai_generated',1,?)", f.productID, "原图/ai.png", "AI", core.Now())
	tpl.ProductMode, tpl.PhotoCodes = "pixel_lock", []string{"B5"}
	if _, err = f.a.selectedPhotos(p, tpl); err == nil {
		t.Fatal("AI supplement passed as real evidence")
	}
	// 新实拍到位后，细节恢复实拍流程。
	f.exec(t, "UPDATE assets SET code='B2' WHERE product_id=? AND source='original'", f.productID)
	tpl.Slot, tpl.ProductMode, tpl.PhotoCodes = "main3", "photo", []string{"B2"}
	items = []Item{{Slot: "main3", ProductMode: "photo", TemplateSnapshot: tpl}}
	if err = f.a.adaptDetailItems(p, items); err != nil || items[0].TemplateSnapshot.Inferred || items[0].ProductMode != "photo" {
		t.Fatal(items, err)
	}
}

func TestSizeFallbackUsesProvidedSpecsWithoutRuler(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	p, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	items := []Item{}
	for _, slot := range []string{"main4", "d5", "d2", "d7"} {
		tpl := testTemplate("pixel_lock")
		tpl.Slot, tpl.PhotoCodes = slot, []string{"C1"}
		items = append(items, Item{Slot: slot, ProductMode: "pixel_lock", TemplateSnapshot: tpl})
	}
	if err = f.a.adaptDetailItems(p, items); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		isSize := item.Slot == "main4" || item.Slot == "d5"
		if item.TemplateSnapshot.Inferred != isSize {
			t.Fatal(item)
		}
		if !isSize {
			continue
		}
		if item.ProductMode != "redraw" || len(item.Texts) != 1 || item.Texts[0].Text != "尺寸：8mm" || !item.Texts[0].Critical {
			t.Fatal(item)
		}
		if _, err = f.a.selectedPhotos(p, item.TemplateSnapshot); err != nil {
			t.Fatal(err)
		}
	}
	params := Params{Sizes: []Size{{Label: "8–9 mm", MM: 8.5}}}
	if label := knownSizeLabel(p, params); label != "8–9 mm" {
		t.Fatal("size range was replaced with an estimated value", label)
	}
	p.Info["size"] = "30cm"
	if label := knownSizeLabel(p, Params{}); label != "30cm" {
		t.Fatal("existing unit was changed", label)
	}
	p.Info["size"] = "待定"
	if label := knownSizeLabel(p, Params{}); label != "" {
		t.Fatal("unknown size treated as a known spec", label)
	}
}

func TestExplicitReferencesExcludeOtherVariants(t *testing.T) {
	f := newFixture(t)
	source := f.source(t)
	p, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	p.Info["image_reference_ids"] = []int64{source}
	tpl := testTemplate("redraw")
	tpl.PhotoCodes = []string{"B2"}
	photos, err := f.a.selectedPhotos(p, tpl)
	if err != nil || len(photos) != 1 || photos[0].ID != source {
		t.Fatal(photos, err)
	}
	p.Info["image_reference_ids"] = []int64{source + 1000}
	if _, err = f.a.selectedPhotos(p, tpl); err == nil {
		t.Fatal("invalid explicit reference silently fell back")
	}
}
