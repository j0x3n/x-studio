package creative

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"xstudio/internal/core"
)

func TestHeroCopyReusesPhotoAndFreezesPreviewedFacts(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	product, planned, params := heroTestItems(t, f)
	f.exec(t, "UPDATE categories SET attrs=? WHERE id=?", core.JS([]core.CategoryAttr{
		{Key: "size", Label: "珠径", Type: "text", Unit: "mm"},
	}), product.Category.ID)
	product.Info["pearl_type"], product.Info["size"] = "淡水", "6-8"
	writeSize := func(size string) {
		product.Info["size"] = size
		f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(product.Info), f.productID)
	}
	writeSize("6-8")
	planned[0].TemplateSnapshot.HeroDesign.Concept = "ivory_paper"
	set, _ := f.makeSet(t, planned[0].TemplateSnapshot, 1)
	f.exec(t, "UPDATE creative_items SET texts=? WHERE set_id=?", core.JS(planned[0].Texts), set.ID)
	f.exec(t, "UPDATE creative_sets SET parts='[\"main\"]',params=? WHERE id=?", core.JS(params), set.ID)
	if err := f.run(t, "creative.main", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	items, err := f.a.currentItems(ctx, set.ID)
	if err != nil || len(items) != 1 || items[0].OutputAssetID == 0 {
		t.Fatalf("expected original hero: %+v %v", items, err)
	}
	old := items[0]
	base, err := f.a.outputImage(old)
	if err != nil {
		t.Fatal(err)
	}
	calls := [3]int64{f.fake.images.Load(), f.fake.texts.Load(), f.fake.reviews.Load()}
	input := &HeroCopy{Headline: "把温柔戴在耳边"}
	f.request(t, "POST", itemPath(old.ID, "hero-layouts"), core.Object{"hero_copy": HeroCopy{Headline: "925银针"}}, 400)
	f.request(t, "POST", itemPath(old.ID, "hero-layouts"), core.Object{"hero_copy": HeroCopy{Headline: "只换不修"}}, 400)
	preview := f.request(t, "POST", itemPath(old.ID, "hero-layouts"), core.Object{"hero_copy": input}, 200)
	prepared, err := typed[[]ExpectedText](preview["texts"])
	want := []ExpectedText{
		{Key: heroHeadlineKey, Text: "把温柔戴在耳边", Critical: true},
		{Key: "hero_category", Text: "淡水珍珠耳钉", Critical: true},
		{Key: "hero_fact", Text: "珠径 6–8 mm", Critical: true},
		{Key: "hero_colors", Text: "三色可选", Critical: true},
	}
	if err != nil || !slices.Equal(prepared, want) {
		t.Fatalf("unexpected preview facts: %v %v", prepared, err)
	}
	apply := core.Object{"layout": "editorial", "hero_copy": input, "revision": preview["revision"]}
	writeSize("7-8")
	f.request(t, "POST", itemPath(old.ID, "hero-layout"), apply, 409)
	writeSize("6-8")
	job := f.request(t, "POST", itemPath(old.ID, "hero-layout"), apply, 202)
	writeSize("9-10")
	if err := f.runJob(t, int64(number(job["job_id"]))); err != nil {
		t.Fatal(err)
	}
	items, err = f.a.currentItems(ctx, set.ID)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	next := items[0]
	design := next.TemplateSnapshot.HeroDesign
	if design == nil || design.Version != heroCopyVersion || design.Concept != "ivory_paper" || !slices.Equal(design.References, old.TemplateSnapshot.HeroDesign.References) || next.Route != "manual" || next.Human != "" || !slices.Equal(next.Texts, want) {
		t.Fatalf("applied copy changed frozen facts or photo design: %+v", next)
	}
	newBase, err := f.a.outputImage(next)
	if err != nil || !bytes.Equal(newBase.Pix, base.Pix) || next.Hard.Layout.BaseSHA256 != old.Hard.Layout.BaseSHA256 {
		t.Fatal("base photo changed", err)
	}
	if next.Hard.Layout.MobileMinFont < 12 || len(next.Hard.Text) != 4 {
		t.Fatal("marketing copy is not mobile readable", next.Hard)
	}
	overflow := next
	overflow.Texts = slices.Clone(next.Texts)
	overflow.Texts[2].Text = "长度明显超出版面宽度的事实标签"
	if _, _, err := f.a.composeDetail(ctx, overflow, newBase); err == nil {
		t.Fatal("an overflowing fact row was accepted")
	}
	f.request(t, "POST", itemPath(next.ID, "retext"), core.Object{"key": "hero_fact", "text": "珠径 9–10 mm"}, 409)
	f.request(t, "POST", itemPath(next.ID, "hero-layouts"), core.Object{"hero_copy": HeroCopy{}}, 400)
	preview = f.request(t, "POST", itemPath(next.ID, "hero-layouts"), core.Object{"hero_copy": HeroCopy{Headline: "耳畔一点光"}}, 200)
	prepared, err = typed[[]ExpectedText](preview["texts"])
	if err != nil || len(prepared) != 4 || prepared[0].Text != "耳畔一点光" || !slices.Equal(prepared[1:], want[1:]) {
		t.Fatalf("editing creative copy changed a fact: %v %v", prepared, err)
	}
	original, err := f.a.item(ctx, old.ID)
	if err != nil || !original.Superseded || original.TemplateSnapshot.HeroDesign.Version != 3 {
		t.Fatal("original version was not preserved", original, err)
	}
	if got := [3]int64{f.fake.images.Load(), f.fake.texts.Load(), f.fake.reviews.Load()}; got != calls {
		t.Fatalf("local re-layout made additional AI calls: %v -> %v", calls, got)
	}
}

func TestHeroCopyFactsRequireDefinedBeadDiameter(t *testing.T) {
	product := core.Product{Category: &core.Category{
		Key: "home", Name: "家居", Attrs: []core.CategoryAttr{{Key: "size", Label: "尺寸", Unit: "mm"}},
	}, Info: core.Object{"size": "6-8", "style": "手串"}}
	facts := productHeroCopyFacts(product, nil)
	if facts.Fact != "" || facts.Colors != "" {
		t.Fatal("invented bead diameter or color options", facts)
	}
}

func TestHeroCopyKeepsLegacyPhotographyOnRelayout(t *testing.T) {
	f := newFixture(t)
	product, items, params := heroTestItems(t, f)
	old := items[0]
	old.OutputAssetID = 42
	design := old.TemplateSnapshot.HeroDesign
	design.Version, design.Concept, design.Display, design.VisibleColors = 2, "", "", nil
	old.TemplateSnapshot.Photography = &Photography{Version: 2, Shot: "One dominant pair with two smaller alternate-color pairs."}
	item, err := withHeroCopyTexts(old, "editorial", heroCopyTexts("耳畔一点光", heroCopyFacts{}))
	if err != nil {
		t.Fatal(err)
	}
	next := item.TemplateSnapshot.HeroDesign
	if design.Version != 2 || next.Version != heroCopyVersion || next.Display != "" || !slices.Equal(design.References, next.References) || shotPrompt(item) != shotPrompt(old) || heroOverridesScene(item) {
		t.Fatalf("re-layout changed legacy photo requirements: old=%+v new=%+v", design, next)
	}
	im := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	ctx := core.WithAIActor(context.Background(), core.AIActor{UserID: 1})
	if _, err := f.a.reviewOnce(ctx, item, product, params, []image.Image{im}, im, false); err != nil {
		t.Fatal(err)
	}
	f.fake.mu.Lock()
	prompt := strings.Join(f.fake.orders, "\n")
	f.fake.mu.Unlock()
	if !strings.Contains(prompt, "other colors are smaller choices") {
		t.Fatal("review lost the frozen historical photography requirements")
	}
}

func TestHeroCopyRequiresExplicitTitleAfterRecommendation(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	calls := 0
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/json" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		core.WriteJSON(w, 200, core.Object{"json": core.Object{
			"items":         []core.Object{{"template_key": "main_hero_stone", "reason": "完整呈现款式"}},
			"hero_headline": "温柔在耳畔",
		}})
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "test-token"
	path := fmt.Sprintf("/api/listings/%d/content-plan", f.listingID)
	result := f.request(t, "POST", path, core.Object{}, 202)
	rec, err := typed[recommendationRecord](result["recommendation"])
	if err != nil {
		t.Fatal(err)
	}
	if err := f.a.recommendExecute(context.Background(), core.Job{ID: rec.JobID, TargetID: rec.ID, UserID: 1}); err != nil {
		t.Fatal(err)
	}
	result = f.request(t, "GET", path, nil, 200)
	rec, err = typed[recommendationRecord](result["recommendation"])
	if err != nil || calls != 1 || strings.Contains(core.JS(result), "温柔在耳畔") {
		t.Fatalf("recommendation should not supply a marketing headline: %v (%d calls)", err, calls)
	}
	ctx := context.Background()
	params := Params{RecommendationID: rec.ID, SelectedTemplates: []string{"main_hero_stone"}, HeroCopy: &HeroCopy{Headline: "耳畔一点光"}}
	set, err := f.a.startSet(ctx, f.listingID, 1, []string{"main"}, params, "")
	if err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(ctx, set.SetID)
	if err != nil || len(items) != 1 || !marketingHero(items[0]) {
		t.Fatal("confirmed copy was not frozen at generation", items, err)
	}
	item := items[0]
	if len(item.Texts) != 2 || item.Texts[0].Text != params.HeroCopy.Headline || item.Texts[1].Text != "珍珠耳钉" {
		t.Fatal("generation used the draft or duplicated the category", item.Texts)
	}
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := f.a.generationPrompt(&item, product, params)
	if err != nil || strings.Contains(prompt, params.HeroCopy.Headline) || calls != 1 {
		t.Fatal("local copy must be kept out of the image request", err)
	}
}
