package creative

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/localcodex"
)

func TestBrandModelIdentitySnapshotAndRepair(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	sourceID := f.source(t)
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	const originalProfile = "轻柔的下颌与自然笑意"
	const repairProfile = "自然饱满的脸颊与亲近的微笑"
	const laterProfile = "排队之后修改的档案"
	f.exec(t, `INSERT INTO shop_models(id,shop_id,name,description,created_by,created_at,updated_at)
		VALUES(2,1,'模特甲',?,1,?,?),(3,1,'模特乙','',1,?,?)`, originalProfile, core.Now(), core.Now(), core.Now(), core.Now())
	identity := image.NewNRGBA(image.Rect(0, 0, 64, 128))
	identity.SetNRGBA(32, 30, color.NRGBA{R: 220, A: 255})
	base := image.NewNRGBA(image.Rect(0, 0, 1024, 1536))
	base.SetNRGBA(511, 511, color.NRGBA{B: 255, A: 255})
	encode := func(im image.Image) []byte {
		t.Helper()
		data, err := pngBytes(im)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	modelDir := filepath.Join(f.c.Cfg.DataDir, "models", "2")
	if err := writePNG(modelDir, "ref.png", identity); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO model_references(id,model_id,body_part,source,file,orig_name,width,height,created_by,created_at)
		VALUES(2,2,'full_body','original','ref.png','ref.png',64,128,1,?),(3,3,'full_body','original','ref.png','ref.png',64,128,1,?)`, core.Now(), core.Now())
	f.request(t, "PUT", "/api/creative/shops/1/settings", core.Object{"models": core.Object{"female_main": 2}}, 200)
	_, _, oldRevision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.c.Cfg.PromptDir, "生图-品牌方案.md"), []byte("Plan the supplied frame."), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.c.Cfg.PromptDir, "生图-品牌画面.md"), []byte("Keep the composition."), 0600); err != nil {
		t.Fatal(err)
	}
	photos, err := f.a.Photos(f.productID)
	if err != nil || len(photos) != 1 {
		t.Fatalf("fixture photos: %v (%v)", photos, err)
	}
	original, err := f.a.sourceImage(photos[0])
	if err != nil {
		t.Fatal(err)
	}
	tpl := testTemplate("model")
	tpl.Wear = &Wear{Slot: "female_main", BodyPart: "ear", Framing: "half_body"}
	tpl.Photography = &Photography{Version: brandPlanVersion, Shot: "耳侧和脸颊近景"}
	frozenProfile := BrandPlanContext{Version: brandPlanVersion}
	var imageCalls atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch {
		case r.URL.Path == "/v1/image":
			var inputs []image.Image
			switch imageCalls.Add(1) {
			case 1:
				inputs = []image.Image{original, identity}
				if !strings.Contains(req.Prompt, originalProfile) || strings.Contains(req.Prompt, repairProfile) {
					t.Error("generation did not use the recommendation's frozen model profile")
				}
			case 2:
				inputs = []image.Image{base, identity, original}
				if !strings.Contains(req.Prompt, repairProfile) || strings.Contains(req.Prompt, laterProfile) || strings.Contains(req.Prompt, "final input is the shop") {
					t.Error("repair lost its frozen identity or used normal generation input roles")
				}
			default:
				t.Error("unexpected image generation")
			}
			if len(req.References) != len(inputs) || req.Mask != "" {
				t.Error("unexpected image input count or mask")
			} else {
				for i, input := range inputs {
					data, err := base64.StdEncoding.DecodeString(req.References[i])
					if err != nil || !bytes.Equal(data, encode(core.FitToSize(input, req.Size))) {
						t.Errorf("reference %d does not match the intended input: %v", i+1, err)
					}
				}
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(encode(base))})
		case strings.Contains(req.Prompt, "Plan the supplied frame."):
			if !bytes.Contains(req.Content, []byte(originalProfile)) {
				t.Error("brand planning did not receive the selected model profile")
			}
			choice := brandPlanChoice{Key: tpl.Key, Seq: 1, AssetIDs: []int64{sourceID},
				Direction: BrandDirection{Purpose: "佩戴示意", Composition: "耳侧和脸颊近景", Scene: "暖白柔光", Surface: "自然佩戴", CompositionFamily: "wearing_closeup"}}
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"images": []brandPlanChoice{choice}}})
		case strings.Contains(req.Prompt, "TEST_OCR"):
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		default:
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "fixture"
	rows := []recommendationItem{{TemplateKey: tpl.Key, Slot: tpl.Slot}}
	planned := Item{ListingID: f.listingID, Slot: tpl.Slot, Seq: 1, TemplateKey: tpl.Key, TemplateVersion: tpl.Version,
		TemplateSnapshot: tpl, ProductMode: "model", ModelID: 2, WearType: "earring"}
	planCtx := core.WithAIActor(ctx, core.AIActor{UserID: 1, Feature: "creative_recommend"})
	if err := f.a.recommendBrandImages(planCtx, product, frozenProfile, planned.SceneSnapshot, ShopSettings{}, rows, map[string][]Item{tpl.Key: {planned}}); err != nil {
		t.Fatal(err)
	}
	rec := &recommendationRecord{ID: 11, BrandContext: &frozenProfile, Items: rows}
	frozen := []Item{planned}
	if missing, err := f.a.applyBrandRecommendation(ctx, product, rec, frozen, Params{SelectedTemplates: []string{tpl.Key}}); err != nil || len(missing) != 0 {
		t.Fatalf("applying the recommendation: %v (%v)", missing, err)
	}
	f.request(t, "PATCH", "/api/models/2", core.Object{"description": repairProfile}, 200)
	_, _, currentRevision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil || currentRevision == oldRevision {
		t.Fatalf("updated model profile did not invalidate the old recommendation: %v", err)
	}
	set, items := f.makeSet(t, frozen[0].TemplateSnapshot, 1)
	f.exec(t, "UPDATE creative_items SET model_id=2,wear_type='earring' WHERE id=?", items[0].ID)
	if err := f.run(t, "creative.item", "creative_item", items[0].ID, 1, core.Object{"new": true}); err != nil {
		t.Fatal(err)
	}
	before, err := f.a.item(ctx, items[0].ID)
	if err != nil || before.OutputAssetID == 0 || before.TemplateSnapshot.BrandPlan.ModelDescription != originalProfile {
		t.Fatalf("initial brand model output did not retain its frozen profile: %+v (%v)", before, err)
	}
	legacy := before.TemplateSnapshot
	legacyPlan := *legacy.BrandPlan
	legacyPlan.ModelDescription = ""
	legacy.BrandPlan = &legacyPlan
	f.exec(t, "UPDATE creative_items SET template_snapshot=? WHERE id=?", core.JS(legacy), before.ID)
	endpoint := itemPath(before.ID, "redraw")
	request := core.Object{"repair_model_identity": true}
	f.exec(t, "UPDATE creative_items SET model_ref_ids='[3]' WHERE id=?", before.ID)
	f.request(t, "POST", endpoint, request, 409)
	f.exec(t, "UPDATE creative_items SET model_ref_ids='[2]',source_asset_ids='[999]' WHERE id=?", before.ID)
	f.request(t, "POST", endpoint, request, 409)
	f.exec(t, "UPDATE creative_items SET source_asset_ids=? WHERE id=?", core.JS([]int64{sourceID}), before.ID)
	f.exec(t, "UPDATE model_references SET deleted_at=? WHERE id=2", core.Now())
	f.request(t, "POST", endpoint, request, 404)
	f.exec(t, "UPDATE model_references SET deleted_at='' WHERE id=2")
	f.exec(t, "UPDATE shop_models SET archived=1 WHERE id=2")
	f.request(t, "POST", endpoint, request, 404)
	f.exec(t, "UPDATE shop_models SET archived=0 WHERE id=2")
	queued := f.request(t, "POST", endpoint, request, 202)
	changedIdentity := image.NewNRGBA(identity.Bounds())
	if err := writePNG(modelDir, "ref.png", changedIdentity); err != nil {
		t.Fatal(err)
	}
	if err := f.runJob(t, int64(number(queued["job_id"]))); err == nil || imageCalls.Load() != 1 {
		t.Fatalf("expected a changed reference to stop the queued correction: %v", err)
	}
	if err := writePNG(modelDir, "ref.png", identity); err != nil {
		t.Fatal(err)
	}
	queued = f.request(t, "POST", endpoint, request, 202)
	f.request(t, "PATCH", "/api/models/2", core.Object{"description": laterProfile}, 200)
	if err := f.runJob(t, int64(number(queued["job_id"]))); err != nil {
		t.Fatal(err)
	}
	after, err := f.a.currentItems(ctx, set.ID)
	if err != nil || len(after) != 1 || after[0].ID == before.ID || after[0].OutputAssetID == 0 || after[0].Route != "manual" ||
		after[0].TemplateSnapshot.BrandPlan.ModelDescription != repairProfile || imageCalls.Load() != 2 {
		t.Fatalf("expected one current edited item using the queued model profile: %+v (%v), %d image calls", after, err, imageCalls.Load())
	}
	historical, err := f.a.item(ctx, before.ID)
	if err != nil || !historical.Superseded || historical.OutputAssetID != before.OutputAssetID || historical.TemplateSnapshot.BrandPlan.ModelDescription != "" {
		t.Fatalf("old output or model snapshot was lost: %+v (%v)", historical, err)
	}
}
