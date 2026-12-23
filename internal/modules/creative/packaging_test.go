package creative

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"xstudio/internal/core"
	"xstudio/internal/localcodex"
)

func TestWorkbenchPackagingAndBrandSources(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	productRefID := f.source(t)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	propID := int64(40)
	packaging := image.NewNRGBA(image.Rect(0, 0, 20, 16))
	ink := color.NRGBA{R: 201, G: 12, B: 88, A: 255}
	draw.Draw(packaging, packaging.Rect, image.NewUniform(ink), image.Point{}, draw.Src)
	propDir := filepath.Join(f.c.Cfg.DataDir, "props")
	propFile := fmt.Sprintf("%d/ref.png", propID)
	if err := writePNG(propDir, propFile, packaging); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO props(id,name,kind,description,created_by,created_at,updated_at) VALUES(?,'粉色包装盒','container','翻盖粉盒',1,?,?)", propID, core.Now(), core.Now())
	f.exec(t, "INSERT INTO prop_refs(id,prop_id,view,source,status,file,width,height,created_by,created_at) VALUES(41,?,'main','ai','candidate',?,20,16,1,?)", propID, filepath.Join(propDir, filepath.FromSlash(propFile)), core.Now())
	about := f.createBlock(t, "about", "品牌原文\n第二行", nil)
	planBody := core.Object{"name": "包装与品牌", "packaging_prop_id": propID, "copy_blocks": map[string]int64{"about": about.ID}}
	f.request(t, "POST", "/api/creative/plans", planBody, 400)
	f.exec(t, "UPDATE prop_refs SET status='locked' WHERE id=41")
	created := f.request(t, "POST", "/api/creative/plans", planBody, 201)
	planID := int64(number(created["plan"].(map[string]any)["id"]))
	productPath := fmt.Sprintf("/api/products/%d", f.productID)
	f.request(t, "PATCH", productPath, core.Object{"plan_id": planID, "plan_overrides": core.Object{"packaging_prop_id": 0}}, 200)
	resolved, err := f.a.EffectivePlan(ctx, f.productID)
	if err != nil || resolved.Effective.PackagingPropID == nil || *resolved.Effective.PackagingPropID != 0 {
		t.Fatalf("explicit packaging cancellation did not override plan: %+v %v", resolved, err)
	}
	f.request(t, "PATCH", productPath, core.Object{"plan_overrides": core.Object{"packaging_prop_id": nil}}, 200)
	resolved, err = f.a.EffectivePlan(ctx, f.productID)
	if err != nil || resolved.Effective.PackagingPropID == nil || *resolved.Effective.PackagingPropID != propID {
		t.Fatalf("packaging binding did not inherit from plan: %+v %v", resolved, err)
	}
	output, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1536)))
	if err != nil {
		t.Fatal(err)
	}
	checkProp := func(ref string) {
		data, err := base64.StdEncoding.DecodeString(ref)
		if err != nil {
			t.Error(err)
			return
		}
		im, err := decodePNG(data)
		if err != nil || im.NRGBAAt(im.Rect.Dx()/2, im.Rect.Dy()/2) != ink {
			t.Error("bound packaging photo absent from bridge input", err)
		}
	}
	var images atomic.Int64
	var reviews atomic.Int64
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch {
		case r.URL.Path == "/v1/image":
			images.Add(1)
			if len(req.References) != 2 || !strings.Contains(req.Prompt, "翻盖粉盒") {
				t.Errorf("generation inputs = %d, prompt %q", len(req.References), req.Prompt)
			} else {
				checkProp(req.References[1])
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(output)})
		case strings.Contains(req.Prompt, "TEST_OCR"):
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		case strings.Contains(req.Prompt, "TEST_REVIEW"):
			reviews.Add(1)
			if len(req.References) != 3 {
				t.Errorf("review inputs = %d", len(req.References))
			} else if strings.Contains(req.Prompt, "第一张是生成图") {
				checkProp(req.References[2])
			} else {
				checkProp(req.References[1])
			}
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		default:
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"items": []core.Object{{"template_key": packagingTemplate, "reason": "展示已绑定包装"}}}})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "test-token"
	product, _, revision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.c.DB.Exec("INSERT INTO creative_recommendations(listing_id,revision,status,created_at,updated_at) VALUES(?,?,'queued',?,?)", f.listingID, revision, core.Now(), core.Now())
	if err != nil {
		t.Fatal(err)
	}
	recID, _ := res.LastInsertId()
	if err = f.a.recommendExecute(ctx, core.Job{TargetID: recID, UserID: 1}); err != nil {
		t.Fatal(err)
	}
	rec, err := f.a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE id=?", recID)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{packagingTemplate, "workbench_about"} {
		if !slices.ContainsFunc(rec.Items, func(item recommendationItem) bool {
			return item.TemplateKey == key && item.Recommended && item.Available && item.Count == 1
		}) {
			t.Fatalf("selected resource %s missing from recommendation: %+v", key, rec.Items)
		}
	}
	keys := []string{packagingTemplate, "workbench_about"}
	params := Params{SelectedTemplates: keys, RecommendationID: recID, SkipMissing: true}
	result, err := f.a.startSet(ctx, f.listingID, 1, []string{"detail"}, params, "api")
	if err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(ctx, result.SetID)
	if err != nil || len(items) != 2 || len(result.Missing) != 0 {
		t.Fatal(items, result.Missing, err)
	}
	pack, brand := items[0], items[1]
	ref := pack.TemplateSnapshot.PackagingReference
	blocks := brand.TemplateSnapshot.DetailLayout.CopyBlocks
	if ref == nil || ref.ID != propID || ref.RefID != 41 || ref.Source != "ai" || len(ref.Products) != 1 || ref.Products[0].AssetID != productRefID || len(blocks) != 1 || blocks[0].Body != about.Body || blocks[0].Title != about.Title || blocks[0].Version != about.Version {
		t.Fatalf("resource snapshots: %+v %+v", ref, blocks)
	}
	f.request(t, "PATCH", fmt.Sprintf("/api/copy-blocks/%d", about.ID), core.Object{"version": about.Version, "body": "新版品牌资料"}, 200)
	if _, err = f.a.startSet(ctx, f.listingID, 1, []string{"detail"}, params, "api"); err == nil || !strings.Contains(err.Error(), "变更") {
		t.Fatal("brand edit did not stale the recommendation", err)
	}
	if _, err = f.a.prepareItemTexts(&brand, product, Params{}); err != nil || !slices.ContainsFunc(brand.Texts, func(text ExpectedText) bool { return text.Text == about.Body }) {
		t.Fatal("queued brand copy changed", brand.Texts, err)
	}
	t.Run("generate-review-export", func(t *testing.T) {
		requireDetailChrome(t, f)
		if err := f.runJob(t, result.JobID); err != nil {
			t.Fatal(err)
		}
		generated, err := f.a.currentItems(ctx, result.SetID)
		if err != nil || len(generated) != 2 || generated[0].OutputAssetID == 0 || generated[1].OutputAssetID == 0 || images.Load() != 1 || reviews.Load() != 2 || f.fake.images.Load() != 0 {
			t.Fatalf("generated: %+v, images=%d reviews=%d err=%v", generated, images.Load(), reviews.Load(), err)
		}
		pack = generated[0]
		if pack.Route != "manual" || !slices.Equal(pack.SourceAssetIDs, []int64{productRefID}) || pack.Hard.Layout == nil || !slices.ContainsFunc(pack.Hard.Layout.Texts, func(text ExpectedText) bool { return text.Text == packagingLabel }) {
			t.Fatal("packaging result missing label or source scope", pack)
		}
		if err = f.run(t, "creative.verify", "creative_item", pack.ID, 1, core.Object{}); err != nil || reviews.Load() != 4 {
			t.Fatal("packaging recheck", reviews.Load(), err)
		}
		f.request(t, "POST", itemPath(pack.ID, "retext"), core.Object{"key": "title", "text": "包装实拍"}, 409)
		set, err := f.a.set(ctx, result.SetID)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(t, "UPDATE props SET archived=1 WHERE id=?", propID)
		files, _, err := f.a.makeExport(ctx, set, generated)
		if err != nil || len(files["详情页/750/01-包装示意.jpg"]) == 0 {
			t.Fatal("archived prop invalidated the frozen export", err)
		}
		f.exec(t, "UPDATE props SET archived=0 WHERE id=?", propID)
	})
	// Custom d7 stays selected. Its real-photo mode cannot consume the prop reference.
	f.exec(t, "INSERT INTO creative_shop_settings(shop_id,template_set,updated_at) VALUES(1,?,?) ON CONFLICT(shop_id) DO UPDATE SET template_set=excluded.template_set", core.JS(map[string]string{"d7": "workbench_pack"}), core.Now())
	selected, sources, err := f.a.workbenchTemplates(ctx, product)
	if err != nil || sources["workbench_pack"] != "shop" || slices.ContainsFunc(selected, func(template Template) bool { return template.Key == packagingTemplate }) {
		t.Fatal("overrode explicit shop packaging template", sources, err)
	}
	result, err = f.a.startSet(ctx, f.listingID, 1, []string{"detail"}, Params{SelectedTemplates: []string{"workbench_pack", "workbench_about"}, SkipMissing: true}, "api")
	if err != nil || len(result.Missing) != 1 || !strings.Contains(result.Missing[0].Reason, "此包装模板") {
		t.Fatal("custom packaging conflict did not skip just d7", result, err)
	}
	_, _, originalPropRevision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(propDir, filepath.FromSlash(propFile)), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, changedPropRevision, err := f.a.recommendationSnapshot(ctx, f.listingID)
	if err != nil || changedPropRevision == originalPropRevision {
		t.Fatal("packaging file change did not stale recommendation", err)
	}
	if _, _, err = f.a.packagingImages(ctx, product, pack, false); err == nil {
		t.Fatal("frozen item accepted a changed packaging file")
	}
	if err = writePNG(propDir, propFile, packaging); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO shops(id,name,platform,language,created_at) VALUES(2,'另店','taobao','zh-CN',?)", core.Now())
	f.exec(t, "UPDATE props SET shop_id=2 WHERE id=?", propID)
	result, err = f.a.startSet(ctx, f.listingID, 1, []string{"detail"}, Params{SelectedTemplates: keys, SkipMissing: true}, "api")
	if err != nil || len(result.Missing) != 1 || result.Missing[0].Slot != "d7" || !strings.Contains(result.Missing[0].Reason, "当前店铺") {
		t.Fatal("cross-shop packaging not isolated", result, err)
	}
}
