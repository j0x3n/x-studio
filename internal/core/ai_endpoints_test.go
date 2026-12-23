package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func imageTestJPEG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			im.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func insertTestEndpoint(t *testing.T, a *Core, ep AIEndpoint) int64 {
	t.Helper()
	enabled := 0
	if ep.Enabled {
		enabled = 1
	}
	res, err := a.DB.Exec(`INSERT INTO ai_endpoints(name,protocol,base_url,api_key,text_model,vision_model,image_model,image_alt_model,image_size,reasoning_effort,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ep.Name, ep.Protocol, ep.BaseURL, ep.APIKey, ep.TextModel, ep.VisionModel, ep.ImageModel, ep.ImageAltModel, ep.ImageSize, ep.ReasoningEffort, enabled, Now(), Now())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestAIEndpointValidationNormalizationAndScrubbing(t *testing.T) {
	for _, good := range []string{"custom:1", "custom:42"} {
		if id, ok := ParseCustomProviderID(good); !ok || id <= 0 {
			t.Fatalf("expected valid custom id for %s", good)
		}
	}
	for _, bad := range []string{"", "api", "codex", "custom:", "custom:0", "custom:-1", "custom:01", "custom:+1", "custom:abc"} {
		if _, ok := ParseCustomProviderID(bad); ok {
			t.Fatalf("expected invalid custom id for %q", bad)
		}
	}
	if MaskAPIKey("") != "" || MaskAPIKey("short") != "****" || MaskAPIKey("sk-1234567890abcd") != "sk-1****abcd" {
		t.Fatal("MaskAPIKey mismatch")
	}
	if NormalizeOpenAIBaseURL("https://relay.example.com/v1/chat/completions/") != "https://relay.example.com/v1" {
		t.Fatal("NormalizeOpenAIBaseURL failed")
	}
	if NormalizeGeminiBaseURL("https://generativelanguage.googleapis.com/") != "https://generativelanguage.googleapis.com/v1beta" {
		t.Fatal("NormalizeGeminiBaseURL failed for root")
	}
	if NormalizeGeminiBaseURL("https://relay.example.com/gemini/v1beta/models") != "https://relay.example.com/gemini/v1beta" {
		t.Fatal("NormalizeGeminiBaseURL failed for v1beta/models")
	}
	if !IsGeminiGoogleHost("https://generativelanguage.googleapis.com") || IsGeminiGoogleHost("https://relay.example.com") {
		t.Fatal("IsGeminiGoogleHost mismatch")
	}

	in := AIEndpointInput{
		Name:      "  Gemini Banana 3 ",
		Protocol:  "gemini",
		BaseURL:   "https://generativelanguage.googleapis.com/",
		APIKey:    "AIzaSySecretKey123456",
		TextModel: "models/gemini-2.5-pro",
		ImageModel: "models/gemini-nano-banana-3",
		ImageSize: "2K",
	}
	if err := ValidateAIEndpointInput(&in, true); err != nil {
		t.Fatal(err)
	}
	if in.TextModel != "gemini-2.5-pro" || in.ImageModel != "gemini-nano-banana-3" || in.BaseURL != "https://generativelanguage.googleapis.com" {
		t.Fatalf("unexpected normalized input: %+v", in)
	}

	for _, invalid := range []AIEndpointInput{
		{Name: "", Protocol: "gemini", BaseURL: "https://example.com", APIKey: "k"},
		{Name: "x", Protocol: "anthropic", BaseURL: "https://example.com", APIKey: "k"},
		{Name: "x", Protocol: "openai", BaseURL: "ftp://example.com", APIKey: "k"},
		{Name: "x", Protocol: "openai", BaseURL: "https://example.com", APIKey: ""},
		{Name: "x", Protocol: "gemini", BaseURL: "https://example.com", APIKey: "k", ImageSize: "8K"},
		{Name: "x", Protocol: "openai", BaseURL: "https://example.com", APIKey: "k", ReasoningEffort: "ultra"},
	} {
		cp := invalid
		if err := ValidateAIEndpointInput(&cp, true); err == nil {
			t.Fatalf("accepted invalid endpoint input: %+v", invalid)
		}
	}

	for _, validSetting := range []string{
		`{"text":"api","image":"custom:2","apply_to_workbench":true}`,
		`{"text":"codex","image":"codex","apply_to_workbench":false}`,
	} {
		if err := ValidateSetting("ai_providers", json.RawMessage(validSetting)); err != nil {
			t.Fatal(validSetting, err)
		}
	}
	for _, invalidSetting := range []string{
		`{"text":"custom:0"}`,
		`{"image":"custom:abc"}`,
		`{"apply_to_workbench":"yes"}`,
		`{"extra":"codex"}`,
	} {
		if err := ValidateSetting("ai_providers", json.RawMessage(invalidSetting)); err == nil {
			t.Fatalf("accepted invalid ai_providers setting: %s", invalidSetting)
		}
	}

	a := imageTestCore(t, func(http.ResponseWriter, *http.Request) {})
	id := insertTestEndpoint(t, a, AIEndpoint{
		Name: "test", Protocol: "gemini", BaseURL: "https://example.com", APIKey: "secret-relay-token-999", TextModel: "gemini-2.5-pro", Enabled: true,
	})
	if _, err := a.GetAIEndpoint(id); err != nil {
		t.Fatal(err)
	}
	scrubbed := a.SafeAIError("upstream rejected secret-relay-token-999 and private-key")
	if strings.Contains(scrubbed, "secret-relay-token-999") || strings.Contains(scrubbed, "private-key") {
		t.Fatalf("secret leaked in SafeAIError: %s", scrubbed)
	}
}

func TestGeminiNativeTextAndVisionJSON(t *testing.T) {
	var seenKeyHeader, seenAuthHeader atomic.Int64
	var bearerFallback atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models/gemini-2.5-pro:generateContent" {
			t.Errorf("unexpected gemini path: %s", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		if r.Header.Get("x-goog-api-key") != "" {
			seenKeyHeader.Add(1)
		}
		if r.Header.Get("Authorization") != "" {
			seenAuthHeader.Add(1)
		}
		if bearerFallback.Load() && r.Header.Get("Authorization") != "Bearer gemini-relay-key" {
			w.WriteHeader(401)
			return
		}
		var req struct {
			SystemInstruction struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"systemInstruction"`
			Contents []struct {
				Parts []struct {
					Text       string `json:"text"`
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"contents"`
			GenerationConfig struct {
				ResponseMimeType string `json:"responseMimeType"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.GenerationConfig.ResponseMimeType != "application/json" || len(req.SystemInstruction.Parts) != 1 || len(req.Contents) != 1 || len(req.Contents[0].Parts) != 3 || req.Contents[0].Parts[2].InlineData == nil {
			t.Errorf("unexpected gemini payload: %+v", req)
		}
		WriteJSON(w, 200, Object{
			"candidates": []Object{{
				"content": Object{
					"parts": []Object{
						{"thought": true, "text": `{"ok":false}`},
						{"text": "```json\n{\"ok\":true,\"note\":\"ok\"}\n```"},
					},
				},
			}},
		})
	}))
	defer srv.Close()

	a := imageTestCore(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := a.DB.Exec("UPDATE quotas SET month_text=5 WHERE user_id=1"); err != nil {
		t.Fatal(err)
	}
	id := insertTestEndpoint(t, a, AIEndpoint{
		Name: "Gemini", Protocol: "gemini", BaseURL: srv.URL, APIKey: "gemini-relay-key",
		TextModel: "gemini-2.5-pro", VisionModel: "gemini-2.5-pro", Enabled: true,
	})
	ref := ProviderRef(id)
	var out struct {
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}
	ctx := WithTextProvider(imageTestActor(), ref)
	im := image.NewNRGBA(image.Rect(0, 0, 12, 12))
	if err := a.VisionJSON(ctx, "analyze", Object{"hello": 1}, []image.Image{im}, &out); err != nil || !out.OK || out.Note != "ok" {
		t.Fatalf("VisionJSON failed: out=%+v err=%v", out, err)
	}
	if seenKeyHeader.Load() != 1 || seenAuthHeader.Load() != 0 {
		t.Fatalf("unexpected headers: x-goog=%d auth=%d", seenKeyHeader.Load(), seenAuthHeader.Load())
	}

	// Relay requiring Bearer auth should retry once on 401 when host is not googleapis.com.
	bearerFallback.Store(true)
	out = struct {
		OK   bool   `json:"ok"`
		Note string `json:"note"`
	}{}
	if err := a.VisionJSON(ctx, "analyze", Object{"hello": 2}, []image.Image{im}, &out); err != nil || !out.OK {
		t.Fatalf("Bearer fallback failed: out=%+v err=%v", out, err)
	}
	if seenAuthHeader.Load() != 1 {
		t.Fatalf("expected 1 Bearer fallback call, got %d", seenAuthHeader.Load())
	}

	var units int
	var model string
	if err := a.DB.QueryRow("SELECT model,sum(units) FROM ai_usage WHERE kind='text' GROUP BY model").Scan(&model, &units); err != nil || model != "gemini-2.5-pro" || units != 2 {
		t.Fatalf("unexpected usage: model=%s units=%d err=%v", model, units, err)
	}
}

func TestGeminiNanoBanana3ImageMaskAndNative(t *testing.T) {
	var calls atomic.Int64
	var failFirst atomic.Bool
	var returnJPEG atomic.Bool
	var wantPath string
	var wantAspect string
	var wantImageSize string
	var returnW, returnH int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.Path != wantPath && !(failFirst.Load() && n == 1) {
			t.Errorf("path=%s want=%s", r.URL.Path, wantPath)
		}
		var req struct {
			Contents []struct {
				Parts []struct {
					Text       string `json:"text"`
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
				} `json:"parts"`
			} `json:"contents"`
			GenerationConfig struct {
				ResponseModalities []string `json:"responseModalities"`
				ImageConfig        struct {
					AspectRatio string `json:"aspectRatio"`
					ImageSize   string `json:"imageSize"`
				} `json:"imageConfig"`
			} `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if failFirst.Load() && n == 1 {
			w.WriteHeader(500)
			return
		}
		if req.GenerationConfig.ImageConfig.AspectRatio != wantAspect || req.GenerationConfig.ImageConfig.ImageSize != wantImageSize {
			t.Errorf("imageConfig=%+v want aspect=%s size=%s", req.GenerationConfig.ImageConfig, wantAspect, wantImageSize)
		}
		if len(req.GenerationConfig.ResponseModalities) != 2 {
			t.Errorf("unexpected modalities: %+v", req.GenerationConfig.ResponseModalities)
		}
		var rawBytes []byte
		if returnJPEG.Load() {
			rawBytes = imageTestJPEG(t, returnW, returnH, color.NRGBA{B: 220, A: 255})
		} else {
			rawBytes = imageTestPNG(t, fmt.Sprintf("%dx%d", returnW, returnH))
		}
		thoughtBytes := imageTestPNG(t, "512x512")
		WriteJSON(w, 200, Object{
			"candidates": []Object{{
				"content": Object{
					"parts": []Object{
						{"thought": true, "inlineData": Object{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(thoughtBytes)}},
						{"inline_data": Object{"mime_type": "image/png", "data": base64.StdEncoding.EncodeToString(rawBytes)}},
					},
				},
			}},
		})
	}))
	defer srv.Close()

	a := imageTestCore(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := a.DB.Exec("UPDATE quotas SET month_images=10 WHERE user_id=1"); err != nil {
		t.Fatal(err)
	}
	id := insertTestEndpoint(t, a, AIEndpoint{
		Name: "Banana 3", Protocol: "gemini", BaseURL: srv.URL, APIKey: "banana-key",
		TextModel: "gemini-2.5-pro", ImageModel: "gemini-nano-banana-3", ImageAltModel: "gemini-3-pro-image", Enabled: true,
	})
	ctx := WithImageProvider(imageTestActor(), ProviderRef(id))

	// 1. Portrait 2:3 with Banana 3 default 2K -> normalized to 1024x1536
	wantPath = "/v1beta/models/gemini-nano-banana-3:generateContent"
	wantAspect, wantImageSize = "2:3", "2K"
	returnW, returnH = 1664, 2496
	returnJPEG.Store(true)
	info := &ImageInfo{}
	out, err := a.GenerateImage(WithImageInfo(ctx, info), "portrait pearl", "1024x1536")
	if err != nil {
		t.Fatal(err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil || format != "png" || cfg.Width != 1024 || cfg.Height != 1536 || info.Model != "gemini-nano-banana-3" || info.Returned != "1664x2496" {
		t.Fatalf("portrait mismatch: cfg=%+v format=%s info=%+v err=%v", cfg, format, info, err)
	}

	// 2. Mask edit restores protected pixels on JPEG output
	wantAspect, wantImageSize = "1:1", "2K"
	returnW, returnH = 2048, 2048
	orig := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	mask := image.NewNRGBA(orig.Bounds())
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			orig.SetNRGBA(x, y, color.NRGBA{R: 250, A: 255})
			if x >= 512 {
				mask.SetNRGBA(x, y, color.NRGBA{A: 255})
			}
		}
	}
	maskedOut, err := a.EditImageMask(ctx, "edit", []image.Image{orig}, mask, "1024x1024")
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(bytes.NewReader(maskedOut))
	if err != nil {
		t.Fatal(err)
	}
	if color.NRGBAModel.Convert(im.At(900, 100)) != (color.NRGBA{R: 250, A: 255}) {
		t.Fatalf("protected pixel overwritten: %+v", im.At(900, 100))
	}

	// 3. EditImageNative preserves un-resampled 2048x2048 and falls back to alternate model
	returnJPEG.Store(false)
	failFirst.Store(true)
	calls.Store(0)
	wantPath = "/v1beta/models/gemini-3-pro-image:generateContent"
	wantAspect, wantImageSize = "1:1", "2K"
	returnW, returnH = 2048, 2048
	nativeInfo := &ImageInfo{}
	nativeOut, err := a.EditImageNative(WithImageInfo(ctx, nativeInfo), "native material", []image.Image{orig}, "1024x1024")
	if err != nil || nativeInfo.Model != "gemini-3-pro-image" || !nativeInfo.Fallback || nativeInfo.Returned != "2048x2048" {
		t.Fatalf("native fallback mismatch: info=%+v err=%v", nativeInfo, err)
	}
	nativeCfg, _, _ := image.DecodeConfig(bytes.NewReader(nativeOut))
	if nativeCfg.Width != 2048 || nativeCfg.Height != 2048 {
		t.Fatalf("native output resampled: %+v", nativeCfg)
	}

	// 4. gemini-2.5-flash-image omits imageSize
	if _, err := a.DB.Exec("UPDATE ai_endpoints SET image_model='gemini-2.5-flash-image', image_alt_model='' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	failFirst.Store(false)
	wantPath = "/v1beta/models/gemini-2.5-flash-image:generateContent"
	wantAspect, wantImageSize = "3:2", ""
	returnW, returnH = 1536, 1024
	if _, err := a.GenerateImage(ctx, "landscape", "1536x1024"); err != nil {
		t.Fatal(err)
	}
}

func TestOpenAICustomEndpointTestAndWorkbenchDefaults(t *testing.T) {
	var seenReasoning bool
	var seenQuality bool
	var seenResponseFormat bool
	var sendURLOnly atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			WriteJSON(w, 200, Object{"data": []Object{{"id": "gpt-5.4"}, {"id": "gemini-nano-banana-3"}}})
		case "/v1/chat/completions":
			var req Object
			_ = json.NewDecoder(r.Body).Decode(&req)
			_, seenReasoning = req["reasoning_effort"]
			WriteJSON(w, 200, Object{
				"choices": []Object{{
					"message": Object{
						"content": []Object{{"type": "text", "text": `{"ok":true}`}},
					},
				}},
			})
		case "/v1/images/generations":
			var req Object
			_ = json.NewDecoder(r.Body).Decode(&req)
			_, seenQuality = req["quality"]
			seenResponseFormat = req["response_format"] == "b64_json"
			if sendURLOnly.Load() {
				WriteJSON(w, 200, Object{"data": []Object{{"url": "http://internal.example/a.png"}}})
				return
			}
			jpegBytes := imageTestJPEG(t, 1024, 1024, color.NRGBA{G: 200, A: 255})
			WriteJSON(w, 200, Object{"data": []Object{{"b64_json": base64.StdEncoding.EncodeToString(jpegBytes)}}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	a := imageTestCore(t, func(http.ResponseWriter, *http.Request) {})
	if _, err := a.DB.Exec("UPDATE quotas SET month_images=10, month_text=10 WHERE user_id=1"); err != nil {
		t.Fatal(err)
	}
	if a.WorkbenchTextProvider() != "codex" || a.WorkbenchImageProvider() != "codex" {
		t.Fatal("default workbench providers must remain codex")
	}

	id := insertTestEndpoint(t, a, AIEndpoint{
		Name: "OpenAI Relay", Protocol: "openai", BaseURL: srv.URL + "/v1", APIKey: "relay-secret-abc",
		TextModel: "gpt-5.4", ImageModel: "gemini-nano-banana-3", Enabled: true,
	})
	ref := ProviderRef(id)

	var chatOut struct {
		OK bool `json:"ok"`
	}
	if err := a.AIJSON(WithTextProvider(imageTestActor(), ref), "", "ping", "hi", &chatOut); err != nil || !chatOut.OK || seenReasoning {
		t.Fatalf("custom openai chat failed: out=%+v seenReasoning=%v err=%v", chatOut, seenReasoning, err)
	}

	out, err := a.GenerateImage(WithImageProvider(imageTestActor(), ref), "cube", "1024x1024")
	if err != nil || seenQuality || !seenResponseFormat {
		t.Fatalf("custom openai image failed: seenQuality=%v seenResponseFormat=%v err=%v", seenQuality, seenResponseFormat, err)
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(out)); err != nil || format != "png" || cfg.Width != 1024 {
		t.Fatalf("expected PNG conversion from JPEG, got %+v %s %v", cfg, format, err)
	}

	sendURLOnly.Store(true)
	if _, err := a.GenerateImage(WithImageProvider(imageTestActor(), ref), "cube", "1024x1024"); err == nil {
		t.Fatal("url-only image response should be rejected")
	}
	sendURLOnly.Store(false)

	ep, err := a.GetAIEndpoint(id)
	if err != nil {
		t.Fatal(err)
	}
	pingRes := a.TestAIEndpoint(context.Background(), ep, "ping")
	if !pingRes.OK || len(pingRes.Models) != 2 {
		t.Fatalf("ping failed: %+v", pingRes)
	}
	imgRes := a.TestAIEndpoint(context.Background(), ep, "image")
	if !imgRes.OK || imgRes.ImageSize != "1024x1024" {
		t.Fatalf("image test failed: %+v", imgRes)
	}

	// Verify workbench routing behavior
	if _, err := a.DB.Exec(`INSERT OR REPLACE INTO settings(key,value,updated_at) VALUES('ai_providers',?,?)`, JS(Object{"text": ref, "image": ref}), Now()); err != nil {
		t.Fatal(err)
	}
	if a.WorkbenchTextProvider() != ref || a.WorkbenchImageProvider() != ref {
		t.Fatalf("expected custom workbench provider, got text=%s image=%s", a.WorkbenchTextProvider(), a.WorkbenchImageProvider())
	}
	if _, err := a.DB.Exec(`INSERT OR REPLACE INTO settings(key,value,updated_at) VALUES('ai_providers',?,?)`, JS(Object{"text": ref, "image": ref, "apply_to_workbench": false}), Now()); err != nil {
		t.Fatal(err)
	}
	if a.WorkbenchTextProvider() != "codex" || a.WorkbenchImageProvider() != "codex" {
		t.Fatal("apply_to_workbench=false must keep workbench on codex")
	}

	// apply_to_workbench=true with api side missing AIKey falls back to codex when LocalCodex is configured
	a.Cfg.AIKey = ""
	a.Cfg.LocalCodexURL, a.Cfg.LocalCodexToken = srv.URL, "codex-tok"
	if _, err := a.DB.Exec(`INSERT OR REPLACE INTO settings(key,value,updated_at) VALUES('ai_providers',?,?)`, JS(Object{"text": "api", "image": ref, "apply_to_workbench": true}), Now()); err != nil {
		t.Fatal(err)
	}
	if a.WorkbenchTextProvider() != "codex" || a.WorkbenchImageProvider() != ref {
		t.Fatalf("expected text=codex and image=%s, got text=%s image=%s", ref, a.WorkbenchTextProvider(), a.WorkbenchImageProvider())
	}
}
