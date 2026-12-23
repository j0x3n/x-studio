package creative

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"xstudio/internal/core"
	"xstudio/internal/media"
	"xstudio/internal/modules/assets"
	"xstudio/internal/modules/scenes"
)

type MainGroupParams struct {
	Demo           *MainGroupDemo `json:"demo,omitempty"`
	ReuseFromSetID int64          `json:"reuse_from_set_id,omitempty"`
}

type MainGroupDemo struct {
	Needle      string `json:"needle"`
	Service     string `json:"service"`
	Certificate bool   `json:"certificate"`
}

type MainVisualSnapshot struct {
	Version      int                 `json:"version"`
	Style        string              `json:"style"`
	CoverSurface string              `json:"cover_surface,omitempty"`
	Direction    *EditorialDirection `json:"direction,omitempty"`
	Demo         bool                `json:"demo,omitempty"`
	ReuseItemID  int64               `json:"reuse_item_id,omitempty"`
	ReuseAssetID int64               `json:"reuse_asset_id,omitempty"`
	ReuseSHA256  string              `json:"reuse_sha256,omitempty"`
	Brand        *HeroBrand          `json:"brand,omitempty"`
	References   []HeroReference     `json:"references,omitempty"`
	ModelRefID   int64               `json:"model_ref_id,omitempty"`
	WearTileBase *mainGroupOutputRef `json:"wear_tile_base,omitempty"`
}

var ivoryMainSlots = []string{"main1", "main2", "main3", "main4", "main5"}

func validateMainGroupDemo(demo *MainGroupDemo) error {
	if demo == nil {
		return nil
	}
	for _, label := range []string{demo.Needle, demo.Service} {
		if label != strings.TrimSpace(label) || strings.ContainsAny(label, "\r\n\t") || utf8.RuneCountInString(label) > 20 {
			return problem(400, "演示标签须为 20 字以内的单行文字")
		}
	}
	if demo.Needle == "" && demo.Service == "" && !demo.Certificate {
		return problem(400, "请指定要展示的演示信息")
	}
	return nil
}

func mainGroupBeadSize(product core.Product) string {
	from, to, ok := beadDiameter(product)
	if !ok {
		return ""
	}
	if from == to {
		return fmt.Sprintf("%gmm", from)
	}
	return fmt.Sprintf("%g–%gmm", from, to)
}

func mainGroupColorOrder(product core.Product, visual *core.MainVisualPlan) ([]string, error) {
	colors := heroColors(product)
	if len(visual.ColorOrder) == 0 {
		return colors, nil
	}
	expected := slices.Clone(colors)
	configured := slices.Clone(visual.ColorOrder)
	slices.Sort(expected)
	slices.Sort(configured)
	if !slices.Equal(expected, configured) {
		return nil, problem(409, "出图方案的颜色顺序与商品资料不一致，请更新方案")
	}
	return visual.ColorOrder, nil
}

func mainGroupColorPhoto(product core.Product, colors []string, refs []core.Photo) int64 {
	inputs := explicitSKUInputs(product)
	for _, photo := range refs {
		if len(colors) < 2 {
			break
		}
		match := true
		for _, color := range colors {
			if !slices.ContainsFunc(inputs, func(input skuInput) bool {
				return input.Name == color && input.AssetID == photo.ID
			}) {
				match = false
				break
			}
		}
		if match {
			return photo.ID
		}
	}
	return 0
}

func (a *Module) mainGroupOutputBytes(ctx context.Context, productID, assetID int64, history bool) ([]byte, error) {
	var file string
	err := a.DB.QueryRowContext(ctx, `SELECT file FROM assets WHERE id=? AND product_id=? AND kind='output'
		AND (stale=0 OR ?) AND archived=0`, assetID, productID, history).Scan(&file)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, problem(409, "所选首图成品已不可用")
	}
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(a.Dir(productID))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(file)
	if err != nil {
		return nil, problem(409, "所选首图成品文件无法读取")
	}
	return data, nil
}

func (a *Module) mainGroupHero(ctx context.Context, product core.Product, visual *core.MainVisualPlan) (Item, []byte, error) {
	old, err := a.item(ctx, visual.HeroItemID)
	if err != nil {
		return Item{}, nil, err
	}
	if old.ListingID != product.ListingID || old.Slot != "main1" || old.Superseded || old.Human == "discard" ||
		old.OutputAssetID == 0 || !nativeBrandHero(old) || old.TemplateSnapshot.HeroDesign.Concept != visual.Style {
		return Item{}, nil, problem(409, "所选首图成品不适用于当前店铺版本或主图风格")
	}
	data, err := a.mainGroupOutputBytes(ctx, product.ID, old.OutputAssetID, false)
	return old, data, err
}

func (a *Module) mainGroupFacts(ctx context.Context, product core.Product, plan PlanConfig, demo *MainGroupDemo, snapshots ...*[]CopyBlockSnapshot) ([]ExpectedText, error) {
	texts := []ExpectedText{}
	add := func(key, label string) {
		if label != "" {
			texts = append(texts, ExpectedText{Key: key, Text: label, Critical: true})
		}
	}
	if demo != nil {
		add("title", "材质与保障")
		if demo.Needle != "" {
			add("needle", demo.Needle+"（示例）")
		}
		if demo.Service != "" {
			add("service", demo.Service+"（示例）")
		}
		if demo.Certificate {
			add("certificate", "证书示意·待替换")
		}
		add("demo", "演示样稿·信息待确认")
		return texts, nil
	}
	material := productHeroCopyFacts(product, nil).Category
	if material != "" || factValue(product.Info["metal"]) != "" {
		add("title", "材质细节")
	}
	add("material", material)
	add("needle", factValue(product.Info["metal"]))
	service := strings.TrimSpace(lookup(core.Object{"content": product.Content}, "content.service"))
	if id := plan.CopyBlocks["service"]; id > 0 {
		block, err := a.ResolveCopyBlock(ctx, id, product.ShopID, "service", product.Category.Key)
		if err != nil {
			return nil, problem(409, "已选售后文案不可用，请更新出图方案")
		}
		service = strings.TrimSpace(block.Body)
		for _, snapshot := range snapshots {
			*snapshot = append(*snapshot, CopyBlockSnapshot{
				ID: block.ID, Kind: block.Kind, Name: block.Name, Version: block.Version, Title: block.Title, Body: block.Body,
			})
		}
	}
	if service != "" {
		if len(texts) > 0 {
			texts[0].Text = "材质与保障"
		} else {
			add("title", "售后服务")
		}
		add("service", service)
	}
	return texts, nil
}

func mainGroupItemText(item *Item, slot, size string, colors []string) {
	add := func(key, label string) {
		item.Texts = append(item.Texts, ExpectedText{Key: key, Text: label, Critical: true})
	}
	switch slot {
	case "main2":
		add("title", "上耳效果")
		if size != "" {
			add("size", size)
		}
		add("illustration", "佩戴示意")
	case "main3":
		add("title", heroLabel(len(colors)))
		for i, color := range colors {
			add(fmt.Sprintf("color_%d", i+1), color)
		}
		if size != "" {
			add("size", "珠径"+size)
		}
	case "main5":
		add("title", "佩戴与细节")
		add("pearl", "珠面细节")
		add("post", "耳针结构")
		add("contour", "侧面轮廓")
		add("wear", "佩戴效果")
		add("illustration", "细节与佩戴示意")
	}
}

func (a *Module) prepareMainGroup(ctx context.Context, product core.Product, plan PlanConfig, items []Item, params Params, scene scenes.Snapshot) ([]Missing, error) {
	if !ivoryStudPlan(product, plan) {
		return nil, problem(409, "请为珍珠耳钉保存适用的浅色画册主图方案")
	}
	visual := plan.MainVisual
	revision, err := a.mainGroupRevision(ctx, product, params.MainGroup.ReuseFromSetID)
	if err != nil {
		return nil, err
	}
	if revision != nil && len(items) != len(ivoryMainSlots) {
		return nil, problem(400, "替换主图组时须选择完整五个主图位")
	}
	if revision != nil {
		material := revision["main4"].item
		if material.TemplateSnapshot.MainVisual.Demo != (params.MainGroup.Demo != nil) {
			return nil, problem(400, "沿用的材质图与当前演示模式不一致")
		}
		if params.MainGroup.Demo != nil {
			texts, err := a.mainGroupFacts(ctx, product, plan, params.MainGroup.Demo)
			if err != nil {
				return nil, err
			}
			if !slices.Equal(material.Texts, texts) {
				return nil, problem(400, "演示标签须与沿用的材质图一致")
			}
		}
	}
	reuse := revision == nil && visual.HeroItemID > 0 && visual.HeroListingID == product.ListingID
	var old Item
	var oldBytes []byte
	var oldErr error
	if reuse {
		old, oldBytes, oldErr = a.mainGroupHero(ctx, product, visual)
	}
	brand, err := a.activeHeroBrand(ctx, product.ShopID)
	if err != nil {
		return nil, err
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	photos = slices.DeleteFunc(photos, func(ph core.Photo) bool { return ph.Stale })
	originals := media.References(product, photos, len(photos), false)
	var first int64
	if len(originals) > 0 {
		first = originals[0].ID
	}
	if oldErr == nil && old.TemplateSnapshot.HeroDesign != nil && len(old.TemplateSnapshot.HeroDesign.References) > 0 {
		first = old.TemplateSnapshot.HeroDesign.References[0].AssetID
	}
	if params.HeroSourceAssetID > 0 {
		first = params.HeroSourceAssetID
	}
	colors, colorErr := mainGroupColorOrder(product, visual)
	group := mainGroupColorPhoto(product, colors, originals)
	size := mainGroupBeadSize(product)
	frozen := map[int64]HeroReference{}
	missing := []Missing{}
	for i := range items {
		item := &items[i]
		t := &item.TemplateSnapshot
		if !slices.Contains(ivoryMainSlots, item.Slot) || item.Seq != 1 {
			return nil, problem(400, "主图组仅支持五个主图位，每个位置一张")
		}
		item.SceneSnapshot = scene
		snapshot := &MainVisualSnapshot{Version: 1, Style: visual.Style, CoverSurface: visual.CoverSurface, Brand: brand}
		t.MainVisual = snapshot
		if previous, ok := revision[item.Slot]; ok && item.Slot != "main5" {
			oldVisual := previous.item.TemplateSnapshot.MainVisual
			snapshot.Brand, snapshot.Demo = oldVisual.Brand, oldVisual.Demo
			snapshot.Direction = oldVisual.Direction
			copyMainGroupOutput(item, previous.item, snapshot, previous.ref, params.ExportSettings)
			continue
		}
		if previous, ok := revision[item.Slot]; ok && item.Slot == "main5" {
			snapshot.WearTileBase = &previous.ref
			snapshot.Direction = itemEditorialDirection(previous.item)
		}
		if item.Slot == "main1" && reuse && oldErr == nil {
			snapshot.Brand = old.TemplateSnapshot.HeroDesign.Brand
			snapshot.Direction = itemEditorialDirection(old)
			copyMainGroupOutput(item, old, snapshot, mainGroupOutputRef{ItemID: old.ID, AssetID: old.OutputAssetID, SHA256: heroBrandSHA(oldBytes)}, params.ExportSettings)
			item.TemplateSnapshot.Name = "首图 · 浅色画册"
			item.TemplateSnapshot.Purpose = "沿用已选定首图"
			continue
		}
		switch item.Slot {
		case "main1":
			snapshot.Direction = mainGroupDirection(*item)
			t.Name, t.Purpose = "首图 · 浅色画册", "暖白纸面、自然窗光和角落简标"
			if oldErr != nil {
				item.Error = "所选首图成品已不可用，请更新商品出图方案"
			} else if !isStoneHero(*item) {
				item.Error = "浅色画册首图需要静物重画模板，请更新商品出图方案"
			} else {
				heroParams := Params{HeroConcept: visual.Style, HeroColor: params.HeroColor, HeroSourceAssetID: params.HeroSourceAssetID}
				if err := a.prepareHeroDesign(product, items[i:i+1], &heroParams); err != nil {
					var status *statusError
					if !errors.As(err, &status) || status.status != 409 {
						return nil, err
					}
					item.Error = err.Error()
				}
				if item.Error == "" && item.TemplateSnapshot.HeroDesign == nil {
					item.Error = "缺少首图商品原图"
				}
				if item.Error == "" {
					if visual.CoverSurface == core.CreamCeramicCover {
						t.Purpose = "奶油色陶瓷浅托片、自然窗光和角落简标"
						item.SceneSnapshot = scenes.Snapshot{}
						item.TemplateSnapshot.Photography.Shot = nativeBrandShotOnSurface(*t.HeroDesign, "earring", ceramicCoverShot)
					} else {
						item.TemplateSnapshot.Photography.Shot += " Show the small matching pair with visible paper between the pearl edges, both original posts separately readable, and each front about 14% of the centered square width. Use a gentle diagonal stagger above a natural paper edge. Place the small original brand mark inside the lower-right corner of the centered square, away from the portrait edges."
					}
					item.TemplateSnapshot.Photography.Shot += " " + snapshot.Direction.description()
					item.TemplateSnapshot.Prompt = item.TemplateSnapshot.Photography.Shot
				}
			}
		default:
			t.GenSize, t.StyleRefs, t.Inferred, t.Texts = "1024x1024", nil, false, nil
			t.Export = []ExportSize{{Name: "1x1", W: 1024, H: 1024}}
			if params.ExportSettings != nil {
				templates := []Template{*t}
				freezeMainRatios(templates, params.ExportSettings.MainRatios)
				t.Export = templates[0].Export
			}
			item.SizeCompare, t.SizeCompare = false, false
			item.ProductMode, t.ProductMode = "redraw", "redraw"
			source := first
			switch item.Slot {
			case "main2":
				t.Name, t.Purpose = "上耳效果", "佩戴示意与已确认珠径"
			case "main3":
				t.Name, t.Purpose, source = heroLabel(len(colors)), "同框展示已确认颜色与尺寸范围", group
				if colorErr != nil {
					t.Name, item.Error = "颜色选择", colorErr.Error()
				} else if source == 0 {
					item.Error = "缺少与已确认颜色绑定的同框实拍"
				}
			case "main4":
				snapshot.Demo = params.MainGroup.Demo != nil
				item.Texts, err = a.mainGroupFacts(ctx, product, plan, params.MainGroup.Demo)
				if err != nil {
					item.Error = err.Error()
				}
				t.Name, t.Purpose = "材质与保障", "可见耳针结构和已提供的信息"
				if snapshot.Demo {
					t.Purpose = "演示材质、售后与证书占位"
				}
				if len(item.Texts) == 0 && item.Error == "" {
					item.Error = "尚未填写可展示的材质或售后信息"
				} else if len(item.Texts) > 0 {
					t.Name = item.Texts[0].Text
				}
			case "main5":
				t.Name, t.Purpose = "佩戴与细节", "珠面、耳针、侧面轮廓与佩戴示意"
			}
			if item.Slot != "main4" && item.Error == "" {
				mainGroupItemText(item, item.Slot, size, colors)
			}
			if snapshot.WearTileBase == nil {
				snapshot.Direction = mainGroupDirection(*item)
			}
			if item.Error == "" {
				if brand == nil {
					item.Error = "请在当前店铺上传原始简标"
				} else if source == 0 {
					item.Error = "缺少商品原图"
				} else if reference, ok := frozen[source]; ok {
					snapshot.References = []HeroReference{reference}
				} else {
					photoIndex := slices.IndexFunc(originals, func(ph core.Photo) bool { return ph.ID == source })
					if photoIndex < 0 {
						item.Error = "指定商品原图已不可用"
					} else {
						im, readErr := a.sourceImage(originals[photoIndex])
						if readErr != nil {
							item.Error = "指定商品原图无法读取"
						} else {
							data, err := pngBytes(im)
							if err != nil {
								return nil, err
							}
							frozen[source] = HeroReference{AssetID: source, SHA256: heroBrandSHA(data)}
							snapshot.References = []HeroReference{frozen[source]}
						}
					}
				}
			}
			if item.Error == "" && (item.Slot == "main2" || item.Slot == "main5") {
				item.ProductMode, t.ProductMode, item.WearType = "model", "model", "earring"
				t.Wear = &Wear{Slot: "female_main", BodyPart: "ear", Framing: "closeup"}
				item.ModelID, err = a.configuredModel(ctx, product, *t, 1)
				if err != nil {
					item.Error = err.Error()
				} else {
					snapshot.ModelRefID, err = assets.WornReferenceID(ctx, a.Core, item.ModelID, product.ShopID, t.Wear.BodyPart, t.Wear.Framing)
					if errors.Is(err, sql.ErrNoRows) {
						item.Error = "已选模特缺少可用的身份参考"
					} else if err != nil {
						return nil, err
					}
				}
			}
			if item.Error == "" {
				item.SourceAssetIDs = []int64{source}
				t.Prompt = mainGroupShot(item.Slot, snapshot.Demo)
				if item.ProductMode == "model" && size != "" {
					t.Prompt += " Use the confirmed pearl diameter " + size + " to judge wearing scale, and print it only where included in the supplied labels."
				}
				if item.Slot == "main2" && revision != nil {
					t.Prompt += " Use the identity in the supplied reference: preserve its facial shape, roundness of the lower jaw, eyes, lips, and original hairstyle including any soft fringe and loosely pinned hair. A gentle 25–35 degree head-and-shoulders turn shows the nearer ear with hair tucked behind it. Keep the background warm-white and the expression and skin natural."
				}
				if snapshot.WearTileBase != nil {
					item.RouteReasons = []string{"等待上耳效果审核"}
				}
				t.Photography = &Photography{Version: 1, Shot: t.Prompt}
			}
		}
		if item.Error != "" {
			missing = append(missing, Missing{Slot: item.Slot, Label: t.Name, TemplateKey: item.TemplateKey, Reason: item.Error})
			item.Route, item.RouteReasons = "manual", []string{"缺少素材，未生成"}
		}
	}
	return missing, validateEditorialDirections(items)
}

func mainGroupShot(slot string, demo bool) string {
	switch slot {
	case "main2":
		return "Design a single natural ear-worn portrait on warm ivory. Show one pearl stud placed at the normal ear piercing, flush to a natural earlobe, with hair swept clear. Match the given physical diameter range and the ear's proportions. Do not enlarge it to fill the photograph, float it above the lobe, or add another earring, gold surround or invented mount. Leave room for the short title, diameter range and illustration label."
	case "main3":
		return "Design a clean side-by-side color selection photograph on a flat warm-neutral surface without individual dishes or stages. Use the real same-frame comparison photograph. Give each confirmed color one matching pair, each piece separate and all pairs at consistent scale and depth. The color labels after the heading correspond left to right. Preserve actual subtle shades from the photo, never boost saturation. If supplied, show the one confirmed diameter range as a small line, without a ruler or distinct size choices."
	case "main4":
		shot := "Make the supplied information lead, with a small supporting photograph of the actual stud and visible post. Preserve the original finish, color and connection shown in the product photo without adding stamps, logos, backs or fittings. Make the verified or explicitly supplied labels legible and leave ample space."
		if demo {
			shot += " The supplied sample material and service labels are illustrative; keep the full parenthetical 示例 next to each. Only if the frozen labels contain a certificate placeholder, render it as a plain stationery card with the supplied exact words and no official seal, logo, issuer, signature, report number, QR code or other identifier. Make the supplied demo status line clearly legible. Do not fake any physical hallmark or evidence."
		}
		return shot
	case "main5":
		return "Design four equally readable photographic views on one coordinated square canvas with a short heading. Top left: actual pearl surface and natural reflection. Top right: thin original post and its visible attachment. Bottom left: side silhouette of the same stud, avoiding any invented backs or hidden hardware. Bottom right: the same small stud flush to the normal piercing on the model's ear, at plausible scale relative to the lobe; never carry a macro tile's magnification into the wearing tile. The captions identify the four views, not four different products. Keep the complete short title and the illustration label. In the bottom-right wearing tile only, " + assets.WornFramingPrompt("ear", "closeup")
	}
	return ""
}

func mainGroupLabels(item Item) []string {
	labels := make([]string, 0, len(item.Texts))
	for _, label := range item.Texts {
		labels = append(labels, label.Text)
	}
	return labels
}

func mainGroupPrompt(item Item) string {
	t := item.TemplateSnapshot
	order := "Reference 1 is the real target product. Reference 2 supplies the original shop graphic mark only."
	if item.ProductMode == "model" {
		order = "Reference 1 is the real target product. Reference 2 is the fixed model, used only for the wearing view. Reference 3 supplies the original shop graphic mark only."
	}
	scene := "Use warm white fiber paper or an equally quiet warm-white environment."
	if direction := itemEditorialDirection(item); direction != nil {
		scene = "Use the distinct setup and hierarchy for this slot: " + direction.description()
	}
	return order + "\nCreate one finished square 1024×1024 e-commerce image in a light ivory editorial style, with soft directional natural window light and faithful product colors. " + scene + " Keep the original small graphic mark inside the lower-right safe area (about 6–8% of image width). Preserve its original orientation, graphic form and colors without the logo file's backdrop, extra decoration or a separate brand name. Design the photography and all text together in this single image. Use only these exact labels, without quotation marks: " + core.JS(mainGroupLabels(item)) +
		"\nMake the main title and core selection easy to read at 180px, and all short labels readable at 360px. Use restrained contrast, sensible type sizes and ample spacing. Keep labels, main product and monogram inside the mobile crop. Use no other words, numbers, decorations resembling claims, or promotional copy. " + t.Prompt
}

func mainGroupRepairEligible(item Item, repairPost bool) bool {
	visual := item.TemplateSnapshot.MainVisual
	if visual == nil || visual.Brand == nil || visual.ReuseItemID != 0 || item.SetID == nil ||
		item.OutputAssetID == 0 || item.Hard.Layout != nil || item.CanvasFile != "" {
		return false
	}
	if repairPost {
		return item.Slot == "main5" && item.ProductMode == "model" && item.WearType == "earring"
	}
	return item.ProductMode == "redraw"
}

func (a *Module) mainGroupRepairInput(ctx context.Context, product core.Product, item *Item, job core.Job) (image.Image, error) {
	old, err := a.item(ctx, job.TargetID)
	if err != nil {
		return nil, err
	}
	if !mainGroupRepairEligible(old, job.Params["repair_post"] == true) || old.ListingID != item.ListingID || item.SetID == nil || *old.SetID != *item.SetID ||
		old.Slot != item.Slot || old.OutputAssetID != int64(number(job.Params["repair_asset_id"])) ||
		*old.TemplateSnapshot.MainVisual.Brand != *item.TemplateSnapshot.MainVisual.Brand {
		return nil, problem(409, "原生主图或冻结店标已变化")
	}
	data, err := a.mainGroupOutputBytes(ctx, product.ID, old.OutputAssetID, true)
	if err != nil {
		return nil, err
	}
	if heroBrandSHA(data) != stringValue(job.Params["repair_sha256"]) {
		return nil, problem(409, "待修正主图画面已变化")
	}
	item.ModelRefIDs = old.ModelRefIDs
	return decodePNG(data)
}

func mainGroupLogoRepairPrompt(item Item) string {
	return "Edit the finished square image in reference 1, with only one change: replace the existing lower-right corner mark by the authentic upright ML monogram from reference 2. Use its exact overlapping letterforms, upright vertical stems, straight serifs, spacing, proportions and gold hue. No italic angle, handwriting, flourishes, lettering redesign or background tile. Retain the same small corner placement. Reference 3 is the real product only, for identity, not for changing the target composition. Preserve reference 1's paper, shadows, jewelry placement and details, text positions and styling, and certificate placeholder. Leave the supplied words unchanged: " +
		core.JS(mainGroupLabels(item)) + ". Keep all example qualifiers and the demo status. Do not introduce any marks, claims, words, stamp or seal. Return one complete finished square image."
}

func mainGroupPostRepairPrompt(item Item) string {
	return "Edit reference 1, the complete square four-panel product image. Correct only the bent connection of the stud post in the upper-right tile, where the shaft meets the rear of the pearl. Preserve the existing angle of the shaft across the tile. Make the shaft and the point where it enters the back of the pearl one straight, continuous, thin axis; remove the bent V-shaped elbow and any protruding or bulky metal seat. The actual pearl and fine straight post in reference 2 are the product evidence. Do not invent a backing, tray, mount or engraved mark. Keep the rest of the upper-right tile and all three other tiles, including the existing model and worn ear, unchanged. Preserve all photography, paper, cropping, the complete type positions and captions and the small original mark. Reference 3 is the original mark for identity only; do not redesign or replace the existing correct mark. Keep these exact labels unchanged: " +
		core.JS(mainGroupLabels(item)) + ". Return one complete square image."
}

func (a *Module) mainGroupPreview(ctx context.Context, product core.Product, demo bool) (core.Object, error) {
	resolved, err := a.EffectivePlan(ctx, product.ID)
	if err != nil || !ivoryStudPlan(product, resolved.Effective) {
		return nil, err
	}
	templates, sources, err := a.workbenchTemplates(ctx, product)
	if err != nil {
		return nil, err
	}
	templates = slices.DeleteFunc(templates, func(t Template) bool { return !slices.Contains(ivoryMainSlots, t.Slot) })
	for i := range templates {
		templates[i].Count, templates[i].SizeCompare = 1, false
	}
	heroB := false
	options := &MainGroupParams{}
	if demo {
		options.Demo = &MainGroupDemo{Needle: "S925银针", Service: "过敏包退", Certificate: true}
	}
	params := Params{MainGroup: options, HeroB: &heroB}
	items := planItems(0, product.ListingID, 0, templates, params, product)
	_, err = a.prepareMainGroup(ctx, product, resolved.Effective, items, params, scenes.Snapshot{})
	if err != nil {
		return nil, err
	}
	rows := make([]recommendationItem, 0, len(items))
	out := core.Object{"style": resolved.Effective.MainVisual.Style}
	for _, item := range items {
		t, available := item.TemplateSnapshot, item.Error == ""
		count := 0
		if available {
			count = 1
		}
		rows = append(rows, recommendationItem{
			Group: "main", TotalCount: 1, Count: count, Variants: []recommendationVariant{},
			TemplateKey: item.TemplateKey, TemplateSource: sources[item.TemplateKey], Slot: item.Slot, Name: t.Name, Purpose: t.Purpose,
			ProductMode: item.ProductMode, Available: available, Recommended: available, Missing: item.Error,
			SourceAssetIDs: item.SourceAssetIDs, Texts: item.Texts, Demo: t.MainVisual.Demo, ReuseItemID: t.MainVisual.ReuseItemID,
		})
		if t.MainVisual.ReuseItemID > 0 {
			asset, err := a.one(ctx, "SELECT id,file,product_id FROM assets WHERE id=?", t.MainVisual.ReuseAssetID)
			if err != nil {
				return nil, err
			}
			out["hero"] = core.Object{"id": t.MainVisual.ReuseItemID, "output_url": fmt.Sprintf("/files/products/%d/%s", product.ID, stringValue(asset["file"]))}
		}
	}
	out["items"] = rows
	if options.Demo != nil {
		out["demo"] = options.Demo
	}
	return out, nil
}

func (a *Module) saveMainGroupReuse(ctx context.Context, product core.Product, item *Item, uid int64) error {
	visual := item.TemplateSnapshot.MainVisual
	old, data, err := a.mainGroupReusableOutput(ctx, product, item.Slot, visual)
	if err != nil {
		return err
	}
	if old.OutputAssetID != visual.ReuseAssetID || heroBrandSHA(data) != visual.ReuseSHA256 {
		return problem(409, "选定主图已变化，请重新创建套图")
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, uid, item.ListingID, core.CreativeRun); err != nil {
		return err
	}
	var valid bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creative_items i JOIN assets a ON a.id=i.output_asset_id
		WHERE i.id=? AND i.output_asset_id=? AND i.superseded=0 AND i.human<>'discard' AND a.stale=0 AND a.archived=0)`,
		old.ID, old.OutputAssetID).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return problem(409, "选定主图已不可用，请重新创建套图")
	}
	item.OutputAssetID, err = assets.SaveOutput(ctx, tx, a.Core, assets.OutputRequest{
		ProductID: product.ID, ParentID: old.OutputAssetID, PNG: data, Source: "ai_generated", Title: "沿用 · " + item.TemplateSnapshot.Name,
		Op: core.Object{"item_id": item.ID, "reused_item_id": old.ID, "reused_asset_id": old.OutputAssetID, "sha256": visual.ReuseSHA256}, UserID: uid,
	})
	if err != nil {
		return err
	}
	item.SourceAssetIDs, item.Prompt, item.Texts = old.SourceAssetIDs, old.Prompt, old.Texts
	item.Hard, item.ReviewA, item.ReviewB, item.Risk = old.Hard, old.ReviewA, old.ReviewB, old.Risk
	item.Model, item.ModelReturned = old.Model, old.ModelReturned
	item.Route, item.RouteReasons = "manual", append(slices.Clone(old.RouteReasons), "沿用已选成品")
	if err = saveItemResult(ctx, tx, *item); err != nil {
		return err
	}
	if err = auditTx(ctx, tx, uid, "creative.output", "creative_item", item.ID,
		core.Object{"asset_id": item.OutputAssetID, "reused_item_id": old.ID, "route": item.Route}); err != nil {
		return err
	}
	return tx.Commit()
}
