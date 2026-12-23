package creative

import (
	"context"
	"image"
	"reflect"
	"slices"

	"xstudio/internal/core"
)

type brandFramingRepair struct {
	Base          mainGroupOutputRef `json:"base"`
	SourceAssetID int64              `json:"source_asset_id"`
	Note          string             `json:"note"`
}

func freeBrandImage(item Item) bool {
	plan := item.TemplateSnapshot.BrandPlan
	return plan != nil && !plan.Evidence && plan.Protected == ""
}

func (a *Module) brandFramingBase(ctx context.Context, product core.Product, current Item, baseID, sourceID int64, note string) (brandFramingRepair, image.Image, error) {
	t := current.TemplateSnapshot
	if !freeBrandImage(current) || current.ProductMode != "redraw" || current.SetID == nil ||
		current.ListingID != product.ListingID || len(t.BrandPlan.References) == 0 || current.CanvasFile != "" || current.Hard.Layout != nil {
		return brandFramingRepair{}, nil, problem(409, "当前图片不适用于原生取景修正")
	}
	old, err := a.item(ctx, baseID)
	if err != nil || !old.Superseded || old.SetID == nil || *old.SetID != *current.SetID ||
		old.ListingID != current.ListingID || old.Slot != current.Slot || old.Seq != current.Seq || old.Variant != current.Variant ||
		old.Attempt >= current.Attempt || old.OutputAssetID == 0 || old.ProductMode != current.ProductMode ||
		old.TemplateKey != current.TemplateKey || old.TemplateVersion != current.TemplateVersion || old.CanvasFile != "" || old.Hard.Layout != nil ||
		old.TemplateSnapshot.GenSize != t.GenSize || !slices.Equal(old.TemplateSnapshot.Export, t.Export) ||
		!reflect.DeepEqual(old.TemplateSnapshot.BrandPlan, t.BrandPlan) || !slices.Equal(old.Texts, current.Texts) {
		return brandFramingRepair{}, nil, problem(409, "请选择本套同图位和相同冻结方案的历史成品")
	}
	if sourceID == 0 {
		sourceID = t.BrandPlan.References[0].AssetID
	}
	if !slices.ContainsFunc(t.BrandPlan.References, func(ref HeroReference) bool { return ref.AssetID == sourceID }) {
		return brandFramingRepair{}, nil, problem(409, "取景修正须使用本图位冻结的商品原图")
	}
	if t.BrandPlan.Brand != nil && t.BrandPlan.Brand.ShopID != product.ShopID {
		return brandFramingRepair{}, nil, problem(409, "冻结店标不属于当前店铺")
	}
	data, err := a.mainGroupOutputBytes(ctx, product.ID, old.OutputAssetID, true)
	if err != nil {
		return brandFramingRepair{}, nil, err
	}
	base, err := decodePNG(data)
	if err != nil {
		return brandFramingRepair{}, nil, problem(409, "历史成品无法读取")
	}
	w, h := imageSize(t.GenSize)
	if base.Bounds().Dx() != w || base.Bounds().Dy() != h {
		return brandFramingRepair{}, nil, problem(409, "历史成品与冻结画幅不一致")
	}
	ref := mainGroupOutputRef{ItemID: old.ID, AssetID: old.OutputAssetID, SHA256: heroBrandSHA(data)}
	return brandFramingRepair{Base: ref, SourceAssetID: sourceID, Note: note}, base, nil
}

func (a *Module) checkedBrandFramingBase(ctx context.Context, product core.Product, current Item, repair brandFramingRepair) (image.Image, error) {
	frozen, base, err := a.brandFramingBase(ctx, product, current, repair.Base.ItemID, repair.SourceAssetID, repair.Note)
	if err != nil {
		return nil, err
	}
	if frozen.Base != repair.Base {
		return nil, problem(409, "冻结的历史成品画面已变化")
	}
	return base, nil
}

func brandFramingRepairPrompt(prompt string, repair brandFramingRepair) string {
	return prompt + "\n\nUse reference 1 as the existing finished image and preserve its design. Reference 2 is the frozen original product photograph for fidelity. When supplied, reference 3 is the original graphic mark for fidelity. Apply this confirmed framing correction: " + repair.Note +
		"\nLimit changes to camera distance, framing, the retained visible area and repositioning the existing mark or text block for crop clearance. Keep the frozen product construction, component relationships, materials, colors, visible identity, exact on-image wording and graphic mark. Preserve the existing scene and style. Do not add parts, facts, people, text, stamps or accessories. Return the complete native image at the frozen size."
}
