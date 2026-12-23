package creative

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func TestWorkbenchRecommendationAndExplicitTemplates(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	home, err := f.c.CategoryByKey("home")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE products SET category_id=? WHERE id=?", home.ID, f.productID)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	calls := 0
	unknown := false
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/json" {
			t.Errorf("unexpected route %s", r.URL.Path)
		}
		var req struct {
			Content json.RawMessage `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		key := "workbench_hero"
		if unknown {
			key = "not_a_template"
		}
		core.WriteJSON(w, 200, core.Object{"json": core.Object{"items": []core.Object{{"template_key": key, "reason": "适合展示商品"}}}})
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL = bridge.URL
	f.c.Cfg.LocalCodexToken = "secret"
	f.c.Cfg.AIKey = ""
	ctx := context.Background()
	_, _, revision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	insert := func() int64 {
		res, err := f.c.DB.Exec("INSERT INTO creative_recommendations(listing_id,revision,status,created_at,updated_at) VALUES(?,?,'queued',?,?)", f.listingID, revision, core.Now(), core.Now())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	id := insert()
	job := core.Job{ID: 1, TargetID: id, UserID: 1, Kind: "creative.recommend", TargetType: "creative_recommendation"}
	if err = f.a.recommendExecute(ctx, job); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	row, err := f.a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE id=?", id)
	if err != nil || row.Status != "done" || len(row.Items) == 0 {
		t.Fatalf("%+v %v", row, err)
	}
	hero := false
	for _, it := range row.Items {
		if it.TemplateKey == "workbench_hero" {
			hero = it.Recommended && it.Available && len(it.SourceAssetIDs) == 1
		}
	}
	if !hero {
		t.Fatalf("hero unavailable: %+v", row.Items)
	}
	params := Params{SelectedTemplates: []string{"workbench_hero", "workbench_scene", "workbench_spec", "workbench_pack"}, RecommendationID: id, AIProvider: "codex", SkipMissing: true}
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"image_brief": "白色收纳盒"}), f.productID)
	if _, err = f.a.startSet(ctx, f.listingID, 1, []string{"main", "detail"}, params, ""); err == nil || !strings.Contains(err.Error(), "变更") {
		t.Fatalf("stale recommendation accepted: %v", err)
	}
	params.RecommendationID = 0
	result, err := f.a.startSet(ctx, f.listingID, 1, []string{"main", "detail"}, params, "")
	if err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(ctx, result.SetID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || len(result.Missing) != 2 {
		t.Fatalf("items=%+v missing=%+v", items, result.Missing)
	}
	for _, item := range items {
		if item.TemplateKey != "workbench_hero" && item.TemplateKey != "workbench_scene" {
			t.Fatal(item.TemplateKey)
		}
		if strings.Contains(item.TemplateSnapshot.Photography.Shot, "jewelry") {
			t.Fatal("jewelry default in generic prompt")
		}
	}
	_, _, revision, err = f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	unknown = true
	bad := insert()
	job.TargetID = bad
	if err = f.a.recommendExecute(ctx, job); err == nil {
		t.Fatal("unknown template accepted")
	}
	row, err = f.a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE id=?", bad)
	if err != nil || row.Status != "failed" {
		t.Fatalf("%+v %v", row, err)
	}
}
func TestWorkbenchEmptyAndInProgressRecommendation(t *testing.T) {
	f := newFixture(t)
	path := fmt.Sprintf("/api/listings/%d/content-plan", f.listingID)
	empty := f.request(t, "GET", path, nil, 200)
	if empty["recommendation"] != nil || empty["stale"] != false {
		t.Fatalf("%v", empty)
	}
	f.source(t)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	_, _, rev, err := f.a.recommendationSnapshot(context.Background(), f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.c.DB.Exec("INSERT INTO creative_recommendations(listing_id,revision,status,created_at,updated_at) VALUES(?,?,'running',?,?)", f.listingID, rev, core.Now(), core.Now())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	res, err = f.c.DB.Exec("INSERT INTO jobs(kind,target_type,target_id,user_id,status,created_at,steps) VALUES('creative.recommend','creative_recommendation',?,1,'running',?,'')", id, core.Now())
	if err != nil {
		t.Fatal(err)
	}
	jobID, _ := res.LastInsertId()
	f.exec(t, "UPDATE creative_recommendations SET job_id=? WHERE id=?", jobID, id)
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"image_brief": "资料已更改"}), f.productID)
	f.request(t, "POST", path, core.Object{}, 409)
	f.exec(t, "UPDATE jobs SET status='failed' WHERE id=?", jobID)
	view := f.request(t, "GET", path, nil, 200)
	record := view["recommendation"].(map[string]any)
	if record["status"] != "failed" || view["stale"] != true {
		t.Fatalf("%v", view)
	}
}
func TestWorkbenchJewelryUsesDedicatedTemplates(t *testing.T) {
	f := newFixture(t)
	assetID := f.source(t)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	product.Info["color_variants"] = []core.Object{{"name": "白", "asset_id": assetID}}
	templates, _, err := f.a.workbenchTemplates(ctx, product)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"main1": "main_hero_stone", "main2": "main_wear", "main3": "main_detail_macro", "main4": "main_size_ruler", "main5": "main_spec", "sku": "main_sku", "d1": "detail_hero_vertical", "d2": "detail_real_pearl", "d3": "detail_macro", "d4": "detail_wear", "d5": "detail_size", "d7": "detail_pack", "d8": "detail_care"}
	bySlot := map[string]Template{}
	for _, tpl := range templates {
		bySlot[tpl.Slot] = tpl
	}
	for slot, key := range expected {
		if bySlot[slot].Key != key {
			t.Errorf("%s: got %s, want %s", slot, bySlot[slot].Key, key)
		}
	}
	selectedKeys := []string{"main_wear", "main_detail_macro", "main_size_ruler", "main_spec", "main_sku"}
	selected := make([]Template, 0, len(selectedKeys))
	for _, key := range selectedKeys {
		for _, tpl := range templates {
			if tpl.Key == key {
				selected = append(selected, tpl)
			}
		}
	}
	params := Params{SelectedTemplates: selectedKeys, SkipMissing: true}
	items := planItems(0, f.listingID, 1, selected, params, product)
	scene, err := f.a.workbenchScene(ctx, product, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.a.prepareSetItems(ctx, product, items, &params, scene); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		switch item.Slot {
		case "main2":
			if item.ProductMode != "model" || item.TemplateSnapshot.Photography == nil || item.TemplateSnapshot.Photography.Shot == "" {
				t.Errorf("wearing shot not prepared: %+v", item)
			}
		case "main3":
			prompt, promptErr := f.a.generationPrompt(&item, product, params)
			if promptErr != nil {
				t.Fatal(promptErr)
			}
			if item.ProductMode != "redraw" || !item.TemplateSnapshot.Inferred || !strings.Contains(prompt, "tightly cropped MACRO DETAIL") || strings.Contains(prompt, "A clear luxury boutique product overview") {
				t.Errorf("macro prompt was replaced by overview: %s", prompt)
			}
		case "main4":
			prompt, promptErr := f.a.generationPrompt(&item, product, params)
			if promptErr != nil {
				t.Fatal(promptErr)
			}
			if item.ProductMode != "redraw" || !item.TemplateSnapshot.Inferred || !strings.Contains(prompt, "尺寸：8mm") || strings.Contains(prompt, "A clear luxury boutique product overview") {
				t.Errorf("size prompt was replaced by overview: %s", prompt)
			}
		}
	}
	hero, err := f.a.selectTemplates(ctx, product, []string{"detail"}, Params{SelectedTemplates: []string{"detail_hero_vertical"}, HeroStyle: "album"})
	if err != nil || len(hero) != 1 || hero[0].Key != "detail_hero_album" {
		t.Fatalf("hero style not applied: %+v, %v", hero, err)
	}
}

func TestWorkbenchFullGroupColorsAndShopTheme(t *testing.T) {
	f := newFixture(t)
	first := f.source(t)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	home, err := f.c.CategoryByKey("home")
	if err != nil {
		t.Fatal(err)
	}
	colors := []core.Object{{"name": "白", "asset_id": first}, {"name": "粉", "asset_id": first}, {"name": "紫", "asset_id": int64(0)}}
	f.exec(t, "UPDATE products SET category_id=?,info=? WHERE id=?", home.ID, core.JS(core.Object{"image_brief": "多色收纳盒", "color_variants": colors}), f.productID)
	custom := testTemplate("redraw")
	custom.Key = "shop_main2"
	custom.Kind = "main"
	custom.Slot = "main2"
	custom.Name = "店铺主图"
	custom.Prompt = "SHOP_STYLE"
	custom.StyleRefs = []string{"店铺风格.png"}
	if err = f.a.storeTemplate(context.Background(), custom, 1); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO creative_shop_settings(shop_id,template_set,main_ratios,detail_width,updated_at) VALUES(1,?,?,650,?)", core.JS(core.Object{"main2": custom.Key}), core.JS([]string{"3x4"}), core.Now())
	scene := f.request(t, "POST", "/api/scenes", core.Object{"name": "家居空间", "still": "木桌和自然光"}, 201)["scene"].(map[string]any)
	f.exec(t, "INSERT INTO scene_bindings(target_type,target_id,scene_id,updated_by,updated_at) VALUES('shop',1,?,1,?)", int64(number(scene["id"])), core.Now())
	ctx := context.Background()
	product, templates, revision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	if len(templates) != 15 {
		t.Fatalf("templates=%d", len(templates))
	}
	outputs := map[string]string{}
	for _, size := range []string{"1024x1024", "1024x1536"} {
		w, h := imageSize(size)
		data, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, w, h)))
		if err != nil {
			t.Fatal(err)
		}
		outputs[size] = base64.StdEncoding.EncodeToString(data)
	}
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Size       string   `json:"size"`
			Prompt     string   `json:"prompt"`
			References []string `json:"references"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/v1/image" {
			if len(req.References) > 3 || (strings.Contains(req.Prompt, "SHOP_STYLE") && len(req.References) != 2) {
				t.Errorf("unexpected references for %s: %d", req.Size, len(req.References))
			}
			core.WriteJSON(w, 200, core.Object{"png": outputs[req.Size]})
			return
		}
		var answer any = passingReview()
		if strings.Contains(req.Prompt, "候选模板") {
			answer = core.Object{"items": []core.Object{{"template_key": "workbench_hero", "reason": "首图"}}}
		} else if strings.Contains(req.Prompt, "TEST_OCR") {
			answer = core.Object{"texts": []OCRText{}}
		}
		core.WriteJSON(w, 200, core.Object{"json": answer})
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL = bridge.URL
	f.c.Cfg.LocalCodexToken = "secret"
	res, err := f.c.DB.Exec("INSERT INTO creative_recommendations(listing_id,revision,status,created_at,updated_at) VALUES(?,?,'queued',?,?)", f.listingID, revision, core.Now(), core.Now())
	if err != nil {
		t.Fatal(err)
	}
	recID, _ := res.LastInsertId()
	if err = f.a.recommendExecute(ctx, core.Job{ID: 1, TargetID: recID, UserID: 1, Kind: "creative.recommend"}); err != nil {
		t.Fatal(err)
	}
	rec, err := f.a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE id=?", recID)
	if err != nil {
		t.Fatal(err)
	}
	mainRecommended, skuFound, detailsRecommended := 0, false, 0
	for _, candidate := range rec.Items {
		if candidate.Group == "main" && candidate.Recommended {
			mainRecommended++
		}
		if candidate.Group == "detail" && candidate.Recommended {
			detailsRecommended++
		}
		if candidate.Group == "sku" {
			skuFound = candidate.Recommended && candidate.Count == 2 && candidate.TotalCount == 3 && len(candidate.Variants) == 3 && !candidate.Variants[2].Available
		}
	}
	if mainRecommended != 5 || detailsRecommended < 3 || !skuFound {
		t.Fatalf("bad group recommendation: %+v", rec.Items)
	}
	// Each color expands separately, and the same manually bound photo is allowed.
	fullColors := []core.Object{{"name": "白", "asset_id": first}, {"name": "粉", "asset_id": first}, {"name": "紫", "asset_id": first}}
	product.Info["color_variants"] = fullColors
	var skuTemplate Template
	for _, tpl := range templates {
		if tpl.Slot == "sku" {
			skuTemplate = tpl
		}
	}
	three := planItems(0, f.listingID, 1, []Template{skuTemplate}, Params{SelectedTemplates: []string{skuTemplate.Key}}, product)
	if err = f.a.prepareSKU(product, three); err != nil {
		t.Fatal(err)
	}
	missing, err := f.a.preflight(ctx, product, three)
	if err != nil || len(three) != 3 || len(missing) != 0 {
		t.Fatalf("three colors: items=%+v missing=%+v err=%v", three, missing, err)
	}
	for _, item := range three {
		if item.TemplateSnapshot.SKUReference == nil || !item.TemplateSnapshot.SKUReference.Shared || !slices.Contains(f.a.forced(ctx, item), "多色共用原图，请人工核对目标颜色") {
			t.Errorf("shared SKU must require human review: %+v", item)
		}
	}
	product.Info["color_variants"] = colors
	_, sources, err := f.a.workbenchTemplates(ctx, product)
	if err != nil || sources[custom.Key] != "shop" {
		t.Fatalf("sources=%v err=%v", sources, err)
	}
	theme, err := f.a.workbenchTheme(ctx, product)
	if err != nil || theme["scene_name"] != "家居空间" {
		t.Fatalf("theme=%v err=%v", theme, err)
	}
	keys := []string{}
	for _, tpl := range templates {
		keys = append(keys, tpl.Key)
	}
	result, err := f.a.startSet(ctx, f.listingID, 1, []string{"main", "detail"}, Params{SelectedTemplates: keys, RecommendationID: recID, SkipMissing: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	set, err := f.a.set(ctx, result.SetID)
	if err != nil || set.Params.ExportSettings == nil || set.Params.AIProvider != "codex" {
		t.Fatalf("set=%+v err=%v", set, err)
	}
	items, err := f.a.currentItems(ctx, result.SetID)
	if err != nil {
		t.Fatal(err)
	}
	main, sku, detail := 0, 0, 0
	var firstSKU Item
	for _, item := range items {
		if strings.HasPrefix(item.Slot, "main") {
			main++
		}
		if item.Slot == "sku" {
			sku++
			firstSKU = item
		}
		if strings.HasPrefix(item.Slot, "d") {
			detail++
		}
		if item.Slot == "main2" && (item.TemplateKey != custom.Key || item.TemplateSnapshot.Prompt != "SHOP_STYLE" || len(item.TemplateSnapshot.StyleRefs) != 1 || item.SceneSnapshot.Name != "家居空间") {
			t.Fatalf("lost shop theme: %+v", item)
		}
	}
	if main != 5 || sku != 2 || detail < 3 {
		t.Fatalf("main=%d sku=%d detail=%d missing=%+v", main, sku, detail, result.Missing)
	}
	found := false
	for _, missing := range result.Missing {
		if strings.Contains(missing.Reason, "紫") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing color not reported: %+v", result.Missing)
	}
	// Replacing the live SKU names must not alter the frozen color or export name.
	originalName := firstSKU.TemplateSnapshot.SKUReference.Name
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"color_variants": []core.Object{{"name": "更改", "asset_id": first}}}), f.productID)
	updated, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exportPath(firstSKU, firstSKU.TemplateSnapshot.Export[0], updated, 1024, 1024), originalName) {
		t.Fatal("export name read changed color")
	}
	if _, err = f.a.selectedItemPhotos(updated, firstSKU); err != nil {
		t.Fatal(err)
	}
	t.Run("generate-review-export", func(t *testing.T) {
		requireDetailChrome(t, f)
		f.c.Cfg.TemplateDir = t.TempDir()
		if err := writePNG(filepath.Join(f.c.Cfg.TemplateDir, "生图模板"), "店铺风格.png", image.NewNRGBA(image.Rect(0, 0, 24, 24))); err != nil {
			t.Fatal(err)
		}
		f.exec(t, "UPDATE creative_shop_settings SET main_ratios='[\"1x1\"]', detail_width=700 WHERE shop_id=1")
		if err := f.runJob(t, result.JobID); err != nil {
			t.Fatal(err)
		}
		var detailJob int64
		if err := f.c.DB.QueryRow("SELECT id FROM jobs WHERE kind='creative.detail' AND target_id=?", result.SetID).Scan(&detailJob); err != nil {
			t.Fatal(err)
		}
		if err := f.runJob(t, detailJob); err != nil {
			t.Fatal(err)
		}
		generated, err := f.a.currentItems(ctx, result.SetID)
		if err != nil || len(generated) != len(items) {
			t.Fatalf("generated %d, expected %d: %v", len(generated), len(items), err)
		}
		for _, item := range generated {
			if item.OutputAssetID == 0 {
				t.Fatalf("%s %d did not generate: %s", item.Slot, item.Seq, item.Error)
			}
			f.request(t, "POST", itemPath(item.ID, "judge"), core.Object{"verdict": "pass"}, 200)
		}
		generated, err = f.a.currentItems(ctx, result.SetID)
		if err != nil {
			t.Fatal(err)
		}
		if missing := exportMissing(set, generated, f.a.settings()); len(missing) != 0 {
			t.Fatal(missing)
		}
		files, _, err := f.a.makeExport(ctx, set, generated)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"SKU/01-白.jpg", "SKU/02-粉.jpg", "主图/3x4_750x1000/02.jpg", "详情页/650/01.jpg", "本次略过的项目.txt"} {
			if len(files[name]) == 0 {
				t.Fatalf("missing export file %s", name)
			}
		}
	})
	if err = os.WriteFile(filepath.Join(f.c.Dir(f.productID), "原图", "source.png"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = f.a.selectedItemPhotos(updated, firstSKU); err == nil {
		t.Fatal("changed color reference accepted")
	}
	sizes := exportSizes(items[0], *set.Params.ExportSettings)
	if len(sizes) == 0 {
		t.Fatal("missing frozen export sizes")
	}
}
