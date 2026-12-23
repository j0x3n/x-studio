package creative

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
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

func TestIvoryDetailGroupFreezesNativeSourcesAndExports(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	white := f.source(t)
	f.exec(t, "UPDATE assets SET code='A2' WHERE id=?", white)
	group, model := f.source(t), f.configureModel(t)
	modelRef := f.scalar(t, fmt.Sprintf("SELECT id FROM model_references WHERE model_id=%d", model))
	f.exec(t, "UPDATE model_references SET body_part='full_body' WHERE id=?", modelRef)
	f.exec(t, "UPDATE categories SET attrs=? WHERE key='pearl'", core.JS([]core.Object{{"key": "size", "label": "珠径", "unit": "mm"}}))
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{
		"style": "耳钉", "size": "6-8", "pearl_type": "淡水", "colors": []string{"白", "粉", "紫"},
		"color_variants":      []skuInput{{Name: "白", AssetID: group}, {Name: "粉", AssetID: group}, {Name: "紫", AssetID: group}},
		"image_reference_ids": []int64{white, group},
	}), f.productID)
	square, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1024)))
	if err != nil {
		t.Fatal(err)
	}
	portrait, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1536)))
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO creative_hero_brands(shop_id,version,name,full_png,full_sha256,updated_by,updated_at)
		VALUES(1,2,'品牌内部名',?,?,1,?)`, square, heroBrandSHA(square), core.Now())
	brand, err := f.a.activeHeroBrand(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	hero := testTemplate("redraw")
	hero.Key, hero.Kind, hero.Slot = "main_hero_stone", "main", "main1"
	hero.HeroDesign = &HeroDesign{Version: 5, Concept: "ivory_editorial", Brand: brand, References: []HeroReference{{AssetID: white}}}
	sourceSet, sourceItems := f.makeSet(t, hero, 1)
	f.exec(t, "UPDATE creative_sets SET status='exported',params=? WHERE id=?", core.JS(Params{MainGroup: &MainGroupParams{}}), sourceSet.ID)
	demo := &MainGroupDemo{Needle: "S925银针", Service: "过敏包退", Certificate: true}
	product, err := f.c.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	demoTexts, err := f.a.mainGroupFacts(ctx, product, PlanConfig{}, demo)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.c.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	sourceIDs := map[string]int64{"main1": sourceItems[0].ID}
	for _, slot := range []string{"main1", "main2", "main4", "main5"} {
		id := sourceIDs[slot]
		if slot != "main1" {
			tpl := testTemplate("redraw")
			tpl.Kind, tpl.Slot, tpl.MainVisual = "main", slot, &MainVisualSnapshot{Demo: slot == "main4"}
			id, err = insertItem(ctx, tx, Item{SetID: &sourceSet.ID, ListingID: f.listingID, Slot: slot, Seq: 1,
				TemplateKey: tpl.Key, TemplateVersion: 1, TemplateSnapshot: tpl, ProductMode: "redraw", Attempt: 1, CreatedBy: 1})
			if err != nil {
				t.Fatal(err)
			}
			sourceIDs[slot] = id
		}
		asset, err := assets.SaveOutput(ctx, tx, f.c, assets.OutputRequest{
			ProductID: f.productID, ParentID: white, PNG: square, Source: "ai_generated", Title: slot, UserID: 1})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec("UPDATE creative_items SET output_asset_id=?,human='pass' WHERE id=?", asset, id); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE creative_items SET model_id=?,model_ref_ids=? WHERE id=?", model, core.JS([]int64{modelRef}), sourceIDs["main2"])
	f.exec(t, "UPDATE creative_items SET texts=? WHERE id=?", core.JS(demoTexts), sourceIDs["main4"])
	latestSet, latestItems := f.makeSet(t, hero, 1)
	latestHero := latestItems[0].ID
	originalAsset := f.scalar(t, fmt.Sprintf("SELECT output_asset_id FROM creative_items WHERE id=%d", sourceIDs["main1"]))
	f.exec(t, "UPDATE creative_items SET output_asset_id=?,human='pass' WHERE id=?", originalAsset, latestHero)
	f.exec(t, "UPDATE creative_sets SET params=?,status='reviewing' WHERE id=?", core.JS(Params{MainGroup: &MainGroupParams{}}), latestSet.ID)
	style := &core.MainVisualPlan{Style: "ivory_editorial"}
	assertHero := func(product core.Product, visual *core.MainVisualPlan, expected int64) {
		t.Helper()
		sources, err := f.a.approvedDetailReferences(ctx, product, visual)
		if err != nil || sources["main1"].ID != expected {
			t.Fatalf("selected hero %d, want %d: %v", sources["main1"].ID, expected, err)
		}
	}
	assertHero(product, style, sourceIDs["main1"])
	f.exec(t, "UPDATE creative_sets SET status='exported' WHERE id=?", latestSet.ID)
	f.exec(t, "UPDATE creative_items SET human='' WHERE id=?", latestHero)
	assertHero(product, style, sourceIDs["main1"])
	f.exec(t, "UPDATE creative_items SET human='pass' WHERE id=?", latestHero)
	assertHero(product, style, latestHero)
	for _, other := range []core.Product{
		{ID: product.ID + 1, ListingID: product.ListingID, ShopID: product.ShopID},
		{ID: product.ID, ListingID: product.ListingID + 1, ShopID: product.ShopID},
		{ID: product.ID, ListingID: product.ListingID, ShopID: product.ShopID + 1},
	} {
		assertHero(other, style, 0)
	}
	pinned := &core.MainVisualPlan{Style: style.Style, HeroItemID: sourceIDs["main1"], HeroListingID: product.ListingID}
	assertHero(product, pinned, sourceIDs["main1"])
	invalid := *pinned
	invalid.HeroItemID = latestHero + 500
	if _, err = f.a.approvedDetailReferences(ctx, product, &invalid); err == nil {
		t.Fatal("an unusable explicit hero must not be replaced by the automatic choice")
	}
	f.exec(t, "UPDATE creative_sets SET status='reviewing' WHERE id=?", latestSet.ID)
	config := map[string]string{}
	for _, slot := range ivoryDetailSlots {
		config[slot] = "workbench_ivory_detail_" + slot
	}
	f.request(t, "PATCH", fmt.Sprintf("/api/products/%d", f.productID), core.Object{"plan_overrides": core.Object{
		"template_set": config, "models": map[string][]int64{"female_main": {model}}, "main_visual": core.MainVisualPlan{
			Style: "ivory_editorial", CoverSurface: core.CreamCeramicCover,
			ColorOrder: []string{"紫", "粉", "白"},
		},
	}}, 200)
	base := fmt.Sprintf("/api/listings/%d", f.listingID)
	preview := f.request(t, "GET", base+"/content-plan?demo=1", nil, 200)
	normal := preview["detail_group"].(map[string]any)
	rows, err := typed[[]recommendationItem](normal["items"])
	if err != nil || len(rows) != 6 || normal["demo"] != nil || rows[5].Demo ||
		slices.ContainsFunc(rows[5].Texts, func(text ExpectedText) bool { return strings.Contains(text.Text, "示例") }) {
		t.Fatal("main demo leaked into the saved detail plan", rows, err)
	}
	for index, row := range rows {
		if row.Slot != ivoryDetailSlots[index] || row.Count != 1 || !row.Available {
			t.Fatalf("incorrect saved detail position: %+v", row)
		}
	}
	preview = f.request(t, "GET", base+"/content-plan?detail_demo=1", nil, 200)
	rows, err = typed[[]recommendationItem](preview["detail_group"].(map[string]any)["items"])
	if err != nil || !rows[5].Demo || !slices.Equal(rows[5].Texts, demoTexts) {
		t.Fatal("explicit detail demo is missing", rows, err)
	}
	rows[2], rows[3] = rows[3], rows[2] // Existing controls may change the initial order.
	keys := []string{}
	for _, row := range rows {
		keys = append(keys, row.TemplateKey)
	}
	var calls atomic.Int64
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/v1/image" {
			calls.Add(1)
			if len(req.References) != 3 || req.Mask != "" || req.Size != "1024x1536" {
				t.Error("native detail did not use the portrait, unmasked three-reference path")
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(portrait)})
		} else if strings.Contains(req.Prompt, "TEST_OCR") {
			texts := []OCRText{}
			index := int(calls.Load()) - 1
			if index >= len(rows) {
				index = slices.IndexFunc(rows, func(row recommendationItem) bool { return row.Slot == "d6" })
			}
			for _, text := range rows[index].Texts {
				texts = append(texts, OCRText{Text: text.Text, Box: []float64{0.1, 0.1, 0.4, 0.1}})
			}
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": texts}})
		} else {
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "test-token"
	result := f.request(t, "POST", base+"/creative", core.Object{
		"parts": []string{"detail"}, "params": Params{SelectedTemplates: keys, DetailGroup: &DetailGroupParams{Demo: demo}},
	}, 202)
	setID := int64(number(result["set"].(map[string]any)["id"]))
	jobID := int64(number(result["jobs"].([]any)[0].(map[string]any)["id"]))
	if err = f.runJob(t, jobID); err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(ctx, setID)
	if err != nil || len(items) != 6 || calls.Load() != 6 {
		t.Fatal("expected six new outputs and six calls", len(items), calls.Load(), err)
	}
	for index, item := range items {
		snapshot := item.TemplateSnapshot.NativeDetail
		if item.Slot != rows[index].Slot || item.TemplateSnapshot.DisplayOrder != (index+1)*10 || item.OutputAssetID == 0 ||
			item.Route != "manual" || localTypography(item) || item.Hard.Layout != nil || item.CanvasFile != "" || item.AutoAttempt != 0 ||
			!hardPass(item.Hard) || snapshot.StyleReference == nil || snapshot.StyleReference.SHA256 != heroBrandSHA(square) ||
			snapshot.CoverSurface != "" || snapshot.Direction == nil || *snapshot.Direction != *nativeDetailDirection(item) {
			t.Fatalf("incorrect finished detail slot: %+v", item)
		}
		wantSource := white
		if item.Slot == "d6" {
			wantSource = group
		}
		if !slices.Equal(item.SourceAssetIDs, []int64{wantSource}) {
			t.Fatal("the style input replaced the actual product reference", item.SourceAssetIDs)
		}
		if item.Slot == "d4" && (item.ModelID != model || !slices.Equal(item.ModelRefIDs, []int64{modelRef}) ||
			snapshot.StyleReference.ItemID != sourceIDs["main2"] || snapshot.StyleReference.Role != "wear_identity") {
			t.Fatal("the wearing identity was not frozen", item.ModelRefIDs, snapshot)
		}
		f.request(t, "POST", itemPath(item.ID, "judge"), core.Object{"verdict": "pass"}, 200)
	}
	setPath := fmt.Sprintf("/api/creative/sets/%d", setID)
	f.request(t, "POST", itemPath(items[0].ID, "retext"), core.Object{}, 409)
	f.request(t, "POST", itemPath(items[0].ID, "redraw"), core.Object{"note": "修改冻结文案"}, 400)
	f.request(t, "POST", setPath+"/glance", nil, 200)
	f.request(t, "POST", setPath+"/export", nil, 200)
	download, err := f.client.Get(f.server.URL + setPath + "/export")
	if err != nil {
		t.Fatal(err)
	}
	defer download.Body.Close()
	data, err := io.ReadAll(download.Body)
	if err != nil || download.StatusCode != 200 {
		t.Fatal("actual export download failed", download.StatusCode, err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 7 {
		t.Fatal("expected six images and the review CSV", err)
	}
	images := slices.DeleteFunc(slices.Clone(archive.File), func(file *zip.File) bool { return file.Name == "复核记录.csv" })
	if len(images) != 6 {
		t.Fatal("expected the review CSV")
	}
	for index, entry := range images {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		dimensions, err := jpeg.DecodeConfig(reader)
		reader.Close()
		if err != nil || entry.Name != fmt.Sprintf("详情页/750/%02d.jpg", index+1) || dimensions.Width != 750 || dimensions.Height != 1125 {
			t.Fatal("incorrect exported detail order or size", entry.Name, dimensions, err)
		}
	}

	colorIndex := slices.IndexFunc(items, func(item Item) bool { return item.Slot == "d6" })
	color := items[colorIndex]
	color.TemplateSnapshot.NativeDetail.CoverSurface = core.CreamCeramicCover
	color.TemplateSnapshot.NativeDetail.Direction = nil
	f.exec(t, "UPDATE creative_items SET template_snapshot=? WHERE id=?", core.JS(color.TemplateSnapshot), color.ID)
	latest, err := f.a.template(ctx, color.TemplateKey)
	if err != nil {
		t.Fatal(err)
	}
	latest.Version++
	latest.Prompt = "Use the newer photography direction for this test."
	if err = f.a.storeTemplate(ctx, latest, 1); err != nil {
		t.Fatal(err)
	}
	redraw := func(id int64, options core.Object) Item {
		t.Helper()
		result := f.request(t, "POST", itemPath(id, "redraw"), options, 202)
		if err := f.runJob(t, int64(number(result["job_id"]))); err != nil {
			t.Fatal(err)
		}
		current, err := f.a.currentItems(ctx, setID)
		if err != nil || current[colorIndex].OutputAssetID == 0 {
			t.Fatal("detail redraw did not finish", err)
		}
		return current[colorIndex]
	}
	ordinary := redraw(color.ID, core.Object{})
	if ordinary.TemplateVersion != color.TemplateVersion || ordinary.TemplateSnapshot.Prompt != color.TemplateSnapshot.Prompt ||
		ordinary.TemplateSnapshot.NativeDetail.Direction != nil ||
		ordinary.TemplateSnapshot.NativeDetail.CoverSurface != core.CreamCeramicCover {
		t.Fatal("regular redraw did not preserve the frozen template")
	}
	revised := redraw(ordinary.ID, core.Object{"refresh_template": true})
	historical, err := f.a.item(ctx, ordinary.ID)
	frozen := *color.TemplateSnapshot.NativeDetail
	frozen.CoverSurface, frozen.Direction = "", nativeDetailDirection(color)
	if err != nil || !historical.Superseded || historical.TemplateVersion != color.TemplateVersion ||
		historical.TemplateSnapshot.NativeDetail.Direction != nil ||
		revised.TemplateVersion != latest.Version || revised.TemplateSnapshot.Prompt != latest.Prompt ||
		revised.TemplateSnapshot.DisplayOrder != color.TemplateSnapshot.DisplayOrder || !slices.Equal(revised.Texts, color.Texts) ||
		core.JS(revised.TemplateSnapshot.NativeDetail) != core.JS(frozen) || calls.Load() != 8 {
		t.Fatal("template refresh did not preserve the item history or frozen inputs", err)
	}
}

func TestEditorialDirectionsRejectRepeatedCompositionOrPropWithinGroup(t *testing.T) {
	items := make([]Item, 0, len(ivoryDetailSlots)+1)
	for _, slot := range ivoryDetailSlots {
		item := Item{Slot: slot, TemplateSnapshot: Template{Kind: "detail", NativeDetail: &NativeDetailSnapshot{}}}
		item.TemplateSnapshot.NativeDetail.Direction = nativeDetailDirection(item)
		items = append(items, item)
	}
	items = append(items, Item{TemplateSnapshot: Template{NativeDetail: &NativeDetailSnapshot{CoverSurface: core.CreamCeramicCover}}})
	if err := validateEditorialDirections(items); err != nil {
		t.Fatal("distinct directions, multiple prop-free pages and legacy snapshots must coexist", err)
	}
	first := items[0].TemplateSnapshot.NativeDetail.Direction
	items = append(items, Item{TemplateSnapshot: Template{Kind: "main", MainVisual: &MainVisualSnapshot{Direction: first}}})
	if err := validateEditorialDirections(items); err != nil {
		t.Fatal("a prop or composition may appear in both main and detail groups", err)
	}
	second := items[1].TemplateSnapshot.NativeDetail.Direction
	second.Prop = first.Prop
	if err := validateEditorialDirections(items); err == nil {
		t.Fatal("repeated main supporting objects passed planning")
	}
	second.Prop = ""
	second.Composition = first.Composition
	if err := validateEditorialDirections(items); err == nil {
		t.Fatal("repeated primary composition passed planning")
	}
}

func TestIvoryStudPlanRequiresConfirmedPearlStuds(t *testing.T) {
	plan := PlanConfig{MainVisual: &core.MainVisualPlan{Style: "ivory_editorial"}}
	product := core.Product{Category: &core.Category{Key: "pearl"}, Info: core.Object{}}
	for style, want := range map[string]bool{"耳钉": true, "单珠耳钉": true, "耳釘": true, "pearl stud earrings": true, "耳环": false, "耳夹": false, "项链": false, "": false} {
		product.Info["style"] = style
		if got := ivoryStudPlan(product, plan); got != want {
			t.Errorf("style %q eligible = %v, want %v", style, got, want)
		}
	}
	product.Info["style"] = "耳钉"
	product.Category.Key = "crystal"
	if ivoryStudPlan(product, plan) {
		t.Fatal("the pearl-stud plans must not apply to other categories")
	}
}
