package creative

import (
	"cmp"
	"context"
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/imaging"
	"xstudio/internal/modules/assets"
)

func detailOrder(item Item) int {
	if order := item.TemplateSnapshot.DisplayOrder; order > 0 {
		return order
	}
	index, _ := strconv.Atoi(strings.TrimPrefix(item.Slot, "d"))
	return index * 10
}

func compareItems(a, b Item) int {
	if strings.HasPrefix(a.Slot, "d") && strings.HasPrefix(b.Slot, "d") {
		if order := cmp.Compare(detailOrder(a), detailOrder(b)); order != 0 {
			return order
		}
	}
	if order := cmp.Compare(a.Slot, b.Slot); order != 0 {
		return order
	}
	if order := cmp.Compare(a.Seq, b.Seq); order != 0 {
		return order
	}
	if order := cmp.Compare(a.Variant, b.Variant); order != 0 {
		return order
	}
	return cmp.Compare(a.Attempt, b.Attempt)
}

func sortItems(items []Item) { slices.SortStableFunc(items, compareItems) }

type Photography struct {
	Version   int    `json:"version"`
	Shot      string `json:"shot"`
	Placement string `json:"placement,omitempty"`
}

// 开工时冻结按款式解析的景别；之后改商品款式或默认规则不影响已排队任务。
func preparePhotography(product core.Product, items []Item) {
	for index := range items {
		item := &items[index]
		item.WearType = wearType(stringValue(product.Info["style"]))
		shot := unfrozenShotPrompt(*item)
		if strings.HasPrefix(item.TemplateKey, "workbench_") {
			item.TemplateSnapshot.Photography = &Photography{Version: 1, Shot: shot}
			continue
		}
		if item.ProductMode == "redraw" && (item.Slot == "main1" || item.Slot == "d1" || item.Slot == "sku") && !item.TemplateSnapshot.Inferred {
			shot = "A clear luxury boutique product overview, with the exact number of pieces, real color, rich luster and visible construction from the selected product references. Keep the complete product and its natural contact shadow (or mirror reflection when on a reflective surface) inside the central crop-safe area; no unrelated jewelry, clutter or excessive empty space above. For a main image, aim for a product-group width around 60–75% of the frame, while fitting the complete product in every requested export crop. Follow the selected scene's jewelry tray, velvet pad, mirror surface, light and background without recoloring the product. Do not invent unseen clasps, teeth, posts, or measurements."
			switch item.WearType {
			case "earring":
				if item.Slot == "sku" {
					shot += " Show only the single color and style selected for this SKU, as one matching pair when supported by the reference, posed with a natural slight front-to-back diagonal stagger and a clean gap between the two earrings so they never touch or fuse together. Other colors in a source assortment are context and must not appear. Do not mix colors within a pair."
				} else {
					shot += " For earrings or studs, pose each pair with a natural three-quarter diagonal stagger and a clear breathing gap between the two pieces inside the crop-safe area—never press or glue two earrings together like a dumbbell. Do not copy a thin single horizontal row or leave the top half empty. Follow the slot's primary-color and auxiliary-color selection rather than automatically reproducing every pair in the references. Do not fuse adjacent pieces."
				}
			case "necklace":
				shot += " Show the whole necklace, including visible chain ends and pendant, in a natural open curve or loop. Preserve link and bead arrangement; do not shorten the chain or turn one necklace into a layered set."
			case "bracelet":
				shot += " Show the entire bracelet or bangle in a natural loop or open position matching the source. Preserve its bead and clasp arrangement; do not turn it into a necklace or add matching pieces."
			case "hair_accessory":
				shot += " Show the complete hair accessory, including its visible front, thickness and fastening. Preserve whether the source shows one clip or a pair; do not turn a barrette into a jaw clip or create a new mechanism."
			}
			if item.Slot == "sku" && item.WearType != "earring" {
				shot += " Show only the single color and style selected for this SKU, as one single unit matching the reference. Other colors in a source assortment are context and must not appear."
			}
		}
		item.TemplateSnapshot.Photography = &Photography{Version: 1, Shot: shot, Placement: placement(product)}
		item.TemplateSnapshot.DisplayOrder = map[string]int{"d1": 10, "d6": 20, "d4": 30, "d3": 40, "d5": 50, "d2": 60, "d7": 70, "d8": 80, "d9": 90}[item.Slot]
	}
}

func itemPlacement(item Item, product core.Product) string {
	if shot := item.TemplateSnapshot.Photography; shot != nil {
		return shot.Placement
	}
	return placement(product)
}

// wearShot copies the config: two images must not mutate a shared Wear pointer.
func wearShot(item Item) *Wear {
	if item.TemplateSnapshot.Wear == nil {
		return nil
	}
	w := *item.TemplateSnapshot.Wear
	if item.TemplateKey == "detail_wear" && item.Seq%2 == 0 {
		w.Framing = "closeup"
	}
	return &w
}

// Conservative local comparison; a suspected duplicate asks for review and never
// spends another generation automatically. Size comparisons intentionally match.
func (a *Module) checkSiblingComposition(ctx context.Context, item *Item, output image.Image) {
	if item.SetID == nil || item.Slot != "d4" || item.ProductMode != "model" || item.SizeCompare {
		return
	}
	siblings, err := a.currentItems(ctx, *item.SetID)
	if err != nil {
		return
	}
	for _, sibling := range siblings {
		if sibling.ID == item.ID || sibling.Slot != item.Slot || sibling.Seq == item.Seq || sibling.OutputAssetID == 0 || sibling.ModelID != item.ModelID || sibling.Human == "discard" {
			continue
		}
		other, err := a.outputImage(sibling)
		if err != nil {
			continue
		}
		diff := imaging.Diff(output, other)
		if number(diff["phash_distance"]) <= 3 && number(diff["color_delta"]) <= 15 {
			item.Route = "manual"
			item.RouteReasons = append(item.RouteReasons, fmt.Sprintf("与同屏第 %d 张构图疑似重复，请比较景别和姿势", sibling.Seq))
			return
		}
	}
}

func shotPrompt(item Item) string {
	if frozen := item.TemplateSnapshot.Photography; frozen != nil {
		return frozen.Shot
	}
	return unfrozenShotPrompt(item)
}

func unfrozenShotPrompt(item Item) string {
	w := wearShot(item)
	if item.ProductMode != "model" || w == nil {
		return ""
	}
	body, _ := resolveBodyPart(w, item.WearType)
	prompt := assets.WornFramingPrompt(body, w.Framing)
	if item.TemplateKey == "detail_wear" {
		if item.Seq%2 == 0 {
			prompt += " This image explains the wearing detail: use a three-quarter side view and a much tighter camera distance than the companion portrait. Show one clearly visible wearing area; avoid repeating the portrait composition. Follow the actual accessory position: a rear hair clip stays at the back, a bracelet stays on the wrist, and a necklace keeps its full visible drape."
		} else {
			prompt += " This image explains overall styling and the relationship to the hairstyle, neckline or sleeve. Use the overview framing specified above; the companion image will show a closer detail. Do not repeat that close-up or move the accessory just to face the camera."
		}
	}
	return prompt
}
