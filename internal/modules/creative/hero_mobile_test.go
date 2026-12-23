package creative

import (
	"bytes"
	"context"
	"image"
	"testing"
	"xstudio/internal/core"
)

func TestHeroMobileReadabilityAndExportCrops(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	_, items, _ := heroTestItems(t, f)
	item := items[0]
	item.ID, item.ListingID = 123, f.listingID
	base := image.NewNRGBA(image.Rect(0, 0, 1024, 1536))
	for _, style := range []string{"editorial", "centered", "band"} {
		t.Run(style, func(t *testing.T) {
			item.TemplateSnapshot.HeroDesign.Layout = style
			layout, texts, err := f.a.composeDetail(context.Background(), item, base)
			if err != nil {
				t.Fatal(err)
			}
			if layout.MobileMinFont < 12 || len(texts) != 1 || texts[0].Expect != "三色可选" {
				t.Fatalf("unreadable: %+v %+v", layout, texts)
			}
			item.Texts[0].Text = "一二三四五六七八"
			if _, _, err = f.a.composeDetail(context.Background(), item, base); err != nil {
				t.Fatal("supported long label", err)
			}
			item.Texts[0].Text = "三色可选"
		})
	}
	item.Texts[0].Text = "一二三四五六七八九"
	if _, _, err := f.a.composeDetail(context.Background(), item, base); err == nil {
		t.Fatal("long text silently fitted")
	}
	item.Texts[0].Text = "三色可选"
	item.TemplateSnapshot.Export = []ExportSize{{W: 1600, H: 900}}
	if _, _, err := f.a.composeDetail(context.Background(), item, base); err == nil {
		t.Fatal("caption outside wide crop accepted")
	}
	if _, err := checkHeroMobile(item, base.Rect, []heroTextMetric{{Font: 24, Box: []float64{.2, .4, .2, .02}}}); err == nil {
		t.Fatal("tiny caption accepted")
	}
}

func TestHeroLayoutPreviewApplyPreservesImageAndHistory(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	_, planned, params := heroTestItems(t, f)
	// Old two-line layout remains unchanged until the explicit re-layout action.
	planned[0].TemplateSnapshot.HeroDesign.Version = 1
	planned[0].TemplateSnapshot.HeroDesign.Concept = ""
	planned[0].TemplateSnapshot.HeroDesign.Display = ""
	planned[0].TemplateSnapshot.HeroDesign.VisibleColors = nil
	planned[0].TemplateSnapshot.HeroDesign.Layout = ""
	planned[0].Texts = append(planned[0].Texts, ExpectedText{Key: "hero_selection", Text: "按所选规格购买", Critical: true})
	set, _ := f.makeSet(t, planned[0].TemplateSnapshot, 1)
	f.exec(t, "UPDATE creative_items SET texts=? WHERE set_id=?", core.JS(planned[0].Texts), set.ID)
	f.exec(t, "UPDATE creative_sets SET params=? WHERE id=?", core.JS(params), set.ID)
	f.exec(t, "UPDATE creative_sets SET parts='[\"main\"]' WHERE id=?", set.ID)
	captureSceneEdits(t, f)
	if err := f.run(t, "creative.main", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, _ := f.a.currentItems(context.Background(), set.ID)
	old := items[0]
	base, err := f.a.outputImage(old)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := f.a.composedImage(old)
	images, texts, reviews := f.fake.images.Load(), f.fake.texts.Load(), f.fake.reviews.Load()
	previews := f.request(t, "POST", itemPath(old.ID, "hero-layouts"), core.Object{}, 200)
	if len(previews["items"].([]any)) != 3 {
		t.Fatal(previews)
	}
	f.request(t, "POST", itemPath(old.ID, "hero-layout"), core.Object{"layout": "unknown"}, 400)
	job := f.request(t, "POST", itemPath(old.ID, "hero-layout"), core.Object{"layout": "band"}, 202)
	if err := f.runJob(t, int64(number(job["job_id"]))); err != nil {
		t.Fatal(err)
	}
	items, _ = f.a.currentItems(context.Background(), set.ID)
	next := items[0]
	after, err := f.a.outputImage(next)
	if err != nil || !bytes.Equal(base.Pix, after.Pix) {
		t.Fatal("base pixels changed", err)
	}
	if images != f.fake.images.Load() || texts != f.fake.texts.Load() || reviews != f.fake.reviews.Load() {
		t.Fatal("local layout called AI")
	}
	if next.TemplateSnapshot.HeroDesign.Version != 2 || next.TemplateSnapshot.HeroDesign.Layout != "band" || len(next.Texts) != 1 || next.Human != "" || next.Route != "manual" {
		t.Fatal(next)
	}
	previous, err := f.a.composedImage(old)
	if err != nil || !bytes.Equal(before.Pix, previous.Pix) {
		t.Fatal("historical layout changed", err)
	}
	for _, size := range next.TemplateSnapshot.Export {
		if _, _, _, err := f.a.exportImage(next, size); err != nil {
			t.Fatal(err)
		}
	}
	f.request(t, "POST", itemPath(old.ID, "hero-layout"), core.Object{"layout": "band"}, 409)
}
