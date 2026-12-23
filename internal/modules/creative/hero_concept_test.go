package creative

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/localcodex"
)

func TestHeroConceptKeepsReferencesAndUsesOneGeneration(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	ctx := context.Background()
	_, planned, _ := heroTestItems(t, f)
	tpl := planned[0].TemplateSnapshot
	tpl.HeroDesign, tpl.Photography = nil, nil
	tpl.StyleRefs = []string{"unavailable-style.png"} // Must not be read by a concept shot.
	if err := f.a.storeTemplate(ctx, tpl, 1); err != nil {
		t.Fatal(err)
	}
	closeUp := f.scalar(t, "SELECT min(id) FROM assets WHERE product_id=?", f.productID)
	f.exec(t, "UPDATE assets SET code='A2' WHERE id=?", closeUp)
	group := f.source(t)
	colors := []string{"白", "粉", "紫"}
	bindings := []skuInput{}
	for _, c := range colors {
		bindings = append(bindings, skuInput{Name: c, AssetID: group})
	}
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{
		"style": "耳钉", "colors": colors, "size": "6-8", "color_variants": bindings,
		"image_reference_ids": []int64{int64(closeUp), group},
	}), f.productID)
	f.settings(t, core.Object{"max_auto_redraw": 2})
	data, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1536)))
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	var calls atomic.Int64
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch {
		case r.URL.Path == "/v1/image":
			calls.Add(1)
			if len(req.References) != 2 {
				t.Errorf("style or scene reference replaced the original references: %d", len(req.References))
			}
			core.WriteJSON(w, 200, core.Object{"png": encoded})
		case strings.Contains(req.Prompt, "TEST_OCR"):
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		default:
			review := passingReview()
			review.Checks["product"], review.Score = "fail", 30
			core.WriteJSON(w, 200, core.Object{"json": review})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "test-token"
	scene, _ := fixtureScenePlate(t, f, tpl.GenSize)
	for _, tc := range []struct {
		key, display string
		visible      []string
		references   []int64
	}{
		{"ivory_paper", "single", []string{"白"}, []int64{int64(closeUp), group}},
		{"champagne_satin", "all", colors, []int64{group, int64(closeUp)}},
		{"mist_blue", "all", colors, []int64{group, int64(closeUp)}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			before := calls.Load()
			result := f.request(t, "POST", fmt.Sprintf("/api/listings/%d/creative", f.listingID), core.Object{
				"parts":  []string{"main"},
				"params": Params{SelectedTemplates: []string{tpl.Key}, HeroConcept: tc.key, HeroColor: "白"},
			}, 202)
			setID := int64(number(result["set"].(map[string]any)["id"]))
			jobID := int64(number(result["jobs"].([]any)[0].(map[string]any)["id"]))
			f.exec(t, "UPDATE creative_items SET scene_snapshot=? WHERE set_id=?", core.JS(scene), setID)
			if err := f.runJob(t, jobID); err != nil {
				t.Fatal(err)
			}
			set, err := f.a.set(ctx, setID)
			if err != nil || set.ImagesUsed != 1 || set.Params.AIProvider != "codex" || set.Params.HeroConcept != tc.key || calls.Load() != before+1 {
				t.Fatalf("concept should make one local Codex image, including on failed review: %+v, %v", set, err)
			}
			items, err := f.a.currentItems(ctx, setID)
			if err != nil || len(items) != 1 {
				t.Fatal(items, err)
			}
			item := items[0]
			design := item.TemplateSnapshot.HeroDesign
			if item.OutputAssetID == 0 || item.Route != "manual" || item.Human != "" || item.Attempt != 1 || item.ReviewA.Checks["product"] != "fail" || item.Hard.ScenePlate == nil || item.Hard.ScenePlate.Applied {
				t.Fatalf("failed review must stay available for human review: %+v", item)
			}
			if design == nil || design.Version != 3 || design.Concept != tc.key || design.Display != tc.display || !slices.Equal(design.VisibleColors, tc.visible) || !slices.Equal(item.SourceAssetIDs, tc.references) || len(item.Texts) != 1 || item.Texts[0].Text != "三色可选" {
				t.Fatalf("incorrect frozen scope or inputs: %+v, %v", design, item.SourceAssetIDs)
			}
			if tc.key == "ivory_paper" {
				job := f.request(t, "POST", itemPath(item.ID, "hero-layout"), core.Object{"layout": "band"}, 202)
				if err := f.runJob(t, int64(number(job["job_id"]))); err != nil {
					t.Fatal(err)
				}
				next, err := f.a.currentItems(ctx, setID)
				frozen := *design
				frozen.Layout = "band"
				if err != nil || len(next) != 1 || core.JS(next[0].TemplateSnapshot.HeroDesign) != core.JS(frozen) || calls.Load() != before+1 {
					t.Fatalf("re-layout changed the concept or generated again: %+v, %v", next, err)
				}
				old, err := f.a.item(ctx, item.ID)
				if err != nil || !old.Superseded || core.JS(old.TemplateSnapshot.HeroDesign) != core.JS(design) {
					t.Fatalf("previous layout not preserved: %+v, %v", old, err)
				}
			}
		})
	}
	if f.fake.images.Load() != 0 {
		t.Fatal("concept fell back to the API")
	}
}
