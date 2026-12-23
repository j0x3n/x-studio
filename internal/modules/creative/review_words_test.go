package creative

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/modules/assets"
)

func TestWordWarningsRequireReviewAndErrorsBlockExport(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	rules := "warn\t证书\t看一眼\nwarn\t假承诺\nerror\t假承诺\n旧硬禁词\n"
	if err := os.WriteFile(filepath.Join(f.c.Cfg.PromptDir, "违禁词.txt"), []byte(rules), 0600); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE categories SET banned=? WHERE key='pearl'", core.JS([]string{"品类禁词"}))
	product, err := f.c.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	png, err := pngBytes(image.NewNRGBA(image.Rect(0, 0, 1024, 1024)))
	if err != nil {
		t.Fatal(err)
	}
	create := func(hard Hard) (Set, Item) {
		t.Helper()
		set, items := f.makeSet(t, testTemplate("redraw"), 1)
		tx, err := f.c.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		id, err := assets.SaveOutput(ctx, tx, f.c, assets.OutputRequest{
			ProductID: f.productID, PNG: png, Source: "ai_generated", Title: "词表复核样图", UserID: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		item := items[0]
		f.exec(t, "UPDATE creative_items SET hard=?,output_asset_id=?,route='manual' WHERE id=?", core.JS(hard), id, item.ID)
		return set, item
	}
	legacy := Hard{Pixel: PixelCheck{Pass: true}, Format: FormatCheck{Pass: true}, Banned: []string{"证书"},
		OCR: []OCRText{{Text: "证书示意·待替换"}}}
	warningSet, warningItem := create(legacy)
	obj := f.request(t, "GET", fmt.Sprintf("/api/creative/items/%d", warningItem.ID), nil, 200)
	hard, err := typed[Hard](obj["hard"])
	if err != nil || !slices.Equal(hard.Warnings, []string{"证书"}) || !hardPass(hard) {
		t.Fatal("legacy warning did not retain its nonblocking severity", hard, err)
	}
	review := passingReview()
	route, _, _ := routeItem(Item{Hard: hard, ReviewA: review, ReviewB: review}, f.a.settings(), nil, true, 1)
	if route != "manual" {
		t.Fatal("word warning bypassed human review", route)
	}
	exportPath := fmt.Sprintf("/api/creative/sets/%d/export", warningSet.ID)
	missing := f.request(t, "POST", exportPath, nil, 409)
	if message := stringValue(missing["error"]); !strings.Contains(message, "还没有通过复核") || strings.Contains(message, "硬检查未通过") {
		t.Fatal("warning should block only until review", message)
	}
	f.request(t, "POST", itemPath(warningItem.ID, "judge"), core.Object{"verdict": "pass"}, 200)
	saved, err := f.a.item(ctx, warningItem.ID)
	if err != nil || !slices.Equal(saved.Hard.Warnings, []string{"证书"}) || len(saved.Hard.Banned) != 0 || saved.Hard.WordCheckVersion == 0 {
		t.Fatal("human review did not persist the legacy classification", saved.Hard, err)
	}
	f.request(t, "POST", exportPath, nil, 200)
	download, err := f.client.Get(f.server.URL + exportPath)
	if err != nil {
		t.Fatal(err)
	}
	defer download.Body.Close()
	data, err := io.ReadAll(download.Body)
	if err != nil || download.StatusCode != 200 {
		t.Fatal("could not read exported ZIP", download.StatusCode, err)
	}
	pack, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || !slices.ContainsFunc(pack.File, func(file *zip.File) bool { return strings.HasSuffix(file.Name, ".jpg") }) {
		t.Fatal("download is missing its image", err)
	}

	hard = Hard{Pixel: PixelCheck{Pass: true}, Format: FormatCheck{Pass: true},
		OCR: []OCRText{{Text: "假承诺 品类禁词 旧硬禁词 证书"}}}
	if err := f.a.applyWordChecks(product, &hard, nil); err != nil ||
		!slices.Equal(hard.Banned, []string{"品类禁词", "假承诺", "旧硬禁词"}) ||
		!slices.Equal(hard.Warnings, []string{"证书"}) {
		t.Fatal("hard words were downgraded", hard, err)
	}
	errorSet, errorItem := create(hard)
	f.request(t, "POST", itemPath(errorItem.ID, "judge"), core.Object{"verdict": "pass"}, 200)
	blocked := f.request(t, "POST", fmt.Sprintf("/api/creative/sets/%d/export", errorSet.ID), nil, 409)
	if !strings.Contains(stringValue(blocked["error"]), "硬检查未通过") {
		t.Fatal("human review bypassed a hard word", blocked)
	}
}
