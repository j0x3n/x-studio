package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"testing"
)

func TestLocalCodexMaskRestoresProtectedPixels(t *testing.T) {
	original := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	generated := image.NewNRGBA(original.Bounds())
	mask := image.NewNRGBA(original.Bounds())
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			original.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
			generated.SetNRGBA(x, y, color.NRGBA{B: 255, A: 255})
			if x >= 512 {
				mask.SetNRGBA(x, y, color.NRGBA{A: 255})
			}
		}
	}
	var b bytes.Buffer
	png.Encode(&b, generated)
	data, err := restoreMaskedImage(b.Bytes(), original, mask, "1024x1024")
	if err != nil {
		t.Fatal(err)
	}
	result, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if color.NRGBAModel.Convert(result.At(100, 100)) != (color.NRGBA{B: 255, A: 255}) || color.NRGBAModel.Convert(result.At(900, 100)) != (color.NRGBA{R: 255, A: 255}) {
		t.Fatal("mask changed protected pixels or discarded edited pixels")
	}
	small := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	small.SetNRGBA(1, 0, color.NRGBA{A: 255})
	fitted := fitEditMask(small, 1024, 1024)
	_, _, _, editable := fitted.At(100, 512).RGBA()
	_, _, _, padding := fitted.At(100, 10).RGBA()
	if editable != 0 || padding != 65535 {
		t.Fatal("resizing mask lost transparent edit region or unprotected padding")
	}
}

func TestLocalCodexImageRoutingAndNoAPIFallback(t *testing.T) {
	calls := 0
	a := imageTestCore(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v1/image" || r.Header.Get("Authorization") != "Bearer bridge-secret" {
			t.Errorf("wrong route or authentication")
		}
		WriteJSON(w, 200, Object{"png": base64.StdEncoding.EncodeToString(imageTestPNG(t))})
	})
	a.Cfg.LocalCodexURL = a.Cfg.AIBaseURL
	a.Cfg.LocalCodexToken = "bridge-secret"
	a.Cfg.AIKey = ""
	_, err := a.DB.Exec(`INSERT INTO settings(key,value,updated_at) VALUES('ai_providers','{"image":"codex"}','')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.GenerateImage(imageTestActor(), "test", "1024x1024"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal(calls)
	}
	a.Cfg.LocalCodexToken = ""
	if _, err = a.GenerateImage(imageTestActor(), "test", "1024x1024"); err == nil {
		t.Fatal("missing bridge silently fell back")
	}
	if calls != 1 {
		t.Fatal("unexpected API call")
	}
}
func TestLocalCodexJSONUsesLocalRoute(t *testing.T) {
	a := imageTestCore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/json" {
			t.Fatal(r.URL.Path)
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if req["prompt"] != "diagnose" {
			t.Error("prompt lost")
		}
		WriteJSON(w, 200, Object{"json": Object{"ok": true}})
	})
	a.Cfg.LocalCodexURL = a.Cfg.AIBaseURL
	a.Cfg.LocalCodexToken = "secret"
	a.Cfg.AIKey = ""
	var out struct {
		OK bool `json:"ok"`
	}
	if err := a.LocalCodexJSON(WithAIActor(context.Background(), AIActor{UserID: 1, Feature: "ops_advice"}), "diagnose", Object{"facts": 1}, &out); err != nil || !out.OK {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestForcedLocalCodexVisionAndImageNoFallback(t *testing.T) {
	calls := 0
	fail := false
	a := imageTestCore(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if fail {
			http.Error(w, "secret bridge details", 500)
			return
		}
		if r.URL.Path != "/v1/json" {
			t.Errorf("unexpected route %s", r.URL.Path)
			return
		}
		var req struct {
			Content    []string `json:"content"`
			References []string `json:"references"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.References) != 1 || len(req.Content) != 3 || req.Content[1] != "[参考图 1]" {
			t.Errorf("invalid request: %+v", req)
		}
		WriteJSON(w, 200, Object{"json": Object{"ok": true}})
	})
	a.Cfg.LocalCodexURL, a.Cfg.LocalCodexToken, a.Cfg.AIKey = a.Cfg.AIBaseURL, "bridge-secret", ""
	var b bytes.Buffer
	png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	content := []Object{{"type": "text", "text": "before"}, {"type": "image_url", "image_url": Object{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())}}, {"type": "text", "text": "after"}}
	ctx := WithLocalCodex(imageTestActor())
	var out struct {
		OK bool `json:"ok"`
	}
	if err := a.AIJSON(ctx, "", "identify", content, &out); err != nil || !out.OK {
		t.Fatalf("%+v %v", out, err)
	}
	content[1]["image_url"] = Object{"url": "https://example.com/image.png"}
	if err := a.AIJSON(ctx, "", "identify", content, &out); err == nil || calls != 1 {
		t.Fatal("remote URL accepted")
	}
	fail = true
	a.Cfg.AIKey = "api-secret"
	if err := a.AIJSON(ctx, "", "identify", "text", &out); err == nil {
		t.Fatal("bridge failure accepted")
	}
	if _, err := a.GenerateImage(ctx, "generate", "1024x1024"); err == nil {
		t.Fatal("bridge failure accepted")
	}
	if calls != 3 {
		t.Fatalf("unexpected fallback: %d calls", calls)
	}
	if _, err := a.GenerateImage(ctx, "generate", "100x100"); err == nil || calls != 3 {
		t.Fatal("invalid size accepted")
	}
	refs := make([]image.Image, 4)
	for i := range refs {
		refs[i] = image.NewNRGBA(image.Rect(0, 0, 1, 1))
	}
	if _, err := a.EditImageSize(ctx, "edit", refs, "1024x1024"); err == nil || calls != 3 {
		t.Fatal("too many references accepted")
	}
}
