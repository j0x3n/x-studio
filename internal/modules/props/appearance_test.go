package props

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/localcodex"
	"xstudio/internal/propappearance"
)

func appearanceFixture(t *testing.T, onCall func(localcodex.Request, int) bool) *propFixture {
	t.Helper()
	return appearanceFixtureWithImages(t, func(req localcodex.Request, count int) []byte {
		if !onCall(req, count) {
			return nil
		}
		if len(req.References) == 0 {
			t.Error("expected a model reference")
			return nil
		}
		raw, err := base64.StdEncoding.DecodeString(req.References[0])
		if err != nil {
			t.Error(err)
			return nil
		}
		model, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Error(err)
			return nil
		}
		material := image.NewNRGBA(model.Bounds())
		for y := range material.Bounds().Dy() {
			for x := range material.Bounds().Dx() {
				_, _, _, alpha := model.At(x, y).RGBA()
				if alpha != 0 {
					material.SetNRGBA(x, y, color.NRGBA{R: 174, G: 48, B: 65, A: uint8(alpha >> 8)})
				}
			}
		}
		var output bytes.Buffer
		if err = png.Encode(&output, material); err != nil {
			t.Error(err)
			return nil
		}
		return output.Bytes()
	})
}

func appearanceFixtureWithImages(t *testing.T, onCall func(localcodex.Request, int) []byte) *propFixture {
	t.Helper()
	f := newPropFixture(t)
	var count atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/image" || r.Header.Get("Authorization") != "Bearer appearance-test" {
			t.Errorf("unexpected bridge request: %s", r.URL.Path)
			http.Error(w, "unexpected bridge request", 400)
			return
		}
		var request localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", 400)
			return
		}
		if request.Size != "1024x1024" || !request.NativeResolution || request.Mask != "" {
			t.Error("expected native square output and no bridge mask")
		}
		output := onCall(request, int(count.Add(1)))
		if output == nil {
			http.Error(w, "simulated bridge error", 503)
			return
		}
		core.WriteJSON(w, 200, localcodex.Response{PNG: base64.StdEncoding.EncodeToString(output)})
	}))
	t.Cleanup(bridge.Close)
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "appearance-test"
	return f
}

func seedAppearanceProp(t *testing.T, f *propFixture) (int64, int64, int64, geometry.Spec) {
	t.Helper()
	spec := geometry.Spec{Shape: "box", SizeCM: geometry.Size{W: 12, D: 10, H: 6}}
	prop, original, white := seedAppearancePropWithSpec(t, f, spec)
	return prop, original, white, spec
}

func seedAppearancePropWithSpec(t *testing.T, f *propFixture, spec geometry.Spec) (int64, int64, int64) {
	t.Helper()
	prop := propID(t, f.request(t, "POST", "/api/props", core.Object{
		"name": "材质测试道具", "description": "测试材质", "kind": "container", "size_cm": spec.SizeCM,
	}, 201))
	upload := f.upload(t, prop, solidPNG(t, 28, 24, color.NRGBA{G: 173, A: 255}), "main", false, 201)["ref"].(map[string]any)
	white := f.upload(t, prop, solidPNG(t, 24, 24, color.NRGBA{R: 240, G: 240, B: 240, A: 255}), "main", true, 201)["ref"].(map[string]any)
	originalRefID, whiteRefID := int64(upload["id"].(float64)), int64(white["id"].(float64))
	f.exec(t, "UPDATE prop_refs SET status='discarded' WHERE id=?", originalRefID)
	f.exec(t, "UPDATE prop_refs SET source='model' WHERE id=?", whiteRefID)
	model := ModelRecord{Version: 1, Spec: spec, Source: "manual", SizeBasis: "provided", ConfirmedAt: core.Now()}
	f.exec(t, "UPDATE props SET model_json=? WHERE id=?", core.JS(model), prop)
	return prop, originalRefID, whiteRefID
}

func readAppearanceSet(t *testing.T, f *propFixture, path string, setID int64) appearanceSet {
	t.Helper()
	for _, item := range f.request(t, "GET", path, nil, 200)["items"].([]any) {
		var set appearanceSet
		if err := json.Unmarshal([]byte(core.JS(item)), &set); err != nil {
			t.Fatal(err)
		}
		if set.ID == setID {
			return set
		}
	}
	t.Fatalf("appearance set %d not found", setID)
	return appearanceSet{}
}

func decodeAppearanceRef(t *testing.T, encoded string) image.Image {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	im, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return im
}

func appearancePixel(im image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
}

func appearanceJobID(body core.Object) int64 {
	return int64(body["job_id"].(float64))
}

func appearanceSetID(body core.Object) int64 {
	return int64(body["appearance"].(map[string]any)["id"].(float64))
}

func TestPropAppearanceReviewRetryAndFreeze(t *testing.T) {
	calls := make(chan localcodex.Request, 12)
	f := appearanceFixture(t, func(request localcodex.Request, count int) bool {
		calls <- request
		return count != 3
	})
	prop, originalRefID, whiteRefID, spec := seedAppearanceProp(t, f)
	propPath := fmt.Sprintf("/api/props/%d", prop)
	path := propPath + "/appearances"
	f.request(t, "POST", path, core.Object{"description": "玫瑰红哑光皮", "reference_ref_id": whiteRefID}, 400)
	f.c.SetBaseURL("")
	created := f.request(t, "POST", path, core.Object{"description": "玫瑰红哑光皮", "reference_ref_id": originalRefID}, 202)
	setID := appearanceSetID(created)
	setPath := fmt.Sprintf("%s/%d", path, setID)
	f.request(t, "POST", setPath+"/views", core.Object{}, 409)
	f.request(t, "POST", setPath+"/confirm", core.Object{}, 409)
	f.c.SetBaseURL(f.server.URL)
	if job := f.wait(t, appearanceJobID(created)); job.Status != "done" || job.Kind != appearanceMainJob {
		t.Fatal(job)
	}
	mainCall := <-calls
	if len(mainCall.References) != 3 || !strings.Contains(mainCall.Prompt, "玫瑰红哑光皮") {
		t.Fatal(mainCall.Prompt, len(mainCall.References))
	}
	modelRef := decodeAppearanceRef(t, mainCall.References[0])
	if p := appearancePixel(modelRef, 512, 512); p.A != 255 || p.R != p.G || p.R != p.B {
		t.Fatal("first reference was not the white model", p)
	}
	structure := decodeAppearanceRef(t, mainCall.References[1])
	if center, background := appearancePixel(structure, 512, 512), appearancePixel(structure, 0, 0); structure.Bounds() != modelRef.Bounds() || center.A != 255 || center.R != center.G || center.R != center.B || center.R >= background.R {
		t.Fatal("second reference did not show the white model's structure", center, background)
	}
	original := decodeAppearanceRef(t, mainCall.References[2])
	if p := appearancePixel(original, 14, 12); original.Bounds().Size() != image.Pt(28, 24) || p.G < 170 || p.R > 2 {
		t.Fatal("third reference was not the selected original", p)
	}
	preview := readAppearanceSet(t, f, path, setID)
	main, hasMain := preview.view("main")
	if preview.Status != "preview_ready" || preview.Active || !hasMain || main.File != "" || preview.ReferenceRefID == nil || *preview.ReferenceRefID != originalRefID {
		t.Fatal(preview)
	}
	if _, err := propappearance.ResolveAppearance(context.Background(), f.c.DB, prop, setID, 1); err == nil {
		t.Fatal("preview resolved as confirmed")
	}
	before := f.request(t, "GET", propPath, nil, 200)["prop"].(map[string]any)
	if before["cover_ref_id"] != float64(whiteRefID) || before["appearance_id"] != nil {
		t.Fatal(before)
	}
	resp, err := f.client.Get(f.server.URL + main.URL)
	if err != nil {
		t.Fatal(err)
	}
	mainBytes, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || photoHash(mainBytes) != main.SHA256 {
		t.Fatal(resp.StatusCode, err)
	}
	material, _, err := image.Decode(bytes.NewReader(mainBytes))
	if err != nil {
		t.Fatal(err)
	}
	if p := appearancePixel(material, 512, 512); p != (color.NRGBA{R: 174, G: 48, B: 65, A: 255}) {
		t.Fatal("material colors were replaced by the white geometry", p)
	}
	if p := appearancePixel(material, 0, 0); p.A != 0 {
		t.Fatal("material image was not clipped", p)
	}
	f.request(t, "POST", setPath+"/confirm", core.Object{}, 409)
	viewJob := f.request(t, "POST", setPath+"/views", core.Object{}, 202)
	if job := f.wait(t, appearanceJobID(viewJob)); job.Status != "failed" {
		t.Fatal(job)
	}
	partial := readAppearanceSet(t, f, path, setID)
	left, hasLeft := partial.view("left")
	if partial.Status != "failed" || !hasLeft || len(partial.Views) != 2 {
		t.Fatal(partial)
	}
	viewJob = f.request(t, "POST", setPath+"/views", core.Object{}, 202)
	if job := f.wait(t, appearanceJobID(viewJob)); job.Status != "done" || job.Kind != appearanceViewsJob {
		t.Fatal(job)
	}
	ready := readAppearanceSet(t, f, path, setID)
	readyLeft, _ := ready.view("left")
	if ready.Status != "ready" || ready.Active || len(ready.Views) != 6 || readyLeft.RefID != left.RefID || len(calls) != 6 {
		t.Fatal(ready, len(calls))
	}
	if readyLeft.Camera.Yaw != -90 || readyLeft.Camera.Pitch != 0 || main.Camera.Pitch != 30 {
		t.Fatal("unexpected material capture elevation", readyLeft.Camera, main.Camera)
	}
	for len(calls) > 0 {
		call := <-calls
		if len(call.References) != 3 {
			t.Fatal("each angle needs the white model, structure and approved main image", len(call.References))
		}
		approved := decodeAppearanceRef(t, call.References[2])
		if appearancePixel(approved, 512, 512) != appearancePixel(material, 512, 512) || appearancePixel(approved, 0, 0).A != 0 {
			t.Fatal("an angle did not reuse the approved main image")
		}
	}
	var savedMain string
	if err = f.c.DB.QueryRow("SELECT file FROM prop_refs WHERE id=?", main.RefID).Scan(&savedMain); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(savedMain, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	f.request(t, "POST", setPath+"/confirm", core.Object{}, 409)
	if err = os.WriteFile(savedMain, mainBytes, 0600); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `CREATE TRIGGER reject_appearance_confirm BEFORE INSERT ON audit_log WHEN NEW.action='prop.appearance_confirm'
		BEGIN SELECT raise(ABORT,'simulated audit failure'); END`)
	f.request(t, "POST", setPath+"/confirm", core.Object{}, 500)
	rolledBack := f.request(t, "GET", propPath, nil, 200)["prop"].(map[string]any)
	if rolledBack["cover_ref_id"] != float64(whiteRefID) || rolledBack["appearance_id"] != nil {
		t.Fatal(rolledBack)
	}
	f.exec(t, "DROP TRIGGER reject_appearance_confirm")
	confirmed := f.request(t, "POST", setPath+"/confirm", core.Object{}, 200)["prop"].(map[string]any)
	if confirmed["appearance_id"] != float64(setID) || confirmed["cover_ref_id"] != float64(main.RefID) {
		t.Fatal(confirmed)
	}
	locked := 0
	for _, item := range confirmed["refs"].([]any) {
		ref := item.(map[string]any)
		if ref["status"] == "locked" {
			locked++
			if ref["source"] != "ai" {
				t.Fatal(ref)
			}
		}
	}
	if locked != 6 {
		t.Fatal("incorrect lock count", locked)
	}
	f.request(t, "POST", setPath+"/confirm", core.Object{}, 409)
	snapshot, err := propappearance.ResolveAppearance(context.Background(), f.c.DB, prop, setID, 1)
	if err != nil || snapshot.Spec != spec || len(snapshot.Views) != 6 {
		t.Fatal(snapshot, err)
	}
	if tex, err := propappearance.LoadAppearanceTextures(f.c.Cfg.DataDir, snapshot); err != nil || len(tex) != 6 {
		t.Fatal(len(tex), err)
	}
	spec.SizeCM.W = 14
	revised := f.request(t, "POST", propPath+"/model", core.Object{"expected_version": 1, "spec": spec}, 200)["prop"].(map[string]any)
	if revised["appearance_id"] != nil || readAppearanceSet(t, f, path, setID).Active {
		t.Fatal(revised)
	}
	if _, err := propappearance.ResolveAppearance(context.Background(), f.c.DB, prop, setID, 2); err == nil {
		t.Fatal("old material unexpectedly resolved for the new model")
	}
	frozen, err := propappearance.ResolveAppearance(context.Background(), f.c.DB, prop, setID, 1)
	if err != nil || frozen.Spec != snapshot.Spec {
		t.Fatal(frozen, err)
	}
	if _, err = propappearance.LoadAppearanceTextures(f.c.Cfg.DataDir, frozen); err != nil || len(f.ai.list()) != 0 {
		t.Fatal(err, "history unreadable or API fallback used")
	}
	if err = os.WriteFile(savedMain, []byte("tampered after confirmation"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = propappearance.LoadAppearanceTextures(f.c.Cfg.DataDir, frozen); err == nil {
		t.Fatal("altered frozen texture was loaded")
	}
}

func TestPropAppearanceSourceAndModelRechecked(t *testing.T) {
	called := make(chan struct{}, 1)
	release := make(chan struct{}, 1)
	defer close(release)
	f := appearanceFixture(t, func(_ localcodex.Request, _ int) bool {
		called <- struct{}{}
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
		return true
	})
	prop, originalRefID, _, spec := seedAppearanceProp(t, f)
	path := fmt.Sprintf("/api/props/%d/appearances", prop)
	f.c.SetBaseURL("")
	queued := f.request(t, "POST", path, core.Object{"description": "皮革", "reference_ref_id": originalRefID}, 202)
	var originalFile string
	if err := f.c.DB.QueryRow("SELECT file FROM prop_refs WHERE id=?", originalRefID).Scan(&originalFile); err != nil {
		t.Fatal(err)
	}
	replacement := solidPNG(t, 21, 19, color.NRGBA{R: 200, A: 255})
	if err := os.WriteFile(originalFile, replacement, 0600); err != nil {
		t.Fatal(err)
	}
	f.c.SetBaseURL(f.server.URL)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "failed" || !strings.Contains(job.Message, "参考图已变化") || len(called) != 0 {
		t.Fatal(job, len(called))
	}
	queued = f.request(t, "POST", path, core.Object{"description": "皮革"}, 202)
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("bridge call did not start")
	}
	propPath := fmt.Sprintf("/api/props/%d", prop)
	f.request(t, "POST", propPath+"/model", core.Object{"expected_version": 1, "spec": spec}, 409)
	f.request(t, "PATCH", propPath, core.Object{"archived": true}, 200)
	release <- struct{}{}
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "failed" || !strings.Contains(job.Message, "道具已归档") {
		t.Fatal(job)
	}
	set := readAppearanceSet(t, f, path, appearanceSetID(queued))
	files, err := os.ReadDir(filepath.Join(f.c.Cfg.DataDir, "props", fmt.Sprint(prop)))
	if set.Status != "failed" || len(set.Views) != 0 || err != nil || len(files) != 2 {
		t.Fatal(set, len(files), err)
	}
}

func TestPropAppearanceBatchKeepsNativeSizeAndSuccessfulCandidates(t *testing.T) {
	red := color.NRGBA{R: 174, G: 48, B: 65, A: 255}
	green := color.NRGBA{R: 50, G: 142, B: 72, A: 255}
	firstPNG := solidPNG(t, 1254, 1254, red)
	lowResolution := solidPNG(t, 512, 512, red)
	thirdPNG := solidPNG(t, 2048, 2048, green)
	anglePNG := solidPNG(t, 1024, 1024, green)
	calls := make(chan localcodex.Request, 12)
	thirdStarted := make(chan struct{})
	releaseThird := make(chan struct{}, 1)
	defer close(releaseThird)
	f := appearanceFixtureWithImages(t, func(req localcodex.Request, count int) []byte {
		calls <- req
		switch count {
		case 1:
			return firstPNG
		case 2:
			return lowResolution
		case 3:
			close(thirdStarted)
			select {
			case <-releaseThird:
			case <-time.After(10 * time.Second):
			}
			return thirdPNG
		default:
			return anglePNG
		}
	})
	prop, originalID, whiteID, _ := seedAppearanceProp(t, f)
	propPath := fmt.Sprintf("/api/props/%d", prop)
	path := propPath + "/appearances"
	f.c.SetBaseURL("")
	for _, count := range []any{0, 4, nil, 2.5, "2"} {
		f.request(t, "POST", path, core.Object{"description": "浅棕皮革", "count": count}, 400)
	}
	var invalidSets, invalidJobs int
	if err := f.c.DB.QueryRow("SELECT (SELECT count(*) FROM prop_appearance_sets),(SELECT count(*) FROM jobs WHERE kind=?)", appearanceMainJob).
		Scan(&invalidSets, &invalidJobs); err != nil || invalidSets != 0 || invalidJobs != 0 {
		t.Fatal(invalidSets, invalidJobs, err)
	}
	created := f.request(t, "POST", path, core.Object{"description": "浅棕皮革", "reference_ref_id": originalID, "count": 3}, 202)
	batchID := appearanceSetID(created)
	jobID := appearanceJobID(created)
	var items []appearanceSet
	if err := json.Unmarshal([]byte(core.JS(created["items"])), &items); err != nil || len(items) != 3 {
		t.Fatal(items, err)
	}
	for i, item := range items {
		if item.BatchID != batchID || item.VariantIndex != i+1 || item.VariantCount != 3 || item.Status != "preview_pending" ||
			item.JobID == nil || *item.JobID != jobID || item.ReferenceRefID == nil || *item.ReferenceRefID != originalID {
			t.Fatal(item)
		}
	}
	f.request(t, "POST", path, core.Object{"description": "其他候选", "count": 2}, 409)
	if n := len(f.request(t, "GET", path, nil, 200)["items"].([]any)); n != 3 {
		t.Fatal("a second active batch left candidate rows behind", n)
	}
	f.c.SetBaseURL(f.server.URL)
	select {
	case <-thirdStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("third candidate did not run after the second failed")
	}
	firstDuring := readAppearanceSet(t, f, path, items[0].ID)
	secondDuring := readAppearanceSet(t, f, path, items[1].ID)
	if firstDuring.Status != "preview_pending" || len(firstDuring.Views) != 1 || secondDuring.Status != "failed" ||
		!strings.Contains(secondDuring.Error, "分辨率过低") || len(secondDuring.Views) != 0 {
		t.Fatal(firstDuring, secondDuring)
	}
	f.request(t, "POST", fmt.Sprintf("%s/%d/views", path, items[0].ID), core.Object{}, 409)
	releaseThird <- struct{}{}
	if job := f.wait(t, jobID); job.Status != "done" || job.Result["ready_count"] != float64(2) || !strings.Contains(job.Message, "2/3") {
		t.Fatal(job)
	}
	for i, expected := range []string{"preview_ready", "failed", "preview_ready"} {
		item := readAppearanceSet(t, f, path, items[i].ID)
		if item.Status != expected || item.Active {
			t.Fatal(item)
		}
		if i == 1 && (len(item.Views) != 0 || !strings.Contains(item.Error, "分辨率过低")) {
			t.Fatal(item)
		}
	}
	for _, index := range []int{0, 2} {
		set, err := getAppearance(context.Background(), f.c.DB, prop, items[index].ID)
		if err != nil {
			t.Fatal(err)
		}
		main, _ := set.view("main")
		im, err := propappearance.LoadView(f.c.Cfg.DataDir, main)
		size := []int{1254, 0, 2048}[index]
		if err != nil || im.Bounds().Size() != image.Pt(size, size) || main.Width != size || main.Height != size {
			t.Fatal(main, err)
		}
		if got := appearancePixel(im, size/2, size/2); got != []color.NRGBA{red, {}, green}[index] || appearancePixel(im, 0, 0).A != 0 {
			t.Fatal("native image did not preserve the material color or geometry outline", got)
		}
		wrong := main
		wrong.Width, wrong.Height = size+1, size+1
		if err = propappearance.VerifyView(f.c.Cfg.DataDir, wrong); err == nil || !strings.Contains(err.Error(), "尺寸不正确") {
			t.Fatal("frozen file with wrong dimension metadata was accepted", err)
		}
	}
	current := f.request(t, "GET", propPath, nil, 200)["prop"].(map[string]any)
	if current["appearance_id"] != nil || current["cover_ref_id"] != float64(whiteID) {
		t.Fatal(current)
	}
	if len(calls) != 3 {
		t.Fatal("expected exactly three preview calls", len(calls))
	}
	for i := 1; i <= 3; i++ {
		call := <-calls
		if !strings.Contains(call.Prompt, fmt.Sprintf("第 %d/3 个独立候选", i)) ||
			!strings.Contains(call.Prompt, "浅棕皮革") || len(call.References) != 3 {
			t.Fatal(call.Prompt, len(call.References))
		}
	}
	f.request(t, "POST", fmt.Sprintf("%s/%d/views", path, items[1].ID), core.Object{}, 409)
	selectedPath := fmt.Sprintf("%s/%d", path, items[2].ID)
	viewJob := f.request(t, "POST", selectedPath+"/views", core.Object{}, 202)
	if job := f.wait(t, appearanceJobID(viewJob)); job.Status != "done" {
		t.Fatal(job)
	}
	if len(calls) != 5 {
		t.Fatal("expected one call per selected angle", len(calls))
	}
	for len(calls) > 0 {
		call := <-calls
		if len(call.References) != 3 {
			t.Fatal("view job did not include the selected candidate")
		}
		main := decodeAppearanceRef(t, call.References[2])
		if main.Bounds().Size() != image.Pt(2048, 2048) || appearancePixel(main, 1024, 1024) != green {
			t.Fatal("view job did not use the selected candidate")
		}
	}
	confirmed := f.request(t, "POST", selectedPath+"/confirm", core.Object{}, 200)["prop"].(map[string]any)
	if confirmed["appearance_id"] != float64(items[2].ID) || !readAppearanceSet(t, f, path, items[2].ID).Active ||
		readAppearanceSet(t, f, path, items[0].ID).Active || len(f.ai.list()) != 0 {
		t.Fatal(confirmed)
	}
}

func TestClipAppearancePreserves3072PixelsAndNativeSilhouette(t *testing.T) {
	const size = 3072
	spec := geometry.Spec{Shape: "box", SizeCM: geometry.Size{W: 12, D: 10, H: 6}}
	camera := geometry.Camera{SpanCM: 17, Target: [3]float64{0, 0, 3}}
	ink := color.NRGBA{R: 80, G: 165, B: 140, A: 255}
	source := image.NewNRGBA(image.Rect(0, 0, size, size))
	source.SetNRGBA(1536, 1536, ink)
	source.SetNRGBA(1537, 1536, color.NRGBA{R: 85, G: 140, B: 150, A: 255})
	var input bytes.Buffer
	if err := png.Encode(&input, source); err != nil {
		t.Fatal(err)
	}
	clipped, dimensions, capture, err := clipAppearance(input.Bytes(), spec, camera)
	if err != nil || dimensions != image.Pt(size, size) || capture != camera {
		t.Fatal(dimensions, capture, err)
	}
	im, err := png.Decode(bytes.NewReader(clipped))
	if err != nil || im.Bounds().Size() != dimensions {
		t.Fatal(err)
	}
	if a, b := appearancePixel(im, 1536, 1536), appearancePixel(im, 1537, 1536); a != ink || b != source.NRGBAAt(1537, 1536) {
		t.Fatal("native adjacent texture pixels changed", a, b)
	}
	left, _, _ := geometry.Project([3]float64{-6, -5, 3}, camera, size, size)
	if p, q := appearancePixel(im, int(left)-1, 1536), appearancePixel(im, int(left)+1, 1536); p.A != 0 || q.A != 255 {
		t.Fatal("native silhouette did not match the original camera", left, p, q)
	}
	source16 := image.NewNRGBA64(image.Rect(0, 0, 32, 32))
	ink16 := color.NRGBA64{R: 0x1234, G: 0x5678, B: 0x9abc, A: 0xffff}
	source16.SetNRGBA64(16, 16, ink16)
	input.Reset()
	if err = png.Encode(&input, source16); err != nil {
		t.Fatal(err)
	}
	clipped, _, _, err = clipAppearance(input.Bytes(), spec, camera)
	if err != nil {
		t.Fatal(err)
	}
	im, err = png.Decode(bytes.NewReader(clipped))
	if err != nil || color.NRGBA64Model.Convert(im.At(16, 16)) != ink16 {
		t.Fatal("16-bit source color was reduced", err)
	}
}

func TestPropAppearanceFreezesRectangularNativeViews(t *testing.T) {
	spec := geometry.Spec{Shape: "tray", SizeCM: geometry.Size{W: 18, D: 14, H: 2.5}, WallCM: 0.4}
	ink := color.NRGBA{R: 109, G: 57, B: 42, A: 255}
	sizes := [...]image.Point{{X: 1106, Y: 1422}, {X: 1254, Y: 1254}, {X: 1254, Y: 1254}, {X: 1422, Y: 1106}, {X: 1254, Y: 1254}, {X: 1422, Y: 1106}}
	var outputs [len(sizes)][]byte
	for i, size := range sizes {
		outputs[i] = solidPNG(t, size.X, size.Y, ink)
	}
	f := appearanceFixtureWithImages(t, func(_ localcodex.Request, count int) []byte {
		if count == 4 {
			return nil // The first top-view call fails after both side views were saved.
		}
		if count > 4 {
			count--
		}
		if count > len(outputs) {
			t.Error("unexpected extra image request", count)
			return nil
		}
		return outputs[count-1]
	})
	prop, _, _ := seedAppearancePropWithSpec(t, f, spec)
	path := fmt.Sprintf("/api/props/%d/appearances", prop)
	created := f.request(t, "POST", path, core.Object{"description": "棕色皮革"}, 202)
	if job := f.wait(t, appearanceJobID(created)); job.Status != "done" {
		t.Fatal(job)
	}
	setID := appearanceSetID(created)
	setPath := fmt.Sprintf("%s/%d", path, setID)
	queued := f.request(t, "POST", setPath+"/views", core.Object{}, 202)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "failed" {
		t.Fatal(job)
	}
	partial := readAppearanceSet(t, f, path, setID)
	if len(partial.Views) != 3 {
		t.Fatal("partial generation did not preserve main, left and right views", partial)
	}
	queued = f.request(t, "POST", setPath+"/views", core.Object{}, 202)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "done" {
		t.Fatal(job)
	}
	f.request(t, "POST", setPath+"/confirm", core.Object{}, 200)
	snapshot, err := propappearance.ResolveAppearance(context.Background(), f.c.DB, prop, setID, 1)
	if err != nil {
		t.Fatal(err)
	}
	textures, err := propappearance.LoadAppearanceTextures(f.c.Cfg.DataDir, snapshot)
	if err != nil || len(textures) != len(sizes) {
		t.Fatal(len(textures), err)
	}
	for i, view := range snapshot.Views {
		if i < len(partial.Views) && view.RefID != partial.Views[i].RefID {
			t.Fatal("retry replaced a view already saved", view.View)
		}
		angle, size := appearanceAngles[i], sizes[i]
		frame := size
		if size.X == size.Y {
			frame = image.Pt(modelReferenceSize, modelReferenceSize)
		}
		wantCamera := geometry.FitCamera(spec, angle.yaw, angle.pitch, frame.X, frame.Y)
		texture := textures[i]
		if view.View != angle.view || image.Pt(view.Width, view.Height) != size || texture.Image.Bounds().Size() != size || texture.Camera != wantCamera {
			t.Fatalf("invalid frozen framing for %s: view=%+v bounds=%v", angle.view, view, texture.Image.Bounds())
		}
		if pixel := appearancePixel(texture.Image, size.X/2, size.Y/2); pixel != ink {
			t.Fatal("native texture colors changed", pixel)
		}
		if pixel := appearancePixel(texture.Image, 0, 0); pixel.A != 0 {
			t.Fatal("native texture background was not clipped", pixel)
		}
	}
	// This point is inside the fitted landscape silhouette, but outside the
	// narrower silhouette from applying the original square reference framing.
	top := textures[3].Image
	if pixel := appearancePixel(top, 160, 553); pixel != ink {
		t.Fatal("rectangular texture was clipped with the square camera", pixel)
	}
}

func TestPropAppearanceBatchFailureAndLegacySingleJob(t *testing.T) {
	var calls atomic.Int32
	f := appearanceFixture(t, func(req localcodex.Request, _ int) bool {
		if len(req.References) != 2 {
			t.Error("preview without a source needs the white model and structure references", len(req.References))
		}
		return calls.Add(1) > 2
	})
	prop, _, _, _ := seedAppearanceProp(t, f)
	path := fmt.Sprintf("/api/props/%d/appearances", prop)
	batch := f.request(t, "POST", path, core.Object{"description": "无光皮革", "count": 2}, 202)
	if job := f.wait(t, appearanceJobID(batch)); job.Status != "failed" || !strings.Contains(job.Message, "503") {
		t.Fatal(job)
	}
	var items []appearanceSet
	if err := json.Unmarshal([]byte(core.JS(f.request(t, "GET", path, nil, 200)["items"])), &items); err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	for _, item := range items {
		if item.Status != "failed" || !strings.Contains(item.Error, "503") || len(item.Views) != 0 {
			t.Fatal(item)
		}
	}
	f.c.SetBaseURL("")
	single := f.request(t, "POST", path, core.Object{"description": "柔和皮革"}, 202)
	setID, jobID := appearanceSetID(single), appearanceJobID(single)
	f.exec(t, "UPDATE jobs SET params=? WHERE id=?", core.JS(core.Object{"appearance_id": setID}), jobID)
	f.c.SetBaseURL(f.server.URL)
	if job := f.wait(t, jobID); job.Status != "done" || calls.Load() != 3 {
		t.Fatal(job, calls.Load())
	}
	legacy := readAppearanceSet(t, f, path, setID)
	if legacy.BatchID != setID || legacy.VariantIndex != 1 || legacy.VariantCount != 1 || legacy.Status != "preview_ready" || len(legacy.Views) != 1 {
		t.Fatal(legacy)
	}
}

func TestPropAppearanceBatchMigrationKeepsExistingFailure(t *testing.T) {
	app, err := core.New(core.Config{DataDir: t.TempDir(), SessionSecret: strings.Repeat("s", 32)}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err = app.DB.Exec(`CREATE TABLE props(id INTEGER PRIMARY KEY); INSERT INTO props(id) VALUES(1);
		CREATE TABLE jobs(id INTEGER PRIMARY KEY,status TEXT,message TEXT);
		INSERT INTO jobs VALUES(86,'failed','材质效果图须为 1024×1024，请重试')`); err != nil {
		t.Fatal(err)
	}
	apply := func(up func(*sql.Tx) error) {
		t.Helper()
		tx, err := app.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = up(tx); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	apply(migratePropAppearances)
	spec := geometry.Spec{Shape: "box", SizeCM: geometry.Size{W: 12, D: 10, H: 6}}
	if _, err = app.DB.Exec(`INSERT INTO prop_appearance_sets(id,prop_id,model_version,spec,description,phase,job_id,created_by,created_at)
		VALUES(7,1,1,?,'浅棕皮革','preview_pending',86,1,'legacy')`, core.JS(spec)); err != nil {
		t.Fatal(err)
	}
	apply(migratePropAppearanceBatches)
	set, err := getAppearance(context.Background(), app.DB, 1, 7)
	if err != nil || set.BatchID != 7 || set.VariantIndex != 1 || set.VariantCount != 1 || set.Description != "浅棕皮革" ||
		set.spec != spec || set.JobID == nil || *set.JobID != 86 || set.Status != "failed" || !strings.Contains(set.Error, "1024×1024") {
		t.Fatal(set, err)
	}
}
