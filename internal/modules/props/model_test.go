package props

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/localcodex"
)

func modelFixture(t *testing.T, respond func(localcodex.Request) modelSuggestion) *propFixture {
	t.Helper()
	f := newPropFixture(t)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/json" || r.Header.Get("Authorization") != "Bearer bridge-test" {
			t.Errorf("unexpected Codex request: %s", r.URL.Path)
			http.Error(w, "unexpected request", 400)
			return
		}
		var request localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", 400)
			return
		}
		out := respond(request)
		core.WriteJSON(w, 200, localcodex.Response{JSON: json.RawMessage(core.JS(out))})
	}))
	t.Cleanup(bridge.Close)
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "bridge-test"
	return f
}

func testSuggestion() modelSuggestion {
	return modelSuggestion{Name: "翻盖礼盒", Description: "浅红色翻盖礼盒", Spec: &geometry.Spec{
		Shape: "hinged_box", SizeCM: geometry.Size{W: 13, D: 10, H: 4}, LidAngle: 92, WallCM: 0.3, Color: "#de4e44",
	}}
}

func submitModel(t *testing.T, f *propFixture, input any, status int, photos ...[]byte) core.Object {
	t.Helper()
	var data bytes.Buffer
	writer := multipart.NewWriter(&data)
	if err := writer.WriteField("input", core.JS(input)); err != nil {
		t.Fatal(err)
	}
	for _, photo := range photos {
		part, err := writer.CreateFormFile("photos", "model.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(photo); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest("POST", f.server.URL+"/api/prop-models", &data)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("X-Requested-With", "fetch")
	response, err := f.client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != status {
		t.Fatalf("submit model: %d want %d: %s %v", response.StatusCode, status, raw, err)
	}
	var out core.Object
	if err = json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func draftPath(created core.Object) string {
	return fmt.Sprintf("/api/prop-models/%d", int64(created["draft"].(map[string]any)["id"].(float64)))
}

func TestPropModelDraftConfirmAndRevision(t *testing.T) {
	calls := make(chan localcodex.Request, 4)
	f := modelFixture(t, func(req localcodex.Request) modelSuggestion {
		calls <- req
		return testSuggestion()
	})
	legacy := propID(t, f.request(t, "POST", "/api/props", core.Object{
		"name": "旧礼盒", "description": "旧图片道具", "kind": "container", "size_cm": core.Object{"w": 11},
	}, 201))
	legacyPath := fmt.Sprintf("/api/props/%d", legacy)
	picture := solidPNG(t, 32, 18, color.NRGBA{R: 128, A: 255})
	oldRef := f.upload(t, legacy, picture, "main", true, 201)["ref"].(map[string]any)
	size := SizeCM{W: 18, D: 12, H: 6}
	created := submitModel(t, f, modelDraftInput{Mode: "description", Prompt: "制作翻盖礼盒", PropID: &legacy, KnownSizeCM: &size}, 202)
	if created["draft"].(map[string]any)["status"] != "queued" {
		t.Fatal(created)
	}
	job := f.wait(t, int64(created["job_id"].(float64)))
	if job.Status != "done" || job.Kind != modelJobKind || job.TargetType != "prop_model" {
		t.Fatal(job)
	}
	call := <-calls
	input := core.JSONObj(string(call.Content))
	if len(call.References) != 0 || input["mode"] != "description" || input["prompt"] != "制作翻盖礼盒" {
		t.Fatal(input, len(call.References))
	}
	var feature string
	if err := f.c.DB.QueryRow("SELECT feature FROM ai_usage WHERE job_id=?", job.ID).Scan(&feature); err != nil || feature != "prop_model_suggest" {
		t.Fatal(feature, err)
	}
	draftPath := draftPath(created)
	draft := f.request(t, "GET", draftPath, nil, 200)["draft"].(map[string]any)
	if draft["size_basis"] != "provided" || draft["status"] != "done" {
		t.Fatal(draft)
	}
	if items := f.request(t, "GET", fmt.Sprintf("/api/prop-models?prop_id=%d", legacy), nil, 200)["items"].([]any); len(items) != 1 {
		t.Fatal(items)
	}
	original := f.request(t, "GET", legacyPath, nil, 200)["prop"].(map[string]any)
	if original["model"] != nil || original["size_cm"].(map[string]any)["w"] != float64(11) {
		t.Fatal(original)
	}
	spec := testSuggestion().Spec
	body := core.Object{"name": draft["name"], "description": draft["description"], "spec": spec, "revision": draft["revision"]}
	f.request(t, "POST", draftPath+"/confirm", body, 400)
	spec.SizeCM = geometry.Size(size)
	preview := f.request(t, "POST", "/api/prop-models/preview", core.Object{"spec": spec}, 200)
	if len(preview["mesh"].(map[string]any)["triangles"].([]any)) == 0 {
		t.Fatal(preview)
	}
	f.exec(t, `CREATE TRIGGER reject_model_audit BEFORE INSERT ON audit_log WHEN NEW.action='prop.model_confirm'
		BEGIN SELECT raise(ABORT,'simulated audit failure'); END`)
	f.request(t, "POST", draftPath+"/confirm", body, 500)
	unchanged := f.request(t, "GET", legacyPath, nil, 200)["prop"].(map[string]any)
	files, err := os.ReadDir(filepath.Join(f.c.Cfg.DataDir, "props", fmt.Sprint(legacy)))
	if err != nil || len(files) != 1 || unchanged["model"] != nil || unchanged["cover_ref_id"] != oldRef["id"] {
		t.Fatal(unchanged, files, err)
	}
	f.exec(t, "DROP TRIGGER reject_model_audit")
	confirmed := f.request(t, "POST", draftPath+"/confirm", body, 200)["prop"].(map[string]any)
	model := confirmed["model"].(map[string]any)
	if confirmed["id"] != float64(legacy) || model["version"] != float64(1) || model["source"] != "description" || model["size_basis"] != "provided" {
		t.Fatal(confirmed)
	}
	refs := confirmed["refs"].([]any)
	if len(refs) != 6 || refs[0].(map[string]any)["status"] != "discarded" || refs[0].(map[string]any)["id"] != oldRef["id"] {
		t.Fatal(refs)
	}
	for _, item := range refs[1:] {
		ref := item.(map[string]any)
		if ref["source"] != "model" || ref["status"] != "locked" || ref["model"] != "parametric:v1" {
			t.Fatal(ref)
		}
	}
	main := refs[1].(map[string]any)
	readRef := func(ref core.Object) []byte {
		t.Helper()
		res, err := f.client.Get(f.server.URL + ref["url"].(string))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 {
			t.Fatal(res.StatusCode, err)
		}
		return raw
	}
	mainBytes := readRef(main)
	render, _, err := image.Decode(bytes.NewReader(mainBytes))
	if err != nil || render.Bounds().Dx() != modelReferenceSize || render.Bounds().Dy() != modelReferenceSize {
		t.Fatal(err)
	}
	colorSeen := false
	for y := 0; y < render.Bounds().Dy(); y += 12 {
		for x := 0; x < render.Bounds().Dx(); x += 12 {
			r, g, b, a := render.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			colorSeen = true
			if r <= g || r <= b {
				t.Fatal("reference color differs from spec", r, g, b, a)
			}
		}
	}
	if _, _, _, a := render.At(0, 0).RGBA(); !colorSeen || a != 0 {
		t.Fatal("expected a tinted model on a transparent background")
	}
	after := f.request(t, "GET", draftPath, nil, 200)["draft"].(map[string]any)
	if after["status"] != "confirmed" || after["confirmed_prop_id"] != float64(legacy) {
		t.Fatal(after)
	}
	f.request(t, "POST", draftPath+"/confirm", body, 409)
	f.request(t, "PATCH", legacyPath, core.Object{"size_cm": SizeCM{W: 32}}, 409)
	f.request(t, "POST", legacyPath+"/views", core.Object{"views": []string{"left"}}, 409)
	f.request(t, "POST", fmt.Sprintf("%s/refs/%d/lock", legacyPath, int64(oldRef["id"].(float64))), nil, 409)
	spec.SizeCM.W = 20
	f.request(t, "POST", legacyPath+"/model", core.Object{"expected_version": 0, "spec": spec}, 409)
	revised := f.request(t, "POST", legacyPath+"/model", core.Object{"expected_version": 1, "spec": spec}, 200)["prop"].(map[string]any)
	model = revised["model"].(map[string]any)
	if model["version"] != float64(2) || model["source"] != "manual" || revised["size_cm"].(map[string]any)["w"] != float64(20) {
		t.Fatal(revised)
	}
	f.request(t, "GET", legacyPath+"/model/mesh", nil, 200)
	if !bytes.Equal(readRef(main), mainBytes) || !bytes.Equal(readRef(oldRef), picture) || len(f.ai.list()) != 0 {
		t.Fatal("history changed or image generation was called")
	}
}

func TestPropModelRecommendationAndOriginalPhotos(t *testing.T) {
	calls := make(chan localcodex.Request, 4)
	f := modelFixture(t, func(req localcodex.Request) modelSuggestion {
		calls <- req
		return testSuggestion()
	})
	created := submitModel(t, f, modelDraftInput{Mode: "recommend", Prompt: "适合拍摄细手链的布景"}, 202)
	job := f.wait(t, int64(created["job_id"].(float64)))
	if job.Status != "done" {
		t.Fatal(job)
	}
	call := <-calls
	if input := core.JSONObj(string(call.Content)); input["mode"] != "recommend" || len(call.References) != 0 {
		t.Fatal(input, len(call.References))
	}
	photo := solidPNG(t, 40, 25, color.NRGBA{G: 140, A: 255})
	known := SizeCM{W: 21}
	submitModel(t, f, modelDraftInput{Mode: "photo"}, 400)
	submitModel(t, f, modelDraftInput{Mode: "photo"}, 400, []byte("not an image"))
	created = submitModel(t, f, modelDraftInput{Mode: "photo", KnownSizeCM: &known}, 202, photo)
	job = f.wait(t, int64(created["job_id"].(float64)))
	if job.Status != "done" {
		t.Fatal(job)
	}
	call = <-calls
	if input := core.JSONObj(string(call.Content)); input["mode"] != "photo" || len(call.References) != 1 {
		t.Fatal(input, len(call.References))
	}
	refBytes, err := base64.StdEncoding.DecodeString(call.References[0])
	if err != nil {
		t.Fatal(err)
	}
	ref, _, err := image.Decode(bytes.NewReader(refBytes))
	if err != nil {
		t.Fatal(err)
	}
	_, g, _, _ := ref.At(10, 10).RGBA()
	if g != 140*257 {
		t.Fatal("bridge did not receive the submitted photo", g)
	}
	var savedHash, source string
	var saved []byte
	if err = f.c.DB.QueryRow("SELECT sha256,source,data FROM prop_model_photos WHERE draft_id=?", job.TargetID).Scan(&savedHash, &source, &saved); err != nil ||
		savedHash != photoHash(photo) || source != "upload" || !bytes.Equal(saved, photo) {
		t.Fatal(savedHash, source, err)
	}
	draft := f.request(t, "GET", draftPath(created), nil, 200)["draft"].(map[string]any)
	var warnings []string
	if err := json.Unmarshal([]byte(core.JS(draft["warnings"])), &warnings); err != nil {
		t.Fatal(err)
	}
	if draft["size_basis"] != "suggested" || !slices.Contains(warnings, "照片未覆盖的结构为推测，请核对。") {
		t.Fatal(draft)
	}
	spec := draft["spec"].(map[string]any)
	if spec["size_cm"].(map[string]any)["w"] != float64(21) {
		t.Fatal(spec)
	}
	confirmed := f.request(t, "POST", draftPath(created)+"/confirm", core.Object{"name": draft["name"], "description": draft["description"], "spec": spec}, 200)["prop"].(map[string]any)
	if model := confirmed["model"].(map[string]any); model["source"] != "photo" || model["size_basis"] != "suggested" {
		t.Fatal(model)
	}
}

func TestPropModelDraftScopeRechecked(t *testing.T) {
	called := make(chan struct{}, 2)
	release := make(chan struct{}, 2)
	f := modelFixture(t, func(_ localcodex.Request) modelSuggestion {
		called <- struct{}{}
		select {
		case <-release:
		case <-time.After(10 * time.Second):
		}
		return testSuggestion()
	})
	defer func() { release <- struct{}{} }()
	var password []byte
	if err := f.c.DB.QueryRow("SELECT password_hash FROM users WHERE id=1").Scan(&password); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO roles(id,key,name,scope,perms,created_at) VALUES(99,'model-owner','模型编辑员','shops',?,?)", core.JS([]string{core.ProductView, core.CreativeTemplate}), core.Now())
	f.exec(t, "INSERT INTO users(id,username,password_hash,display_name,role_id,created_at) VALUES(99,'model-owner',?,'模型编辑员',99,?)", password, core.Now())
	f.exec(t, "INSERT INTO shops(id,name,platform,language,created_at) VALUES(99,'其他店铺','taobao','zh-CN',?)", core.Now())
	f.exec(t, "INSERT INTO user_shops(user_id,shop_id) VALUES(99,1)")
	admin := f.client
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar}
	f.request(t, "POST", "/api/login", core.Object{"username": "model-owner", "password": "password123"}, 200)
	owner := f.client
	shop := int64(99)
	input := modelDraftInput{Mode: "description", Prompt: "白色翻盖礼盒", ShopID: &shop}
	submitModel(t, f, input, 404)

	f.c.SetBaseURL("")
	shop = 1
	created := submitModel(t, f, input, 202)
	f.client = admin
	f.request(t, "GET", draftPath(created), nil, 404)
	f.request(t, "POST", draftPath(created)+"/retry", core.Object{"job_id": created["job_id"]}, 404)
	f.exec(t, "DELETE FROM user_shops WHERE user_id=99")
	f.c.SetBaseURL(f.server.URL)
	job := f.wait(t, int64(created["job_id"].(float64)))
	if job.Status != "failed" || len(called) != 0 {
		t.Fatal(job, len(called))
	}

	f.exec(t, "INSERT INTO user_shops(user_id,shop_id) VALUES(99,1)")
	f.client = owner
	created = submitModel(t, f, input, 202)
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("Codex job did not start")
	}
	f.exec(t, "DELETE FROM user_shops WHERE user_id=99")
	release <- struct{}{}
	job = f.wait(t, int64(created["job_id"].(float64)))
	if job.Status != "failed" || !strings.Contains(job.Message, "店铺") {
		t.Fatal(job)
	}
	f.request(t, "GET", draftPath(created), nil, 404)
	f.exec(t, "INSERT INTO user_shops(user_id,shop_id) VALUES(99,1)")
	failed := f.request(t, "GET", draftPath(created), nil, 200)["draft"].(map[string]any)
	if failed["status"] != "failed" || failed["spec"] != nil || failed["error"] == "" {
		t.Fatal(failed)
	}
}

func TestPropModelRetryReusesFailedDraft(t *testing.T) {
	f := newPropFixture(t)
	var online atomic.Bool
	var generations atomic.Int32
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bridge-test" {
			http.Error(w, "unauthorized", 401)
			return
		}
		if r.URL.Path == "/health" {
			if !online.Load() {
				http.Error(w, "unavailable", 503)
				return
			}
			core.WriteJSON(w, 200, core.Object{"available": true})
			return
		}
		generations.Add(1)
		if !online.Load() {
			http.Error(w, "unavailable", 502)
			return
		}
		var call localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil || len(call.References) != 1 || core.JSONObj(string(call.Content))["prompt"] != "原始礼盒照片" {
			t.Error("retry did not reuse the draft inputs", err)
			http.Error(w, "invalid", 400)
			return
		}
		core.WriteJSON(w, 200, localcodex.Response{JSON: json.RawMessage(core.JS(testSuggestion()))})
	}))
	t.Cleanup(bridge.Close)
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "bridge-test"
	photo := solidPNG(t, 40, 25, color.NRGBA{G: 140, A: 255})
	created := submitModel(t, f, modelDraftInput{Mode: "photo", Prompt: "原始礼盒照片", KnownSizeCM: &SizeCM{W: 21}}, 202, photo)
	oldJob := f.wait(t, int64(created["job_id"].(float64)))
	if oldJob.Status != "failed" {
		t.Fatal(oldJob)
	}
	path := draftPath(created)
	input := core.Object{"job_id": oldJob.ID}
	f.request(t, "POST", path+"/retry", input, 503)
	if draft := f.request(t, "GET", path, nil, 200)["draft"].(map[string]any); draft["job_id"] != float64(oldJob.ID) || generations.Load() != 1 {
		t.Fatal("unavailable bridge replaced the failed draft", draft)
	}
	online.Store(true)
	retried := f.request(t, "POST", path+"/retry", input, 202)
	f.request(t, "POST", path+"/retry", input, 409)
	newJob := f.wait(t, int64(retried["job_id"].(float64)))
	if newJob.ID == oldJob.ID || newJob.TargetID != oldJob.TargetID || newJob.Status != "done" || generations.Load() != 2 {
		t.Fatal(oldJob, newJob, generations.Load())
	}
	draft := f.request(t, "GET", path, nil, 200)["draft"].(map[string]any)
	if draft["spec"].(map[string]any)["size_cm"].(map[string]any)["w"] != float64(21) {
		t.Fatal("retry lost the provided dimensions", draft)
	}
	var previous string
	if err := f.c.DB.QueryRow("SELECT status FROM jobs WHERE id=?", oldJob.ID).Scan(&previous); err != nil || previous != "failed" {
		t.Fatal("retry changed the original job", previous, err)
	}
}

func TestSharedRoleCannotWriteGlobalPropModels(t *testing.T) {
	f := modelFixture(t, func(_ localcodex.Request) modelSuggestion {
		t.Error("shared role reached the Codex bridge")
		return testSuggestion()
	})
	spec := testSuggestion().Spec
	model := ModelRecord{Version: 1, Spec: *spec, Source: "manual", SizeBasis: "provided", ConfirmedAt: core.Now()}
	f.exec(t, `INSERT INTO props(id,name,kind,description,size_cm,model_json,created_by,created_at,updated_at)
		VALUES(99,'测试礼盒','container','测试外观',?,?,1,?,?)`, core.JS(spec.SizeCM), core.JS(model), core.Now(), core.Now())
	var password []byte
	if err := f.c.DB.QueryRow("SELECT password_hash FROM users WHERE id=1").Scan(&password); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO roles(id,key,name,scope,perms,created_at) VALUES(99,'shared-model-editor','协作者','shares',?,?)", core.JS([]string{core.ProductView, core.CreativeTemplate}), core.Now())
	f.exec(t, "INSERT INTO users(id,username,password_hash,display_name,role_id,created_at) VALUES(99,'shared-model-editor',?,'协作者',99,?)", password, core.Now())
	jar, _ := cookiejar.New(nil)
	f.client = &http.Client{Jar: jar}
	f.request(t, "POST", "/api/login", core.Object{"username": "shared-model-editor", "password": "password123"}, 200)
	submitModel(t, f, modelDraftInput{Mode: "description", Prompt: "全局翻盖礼盒"}, 403)
	f.request(t, "POST", "/api/props/99/model", core.Object{"expected_version": 1, "spec": spec}, 403)
	var queued int
	if err := f.c.DB.QueryRow("SELECT count(*) FROM jobs WHERE kind=?", modelJobKind).Scan(&queued); err != nil || queued != 0 {
		t.Fatal(queued, err)
	}
	if prop, err := get(context.Background(), f.c.DB, 99); err != nil || prop.Model == nil || prop.Model.Version != 1 {
		t.Fatal(prop, err)
	}
}

func TestPropModelMigrationPreservesLegacyReferences(t *testing.T) {
	app, err := core.New(core.Config{DataDir: t.TempDir(), SessionSecret: strings.Repeat("s", 32)}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err = app.DB.Exec("PRAGMA foreign_keys=ON; CREATE TABLE shops(id INTEGER PRIMARY KEY); CREATE TABLE jobs(id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	module := New(app)
	migrations := module.Migrations()
	migrate := func(index int) {
		t.Helper()
		tx, err := app.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = migrations[index].Up(tx); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	migrate(0)
	if _, err = app.DB.Exec(`INSERT INTO props(id,name,kind,size_cm,cover_ref_id,created_by,created_at,updated_at)
		VALUES(10,'旧礼盒','container','{"w":17}',23,1,'old-created','old-updated');
		INSERT INTO prop_refs(id,prop_id,view,source,status,file,width,height,prompt,model,created_by,created_at)
		VALUES(23,10,'main','ai','locked','old-reference.png',100,200,'old-prompt','old-model',1,'old-created');`); err != nil {
		t.Fatal(err)
	}
	migrate(1)
	migrate(2)
	migrate(3)
	migrate(4)
	prop, err := get(context.Background(), app.DB, 10)
	if err != nil || prop.Model != nil || prop.SizeCM.W != 17 || prop.CoverRefID == nil || *prop.CoverRefID != 23 {
		t.Fatal(prop, err)
	}
	if err = loadPropRefs(context.Background(), app.DB, &prop); err != nil || len(prop.Refs) != 1 {
		t.Fatal(prop.Refs, err)
	}
	ref := prop.Refs[0]
	if ref.ID != 23 || ref.Source != "ai" || ref.Status != "locked" || ref.File != "old-reference.png" || ref.Width != 100 || ref.Height != 200 ||
		ref.Prompt != "old-prompt" || ref.Model != "old-model" || ref.CreatedAt != "old-created" {
		t.Fatal(ref)
	}
	insert := `INSERT INTO prop_refs(prop_id,view,source,status,file,width,height,created_by,created_at)
		VALUES(10,?,'model','locked','new-reference.png',100,200,1,'new-created')`
	if _, err = app.DB.Exec(insert, "left"); err != nil {
		t.Fatal(err)
	}
	if _, err = app.DB.Exec(insert, "bottom"); err != nil {
		t.Fatal(err)
	}
	if _, err = app.DB.Exec(insert, "invalid"); !busy(err) {
		t.Fatal("invalid view bypassed the migrated constraint", err)
	}
	if _, err = app.DB.Exec(insert, "main"); !busy(err) {
		t.Fatal("locked-view uniqueness was not retained", err)
	}
	if _, err = app.DB.Exec("DELETE FROM props WHERE id=10"); err != nil {
		t.Fatal(err)
	}
	var refs int
	if err = app.DB.QueryRow("SELECT count(*) FROM prop_refs").Scan(&refs); err != nil || refs != 0 {
		t.Fatal("reference foreign key cascade was not retained", refs, err)
	}
}
