package creative

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html/template"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

// 每个规格只用其明确绑定的本商品实拍；排队后不再回读 SKU 名称或换图。
type VariantSource struct {
	Name      string `json:"name"`
	AssetID   int64  `json:"asset_id"`
	PhotoCode string `json:"photo_code"`
	SHA256    string `json:"sha256"`
}

func (a *Module) variantSources(product core.Product) ([]VariantSource, error) {
	skus, err := typed[[]struct {
		Name      string `json:"name"`
		PhotoCode string `json:"photo_code"`
	}](product.Listing["sku"])
	if err != nil || len(skus) < 2 || len(skus) > 12 {
		return nil, problem(409, "颜色／款式对照需要 2–12 个规格，每个规格填写名称并绑定独立实拍")
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	sources := []VariantSource{}
	seen := map[int64]bool{}
	seenHash := map[string]bool{}
	for _, sku := range skus {
		sku.Name = strings.TrimSpace(sku.Name)
		if sku.Name == "" || sku.PhotoCode == "" {
			return nil, problem(409, "颜色／款式对照的每个规格须有名称和指定实拍，不用其他款补位")
		}
		var selected *core.Photo
		for _, photo := range photos {
			if photo.Code == sku.PhotoCode && !media.AIMade(photo) && !photo.Stale {
				if selected != nil {
					return nil, problem(409, "规格实拍编号重复，请先确认："+sku.PhotoCode)
				}
				copy := photo
				selected = &copy
			}
		}
		if selected == nil || seen[selected.ID] {
			return nil, problem(409, "缺少独立规格实拍："+sku.Name+"，不会改用其他颜色或款式")
		}
		im, err := a.sourceImage(*selected)
		if err != nil {
			return nil, problem(409, "规格实拍无法读取："+sku.Name)
		}
		data, err := pngBytes(im)
		if err != nil {
			return nil, err
		}
		hash := fmt.Sprintf("%x", sha256.Sum256(data))
		if seenHash[hash] {
			return nil, problem(409, "多个规格使用了相同画面，请绑定各自实拍")
		}
		seenHash[hash] = true
		seen[selected.ID] = true
		sources = append(sources, VariantSource{Name: sku.Name, AssetID: selected.ID, PhotoCode: sku.PhotoCode, SHA256: hash})
	}
	return sources, nil
}

func variantTexts(sources []VariantSource) []ExpectedText {
	texts := []ExpectedText{{Key: "title", Text: "颜色／款式对照"}, {Key: "note", Text: "各规格分别展示，具体售卖单位以所选规格为准；同画框不代表实物等大。"}}
	for index, source := range sources {
		texts = append(texts, ExpectedText{Key: fmt.Sprintf("variant_%d", index+1), Text: source.Name, Critical: true})
	}
	return texts
}

type variantPanel struct {
	Image template.URL
	Text  detailText
}

func variantSnapshotHash(item Item) string {
	if packaging := item.TemplateSnapshot.PackagingReference; packaging != nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(core.JS(packaging))))
	}
	if design := item.TemplateSnapshot.HeroDesign; design != nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(core.JS(design))))
	}
	if layout := item.TemplateSnapshot.DetailLayout; layout != nil && len(layout.Variants) > 0 {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(core.JS(layout.Variants))))
	}
	return ""
}

func (a *Module) variantPanels(item Item) ([]variantPanel, error) {
	layout := item.TemplateSnapshot.DetailLayout
	if item.TemplateKey != "detail_variants" {
		return nil, nil
	}
	if layout == nil || len(layout.Variants) < 2 || len(layout.Variants) > 12 || len(item.Texts) != len(layout.Variants)+2 {
		return nil, problem(409, "颜色／款式对照缺少完整实拍快照，请补齐逐规格实拍后重新出图")
	}
	product, err := a.PipelineProduct(item.ListingID)
	if err != nil {
		return nil, err
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	panels := []variantPanel{}
	for index, source := range layout.Variants {
		var selected *core.Photo
		for _, photo := range photos {
			if photo.ID == source.AssetID && !media.AIMade(photo) && !photo.Stale {
				copy := photo
				selected = &copy
				break
			}
		}
		if selected == nil {
			return nil, problem(409, "已排队的规格实拍失效："+source.Name+"，不会换用其他图片")
		}
		im, err := a.sourceImage(*selected)
		if err != nil {
			return nil, problem(409, "已排队的规格实拍无法读取："+source.Name)
		}
		data, err := pngBytes(im)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != source.SHA256 {
			return nil, problem(409, "规格实拍已变化："+source.Name+"，请重新出图")
		}
		text := item.Texts[index+2]
		if text.Key != fmt.Sprintf("variant_%d", index+1) {
			return nil, problem(409, "规格文字快照顺序不正确")
		}
		panels = append(panels, variantPanel{Image: template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(data)), Text: detailText{Key: text.Key, Text: text.Text}})
	}
	return panels, nil
}
