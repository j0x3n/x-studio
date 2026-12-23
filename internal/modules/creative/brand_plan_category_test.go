package creative

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xstudio/internal/core"
)

func TestAdaptiveNativeImageLoadsMountedRules(t *testing.T) {
	f := newFixture(t)
	item := Item{ProductMode: "redraw", TemplateSnapshot: Template{BrandPlan: &BrandImageSnapshot{}}}
	if _, err := f.a.generationPrompt(&item, core.Product{}, Params{}); err == nil {
		t.Fatal("a missing native image rules file was silently ignored")
	}
	rule := "Preserve the configured staging rule."
	if err := os.WriteFile(filepath.Join(f.c.Cfg.PromptDir, "生图-品牌画面.md"), []byte(rule), 0600); err != nil {
		t.Fatal(err)
	}
	if prompt, err := f.a.generationPrompt(&item, core.Product{}, Params{}); err != nil || !strings.Contains(prompt, rule) {
		t.Fatalf("mounted image rule did not reach native generation: %v", err)
	}
}

func TestAdaptivePlanAllowsDistinctDetailsInSameSetup(t *testing.T) {
	front := &BrandDirection{Composition: "微距展示正面纹理", Scene: "窗光", Surface: "暖灰石面", CompositionFamily: "single_macro"}
	back := *front
	back.Composition = "从侧面放大背面的针根"
	items := []recommendationItem{
		{Group: "main", Images: []RecommendationImage{{Available: true, Editable: true, Direction: front}}},
		{Group: "detail", Images: []RecommendationImage{{Available: true, Editable: true, Direction: &back}}},
	}
	if err := checkBrandDirections(items); err != nil {
		t.Fatalf("distinct details under the same light must remain allowed: %v", err)
	}
	back.Composition = "微距展示 正面纹理"
	if err := checkBrandDirections(items); err == nil {
		t.Fatal("identical directions across main and detail were accepted")
	}
}

func TestAdaptiveInformationRequiresCompleteConfirmedBody(t *testing.T) {
	item := Item{ProductMode: "none", Slot: "d8", TemplateSnapshot: Template{Key: "detail_care"}}
	item.Texts = []ExpectedText{{Key: "care_title", Text: "保养"}}
	if hasBrandInfoBody(brandFactOptions(core.Product{Name: "亚麻外套"}, item)) {
		t.Fatal("the heading alone cannot serve as information")
	}
	service := "仅接受未使用的商品退换。\n需保留原包装与配件。"
	item.Texts = append(item.Texts, ExpectedText{Key: "service", Text: service})
	options := brandFactOptions(core.Product{}, item)
	if !hasBrandInfoBody(options) || options["copy.service"].Text != service {
		t.Fatalf("confirmed service conditions were lost: %+v", options)
	}
	item.Texts[1].Text = strings.Repeat("需完整保留原有条件。", 25)
	if hasBrandInfoBody(brandFactOptions(core.Product{}, item)) {
		t.Fatal("oversize body should be unavailable without dropping conditions")
	}
}

func TestAdaptiveApparelKeepsUnconfirmedWearOutOfGeneration(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	apparel, err := f.c.CategoryByKey("apparel")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE products SET category_id=?,name=? WHERE id=?", apparel.ID, "亚麻外套", f.productID)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err = f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	product, templates, _, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	params := Params{SelectedTemplates: []string{}, HeroB: new(bool), SkipMissing: true}
	chosen := []Template{}
	for _, template := range templates {
		if template.Slot == "main1" || template.Slot == "d4" {
			params.SelectedTemplates = append(params.SelectedTemplates, template.Key)
			chosen = append(chosen, template)
		}
	}
	items := planItems(0, f.listingID, 1, chosen, params, product)
	if len(items) != 2 {
		t.Fatalf("expected a cover and apparel wearing candidate, got %d", len(items))
	}
	scene, err := f.a.workbenchScene(ctx, product, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.a.prepareSetItems(ctx, product, items, &params, scene, true); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		switch item.Slot {
		case "main1":
			if item.TemplateKey != "workbench_hero" || item.Error != "" || len(item.SourceAssetIDs) != 1 {
				t.Fatalf("apparel cover should use its own original: %+v", item)
			}
		case "d4":
			if item.TemplateKey != "workbench_wear" || item.ProductMode != "model" || item.ModelID != 0 || item.Error == "" {
				t.Fatalf("apparel wear without an approved model should remain unavailable: %+v", item)
			}
		}
	}
}

func TestAdaptiveEvidenceUsesFullOriginal(t *testing.T) {
	f := newFixture(t)
	id := f.source(t)
	f.exec(t, "UPDATE assets SET crop=?,enhanced_file=?,enhance_check=? WHERE id=?", "[0,0,0.5,0.5]",
		"enhanced.png", core.JS(core.Object{"verdict": "pass"}), id)
	product, err := f.c.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	photos, err := f.c.Photos(product.ID)
	if err != nil || len(photos) != 1 {
		t.Fatalf("expected one original: %v (%v)", photos, err)
	}
	im, err := f.a.sourceImage(evidenceOriginal(photos[0]))
	if err != nil {
		t.Fatal(err)
	}
	data, err := pngBytes(im)
	if err != nil {
		t.Fatal(err)
	}
	evidence := Item{TemplateSnapshot: Template{BrandPlan: &BrandImageSnapshot{
		References: []HeroReference{{AssetID: id, SHA256: heroBrandSHA(data)}}, Evidence: true,
	}}}
	selected, err := f.a.selectedItemPhotos(product, evidence)
	if err != nil || len(selected) != 1 || selected[0].EnhancedFile != "" || selected[0].Crop != nil ||
		im.Bounds().Dx() != 160 || im.Bounds().Dy() != 120 {
		t.Fatalf("expected original uncropped photo: %v (%v)", selected, err)
	}
}
