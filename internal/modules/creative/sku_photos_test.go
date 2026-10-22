package creative

import (
	"testing"
	"xstudio/internal/core"
)

func TestSKUUsesItsOwnOriginalReference(t *testing.T) {
	f := newFixture(t)
	white := f.source(t)
	f.exec(t, "INSERT INTO assets(product_id,file,orig_name,width,height,code,source,created_by,created_at) VALUES(?,'原图/purple.png','purple',160,120,'A3_粉紫','original',1,?)", f.productID, core.Now())
	p, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	p.Info["image_reference_ids"] = []int64{white}
	p.Listing["sku"] = []any{map[string]any{"name": "粉紫色", "photo_code": "A3_粉紫"}}
	tpl := testTemplate("redraw")
	it := Item{Slot: "sku", Seq: 1, ProductMode: "redraw", TemplateSnapshot: tpl}
	photos, err := f.a.selectedItemPhotos(p, it)
	if err != nil || len(photos) != 1 || photos[0].ID == white || photos[0].Code != "A3_粉紫" {
		t.Fatal(photos, err)
	}
	p.Listing["sku"] = []any{map[string]any{"name": "香槟色", "photo_code": "A3_香槟"}}
	if _, err = f.a.selectedItemPhotos(p, it); err == nil {
		t.Fatal("missing SKU reference fell back to another color")
	}
}
