package creative

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func TestUnknownSizeClearsGuessedNumbersButKeepsBodyIssue(t *testing.T) {
	f := newFixture(t)
	r := Review{Checks: map[string]string{"size": "fail", "body": "fail"}, SizeMM: []float64{15}, Issues: []Issue{{Check: "size", Reason: "估约15mm"}, {Check: "body", Reason: "颈部过长"}}}
	f.a.checkProductSize(&r, Item{}, Params{}, core.Product{Info: core.Object{}})
	if r.Checks["size"] != "unsure" || len(r.SizeMM) != 0 || len(r.Issues) != 1 || r.Issues[0].Check != "body" || r.Checks["body"] != "fail" {
		t.Fatal(r)
	}
	product := core.Product{Category: &core.Category{Attrs: []core.CategoryAttr{{Key: "size", Label: "珠径", Unit: "mm"}}}, Info: core.Object{"size": "0.8–1 cm"}}
	r.SizeMM, r.Checks["size"] = []float64{9}, "pass"
	f.a.checkProductSize(&r, Item{}, Params{}, product)
	if r.Checks["size"] != "pass" {
		t.Fatal(r)
	}
	r.SizeMM = []float64{15}
	f.a.checkProductSize(&r, Item{}, Params{}, product)
	if r.Checks["size"] != "fail" {
		t.Fatal(r)
	}
	// 已知吊坠长宽不适合珠径公式，仍需保留可见的比例问题。
	product.Info["size"] = "12×8 mm"
	r.Issues = []Issue{{Check: "size", Reason: "吊坠比例与已知长宽不符"}}
	f.a.checkProductSize(&r, Item{}, Params{}, product)
	if r.Checks["size"] != "fail" || len(r.Issues) != 1 || len(r.SizeMM) != 0 {
		t.Fatal(r)
	}
}

func TestDiameterUnitsAndGenericProducts(t *testing.T) {
	cat := &core.Category{Attrs: []core.CategoryAttr{{Key: "size", Label: "珠径", Unit: "mm"}}}
	for _, test := range []struct {
		raw    string
		lo, hi float64
		ok     bool
	}{
		{"0.8cm", 8, 8, true}, {"8–10 mm", 8, 10, true}, {"0.8 cm–10 mm", 8, 10, true}, {"待确认", 0, 0, false}, {"8×10 mm", 0, 0, false}, {"8 / 10", 0, 0, false},
	} {
		p := core.Product{Category: cat, Info: core.Object{"size": test.raw}}
		lo, hi, ok := beadDiameter(p)
		if ok != test.ok || (ok && (lo != test.lo || hi != test.hi)) {
			t.Fatal(test, lo, hi, ok)
		}
	}
	p := core.Product{Category: &core.Category{Attrs: []core.CategoryAttr{{Key: "size", Label: "容量", Unit: "ml"}}}, Info: core.Object{"size": "8"}}
	if en, _ := beadScale(p); en != "" {
		t.Fatal("generic size interpreted as bead diameter", en)
	}
	for _, value := range []string{"待确认", "0.8cm", "8毫米"} {
		if got := factUnit(value, "mm"); got != value {
			t.Fatal(got)
		}
	}
}

func TestCriticalFactsAreNeverTruncatedToTemplateLimit(t *testing.T) {
	tpl := testTemplate("redraw")
	tpl.Texts = []TextSpec{{Key: "size", From: "literal:珠径 8–10 mm", Max: 4}, {Key: "metal", From: "literal:925 银针", Max: 3}}
	texts := makeTexts(tpl, core.Product{}, 1, nil)
	if len(texts) != 2 || texts[0].Text != "珠径 8–10 mm" || texts[1].Text != "925 银针" || !texts[0].Critical || !texts[1].Critical {
		t.Fatal(texts)
	}
}

func TestPlanTemplateSceneAndMultipleModelsDriveNewSet(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.mainTemplates(t, nil)
	first, second := f.configureModel(t), f.configureModel(t)
	tpl := testTemplate("model")
	tpl.Key, tpl.Kind, tpl.Slot, tpl.Count = "plan_wear", "main", "main2", 2
	tpl.Wear = &Wear{Slot: "female_main", BodyPart: "ear", Framing: "half_body"}
	if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
		t.Fatal(err)
	}
	scene := f.request(t, "POST", "/api/scenes", core.Object{"name": "方案场景", "still": "中性桌面", "camera": "angle45", "brief": "留出商品位置"}, 201)["scene"].(map[string]any)
	f.request(t, "PATCH", fmt.Sprintf("/api/products/%d", f.productID), core.Object{"plan_overrides": core.Object{"template_set": core.Object{"main2": tpl.Key}, "models": core.Object{"female_main": []int64{first, second}}, "scene_id": scene["id"]}}, 200)
	created := f.request(t, "POST", fmt.Sprintf("/api/listings/%d/creative", f.listingID), core.Object{"parts": []string{"main"}}, 202)
	sid := int64(number(created["set"].(map[string]any)["id"]))
	items, _ := f.a.currentItems(context.Background(), sid)
	for _, item := range items {
		if item.SceneSnapshot.ID != int64(number(scene["id"])) || item.SceneSnapshot.Brief != "留出商品位置" || item.SceneSnapshot.Camera != "俯拍 45°" {
			t.Fatal(item.SceneSnapshot)
		}
		if item.Slot == "main2" && (item.TemplateKey != tpl.Key || item.ModelID != []int64{first, second}[item.Seq-1]) {
			t.Fatal(item)
		}
	}
	// A later plan change must affect the next set, not queued model selections.
	f.exec(t, "UPDATE products SET plan_overrides='{}' WHERE id=?", f.productID)
	jobID := int64(number(created["jobs"].([]any)[0].(map[string]any)["id"]))
	if err := f.runJob(t, jobID); err != nil {
		t.Fatal(err)
	}
	items, _ = f.a.currentItems(context.Background(), sid)
	for _, item := range items {
		if item.Slot == "main2" && item.ModelID != []int64{first, second}[item.Seq-1] {
			t.Fatal(item)
		}
	}
}

func TestWearShotsDifferAndDuplicatesRequireManualWithoutRetry(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.configureModel(t)
	tpl := testTemplate("model")
	tpl.Key, tpl.Slot, tpl.Count = "detail_wear", "d4", 2
	tpl.Wear = &Wear{Slot: "female_main", BodyPart: "ear", Framing: "half_body"}
	set, _ := f.makeSet(t, tpl, 2)
	if err := f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, _ := f.a.currentItems(context.Background(), set.ID)
	if !strings.Contains(items[0].Prompt, "complete face, both eyes") || !strings.Contains(items[1].Prompt, "tight ear detail") || !strings.Contains(items[1].Prompt, "three-quarter side view") {
		t.Fatal(items[0].Prompt, items[1].Prompt)
	}
	if tpl.Wear.Framing != "half_body" {
		t.Fatal("shared framing mutated")
	}
	f.fake.mu.Lock()
	inputs := append([]string{}, f.fake.reviewInputs...)
	f.fake.mu.Unlock()
	if len(inputs) != 4 || !strings.Contains(inputs[0], "complete face, both eyes") || !strings.Contains(inputs[2], "tight ear detail") || !strings.Contains(inputs[0], "generation_requirements") {
		t.Fatal("review did not receive actual shot requirements", inputs)
	}
	// The fake provider returns identical images. They must not be auto-retried.
	if items[1].Route != "manual" || !strings.Contains(strings.Join(items[1].RouteReasons, " "), "疑似重复") || f.fake.images.Load() != 2 {
		t.Fatal(items[1], f.fake.images.Load())
	}
}

func TestRetextFailurePreservesCurrentOutputAndOnlyTargetsOwnText(t *testing.T) {
	for _, failProvider := range []bool{false, true} {
		t.Run(fmt.Sprint(failProvider), func(t *testing.T) {
			f := newFixture(t)
			tpl := testTemplate("none")
			tpl.Texts = []TextSpec{{Key: "title", From: "literal:旧标题"}, {Key: "other", From: "literal:其他文字"}}
			f.fake.read = []OCRText{{Text: "旧标题", Box: []float64{0.1, 0.1, 0.3, 0.1}}, {Text: "其他文字", Box: []float64{0.1, 0.6, 0.3, 0.1}}}
			set, _ := f.makeSet(t, tpl, 1)
			if err := f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
				t.Fatal(err)
			}
			before, _ := f.a.currentItems(context.Background(), set.ID)
			if failProvider {
				f.fake.failImageFrom.Store(2)
				f.fake.failImage.Store(20)
			}
			job := f.request(t, "POST", itemPath(before[0].ID, "retext"), core.Object{"key": "title", "text": "新标题"}, 202)
			if err := f.runJob(t, int64(number(job["job_id"]))); err == nil {
				t.Fatal("failed edit reported success")
			}
			after, _ := f.a.currentItems(context.Background(), set.ID)
			if len(after) != 1 || after[0].ID != before[0].ID || after[0].OutputAssetID != before[0].OutputAssetID || f.scalar(t, "SELECT stale FROM assets WHERE id=?", before[0].OutputAssetID) != 0 {
				t.Fatal(after)
			}
		})
	}
}

func TestTrialUsesSparseDetailFallbackAndWearChangesBumpVersion(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	tpl := testTemplate("pixel_lock")
	tpl.Key, tpl.Slot, tpl.PhotoCodes = "sparse_macro", "d3", []string{"B2"}
	if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
		t.Fatal(err)
	}
	created := f.request(t, "POST", "/api/creative/templates/"+tpl.Key+"/trial", core.Object{"listing_id": f.listingID}, 202)
	item, err := f.a.item(context.Background(), int64(number(created["item_id"])))
	if err != nil || !item.TemplateSnapshot.Inferred || item.ProductMode != "redraw" {
		t.Fatal(item, err)
	}
	f.request(t, "PATCH", "/api/creative/templates/"+tpl.Key, core.Object{"count": 2}, 200)
	got, _ := f.a.template(context.Background(), tpl.Key)
	if got.Version != tpl.Version+1 {
		t.Fatal(got.Version)
	}
}

func TestNonWearableSkipsAutoModelBeforeGeneration(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	f.configureModel(t)
	tpl := testTemplate("model")
	tpl.Wear = &Wear{Slot: "female_main", BodyPart: "auto", Framing: "half_body"}
	f.mainTemplates(t, map[string]Template{"main2": tpl})
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{"style": "保温杯"}), f.productID)
	created := f.request(t, "POST", fmt.Sprintf("/api/listings/%d/creative", f.listingID), core.Object{"parts": []string{"main"}, "params": Params{SkipMissing: true}}, 202)
	set, _ := typed[Set](created["set"])
	if len(set.Params.Skipped) != 1 || set.Params.Skipped[0].Slot != "main2" || set.TemplateKeys["main2"] != "" || f.fake.images.Load() != 0 {
		t.Fatal(set)
	}
}

func TestOtherCategoryDoesNotRequireJewelryAuthenticityTemplate(t *testing.T) {
	f := newFixture(t)
	for n := 1; n <= 9; n++ {
		tpl := testTemplate("none")
		tpl.Key, tpl.Slot = fmt.Sprintf("detail%d", n), fmt.Sprintf("d%d", n)
		if n == 2 {
			tpl.Categories = []string{"pearl", "crystal"}
		}
		if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
			t.Fatal(err)
		}
	}
	product, _ := f.a.PipelineProduct(f.listingID)
	product.Category = &core.Category{Key: "household"}
	templates, err := f.a.selectTemplates(context.Background(), product, []string{"detail"}, Params{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range templates {
		if tpl.Slot == "d2" {
			t.Fatal("jewelry authenticity required for household product")
		}
	}
	if len(templates) != 8 {
		t.Fatal(len(templates))
	}
}
