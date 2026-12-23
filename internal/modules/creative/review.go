package creative

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

func normalized(text string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsSpace(char) || unicode.Is(unicode.P, char) || unicode.Is(unicode.Z, char) {
			return -1
		}
		return char
	}, text)
}
func critical(text string) bool {
	for _, char := range text {
		if unicode.IsDigit(char) {
			return true
		}
	}
	lower := strings.ToLower(text)
	return strings.Contains(lower, "mm") || strings.Contains(lower, "cm") || strings.ContainsAny(text, "元¥￥")
}
func checkTexts(expected []ExpectedText, read []OCRText) []TextCheck {
	found := ""
	for _, part := range read {
		found += part.Text
	}
	normalizedFound := normalized(found)
	checks := []TextCheck{}
	for _, text := range expected {
		isCritical := text.Critical || critical(text.Text)
		pass := strings.Contains(normalizedFound, normalized(text.Text))
		box := textBox(normalizedFound, normalized(text.Text), read)
		checks = append(checks, TextCheck{Key: text.Key, Expect: text.Text, Found: found, Pass: pass, Warn: !pass && !isCritical, Critical: isCritical, Box: box})
	}
	return checks
}

func textBox(all, expected string, read []OCRText) []float64 {
	start := strings.Index(all, expected)
	offset := 0
	var box []float64
	if start >= 0 && expected != "" {
		for _, part := range read {
			length := len(normalized(part.Text))
			if offset < start+len(expected) && offset+length > start && validBox(part.Box) {
				if box == nil {
					box = append([]float64{}, part.Box...)
				} else {
					right := max(box[0]+box[2], part.Box[0]+part.Box[2])
					bottom := max(box[1]+box[3], part.Box[1]+part.Box[3])
					box[0] = min(box[0], part.Box[0])
					box[1] = min(box[1], part.Box[1])
					box[2] = right - box[0]
					box[3] = bottom - box[1]
				}
			}
			offset += length
		}
		return box
	}
	best := 0.3
	for _, part := range read {
		if !validBox(part.Box) {
			continue
		}
		remaining := []rune(normalized(part.Text))
		matches := 0
		for _, char := range []rune(expected) {
			for index, found := range remaining {
				if char == found {
					matches++
					remaining = append(remaining[:index], remaining[index+1:]...)
					break
				}
			}
		}
		score := float64(2*matches) / float64(max(1, len([]rune(expected))+len([]rune(normalized(part.Text)))))
		if score > best {
			best = score
			box = append([]float64{}, part.Box...)
		}
	}
	return box
}
func hardPass(h Hard) bool {
	if h.Layout != nil && !h.Layout.Pass {
		return false
	}
	if !h.Pixel.Pass || !h.Format.Pass || len(h.Banned) > 0 || h.Error != "" {
		return false
	}
	for _, text := range h.Text {
		if text.Critical && !text.Pass {
			return false
		}
	}
	return true
}
func allPass(review Review) bool {
	if len(review.Checks) != 5 {
		return false
	}
	for _, value := range review.Checks {
		if value != "pass" && value != "na" {
			return false
		}
	}
	return true
}
func sameChecks(first, second Review) bool {
	if len(first.Checks) != 5 || len(second.Checks) != 5 {
		return false
	}
	for key, value := range first.Checks {
		if second.Checks[key] != value {
			return false
		}
	}
	return true
}
func hasUnsure(review Review) bool {
	for _, value := range review.Checks {
		if value == "unsure" {
			return true
		}
	}
	return false
}
func autoEligible(h Hard, first, second Review, settings core.Object) bool {
	return hardPass(h) && allPass(first) && allPass(second) && sameChecks(first, second) && float64(first.Score) >= number(settings["auto_pass_score"]) && float64(second.Score) >= number(settings["auto_pass_score"])
}
func routeItem(item Item, settings core.Object, forced []string, allowRedraw bool, random float64) (string, []string, int) {
	first, second := item.ReviewA, item.ReviewB
	hardFailed := !hardPass(item.Hard)
	commonFail := false
	reasons := append([]string{}, forced...)
	if len(item.Hard.Warnings) > 0 {
		reasons = append(reasons, wordWarningReason(item.Hard.Warnings))
	}
	for key, value := range first.Checks {
		if value == "fail" && second.Checks[key] == "fail" {
			commonFail = true
			reasons = append(reasons, "两次复核均不通过："+key)
		}
	}
	if hardFailed {
		reasons = append(reasons, "硬检查不通过")
	}
	low := float64(first.Score) < number(settings["manual_score_min"]) && float64(second.Score) < number(settings["manual_score_min"])
	if low {
		reasons = append(reasons, "两次复核分数偏低")
	}
	risk := 100 - min(first.Score, second.Score)
	if hardFailed {
		risk += 100
	} else if item.Slot == "main1" || item.SizeCompare {
		risk += 80
	} else if !sameChecks(first, second) || hasUnsure(first) || hasUnsure(second) {
		risk += 60
	}
	if hardFailed || commonFail || low {
		if allowRedraw && float64(item.AutoAttempt) < number(settings["max_auto_redraw"]) {
			return "auto_redraw", reasons, risk
		}
		return "manual", reasons, risk
	}
	if autoEligible(item.Hard, first, second, settings) {
		if len(forced) > 0 || len(item.Hard.Warnings) > 0 {
			return "manual", reasons, risk
		}
		if random < number(settings["spot_check_rate"]) {
			return "manual", []string{"抽检"}, risk + 20
		}
		return "auto_pass", []string{}, risk
	}
	return "manual", append(reasons, "复核不确定、结论不一致或分数不足"), risk
}
func imagePart(im image.Image) (core.Object, error) {
	data, err := pngBytes(im)
	if err != nil {
		return nil, err
	}
	return core.Object{"type": "image_url", "image_url": core.Object{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)}}, nil
}
func (a *Module) readText(ctx context.Context, im image.Image, product core.Product) ([]OCRText, error) {
	prompt, err := a.Prompt("生图-文字核对.md")
	if err != nil {
		return nil, err
	}
	part, err := imagePart(im)
	if err != nil {
		return nil, err
	}
	var response struct {
		Texts []OCRText `json:"texts"`
	}
	err = a.AIJSON(core.WithFeature(ctx, "creative_text"), a.Cfg.VisionModel, core.FillPrompt(prompt, product.Category), []core.Object{part}, &response)
	if err == nil && response.Texts == nil {
		err = fmt.Errorf("文字核对回复缺少 texts")
	}
	for _, text := range response.Texts {
		if !validBox(text.Box) {
			return nil, fmt.Errorf("文字核对坐标不正确")
		}
	}
	return response.Texts, err
}
func (a *Module) hardChecks(ctx context.Context, item Item, product core.Product, output *image.NRGBA, pixel PixelCheck) (Hard, error) {
	width, height := imageSize(item.TemplateSnapshot.GenSize)
	hard := Hard{Pixel: pixel, Format: FormatCheck{Pass: output.Rect.Dx() == width && output.Rect.Dy() == height}, Text: []TextCheck{}, Banned: []string{}, OCR: []OCRText{}}
	if item.ProductMode == "photo" {
		if b := item.TemplateSnapshot.BrandPlan; b != nil && b.Evidence {
			hard.Format.Pass = !output.Rect.Empty()
		}
		return hard, nil
	}
	read := []OCRText{}
	var err error
	if !(composedDetail(item) && item.ProductMode == "none") {
		read, err = a.readText(ctx, output, product)
	}
	if err != nil {
		hard.Error = err.Error()
		return hard, err
	}
	hard.OCR = read
	if !localTypography(item) {
		hard.Text = checkTexts(item.Texts, read)
	}
	err = a.applyWordChecks(product, &hard, nil)
	if err != nil {
		hard.Error = err.Error()
	}
	return hard, err
}

func (a *Module) applyWordChecks(product core.Product, hard *Hard, texts []ExpectedText) error {
	words, err := a.Prompt("违禁词.txt")
	if err != nil {
		return err
	}
	var all strings.Builder
	for _, part := range hard.OCR {
		all.WriteString(part.Text)
	}
	for _, text := range texts {
		all.WriteString(text.Text)
	}
	banned, warnings := []string{}, []string{}
	for _, line := range strings.Split(core.CategoryBannedLines(words, product.Category), "\n") {
		word := strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if word == "" || strings.HasPrefix(word, "#") || strings.HasPrefix(word, "//") {
			continue
		}
		parts := strings.SplitN(strings.ReplaceAll(word, `\t`, "\t"), "\t", 3)
		warn := false
		if len(parts) >= 2 && (parts[0] == "error" || parts[0] == "warn") {
			word = strings.TrimSpace(parts[1])
			warn = parts[0] == "warn"
		}
		if word == "" || !strings.Contains(all.String(), word) {
			continue
		}
		if warn {
			if !slices.Contains(warnings, word) {
				warnings = append(warnings, word)
			}
		} else if !slices.Contains(banned, word) {
			banned = append(banned, word)
		}
	}
	hard.Banned = banned
	hard.Warnings = slices.DeleteFunc(warnings, func(word string) bool { return slices.Contains(banned, word) })
	hard.WordCheckVersion = 1
	return nil
}

func wordWarningReason(words []string) string {
	return "词表警告，需人工确认：" + strings.Join(words, "、")
}

func (a *Module) reclassifyLegacyWords(item *Item) (bool, error) {
	if item.Hard.WordCheckVersion != 0 || len(item.Hard.Banned) == 0 {
		return false, nil
	}
	product, err := a.PipelineProduct(item.ListingID)
	if err != nil {
		return false, err
	}
	legacy := item.Hard.Banned
	var texts []ExpectedText
	if localTypography(*item) {
		texts = item.Texts
	}
	if err = a.applyWordChecks(product, &item.Hard, texts); err != nil {
		return false, err
	}
	for _, word := range legacy {
		if !slices.Contains(item.Hard.Warnings, word) && !slices.Contains(item.Hard.Banned, word) {
			item.Hard.Banned = append(item.Hard.Banned, word)
		}
	}
	if len(item.Hard.Warnings) > 0 {
		if hardPass(item.Hard) {
			item.Route = "manual"
			item.RouteReasons = slices.DeleteFunc(slices.Clone(item.RouteReasons), func(reason string) bool {
				return reason == "硬检查不通过"
			})
		}
		item.RouteReasons = append(item.RouteReasons, wordWarningReason(item.Hard.Warnings))
	}
	return true, nil
}
func validReview(value Review) bool {
	if value.Score < 0 || value.Score > 100 || len(value.Checks) != 5 || value.Issues == nil || value.SizeMM == nil {
		return false
	}
	for _, key := range []string{"product", "size", "body", "placement", "style"} {
		allowed := []string{"pass", "fail", "unsure"}
		if key != "product" && key != "style" {
			allowed = append(allowed, "na")
		}
		if !slices.Contains(allowed, value.Checks[key]) {
			return false
		}
	}
	for _, estimate := range value.SizeMM {
		if estimate <= 0 || math.IsNaN(estimate) || math.IsInf(estimate, 0) {
			return false
		}
	}
	for _, issue := range value.Issues {
		if issue.Reason == "" || !slices.Contains([]string{"product", "size", "body", "placement", "style"}, issue.Check) || !validBox(issue.Box) {
			return false
		}
	}
	return true
}

// fillNotApplicable 补齐不放商品（none）和实拍裁切（photo）的复核：商品项不适用，模型常回 na 或漏写
// 尺寸、人体、佩戴和数组字段；后面本来就会改成 pass / na，这里先补齐，免得整次复核判成格式不对。
func fillNotApplicable(value *Review, mode string) {
	if mode != "photo" && mode != "none" {
		return
	}
	if value.Checks == nil {
		value.Checks = map[string]string{}
	}
	value.Checks["product"] = "pass"
	for _, key := range []string{"size", "body", "placement"} {
		if value.Checks[key] == "" {
			value.Checks[key] = "na"
		}
	}
	if value.Issues == nil {
		value.Issues = []Issue{}
	}
	if value.SizeMM == nil {
		value.SizeMM = []float64{}
	}
}
func unsureReview() Review {
	return Review{Checks: map[string]string{"product": "unsure", "size": "unsure", "body": "unsure", "placement": "unsure", "style": "unsure"}, Score: 60, SizeMM: []float64{}, Issues: []Issue{}}
}
func (a *Module) reviewOnce(ctx context.Context, item Item, product core.Product, params Params, refs []image.Image, output image.Image, reverse bool) (Review, error) {
	if composedDetail(item) && item.ProductMode == "none" {
		return Review{Checks: map[string]string{"product": "pass", "size": "na", "body": "na", "placement": "na", "style": "pass"}, Score: 100, SizeMM: []float64{}, Issues: []Issue{}}, nil
	}
	prompt, err := a.Prompt("生图-核对.md")
	if err != nil {
		return unsureReview(), err
	}
	order := "最后一张是生成图，前面的图片是实拍原图。"
	images := append([]image.Image{}, refs...)
	brandHero := nativeBrandHero(item)
	group := item.TemplateSnapshot.MainVisual
	detail := item.TemplateSnapshot.NativeDetail
	brandPlan := item.TemplateSnapshot.BrandPlan
	var brand *HeroBrand
	if brandHero {
		brand = item.TemplateSnapshot.HeroDesign.Brand
	} else if group != nil {
		brand = group.Brand
	} else if detail != nil {
		brand = detail.Brand
	} else if brandPlan != nil && !brandPlan.Evidence && brandPlan.Protected == "" {
		brand = brandPlan.Brand
	}
	if brand != nil {
		if brand.ShopID != product.ShopID {
			return unsureReview(), problem(409, "冻结店标不属于当前店铺")
		}
		brandImage, err := a.frozenHeroBrand(ctx, brand)
		if err != nil {
			return unsureReview(), err
		}
		images = append(images, brandImage)
	}
	if scenePlateApplied(item) {
		plate, err := a.savedScenePlate(item)
		if err != nil {
			return unsureReview(), err
		}
		images = append(images, plate.canvas)
		order = "最后一张是生成图，倒数第二张是锁定的空场景定场图（仅用于比较背景和道具，不是实拍商品依据），其余是商品参考图。"
	}
	if item.ProductMode == "photo" || (item.ProductMode == "none" && brandPlan == nil) {
		images = nil
		order = "唯一一张是成品，只检查视觉规范；商品、尺寸、人体和佩戴不适用。"
	}
	if reverse {
		images = append([]image.Image{output}, images...)
		if len(images) > 1 {
			order = "第一张是生成图，后面的图片是实拍原图。"
			if scenePlateApplied(item) {
				order = "第一张是生成图，最后一张是锁定的空场景定场图（仅用于比较背景和道具，不是实拍商品依据），中间是商品参考图。"
			}
		}
	} else {
		images = append(images, output)
	}
	if brandHero {
		order = "最后一张是生成整图，倒数第二张是品牌店标，前面是商品实拍。"
		if reverse {
			order = "第一张是生成整图，最后一张是品牌店标，中间是商品实拍。"
		}
		if item.TemplateSnapshot.HeroDesign.BrandUsage == heroBrandMonogramOnly {
			prompt += "\nCompare the small corner monogram with the original mark. In the style check, flag a changed or cropped logo, a logo that competes with the product, and any extra Chinese characters, English words, specs or marketing copy. The internal brand name is not expected in the image. In the product check, use only the original product photos and check that the matching pair retains its relative size and natural contour."
			if item.TemplateSnapshot.HeroDesign.StyleReference != nil {
				prompt += "\nThe generation's styling reference is not product or brand evidence and is not attached to this review. Treat the requested frame proportions as composition guidance; judge natural placement, relative piece scale, balanced negative space and mobile legibility. Small estimated differences from the requested percentages do not by themselves fail a check."
			}
		} else {
			prompt += "\nReview the brand rendered by the model against the original mark. In the style check, flag an incorrect or unreadable brand name, a changed monogram, incorrect original lettering, or added marketing copy. The product check uses only the product photographs, never the store mark."
		}
	}
	if group != nil && !brandHero {
		order = "最后一张是生成整图，倒数第二张是店铺原始简标，第一张是商品实拍。"
		if reverse {
			order = "第一张是生成整图，最后一张是店铺原始简标，中间是商品实拍。"
		}
		prompt += "\nReview this square primary image at phone scale. Check the frozen short labels, original product, and the small graphic mark against the supplied original mark. Check any wearing view only where the stud is actually worn; its normal ear placement and plausible scale matter, and other detail views may legitimately magnify the product. Never use an illustrative view as measurement or material evidence."
		if group.Demo {
			prompt += "\nThis is an explicitly authorized demonstration. Check that each sample claim keeps its 示例 qualifier and that the full demo status is clearly legible. If the labels request a certificate placeholder, check that the complete placeholder label is visible and that there is no authentic-looking seal, issuer, QR code or report number. Reject invented engravings or marks on the actual jewelry. The demo labels are not product facts."
		}
	}
	if detail != nil {
		order = "最后一张是生成的竖屏详情图，倒数第二张是店铺原始简标，第一张是商品实拍。"
		if reverse {
			order = "第一张是生成的竖屏详情图，最后一张是店铺原始简标，中间是商品实拍。"
		}
		prompt += "\nReview the finished portrait detail at 360px phone width. Inspect the actual product against the single original product photo, the short supplied text and the small graphic mark against the supplied original. Do not expect the full brand name. AI wearing and detail views are illustrative, not measurement or material evidence. Check a worn stud's placement and plausible size only in the wearing view; a macro can legitimately magnify the product. For color choices, judge relative scale and actual hues against the same-frame original. A supplied diameter range is one parameter, never separate SKUs or a photographed measurement."
		prompt += "\nIf a styling object is shown, check believable relative scale, natural contact and placement. It should read as a real prop supporting the jewelry, without a miniature or duplicated object invented just to divide colors."
		if item.Slot == "d6" && item.TemplateVersion >= 2 {
			prompt += "\nAll color groups must share the continuous interior of one normally sized shallow dish. Flag separate trays, stacked or divided plates, a dish only slightly larger than a pair, or unevenly magnified studs. Cropping part of a normally sized dish at a frame edge is acceptable. The approximate dish size is composition guidance, not measured evidence or an on-image label."
		}
		if detail.Demo {
			prompt += "\nThe provided demo claims must stay explicitly qualified as 示例 and the demo notice must remain legible. The certificate card is only a placeholder and cannot contain an official seal, issuer, report number, QR code or forged engraving."
		}
	}
	if direction := itemEditorialDirection(item); direction != nil {
		prompt += "\nInspect the actual image against this slot's intended composition, surface and supporting object. Flag a mismatched primary arrangement, the wrong supporting surface or object, or a prominent added prop where no featured object is specified. Check prop size and natural contact in the actual image; never infer compliance from the plan. " + direction.description()
	}
	if brandPlan != nil && !brandPlan.Evidence && brandPlan.Protected == "" {
		if brand != nil {
			order = "最后一张是生成整图，倒数第二张是店铺原始标识，前面是当前商品原图。"
			if reverse {
				order = "第一张是生成整图，最后一张是店铺原始标识，中间是当前商品原图。"
			}
		}
		prompt += "\n按冻结方案核对实际画面的主次、构图、场景、表面、衬物尺寸与接触，核对原始店标与已确认的图中文字。构图建议不是可印在图上的文字，且不能替代商品证据。主图按导出裁切共用安全范围和180px辨识度核对，详情按全幅竖图和360px文字清晰度核对。画面要求：" + core.JS(brandPlan.Direction)
	}
	if item.TemplateSnapshot.PackagingReference != nil {
		order = "最后一张是生成图，倒数第二张是包装道具参考图，其他是商品原图。"
		if reverse {
			order = "第一张是生成图，最后一张是包装道具参考图，中间是商品原图。"
		}
	}
	_, scale := beadScale(product)
	input := core.Object{"slot": item.Slot, "template": core.Object{"key": item.TemplateKey, "name": item.TemplateSnapshot.Name, "purpose": item.TemplateSnapshot.Purpose}, "product_mode": item.ProductMode, "wear_type": item.WearType, "size_compare": item.SizeCompare, "expected": core.Object{"sizes": expectedSizes(item, params), "scale": scale, "texts": item.Texts, "placement": itemPlacement(item, product)}, "product": core.Object{"name": product.Name, "info": productFacts(product)}, "category": product.Category.Brief()}
	input["shot"] = shotPrompt(item)
	input["layout"] = item.TemplateSnapshot.Prompt
	input["known_size"] = stringValue(product.Info["size"])
	input["generation_requirements"] = item.Prompt
	input["request"] = params.Note
	if brandPlan != nil && !brandPlan.Evidence && brandPlan.Protected == "" {
		input["product"].(core.Object)["info"] = brandPlan.Facts
		input["layout"] = brandPlan.Direction
		input["known_size"] = ""
		input["expected"].(core.Object)["scale"] = ""
	}
	if localTypography(item) {
		input["expected"].(core.Object)["texts"] = []ExpectedText{}
		if composedDetail(item) {
			input["layout"] = detailImagePrompt(item.TemplateSnapshot)
		}
		prompt += "\nThis is the text-free source photograph. All page typography is rendered separately by HTML and is not expected in this image. Judge product, anatomy, framing, scene and real evidence only. Do not penalize absent headings, captions, tables or blank areas reserved for typography."
	}
	if design := item.TemplateSnapshot.HeroDesign; design != nil {
		input["hero_design"] = design
		prompt += "\nEvaluate product readability in the shared square and portrait crop at shopping-thumbnail scale (180px wide) and phone product-page scale (360px wide). Do not infer a defect from a previous review: inspect this image itself."
		if design.Display != "" {
			prompt += "\nReview only the frozen hero display scope and visible target colors. The color name identifies a variant; compare its hue with the actual original, not with a generic color word. Preserve the photographed silhouette, subtle surface marks, luster and proportions of all components. Merged pieces, invented hardware, altered contours, mixed colors or visibly exaggerated component proportions are product defects. Incidental contact is a framing issue only if both complete pieces and their construction are still clearly distinguishable."
			if design.Display == "single" || len(design.VisibleColors) <= 1 {
				prompt += " The photograph should show only the target unit (one matching pair for earrings). Extra colors are out of scope; their absence is correct. Do not interpret a single displayed variant as a limit on the product's other available options."
			} else {
				prompt += " Check every reference-supported target color as one complete unit, with no duplicates. Compare relative size and hue against the same-frame group reference; a separate close-up is for construction and finish, not a scale reference. If the originals show similar sizes, a color that appears markedly enlarged or reduced is a product failure, even if described as the main color. Visual priority can come from placement, light or negative space. Never infer an exact measurement or a bundle."
			}
		} else {
			prompt += "\nFor this historical hero, check its frozen composition: the primary-color unit is dominant and other colors are smaller choices. Slightly touching auxiliary pieces are a composition suggestion unless parts merge or become unreadable. Never infer that all colors are sold together."
		}
	}
	if sku := item.TemplateSnapshot.SKUReference; sku != nil {
		input["target_sku_color"] = sku.Name
		prompt += "\nFor this SKU, compare only the target_sku_color in the bound product reference. Other visible colors are context. Fail the product check if another color appears, the target color is missing or changed, or the construction or piece count of a unit is altered."
	}
	if packaging := item.TemplateSnapshot.PackagingReference; packaging != nil {
		input["packaging"] = core.Object{"name": packaging.Name, "description": packaging.Description}
		prompt += "\nThis is an AI packaging illustration. Compare the product only against its own references. Compare the packaging silhouette, construction, color and finish against the designated prop reference. Fail the style check if the packaging design changes, new logos or accessories appear, or the image implies unprovided contents, a gift, or actual shipment evidence."
		if packaging.Geometry != nil {
			input["packaging_model"] = packaging.Geometry
			if packaging.Geometry.Appearance != nil {
				prompt += "\nThe packaging uses fixed model geometry and a confirmed AI material view set. Preserve the approved finish and color, and do not treat it as a white model. These are AI effect images, not photographic evidence. Product size relative to packaging is illustrative and must not be reported as a measured fit."
			} else {
				prompt += "\nThe packaging is a fixed procedural 3D model with white or solid-color material, not a realistic photograph. Its deliberate plain finish is acceptable. Judge geometry against the model reference; product size relative to packaging is illustrative and must not be reported as a measured fit."
			}
		}
	}
	if scenePlateApplied(item) {
		input["scene_product_box"] = item.SceneSnapshot.Plate.Box
		input["locked_scene"] = "背景、道具、机位与定场图保持一致；仅商品框内放入商品和自然接触阴影。商品款式、颜色和数量只核对商品参考图。"
	}
	parts := []core.Object{{"type": "text", "text": core.JS(input)}}
	for _, im := range images {
		part, err := imagePart(im)
		if err != nil {
			return unsureReview(), err
		}
		parts = append(parts, part)
	}
	prompt = strings.ReplaceAll(core.FillPrompt(prompt, product.Category), "{{order}}", order)
	still, wear := "", ""
	if !heroOverridesScene(item) && group == nil {
		still, wear = scenePrompts(item.SceneSnapshot)
	}
	prompt = strings.NewReplacer("{场景}", still, "{穿搭}", wear).Replace(prompt)
	prompt += "\nUse the supplied shot requirement to judge framing and the actual wearing area. A hairstyle overview may be rear-facing when the clip is at the back; do not require a face in that case. A wrist or necklace detail is not an ear portrait. The selected scene governs background, wardrobe and light; the template only defines layout where they conflict. Read generation_requirements and request for the actual instructions used, including explicit manual changes; do not judge against a contradictory decorative default. Previous error reports embedded there are context to recheck, not proof of a current error. For text-only screens, use the template layout. Never assume a style that was not requested."
	if heroOverridesScene(item) {
		prompt += "\nFor this hero only, the frozen photography concept and shot take precedence over set-wide scene notes for composition, surface, camera and light."
	}
	if group != nil && !brandHero {
		prompt += "\nUse the frozen square main-image shot and its short labels as the composition authority; do not apply the cover's small-product framing to detail or comparison panels."
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		var raw core.Object
		err = a.AIJSON(core.WithFeature(ctx, "creative_verify"), a.Cfg.VisionModel, prompt, parts, &raw)
		if err == nil {
			value, decodeErr := typed[Review](raw)
			_, hasScore := raw["score"]
			if decodeErr == nil {
				fillNotApplicable(&value, item.ProductMode)
			}
			if decodeErr == nil && hasScore && validReview(value) {
				if item.ProductMode != "model" {
					value.Checks["size"] = "na"
					value.Checks["body"] = "na"
					value.Checks["placement"] = "na"
				} else {
					a.checkProductSize(&value, item, params, product)
				}
				if item.ProductMode == "photo" || item.ProductMode == "none" {
					value.Checks["product"] = "pass"
				}
				return value, nil
			}
			err = fmt.Errorf("复核回复格式不正确")
		}
		last = err
	}
	return unsureReview(), last
}
func expectedSizes(item Item, params Params) []Size {
	if item.SizeCompare && item.Seq > 0 && item.Seq <= len(params.Sizes) {
		return []Size{params.Sizes[item.Seq-1]}
	}
	return params.Sizes
}
func (a *Module) checkSize(review *Review, item Item, params Params) {
	a.checkProductSize(review, item, params, core.Product{})
}
func (a *Module) checkProductSize(review *Review, item Item, params Params, product core.Product) {
	sizes := expectedSizes(item, params)
	if len(sizes) == 0 {
		if lo, hi, ok := beadDiameter(product); ok {
			if len(review.SizeMM) != 1 {
				review.Checks["size"] = "unsure"
				return
			}
			tolerance := number(a.settings()["size_tolerance"])
			if review.SizeMM[0] < lo*(1-tolerance) || review.SizeMM[0] > hi*(1+tolerance) {
				review.Checks["size"] = "fail"
			}
			return
		} else {
			review.SizeMM = []float64{}
			// 长×宽等已知资料不能当珠径计算，但其真实尺寸问题仍须保留。
			if label := knownSizeLabel(product, Params{}); label == "" || !numberRE.MatchString(label) {
				review.Checks["size"] = "unsure"
				review.Issues = slices.DeleteFunc(review.Issues, func(issue Issue) bool { return issue.Check == "size" })
			}
			return
		}
	}
	if len(sizes) == 0 || len(review.SizeMM) != len(sizes) {
		review.Checks["size"] = "unsure"
		return
	}
	tolerance := number(a.settings()["size_tolerance"])
	for index, size := range sizes {
		if size.MM <= 0 || math.Abs(review.SizeMM[index]/size.MM-1) > tolerance {
			review.Checks["size"] = "fail"
		}
	}
}
func (a *Module) forced(ctx context.Context, item Item) []string {
	reasons := []string{}
	if item.TemplateKey == "detail_variants" {
		reasons = append(reasons, "规格实拍对照，请人工核对颜色与款式")
	}
	if sku := item.TemplateSnapshot.SKUReference; sku != nil && sku.Shared {
		reasons = append(reasons, "多色共用原图，请人工核对目标颜色")
	}
	if item.Slot == "main1" {
		reasons = append(reasons, "首图强制人工")
	}
	if item.SizeCompare {
		reasons = append(reasons, "多尺寸对比强制人工")
	}
	if item.ProductMode == "model" && item.WearType != "" {
		var open bool
		_ = a.DB.QueryRowContext(ctx, "SELECT open FROM creative_calibration WHERE category=?", item.WearType).Scan(&open)
		if !open {
			reasons = append(reasons, "校准期")
		}
	}
	var tight bool
	_ = a.DB.QueryRowContext(ctx, "SELECT tightened FROM creative_calibration WHERE category=?", "tight:"+item.Slot).Scan(&tight)
	if tight {
		reasons = append(reasons, "售后收紧")
	}
	return reasons
}
func (a *Module) decide(ctx context.Context, item *Item, set Set) {
	// photo 模式是实拍裁切，重画还是同一张图，不自动重画，直接转人工
	allowRedraw := item.SetID != nil && set.ImagesUsed < set.ImagesAllowance && item.ProductMode != "photo" && !heroOverridesScene(*item) &&
		item.TemplateSnapshot.MainVisual == nil && item.TemplateSnapshot.NativeDetail == nil && item.TemplateSnapshot.BrandPlan == nil
	item.Route, item.RouteReasons, item.Risk = routeItem(*item, a.settings(), a.forced(ctx, *item), allowRedraw, rand.Float64())
	if item.TemplateSnapshot.MainVisual != nil {
		item.Route = "manual"
		item.RouteReasons = append(item.RouteReasons, "主图组逐张人工核对")
	}
	if item.TemplateSnapshot.NativeDetail != nil {
		item.Route = "manual"
		item.RouteReasons = append(item.RouteReasons, "详情组逐张人工核对")
	}
	if item.TemplateSnapshot.BrandPlan != nil {
		item.Route = "manual"
		item.RouteReasons = append(item.RouteReasons, "品牌方案逐张人工核对")
	}
	if item.TemplateSnapshot.Inferred {
		item.Route = "manual"
		item.RouteReasons = append(item.RouteReasons, "AI 示意，需核对商品信息")
	}
	if localTypography(*item) && (item.ProductMode == "redraw" || item.ProductMode == "model") && len(item.Hard.OCR) > 0 {
		item.Route = "manual"
		item.RouteReasons = append(item.RouteReasons, "无字图疑似含文字，请核对是否为实物原有标记")
	}
}
func (a *Module) calibrate(ctx context.Context, tx *sql.Tx, item Item, verdict string, settings core.Object) error {
	if item.ProductMode != "model" || item.WearType == "" {
		return nil
	}
	agree := autoEligible(item.Hard, item.ReviewA, item.ReviewB, settings) == (verdict == "pass")
	_, err := tx.ExecContext(ctx, `INSERT INTO creative_calibration(category,total,agree,updated_at) VALUES(?,1,?,?) ON CONFLICT(category) DO UPDATE SET total=total+1,agree=agree+excluded.agree,updated_at=excluded.updated_at`, item.WearType, agree, core.Now())
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE creative_calibration SET open=(total>=? AND CAST(agree AS REAL)/total>=?) WHERE category=?`, int(number(settings["calibration_count"])), number(settings["calibration_agreement"]), item.WearType)
	return err
}
func placement(product core.Product) string {
	style := stringValue(product.Info["style"])
	switch wearType(style) {
	case "necklace":
		return "链条沿自然颈肩垂落，吊坠与领口关系清楚；依已提供链长核对，未知时不假设固定落点、颈围或毫米数"
	case "earring":
		return "耳钉自然固定在耳垂，耳坠按结构下垂；头发不遮挡商品，不猜耳垂尺寸；按指定景别保留完整脸或耳侧细节"
	case "bracelet":
		return "佩戴于自然手腕，手掌、腕部、前臂连接完整；按资料核对松紧，不假设手围，不添加其他手链"
	case "ring":
		return "戒圈自然位于手指根部，保留完整手指和关节，不猜指宽或编造佩戴尺码"
	case "hair_accessory":
		return "按发卡、抓夹、发簪或发箍的实际结构固定在发丝和发型上；后脑款保持后侧位置，不移到耳垂、不悬空、不穿入头皮"
	}
	return ""
}
func wearType(style string) string {
	return media.WearType(style)
}
