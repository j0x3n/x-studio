package creative

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"xstudio/internal/core"
	"xstudio/internal/modules/scenes"
)

func fixtureScenePlate(t *testing.T, f *fixture, size string) (scenes.Snapshot, *image.NRGBA) {
	t.Helper()
	w, h := imageSize(size)
	plate := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(plate, plate.Rect, image.NewUniform(color.NRGBA{42, 80, 120, 255}), image.Point{}, draw.Src)
	// 框外的道具和画布边缘都要保留。
	draw.Draw(plate, image.Rect(0, 0, 160, 240), image.NewUniform(color.NRGBA{90, 100, 30, 255}), image.Point{}, draw.Src)
	root := filepath.Join(f.c.Cfg.DataDir, "scenes")
	if err := writePNG(root, "77/locked.png", plate); err != nil {
		t.Fatal(err)
	}
	return scenes.Snapshot{ID: 77, Name: "锁定桌面", Still: "浅色桌面", Plate: &scenes.SnapshotPlate{
		Path: filepath.Join(root, "77", "locked.png"), Size: size, Width: w, Height: h, Box: &[4]float64{0.25, 0.4, 0.5, 0.4},
	}}, plate
}

type capturedSceneEdit struct {
	prompt string
	refs   []*image.NRGBA
	mask   *image.NRGBA
}

func captureSceneEdits(t *testing.T, f *fixture) func() []capturedSceneEdit {
	t.Helper()
	var mu sync.Mutex
	var edits []capturedSceneEdit
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/images/edits" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			copy := r.Clone(r.Context())
			copy.Body = io.NopCloser(bytes.NewReader(body))
			if err = copy.ParseMultipartForm(16 << 20); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			defer copy.MultipartForm.RemoveAll()
			edit := capturedSceneEdit{prompt: copy.FormValue("prompt")}
			for key, files := range copy.MultipartForm.File {
				for _, file := range files {
					opened, err := file.Open()
					if err != nil {
						t.Error(err)
						continue
					}
					im, _, err := image.Decode(opened)
					opened.Close()
					if err != nil {
						t.Error(err)
						continue
					}
					if key == "image" {
						edit.refs = append(edit.refs, nrgba(im))
					} else if key == "mask" {
						edit.mask = nrgba(im)
					}
				}
			}
			mu.Lock()
			edits = append(edits, edit)
			mu.Unlock()
		}
		f.fake.serve(w, r)
	}))
	t.Cleanup(provider.Close)
	f.c.Cfg.AIBaseURL = provider.URL
	return func() []capturedSceneEdit {
		mu.Lock()
		defer mu.Unlock()
		return append([]capturedSceneEdit{}, edits...)
	}
}

func TestScenePlateMaskedGenerationPreservesBackgroundAndRechecks(t *testing.T) {
	f := newFixture(t)
	first := f.source(t)
	f.exec(t, "UPDATE assets SET code='A2' WHERE id=?", first)
	f.source(t)
	snapshot, original := fixtureScenePlate(t, f, "1024x1536")
	edits := captureSceneEdits(t, f)
	tpl := testTemplate("redraw")
	tpl.GenSize, tpl.Slot = "1024x1536", "main1"
	tpl.PhotoCodes = []string{"A1", "A2"}
	// 场景已经锁定，不再加载与它冲突的风格参考。
	tpl.StyleRefs = []string{"does-not-exist.png"}
	snapshot.Refs = []scenes.SnapshotRef{{Use: "still", Path: "does-not-exist.png"}}
	set, _ := f.makeSet(t, tpl, 1)
	f.exec(t, "UPDATE creative_items SET scene_snapshot=? WHERE set_id=?", core.JS(snapshot), set.ID)
	if err := f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	items, _ := f.a.currentItems(context.Background(), set.ID)
	item := items[0]
	if item.OutputAssetID == 0 || !scenePlateApplied(item) || !item.Hard.Pixel.Pass || item.Hard.Pixel.MaxDiff != 0 || len(item.SourceAssetIDs) != 2 {
		t.Fatalf("plate generation failed: %+v", item)
	}
	requests := edits()
	if len(requests) != 1 || len(requests[0].refs) != 3 || requests[0].mask == nil {
		t.Fatalf("expected plate, two product references and mask: %+v", requests)
	}
	request := requests[0]
	if !bytes.Equal(request.refs[0].Pix, original.Pix) || !strings.Contains(request.prompt, "reference image 1 is the fixed empty scene") {
		t.Fatal("first reference or prompt did not distinguish the plate from product evidence")
	}
	output, err := f.a.outputImage(item)
	if err != nil {
		t.Fatal(err)
	}
	editable := image.Rect(256, 614, 768, 1229)
	for y := 0; y < original.Rect.Dy(); y++ {
		for x := 0; x < original.Rect.Dx(); x++ {
			inside := image.Pt(x, y).In(editable)
			wantAlpha := uint8(255)
			want := original.NRGBAAt(x, y)
			if inside {
				wantAlpha = 0
				// 模拟服务商完全忽略 mask，返回整幅品红图。
				want = color.NRGBA{210, 20, 180, 255}
			}
			if request.mask.NRGBAAt(x, y).A != wantAlpha || output.NRGBAAt(x, y) != want {
				t.Fatalf("mask polarity or background restoration failed at %d,%d", x, y)
			}
		}
	}
	if err = f.run(t, "creative.verify", "creative_item", item.ID, 1, core.Object{}); err != nil {
		t.Fatal(err)
	}
	item, _ = f.a.item(context.Background(), item.ID)
	if !scenePlateApplied(item) || !item.Hard.Pixel.Pass {
		t.Fatal("reverification lost the plate or background check", item.Hard)
	}
	f.fake.mu.Lock()
	orders := append([]string{}, f.fake.orders...)
	f.fake.mu.Unlock()
	if len(orders) != 4 || !strings.Contains(orders[0], "倒数第二张") || !strings.Contains(orders[1], "最后一张是锁定") {
		t.Fatal("review did not label product evidence and scene separately", orders)
	}
	if _, _, _, err = f.a.exportImage(item, ExportSize{W: 750}); err != nil {
		t.Fatal(err)
	}
	// 即使是画布最外缘的一像素被改动，重新复核和导出也要检出。
	output.SetNRGBA(0, 0, color.NRGBA{1, 2, 3, 255})
	check, err := f.a.savedPixelCheck(item, output)
	if err != nil || check.Pass {
		t.Fatal("changed background escaped verification", check, err)
	}
	var file string
	if err = f.c.DB.QueryRow("SELECT file FROM assets WHERE id=?", item.OutputAssetID).Scan(&file); err != nil {
		t.Fatal(err)
	}
	if err = writePNG(f.c.Dir(f.productID), file, output); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = f.a.exportImage(item, ExportSize{W: 750}); err == nil || !strings.Contains(err.Error(), "背景保持") {
		t.Fatal("changed background escaped export", err)
	}
}

func TestScenePlateFallsBackForIncompatibleSlots(t *testing.T) {
	f := newFixture(t)
	snapshot, _ := fixtureScenePlate(t, f, "1024x1024")
	off := false
	for _, tc := range []struct {
		name   string
		change func(*Item, *Params)
		reason string
	}{
		{"disabled", func(_ *Item, p *Params) { p.UseScenePlate = &off }, "关闭"},
		{"model", func(i *Item, _ *Params) { i.ProductMode = "model" }, "模特"},
		{"evidence", func(i *Item, _ *Params) { i.ProductMode = "pixel_lock" }, "实拍"},
		{"macro", func(i *Item, _ *Params) { i.Slot = "d3" }, "细节"},
		{"inferred", func(i *Item, _ *Params) { i.TemplateSnapshot.Inferred = true }, "示意"},
		{"white", func(i *Item, _ *Params) { i.Slot = "white" }, "白底"},
		{"text", func(i *Item, _ *Params) { i.Texts = []ExpectedText{{Text: "标题"}} }, "文字"},
		{"wrong-size", func(i *Item, _ *Params) { i.TemplateSnapshot.GenSize = "1024x1536" }, "尺寸"},
		{"no-box", func(i *Item, _ *Params) { i.SceneSnapshot.Plate.Box = nil }, "商品框"},
		{"invalid-box", func(i *Item, _ *Params) { i.SceneSnapshot.Plate.Box = &[4]float64{math.NaN(), 0, 0.5, 0.5} }, "商品框"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := *snapshot.Plate
			i := Item{ProductMode: "redraw", Slot: "main1", TemplateSnapshot: testTemplate("redraw"), SceneSnapshot: snapshot}
			i.SceneSnapshot.Plate = &copy
			params := Params{}
			tc.change(&i, &params)
			edit, use, err := f.a.prepareScenePlate(i, params)
			if err != nil || edit != nil || use == nil || use.Applied || !strings.Contains(use.Reason, tc.reason) {
				t.Fatal(edit, use, err)
			}
		})
	}
}

func TestScenePlateMissingOrInvalidFileDoesNotUseAllowance(t *testing.T) {
	for _, tc := range []string{"missing", "outside-scenes", "wrong-dimensions"} {
		t.Run(tc, func(t *testing.T) {
			f := newFixture(t)
			f.source(t)
			snapshot, _ := fixtureScenePlate(t, f, "1024x1024")
			switch tc {
			case "missing":
				snapshot.Plate.Path = filepath.Join(f.c.Cfg.DataDir, "scenes", "missing.png")
			case "outside-scenes":
				snapshot.Plate.Path = filepath.Join(f.c.Cfg.DataDir, "outside.png")
				if err := writePNG(f.c.Cfg.DataDir, "outside.png", image.NewNRGBA(image.Rect(0, 0, 1024, 1024))); err != nil {
					t.Fatal(err)
				}
			case "wrong-dimensions":
				if err := writePNG(filepath.Join(f.c.Cfg.DataDir, "scenes"), "77/locked.png", image.NewNRGBA(image.Rect(0, 0, 64, 64))); err != nil {
					t.Fatal(err)
				}
			}
			set, items := f.makeSet(t, testTemplate("redraw"), 1)
			item := items[0]
			item.SceneSnapshot = snapshot
			if err := f.a.generateOne(context.Background(), &item, core.Job{UserID: 1}); err == nil {
				t.Fatal("invalid plate was silently replaced by an unlocked generation")
			}
			if f.fake.images.Load() != 0 || f.scalar(t, "SELECT images_used FROM creative_sets WHERE id=?", set.ID) != 0 {
				t.Fatal("invalid plate used AI or allowance")
			}
		})
	}
}

func TestScenePlateSinglePhotoAndOptOut(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		name := "single-photo"
		if !enabled {
			name = "opt-out"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.source(t)
			snapshot, _ := fixtureScenePlate(t, f, "1024x1024")
			edits := captureSceneEdits(t, f)
			set, _ := f.makeSet(t, testTemplate("redraw"), 1)
			f.exec(t, "UPDATE creative_sets SET params=? WHERE id=?", core.JS(Params{UseScenePlate: &enabled}), set.ID)
			f.exec(t, "UPDATE creative_items SET scene_snapshot=? WHERE set_id=?", core.JS(snapshot), set.ID)
			if err := f.run(t, "creative.detail", "creative_set", set.ID, 1, core.Object{}); err != nil {
				t.Fatal(err)
			}
			items, _ := f.a.currentItems(context.Background(), set.ID)
			requests := edits()
			wantRefs := 1
			if enabled {
				wantRefs = 2
			}
			if len(requests) != 1 || len(requests[0].refs) != wantRefs || (requests[0].mask != nil) != enabled || scenePlateApplied(items[0]) != enabled || items[0].OutputAssetID == 0 {
				t.Fatal("single photo or opt-out failed", requests, items[0].Hard)
			}
		})
	}
}
