package creative

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"xstudio/internal/core"
	"xstudio/internal/media"
)

type HeroReference struct {
	AssetID int64  `json:"asset_id"`
	SHA256  string `json:"sha256"`
}

type HeroStyleReference struct {
	RefID  int64  `json:"ref_id"`
	SHA256 string `json:"sha256"`
}

// 首图的颜色、主次构图和原图在开工时冻结，A/B 和重画始终沿用。
type HeroDesign struct {
	Version        int                 `json:"version"`
	Concept        string              `json:"concept,omitempty"`
	Display        string              `json:"display,omitempty"`
	VisibleColors  []string            `json:"visible_colors,omitempty"`
	Layout         string              `json:"layout,omitempty"`
	PrimaryColor   string              `json:"primary_color"`
	Colors         []string            `json:"colors"`
	Brief          string              `json:"brief"`
	References     []HeroReference     `json:"references"`
	Brand          *HeroBrand          `json:"brand,omitempty"`
	BrandUsage     string              `json:"brand_usage,omitempty"`
	StyleReference *HeroStyleReference `json:"style_reference,omitempty"`
}

func heroColors(product core.Product) []string {
	colors, _ := typed[[]string](product.Info["colors"])
	out := []string{}
	for _, color := range colors {
		color = strings.TrimSpace(color)
		if color != "" && !slices.Contains(out, color) {
			out = append(out, color)
		}
	}
	return out
}

func defaultHeroColor(colors []string) string {
	for _, color := range colors {
		if color == "白" || color == "白色" {
			return color
		}
	}
	if len(colors) > 0 {
		return colors[0]
	}
	return ""
}

func heroLabel(count int) string {
	if count >= 2 && count <= 10 {
		return []string{"", "", "两", "三", "四", "五", "六", "七", "八", "九", "十"}[count] + "色可选"
	}
	return fmt.Sprintf("%d色可选", count)
}

func composedHero(item Item) bool {
	if nativeBrandHero(item) {
		return false
	}
	return marketingHero(item) || (item.TemplateSnapshot.HeroDesign != nil && len(item.TemplateSnapshot.HeroDesign.Colors) > 1)
}

func localTypography(item Item) bool { return composedDetail(item) || composedHero(item) }

func (a *Module) prepareHeroDesign(product core.Product, items []Item, params *Params) error {
	if params.HeroConcept == "" {
		params.HeroConcept = heroScene
	}
	if !validHeroConcept(params.HeroConcept) {
		return problem(400, "首图摄影风格不正确")
	}
	if params.HeroConcept != heroScene && !slices.ContainsFunc(items, isStoneHero) {
		return problem(400, "首图摄影风格仅适用于「首图·静物」模板")
	}
	explicitSource := params.HeroSourceAssetID != 0 || params.HeroStyleRefID != 0
	if explicitSource && (!isNativeBrandConcept(params.HeroConcept) || params.HeroSourceAssetID <= 0 || params.HeroStyleRefID < 0 || strings.TrimSpace(params.HeroColor) == "") {
		return problem(400, "品牌首图指定参考时，请同时选择一张商品原图和主推颜色")
	}
	var brand *HeroBrand
	if isNativeBrandConcept(params.HeroConcept) {
		if params.HeroCopy != nil {
			return problem(400, "品牌整图只使用店标中的文字")
		}
		var err error
		brand, err = a.activeHeroBrand(context.Background(), product.ShopID)
		if err != nil {
			return err
		}
		if brand == nil {
			return problem(409, "请先在当前店铺出图设置中上传店标原图")
		}
	}
	if params.HeroLayout == "" {
		params.HeroLayout = "editorial"
	}
	if !validHeroLayout(params.HeroLayout) {
		return problem(400, "首图排版不正确")
	}
	if params.HeroCopy != nil {
		if params.HeroLayout != "editorial" || !slices.ContainsFunc(items, isStoneHero) {
			return problem(400, "营销排版仅适用于「首图·静物」")
		}
		headline := strings.TrimSpace(params.HeroCopy.Headline)
		if err := validateHeroHeadline(headline); err != nil {
			return err
		}
		params.HeroCopy = &HeroCopy{Headline: headline}
	}
	if len([]rune(params.HeroColor)) > 80 {
		return problem(400, "首图主推颜色不能超过 80 字")
	}
	colors := heroColors(product)
	params.HeroColor = strings.TrimSpace(params.HeroColor)
	if params.HeroColor != "" && !slices.Contains(colors, params.HeroColor) {
		return problem(400, "首图主推颜色须从商品已有颜色中选择")
	}
	explicitColor := params.HeroColor != ""
	if params.HeroColor == "" {
		params.HeroColor = defaultHeroColor(colors)
	}
	var style *HeroStyleReference
	referenceProduct := product
	if explicitSource {
		referenceProduct.Info = core.Object{"image_reference_ids": []int64{params.HeroSourceAssetID}}
	}
	if params.HeroStyleRefID > 0 {
		_, hash, err := a.heroStyleImage(context.Background(), product.ShopID, params.HeroStyleRefID)
		if err != nil {
			return err
		}
		style = &HeroStyleReference{RefID: params.HeroStyleRefID, SHA256: hash}
	}
	for index := range items {
		item := &items[index]
		if !isStoneHero(*item) {
			continue
		}
		if len(colors) > 6 {
			return problem(400, "首图最多展示 6 种颜色，请减少商品颜色或改用单款首图模板")
		}
		for _, color := range colors {
			if len([]rune(color)) > 40 {
				return problem(400, "商品颜色名称过长，请先缩短")
			}
		}
		photos, err := a.Photos(product.ID)
		if err != nil {
			return err
		}
		photos = slices.DeleteFunc(photos, func(ph core.Photo) bool { return ph.Stale })
		refs := media.References(referenceProduct, photos, 3, false)
		if ids := media.ReferenceIDs(referenceProduct); len(ids) > 0 && len(refs) != len(ids) {
			return problem(409, "首图指定原图已不可用，请重新选择；不会换用其他颜色")
		}
		if len(refs) == 0 {
			continue // 原有预检统一处理缺原图的位置。
		}
		if brand != nil && len(refs) > 2 {
			return problem(409, "品牌整图需要一个店标参考位，请选 1–2 张商品原图")
		}
		visible := heroReferenceColors(product, colors, refs)
		if explicitSource {
			if !slices.Contains(visible, params.HeroColor) && slices.ContainsFunc(explicitSKUInputs(product), func(input skuInput) bool {
				return input.AssetID == params.HeroSourceAssetID
			}) {
				return problem(409, "所选原图已绑定其他颜色，请核对主推颜色与商品原图")
			}
			// An explicitly selected, unbound original is confirmed for this hero only.
			visible = []string{params.HeroColor}
		}
		if len(colors) > 0 && len(visible) == 0 {
			item.Error = "缺少已选颜色的可用原图，请核对颜色规格与商品原图"
			continue
		}
		primary := params.HeroColor
		concept := heroConcepts[params.HeroConcept]
		if brand != nil {
			concept.display = "single"
		}
		if primary != "" && !slices.Contains(visible, primary) {
			if explicitColor && concept.display == "single" {
				item.Error = "首图主推颜色缺少可用原图，请核对颜色规格与商品原图"
				continue
			}
			primary = defaultHeroColor(visible)
		}
		design := &HeroDesign{Version: 3, Concept: params.HeroConcept, Display: concept.display, Layout: params.HeroLayout, PrimaryColor: primary, Colors: slices.Clone(colors), VisibleColors: visible, Brief: media.ImageBrief(product), References: []HeroReference{}}
		if concept.display == "single" && primary != "" {
			design.VisibleColors = []string{primary}
		}
		if concept.display == "all" {
			refs = orderHeroGroupReference(product, refs, visible)
		}
		for _, ph := range refs {
			im, err := a.sourceImage(ph)
			if err != nil {
				return problem(409, "首图原图无法读取，请重新上传")
			}
			data, err := pngBytes(im)
			if err != nil {
				return err
			}
			design.References = append(design.References, HeroReference{ph.ID, fmt.Sprintf("%x", sha256.Sum256(data))})
		}
		item.TemplateSnapshot.HeroDesign = design
		wear := wearType(stringValue(product.Info["style"]))
		if heroOverridesScene(*item) {
			item.TemplateSnapshot.Prompt = "Create a premium, text-free product photograph following the final shot requirement. The selected photography concept defines the composition, surface, camera and light. Preserve the actual target product from the supplied original photographs."
			item.TemplateSnapshot.StyleRefs = nil
		}
		if brand != nil {
			design.Version, design.Brand = heroBrandVersion, brand
			design.BrandUsage = heroBrandMonogramOnly
			design.StyleReference = style
			item.TemplateSnapshot.Photography = &Photography{Version: heroBrandVersion, Shot: nativeBrandShot(*design, wear), Placement: placement(product)}
			item.TemplateSnapshot.Prompt = item.TemplateSnapshot.Photography.Shot
			item.Texts = nil
			continue
		}
		item.TemplateSnapshot.Photography = &Photography{Version: 3, Shot: heroShot(*design, wear), Placement: placement(product)}
		if len(colors) > 1 {
			item.Texts = []ExpectedText{{Key: "hero_colors", Text: heroLabel(len(colors)), Critical: true}}
		}
		if params.HeroCopy != nil {
			design.Version = heroCopyVersion
			item.Texts = heroCopyTexts(params.HeroCopy.Headline, productHeroCopyFacts(product, colors))
			if err := validateHeroCopyTexts(item.Texts); err != nil {
				return err
			}
			if err := a.validateHeroCopyWords(product, item.Texts); err != nil {
				return err
			}
			item.TemplateSnapshot.Photography.Shot += " Reserve the top 28% and bottom 16% of the shared square and 3:4 crop-safe area as clear background for locally added text. Keep all products in the middle, fully visible and readable. Do not render any text or draw boxes for these areas."
		}
	}
	return nil
}

func (a *Module) heroPhotos(product core.Product, design HeroDesign) ([]core.Photo, error) {
	return a.frozenProductPhotos(product, design.References, false)
}

func evidenceOriginal(photo core.Photo) core.Photo {
	photo.EnhancedFile = ""
	photo.Crop = nil
	return photo
}

func (a *Module) frozenProductPhotos(product core.Product, references []HeroReference, evidence bool) ([]core.Photo, error) {
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	out := []core.Photo{}
	for _, source := range references {
		index := slices.IndexFunc(photos, func(ph core.Photo) bool {
			return ph.ID == source.AssetID && !ph.Stale && !media.AIMade(ph) && ph.EnhanceCheck["pending"] != true
		})
		if index < 0 {
			return nil, problem(409, "首图冻结原图已不可用，请重新出图；不会换用其他款")
		}
		ph := photos[index]
		if evidence {
			ph = evidenceOriginal(ph)
		}
		im, err := a.sourceImage(ph)
		if err != nil {
			return nil, problem(409, "首图冻结原图无法读取")
		}
		data, err := pngBytes(im)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != source.SHA256 {
			return nil, problem(409, "首图冻结原图画面已变化，请重新出图")
		}
		out = append(out, ph)
	}
	return out, nil
}
