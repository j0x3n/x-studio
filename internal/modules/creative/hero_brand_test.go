package creative

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/localcodex"
	"xstudio/internal/media"
)

func TestNativeBrandHeroFreezesMarkAndSavesWholeImage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	first := f.source(t)
	f.exec(t, "UPDATE assets SET code='A2' WHERE id=?", first)
	second := f.source(t)
	f.exec(t, "UPDATE products SET info=? WHERE id=?", core.JS(core.Object{
		"style": "耳钉", "colors": []string{"白", "粉", "紫"}, "image_reference_ids": []int64{first, second},
		"color_variants": []skuInput{{Name: "白", AssetID: second}, {Name: "粉", AssetID: second}, {Name: "紫", AssetID: second}},
	}), f.productID)
	tpl := testTemplate("redraw")
	tpl.Key, tpl.Slot, tpl.Kind, tpl.GenSize = "main_hero_stone", "main1", "main", "1024x1536"
	if err := f.a.storeTemplate(ctx, tpl, 1); err != nil {
		t.Fatal(err)
	}
	setPath := fmt.Sprintf("/api/listings/%d/creative", f.listingID)
	input := core.Object{"parts": []string{"main"}, "params": Params{SelectedTemplates: []string{tpl.Key}, HeroConcept: "navy_showcase"}}
	f.request(t, "POST", setPath, input, 409)
	brandPath := "/api/creative/shops/1/hero-brand"
	brandColor := color.NRGBA{R: 27, G: 35, B: 64, A: 255}
	upload := func(ink color.NRGBA) HeroBrand {
		t.Helper()
		im := image.NewNRGBA(image.Rect(0, 0, 300, 300))
		draw.Draw(im, im.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
		data, err := pngBytes(im)
		if err != nil {
			t.Fatal(err)
		}
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if err = form.WriteField("name", "测试品牌"); err != nil {
			t.Fatal(err)
		}
		part, err := form.CreateFormFile("full", "brand.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(data); err != nil {
			t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest("POST", f.server.URL+brandPath, &body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", form.FormDataContentType())
		req.Header.Set("X-Requested-With", "fetch")
		resp, err := f.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result struct{ Brand HeroBrand }
		if err = json.NewDecoder(resp.Body).Decode(&result); err != nil || resp.StatusCode != 201 || result.Brand.FullSHA256 != heroBrandSHA(data) {
			t.Fatal(resp.StatusCode, result, err)
		}
		return result.Brand
	}
	original := upload(brandColor)
	created := f.request(t, "POST", setPath, input, 202)
	setID := int64(number(created["set"].(map[string]any)["id"]))
	jobID := int64(number(created["jobs"].([]any)[0].(map[string]any)["id"]))
	nextColor := color.NRGBA{R: 240, G: 150, B: 5, A: 255}
	next := upload(nextColor)
	if next.Version != original.Version+1 {
		t.Fatal("brand version was overwritten", next)
	}
	styleColor := color.NRGBA{R: 212, G: 206, B: 199, A: 255}
	output := image.NewNRGBA(image.Rect(0, 0, 1024, 1536))
	draw.Draw(output, output.Bounds(), image.NewUniform(color.NRGBA{R: 20, G: 40, B: 50, A: 255}), image.Point{}, draw.Src)
	outData, err := pngBytes(output)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req localcodex.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		switch {
		case r.URL.Path == "/v1/image":
			calls++
			if strings.Contains(req.Prompt, original.Name) {
				t.Error("internal brand name must not be sent for rendering")
			}
			if len(req.References) != 3 || req.Mask != "" {
				t.Errorf("expected three ordered references and no mask")
			} else {
				expected := map[int]color.NRGBA{2: brandColor}
				if calls == 2 {
					expected = map[int]color.NRGBA{0: {R: 110, G: 70, B: 140, A: 255}, 1: nextColor, 2: styleColor}
				}
				for index, ink := range expected {
					data, err := base64.StdEncoding.DecodeString(req.References[index])
					if err != nil {
						t.Error(err)
						continue
					}
					im, err := decodePNG(data)
					if err != nil || im.NRGBAAt(im.Rect.Dx()/2, im.Rect.Dy()/2) != ink {
						t.Errorf("reference %d for image call %d does not match its frozen source: %v", index+1, calls, err)
					}
				}
			}
			core.WriteJSON(w, 200, core.Object{"png": base64.StdEncoding.EncodeToString(outData)})
		case strings.Contains(req.Prompt, "TEST_OCR"):
			core.WriteJSON(w, 200, core.Object{"json": core.Object{"texts": []OCRText{}}})
		default:
			want := 4
			if calls == 2 {
				want = 3
			}
			if len(req.References) != want {
				t.Errorf("review did not receive the store mark and product evidence")
			}
			review := passingReview()
			review.Checks["style"], review.Score = "fail", 40
			core.WriteJSON(w, 200, core.Object{"json": review})
		}
	}))
	defer bridge.Close()
	f.c.Cfg.LocalCodexURL, f.c.Cfg.LocalCodexToken = bridge.URL, "test-token"
	f.settings(t, core.Object{"max_auto_redraw": 2})
	if err = f.runJob(t, jobID); err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(ctx, setID)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if calls != 1 || item.Route != "manual" || item.Human != "" || item.Hard.Layout != nil || len(item.Texts) != 0 || !slices.Equal(item.SourceAssetIDs, []int64{first, second}) {
		t.Fatal("native hero changed product references, used local rendering, or retried", item)
	}
	design := item.TemplateSnapshot.HeroDesign
	if design == nil || design.Version != heroBrandVersion || design.Display != "single" || design.Brand == nil || *design.Brand != original || design.BrandUsage != heroBrandMonogramOnly {
		t.Fatal("brand or composition was not frozen", design)
	}
	historical := item
	historicalDesign := *design
	historicalDesign.BrandUsage = ""
	historical.TemplateSnapshot.HeroDesign = &historicalDesign
	if !strings.Contains(nativeBrandPrompt(historical, ""), original.Name) {
		t.Fatal("historical full-mark prompt lost its brand name")
	}
	saved, err := f.a.outputImage(item)
	if err != nil || !bytes.Equal(saved.Pix, output.Pix) {
		t.Fatal("saved result differs from model pixels", err)
	}
	f.request(t, "POST", itemPath(item.ID, "hero-layouts"), core.Object{"hero_copy": HeroCopy{Headline: "本地改字"}}, 409)

	styleImage := image.NewNRGBA(image.Rect(0, 0, 160, 120))
	draw.Draw(styleImage, styleImage.Bounds(), image.NewUniform(styleColor), image.Point{}, draw.Src)
	styleBytes, err := pngBytes(styleImage)
	if err != nil {
		t.Fatal(err)
	}
	sceneDir := filepath.Join(f.c.Cfg.DataDir, "scenes")
	if err = os.MkdirAll(sceneDir, 0700); err != nil {
		t.Fatal(err)
	}
	styleFile := filepath.Join(sceneDir, "style.png")
	if err = os.WriteFile(styleFile, styleBytes, 0600); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "INSERT INTO shops(id,name,platform,language,created_at) VALUES(2,'另店','taobao','zh-CN',?)", core.Now())
	f.exec(t, "INSERT INTO scenes(id,shop_id,name,created_by,created_at,updated_at) VALUES(100,1,'本店静物',1,?,?),(101,2,'另店静物',1,?,?)", core.Now(), core.Now(), core.Now(), core.Now())
	f.exec(t, "INSERT INTO scene_refs(id,scene_id,use,file,width,height,created_at) VALUES(100,100,'still',?,160,120,?),(101,101,'still',?,160,120,?)", styleFile, core.Now(), styleFile, core.Now())

	styled := Params{SelectedTemplates: []string{tpl.Key}, HeroConcept: "ivory_editorial", HeroSourceAssetID: first}
	input["params"] = styled
	f.request(t, "POST", setPath, input, 400)
	styled.HeroColor = "白"
	styled.HeroStyleRefID = 101
	input["params"] = styled
	f.request(t, "POST", setPath, input, 409)
	styled.HeroStyleRefID = 100
	styled.HeroSourceAssetID = second
	styled.HeroColor = "紫"
	f.exec(t, "UPDATE products SET info=json_set(info,'$.color_variants',json(?)) WHERE id=?", core.JS([]skuInput{{Name: "白", AssetID: second}}), f.productID)
	input["params"] = styled
	f.request(t, "POST", setPath, input, 409)

	styled.HeroSourceAssetID, styled.HeroColor = first, "白"
	input["params"] = styled
	created = f.request(t, "POST", setPath, input, 202)
	setID = int64(number(created["set"].(map[string]any)["id"]))
	jobID = int64(number(created["jobs"].([]any)[0].(map[string]any)["id"]))
	if err = f.runJob(t, jobID); err != nil {
		t.Fatal(err)
	}
	items, err = f.a.currentItems(ctx, setID)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item = items[0]
	design = item.TemplateSnapshot.HeroDesign
	if calls != 2 || item.Route != "manual" || !slices.Equal(item.SourceAssetIDs, []int64{first}) ||
		design == nil || design.PrimaryColor != "白" || design.StyleReference == nil ||
		design.StyleReference.RefID != 100 || design.StyleReference.SHA256 != heroBrandSHA(styleBytes) {
		t.Fatal("styled hero lost its single original or frozen styling reference", item)
	}
	product, err := f.c.PipelineProduct(f.listingID)
	if err != nil || !slices.Equal(media.ReferenceIDs(product), []int64{first, second}) {
		t.Fatal("task-specific source changed the product's reference selection", product.Info, err)
	}
}
