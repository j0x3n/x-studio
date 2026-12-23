package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"testing"

	"xstudio/internal/localcodex"
)

func TestNativeImagePreservesPixelsAndReferences(t *testing.T) {
	output := imageTestPNG(t, "1254x1254")
	var calls []localcodex.Request
	a := imageTestCore(t, func(w http.ResponseWriter, r *http.Request) {
		var request localcodex.Request
		if r.URL.Path != "/v1/image" || json.NewDecoder(r.Body).Decode(&request) != nil {
			t.Errorf("unexpected image request")
		}
		calls = append(calls, request)
		WriteJSON(w, 200, Object{"png": base64.StdEncoding.EncodeToString(output)})
	})
	a.Cfg.LocalCodexURL, a.Cfg.LocalCodexToken = a.Cfg.AIBaseURL, "test-native"
	if _, err := a.DB.Exec("UPDATE quotas SET month_images=10 WHERE user_id=1"); err != nil {
		t.Fatal(err)
	}
	// An API preference must not redirect the native-material path.
	refs := []image.Image{image.NewNRGBA(image.Rect(0, 0, 2048, 2048))}
	info := &ImageInfo{}
	got, err := a.EditImageNative(WithImageInfo(imageTestActor(), info), "material", refs, "1024x1024")
	if err != nil || !bytes.Equal(got, output) || info.Returned != "1254x1254" || len(calls) != 1 || !calls[0].NativeResolution {
		t.Fatalf("native pixels changed: info=%+v calls=%d err=%v", info, len(calls), err)
	}
	raw, err := base64.StdEncoding.DecodeString(calls[0].References[0])
	config, decodeErr := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || decodeErr != nil || config.Width != 2048 || config.Height != 2048 {
		t.Fatal("native reference was downsampled", config, err, decodeErr)
	}
	got, err = a.EditImageSize(WithLocalCodex(imageTestActor()), "fixed output", refs, "1024x1024")
	config, decodeErr = png.DecodeConfig(bytes.NewReader(got))
	if err != nil || decodeErr != nil || config.Width != 1024 || len(calls) != 2 || calls[1].NativeResolution {
		t.Fatal("fixed-size image behavior changed", config, err, decodeErr)
	}
	for _, size := range []string{"1422x1106", "1106x1422"} {
		output = imageTestPNG(t, size)
		got, err = a.EditImageNative(WithImageInfo(imageTestActor(), info), "material", refs, "1024x1024")
		if err != nil || !bytes.Equal(got, output) || info.Returned != size || !calls[len(calls)-1].NativeResolution {
			t.Fatalf("native rectangular image changed: info=%+v err=%v", info, err)
		}
	}
	if _, err = a.EditImageSize(WithLocalCodex(imageTestActor()), "fixed output", refs, "1024x1024"); err == nil || calls[len(calls)-1].NativeResolution {
		t.Fatal("fixed-size generation accepted a non-square result")
	}
	for _, bad := range [][]byte{imageTestPNG(t, "921x1422"), output[:len(output)/2], []byte("invalid png")} {
		output = bad
		if _, err = a.EditImageNative(imageTestActor(), "material", refs, "1024x1024"); err == nil {
			t.Fatal("invalid native output accepted")
		}
	}
	if len(calls) != 8 {
		t.Fatal("invalid native response was not checked or triggered fallback", len(calls))
	}
	before := len(calls)
	a.Cfg.LocalCodexToken = ""
	if _, err = a.EditImageNative(imageTestActor(), "material", refs, "1024x1024"); err == nil || len(calls) != before {
		t.Fatal("native generation fell back to another provider")
	}
}
