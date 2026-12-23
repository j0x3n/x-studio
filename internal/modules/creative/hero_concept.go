package creative

import (
	"cmp"
	"slices"
	"strings"
	"xstudio/internal/core"
)

const heroScene = "scene"

var heroConcepts = map[string]struct{ display, shot string }{
	heroScene:         {"all", "Follow the selected scene for surface, props, lighting and camera. Build visual hierarchy with placement, light and negative space, never by enlarging or shrinking a color. Compose the product group as a whole for a shopping thumbnail; avoid a thin row or excessive empty space."},
	"ivory_paper":     {"single", "Use a gently elevated 45-degree camera angle. A soft torn edge of fine cream fiber paper cuts diagonally through the backdrop; side window light gives a delicate soft contact shadow. Place the target unit slightly off-center, with a relaxed diagonal stagger between paired pieces. Both pieces of a pair are equally important and sharp. The complete target spans about 45–55% of the square crop width. No other color, variant inset, tray, or extra prop."},
	"champagne_satin": {"all", "Use an elevated 60-degree camera angle and champagne fabric with restrained shallow folds and directional soft light. Arrange confirmed colors in a loose triangle (for three colors: two units above, one below), with breathing room and varied orientation. Keep all units on nearly the same plane and sharp enough to identify. Together the units span about 65–75% of the square crop width. No SKU grid, individual frames, cards, or close-up inset."},
	"mist_blue":       {"all", "Use a lower 35–45 degree camera angle. Arrange the confirmed color units across one wide, shallow arc on a low, translucent mist-blue glass circular plinth against a cool blue-gray background. Vary the individual directions naturally, while keeping product groups separate and readable. Use neutral white soft light with subtle reflections; do not tint the product blue. Together the units span about 65–75% of the square crop width. The plinth is a photography surface, never product packaging. No grid, variant inset, or extra prop."},
}

func validHeroConcept(key string) bool {
	_, ok := heroConcepts[key]
	return ok || isNativeBrandConcept(key)
}

func isStoneHero(item Item) bool {
	return item.TemplateKey == "main_hero_stone" && item.Slot == "main1" && item.ProductMode == "redraw"
}

func heroOverridesScene(item Item) bool {
	d := item.TemplateSnapshot.HeroDesign
	return d != nil && d.Version >= 3 && d.Concept != "" && d.Concept != heroScene
}

// If a color was explicitly left unbound or its source is outside the selected
// references, never ask the model to make it by recoloring a different variant.
func heroReferenceColors(product core.Product, colors []string, refs []core.Photo) []string {
	explicit := explicitSKUInputs(product)
	if len(explicit) == 0 {
		return slices.Clone(colors)
	}
	out := []string{}
	for _, color := range colors {
		for _, input := range explicit {
			if strings.TrimSpace(input.Name) == color && slices.ContainsFunc(refs, func(ph core.Photo) bool { return ph.ID == input.AssetID }) {
				out = append(out, color)
				break
			}
		}
	}
	return out
}

// A photo bound to several colors is the relative-scale evidence for those
// variants. Preserve source order otherwise; close-ups are detail evidence.
func orderHeroGroupReference(product core.Product, refs []core.Photo, colors []string) []core.Photo {
	bindings := map[int64]int{}
	for _, input := range explicitSKUInputs(product) {
		if input.AssetID != 0 && slices.Contains(colors, strings.TrimSpace(input.Name)) {
			bindings[input.AssetID]++
		}
	}
	out := slices.Clone(refs)
	slices.SortStableFunc(out, func(a, b core.Photo) int { return cmp.Compare(bindings[b.ID], bindings[a.ID]) })
	return out
}

func heroShot(design HeroDesign, wear string) string {
	unit := "ONE complete product unit, preserving the exact piece count in the reference"
	details := "Keep the original construction, finish and visible marks. Do not invent hardware or mix colors within a unit."
	switch wear {
	case "earring":
		unit = "ONE matching PAIR of earrings"
		details += " Keep the two earrings separate, with a visible natural gap and no fusion. Retain the photographed bead contour (including slightly flattened or irregular profiles), natural surface marks, luster and original thin post where visible. Do not replace them with perfect plastic spheres or add backs, mounts or fittings not shown in the originals. Do not enlarge a bead relative to its post."
	case "bracelet":
		unit = "ONE single bracelet or bangle"
	case "necklace":
		unit = "ONE single necklace or pendant"
	case "ring":
		unit = "ONE single ring"
	case "hair_accessory":
		unit = "ONE hair accessory unit, preserving whether it is a single piece or a matching set"
	}
	shot := "MAIN LISTING HERO. " + details
	if design.Display == "single" || len(design.VisibleColors) <= 1 {
		color := design.PrimaryColor
		if color == "" {
			color = "the confirmed target color visible in the reference"
		}
		shot += " Show only " + unit + " in " + color + ". Other variants in the references are context only and must not appear."
	} else {
		shot += " For each of the supported target colors " + core.JS(design.VisibleColors) + ", show " + unit + ". These are alternative colors, never a bundle. Place all units at the same photographic scale and preserve their actual relative dimensions as seen in the SAME reference frame. Use the shared group photograph as the authority for relative scale and hue; use isolated close-ups only for construction, contour and finish. Never compare pixel diameters from different photographs or invent a physical size when none is supplied. Use the real photographed hue of each color; names identify variants and must not cause a different hue or recoloring. Omit a color only if not supported by the original photos. Do not invent, duplicate, independently resize, or mix variants."
		if design.Concept == heroScene && design.PrimaryColor != "" {
			shot += " Use position, light and negative space to draw attention to " + design.PrimaryColor + " while all colors remain readable at their true relative scale."
		}
	}
	shot += " " + heroConcepts[design.Concept].shot
	shot += " Keep every product silhouette inside the shared square and 3:4 crop-safe area, clear at 180px and 360px. Do not add text, sizes, badges, borders, logos or watermarks."
	if len(design.Colors) > 1 {
		shot += " Leave the bottom 16% of the central square completely clear of product for a short color-choice label added locally. The label describes options, not additional pieces in the package."
	}
	return shot
}
