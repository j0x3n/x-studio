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
	"sync/atomic"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/localcodex"
)

func TestAdaptiveHomePlanFreezesEditedFrames(t *testing.T) {
	f := newFixture(t)
	selected := f.source(t)
	f.exec(t, `INSERT INTO assets(product_id,file,orig_name,width,height,code,created_by,created_at)
		SELECT product_id,file,'未选中的原图',width,height,'A2',created_by,created_at FROM assets WHERE id=?`, selected)
	home, err := f.c.CategoryByKey("home")
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE products SET category_id=?,name=?,info=? WHERE id=?", home.ID, "棉麻收纳盒", core.JS(core.Object{
		"image_brief":         "暖白收纳盒，方形开口",
		"image_reference_ids": []int64{selected},
	}), f.productID)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	f.c.Cfg.PromptDir = filepath.Join("..", "..", "..", "prompts")
	if err = f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE creative_templates SET count=2 WHERE key='workbench_scene'")
	packSpec := geometry.Spec{Shape: "hinged_box", SizeCM: geometry.Size{W: 10, D: 8, H: 3}, LidAngle: 100}
	packImage, err := geometry.Render([]geometry.Instance{{Spec: packSpec}}, geometry.DefaultCamera(packSpec), 256, 256)
	if err != nil {
		t.Fatal(err)
	}
	propDir := filepath.Join(f.c.Cfg.DataDir, "props")
	propFile := "40/model.png"
	if err = writePNG(propDir, propFile, packImage); err != nil {
		t.Fatal(err)
	}
	model := core.Object{"version": 1, "spec": packSpec, "source": "description", "size_basis": "provided", "confirmed_at": core.Now()}
	f.exec(t, `INSERT INTO props(id,name,kind,description,size_cm,model_json,created_by,created_at,updated_at)
		VALUES(40,'已锁定包装盒','container','翻盖盒',?,?,1,?,?)`, core.JS(packSpec.SizeCM), core.JS(model), core.Now(), core.Now())
	f.exec(t, `INSERT INTO prop_refs(id,prop_id,view,source,status,file,width,height,created_by,created_at)
		VALUES(41,40,'main','model','locked',?,256,256,1,?)`, filepath.Join(propDir, propFile), core.Now())
	f.exec(t, "UPDATE products SET plan_overrides=? WHERE id=?", core.JS(core.Object{"packaging_prop_id": 40}), f.productID)

	var calls atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req localcodex.Request
		if r.URL.Path != "/v1/json" || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("expected a vision planning request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var input struct {
			Originals []struct {
				ID        int64 `json:"asset_id"`
				Reference int   `json:"reference_number"`
			} `json:"actual_originals"`
			Candidates []struct {
				Key         string                  `json:"template_key"`
				Seq         int                     `json:"seq"`
				Mode        string                  `json:"mode"`
				SourceCount *brandSourceAssetCount  `json:"source_asset_count"`
				Facts       map[string]ExpectedText `json:"fact_options"`
			} `json:"candidates"`
		}
		if json.Unmarshal(req.Content, &input) != nil || len(input.Originals) != 1 || input.Originals[0].ID != selected || input.Originals[0].Reference != 1 || len(req.References) != 1 {
			t.Errorf("planning did not use only the selected current product photo: %+v", input.Originals)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, decodeErr := base64.StdEncoding.DecodeString(req.References[0])
		config, kind, imageErr := image.DecodeConfig(bytes.NewReader(data))
		if decodeErr != nil || imageErr != nil || kind != "png" || config.Width != 160 || config.Height != 120 {
			t.Errorf("planning did not send the selected image: %v %s (%v, %v)", config, kind, decodeErr, imageErr)
		}
		choices := []brandPlanChoice{}
		for _, candidate := range input.Candidates {
			wantCount := brandSourceCount(candidate.Mode)
			if candidate.SourceCount == nil || *candidate.SourceCount != wantCount {
				t.Errorf("candidate %s/%d lacks the generation mode's source count: %+v", candidate.Key, candidate.Seq, candidate.SourceCount)
			}
			choice := brandPlanChoice{Key: candidate.Key, Seq: candidate.Seq,
				Direction: BrandDirection{Purpose: "呈现本款收纳盒", Composition: fmt.Sprintf("%s 第 %d 张独立取景", candidate.Key, candidate.Seq), Scene: "窗边柔光", Surface: "暖灰平面", CompositionFamily: "offset_overview"},
				AssetIDs:  []int64{selected},
			}
			if candidate.Mode == "none" {
				if _, hasTitle := candidate.Facts["title"]; !hasTitle {
					continue
				}
				choice.AssetIDs, choice.FactKeys = nil, []string{"title"}
			}
			choices = append(choices, choice)
		}
		core.WriteJSON(w, 200, core.Object{"json": core.Object{"images": choices}})
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken, f.c.Cfg.AIKey = bridge.URL, "fixture", ""

	ctx := context.Background()
	planPath := fmt.Sprintf("/api/listings/%d/content-plan", f.listingID)
	queued := f.request(t, "POST", planPath, core.Object{}, 202)
	jobID := int64(number(queued["job_id"]))
	job, err := core.ScanJob(f.c.DB.QueryRow("SELECT "+core.JobColumns+" FROM jobs WHERE id=?", jobID))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.a.recommendExecute(ctx, job); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE jobs SET status='done' WHERE id=?", jobID)
	readPlan := func(response core.Object) recommendationRecord {
		t.Helper()
		var plan recommendationRecord
		if err := json.Unmarshal([]byte(core.JS(response["recommendation"])), &plan); err != nil || plan.Status != "done" || plan.BrandContext == nil {
			t.Fatalf("expected a finished adaptive plan: %+v (%v)", plan, err)
		}
		return plan
	}
	original := readPlan(f.request(t, "GET", planPath, nil, 200))
	var detail []RecommendationImage
	var packaging RecommendationImage
	for _, row := range original.Items {
		if row.TemplateKey == "workbench_scene" {
			detail = row.Images
		}
		if row.TemplateKey == packagingTemplate && len(row.Images) == 1 {
			packaging = row.Images[0]
		}
	}
	if len(detail) != 2 || !detail[0].Available || !detail[1].Available || detail[0].Direction == nil || detail[1].Direction == nil || detail[0].Direction.Composition == detail[1].Direction.Composition {
		t.Fatalf("two detail frames did not get independent directions: %+v", detail)
	}
	if !packaging.Available || packaging.Editable || packaging.Protected != "packaging" || packaging.Packaging == nil || packaging.Packaging.RefID != 41 || packaging.Packaging.Geometry == nil {
		t.Fatalf("locked packaging is not preserved as a read-only frame: %+v", packaging)
	}
	f.request(t, "PATCH", planPath, core.Object{"recommendation_id": original.ID, "items": []core.Object{
		{"template_key": packagingTemplate, "seq": 1, "direction": detail[0].Direction},
	}}, 400)
	changed := *detail[1].Direction
	changed.Composition = "侧俯拍开口与边缘"
	revised := readPlan(f.request(t, "PATCH", planPath, core.Object{"recommendation_id": original.ID, "items": []core.Object{
		{"template_key": "workbench_scene", "seq": 2, "direction": changed},
	}}, 200))
	if revised.ID == original.ID {
		t.Fatal("editing reused the previous recommendation ID")
	}
	createPath := fmt.Sprintf("/api/listings/%d/creative", f.listingID)
	params := Params{SelectedTemplates: []string{"workbench_hero", "workbench_scene", packagingTemplate}, RecommendationID: original.ID, AIProvider: "codex", SkipMissing: true}
	parts := []string{"main", "detail"}
	f.request(t, "POST", createPath, core.Object{"parts": parts, "params": params}, 409)
	params.RecommendationID = revised.ID
	created := f.request(t, "POST", createPath, core.Object{"parts": parts, "params": params}, 202)
	setID := int64(number(created["set"].(map[string]any)["id"]))
	items, err := f.a.currentItems(ctx, setID)
	if err != nil || len(items) != 4 || calls.Load() != 1 {
		t.Fatalf("expected four frozen images and one planning call: %v, %d items, %d calls", err, len(items), calls.Load())
	}
	product, _, _, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		frozen := item.TemplateSnapshot.BrandPlan
		if frozen == nil || frozen.RecommendationID != revised.ID || len(frozen.References) != 1 || frozen.References[0].AssetID != selected || frozen.References[0].SHA256 == "" {
			t.Fatalf("image is missing edited plan or frozen original: %+v", item)
		}
		if item.TemplateKey == packagingTemplate {
			if frozen.Protected != "packaging" || core.JS(item.TemplateSnapshot.PackagingReference) != core.JS(packaging.Packaging) {
				t.Fatalf("generation lost the locked packaging snapshot: %+v", item.TemplateSnapshot.PackagingReference)
			}
			refs, ids, err := f.a.packagingImages(ctx, product, item, false)
			if err != nil || len(refs) != 2 || len(ids) != 1 || ids[0] != selected {
				t.Fatalf("generation did not resolve the locked packaging and selected original: %d refs, %v (%v)", len(refs), ids, err)
			}
			continue
		}
		photos, err := f.a.generationPhotos(product, item, params)
		if err != nil || len(photos) != 1 || photos[0].ID != selected {
			t.Fatalf("generation did not resolve the frozen original: %+v (%v)", photos, err)
		}
		if item.TemplateKey == "workbench_scene" {
			want := detail[0].Direction.Composition
			if item.Seq == 2 {
				want = changed.Composition
			}
			if frozen.Direction.Composition != want {
				t.Fatalf("detail %d direction = %q, want %q", item.Seq, frozen.Direction.Composition, want)
			}
		}
	}
}
