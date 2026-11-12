package localcodex

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridgeWaitsForBusySlotUntilRequestCanceled(t *testing.T) {
	b := New("must-not-run", "secret", "model", t.TempDir())
	b.slots <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	r := httptest.NewRequest("POST", "/v1/json", strings.NewReader(`{"prompt":"diagnose"}`)).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	started := time.Now()
	b.ServeHTTP(w, r)
	if w.Code != 504 || time.Since(started) < 20*time.Millisecond {
		t.Fatalf("busy bridge did not wait for cancellation: %d", w.Code)
	}
}

func TestBridgeRejectsUnauthenticatedAndInvalidReferenceCount(t *testing.T) {
	b := New("must-not-run", "secret", "model", t.TempDir())
	r := httptest.NewRequest("POST", "/v1/image", strings.NewReader(`{"prompt":"edit","size":"1024x1024","references":["x","x","x","x"]}`))
	w := httptest.NewRecorder()
	b.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	r.Header.Set("Authorization", "Bearer secret")
	w = httptest.NewRecorder()
	b.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
func TestNativeImageOutputUsesCompletedThreadDirectory(t *testing.T) {
	home := t.TempDir()
	thread := "01a1ab3e-8cad-7800-ac99-aaf0de2c8faa"
	dir := filepath.Join(home, "generated_images", thread)
	os.MkdirAll(dir, 0700)
	var data bytes.Buffer
	png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 16, 16)))
	path := filepath.Join(dir, "exec-result.png")
	os.WriteFile(path, data.Bytes(), 0600)
	event := func(thread string) []byte {
		return []byte(`{"type":"thread.started","thread_id":` + string(mustJSON(thread)) + `}` + "\n" + `{"type":"item.completed","item":{"type":"agent_message","text":"Created one PNG image."}}` + "\n" + `{"type":"turn.completed"}`)
	}
	out, err := parseOutput(event(thread), true, home, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	decoded, _ := base64.StdEncoding.DecodeString(out.PNG)
	if !bytes.Equal(decoded, data.Bytes()) {
		t.Fatal("image changed")
	}
	outside := filepath.Join(home, "outside.png")
	os.WriteFile(outside, data.Bytes(), 0600)
	if _, err := parseOutput(event("../../outside"), true, home, time.Now()); err == nil {
		t.Fatal("accepted output outside generated_images")
	}
	if _, err := safeGeneratedPath(home, outside); err == nil {
		t.Fatal("accepted path outside generated_images")
	}
	if _, err := parseOutput([]byte(`{"type":"item.completed","item":{"type":"agent_message","text":"result.png"}}`+"\n"+`{"type":"turn.completed"}`), true, home, time.Now()); err == nil {
		t.Fatal("accepted agent text as native image output")
	}
	if _, err := parseOutput([]byte(`{"type":"thread.started","thread_id":"`+thread+`"}`), true, home, time.Now()); err == nil {
		t.Fatal("accepted unfinished generation")
	}
	if _, err := parseOutput(event("01a1ab3e-8cad-7800-ac99-aaf0de2c8fab"), true, home, time.Now()); err == nil {
		t.Fatal("used a different thread's image")
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	if _, err := parseOutput(event(thread), true, home, time.Now()); err == nil {
		t.Fatal("accepted an old image")
	}
	os.Chtimes(path, time.Now(), time.Now())
	os.WriteFile(filepath.Join(dir, "second.png"), data.Bytes(), 0600)
	if _, err := parseOutput(event(thread), true, home, time.Now()); err == nil {
		t.Fatal("accepted ambiguous multiple images")
	}
}

// The test binary stands in for the CLI and verifies references are real PNG files.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "exec" {
		count := 0
		noImageGeneration, noTools := false, false
		for _, arg := range os.Args {
			noImageGeneration = noImageGeneration || arg == "features.image_generation=false"
			noTools = noTools || arg == "features.view_image=false"
		}
		if !noImageGeneration || !noTools {
			os.Exit(4)
		}
		for i, arg := range os.Args {
			if arg == "-i" && i+1 < len(os.Args) {
				data, err := os.ReadFile(os.Args[i+1])
				if err != nil || !validPNG(data) {
					os.Exit(2)
				}
				count++
			}
		}
		if err := os.WriteFile(os.Getenv("CODEX_TEST_RESULT"), []byte(fmt.Sprint(count)), 0600); err != nil {
			os.Exit(3)
		}
		fmt.Println(`{"type":"item.completed","item":{"type":"agent_message","text":"{\"ok\":true}"}}`)
		fmt.Println(`{"type":"turn.completed"}`)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestVisionJSONReferencesAndLimits(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(t.TempDir(), "count")
	t.Setenv("CODEX_TEST_RESULT", result)
	b := New(exe, "secret", "model", t.TempDir())
	var pngData bytes.Buffer
	png.Encode(&pngData, image.NewNRGBA(image.Rect(0, 0, 2, 2)))
	encoded := base64.StdEncoding.EncodeToString(pngData.Bytes())
	request := func(req Request) int {
		data, _ := json.Marshal(req)
		r := httptest.NewRequest("POST", "/v1/json", bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer secret")
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w.Code
	}
	refs := make([]string, 8)
	for i := range refs {
		refs[i] = encoded
	}
	if status := request(Request{Prompt: "identify", References: refs}); status != 200 {
		t.Fatalf("status %d", status)
	}
	got, err := os.ReadFile(result)
	if err != nil || string(got) != "8" {
		t.Fatalf("references %q: %v", got, err)
	}
	for _, req := range []Request{{Prompt: "x", References: append(refs, encoded)}, {Prompt: "x", Size: "1024x1024"}, {Prompt: "x", Mask: encoded}, {Prompt: "x", NativeResolution: true}} {
		if status := request(req); status != 400 {
			t.Fatalf("accepted invalid request: %d", status)
		}
	}
}

func TestNativeImagePromptAndMaskBoundary(t *testing.T) {
	for size, ratio := range map[string]string{"1024x1024": "1:1", "1024x1536": "2:3", "1536x1024": "3:2"} {
		prompt := imagePrompt(Request{Prompt: "retain material", Size: size, NativeResolution: true})
		if !strings.Contains(prompt, ratio) || !strings.Contains(prompt, "highest native resolution") || strings.Contains(prompt, size) {
			t.Fatal("native prompt still imposes a fixed pixel size", prompt)
		}
		if !strings.Contains(imagePrompt(Request{Size: size}), "Required output pixel size: "+size) {
			t.Fatal("fixed-size request lost its required dimensions")
		}
	}
	b := New("must-not-run", "secret", "model", t.TempDir())
	r := httptest.NewRequest("POST", "/v1/image", strings.NewReader(`{"prompt":"edit","size":"1024x1024","native_resolution":true,"mask":"x","references":["x"]}`))
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	b.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal("native mode accepted a fixed-pixel mask", w.Code)
	}
}
