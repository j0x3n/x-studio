package creative

import (
	"context"
	"encoding/base64"
	"image"
	"net/http"
	"net/http/httptest"
	"testing"
	"xstudio/internal/core"
)

func TestWorkbenchForcedProviderFollowsItemJobs(t *testing.T) {
	f := newFixture(t)
	f.source(t)
	tpl := testTemplate("redraw")
	set, _ := f.makeSet(t, tpl, 1)
	f.exec(t, "UPDATE creative_sets SET params=? WHERE id=?", core.JS(Params{AIProvider: "codex"}), set.ID)
	var images, jsonCalls int
	data, _ := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1024)))
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/image":
			images++
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(data)})
		case "/v1/json":
			jsonCalls++
			core.WriteJSON(w, 200, core.Object{"json": passingReview()})
		default:
			t.Errorf("unexpected API path %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL = bridge.URL
	f.c.Cfg.LocalCodexToken = "secret"
	if err := f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(context.Background(), set.ID)
	if err != nil || len(items) != 1 || items[0].OutputAssetID == 0 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if err = f.run(t, "creative.verify", "creative_item", items[0].ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	if err = f.run(t, "creative.item", "creative_item", items[0].ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	if images < 2 || jsonCalls < 3 || f.fake.images.Load() != 0 || f.fake.reviews.Load() != 0 {
		t.Fatalf("bridge images=%d json=%d api images=%d reviews=%d", images, jsonCalls, f.fake.images.Load(), f.fake.reviews.Load())
	}
}
