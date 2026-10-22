package creative

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func variantFixture(t *testing.T) (*fixture, Template, int64) {
	t.Helper()
	f := newFixture(t)
	f.source(t)
	im := image.NewNRGBA(image.Rect(0, 0, 160, 120))
	draw.Draw(im, im.Rect, image.NewUniform(color.NRGBA{240, 210, 170, 255}), image.Point{}, draw.Src)
	if err := writePNG(f.c.Dir(f.productID), "原图/second.png", im); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO assets(product_id,file,orig_name,width,height,code,source,created_by,created_at) VALUES(?,'原图/second.png','second',160,120,'A3_香槟','original',1,?)", f.productID, core.Now())
	id := f.scalar(t, "SELECT max(id) FROM assets")
	meta := core.Object{"sku": []any{core.Object{"name": "白色", "photo_code": "A1"}, core.Object{"name": "香槟色", "photo_code": "A3_香槟"}}}
	f.exec(t, "UPDATE listings SET meta=? WHERE id=?", core.JS(meta), f.listingID)
	tpl := testTemplate("none")
	tpl.Key, tpl.Slot, tpl.Source = "detail_variants", "d6", "file"
	if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
		t.Fatal(err)
	}
	return f, tpl, id
}

func TestVariantComparisonFreezesOriginalsAndRendersWithoutAI(t *testing.T) {
	f, tpl, second := variantFixture(t)
	requireDetailChrome(t, f)
	trial := f.request(t, "POST", "/api/creative/templates/"+tpl.Key+"/trial", core.Object{"listing_id": f.listingID}, 202)
	id := int64(number(trial["item"].(map[string]any)["id"]))
	// 排队后商品的规格名称和绑定变化，不应改变此张已经锁定的对照。
	f.exec(t, "UPDATE listings SET meta='{}' WHERE id=?", f.listingID)
	if err := f.runJob(t, int64(number(trial["job_id"]))); err != nil {
		t.Fatal(err)
	}
	item, err := f.a.item(context.Background(), id)
	if err != nil || item.OutputAssetID == 0 || item.Hard.Layout == nil || !item.Hard.Layout.Pass || item.Route != "manual" {
		t.Fatal(item, err)
	}
	if len(item.SourceAssetIDs) != 2 || item.SourceAssetIDs[1] != second || len(item.Texts) != 4 || item.Texts[3].Text != "香槟色" {
		t.Fatal("snapshot changed", item)
	}
	if f.fake.images.Load() != 0 || f.fake.reviews.Load() != 0 || f.fake.texts.Load() != 0 {
		t.Fatal("local comparison called AI")
	}
	if _, w, h, err := f.a.exportImage(item, ExportSize{W: 750}); err != nil || w != 750 || h < 400 {
		t.Fatal(w, h, err)
	}
	// 改字仍复用同一组图，不重新生成。
	ret := f.request(t, "POST", itemPath(id, "retext"), core.Object{"key": "variant_2", "text": "香槟金色"}, 202)
	if err = f.runJob(t, int64(number(ret["job_id"]))); err != nil {
		t.Fatal(err)
	}
	if f.fake.images.Load() != 0 || f.fake.reviews.Load() != 0 || f.fake.texts.Load() != 0 {
		t.Fatal("comparison retext called AI")
	}
	item.TemplateSnapshot.DetailLayout.Variants[1].AssetID++
	if _, err = f.a.composedImage(item); err == nil {
		t.Fatal("tampered source snapshot exported")
	}
}

func TestVariantComparisonRejectsMissingChangedOrAIPhotos(t *testing.T) {
	f, tpl, second := variantFixture(t)
	p, _ := f.a.PipelineProduct(f.listingID)
	items := []Item{{ListingID: f.listingID, Slot: "d6", TemplateKey: tpl.Key, TemplateSnapshot: tpl, ProductMode: "none", Seq: 1}}
	if err := f.a.prepareDetailLayouts(context.Background(), p, items, Params{}); err != nil {
		t.Fatal(err)
	}
	item := items[0]
	if _, err := f.a.variantPanels(item); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE assets SET crop='[0,0,0.5,1]' WHERE id=?", second)
	if _, err := f.a.variantPanels(item); err == nil || !strings.Contains(err.Error(), "已变化") {
		t.Fatal("changed photo substituted", err)
	}
	f.exec(t, "UPDATE assets SET crop='null',source='ai_generated' WHERE id=?", second)
	if _, err := f.a.variantSources(p); err == nil {
		t.Fatal("AI photo accepted")
	}
	if _, err := f.a.variantPanels(item); err == nil {
		t.Fatal("AI replacement accepted")
	}
	f.exec(t, "UPDATE assets SET source='original',archived=1 WHERE id=?", second)
	if _, err := f.a.variantPanels(item); err == nil {
		t.Fatal("archived photo accepted")
	}
}

func TestDefaultVariantComparisonIsOptionalAndExplicitChoiceIsPreflighted(t *testing.T) {
	f, _, second := variantFixture(t)
	for _, slot := range []string{"d1", "d3", "d4", "d5", "d7", "d8", "d9"} {
		tpl := testTemplate("none")
		tpl.Slot, tpl.Key = slot, slot
		tpl.HeroStyle = "window"
		if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := f.a.PipelineProduct(f.listingID)
	choose := func() []Template {
		t.Helper()
		templates, err := f.a.selectTemplates(context.Background(), p, []string{"detail"}, Params{HeroStyle: "window"})
		if err != nil {
			t.Fatal(err)
		}
		return templates
	}
	has := func(templates []Template) bool {
		for _, tpl := range templates {
			if tpl.Key == "detail_variants" {
				return true
			}
		}
		return false
	}
	if !has(choose()) {
		t.Fatal("complete variant photos omitted")
	}
	f.exec(t, "UPDATE assets SET archived=1 WHERE id=?", second)
	if has(choose()) {
		t.Fatal("incomplete variants blocked automatic selection")
	}
	f.exec(t, "INSERT INTO creative_shop_settings(shop_id,template_set,updated_at) VALUES(1,?,?)", core.JS(core.Object{"d6": "detail_variants"}), core.Now())
	templates := choose()
	if !has(templates) {
		t.Fatal("explicit choice silently removed")
	}
	items := planItems(0, f.listingID, 1, templates, Params{}, p)
	if err := f.a.prepareDetailLayouts(context.Background(), p, items, Params{}); err != nil {
		t.Fatal(err)
	}
	missing, err := f.a.preflight(context.Background(), p, items)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range missing {
		found = found || m.TemplateKey == "detail_variants"
	}
	if !found {
		t.Fatal(fmt.Sprint("missing comparison did not enter skip_missing preflight: ", missing))
	}
}
