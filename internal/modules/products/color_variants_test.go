package products

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"xstudio/internal/core"
)

func TestRecognitionVisibleColorsExcludeUnseenFactsAndSources(t *testing.T) {
	info, issues, err := recognitionColorSuggestions(core.Object{
		"material": "猜测材质", "size": "猜测尺寸",
		"colors":         []string{"白色", " 蓝色 ", "绿色"},
		"color_variants": []colorVariant{{Name: "白色", AssetID: 11}, {Name: "蓝色", AssetID: 11}},
	}, []int64{11})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) == 0 {
		t.Fatal("unbound color did not require review")
	}
	if len(info) != 2 || info["material"] != nil || info["size"] != nil {
		t.Fatalf("unseen facts retained: %v", info)
	}
	variants := info["color_variants"].([]colorVariant)
	if len(variants) != 3 || variants[1].Name != "蓝色" || variants[1].AssetID != 11 || variants[2].AssetID != 0 {
		t.Fatalf("lost color mapping or invented missing reference: %v", variants)
	}
	for _, invalid := range []core.Object{
		{"color_variants": []colorVariant{{Name: "白色", AssetID: 99}}},
		{"colors": []string{"白色"}, "color_variants": []colorVariant{{Name: "蓝色", AssetID: 99}}},
		{"color_variants": []core.Object{{"name": "白色", "asset_id": "11"}}},
		{"color_variants": []colorVariant{{Name: "白色", AssetID: -1}}},
		{"colors": []string{"白色", " 白色 "}},
	} {
		if _, _, err = recognitionColorSuggestions(invalid, []int64{11}); err == nil {
			t.Fatalf("invalid AI mapping accepted: %v", invalid)
		}
	}
	info, issues, err = recognitionColorSuggestions(core.Object{"material": "猜测"}, []int64{11})
	if err != nil || len(info) != 0 || len(issues) != 0 {
		t.Fatalf("unknown facts not discarded: %v %v", info, err)
	}
}

func TestRecognitionColorConflictsKeepUnambiguousSuggestions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		info  core.Object
		want  []colorVariant
		issue string
	}{
		{
			name: "one source list",
			info: core.Object{"color_variants": []colorVariant{{"粉色", 205}, {"白色", 204}, {" 粉色 ", 205}}},
			want: []colorVariant{{"粉色", 205}, {"白色", 204}},
		},
		{
			name:  "same color on different originals",
			info:  core.Object{"color_variants": []colorVariant{{"粉色", 205}, {"白色", 205}, {"白色", 204}, {"白色", 204}}},
			want:  []colorVariant{{"粉色", 205}, {"白色", 0}},
			issue: "重复颜色的原图关联冲突",
		},
		{
			name: "legacy name mismatch",
			info: core.Object{
				"colors":         []string{"白色", "浅粉色", "紫色"},
				"color_variants": []colorVariant{{"白色", 204}, {"粉色", 205}, {"紫色", 205}},
			},
			want:  []colorVariant{{"白色", 204}, {"浅粉色", 0}, {"紫色", 205}},
			issue: "颜色字段与原图关联字段的名称不一致",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, issues, err := recognitionColorSuggestions(tc.info, []int64{205, 204})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(info["color_variants"].([]colorVariant), tc.want) {
				t.Fatalf("unexpected associations: %v", info)
			}
			var names []string
			for _, variant := range tc.want {
				names = append(names, variant.Name)
			}
			if !slices.Equal(info["colors"].([]string), names) {
				t.Fatalf("colors and associations disagree: %v", info)
			}
			if tc.issue == "" && len(issues) != 0 || tc.issue != "" && !slices.Contains(issues, tc.issue) {
				t.Fatalf("unexpected review issues: %v", issues)
			}
		})
	}
}

func TestColorVariantConfirmationProtectsProductOriginals(t *testing.T) {
	f := newCategoryFixture(t)
	p := f.req(t, "POST", "/api/products", core.Object{"name": "收纳盒", "info": core.Object{"material": "人工材质"}}, 201)["product"].(map[string]any)
	other := f.req(t, "POST", "/api/products", core.Object{"name": "另一商品"}, 201)["product"].(map[string]any)
	pid := int64(p["id"].(float64))
	path := fmt.Sprintf("/api/products/%d/recognition", pid)
	addPhoto := func(productID int64) int64 {
		t.Helper()
		dir := f.c.Dir(productID)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(filepath.Join(dir, "color.png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(file, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
			t.Fatal(err)
		}
		file.Close()
		res, err := f.c.DB.Exec(`INSERT INTO assets(product_id,file,orig_name,width,height,created_by,created_at,updated_at) VALUES(?,'color.png','color.png',2,2,1,?,?)`, productID, core.Now(), core.Now())
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	ownID, otherID := addPhoto(pid), addPhoto(int64(other["id"].(float64)))
	confirm := func(variants []colorVariant, status int) map[string]any {
		t.Helper()
		rev := f.req(t, "GET", path, nil, 200)["revision"]
		return f.req(t, "POST", path+"/confirm", core.Object{"revision": rev, "name": "收纳盒", "category_id": p["category_id"], "info": core.Object{"colors": []string{"白色", "蓝色", "绿色"}, "color_variants": variants}}, status)
	}
	variants := []colorVariant{{Name: "白色", AssetID: ownID}, {Name: "蓝色", AssetID: ownID}, {Name: "绿色", AssetID: 0}}
	saved := confirm(variants, 200)["product"].(map[string]any)["info"].(map[string]any)
	if saved["material"] != "人工材质" || len(saved["color_variants"].([]any)) != 3 {
		t.Fatalf("confirmed mappings or unrelated attributes lost: %v", saved)
	}
	confirm([]colorVariant{{Name: "白色", AssetID: otherID}}, 400)
	f.req(t, "PATCH", fmt.Sprintf("/api/products/%d", pid), core.Object{"info": core.Object{"color_variants": []colorVariant{{Name: "白色", AssetID: otherID}}}}, 400)
	f.req(t, "POST", "/api/products", core.Object{"name": "新商品", "info": core.Object{"color_variants": []colorVariant{{Name: "白色", AssetID: ownID}}}}, 400)
	for _, flag := range []string{"ai_generated", "stale", "archived"} {
		if _, err := f.c.DB.Exec("UPDATE assets SET "+flag+"=1 WHERE id=?", ownID); err != nil {
			t.Fatal(err)
		}
		confirm(variants, 400)
		if _, err := f.c.DB.Exec("UPDATE assets SET "+flag+"=0 WHERE id=?", ownID); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(f.c.Dir(pid), "color.png")); err != nil {
		t.Fatal(err)
	}
	confirm(variants, 400)
	confirm([]colorVariant{{Name: "白色", AssetID: 0}}, 200)
}
