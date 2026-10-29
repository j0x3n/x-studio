package creative

import (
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

// 首图的颜色、主次构图和原图在开工时冻结，A/B 和重画始终沿用。
type HeroDesign struct {
	Version      int             `json:"version"`
	PrimaryColor string          `json:"primary_color"`
	Colors       []string        `json:"colors"`
	Brief        string          `json:"brief"`
	References   []HeroReference `json:"references"`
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
	return item.TemplateSnapshot.HeroDesign != nil && len(item.TemplateSnapshot.HeroDesign.Colors) > 1
}

func localTypography(item Item) bool { return composedDetail(item) || composedHero(item) }

func (a *Module) prepareHeroDesign(product core.Product, items []Item, params *Params) error {
	if len([]rune(params.HeroColor)) > 80 {
		return problem(400, "首图主推颜色不能超过 80 字")
	}
	colors := heroColors(product)
	params.HeroColor = strings.TrimSpace(params.HeroColor)
	if params.HeroColor != "" && !slices.Contains(colors, params.HeroColor) {
		return problem(400, "首图主推颜色须从商品已有颜色中选择")
	}
	if params.HeroColor == "" {
		params.HeroColor = defaultHeroColor(colors)
	}
	for index := range items {
		item := &items[index]
		if item.TemplateKey != "main_hero_stone" || item.ProductMode != "redraw" {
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
		refs := media.References(product, photos, 3, false)
		if ids := media.ReferenceIDs(product); len(ids) > 0 && len(refs) != len(ids) {
			return problem(409, "首图指定原图已不可用，请重新选择；不会换用其他颜色")
		}
		if len(refs) == 0 {
			continue // 原有预检统一处理缺原图的位置。
		}
		design := &HeroDesign{Version: 1, PrimaryColor: params.HeroColor, Colors: slices.Clone(colors), Brief: media.ImageBrief(product), References: []HeroReference{}}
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
		item.TemplateSnapshot.Photography = &Photography{Version: 2, Shot: heroShot(*design, wearType(stringValue(product.Info["style"]))), Placement: placement(product)}
		if len(colors) > 1 {
			item.Texts = []ExpectedText{{Key: "hero_colors", Text: heroLabel(len(colors)), Critical: true}, {Key: "hero_selection", Text: "按所选规格购买", Critical: true}}
		}
	}
	return nil
}

func heroShot(design HeroDesign, wear string) string {
	primary := design.PrimaryColor
	if primary == "" {
		primary = "one confirmed color visible in the reference"
	}
	if wear == "earring" {
		shot := "MAIN LISTING HERO, not a catalogue of equally sized products. The dominant subject is exactly ONE matching PAIR of earrings in the primary color " + primary + ". Both earrings must have the SAME color and the original construction; never mix colors within a pair or enlarge the bead relative to its post. Pose the two earrings of the pair at a natural three-quarter diagonal angle with a slight front-to-back stagger and a clear, visible breathing gap between the two pieces—never press, touch, or fuse the two pearls/earrings together like a dumbbell, and let both posts/backings angle naturally so both pieces show three-dimensional depth and luster. The dominant pair alone (including the natural breathing gap between the two staggered pieces) spans about 60–75% of the image width, placed in the upper-middle of the central square crop-safe area and clearly readable as a small shopping thumbnail, with no excessive empty upper half. Ignore the original background and thin row arrangement. Keep all product silhouettes inside the central square crop-safe area for both square and 3:4 exports. Use the selected scene's surface, jewelry tray/velvet pad, and directional studio lighting."
		if len(design.Colors) > 1 {
			other := slices.DeleteFunc(slices.Clone(design.Colors), func(color string) bool { return color == design.PrimaryColor })
			shot += " The remaining selectable colors are " + core.JS(other) + ". Show each of these colors as ONE smaller matching pair in a compact, clearly secondary row in the lower-middle of the central square safe area below the dominant pair, with a slight natural gap between the two earrings of each small pair so they never fuse together. Each auxiliary pair should be at most one-third of the dominant pair's displayed width. These are alternative color choices, not a bundle and not differently sized products. Do not duplicate the primary color in the auxiliary row, merge pairs, recolor one reference to invent a missing color, or invent an ear-back attachment. Use only colors actually supported by the supplied original photographs; uncertainty must remain for human review. The primary and auxiliary roles take priority over generic instructions to preserve the full source group at equal size."
			shot += " Keep the auxiliary row well above the bottom edge of the central square safe area (leaving the bottom 16% of the central square safe area completely clear of products) and reserve only a small clear strip below the auxiliary row, near the bottom of the central square safe area, for a short color-choice label added locally. No letters, badges, title bars, text or watermarks in the generated photograph."
		} else {
			shot += " Show only the dominant pair. Other colors in a reference are reference context, not extra products to reproduce. No text or promotional banner."
		}
		return shot
	}
	unit, auxUnit := "ONE single product item (preserving the exact piece count of one unit in the reference)", "item"
	switch wear {
	case "bracelet":
		unit, auxUnit = "ONE single bracelet or bangle", "bracelet"
	case "necklace":
		unit, auxUnit = "ONE single necklace or pendant", "necklace"
	case "ring":
		unit, auxUnit = "ONE single ring", "ring"
	case "hair_accessory":
		unit, auxUnit = "ONE single hair accessory (preserving whether the reference shows one clip or a matching set)", "hair accessory"
	}
	shot := "MAIN LISTING HERO, not a catalogue of equally sized products. The dominant subject is exactly " + unit + " in the primary color " + primary + ". Keep the original construction and never mix colors within a single item or invent unseen clasps, posts, or attachments. The dominant product alone spans about 60–75% of the image width, placed in the upper-middle of the central square crop-safe area and clearly readable as a small shopping thumbnail, with no excessive empty upper half. Ignore the original background and thin row arrangement. Keep all product silhouettes inside the central square crop-safe area for both square and 3:4 exports. Use the selected scene's surface, jewelry tray/velvet pad, and directional studio lighting."
	if len(design.Colors) > 1 {
		other := slices.DeleteFunc(slices.Clone(design.Colors), func(color string) bool { return color == design.PrimaryColor })
		shot += " The remaining selectable colors are " + core.JS(other) + ". Show each of these colors as ONE smaller " + auxUnit + " in a compact, clearly secondary row in the lower-middle of the central square safe area below the dominant product. Each auxiliary " + auxUnit + " should be at most one-third of the dominant product's displayed width. These are alternative color choices, not a bundle and not differently sized products. Do not duplicate the primary color in the auxiliary row, merge items, recolor one reference to invent a missing color, or invent unseen hardware. Use only colors actually supported by the supplied original photographs; uncertainty must remain for human review. The primary and auxiliary roles take priority over generic instructions to preserve the full source group at equal size."
		shot += " Keep the auxiliary row well above the bottom edge of the central square safe area (leaving the bottom 16% of the central square safe area completely clear of products) and reserve only a small clear strip below the auxiliary row, near the bottom of the central square safe area, for a short color-choice label added locally. No letters, badges, title bars, text or watermarks in the generated photograph."
	} else {
		shot += " Show only the dominant product. Other colors in a reference are reference context, not extra products to reproduce. No text or promotional banner."
	}
	return shot
}

func (a *Module) heroPhotos(product core.Product, design HeroDesign) ([]core.Photo, error) {
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	out := []core.Photo{}
	for _, source := range design.References {
		index := slices.IndexFunc(photos, func(ph core.Photo) bool {
			return ph.ID == source.AssetID && !ph.Stale && !media.AIMade(ph) && ph.EnhanceCheck["pending"] != true
		})
		if index < 0 {
			return nil, problem(409, "首图冻结原图已不可用，请重新出图；不会换用其他款")
		}
		ph := photos[index]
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
