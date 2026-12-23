package creative

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

type SKUReference struct {
	Name    string `json:"name"`
	AssetID int64  `json:"asset_id"`
	Hash    string `json:"hash"`
	Shared  bool   `json:"shared,omitempty"`
	Missing string `json:"missing,omitempty"`
}
type skuInput struct {
	Name      string `json:"name"`
	AssetID   int64  `json:"asset_id"`
	PhotoCode string `json:"photo_code"`
}

func skuInputs(p core.Product) []skuInput {
	var explicit []skuInput
	explicit, _ = typed[[]skuInput](p.Info["color_variants"])
	if len(explicit) > 0 {
		return explicit
	}
	var colors []string
	colors, _ = typed[[]string](p.Info["colors"])
	legacy, _ := typed[[]skuInput](p.Listing["sku"])
	if len(colors) == 0 {
		return legacy
	}
	result := make([]skuInput, 0, len(colors))
	for _, name := range colors {
		item := skuInput{Name: name}
		for _, old := range legacy {
			if strings.EqualFold(strings.TrimSpace(old.Name), strings.TrimSpace(name)) {
				item.AssetID = old.AssetID
				item.PhotoCode = old.PhotoCode
				break
			}
		}
		result = append(result, item)
	}
	return result
}
func (a *Module) prepareSKU(product core.Product, items []Item) error {
	inputs := skuInputs(product)
	if len(inputs) == 0 || !slices.ContainsFunc(items, func(item Item) bool { return item.Slot == "sku" }) {
		return nil
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return err
	}
	originals := media.References(product, slices.DeleteFunc(slices.Clone(photos), func(ph core.Photo) bool { return ph.Stale }), len(photos), false)
	hashes := map[int64]string{}
	uses := map[string]int{}
	for index := range items {
		item := &items[index]
		if item.Slot != "sku" || item.Seq < 1 || item.Seq > len(inputs) {
			continue
		}
		input := inputs[item.Seq-1]
		snap := &SKUReference{Name: strings.TrimSpace(input.Name)}
		if snap.Name == "" {
			snap.Missing = "未填写颜色名称"
			item.TemplateSnapshot.SKUReference = snap
			continue
		}
		var chosen *core.Photo
		for i := range photos {
			ph := &photos[i]
			if ph.Stale || ph.Media == "video" || ph.Kind == "output" || media.AIMade(*ph) || ph.EnhanceCheck["pending"] == true {
				continue
			}
			if (input.AssetID > 0 && ph.ID == input.AssetID) || (input.AssetID == 0 && input.PhotoCode != "" && ph.Code == input.PhotoCode) {
				chosen = ph
				break
			}
		}
		if chosen == nil && input.AssetID == 0 && input.PhotoCode == "" && len(inputs) == 1 && len(originals) == 1 && len(explicitSKUInputs(product)) == 0 {
			chosen = &originals[0]
		}
		if chosen == nil {
			snap.Missing = "未绑定可用的该颜色原图"
			item.TemplateSnapshot.SKUReference = snap
			continue
		}
		hash, checked := hashes[chosen.ID]
		if !checked {
			im, e := a.sourceImage(*chosen)
			if e == nil {
				data, e := pngBytes(im)
				if e != nil {
					return e
				}
				hash = fmt.Sprintf("%x", sha256.Sum256(data))
			}
			hashes[chosen.ID] = hash
		}
		if hash == "" {
			snap.Missing = "该颜色原图不可用"
			item.TemplateSnapshot.SKUReference = snap
			continue
		}
		snap.AssetID = chosen.ID
		snap.Hash = hash
		uses[hash]++
		item.TemplateSnapshot.SKUReference = snap
	}
	for i := range items {
		item := &items[i]
		snap := item.TemplateSnapshot.SKUReference
		if snap == nil || snap.Missing != "" {
			continue
		}
		snap.Shared = uses[snap.Hash] > 1
		if item.ProductMode == "none" {
			snap.Missing = "颜色规格模板须展示商品"
		} else if snap.Shared && (item.ProductMode == "photo" || item.ProductMode == "pixel_lock") {
			snap.Missing = "多色共用原图，请使用可逐色生成的规格模板，或分别绑定单色原图"
		}
	}
	return nil
}
func (a *Module) frozenSKUPhoto(product core.Product, snap *SKUReference) ([]core.Photo, error) {
	if snap.Missing != "" || snap.AssetID == 0 {
		return nil, problem(409, "颜色「"+snap.Name+"」："+snap.Missing)
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	for _, ph := range photos {
		if ph.ID != snap.AssetID || ph.Stale || ph.Media == "video" || ph.Kind == "output" || media.AIMade(ph) || ph.EnhanceCheck["pending"] == true {
			continue
		}
		im, e := a.sourceImage(ph)
		if e != nil {
			break
		}
		data, e := pngBytes(im)
		if e != nil {
			return nil, e
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != snap.Hash {
			return nil, problem(409, "颜色「"+snap.Name+"」原图画面已变化，请重新生成方案")
		}
		return []core.Photo{ph}, nil
	}
	return nil, problem(409, "颜色「"+snap.Name+"」原图已不可用，请重新生成方案")
}

func explicitSKUInputs(p core.Product) []skuInput {
	result, _ := typed[[]skuInput](p.Info["color_variants"])
	return result
}
