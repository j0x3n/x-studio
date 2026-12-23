package scenes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/localcodex"
	"xstudio/internal/propappearance"
)

func TestModelSceneKeepsGeometryAndVersions(t *testing.T) {
	for _, material := range []bool{false, true} {
		t.Run(fmt.Sprintf("material_%t", material), func(t *testing.T) { checkModelSceneGeometry(t, material) })
	}
}

func checkModelSceneGeometry(t *testing.T, material bool) {
	f := newSceneFixture(t, false)
	model := storedPropModel{Version: 1, ConfirmedAt: core.Now(), SizeBasis: "provided", Spec: geometry.Spec{Shape: "box", SizeCM: geometry.Size{W: 10, D: 8, H: 3}}}
	if _, err := f.c.DB.Exec("INSERT INTO props(id,name,kind,description,size_cm,model_json,created_by,created_at,updated_at) VALUES(40,'盒子','container','参数模型',?,?,1,?,?)", core.JS(model.Spec.SizeCM), core.JS(model), core.Now(), core.Now()); err != nil {
		t.Fatal(err)
	}
	var textures []geometry.TextureView
	if material {
		textures = seedSceneAppearance(t, f, model.Spec)
	}
	layout := Layout{Size: "1024x1024", Elements: []LayoutElement{{ID: "product", Type: "product", Box: [4]float64{0.05, 0.34, 0.25, 0.3}}}, ModelScene: &ModelScene{Camera: geometry.Camera{Yaw: 0, Pitch: 90, SpanCM: 40}, Instances: []ModelInstance{{ID: "box", PropID: 40, Position: [3]float64{8, 0, 0}}}}}
	preview := f.request(t, "POST", "/api/scenes/model-preview", core.Object{"layout": layout}, 200)
	if len(preview["warnings"].([]any)) != 0 {
		t.Fatal(preview["warnings"])
	}
	// A second offscreen instance cannot disappear silently behind a visible one.
	layout.ModelScene.Instances = append(layout.ModelScene.Instances, ModelInstance{ID: "outside", PropID: 40, Position: [3]float64{100, 0, 0}})
	preview = f.request(t, "POST", "/api/scenes/model-preview", core.Object{"layout": layout}, 200)
	if len(preview["warnings"].([]any)) == 0 {
		t.Fatal("offscreen model was silently omitted")
	}
	layout.ModelScene.Instances = layout.ModelScene.Instances[:1]
	created := f.request(t, "POST", "/api/scenes", core.Object{"name": "模型场景", "still": "白色台面", "layout": layout}, 201)
	sceneID := objectID(t, created, "scene")
	var calls atomic.Int64
	generated := solidPNG(t, 1024, 1024, color.NRGBA{R: 199, G: 23, B: 88, A: 255})
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req localcodex.Request
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.References) != 1 || req.Mask == "" || r.URL.Path != "/v1/image" {
			t.Error("model scene not using masked Codex reference")
		}
		core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(generated)})
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL = bridge.URL
	f.c.Cfg.LocalCodexToken = "test-token"
	f.c.SetBaseURL(f.server.URL)
	result := f.request(t, "POST", fmt.Sprintf("/api/scenes/%d/plates", sceneID), core.Object{}, 202)
	job := f.wait(t, int64(result["job_id"].(float64)))
	if job.Status != "done" || calls.Load() != 1 {
		t.Fatal(job.Status, job.Message, calls.Load())
	}
	var plateID int64
	if err := f.c.DB.QueryRow("SELECT id FROM scene_plates WHERE scene_id=?", sceneID).Scan(&plateID); err != nil {
		t.Fatal(err)
	}
	plate, err := f.a.plateByID(context.Background(), sceneID, plateID)
	if err != nil {
		t.Fatal(err)
	}
	if plate.LayoutSnapshot.ModelScene == nil || len(plate.LayoutSnapshot.ModelScene.Snapshots) != 1 || plate.LayoutSnapshot.ModelScene.Snapshots[0].Version != 1 {
		t.Fatal("model snapshot absent", plate)
	}
	raw, err := os.ReadFile(plate.File)
	if err != nil {
		t.Fatal(err)
	}
	imageOut, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	layer, err := geometry.Render([]geometry.Instance{{Spec: model.Spec, Position: [3]float64{8, 0, 0}, Textures: textures}}, layout.ModelScene.Camera, 1024, 1024)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			if layer.NRGBAAt(x, y).A > 0 {
				if imageOut.At(x, y) != layer.At(x, y) {
					r, g, b, a := imageOut.At(x, y).RGBA()
					er, eg, eb, ea := layer.At(x, y).RGBA()
					if r != er || g != eg || b != eb || a != ea {
						t.Fatal("fixed model pixels changed")
					}
				}
				checked++
			}
		}
	}
	if checked < 1000 {
		t.Fatal("no rendered model")
	}
	if material && plate.LayoutSnapshot.ModelScene.Snapshots[0].Appearance == nil {
		t.Fatal("appearance not frozen")
	}
	f.request(t, "POST", fmt.Sprintf("/api/scenes/%d/plates/%d/lock", sceneID, plateID), core.Object{}, 200)
	scene, err := get(context.Background(), f.c.DB, sceneID)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := plateSnapshot(context.Background(), f.c.DB, scene)
	if err != nil || snap.ModelScene == nil {
		t.Fatal("creative scene snapshot lost model", err)
	}
	// A model revision marks the plate outdated; already rendered pixels and snapshots remain intact.
	model.Version = 2
	model.Spec.SizeCM.W = 11
	if _, err = f.c.DB.Exec("UPDATE props SET model_json=?,appearance_id=NULL WHERE id=40", core.JS(model)); err != nil {
		t.Fatal(err)
	}
	if !f.a.modelPlateOutdated(scene, plate) {
		t.Fatal("model edit did not stale plate")
	}
	if _, err = plateSnapshot(context.Background(), f.c.DB, scene); err == nil {
		t.Fatal("new composition silently reused an obsolete model/material plate")
	}
	f.request(t, "POST", fmt.Sprintf("/api/scenes/%d/plates/%d/lock", sceneID, plateID), core.Object{}, 409)
	// The editable product region cannot overwrite the confirmed geometry.
	layout.Elements[0].Box = [4]float64{0.5, 0.2, 0.4, 0.6}
	f.request(t, "PATCH", fmt.Sprintf("/api/scenes/%d", sceneID), core.Object{"layout": layout}, 200)
	f.request(t, "POST", fmt.Sprintf("/api/scenes/%d/plates", sceneID), core.Object{}, 409)
	if calls.Load() != 1 {
		t.Fatal("invalid geometry called AI")
	}
	if _, err = f.c.DB.Exec("UPDATE props SET archived=1 WHERE id=40"); err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", "/api/scenes/model-preview", core.Object{"layout": layout}, 409)
}

func seedSceneAppearance(t *testing.T, f *sceneFixture, spec geometry.Spec) []geometry.TextureView {
	t.Helper()
	views := []propappearance.AppearanceView{}
	textures := []geometry.TextureView{}
	angles := [][2]float64{{30, 30}, {-90, 35}, {90, 35}, {0, 90}, {180, 35}}
	dir := filepath.Join(f.c.Cfg.DataDir, "props", "40")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"main", "left", "right", "top", "back"} {
		width := []int{1254, 1024, 2048, 1422, 1280}[i]
		height := []int{1254, 1024, 2048, 1106, 1280}[i]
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
		var buf bytes.Buffer
		if err = png.Encode(&buf, im); err != nil {
			t.Fatal(err)
		}
		file := "40/material-" + name + ".png"
		if err = os.WriteFile(filepath.Join(f.c.Cfg.DataDir, "props", file), buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		views = append(views, propappearance.AppearanceView{View: name, RefID: int64(81 + i), URL: fmt.Sprintf("/api/props/40/refs/%d/file", 81+i), Width: width, Height: height, Camera: camera, SHA256: fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())), File: file})
		textures = append(textures, geometry.TextureView{Image: im, Camera: camera})
	}
	if _, err := f.c.DB.Exec("INSERT INTO prop_appearance_sets(id,prop_id,model_version,spec,description,phase,views,created_by,created_at) VALUES(31,40,1,?,'棕色材质','confirmed',?,1,?)", core.JS(spec), core.JS(views), core.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.c.DB.Exec("UPDATE props SET appearance_id=31 WHERE id=40"); err != nil {
		t.Fatal(err)
	}
	return textures
}
