package creative

import (
	"slices"

	"xstudio/internal/core"
)

type EditorialDirection struct {
	Surface     string `json:"surface"`
	Prop        string `json:"prop,omitempty"`
	Composition string `json:"composition"`
}

func nativeDetailDirection(item Item) *EditorialDirection {
	switch item.Slot {
	case "d1":
		return &EditorialDirection{
			Surface:     "warm-white satin with a few broad natural folds",
			Prop:        "warm-white satin",
			Composition: "asymmetric lower-left to upper-right diagonal product photograph with open space for the left-biased headline",
		}
	case "d4":
		return &EditorialDirection{
			Surface:     "soft warm interior out of focus",
			Composition: "near-ear three-quarter portrait led by the person's face and the naturally worn stud",
		}
	case "d6":
		return &EditorialDirection{
			Surface:     "one continuous matte cream ceramic interior",
			Prop:        "one normally sized shallow ceramic dish",
			Composition: "top-to-bottom color groups sharing the same dish and photographed at matching scale",
		}
	case "d3":
		return &EditorialDirection{
			Surface:     "continuous pale warm-grey fine-grained stone with no visible slab edge",
			Prop:        "pale warm-grey stone surface",
			Composition: "two large macro studies of the pearl surface and the straight post, each with its own crop",
		}
	case "d5":
		return &EditorialDirection{
			Surface:     "an uninterrupted matte warm-white tabletop",
			Composition: "structured parameter rows lead, with a much smaller pair offset high or to one side as a secondary visual anchor",
		}
	case "d8":
		direction := &EditorialDirection{
			Surface:     "warm ivory paper",
			Composition: "offset rectangular paper areas organize the supplied information beside a dimensional jewelry photograph",
		}
		if slices.ContainsFunc(item.Texts, func(text ExpectedText) bool { return text.Key == "certificate" }) {
			direction.Prop = "a plain rectangular certificate placeholder card"
		}
		return direction
	}
	return nil
}

func mainGroupDirection(item Item) *EditorialDirection {
	switch item.Slot {
	case "main1":
		direction := &EditorialDirection{
			Surface:     "warm ivory paper with a natural edge",
			Prop:        "warm ivory paper",
			Composition: "product-first overview with the matching pair naturally staggered and the complete pieces in the centered mobile crop",
		}
		if item.TemplateSnapshot.MainVisual.CoverSurface == core.CreamCeramicCover {
			direction.Surface = "warm-white tabletop and a low matte cream ceramic display tile"
			direction.Prop = "low cream ceramic display tile"
		}
		return direction
	case "main2":
		return &EditorialDirection{
			Surface:     "quiet warm-white background behind the model",
			Composition: "a close three-quarter wearing portrait with space for the short labels",
		}
	case "main3":
		return &EditorialDirection{
			Surface:     "a flat warm-neutral matte comparison surface",
			Composition: "balanced side-by-side color groups, each with equal scale and a clear label",
		}
	case "main4":
		direction := &EditorialDirection{
			Surface:     "warm ivory paper with soft directional light",
			Composition: "short information lines lead, with a small supporting photograph of the actual stud",
		}
		if slices.ContainsFunc(item.Texts, func(text ExpectedText) bool { return text.Key == "certificate" }) {
			direction.Prop = "a plain rectangular certificate placeholder card"
		}
		return direction
	case "main5":
		return &EditorialDirection{
			Surface:     "continuous fine-grained warm-grey surface in the macro views and a softly lit background in the wearing view",
			Composition: "four balanced detail tiles with independent crops for pearl surface, connection, side profile and wearing",
		}
	}
	return nil
}

func (d EditorialDirection) description() string {
	prop := d.Prop
	if prop == "" {
		prop = "no featured styling object"
	}
	return "Surface: " + d.Surface + ". Main styling object: " + prop + ". Composition: " + d.Composition + "."
}

func itemEditorialDirection(item Item) *EditorialDirection {
	if detail := item.TemplateSnapshot.NativeDetail; detail != nil {
		return detail.Direction
	}
	if main := item.TemplateSnapshot.MainVisual; main != nil {
		return main.Direction
	}
	return nil
}

func validateEditorialDirections(items []Item) error {
	type groupChoice struct{ kind, value string }
	compositions, props := map[groupChoice]bool{}, map[groupChoice]bool{}
	for _, item := range items {
		direction := itemEditorialDirection(item)
		if direction == nil {
			continue
		}
		composition := groupChoice{item.TemplateSnapshot.Kind, direction.Composition}
		prop := groupChoice{item.TemplateSnapshot.Kind, direction.Prop}
		if compositions[composition] || (direction.Prop != "" && props[prop]) {
			return problem(409, "出图组的主构图或主衬物重复，请调整出图方案")
		}
		compositions[composition] = true
		if direction.Prop != "" {
			props[prop] = true
		}
	}
	return nil
}
