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
	"xstudio/internal/modules/assets"
)

func TestBrandFramingRepairUsesScopedHistoricalOutput(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sourceID := f.source(t)
	photos, err := f.a.Photos(f.productID)
	if err != nil || len(photos) != 1 {
		t.Fatalf("source fixture: %v", err)
	}
	original, err := f.a.sourceImage(photos[0])
	if err != nil {
		t.Fatal(err)
	}
	encode := func(im image.Image) []byte {
		t.Helper()
		png, err := pngBytes(im)
		if err != nil {
			t.Fatal(err)
		}
		return png
	}
	logoImage := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	logo := encode(logoImage)
	f.exec(t, `INSERT INTO creative_hero_brands(shop_id,version,name,full_png,full_sha256,updated_by,updated_at)
		VALUES(1,1,'测试品牌',?,?,1,?)`, logo, heroBrandSHA(logo), core.Now())
	brand, err := f.a.activeHeroBrand(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	tpl := testTemplate("redraw")
	tpl.Slot = "d3"
	tpl.BrandPlan = &BrandImageSnapshot{
		BrandPlanContext: BrandPlanContext{Brand: brand}, RecommendationID: 11,
		Direction:  BrandDirection{Composition: "连接处局部特写"},
		References: []HeroReference{{AssetID: sourceID, SHA256: heroBrandSHA(encode(original))}},
	}
	baseImage := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	ink := color.NRGBA{R: 40, G: 80, B: 170, A: 255}
	baseImage.SetNRGBA(512, 512, ink)
	basePNG := encode(baseImage)
	resultPNG := encode(image.NewNRGBA(baseImage.Bounds()))
	saveOutput := func(itemID int64, png []byte) Item {
		t.Helper()
		tx, err := f.c.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		assetID, err := assets.SaveOutput(ctx, tx, f.c, assets.OutputRequest{
			ProductID: f.productID, ParentID: sourceID, PNG: png, Source: "ai_generated", Title: "成品", UserID: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		f.exec(t, "UPDATE creative_items SET output_asset_id=? WHERE id=?", assetID, itemID)
		item, err := f.a.item(ctx, itemID)
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	set, items := f.makeSet(t, tpl, 1)
	old := saveOutput(items[0].ID, basePNG)
	current, err := f.a.replaceItem(ctx, old, 1, false, "")
	if err != nil {
		t.Fatal(err)
	}
	current = saveOutput(current.ID, resultPNG)
	_, others := f.makeSet(t, tpl, 1)
	other := saveOutput(others[0].ID, basePNG)
	f.exec(t, "UPDATE creative_items SET superseded=1 WHERE id=?", other.ID)
	request := core.Object{
		"repair_framing_from_item_id": other.ID, "repair_framing_source_asset_id": sourceID,
		"repair_framing_note": "缩紧取景，保留紧邻的连接结构",
	}
	endpoint := itemPath(current.ID, "redraw")
	f.request(t, "POST", endpoint, request, 409)
	request["repair_framing_from_item_id"] = old.ID
	badTemplate := tpl
	changedPlan := *tpl.BrandPlan
	changedPlan.RecommendationID++
	badTemplate.BrandPlan = &changedPlan
	f.exec(t, "UPDATE creative_items SET template_snapshot=? WHERE id=?", core.JS(badTemplate), old.ID)
	f.request(t, "POST", endpoint, request, 409)
	f.exec(t, "UPDATE creative_items SET template_snapshot=? WHERE id=?", core.JS(tpl), old.ID)
	request["repair_framing_source_asset_id"] = other.OutputAssetID
	f.request(t, "POST", endpoint, request, 409)
	request["repair_framing_source_asset_id"] = sourceID

	if err := os.WriteFile(filepath.Join(f.c.Cfg.PromptDir, "生图-品牌画面.md"), []byte("Preserve the crop-safe margin."), 0600); err != nil {
		t.Fatal(err)
	}
	expectedRefs := [][]byte{
		encode(core.FitToSize(baseImage, tpl.GenSize)),
		encode(core.FitToSize(original, tpl.GenSize)),
		encode(core.FitToSize(logoImage, tpl.GenSize)),
	}
	var imageCalls atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/v1/image" {
			imageCalls.Add(1)
			if len(req.References) != 3 || req.Mask != "" || !strings.Contains(req.Prompt, request["repair_framing_note"].(string)) {
				t.Error("native edit did not receive the historical image, two identity references and the framing note")
			} else {
				for i, want := range expectedRefs {
					png, err := base64.StdEncoding.DecodeString(req.References[i])
					if err != nil || !bytes.Equal(png, want) {
						t.Errorf("unexpected reference at index %d: %v", i, err)
					}
				}
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(resultPNG)})
		} else if strings.Contains(req.Prompt, "TEST_OCR") {
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		} else {
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "fixture"
	queued := f.request(t, "POST", endpoint, request, 202)
	if err := f.runJob(t, int64(number(queued["job_id"]))); err != nil {
		t.Fatal(err)
	}
	currentItems, err := f.a.currentItems(ctx, set.ID)
	if err != nil || len(currentItems) != 1 || currentItems[0].ID == current.ID || currentItems[0].OutputAssetID == 0 ||
		currentItems[0].Route != "manual" || imageCalls.Load() != 1 || !strings.Contains(currentItems[0].Prompt, request["repair_framing_note"].(string)) {
		t.Fatalf("expected one new current native result: %v, %d calls, %v", currentItems, imageCalls.Load(), err)
	}
	for _, previous := range []Item{old, current} {
		item, err := f.a.item(ctx, previous.ID)
		if err != nil || !item.Superseded || item.OutputAssetID != previous.OutputAssetID {
			t.Fatalf("historical output %d was not retained: %v", previous.ID, err)
		}
	}
}
