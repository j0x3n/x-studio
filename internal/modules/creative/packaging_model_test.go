package creative

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/localcodex"
	"xstudio/internal/propappearance"
)

func TestPackagingModelPixelsAndHistoricalVersion(t *testing.T) {
	for _, material := range []bool{false, true} {
		t.Run(fmt.Sprintf("material_%t", material), func(t *testing.T) { checkPackagingModelPixels(t, material) })
	}
}

func checkPackagingModelPixels(t *testing.T, material bool) {
	f := newFixture(t)
	ctx := context.Background()
	f.source(t)
	requireDetailChrome(t, f)
	f.c.Cfg.TemplateDir = filepath.Join("..", "..", "..", "templates")
	if err := f.a.seedTemplates(); err != nil {
		t.Fatal(err)
	}
	spec := geometry.Spec{Shape: "hinged_box", SizeCM: geometry.Size{W: 10, D: 8, H: 3}, LidAngle: 100}
	im, err := geometry.Render([]geometry.Instance{{Spec: spec}}, geometry.DefaultCamera(spec), 1024, 1024)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.c.Cfg.DataDir, "props")
	file := "40/model.png"
	if err = writePNG(dir, file, im); err != nil {
		t.Fatal(err)
	}
	model := core.Object{"version": 1, "spec": spec, "source": "description", "size_basis": "provided", "confirmed_at": core.Now()}
	f.exec(t, "INSERT INTO props(id,name,kind,description,size_cm,model_json,created_by,created_at,updated_at) VALUES(40,'模型盒','container','翻盖盒',?,?,1,?,?)", core.JS(spec.SizeCM), core.JS(model), core.Now(), core.Now())
	f.exec(t, "INSERT INTO prop_refs(id,prop_id,view,source,status,file,width,height,created_by,created_at) VALUES(41,40,'main','model','locked',?,1024,1024,1,?)", filepath.Join(dir, file), core.Now())
	if material {
		seedPackagingAppearance(t, f, spec)
	}
	f.exec(t, "UPDATE products SET plan_overrides=? WHERE id=?", core.JS(core.Object{"packaging_prop_id": 40}), f.productID)
	output, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1536)))
	if err != nil {
		t.Fatal(err)
	}
	var images atomic.Int64
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("bad request")
		}
		switch {
		case r.URL.Path == "/v1/image":
			images.Add(1)
			if len(req.References) != 2 || req.Mask == "" || !strings.Contains(req.Prompt, "locked procedural 3D model") {
				t.Errorf("geometry was not fixed: refs=%d mask=%v", len(req.References), req.Mask != "")
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(output)})
		case strings.Contains(req.Prompt, "TEST_OCR"):
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		default:
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL = bridge.URL
	f.c.Cfg.LocalCodexToken = "fake-token"
	result, err := f.a.startSet(ctx, f.listingID, 1, []string{"detail"}, Params{SelectedTemplates: []string{packagingTemplate}, SkipMissing: true}, "api")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.runJob(t, result.JobID); err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(ctx, result.SetID)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if item.OutputAssetID == 0 || !item.Hard.Pixel.Pass || item.Hard.Pixel.MaxDiff != 0 || !packagingGeometryApplied(item) || images.Load() != 1 {
		t.Fatalf("model packaging failed: %+v calls=%d", item, images.Load())
	}
	actual, err := f.a.outputImage(item)
	if err != nil {
		t.Fatal(err)
	}
	if material {
		if item.TemplateSnapshot.PackagingReference.Geometry.Appearance == nil {
			t.Fatal("confirmed appearance not frozen")
		}
		colored := 0
		for i := 0; i < len(actual.Pix); i += 4 {
			if actual.Pix[i] == 110 && actual.Pix[i+1] == 55 && actual.Pix[i+2] == 25 {
				colored++
			}
		}
		if colored < 1000 {
			t.Fatal("confirmed material restored as white", colored)
		}
	}
	check, err := f.a.savedPixelCheck(item, actual)
	if err != nil || !check.Pass {
		t.Fatal(check, err)
	}
	// A model change invalidates a new run, while the frozen old version remains exportable.
	model["version"] = 2
	spec.SizeCM.W = 12
	model["spec"] = spec
	f.exec(t, "UPDATE props SET model_json=? WHERE id=40", core.JS(model))
	f.exec(t, "UPDATE prop_refs SET status='discarded' WHERE id=41")
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.a.packagingImages(ctx, product, item, false); err == nil {
		t.Fatal("changed model accepted for redraw")
	}
	if _, _, err = f.a.packagingImages(ctx, product, item, true); err != nil {
		t.Fatal("historical model version lost", err)
	}
	set, err := f.a.set(ctx, result.SetID)
	if err != nil {
		t.Fatal(err)
	}
	if files, _, err := f.a.makeExport(ctx, set, items); err != nil || len(files) == 0 {
		t.Fatal("historical export", err)
	}
	// Tampering with the protected geometry is detected before an export.
	canvas, err := f.a.packagingGeometryCanvas(item)
	if err != nil {
		t.Fatal(err)
	}
	changed := false
	for y := 0; y < actual.Rect.Dy() && !changed; y++ {
		for x := 0; x < actual.Rect.Dx(); x++ {
			if canvas.mask.AlphaAt(x, y).A == 255 {
				actual.Pix[actual.PixOffset(x, y)] = actual.Pix[actual.PixOffset(x, y)] ^ 255
				changed = true
				break
			}
		}
	}
	check, err = f.a.savedPixelCheck(item, actual)
	if err != nil || check.Pass {
		t.Fatal("tampered geometry not detected", err)
	}
	if material {
		frozen := item.TemplateSnapshot.PackagingReference.Geometry.Appearance
		path := filepath.Join(f.c.Cfg.DataDir, "props", filepath.FromSlash(frozen.Views[1].File))
		if err = os.WriteFile(path, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err = f.a.packagingImages(ctx, product, item, true); err == nil {
			t.Fatal("changed material silently accepted")
		}
	}
}

func seedPackagingAppearance(t *testing.T, f *fixture, spec geometry.Spec) {
	t.Helper()
	views := []propappearance.AppearanceView{}
	angles := [][2]float64{{30, 30}, {-90, 35}, {90, 35}, {0, 90}, {180, 35}}
	for i, name := range []string{"main", "left", "right", "top", "back"} {
		width := []int{1106, 1024, 2048, 1536, 1280}[i]
		height := []int{1422, 1024, 2048, 1536, 1280}[i]
		camera := geometry.FitCamera(spec, angles[i][0], angles[i][1], width, height)
		im, err := geometry.Render([]geometry.Instance{{Spec: spec}}, camera, width, height)
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; n < len(im.Pix); n += 4 {
			if im.Pix[n+3] > 0 {
				im.Pix[n], im.Pix[n+1], im.Pix[n+2] = 110, 55, 25
			}
		}
		file := fmt.Sprintf("40/material-%s.png", name)
		if err = writePNG(filepath.Join(f.c.Cfg.DataDir, "props"), file, im); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(f.c.Cfg.DataDir, "props", file))
		if err != nil {
			t.Fatal(err)
		}
		refID := int64(41 + i)
		if i == 0 {
			f.exec(t, "UPDATE prop_refs SET source='ai',file=?,width=?,height=? WHERE id=41", filepath.Join(f.c.Cfg.DataDir, "props", file), width, height)
		} else {
			f.exec(t, "INSERT INTO prop_refs(id,prop_id,view,source,status,file,width,height,created_by,created_at) VALUES(?,40,?,'ai','locked',?,?,?,1,?)", refID, name, filepath.Join(f.c.Cfg.DataDir, "props", file), width, height, core.Now())
		}
		views = append(views, propappearance.AppearanceView{View: name, RefID: refID, URL: fmt.Sprintf("/api/props/40/refs/%d/file", refID), Width: width, Height: height, Camera: camera, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), File: file})
	}
	f.exec(t, "INSERT INTO prop_appearance_sets(id,prop_id,model_version,spec,description,phase,views,created_by,created_at) VALUES(31,40,1,?,'棕色磨砂','confirmed',?,1,?)", core.JS(spec), core.JS(views), core.Now())
	f.exec(t, "UPDATE props SET appearance_id=31,cover_ref_id=41 WHERE id=40")
}
