package creative

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"xstudio/internal/core"
	"xstudio/internal/imaging"
	"xstudio/internal/media"
	"xstudio/internal/modules/assets"
	"xstudio/internal/modules/scenes"
)

const brandPlanVersion = 2

var brandCompositionFamilies = []string{
	"centered_overview", "diagonal_overview", "offset_overview", "upright_overview",
	"single_macro", "dual_detail_views", "overview_with_inset", "construction_closeup",
	"ordered_choices", "information_first", "in_use", "product_in_environment",
	"human_full_view", "human_half_view", "wearing_closeup", "text_only", "text_story", "text_grid",
}

type BrandPlanContext struct {
	Version int         `json:"version"`
	Brand   *HeroBrand  `json:"brand,omitempty"`
	Style   *BrandStyle `json:"style,omitempty"`
	Facts   string      `json:"facts,omitempty"`
	Brief   string      `json:"brief,omitempty"`
}

type BrandDirection struct {
	Purpose           string `json:"purpose"`
	Composition       string `json:"composition"`
	Scene             string `json:"scene"`
	Surface           string `json:"surface"`
	Prop              string `json:"prop,omitempty"`
	CompositionFamily string `json:"composition_family,omitempty"`
}

type RecommendationImage struct {
	Seq              int                 `json:"seq"`
	Available        bool                `json:"available"`
	Editable         bool                `json:"editable"`
	Missing          string              `json:"missing,omitempty"`
	Direction        *BrandDirection     `json:"direction,omitempty"`
	Texts            []ExpectedText      `json:"texts,omitempty"`
	SourceAssetIDs   []int64             `json:"source_asset_ids"`
	References       []HeroReference     `json:"references,omitempty"`
	CopyBlocks       []CopyBlockSnapshot `json:"copy_blocks,omitempty"`
	ProductMode      string              `json:"product_mode,omitempty"`
	GenSize          string              `json:"gen_size,omitempty"`
	Export           []ExportSize        `json:"export,omitempty"`
	ModelID          int64               `json:"model_id,omitempty"`
	ModelRefID       int64               `json:"model_ref_id,omitempty"`
	ModelDescription string              `json:"model_description,omitempty"`
	WearType         string              `json:"wear_type,omitempty"`
	SKU              *SKUReference       `json:"sku_reference,omitempty"`
	Protected        string              `json:"protected,omitempty"`
	Packaging        *PackagingReference `json:"packaging_reference,omitempty"`
	LockedScene      *scenes.Snapshot    `json:"locked_scene,omitempty"`
	Layout           *DetailLayout       `json:"protected_layout,omitempty"`
}

type BrandImageSnapshot struct {
	BrandPlanContext
	RecommendationID int64               `json:"recommendation_id"`
	Direction        BrandDirection      `json:"direction"`
	References       []HeroReference     `json:"references,omitempty"`
	CopyBlocks       []CopyBlockSnapshot `json:"copy_blocks,omitempty"`
	ModelRefID       int64               `json:"model_ref_id,omitempty"`
	ModelDescription string              `json:"model_description,omitempty"`
	Evidence         bool                `json:"evidence,omitempty"`
	Protected        string              `json:"protected,omitempty"`
}

type brandPlanChoice struct {
	Key       string         `json:"template_key"`
	Seq       int            `json:"seq"`
	Direction BrandDirection `json:"direction"`
	AssetIDs  []int64        `json:"source_asset_ids"`
	FactKeys  []string       `json:"fact_keys"`
}

type brandFrameKey struct {
	Key string
	Seq int
}

type brandSourceAssetCount struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

func brandSourceCount(mode string) brandSourceAssetCount {
	switch mode {
	case "none":
		return brandSourceAssetCount{}
	case "model":
		return brandSourceAssetCount{Min: 1, Max: 1}
	default:
		return brandSourceAssetCount{Min: 1, Max: 2}
	}
}

func normalizeBrandDirection(value *BrandDirection) error {
	fields := []struct {
		text *string
		max  int
	}{
		{&value.Purpose, 80}, {&value.Composition, 160}, {&value.Scene, 120}, {&value.Surface, 100}, {&value.Prop, 80},
	}
	for _, field := range fields {
		*field.text = strings.TrimSpace(*field.text)
		if utf8.RuneCountInString(*field.text) > field.max || strings.IndexFunc(*field.text, unicode.IsControl) >= 0 ||
			(*field.text == "" && field.text != &value.Prop) {
			return problem(400, "画面用途、构图、场景和表面须填写，衬物可留空，请核对文字长度")
		}
	}
	if slices.Contains([]string{"无", "无道具", "无衬物", "-", "none"}, strings.ToLower(value.Prop)) {
		value.Prop = ""
	}
	return nil
}

func checkBrandDirections(items []recommendationItem) error {
	compositions := map[string]bool{}
	for _, item := range items {
		for _, frame := range item.Images {
			if !frame.Available || !frame.Editable || frame.Direction == nil {
				continue
			}
			d := frame.Direction
			composition := strings.Join(strings.Fields(strings.ToLower(d.Composition)), "")
			if compositions[composition] {
				return problem(400, "主图与详情包含相同的主构图，请调整画面要求")
			}
			compositions[composition] = true
		}
	}
	return nil
}

func brandSlotPurpose(item Item) string {
	if item.TemplateKey == packagingTemplate {
		return "展示已确认的包装道具"
	}
	if item.ProductMode == "photo" || item.ProductMode == "pixel_lock" {
		switch item.Slot {
		case "main4", "d5":
			return "展示已有规格实拍"
		case "d2":
			return "展示已有商品证据实拍"
		case "d7":
			return "展示已有包装实拍"
		default:
			return "展示已有商品细节实拍"
		}
	}
	if item.ProductMode == "model" {
		return "展示实际佩戴或穿着位置与比例"
	}
	switch item.Slot {
	case "main1":
		return "清楚展示商品全貌"
	case "main2", "d4", "d6":
		return "展示适合本款的使用情境或选择"
	case "main3", "d3":
		return "展示可辨的结构与表面细节"
	case "main4", "main5", "d5":
		return "展示已确认的商品规格"
	case "d1":
		return "以不同于首图的景别介绍商品"
	case "d2":
		return "展示当前资料支持的商品特点"
	case "d7":
		return "展示已确认的包装"
	case "d8":
		return "展示已填写的商品说明、保养或服务"
	case "d9":
		return "展示已填写的店铺介绍"
	default:
		return "展示本款商品"
	}
}

func brandInfoBody(key string) bool {
	key, isCopy := strings.CutPrefix(key, "copy.")
	return isCopy && key != "title" && !strings.HasSuffix(key, "_title")
}

func hasBrandInfoBody(options map[string]ExpectedText) bool {
	for key := range options {
		if brandInfoBody(key) {
			return true
		}
	}
	return false
}

func brandBodyOption(body string) string {
	const limit = 160
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if strings.IndexFunc(body, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) >= 0 {
		return ""
	}
	if utf8.RuneCountInString(body) > limit {
		return ""
	}
	return body
}

func brandInfoSource(item Item, text ExpectedText) bool {
	if !brandInfoBody("copy."+text.Key) || (item.TemplateKey == "workbench_information" && text.Key == "description") {
		return false
	}
	return !slices.ContainsFunc(item.TemplateSnapshot.Texts, func(spec TextSpec) bool {
		return spec.Key == text.Key && strings.HasPrefix(spec.From, "literal:")
	})
}

func brandFactOptions(product core.Product, item Item) map[string]ExpectedText {
	out := map[string]ExpectedText{}
	if item.Slot == "main1" || item.ProductMode == "photo" || item.ProductMode == "pixel_lock" {
		return out
	}
	add := func(key, text string) {
		text = strings.TrimSpace(text)
		if text != "" && utf8.RuneCountInString(text) <= 80 && !strings.ContainsAny(text, "\r\n") {
			out[key] = ExpectedText{Key: key, Text: text, Critical: critical(text)}
		}
	}
	if item.ProductMode != "none" {
		add("title", product.Name)
	}
	switch {
	case item.ProductMode == "model":
		add("section_title", "佩戴与使用示意")
	case item.Slot == "main3" || item.Slot == "d3":
		add("section_title", "商品细节")
	case item.Slot == "main5" || item.Slot == "d5":
		add("section_title", "规格参数")
	case item.Slot == "d6":
		add("section_title", "商品展示")
	}
	if item.ProductMode != "none" && product.Category != nil {
		for _, attr := range product.Category.Attrs {
			value := strings.TrimSpace(factValue(product.Info[attr.Key]))
			if value != "" && attr.Key != "image_brief" && !strings.HasPrefix(attr.Key, "auto_") {
				add("info."+attr.Key, attr.Label+"："+factUnit(value, attr.Unit))
			}
		}
	}
	for _, text := range item.Texts {
		// image_brief describes the photography and is never printed as a claim.
		if item.TemplateKey == "workbench_information" && text.Key == "description" {
			continue
		}
		key := "copy." + text.Key
		if item.ProductMode == "none" && brandInfoBody(key) {
			if brandInfoSource(item, text) {
				if body := brandBodyOption(text.Text); body != "" {
					out[key] = ExpectedText{Key: key, Text: body, Critical: critical(body)}
				}
			}
			continue
		}
		add(key, text.Text)
	}
	return out
}

func (a *Module) prepareBrandTexts(ctx context.Context, product core.Product, items []Item, params Params) error {
	plan, err := a.EffectivePlan(ctx, product.ID)
	if err != nil {
		return err
	}
	for i := range items {
		item := &items[i]
		if item.TemplateSnapshot.Kind != "detail" {
			continue
		}
		if item.TemplateKey == packagingTemplate || (item.SceneSnapshot.Plate != nil && scenePlateSkipReason(*item, params) == "") {
			if err = a.prepareDetailLayouts(ctx, product, items[i:i+1], params); err != nil {
				var status *statusError
				if !errors.As(err, &status) || status.status != 409 {
					return err
				}
				item.Error = status.Error()
			}
			continue
		}
		// Preserve the source text here; the old decorative length limit must not
		// trim conditions from confirmed care or service copy before planning.
		item.TemplateSnapshot.DetailLayout = &DetailLayout{}
		if _, err = a.prepareItemTexts(item, product, params); err != nil {
			return err
		}
		if err = a.applyCopyBlocks(ctx, product, item, plan.Effective.CopyBlocks, true); err != nil {
			var status *statusError
			if !errors.As(err, &status) || status.status != 409 {
				return err
			}
			item.Error = status.Error()
		}
	}
	return nil
}

func (a *Module) recommendBrandImages(ctx context.Context, product core.Product, brand BrandPlanContext, scene scenes.Snapshot, settings ShopSettings, items []recommendationItem, planned map[string][]Item) error {
	photos, err := a.Photos(product.ID)
	if err != nil {
		return err
	}
	photos = slices.DeleteFunc(photos, func(p core.Photo) bool {
		return p.Stale || p.Media == "video" || p.Kind == "output" || media.AIMade(p) || p.EnhanceCheck["pending"] == true
	})
	if len(media.ReferenceIDs(product)) > 8 {
		return problem(409, "一次品牌内容方案最多使用 8 张指定商品原图")
	}
	originals := media.References(product, photos, 8, false)
	allByID := map[int64]core.Photo{}
	for _, photo := range photos {
		allByID[photo.ID] = photo
	}
	photoFacts, visualInputs := []core.Object{}, []image.Image{}
	allowed := map[int64]bool{}
	for _, photo := range originals {
		im, err := a.sourceImage(photo)
		if err != nil {
			return problem(409, "商品原图无法读取，请重新上传")
		}
		allowed[photo.ID] = true
		visualInputs = append(visualInputs, imaging.Resize(im, 1200))
		photoFacts = append(photoFacts, core.Object{"asset_id": photo.ID, "reference_number": len(visualInputs), "code": photo.Code})
	}
	if len(visualInputs) == 0 {
		return problem(409, "请先添加商品原图")
	}
	type sourceKey struct {
		id       int64
		evidence bool
	}
	hashes := map[sourceKey]HeroReference{}
	freeze := func(ids []int64, evidence bool) ([]HeroReference, error) {
		out := make([]HeroReference, 0, len(ids))
		for _, id := range ids {
			key := sourceKey{id, evidence}
			ref, ok := hashes[key]
			if !ok {
				photo, ok := allByID[id]
				if !ok {
					return nil, problem(409, "方案引用的商品原图已不可用")
				}
				if evidence {
					photo = evidenceOriginal(photo)
				}
				im, err := a.sourceImage(photo)
				if err != nil {
					return nil, problem(409, "方案引用的商品原图无法读取")
				}
				data, err := pngBytes(im)
				if err != nil {
					return nil, err
				}
				ref = HeroReference{AssetID: id, SHA256: heroBrandSHA(data)}
				hashes[key] = ref
			}
			out = append(out, ref)
		}
		return out, nil
	}
	type location struct{ Row, Index int }
	positions := map[brandFrameKey]location{}
	facts := map[brandFrameKey]map[string]ExpectedText{}
	candidates := []core.Object{}
	for index := range items {
		row := &items[index]
		row.Recommended, row.Reason = false, ""
		for _, item := range planned[row.TemplateKey] {
			mode := item.ProductMode
			purpose := brandSlotPurpose(item)
			row.Purpose = purpose
			frame := RecommendationImage{Seq: item.Seq, Available: item.Error == "", Missing: item.Error, SourceAssetIDs: []int64{},
				ProductMode: mode, ModelID: item.ModelID, WearType: item.WearType, SKU: item.TemplateSnapshot.SKUReference,
				GenSize: item.TemplateSnapshot.GenSize, Export: exportSizes(item, settings)}
			if item.TemplateSnapshot.Kind == "detail" {
				frame.GenSize = "1024x1536"
				for j := range frame.Export {
					frame.Export[j].H = 0
				}
			}
			if layout := item.TemplateSnapshot.DetailLayout; layout != nil {
				frame.CopyBlocks = layout.CopyBlocks
			}
			if mode == "model" && frame.Available {
				wear := item.TemplateSnapshot.Wear
				body, _ := resolveBodyPart(wear, item.WearType)
				frame.ModelRefID, frame.ModelDescription, err = assets.WornReferenceProfile(ctx, a.Core, item.ModelID, product.ShopID, body, wearShot(item).Framing)
				if err == sql.ErrNoRows {
					frame.Available, frame.Missing = false, "已选模特缺少当前店铺可用的身份参考"
				} else if err != nil {
					return err
				}
			}
			if frame.Available {
				switch {
				case item.TemplateKey == packagingTemplate:
					frame.Protected, frame.Packaging, frame.Layout = "packaging", item.TemplateSnapshot.PackagingReference, item.TemplateSnapshot.DetailLayout
					frame.Texts, frame.SourceAssetIDs = slices.Clone(item.Texts), slices.Clone(item.SourceAssetIDs)
					frame.Direction = &BrandDirection{Purpose: packagingLabel, Composition: "保留已确认的包装构图与商品位置", Scene: "使用锁定包装道具", Surface: "沿用包装专用布景", Prop: "已锁定包装道具"}
				case item.SceneSnapshot.Plate != nil && scenePlateSkipReason(item, Params{}) == "":
					if len(item.SourceAssetIDs) > 2 && len(media.ReferenceIDs(product)) > 2 {
						frame.Available, frame.Missing = false, "锁定定场图最多可使用两张指定商品原图"
						break
					}
					frame.Protected, frame.LockedScene, frame.Layout = "scene", &item.SceneSnapshot, item.TemplateSnapshot.DetailLayout
					frame.GenSize = item.TemplateSnapshot.GenSize
					frame.Texts, frame.SourceAssetIDs = slices.Clone(item.Texts), slices.Clone(item.SourceAssetIDs[:min(2, len(item.SourceAssetIDs))])
					frame.Direction = &BrandDirection{Purpose: purpose, Composition: "保留定场图与锁定商品框", Scene: "使用已锁定定场图", Surface: "沿用定场图原有表面"}
				case item.Slot == "sku":
					if frame.SKU == nil || frame.SKU.AssetID == 0 {
						frame.Available, frame.Missing = false, "未绑定该规格的可用原图"
						break
					}
					frame.SourceAssetIDs = []int64{frame.SKU.AssetID}
					frame.Texts = slices.Clone(item.Texts)
					frame.Direction = &BrandDirection{Purpose: "展示已确认规格", Composition: "正面清晰展示该规格，保持同组统一比例", Scene: "中性柔光环境", Surface: "干净哑光背景"}
				case mode == "photo" || mode == "pixel_lock":
					if len(item.SourceAssetIDs) == 0 {
						frame.Available, frame.Missing = false, "缺少对应实拍"
						break
					}
					frame.ProductMode = "photo"
					for j := range frame.Export {
						frame.Export[j].H = 0
					}
					frame.SourceAssetIDs = slices.Clone(item.SourceAssetIDs[:1])
					frame.Direction = &BrandDirection{Purpose: purpose, Composition: "保留实拍全幅", Scene: "沿用原始实拍场景", Surface: "沿用原始实拍背景"}
				default:
					key := brandFrameKey{row.TemplateKey, item.Seq}
					facts[key] = brandFactOptions(product, item)
					if mode == "none" && !hasBrandInfoBody(facts[key]) {
						frame.Available, frame.Missing = false, "缺少已确认正文，可补充文案后重新推荐"
						if slices.ContainsFunc(item.Texts, func(text ExpectedText) bool {
							return strings.TrimSpace(text.Text) != "" && brandInfoSource(item, text)
						}) {
							frame.Missing = "正文过长或格式无法上图，可精简文案后重新推荐"
						}
						break
					}
					frame.Editable = true
					positions[key] = location{index, len(row.Images)}
					candidates = append(candidates, core.Object{"template_key": row.TemplateKey, "seq": item.Seq, "group": row.Group,
						"slot": row.Slot, "purpose": purpose, "mode": mode, "fact_options": facts[key],
						"source_asset_count": brandSourceCount(mode),
						"generation_size":    frame.GenSize, "export_sizes": frame.Export, "model_description": frame.ModelDescription})
				}
			}
			if frame.Available && !frame.Editable {
				frame.References, err = freeze(frame.SourceAssetIDs, frame.ProductMode == "photo")
				if err != nil {
					return err
				}
			}
			row.Images = append(row.Images, frame)
		}
	}
	if len(candidates) == 0 {
		return problem(409, "当前素材没有可规划的主图或详情，请核对原图和模板")
	}
	prompt, err := a.Prompt("生图-品牌方案.md")
	if err != nil {
		return err
	}
	input := core.Object{"name": product.Name, "category": product.Category, "confirmed_facts": brand.Facts, "image_brief": brand.Brief,
		"brand_style": brand.Style, "has_original_mark": brand.Brand != nil, "actual_originals": photoFacts, "composition_families": brandCompositionFamilies,
		"confirmed_colors": skuInputs(product), "selected_scene": core.Object{
			"name": scene.Name, "still": scene.Still, "wear": scene.Wear, "light": scene.Light, "props": scene.Props,
		}, "candidates": candidates}
	var answer struct {
		Images []brandPlanChoice `json:"images"`
	}
	if !core.HasExplicitTextProvider(ctx) {
		ctx = core.WithTextProvider(ctx, a.WorkbenchTextProvider())
	}
	if err = a.VisionJSON(ctx, prompt, input, visualInputs, &answer); err != nil {
		return err
	}
	seen := map[brandFrameKey]bool{}
	for _, choice := range answer.Images {
		key := brandFrameKey{choice.Key, choice.Seq}
		at, ok := positions[key]
		if !ok || seen[key] {
			return fmt.Errorf("品牌方案包含不可用或重复的图位")
		}
		seen[key] = true
		if err = normalizeBrandDirection(&choice.Direction); err != nil {
			return err
		}
		if !slices.Contains(brandCompositionFamilies, choice.Direction.CompositionFamily) {
			return fmt.Errorf("品牌方案使用了未知主构图类型")
		}
		frame := &items[at.Row].Images[at.Index]
		count := brandSourceCount(frame.ProductMode)
		if got := len(choice.AssetIDs); got < count.Min || got > count.Max {
			required := fmt.Sprint(count.Min)
			if count.Min != count.Max {
				required = fmt.Sprintf("%d–%d", count.Min, count.Max)
			}
			return fmt.Errorf("品牌方案图位 %s（第 %d 张，%s）的原图数量不正确：返回 %d 张，要求 %s 张", choice.Key, choice.Seq, frame.ProductMode, got, required)
		}
		used := map[int64]bool{}
		for _, id := range choice.AssetIDs {
			if !allowed[id] || used[id] {
				return fmt.Errorf("品牌方案引用了未提供或重复的商品原图")
			}
			used[id] = true
		}
		if len(choice.FactKeys) > 4 || (items[at.Row].Slot == "main1" && len(choice.FactKeys) != 0) {
			return fmt.Errorf("品牌方案图位的文字项过多或首图含文案")
		}
		usedFacts := map[string]bool{}
		for _, keyName := range choice.FactKeys {
			text, ok := facts[key][keyName]
			if !ok || usedFacts[keyName] {
				return fmt.Errorf("品牌方案引用了未确认或重复的文字")
			}
			usedFacts[keyName] = true
			frame.Texts = append(frame.Texts, text)
		}
		if frame.ProductMode == "none" && !slices.ContainsFunc(frame.Texts, func(text ExpectedText) bool { return brandInfoBody(text.Key) }) {
			frame.Available, frame.Editable, frame.Missing = false, false, "本次方案未采用已确认正文"
			frame.Texts = nil
			continue
		}
		frame.Direction = &choice.Direction
		frame.SourceAssetIDs = append([]int64{}, choice.AssetIDs...)
		frame.References, err = freeze(choice.AssetIDs, false)
		if err != nil {
			return err
		}
	}
	groupCount := map[string]int{}
	groupPossible := map[string]int{}
	for index := range items {
		row := &items[index]
		row.Count, row.Available, row.Missing, row.SourceAssetIDs = 0, false, "", []int64{}
		for j := range row.Images {
			frame := &row.Images[j]
			if frame.Available {
				groupPossible[row.Group]++
			}
			if frame.Available && frame.Direction == nil {
				frame.Available, frame.Missing = false, "本次方案未安排这个画面"
			}
			if !frame.Available {
				if row.Missing == "" {
					row.Missing = frame.Missing
				}
				continue
			}
			row.Count++
			groupCount[row.Group]++
			row.SourceAssetIDs = append(row.SourceAssetIDs, frame.SourceAssetIDs...)
			if row.Reason == "" {
				row.Reason = frame.Direction.Purpose
			}
		}
		row.Available = row.Count > 0
		row.Recommended = row.Available
		if row.Slot == "main1" && !row.Available {
			return fmt.Errorf("品牌方案缺少可用的商品首图")
		}
	}
	if groupCount["main"] != groupPossible["main"] {
		return fmt.Errorf("品牌方案未规划当前可用的完整主图组")
	}
	if groupCount["detail"] < min(2, groupPossible["detail"]) {
		return fmt.Errorf("品牌方案未覆盖当前素材可生成的多张详情")
	}
	return checkBrandDirections(items)
}

func (a *Module) applyBrandRecommendation(ctx context.Context, product core.Product, rec *recommendationRecord, items []Item, params Params) ([]Missing, error) {
	frames := map[brandFrameKey]RecommendationImage{}
	for _, row := range rec.Items {
		for _, frame := range row.Images {
			frames[brandFrameKey{row.TemplateKey, frame.Seq}] = frame
		}
	}
	order := map[string]int{}
	for _, key := range params.SelectedTemplates {
		order[key] = (len(order) + 1) * 10
	}
	preparePhotography(product, items)
	for i := range items {
		item := &items[i]
		t := &item.TemplateSnapshot
		frame, ok := frames[brandFrameKey{item.TemplateKey, item.Seq}]
		if !ok {
			return nil, problem(409, "内容方案图位已变化，请重新推荐")
		}
		if !frame.Available || frame.Direction == nil {
			item.Error = frame.Missing
			if item.Error == "" {
				item.Error = "此画面缺少可用资料"
			}
			continue
		}
		t.BrandPlan = &BrandImageSnapshot{BrandPlanContext: *rec.BrandContext, RecommendationID: rec.ID, Direction: *frame.Direction,
			References: slices.Clone(frame.References), CopyBlocks: frame.CopyBlocks, ModelRefID: frame.ModelRefID, ModelDescription: frame.ModelDescription,
			Evidence: frame.ProductMode == "photo", Protected: frame.Protected}
		t.ProductMode, item.ProductMode = frame.ProductMode, frame.ProductMode
		t.DisplayOrder, t.StyleRefs, t.DetailLayout = order[item.TemplateKey], nil, nil
		t.SKUReference = frame.SKU
		if frame.Protected == "" {
			t.Purpose = frame.Direction.Purpose
		}
		t.Photography = &Photography{Version: brandPlanVersion, Shot: frame.Direction.Composition, Placement: placement(product)}
		item.Texts, item.SourceAssetIDs = frame.Texts, frame.SourceAssetIDs
		item.ModelID, item.WearType = frame.ModelID, frame.WearType
		t.GenSize, t.Export = frame.GenSize, slices.Clone(frame.Export)
		if frame.Protected != "" {
			t.PackagingReference, t.DetailLayout = frame.Packaging, frame.Layout
			if frame.LockedScene != nil {
				item.SceneSnapshot = *frame.LockedScene
			}
		}
	}
	return a.preflight(ctx, product, items, params)
}

func brandImagePrompt(item Item) string {
	t := item.TemplateSnapshot
	b := t.BrandPlan
	if b.Evidence {
		return "真实证据实拍，保留全幅与原有信息"
	}
	roles := "Treat the product originals as the only visual evidence for its color, construction, quantity and visible details."
	if item.ProductMode == "model" {
		roles += " The designated person reference supplies identity only; preserve natural proportions and the item's visible wearing position."
		if b.ModelDescription != "" {
			roles += " " + brandModelIdentityPrompt(b.ModelDescription)
		}
	}
	if b.Brand != nil {
		roles += " The final input is the shop's original graphic mark. Use only its authentic graphic symbol, small and subordinate, without its background or invented typography."
	} else {
		roles += " No shop mark was supplied. Do not invent a brand, logo or watermark."
	}
	layout := "This is one main listing image. Keep the essential subject, shop mark and any authorized text within the safe center shared by all the frozen export crops. The product must remain readable at 180px thumbnail width; keep authorized labels readable at 360px."
	if t.Kind == "detail" {
		layout = "This is one complete vertical detail image. Use the whole portrait, keep the content clear of the edges and make the authorized short labels comfortably readable at 360px phone width. The portrait will be exported proportionally without square cropping."
	}
	labels := make([]string, 0, len(item.Texts))
	for _, text := range item.Texts {
		labels = append(labels, text.Text)
	}
	prompt := roles + "\n" + layout + "\nCreate one finished native image, including only the typography explicitly allowed below. Use this frozen canvas size " + t.GenSize +
		" and these frozen export options " + core.JS(t.Export) + ".\nUse the following confirmed inputs. The shot direction controls visual staging only and cannot add a product claim, feature, measured evidence or wording. " +
		core.JS(core.Object{"direction": b.Direction, "brand_style": b.Style, "product_mode": item.ProductMode, "confirmed_facts": b.Facts,
			"product_brief": b.Brief, "exact_on_image_text": labels, "wear_position": itemPlacement(item, core.Product{})}) +
		"\nKeep the shop's shared palette and lighting, while following this image's distinct composition, surface and supporting prop. If prop is empty, avoid adding a prominent prop. Render only the exact text list, preserving its numbers and units; use no other words, claims, brands, measurements, seals or certificates. Do not invent unseen hardware, packaging or functionalities."
	if item.Slot == "main1" {
		prompt += " This cover has no promotional or specification text."
	}
	if sku := t.SKUReference; sku != nil {
		prompt += " Show only the confirmed SKU variant " + core.JS(sku.Name) + " from its bound original. Keep other visible variants as reference context only."
	}
	return prompt
}

func brandModelIdentityPrompt(description string) string {
	return "Follow the designated person's reference and this confirmed model profile for their adult identity, visible facial features, body proportions and characteristic expression: " + core.JS(description) +
		". Brand styling controls lighting, palette and wardrobe coordination. Keep the person's own visible face shape, build and expression within the confirmed shot, with no change to the crop to reveal more of the face."
}

func (a *Module) contentPlanPatch(w http.ResponseWriter, r *http.Request) {
	ctx, lid, uid := r.Context(), core.ID(r, "id"), core.CurrentUser(r).ID
	if !a.listingScope(w, r, lid) {
		return
	}
	var in struct {
		RecommendationID int64 `json:"recommendation_id"`
		Items            []struct {
			Key       string         `json:"template_key"`
			Seq       int            `json:"seq"`
			Direction BrandDirection `json:"direction"`
		} `json:"items"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	if in.RecommendationID <= 0 || len(in.Items) == 0 || len(in.Items) > 40 {
		core.Fail(w, 400, "请选择要调整的画面")
		return
	}
	if err := a.validateRecommendation(ctx, lid, in.RecommendationID, nil); err != nil {
		fail(w, err)
		return
	}
	rec, err := a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE listing_id=? AND id=?", lid, in.RecommendationID)
	if err != nil {
		fail(w, err)
		return
	}
	if rec == nil || rec.BrandContext == nil {
		core.Fail(w, 409, "请先生成品牌内容方案")
		return
	}
	seen := map[brandFrameKey]bool{}
	for _, edit := range in.Items {
		key := brandFrameKey{edit.Key, edit.Seq}
		var frame *RecommendationImage
		for i := range rec.Items {
			row := &rec.Items[i]
			if row.TemplateKey != key.Key {
				continue
			}
			for j := range row.Images {
				if row.Images[j].Seq == key.Seq {
					frame = &row.Images[j]
					break
				}
			}
		}
		if frame == nil || !frame.Available || !frame.Editable || frame.Direction == nil || seen[key] {
			core.Fail(w, 400, "所选画面不可调整或已重复")
			return
		}
		seen[key] = true
		edit.Direction.Purpose = frame.Direction.Purpose
		if strings.TrimSpace(edit.Direction.Composition) == frame.Direction.Composition {
			edit.Direction.CompositionFamily = frame.Direction.CompositionFamily
		} else {
			edit.Direction.CompositionFamily = ""
		}
		if err = normalizeBrandDirection(&edit.Direction); err != nil {
			fail(w, err)
			return
		}
		frame.Direction = &edit.Direction
	}
	if err = checkBrandDirections(rec.Items); err != nil {
		fail(w, err)
		return
	}
	_, _, revision, err := a.recommendationSnapshot(ctx, lid)
	if err != nil {
		fail(w, err)
		return
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, uid, lid, core.CreativeRun); err != nil {
		fail(w, err)
		return
	}
	var currentID int64
	var currentRevision string
	if err = tx.QueryRowContext(ctx, "SELECT id,revision FROM creative_recommendations WHERE listing_id=? ORDER BY id DESC LIMIT 1", lid).Scan(&currentID, &currentRevision); err != nil {
		fail(w, err)
		return
	}
	if currentID != rec.ID || currentRevision != revision {
		core.Fail(w, 409, "内容方案或商品资料已更新，请重新载入")
		return
	}
	now := core.Now()
	result, err := tx.ExecContext(ctx, `INSERT INTO creative_recommendations(listing_id,revision,status,items,brand_context,created_at,updated_at)
		VALUES(?,?,'done',?,?,?,?)`, lid, revision, core.JS(rec.Items), core.JS(rec.BrandContext), now, now)
	if err == nil {
		id, _ := result.LastInsertId()
		err = auditTx(ctx, tx, uid, "creative.recommend.edit", "listing", lid, core.Object{"recommendation_id": id, "previous_id": rec.ID})
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.contentPlanGet(w, r)
}
