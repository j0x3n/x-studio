package props

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"slices"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/localcodex"
	"xstudio/internal/propappearance"
)

func TestPropAppearanceRegeneratesTrayViewsAndKeepsFrozenHistory(t *testing.T) {
	calls := make(chan localcodex.Request, 12)
	f := appearanceFixture(t, func(request localcodex.Request, count int) bool {
		calls <- request
		return count != 2
	})
	ctx := context.Background()
	spec := geometry.Spec{Shape: "tray", SizeCM: geometry.Size{W: 18, D: 14, H: 2.5}, WallCM: 0.3}
	propID, _, whiteID := seedAppearancePropWithSpec(t, f, spec)
	f.exec(t, "UPDATE prop_refs SET status='discarded' WHERE id=?", whiteID)
	history := seedFiveViewAppearance(t, f, propID, spec, "confirmed", "locked", true)
	f.exec(t, "UPDATE props SET appearance_id=?,cover_ref_id=? WHERE id=?", history.ID, history.Views[0].RefID, propID)
	draft := seedFiveViewAppearance(t, f, propID, spec, "ready", "candidate", true)
	main := draft.Views[0]
	path := fmt.Sprintf("/api/props/%d/appearances", propID)
	setPath := fmt.Sprintf("%s/%d", path, draft.ID)
	request := core.Object{"regenerate": true}

	old := readAppearanceSet(t, f, path, draft.ID)
	if old.Status != "ready" || !old.NeedsViewRegeneration || old.NeedsBottomView || old.Views[1].Camera.Pitch != 35 {
		t.Fatal(old)
	}
	if confirmed := readAppearanceSet(t, f, path, history.ID); !confirmed.Active || confirmed.NeedsViewRegeneration || confirmed.Views[1].Camera.Pitch != 35 {
		t.Fatal(confirmed)
	}
	if result := f.request(t, "POST", setPath+"/confirm", nil, 409); result["error"] != appearanceOutdatedViews {
		t.Fatal(result)
	}
	f.request(t, "POST", setPath+"/views", nil, 409)
	f.request(t, "POST", fmt.Sprintf("%s/%d/views", path, history.ID), request, 409)

	var password []byte
	if err := f.c.DB.QueryRow("SELECT password_hash FROM users WHERE id=1").Scan(&password); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO roles(id,key,name,scope,perms,created_at) VALUES(99,'material-reader','只读','shops',?,?)", core.JS([]string{core.ProductView}), core.Now())
	f.exec(t, "INSERT INTO users(id,username,password_hash,display_name,role_id,created_at) VALUES(99,'material-reader',?,'只读',99,?)", password, core.Now())
	admin := f.client
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar}
	f.request(t, "POST", "/api/login", core.Object{"username": "material-reader", "password": "password123"}, 200)
	f.request(t, "GET", path, nil, 200)
	f.request(t, "POST", setPath+"/views", request, 403)
	f.client = admin

	f.exec(t, `CREATE TRIGGER reject_view_regeneration BEFORE INSERT ON audit_log WHEN NEW.action='props.appearance_views'
		BEGIN SELECT raise(ABORT,'simulated audit failure'); END`)
	f.request(t, "POST", setPath+"/views", request, 500)
	rolledBack := readAppearanceSet(t, f, path, draft.ID)
	if rolledBack.Status != "ready" || !slices.Equal(rolledBack.Views, old.Views) || len(calls) != 0 {
		t.Fatal(rolledBack, len(calls))
	}
	f.exec(t, "DROP TRIGGER reject_view_regeneration")

	f.c.SetBaseURL("")
	queued := f.request(t, "POST", setPath+"/views", request, 202)
	if appearanceSetID(queued) != draft.ID {
		t.Fatal(queued)
	}
	pending := readAppearanceSet(t, f, path, draft.ID)
	if pending.Status != "views_pending" || pending.NeedsViewRegeneration || len(pending.Views) != 1 ||
		pending.Views[0].RefID != main.RefID || pending.Views[0].SHA256 != main.SHA256 || pending.Views[0].Camera != main.Camera {
		t.Fatal(pending)
	}
	f.request(t, "POST", setPath+"/views", request, 409)
	for _, view := range draft.Views[1:] {
		var status string
		if err := f.c.DB.QueryRow("SELECT status FROM prop_refs WHERE id=?", view.RefID).Scan(&status); err != nil || status != "discarded" {
			t.Fatal(status, err)
		}
		if err := propappearance.VerifyView(f.c.Cfg.DataDir, view); err != nil {
			t.Fatal("replaced file was lost", view.RefID, err)
		}
	}
	var audit string
	if err := f.c.DB.QueryRow("SELECT detail FROM audit_log WHERE action='props.appearance_views' AND target_id=? ORDER BY id DESC LIMIT 1", propID).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	var details struct {
		Replaced []propappearance.AppearanceView `json:"replaced_views"`
	}
	if err := json.Unmarshal([]byte(audit), &details); err != nil || !slices.Equal(details.Replaced, old.Views[1:]) {
		t.Fatal(details, err)
	}
	f.c.SetBaseURL(f.server.URL)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "failed" {
		t.Fatal(job)
	}
	partial := readAppearanceSet(t, f, path, draft.ID)
	left, _ := partial.view("left")
	if partial.Status != "failed" || partial.NeedsViewRegeneration || len(partial.Views) != 2 ||
		partial.Views[0] != pending.Views[0] || left.RefID == draft.Views[1].RefID || left.Camera.Pitch != 0 || len(calls) != 2 {
		t.Fatal(partial, len(calls))
	}
	if confirmed := readAppearanceSet(t, f, path, history.ID); !confirmed.Active {
		t.Fatal(confirmed)
	}
	queued = f.request(t, "POST", setPath+"/views", nil, 202)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "done" {
		t.Fatal(job)
	}
	ready := readAppearanceSet(t, f, path, draft.ID)
	if ready.Status != "ready" || ready.NeedsViewRegeneration || ready.NeedsBottomView || len(ready.Views) != 6 ||
		ready.Views[0] != pending.Views[0] || ready.Views[1] != left || len(calls) != 6 {
		t.Fatal(ready, len(calls))
	}

	white, err := renderModelReferences(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	for i, whiteIndex := range []int{1, 2, 2, 3, 4} {
		call := <-calls
		if len(call.References) != 3 {
			t.Fatal("expected white model, structure and approved main references", i, len(call.References))
		}
		raw, err := base64.StdEncoding.DecodeString(call.References[0])
		if err != nil || !bytes.Equal(raw, white[whiteIndex]) {
			t.Fatal("material view differs from white model framing", i, err)
		}
		if whiteIndex == 3 {
			structure := decodeAppearanceRef(t, call.References[1])
			camera := ready.Views[3].Camera
			width, height := structure.Bounds().Dx(), structure.Bounds().Dy()
			x, y, _ := geometry.Project([3]float64{0, (spec.SizeCM.D - spec.WallCM) / 2, spec.SizeCM.H}, camera, width, height)
			if rim, floor := appearancePixel(structure, int(x), int(y)), appearancePixel(structure, width/2, height/2); rim.R <= floor.R {
				t.Fatal("top material reference does not distinguish the rim and floor", rim, floor)
			}
		}
		approved, err := base64.StdEncoding.DecodeString(call.References[2])
		if err != nil || photoHash(approved) != main.SHA256 {
			t.Fatal("material main reference changed", i, err)
		}
	}
	<-calls // The underside request is checked in TestPropAppearanceAddsOnlyMissingBottom.
	for i, angle := range []struct {
		yaw, pitch    float64
		width, height float64
	}{{-90, 0, 14, 2.5}, {90, 0, 14, 2.5}, {0, 90, 18, 14}, {180, 0, 18, 2.5}} {
		view := ready.Views[i+1]
		if view.Camera.Yaw != angle.yaw || view.Camera.Pitch != angle.pitch || view.RefID == draft.Views[i+1].RefID {
			t.Fatal(view)
		}
		im := decodeAppearanceRef(t, base64.StdEncoding.EncodeToString(white[i+1]))
		size := opaqueSize(im)
		// A level tray can only occupy its physical height in the image. The
		// top and inner floor project to lines rather than visible surfaces.
		wantHeight := float64(size.X) * angle.height / angle.width
		if math.Abs(float64(size.Y)-wantHeight) > 1.5 {
			t.Fatal(view.View, size, wantHeight)
		}
	}
	f.request(t, "POST", setPath+"/confirm", nil, 200)
	frozen, err := propappearance.ResolveAppearance(ctx, f.c.DB, propID, history.ID, 1)
	if err != nil || !slices.Equal(frozen.Views, history.Views) {
		t.Fatal(frozen, err)
	}
	if err = propappearance.VerifyAppearanceTextures(f.c.Cfg.DataDir, frozen); err != nil || len(f.ai.list()) != 0 {
		t.Fatal(err, "historical material unreadable or API fallback used")
	}
}

func TestPropAppearanceAddsOnlyMissingBottom(t *testing.T) {
	ctx := context.Background()
	spec := geometry.Spec{Shape: "tray", SizeCM: geometry.Size{W: 18, D: 14, H: 2.5}, WallCM: 0.4}
	ink := color.NRGBA{R: 50, G: 142, B: 72, A: 255}
	landscape := solidPNG(t, 1422, 1106, ink)
	calls := make(chan localcodex.Request, 8)
	f := appearanceFixtureWithImages(t, func(request localcodex.Request, count int) []byte {
		calls <- request
		if count == 1 {
			return nil
		}
		return landscape
	})
	propID, _, _ := seedAppearancePropWithSpec(t, f, spec)
	draft := seedFiveViewAppearance(t, f, propID, spec, "ready", "candidate", false)
	f.exec(t, "UPDATE prop_appearance_sets SET batch_id=?,variant_index=2,variant_count=3 WHERE id=?", draft.ID+100, draft.ID)
	path := fmt.Sprintf("/api/props/%d/appearances", propID)
	setPath := fmt.Sprintf("%s/%d", path, draft.ID)
	old := readAppearanceSet(t, f, path, draft.ID)
	if old.Status != "ready" || !old.NeedsBottomView || old.NeedsViewRegeneration {
		t.Fatal(old)
	}
	if result := f.request(t, "POST", setPath+"/confirm", nil, 409); result["error"] != appearanceMissingBottom {
		t.Fatal(result)
	}

	f.c.SetBaseURL("")
	queued := f.request(t, "POST", setPath+"/views", core.Object{}, 202)
	pending := readAppearanceSet(t, f, path, draft.ID)
	if pending.Status != "views_pending" || pending.NeedsBottomView || !slices.Equal(pending.Views, old.Views) {
		t.Fatal(pending)
	}
	f.request(t, "POST", setPath+"/views", core.Object{}, 409)
	f.c.SetBaseURL(f.server.URL)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "failed" || len(calls) != 1 {
		t.Fatal(job, len(calls))
	}
	failed := readAppearanceSet(t, f, path, draft.ID)
	if failed.Status != "failed" || !failed.NeedsBottomView || !slices.Equal(failed.Views, old.Views) {
		t.Fatal(failed)
	}
	queued = f.request(t, "POST", setPath+"/views", core.Object{}, 202)
	if job := f.wait(t, appearanceJobID(queued)); job.Status != "done" || job.Result["view_count"] != float64(6) || len(calls) != 2 {
		t.Fatal(job, len(calls))
	}
	ready, err := getAppearance(ctx, f.c.DB, propID, draft.ID)
	if err != nil || ready.Status != "ready" || ready.NeedsBottomView || ready.NeedsViewRegeneration || len(ready.Views) != 6 ||
		!slices.Equal(ready.Views[:5], draft.Views) || ready.approvedMain != draft.Views[0].SHA256 ||
		ready.BatchID != old.BatchID || ready.VariantIndex != old.VariantIndex || ready.VariantCount != old.VariantCount {
		t.Fatal(ready, err)
	}
	f.request(t, "POST", setPath+"/views", core.Object{}, 409)
	for range 2 {
		call := <-calls
		if len(call.References) != 3 {
			t.Fatal("bottom requires the white model, structure and approved main", len(call.References))
		}
		main, err := base64.StdEncoding.DecodeString(call.References[2])
		if err != nil || photoHash(main) != draft.Views[0].SHA256 {
			t.Fatal("bottom reference changed the approved main image", err)
		}
		white := decodeAppearanceRef(t, call.References[0])
		size := opaqueSize(white)
		if math.Abs(float64(size.Y)-float64(size.X)*14/18) > 1.5 {
			t.Fatal("bottom does not show the full width and depth of the tray", size)
		}
		guide := decodeAppearanceRef(t, call.References[1])
		center := appearancePixel(guide, 512, 512)
		if guide.Bounds() != white.Bounds() || center != appearancePixel(guide, 512, 202) ||
			center == appearancePixel(guide, 0, 0) {
			t.Fatal("bottom structure does not show one flat, opaque exterior surface", center)
		}
	}

	f.request(t, "POST", setPath+"/confirm", nil, 200)
	f.request(t, "POST", setPath+"/views", core.Object{}, 409)
	snapshot, err := propappearance.ResolveAppearance(ctx, f.c.DB, propID, draft.ID, 1)
	if err != nil || !slices.Equal(snapshot.Views, ready.Views) {
		t.Fatal(snapshot, err)
	}
	textures, err := propappearance.LoadAppearanceTextures(f.c.Cfg.DataDir, snapshot)
	if err != nil || len(textures) != 6 {
		t.Fatal(len(textures), err)
	}
	bottom := textures[5]
	if bottom.Camera != geometry.FitCamera(spec, 0, -90, 1422, 1106) || bottom.Image.Bounds().Size() != image.Pt(1422, 1106) ||
		appearancePixel(bottom.Image, 711, 553) != ink {
		t.Fatal("bottom did not retain its actual dimensions, framing and colors", bottom.Camera)
	}
	instances := []geometry.Instance{{Spec: spec, Textures: textures}}
	below, err := geometry.Render(instances, geometry.FitCamera(spec, 0, -90, 192, 192), 192, 192)
	if err != nil || appearancePixel(below, 96, 96) != ink {
		t.Fatal("exterior bottom did not use the bottom texture", err)
	}
	above, err := geometry.Render(instances, geometry.FitCamera(spec, 0, 90, 192, 192), 192, 192)
	if err != nil {
		t.Fatal(err)
	}
	if center := appearancePixel(above, 96, 96); center != appearancePixel(textures[3].Image, 128, 128) || center == ink {
		t.Fatal("bottom texture was applied to the visible tray interior", center)
	}

	for name, alter := range map[string]func([]propappearance.AppearanceView) []propappearance.AppearanceView{
		"missing back": func(views []propappearance.AppearanceView) []propappearance.AppearanceView {
			return slices.Delete(views, 4, 5)
		},
		"duplicate bottom": func(views []propappearance.AppearanceView) []propappearance.AppearanceView {
			views[4].View, views[4].Camera = views[5].View, views[5].Camera
			return views
		},
		"unknown view": func(views []propappearance.AppearanceView) []propappearance.AppearanceView {
			views[5].View = "other"
			return views
		},
		"wrong bottom camera": func(views []propappearance.AppearanceView) []propappearance.AppearanceView {
			views[5].Camera = views[3].Camera
			return views
		},
	} {
		t.Run(name, func(t *testing.T) {
			invalid := snapshot
			invalid.Views = alter(slices.Clone(snapshot.Views))
			if err := propappearance.VerifyAppearanceTextures(f.c.Cfg.DataDir, invalid); err == nil {
				t.Fatal("invalid frozen view set was accepted")
			}
		})
	}
}

func seedFiveViewAppearance(t *testing.T, f *propFixture, propID int64, spec geometry.Spec, phase, refStatus string, outdated bool) propappearance.AppearanceSnapshot {
	t.Helper()
	snapshot := propappearance.AppearanceSnapshot{ModelVersion: 1, Spec: spec, Description: "玫瑰红哑光皮"}
	module := New(f.c)
	const size = 256
	for _, angle := range appearanceAngles[:5] {
		if outdated && angle.pitch == 0 {
			angle.pitch = 35
		}
		view := propappearance.AppearanceView{View: angle.view, Width: size, Height: size, Camera: geometry.FitCamera(spec, angle.yaw, angle.pitch, size, size)}
		colored := spec
		colored.Color = "#AE3041"
		im, err := geometry.Render([]geometry.Instance{{Spec: colored}}, view.Camera, size, size)
		if err != nil {
			t.Fatal(err)
		}
		var raw bytes.Buffer
		if err = png.Encode(&raw, im); err != nil {
			t.Fatal(err)
		}
		ref, err := module.writeReferenceFile(propID, raw.Bytes(), "png", size, size)
		if err != nil {
			t.Fatal(err)
		}
		err = f.c.DB.QueryRow(`INSERT INTO prop_refs(prop_id,view,source,status,file,width,height,created_by,created_at)
			VALUES(?,?,'ai',?,?,?,?,1,?) RETURNING id`, propID, view.View, refStatus, ref.File, size, size, core.Now()).Scan(&view.RefID)
		if err != nil {
			t.Fatal(err)
		}
		relative, err := module.relativeFile(ref.File)
		if err != nil {
			t.Fatal(err)
		}
		view.File, view.URL, view.SHA256 = filepath.ToSlash(relative), refURL(propID, view.RefID), photoHash(raw.Bytes())
		snapshot.Views = append(snapshot.Views, view)
	}
	err := f.c.DB.QueryRow(`INSERT INTO prop_appearance_sets(prop_id,model_version,spec,description,phase,approved_main_sha256,views,created_by,created_at)
		VALUES(?,1,?,?,?,?,?,1,?) RETURNING id`, propID, core.JS(spec), snapshot.Description, phase, snapshot.Views[0].SHA256,
		core.JS(snapshot.Views), core.Now()).Scan(&snapshot.ID)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func opaqueSize(im image.Image) image.Point {
	bounds := im.Bounds()
	minimum, maximum := bounds.Max, bounds.Min
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if _, _, _, alpha := im.At(x, y).RGBA(); alpha != 0 {
				minimum = image.Pt(min(minimum.X, x), min(minimum.Y, y))
				maximum = image.Pt(max(maximum.X, x+1), max(maximum.Y, y+1))
			}
		}
	}
	return maximum.Sub(minimum)
}
