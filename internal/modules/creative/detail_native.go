package creative

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"

	"xstudio/internal/core"
	"xstudio/internal/media"
	"xstudio/internal/modules/assets"
	"xstudio/internal/modules/scenes"
)

type DetailGroupParams struct {
	Demo *MainGroupDemo `json:"demo,omitempty"`
}

type NativeDetailSnapshot struct {
	Version        int                   `json:"version"`
	Style          string                `json:"style"`
	CoverSurface   string                `json:"cover_surface,omitempty"`
	Direction      *EditorialDirection   `json:"direction,omitempty"`
	Demo           bool                  `json:"demo,omitempty"`
	Brand          *HeroBrand            `json:"brand"`
	References     []HeroReference       `json:"references"`
	ModelRefID     int64                 `json:"model_ref_id,omitempty"`
	StyleReference *DetailStyleReference `json:"style_reference,omitempty"`
	CopyBlocks     []CopyBlockSnapshot   `json:"copy_blocks,omitempty"`
}

type DetailStyleReference struct {
	mainGroupOutputRef
	Slot string `json:"slot"`
	Role string `json:"role"`
}

var ivoryDetailSlots = []string{"d1", "d4", "d6", "d3", "d5", "d8"}

func nativeDetailTemplate(t Template) bool {
	return t.Kind == "detail" && slices.Contains(ivoryDetailSlots, t.Slot) && t.Key == "workbench_ivory_detail_"+t.Slot
}

func (a *Module) refreshNativeDetailTemplate(ctx context.Context, item Item) (Item, error) {
	snapshot := item.TemplateSnapshot
	if snapshot.NativeDetail == nil || !nativeDetailTemplate(snapshot) || item.OutputAssetID == 0 {
		return Item{}, problem(409, "只有已生成的原生详情可以更新模板重画")
	}
	fresh, err := a.template(ctx, item.TemplateKey)
	if err != nil {
		return Item{}, err
	}
	if !fresh.Enabled || !nativeDetailTemplate(fresh) || fresh.Key != snapshot.Key || fresh.Slot != item.Slot ||
		fresh.ProductMode != item.ProductMode || fresh.GenSize != snapshot.GenSize || fresh.Version <= item.TemplateVersion {
		return Item{}, problem(409, "当前图位没有适用的新模板版本")
	}
	snapshot.Prompt, snapshot.Purpose, snapshot.Version = fresh.Prompt, fresh.Purpose, fresh.Version
	detail := *snapshot.NativeDetail
	detail.CoverSurface, detail.Direction = "", nativeDetailDirection(item)
	snapshot.NativeDetail = &detail
	item.TemplateSnapshot, item.TemplateVersion = snapshot, fresh.Version
	return item, nil
}

func ivoryStudPlan(product core.Product, plan PlanConfig) bool {
	if plan.MainVisual == nil || plan.MainVisual.Style != "ivory_editorial" ||
		product.Category == nil || product.Category.Key != "pearl" {
		return false
	}
	style := strings.ToLower(stringValue(product.Info["style"]))
	return wearType(style) == "earring" && (strings.Contains(style, "耳钉") || strings.Contains(style, "耳釘") ||
		slices.Contains(strings.Fields(style), "stud") || slices.Contains(strings.Fields(style), "studs"))
}

// The approved primary images may inform styling, visible details or the wearer.
// The product reference for every new image is still an original photograph.
func (a *Module) approvedDetailReferences(ctx context.Context, product core.Product, visual *core.MainVisualPlan) (map[string]Item, error) {
	heroID := visual.HeroItemID
	explicit := heroID != 0
	if explicit && visual.HeroListingID != product.ListingID {
		return nil, nil
	}
	if !explicit {
		err := a.DB.QueryRowContext(ctx, `SELECT i.id FROM creative_items i
			JOIN creative_sets s ON s.id=i.set_id AND s.listing_id=i.listing_id
			JOIN listings l ON l.id=i.listing_id
			JOIN assets a ON a.id=i.output_asset_id AND a.product_id=l.product_id
			WHERE i.listing_id=? AND l.product_id=? AND l.shop_id=? AND i.slot='main1'
			AND i.superseded=0 AND i.human='pass' AND s.status='exported' AND json_type(s.params,'$.main_group')='object'
			AND a.kind='output' AND a.stale=0 AND a.archived=0
			AND json_extract(i.template_snapshot,'$.hero_design.version')=?
			AND json_extract(i.template_snapshot,'$.hero_design.concept')=?
			AND json_extract(i.template_snapshot,'$.hero_design.brand.shop_id')=l.shop_id
			ORDER BY s.version DESC,i.id DESC LIMIT 1`,
			product.ListingID, product.ID, product.ShopID, heroBrandVersion, visual.Style).Scan(&heroID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	hero, err := a.item(ctx, heroID)
	if err != nil || hero.SetID == nil || hero.ListingID != product.ListingID || hero.Human != "pass" ||
		hero.Superseded || hero.OutputAssetID == 0 || !nativeBrandHero(hero) ||
		hero.TemplateSnapshot.HeroDesign.Concept != visual.Style || hero.TemplateSnapshot.HeroDesign.Brand.ShopID != product.ShopID {
		if explicit {
			return nil, problem(409, "已选首图不可用，可在商品出图方案把「主图组风格」设为「沿用方案」并保存")
		}
		return nil, nil
	}
	set, err := a.set(ctx, *hero.SetID)
	if err != nil {
		return nil, err
	}
	if set.Status != "exported" || set.ListingID != product.ListingID || set.Params.MainGroup == nil {
		if explicit {
			return nil, problem(409, "所选首图所属主图组尚未导出，请先完成审核并导出")
		}
		return nil, nil
	}
	if explicit {
		if _, err = a.mainGroupOutputBytes(ctx, product.ID, hero.OutputAssetID, false); err != nil {
			var status *statusError
			if errors.As(err, &status) && status.status == 409 {
				return nil, problem(409, "已选首图不可用，可在商品出图方案把「主图组风格」设为「沿用方案」并保存")
			}
			return nil, err
		}
	}
	items, err := a.currentItems(ctx, set.ID)
	if err != nil {
		return nil, err
	}
	approved := map[string]Item{}
	for _, item := range items {
		if item.Human == "pass" && item.OutputAssetID > 0 {
			approved[item.Slot] = item
		}
	}
	approved["main1"] = hero
	return approved, nil
}

func detailStyleSource(item Item, approved map[string]Item) (Item, string) {
	switch item.Slot {
	case "d4":
		old := approved["main2"]
		if old.ModelID == item.ModelID && slices.Equal(old.ModelRefIDs, []int64{item.TemplateSnapshot.NativeDetail.ModelRefID}) {
			return old, "wear_identity"
		}
	case "d3":
		return approved["main5"], "visible_detail"
	case "d8":
		old := approved["main4"]
		if item.TemplateSnapshot.NativeDetail.Demo && old.TemplateSnapshot.MainVisual != nil &&
			old.TemplateSnapshot.MainVisual.Demo && slices.Equal(old.Texts, item.Texts) {
			return old, "demo_layout"
		}
	default:
		return approved["main1"], "photography_style"
	}
	return Item{}, ""
}

func nativeDetailTexts(item *Item, product core.Product, colors []string) {
	category := productHeroCopyFacts(product, nil).Category
	size := mainGroupBeadSize(product)
	add := func(key, value string) {
		if value != "" {
			item.Texts = append(item.Texts, ExpectedText{Key: key, Text: value, Critical: true})
		}
	}
	addSize := func(prefix string) {
		if size != "" {
			add("size", prefix+size)
		}
	}
	switch item.Slot {
	case "d1":
		if category == "" {
			category = product.Name
		}
		add("title", category)
		addSize("珠径")
		add("colors", strings.Join(heroColors(product), " / "))
	case "d4":
		add("title", "上耳效果")
		addSize("珠径")
		add("illustration", "佩戴示意")
	case "d6":
		add("title", heroLabel(len(colors)))
		for i, color := range colors {
			add(fmt.Sprintf("color_%d", i+1), color)
		}
		addSize("珠径")
	case "d3":
		add("title", "珠面与耳针")
		add("pearl", "珠面细节")
		add("post", "耳针结构")
		add("illustration", "细节示意")
	case "d5":
		add("title", "商品参数")
		if category != "" {
			add("category", "品类："+category)
		}
		addSize("珠径：")
		if len(colors) > 0 {
			add("colors", "颜色："+strings.Join(colors, " / "))
		}
	}
}

func (a *Module) prepareNativeDetails(ctx context.Context, product core.Product, plan PlanConfig, items []Item, params Params) error {
	if !ivoryStudPlan(product, plan) {
		for i := range items {
			if nativeDetailTemplate(items[i].TemplateSnapshot) {
				items[i].Error = "请先保存适用于本款珍珠耳钉的浅色画册方案"
			}
		}
		return nil
	}
	visual := plan.MainVisual
	approved, err := a.approvedDetailReferences(ctx, product, visual)
	var referenceError string
	if err != nil {
		var status *statusError
		if !errors.As(err, &status) || status.status != 409 {
			return err
		}
		referenceError = status.Error()
	}
	brand, err := a.activeHeroBrand(ctx, product.ShopID)
	if err != nil {
		return err
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return err
	}
	photos = slices.DeleteFunc(photos, func(ph core.Photo) bool { return ph.Stale })
	originals := media.References(product, photos, len(photos), false)
	var closeup int64
	if len(originals) > 0 {
		closeup = originals[0].ID
	}
	if hero := approved["main1"].TemplateSnapshot.HeroDesign; hero != nil && len(hero.References) > 0 &&
		slices.ContainsFunc(originals, func(photo core.Photo) bool { return photo.ID == hero.References[0].AssetID }) {
		closeup = hero.References[0].AssetID
	}
	colors, colorErr := mainGroupColorOrder(product, visual)
	group := mainGroupColorPhoto(product, colors, originals)
	frozen := map[int64]HeroReference{}
	frozenStyle := map[int64]mainGroupOutputRef{}
	for i := range items {
		item := &items[i]
		t := &item.TemplateSnapshot
		if !nativeDetailTemplate(*t) {
			continue
		}
		snapshot := &NativeDetailSnapshot{Version: 1, Style: visual.Style, Brand: brand, Direction: nativeDetailDirection(*item)}
		t.NativeDetail = snapshot
		item.SceneSnapshot = scenes.Snapshot{}
		if params.SelectedTemplates == nil {
			t.DisplayOrder = (slices.Index(ivoryDetailSlots, item.Slot) + 1) * 10
		}
		if referenceError != "" {
			item.Error = referenceError
			continue
		}
		if brand == nil {
			item.Error = "请在当前店铺上传原始简标"
			continue
		}
		var source = closeup
		if item.Slot == "d6" {
			source = group
			if colorErr != nil {
				item.Error = colorErr.Error()
				continue
			}
			if group == 0 {
				item.Error = "缺少与已确认颜色绑定的同框实拍"
				continue
			}
		}
		ref, ok := frozen[source]
		if !ok {
			index := slices.IndexFunc(originals, func(ph core.Photo) bool { return ph.ID == source })
			if index < 0 {
				item.Error = "所需商品原图已不可用"
				continue
			}
			im, err := a.sourceImage(originals[index])
			if err != nil {
				item.Error = "所需商品原图无法读取"
				continue
			}
			data, err := pngBytes(im)
			if err != nil {
				return err
			}
			ref = HeroReference{AssetID: source, SHA256: heroBrandSHA(data)}
			frozen[source] = ref
		}
		item.SourceAssetIDs, snapshot.References = []int64{source}, []HeroReference{ref}
		nativeDetailTexts(item, product, colors)
		if item.Slot == "d8" {
			var demo *MainGroupDemo
			if params.DetailGroup != nil {
				demo = params.DetailGroup.Demo
			}
			snapshot.Demo = demo != nil
			item.Texts, err = a.mainGroupFacts(ctx, product, plan, demo, &snapshot.CopyBlocks)
			if err != nil {
				item.Error = err.Error()
				continue
			}
			if len(item.Texts) == 0 {
				item.Error = "尚未填写可展示的材质或售后信息"
				continue
			}
			t.Name = item.Texts[0].Text
			snapshot.Direction = nativeDetailDirection(*item)
		}
		if item.ProductMode == "model" {
			item.WearType = "earring"
			item.ModelID, err = a.configuredModel(ctx, product, *t, item.Seq)
			if err != nil {
				item.Error = err.Error()
				continue
			}
			snapshot.ModelRefID, err = assets.WornReferenceID(ctx, a.Core, item.ModelID, product.ShopID, t.Wear.BodyPart, t.Wear.Framing)
			if errors.Is(err, sql.ErrNoRows) {
				item.Error = "已选模特缺少可用的身份参考"
				continue
			}
			if err != nil {
				return err
			}
			item.ModelRefIDs = []int64{snapshot.ModelRefID}
		}
		old, role := detailStyleSource(*item, approved)
		if old.ID == 0 {
			continue
		}
		style, ok := frozenStyle[old.ID]
		if !ok {
			data, err := a.mainGroupOutputBytes(ctx, product.ID, old.OutputAssetID, false)
			if err != nil {
				item.Error = "已审核的详情风格参考不可用"
				continue
			}
			style = mainGroupOutputRef{ItemID: old.ID, AssetID: old.OutputAssetID, SHA256: heroBrandSHA(data)}
			frozenStyle[old.ID] = style
		}
		snapshot.StyleReference = &DetailStyleReference{mainGroupOutputRef: style, Slot: old.Slot, Role: role}
	}
	return validateEditorialDirections(items)
}

func nativeDetailPrompt(item Item) string {
	snapshot := item.TemplateSnapshot.NativeDetail
	roles := "Reference 1 is the only real product evidence. Reference 2 is the original shop graphic mark."
	if snapshot.StyleReference != nil {
		switch snapshot.StyleReference.Role {
		case "wear_identity":
			roles += " Reference 3 is the approved illustrative wearing image; match this person's actual hairstyle, eyes, lips and jaw, not its layout or words. It is not evidence of the stud structure or measured size."
		case "visible_detail":
			roles += " Reference 3 is an approved illustrative detail view. Use it only as visual guidance for the already visible straight post connection; match actual construction to reference 1. Do not copy its collage, wearer or captions."
		case "demo_layout":
			roles += " Reference 3 is an approved demo for the supplied information only, not material, certificate, or service evidence. Design a new vertical version without copying its staging objects or square layout."
		default:
			roles += " Reference 3 supplies the warm ivory editorial palette and light only; ignore its staging objects, surfaces, square crop, lettering, item scale and arrangement."
		}
	} else if item.ProductMode == "model" {
		roles = "Reference 1 is the only real product evidence. Reference 2 is the designated model; match her actual identity and hairstyle. Reference 3 supplies the original shop graphic mark."
	}
	surface := "Use a restrained warm-ivory editorial environment, natural side window light and soft warm-grey shadows."
	if snapshot.Direction != nil {
		surface += " Follow this screen's specific scene and visual hierarchy: " + snapshot.Direction.description()
	} else if snapshot.CoverSurface == core.CreamCeramicCover {
		surface += " Use a smooth matte cream ceramic surface or a low-profile, normally sized cream ceramic jewelry dish where appropriate. Keep the actual small jewelry and the full-size prop in believable relative scale and natural contact. The dish can extend beyond the frame to keep the jewelry legible. Never use miniature or repeated trays to divide groups. Ceramic is a photographic prop, never packaging or evidence. Do not use torn paper or a brand wall."
	}
	prompt := roles + "\nCreate one finished vertical 1024×1536 product-detail image, 2:3 portrait, with the Chinese typography and photography designed together. " + surface +
		" Use a restrained dark warm-grey headline, clear high-contrast readable specification or color labels, and comfortable spacing. At 360px phone width the title should read at about 24–32px, key specifications about 16px, and all supporting labels at least 13px. Keep generous margins on every side. Use one small upright original graphic mark around 6–8 percent of the image width near a lower corner. Match the exact design, orientation and colors of the supplied mark without its backdrop, extra flourishes or a separate brand name. Render exactly the following text, no extra characters, no quotes, no fake marks: " +
		core.JS(mainGroupLabels(item)) + ".\n" + item.TemplateSnapshot.Prompt
	if snapshot.Demo {
		prompt += "\nKeep each 示例 qualifier and the complete demo notice fully visible. If a certificate placeholder label is supplied, use an unfilled simple card without a seal, issuer, signature, QR code or report number. Never engrave a mark or purity stamp on the stud or add other unprovided claims."
	}
	return prompt
}

func (a *Module) nativeDetailStyle(ctx context.Context, u core.User, product core.Product, item Item) (image.Image, error) {
	snapshot := item.TemplateSnapshot.NativeDetail
	style := snapshot.StyleReference
	if style == nil {
		return nil, nil
	}
	if style.Role == "wear_identity" {
		if !u.Has(core.ModelView) || !u.Has(core.AssetProcess) || !a.VisibleModel(ctx, u, item.ModelID, true) {
			return nil, problem(403, "没有模特或图片处理权限")
		}
		var valid bool
		err := a.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM model_references r JOIN shop_models m ON m.id=r.model_id
			JOIN creative_items i ON i.id=? AND i.model_id=m.id WHERE m.id=? AND (m.shop_id IS NULL OR m.shop_id=?)
			AND m.archived=0 AND r.id=? AND r.deleted_at='' AND i.model_ref_ids=?)`,
			style.ItemID, item.ModelID, product.ShopID, snapshot.ModelRefID, core.JS([]int64{snapshot.ModelRefID})).Scan(&valid)
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, problem(409, "已审核的佩戴参考不再对应冻结模特")
		}
	}
	return a.frozenMainGroupOutput(ctx, product, style.mainGroupOutputRef, style.Slot)
}

func (a *Module) detailGroupPreview(ctx context.Context, product core.Product, demo bool) (core.Object, error) {
	resolved, err := a.EffectivePlan(ctx, product.ID)
	if err != nil || !ivoryStudPlan(product, resolved.Effective) {
		return nil, err
	}
	for _, slot := range ivoryDetailSlots {
		if resolved.Effective.TemplateSet[slot] != "workbench_ivory_detail_"+slot {
			return nil, nil
		}
	}
	templates, sources, err := a.workbenchTemplates(ctx, product)
	if err != nil {
		return nil, err
	}
	templates = slices.DeleteFunc(templates, func(t Template) bool { return !nativeDetailTemplate(t) })
	options := &DetailGroupParams{}
	if demo {
		options.Demo = &MainGroupDemo{Needle: "S925银针", Service: "过敏包退", Certificate: true}
	}
	params := Params{DetailGroup: options}
	items := planItems(0, product.ListingID, 0, templates, params, product)
	if err = a.prepareNativeDetails(ctx, product, resolved.Effective, items, params); err != nil {
		return nil, err
	}
	sortItems(items)
	rows := make([]recommendationItem, 0, len(items))
	for _, item := range items {
		t, available := item.TemplateSnapshot, item.Error == ""
		count := 0
		if available {
			count = 1
		}
		rows = append(rows, recommendationItem{
			Group: "detail", TotalCount: 1, Count: count, Variants: []recommendationVariant{},
			TemplateKey: t.Key, TemplateSource: sources[t.Key], Slot: item.Slot, Name: t.Name, Purpose: t.Purpose,
			ProductMode: item.ProductMode, Available: available, Recommended: available, Missing: item.Error,
			SourceAssetIDs: item.SourceAssetIDs, Texts: item.Texts, Demo: t.NativeDetail.Demo,
		})
	}
	out := core.Object{"style": resolved.Effective.MainVisual.Style, "items": rows}
	if options.Demo != nil {
		out["demo"] = options.Demo
	}
	return out, nil
}
