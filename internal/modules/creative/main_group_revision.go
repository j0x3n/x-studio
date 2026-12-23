package creative

import (
	"context"
	"image"
	"slices"

	"xstudio/internal/core"
)

const ceramicCoverShot = "Use a low, matte cream ceramic display tile with a broad horizontal oval silhouette and a continuous, gently curved edge, on a smooth warm-white surface lit by natural window light. Use a normally sized display tile, not a miniature platter just larger than the studs; the edge can extend beyond the frame. This is an understated photography prop, not packaging or product evidence. No torn paper, box, raised showcase, bold diagonal edge or busy backdrop. Arrange the two matching studs in the target color naturally staggered on the low tile, with clear separation and both original posts independently visible when shown in the product references. Keep the original finish and color of all hardware. Vary their directions gently so the posts are not parallel or both pointing toward the upper left. Keep each pearl front about 14% of the center square width and the complete pair comfortably inside the crop. Place the small original brand mark in the lower-right corner of the centered square, away from the portrait edges."

type mainGroupOutputRef struct {
	ItemID  int64  `json:"item_id"`
	AssetID int64  `json:"asset_id"`
	SHA256  string `json:"sha256"`
}

type mainGroupPrevious struct {
	item Item
	ref  mainGroupOutputRef
}

func (a *Module) mainGroupRevision(ctx context.Context, product core.Product, sourceID int64) (map[string]mainGroupPrevious, error) {
	if sourceID == 0 {
		return nil, nil
	}
	if sourceID < 0 {
		return nil, problem(400, "来源主图套编号不正确")
	}
	set, err := a.set(ctx, sourceID)
	if err != nil || set.ListingID != product.ListingID || set.Status != "exported" || set.Params.MainGroup == nil {
		return nil, problem(409, "请选择当前上架版本已经导出的主图组")
	}
	items, err := a.currentItems(ctx, set.ID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]mainGroupPrevious, 3)
	for _, item := range items {
		if !slices.Contains([]string{"main3", "main4", "main5"}, item.Slot) {
			continue
		}
		if item.Human != "pass" || item.OutputAssetID == 0 || item.TemplateSnapshot.MainVisual == nil {
			return nil, problem(409, "来源主图组缺少已审核的颜色、材质或四格细节图")
		}
		data, err := a.mainGroupOutputBytes(ctx, product.ID, item.OutputAssetID, false)
		if err != nil {
			return nil, err
		}
		out[item.Slot] = mainGroupPrevious{item: item, ref: mainGroupOutputRef{ItemID: item.ID, AssetID: item.OutputAssetID, SHA256: heroBrandSHA(data)}}
	}
	if len(out) != 3 {
		return nil, problem(409, "来源主图组缺少已审核的颜色、材质或四格细节图")
	}
	return out, nil
}

func copyMainGroupOutput(item *Item, old Item, visual *MainVisualSnapshot, ref mainGroupOutputRef, settings *ShopSettings) {
	item.TemplateKey, item.TemplateVersion, item.TemplateSnapshot = old.TemplateKey, old.TemplateVersion, old.TemplateSnapshot
	item.ProductMode, item.SceneSnapshot, item.SourceAssetIDs = old.ProductMode, old.SceneSnapshot, old.SourceAssetIDs
	item.Texts = old.Texts
	visual.ReuseItemID, visual.ReuseAssetID, visual.ReuseSHA256 = ref.ItemID, ref.AssetID, ref.SHA256
	item.TemplateSnapshot.MainVisual = visual
	if settings != nil {
		templates := []Template{item.TemplateSnapshot}
		freezeMainRatios(templates, settings.MainRatios)
		item.TemplateSnapshot.Export = templates[0].Export
	}
}

func (a *Module) mainGroupReusableOutput(ctx context.Context, product core.Product, slot string, visual *MainVisualSnapshot) (Item, []byte, error) {
	if slot == "main1" {
		return a.mainGroupHero(ctx, product, &core.MainVisualPlan{Style: visual.Style, HeroItemID: visual.ReuseItemID})
	}
	old, err := a.item(ctx, visual.ReuseItemID)
	if err != nil {
		return Item{}, nil, err
	}
	if old.ListingID != product.ListingID || old.Slot != slot || old.Superseded || old.Human != "pass" ||
		old.OutputAssetID != visual.ReuseAssetID || !slices.Contains([]string{"main3", "main4"}, slot) {
		return Item{}, nil, problem(409, "沿用主图来源不适用于当前图位")
	}
	data, err := a.mainGroupOutputBytes(ctx, product.ID, old.OutputAssetID, false)
	return old, data, err
}

func awaitingMainGroupWearTile(item Item) bool {
	visual := item.TemplateSnapshot.MainVisual
	return visual != nil && visual.WearTileBase != nil && item.Slot == "main5" && item.OutputAssetID == 0
}

func (a *Module) approvedMainGroupWear(ctx context.Context, product core.Product, detail Item) (mainGroupOutputRef, error) {
	if !awaitingMainGroupWearTile(detail) || detail.SetID == nil {
		return mainGroupOutputRef{}, problem(409, "当前四格图不在等待上耳效果")
	}
	visual := detail.TemplateSnapshot.MainVisual
	items, err := a.currentItems(ctx, *detail.SetID)
	if err != nil {
		return mainGroupOutputRef{}, err
	}
	for _, wear := range items {
		if wear.Slot != "main2" || wear.Human != "pass" || wear.OutputAssetID == 0 || wear.ListingID != detail.ListingID ||
			wear.ModelID != detail.ModelID || !slices.Equal(wear.ModelRefIDs, []int64{visual.ModelRefID}) {
			continue
		}
		data, err := a.mainGroupOutputBytes(ctx, product.ID, wear.OutputAssetID, false)
		if err != nil {
			return mainGroupOutputRef{}, err
		}
		return mainGroupOutputRef{ItemID: wear.ID, AssetID: wear.OutputAssetID, SHA256: heroBrandSHA(data)}, nil
	}
	return mainGroupOutputRef{}, problem(409, "请先通过本套同一模特的上耳效果")
}

func (a *Module) frozenMainGroupOutput(ctx context.Context, product core.Product, ref mainGroupOutputRef, slot string) (image.Image, error) {
	item, err := a.item(ctx, ref.ItemID)
	if err != nil {
		return nil, err
	}
	if item.ListingID != product.ListingID || item.Slot != slot || item.OutputAssetID != ref.AssetID || item.Human != "pass" || item.Superseded {
		return nil, problem(409, "定向编辑使用的已审主图已变化")
	}
	data, err := a.mainGroupOutputBytes(ctx, product.ID, ref.AssetID, false)
	if err != nil {
		return nil, err
	}
	if heroBrandSHA(data) != ref.SHA256 {
		return nil, problem(409, "定向编辑使用的已审主图画面已变化")
	}
	return decodePNG(data)
}

func (a *Module) mainGroupWearTileInputs(ctx context.Context, product core.Product, item *Item, job core.Job, original image.Image) ([]image.Image, error) {
	wear, err := typed[mainGroupOutputRef](job.Params["wear_image"])
	if err != nil {
		return nil, err
	}
	current, err := a.approvedMainGroupWear(ctx, product, *item)
	if err != nil {
		return nil, err
	}
	if wear != current {
		return nil, problem(409, "已审核的上耳效果发生变化，请重新选择")
	}
	visual := item.TemplateSnapshot.MainVisual
	base, err := a.frozenMainGroupOutput(ctx, product, *visual.WearTileBase, "main5")
	if err != nil {
		return nil, err
	}
	portrait, err := a.frozenMainGroupOutput(ctx, product, wear, "main2")
	if err != nil {
		return nil, err
	}
	item.ModelRefIDs = []int64{visual.ModelRefID}
	return []image.Image{base, portrait, original}, nil
}

func mainGroupWearTilePrompt(item Item) string {
	return "Edit reference 1, the complete square four-panel product image. Replace only the photograph inside the bottom-right wearing tile with the same person from reference 2, the approved wearing illustration in this set. Match that person's actual jaw, eyes, lips and hairstyle as shown, with the small pearl in the actual target color naturally seated on the nearer earlobe. Use reference 3 as the actual stud construction and color reference. Keep the other three photographic tiles exactly as shown in reference 1, including the already-correct post connection in the upper-right tile. Preserve the existing positions of all labels and the small original brand mark from reference 1. Do not copy any lettering or logo from reference 2. Keep these exact labels unchanged: " + core.JS(mainGroupLabels(item)) + ". Return one complete square image."
}
