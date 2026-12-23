package creative

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/localcodex"
	"xstudio/internal/modules/assets"
)

func TestIvoryMainGroupReusesHeroAndFreezesDemo(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	white := f.source(t)
	f.exec(t, "UPDATE assets SET code='A2' WHERE id=?", white)
	group := f.source(t)
	model := f.configureModel(t)
	f.exec(t, "UPDATE categories SET attrs=? WHERE key='pearl'", core.JS([]core.Object{{"key": "size", "label": "珠径", "unit": "mm"}}))
	info := core.JS(core.Object{
		"style": "耳钉", "size": "6-8", "pearl_type": "淡水", "colors": []string{"白", "粉", "紫"},
		"color_variants":      []skuInput{{Name: "白", AssetID: group}, {Name: "粉", AssetID: group}, {Name: "紫", AssetID: group}},
		"image_reference_ids": []int64{white, group},
	})
	f.exec(t, "UPDATE products SET info=? WHERE id=?", info, f.productID)
	png, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1024)))
	if err != nil {
		t.Fatal(err)
	}
	portraitPNG, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1536)))
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO creative_hero_brands(shop_id,version,name,full_png,full_sha256,updated_by,updated_at)
		VALUES(1,2,'内用品牌名',?,?,1,?)`, png, heroBrandSHA(png), core.Now())
	brand, err := f.a.activeHeroBrand(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	template := testTemplate("redraw")
	template.Key, template.Kind, template.Slot = "main_hero_stone", "main", "main1"
	template.HeroDesign = &HeroDesign{
		Version: 5, Concept: "ivory_editorial", Brand: brand, BrandUsage: heroBrandMonogramOnly,
		References: []HeroReference{{AssetID: white}},
	}
	oldSet, items := f.makeSet(t, template, 1)
	oldItem := items[0]
	tx, err := f.c.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	oldAsset, err := assets.SaveOutput(ctx, tx, f.c, assets.OutputRequest{ProductID: f.productID, ParentID: white, PNG: png, Source: "ai_generated", Title: "已选", UserID: 1})
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE creative_items SET output_asset_id=?,source_asset_ids=?,route='manual' WHERE id=?", oldAsset, core.JS([]int64{white}), oldItem.ID)
	planPath := "/api/creative/plans"
	created := f.request(t, "POST", planPath, core.Object{
		"name": "浅色画册", "categories": []string{"pearl"},
		"main_visual": core.MainVisualPlan{Style: "ivory_editorial"},
	}, 201)
	planID := int64(number(created["plan"].(map[string]any)["id"]))
	f.request(t, "PATCH", fmt.Sprintf("/api/products/%d", f.productID), core.Object{
		"plan_id": planID, "plan_overrides": core.Object{"main_visual": core.MainVisualPlan{
			Style: "ivory_editorial", HeroItemID: oldItem.ID, HeroListingID: f.listingID, ColorOrder: []string{"紫", "粉", "白"},
		}},
	}, 200)
	base := fmt.Sprintf("/api/listings/%d", f.listingID)
	checkPlan := func(demo bool) []string {
		t.Helper()
		path := base + "/content-plan"
		if demo {
			path += "?demo=1"
		}
		data := f.request(t, "GET", path, nil, 200)
		view := data["main_group"].(map[string]any)
		rows, err := typed[[]recommendationItem](view["items"])
		if err != nil || len(rows) != 5 || rows[0].ReuseItemID != oldItem.ID || rows[3].Demo != demo || (view["demo"] != nil) != demo {
			t.Fatalf("bad five-slot preview: %+v %v", rows, err)
		}
		keys := []string{}
		for _, row := range rows {
			if !row.Available || row.Count != 1 {
				t.Fatalf("unavailable main slot: %+v", row)
			}
			keys = append(keys, row.TemplateKey)
		}
		return keys
	}
	checkPlan(false)
	keys := checkPlan(true)
	var calls atomic.Int64
	f.settings(t, core.Object{"max_auto_redraw": 2})
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/v1/image" {
			index := calls.Add(1)
			want := 2
			if index == 1 || index == 4 || index == 5 || index == 6 || index == 8 || index == 9 {
				want = 3
			}
			size, result := "1024x1024", png
			if index == 7 {
				size, result = "1024x1536", portraitPNG
			}
			if len(req.References) != want || req.Mask != "" || req.Size != size || strings.Contains(req.Prompt, brand.Name) {
				t.Errorf("main group image call %d failed its square native reference contract", index)
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(result)})
		} else if strings.Contains(req.Prompt, "TEST_OCR") {
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		} else {
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "test-token"
	result := f.request(t, "POST", base+"/creative", core.Object{
		"parts": []string{"main"}, "params": Params{SelectedTemplates: keys, MainGroup: &MainGroupParams{
			Demo: &MainGroupDemo{Needle: "S925银针", Service: "过敏包退", Certificate: true},
		}},
	}, 202)
	setID := int64(number(result["set"].(map[string]any)["id"]))
	jobID := int64(number(result["jobs"].([]any)[0].(map[string]any)["id"]))
	if err := f.runJob(t, jobID); err != nil {
		t.Fatal(err)
	}
	items, err = f.a.currentItems(ctx, setID)
	if err != nil || len(items) != 5 || calls.Load() != 4 {
		t.Fatalf("expected five outputs and four calls: %d, %d, %v", len(items), calls.Load(), err)
	}
	set, err := f.a.set(ctx, setID)
	if err != nil || set.Params.ExportSettings == nil || !slices.Equal(set.Params.ExportSettings.MainRatios, []string{"1x1"}) {
		t.Fatal("main group must freeze the square default when the shop has no ratios", err)
	}
	for _, item := range items {
		if item.OutputAssetID == 0 || item.Route != "manual" || item.Hard.Layout != nil || item.CanvasFile != "" || item.AutoAttempt != 0 {
			t.Fatalf("unexpected frozen output for %s: %+v", item.Slot, item)
		}
		if item.ProductMode == "model" && (item.ModelID != model || len(item.ModelRefIDs) != 1) {
			t.Fatalf("wearing slot lost its fixed reference: %s", item.Slot)
		}
		if item.Slot != "main1" && item.TemplateSnapshot.MainVisual.Direction == nil {
			t.Fatalf("new main slot is missing its frozen editorial direction: %s", item.Slot)
		}
	}
	color := items[2]
	if !slices.Equal(color.SourceAssetIDs, []int64{group}) || len(color.Texts) != 5 || color.Texts[1].Text != "紫" || color.Texts[4].Text != "珠径6–8mm" {
		t.Fatalf("comparison did not freeze its group reference and real size range: %+v", color.Texts)
	}
	material := items[3]
	if !material.TemplateSnapshot.MainVisual.Demo || material.Texts[1].Text != "S925银针（示例）" || material.Texts[3].Text != "证书示意·待替换" {
		t.Fatalf("demo labels were not frozen: %+v", material.Texts)
	}
	f.request(t, "POST", itemPath(items[1].ID, "redraw"), core.Object{"repair_brand": true}, 409)
	repair := f.request(t, "POST", itemPath(material.ID, "redraw"), core.Object{"repair_brand": true}, 202)
	if err := f.runJob(t, int64(number(repair["job_id"]))); err != nil {
		t.Fatal(err)
	}
	repairedItems, err := f.a.currentItems(ctx, setID)
	historical, historicalErr := f.a.item(ctx, material.ID)
	if err != nil || historicalErr != nil || len(repairedItems) != 5 || calls.Load() != 5 || !historical.Superseded ||
		repairedItems[3].OutputAssetID == material.OutputAssetID || repairedItems[3].Route != "manual" ||
		!slices.Equal(repairedItems[3].Texts, material.Texts) || repairedItems[3].Hard.Layout != nil {
		t.Fatal("logo repair must keep the previous artwork and frozen demo text, use one image, and require manual review", err, historicalErr)
	}
	originalDetail := repairedItems[4]
	postRepair := f.request(t, "POST", itemPath(originalDetail.ID, "redraw"), core.Object{"repair_post": true}, 202)
	if err := f.runJob(t, int64(number(postRepair["job_id"]))); err != nil {
		t.Fatal(err)
	}
	repairedItems, err = f.a.currentItems(ctx, setID)
	historical, historicalErr = f.a.item(ctx, originalDetail.ID)
	if err != nil || historicalErr != nil || len(repairedItems) != 5 || calls.Load() != 6 || !historical.Superseded ||
		repairedItems[4].OutputAssetID == originalDetail.OutputAssetID || repairedItems[4].Route != "manual" ||
		!slices.Equal(repairedItems[4].Texts, originalDetail.Texts) ||
		!slices.Equal(repairedItems[4].ModelRefIDs, originalDetail.ModelRefIDs) || repairedItems[4].Hard.Layout != nil {
		t.Fatal("post repair must preserve the previous image and frozen labels and model provenance", err, historicalErr)
	}
	f.exec(t, "UPDATE creative_sets SET status='exported' WHERE id=?", setID)
	f.exec(t, "UPDATE creative_items SET human='pass' WHERE set_id=? AND superseded=0", setID)
	newModel := f.configureModel(t)
	refID := f.scalar(t, fmt.Sprintf("SELECT id FROM model_references WHERE model_id=%d", newModel))
	f.exec(t, "UPDATE model_references SET body_part='full_body' WHERE id=?", refID)
	f.exec(t, "UPDATE shop_models SET cover_reference_id=? WHERE id=?", refID, newModel)
	f.exec(t, "UPDATE creative_shop_settings SET models=? WHERE shop_id=1", core.JS(core.Object{"female_main": model}))
	f.request(t, "PATCH", fmt.Sprintf("/api/products/%d", f.productID), core.Object{"plan_overrides": core.Object{
		"main_visual": core.MainVisualPlan{Style: "ivory_editorial", CoverSurface: core.CreamCeramicCover, ColorOrder: []string{"紫", "粉", "白"}},
		"models":      map[string][]int64{"female_main": {newModel}},
	}}, 200)
	revision := f.request(t, "POST", base+"/creative", core.Object{
		"parts": []string{"main"}, "params": Params{SelectedTemplates: keys, HeroSourceAssetID: white, HeroColor: "白",
			MainGroup: &MainGroupParams{ReuseFromSetID: setID, Demo: &MainGroupDemo{Needle: "S925银针", Service: "过敏包退", Certificate: true}}},
	}, 202)
	newSetID := int64(number(revision["set"].(map[string]any)["id"]))
	newJobID := int64(number(revision["jobs"].([]any)[0].(map[string]any)["id"]))
	if err := f.runJob(t, newJobID); err != nil {
		t.Fatal(err)
	}
	updated, err := f.a.currentItems(ctx, newSetID)
	if err != nil || len(updated) != 5 || calls.Load() != 8 || updated[0].OutputAssetID == 0 ||
		updated[0].TemplateSnapshot.MainVisual.ReuseItemID != 0 || updated[0].TemplateSnapshot.HeroDesign.StyleReference != nil ||
		!slices.Equal(updated[0].SourceAssetIDs, []int64{white}) || updated[1].ModelID != newModel ||
		!slices.Equal(updated[1].ModelRefIDs, []int64{refID}) || !awaitingMainGroupWearTile(updated[4]) {
		t.Fatalf("revision did not freeze the new cover/model or wait on the last slot: %v", err)
	}
	for _, index := range []int{2, 3} {
		oldAsset := repairedItems[index].OutputAssetID
		newAsset := updated[index].OutputAssetID
		priorBytes, priorErr := f.a.mainGroupOutputBytes(ctx, f.productID, oldAsset, false)
		newBytes, newErr := f.a.mainGroupOutputBytes(ctx, f.productID, newAsset, false)
		if newAsset == oldAsset || newAsset == 0 || priorErr != nil || newErr != nil || !bytes.Equal(priorBytes, newBytes) {
			t.Fatal("reused output did not get an independent exact copy", priorErr, newErr)
		}
	}
	f.request(t, "POST", itemPath(updated[4].ID, "redraw"), core.Object{}, 409)
	f.request(t, "POST", itemPath(updated[1].ID, "judge"), core.Object{"verdict": "pass"}, 200)
	finish := f.request(t, "POST", itemPath(updated[4].ID, "redraw"), core.Object{}, 202)
	if err := f.runJob(t, int64(number(finish["job_id"]))); err != nil {
		t.Fatal(err)
	}
	last, err := f.a.item(ctx, updated[4].ID)
	if err != nil || calls.Load() != 9 || last.OutputAssetID == 0 || last.ModelID != newModel ||
		!slices.Equal(last.ModelRefIDs, []int64{refID}) || last.Hard.Layout != nil {
		t.Fatalf("revision did not complete the approved wear tile once: %v", err)
	}
	unchanged, err := f.a.set(ctx, setID)
	if err != nil || unchanged.Status != "exported" || unchanged.ImagesUsed != 6 {
		t.Fatal("revision changed the exported source set", err)
	}
	savedHero := items[0]
	if savedHero.OutputAssetID == oldAsset || savedHero.TemplateSnapshot.MainVisual.ReuseItemID != oldItem.ID {
		t.Fatal("hero did not receive an independent output")
	}
	files, err := objects(ctx, f.c.DB, "SELECT file FROM assets WHERE id IN (?,?)", oldAsset, savedHero.OutputAssetID)
	if err != nil || len(files) != 2 || files[0]["file"] == files[1]["file"] {
		t.Fatalf("expected separate output files: %+v %v", files, err)
	}
	f.request(t, "DELETE", fmt.Sprintf("/api/creative/sets/%d", oldSet.ID), nil, 200)
	saved, err := f.a.mainGroupOutputBytes(ctx, f.productID, savedHero.OutputAssetID, false)
	if err != nil || !bytes.Equal(saved, png) {
		t.Fatal("deleting the old set affected the cloned hero", err)
	}
	product, err := f.c.PipelineProduct(f.listingID)
	if err != nil || product.Info["metal"] != nil || product.Content["service"] != nil {
		t.Fatal("demo leaked into product facts", err)
	}
	product.Content["service"] = []string{"已保存商品售后"}
	originalService, err := f.a.mainGroupFacts(ctx, product, PlanConfig{CopyBlocks: map[string]int64{"service": 0}}, nil)
	if err != nil || !slices.ContainsFunc(originalService, func(label ExpectedText) bool {
		return label.Key == "service" && label.Text == "已保存商品售后"
	}) {
		t.Fatalf("service=0 should use existing product wording: %+v %v", originalService, err)
	}
}
