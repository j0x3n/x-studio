package creative

import (
	"context"
	"errors"
	"image"
	"slices"
	"strings"

	"xstudio/internal/core"
	"xstudio/internal/modules/assets"
)

type brandModelRepair struct {
	Base             mainGroupOutputRef `json:"base"`
	ModelID          int64              `json:"model_id"`
	ReferenceID      int64              `json:"model_reference_id"`
	ReferenceSHA256  string             `json:"model_reference_sha256"`
	ProductReference HeroReference      `json:"product_reference"`
	ModelDescription string             `json:"model_description"`
}

func (a *Module) prepareBrandModelRepair(ctx context.Context, u core.User, product core.Product, item Item) (brandModelRepair, error) {
	if !freeBrandImage(item) || item.ProductMode != "model" || item.SetID == nil || item.Superseded || item.OutputAssetID == 0 ||
		item.ModelID == 0 || item.CanvasFile != "" || item.Hard.Layout != nil || item.SizeCompare {
		return brandModelRepair{}, problem(409, "当前图片不适用于人物修正")
	}
	plan := item.TemplateSnapshot.BrandPlan
	if plan.ModelRefID == 0 || !slices.Equal(item.ModelRefIDs, []int64{plan.ModelRefID}) ||
		len(plan.References) != 1 || !slices.Equal(item.SourceAssetIDs, []int64{plan.References[0].AssetID}) {
		return brandModelRepair{}, problem(409, "成品缺少匹配的冻结人物或商品原图")
	}
	repair := brandModelRepair{Base: mainGroupOutputRef{ItemID: item.ID, AssetID: item.OutputAssetID},
		ModelID: item.ModelID, ReferenceID: plan.ModelRefID, ProductReference: plan.References[0]}
	if _, err := a.brandModelRepairInputs(ctx, u, product, item, &repair, false); err != nil {
		return brandModelRepair{}, err
	}
	if err := a.DB.QueryRowContext(ctx, `SELECT description FROM shop_models WHERE id=?`, item.ModelID).Scan(&repair.ModelDescription); err != nil {
		return brandModelRepair{}, err
	}
	repair.ModelDescription = strings.TrimSpace(repair.ModelDescription)
	if repair.ModelDescription == "" {
		return brandModelRepair{}, problem(409, "请先在模特库填写人物特征")
	}
	return repair, nil
}

func (a *Module) brandModelRepairInputs(ctx context.Context, u core.User, product core.Product, item Item, repair *brandModelRepair, history bool) ([]image.Image, error) {
	plan := item.TemplateSnapshot.BrandPlan
	if !freeBrandImage(item) || item.ProductMode != "model" || item.ListingID != product.ListingID ||
		item.ModelID != repair.ModelID || plan.ModelRefID != repair.ReferenceID ||
		!slices.Equal(plan.References, []HeroReference{repair.ProductReference}) || (plan.Brand != nil && plan.Brand.ShopID != product.ShopID) {
		return nil, problem(409, "冻结的人物修正资料已变化")
	}
	if !history && (item.Superseded || item.ID != repair.Base.ItemID || item.OutputAssetID != repair.Base.AssetID ||
		!slices.Equal(item.ModelRefIDs, []int64{repair.ReferenceID}) || !slices.Equal(item.SourceAssetIDs, []int64{repair.ProductReference.AssetID})) {
		return nil, problem(409, "人物修正须使用本图位的当前成品")
	}
	if history && (repair.Base.SHA256 == "" || repair.ReferenceSHA256 == "" || plan.ModelDescription != repair.ModelDescription) {
		return nil, problem(409, "冻结的人物修正资料不完整")
	}
	if history {
		old, err := a.item(ctx, repair.Base.ItemID)
		if err != nil || !old.Superseded || old.SetID == nil || item.SetID == nil || *old.SetID != *item.SetID ||
			old.ListingID != item.ListingID || old.Slot != item.Slot || old.Seq != item.Seq || old.Variant != item.Variant ||
			old.Attempt+1 != item.Attempt || old.OutputAssetID != repair.Base.AssetID || old.ModelID != item.ModelID {
			return nil, problem(409, "人物修正的前一版成品不可用")
		}
	}
	data, err := a.mainGroupOutputBytes(ctx, product.ID, repair.Base.AssetID, history)
	if err != nil {
		return nil, err
	}
	base, err := decodePNG(data)
	w, h := imageSize(item.TemplateSnapshot.GenSize)
	if err != nil || base.Bounds().Size() != image.Pt(w, h) {
		return nil, problem(409, "人物修正成品与冻结画幅不一致")
	}
	model, modelSHA, err := assets.WornIdentityReference(a.Core, u, product.ShopID, repair.ModelID, repair.ReferenceID)
	if err != nil {
		var worn *assets.WornError
		if errors.As(err, &worn) {
			return nil, problem(worn.Status, worn.Message)
		}
		return nil, err
	}
	baseSHA := heroBrandSHA(data)
	if repair.Base.SHA256 != "" && (repair.Base.SHA256 != baseSHA || repair.ReferenceSHA256 != modelSHA) {
		return nil, problem(409, "人物修正的成品或身份参考文件已变化")
	}
	photos, err := a.frozenProductPhotos(product, plan.References, false)
	if err != nil {
		return nil, err
	}
	original, err := a.sourceImage(photos[0])
	if err != nil {
		return nil, err
	}
	repair.Base.SHA256, repair.ReferenceSHA256 = baseSHA, modelSHA
	return []image.Image{base, model, original}, nil
}

func brandModelRepairPrompt(item Item, repair brandModelRepair) string {
	return "Edit reference 1 as the existing finished image. Reference 2 is the sole source of the model's identity. Reference 3 is the original product photograph, for product fidelity only. " +
		brandModelIdentityPrompt(repair.ModelDescription) +
		"\nCorrect only the visible facial shape and natural expression. Restore the model reference's actual cheek width and fullness, jaw contour and other visible facial proportions wherever the existing image differs. Match the shape as well as the expression. Keep the person's other facial features intact. Preserve the existing camera angle, crop, pose, hair, clothing, lighting, background, product scale and wearing position, and the original lettering, text size and graphic mark from reference 1. Preserve the photographed materials and connections in reference 3. Keep the face partially outside the frame if the original shot crops it. Return one finished PNG at " + item.TemplateSnapshot.GenSize + "."
}
