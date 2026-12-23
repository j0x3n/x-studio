package creative

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/modules/assets"
)

func (a *Module) outputImage(item Item) (*image.NRGBA, error) {
	ph, err := core.ScanPhoto(a.DB.QueryRow("SELECT "+core.PhotoColumns+" FROM assets WHERE id=?", item.OutputAssetID))
	if err != nil {
		return nil, problem(404, "成品素材不存在")
	}
	return loadImage(a.Dir(ph.ProductID), ph.File)
}
func (a *Module) savedPixelCheck(item Item, output *image.NRGBA) (PixelCheck, error) {
	if scenePlateApplied(item) || packagingGeometryApplied(item) {
		plate, err := a.savedScenePlate(item)
		if err != nil {
			return PixelCheck{}, err
		}
		return sceneBackgroundCheck(output, plate.canvas, plate.mask), nil
	}
	if item.ProductMode != "pixel_lock" {
		return PixelCheck{Pass: true}, nil
	}
	canvas, err := loadImage(a.ListingDir(item.ListingID), item.CanvasFile)
	if err != nil {
		return PixelCheck{}, err
	}
	mask, err := loadImage(a.ListingDir(item.ListingID), strings.TrimSuffix(item.CanvasFile, ".png")+"-mask.png")
	if err != nil {
		return PixelCheck{}, err
	}
	return pixelCheck(output, canvas, alphaImage(mask)), nil
}
func (a *Module) inspect(ctx context.Context, item *Item, output *image.NRGBA, uid int64) error {
	product, err := a.PipelineProduct(item.ListingID)
	if err != nil {
		return err
	}
	var set Set
	if item.SetID != nil {
		set, err = a.set(ctx, *item.SetID)
		if err != nil {
			return err
		}
		ctx = a.applySetProviders(ctx, set.Params)
	}
	refs := []image.Image{}
	if item.TemplateKey == packagingTemplate {
		u, err := a.User(uid)
		if err != nil || !u.Has(core.ProductView) {
			return problem(403, "当前账号无法使用包装道具")
		}
		refs, item.SourceAssetIDs, err = a.packagingImages(ctx, product, *item, false)
		if err != nil {
			return err
		}
		ctx = a.ensureWorkbenchProviders(ctx)
	} else if item.TemplateSnapshot.NativeDetail != nil || item.TemplateSnapshot.BrandPlan != nil {
		ctx = a.ensureWorkbenchProviders(ctx)
		photos, err := a.selectedItemPhotos(product, *item, true)
		if err != nil {
			return err
		}
		for _, photo := range photos {
			im, err := a.sourceImage(photo)
			if err != nil {
				return err
			}
			refs = append(refs, im)
		}
	} else {
		if sku := item.TemplateSnapshot.SKUReference; sku != nil {
			if _, err := a.frozenSKUPhoto(product, sku); err != nil {
				return err
			}
		}
		for _, id := range item.SourceAssetIDs {
			ph, err := core.ScanPhoto(a.DB.QueryRowContext(ctx, "SELECT "+core.PhotoColumns+" FROM assets WHERE id=? AND product_id=?", id, product.ID))
			if err != nil {
				return err
			}
			im, err := a.sourceImage(ph)
			if err != nil {
				return err
			}
			refs = append(refs, im)
		}
	}
	pixel, err := a.savedPixelCheck(*item, output)
	if err != nil {
		return err
	}
	cutout := item.Hard.Cutout
	plateUse := item.Hard.ScenePlate
	layout := item.Hard.Layout
	textChecks := item.Hard.Text
	item.Hard, err = a.hardChecks(ctx, *item, product, output, pixel)
	item.Hard.Cutout = cutout
	item.Hard.ScenePlate = plateUse
	if localTypography(*item) {
		item.Hard.Layout, item.Hard.Text = layout, textChecks
		if _, layoutErr := a.composedImage(*item); layoutErr != nil {
			return layoutErr
		}
		err = a.applyWordChecks(product, &item.Hard, item.Texts)
	}
	item.Error = ""
	if err != nil {
		item.Error = a.SafeAIError(err.Error())
	}
	item.ReviewA, err = a.reviewOnce(ctx, *item, product, set.Params, refs, output, false)
	if err != nil {
		item.Error = a.SafeAIError(err.Error())
	}
	if item.ProductMode == "photo" {
		item.ReviewB = item.ReviewA
	} else {
		item.ReviewB, err = a.reviewOnce(ctx, *item, product, set.Params, refs, output, true)
		if err != nil {
			item.Error = a.SafeAIError(err.Error())
		}
	}
	a.decide(ctx, item, set)
	a.checkSiblingComposition(ctx, item, output)
	return nil
}
func (a *Module) verifyExisting(ctx context.Context, item Item, job core.Job) error {
	output, err := a.outputImage(item)
	if err != nil {
		return err
	}
	if err = a.inspect(ctx, &item, output, job.UserID); err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, job.UserID, item.ListingID, core.CreativeRun); err != nil {
		return err
	}
	if err = saveItemResult(ctx, tx, item); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE creative_items SET human='',human_by=NULL,human_at='' WHERE id=? AND superseded=0", item.ID); err != nil {
		return err
	}
	if err = assets.MarkStale(ctx, tx, []int64{item.OutputAssetID}, false); err != nil {
		return err
	}
	if item.SetID != nil {
		if _, err = tx.ExecContext(ctx, "UPDATE creative_sets SET glanced_at='',glanced_by=NULL WHERE id=?", *item.SetID); err != nil {
			return err
		}
	}
	if err = auditTx(ctx, tx, job.UserID, "creative.verify", "creative_item", item.ID, core.Object{}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if item.Route == "auto_redraw" {
		next, err := a.replaceItem(ctx, item, job.UserID, true, strings.Join(item.RouteReasons, "；"))
		if err != nil {
			return err
		}
		return a.generateLoop(ctx, next, job)
	}
	if item.SetID != nil {
		return a.refreshSet(ctx, *item.SetID)
	}
	return nil
}
func textEditMask(item Item, key string, width, height int) (*image.Alpha, error) {
	var box []float64
	for _, check := range item.Hard.Text {
		if check.Key == key {
			box = check.Box
			break
		}
	}
	if !validBox(box) {
		return nil, problem(409, "没有这段文字的 OCR 位置，请先重跑复核或重画")
	}
	left := max(0, int((box[0]-box[2]*0.1)*float64(width)))
	top := max(0, int((box[1]-box[3]*0.1)*float64(height)))
	right := min(width, int((box[0]+box[2]*1.1)*float64(width))+1)
	bottom := min(height, int((box[1]+box[3]*1.1)*float64(height))+1)
	mask := image.NewAlpha(image.Rect(0, 0, width, height))
	for index := range mask.Pix {
		mask.Pix[index] = 255
	}
	for y := top; y < bottom; y++ {
		for x := left; x < right; x++ {
			mask.SetAlpha(x, y, color.Alpha{})
		}
	}
	return mask, nil
}
func (a *Module) retextItem(ctx context.Context, old Item, job core.Job) error {
	if localTypography(old) || job.Params["hero_copy_texts"] != nil {
		return a.retextDetailLayout(ctx, old, job)
	}
	if old.SetID != nil {
		defer func() { _ = a.refreshSet(context.WithoutCancel(ctx), *old.SetID) }()
	}
	key, text := stringValue(job.Params["key"]), stringValue(job.Params["text"])
	index := -1
	for current, expected := range old.Texts {
		if expected.Key == key {
			index = current
			break
		}
	}
	if index < 0 {
		return problem(400, "文字 key 不在这张图的 texts 中")
	}
	output, err := a.outputImage(old)
	if err != nil {
		return err
	}
	mask, err := textEditMask(old, key, output.Rect.Dx(), output.Rect.Dy())
	if err != nil {
		return err
	}
	prompt, err := a.Prompt("生图-文字.md")
	if err != nil {
		return err
	}
	product, err := a.PipelineProduct(old.ListingID)
	if err != nil {
		return err
	}
	prompt = core.FillPrompt(prompt, product.Category)
	prompt = promptSection(prompt, "提示词")
	if prompt == "" {
		return fmt.Errorf("改字提示词缺少提示词节")
	}
	oldText := old.Texts[index].Text
	for _, check := range old.Hard.Text {
		if check.Key == key {
			parts := []string{}
			for _, part := range old.Hard.OCR {
				if validBox(part.Box) && validBox(check.Box) {
					x, y := part.Box[0]+part.Box[2]/2, part.Box[1]+part.Box[3]/2
					if x >= check.Box[0] && x <= check.Box[0]+check.Box[2] && y >= check.Box[1] && y <= check.Box[1]+check.Box[3] {
						parts = append(parts, part.Text)
					}
				}
			}
			if len(parts) > 0 {
				oldText = strings.Join(parts, " ")
			}
			break
		}
	}
	hint := ""
	if old.Texts[index].Critical || critical(text) {
		hint = "Numbers and units must be exactly as given."
	}
	prompt = strings.NewReplacer("{{text}}", text, "{{old_text}}", oldText, "{{hint}}", hint).Replace(prompt)
	// 先核对编辑结果；供应商失败或文字未改成时，旧成品继续有效。
	item := old
	item.Texts = append([]ExpectedText{}, old.Texts...)
	item.Human, item.Error = "", ""
	item.Texts[index].Text = text
	item.Texts[index].Critical = item.Texts[index].Critical || critical(text)
	item.CanvasFile = old.CanvasFile
	item.Hard.Cutout = old.Hard.Cutout
	item.SourceAssetIDs = old.SourceAssetIDs
	item.ModelID = old.ModelID
	item.ModelRefIDs = old.ModelRefIDs
	item.WearType = old.WearType
	item.Prompt = prompt
	if err = a.reserve(ctx, item, job.UserID, job.ID); err != nil {
		return err
	}
	info := core.ImageInfo{}
	data, err := a.EditImageMask(core.WithImageInfo(core.WithFeature(ctx, "creative"), &info), prompt, []image.Image{output}, mask, item.TemplateSnapshot.GenSize)
	if err != nil {
		return err
	}
	item.Model, item.ModelReturned = info.Model, info.Returned
	edited, err := decodePNG(data)
	if err != nil {
		return err
	}
	for y := 0; y < output.Rect.Dy(); y++ {
		for x := 0; x < output.Rect.Dx(); x++ {
			if mask.AlphaAt(x, y).A == 255 {
				edited.SetNRGBA(x, y, output.NRGBAAt(x, y))
			}
		}
	}
	if err = a.inspect(ctx, &item, edited, job.UserID); err != nil {
		return err
	}
	for _, check := range item.Hard.Text {
		if check.Key == key && !check.Pass {
			return problem(409, "改字未通过文字核对，已保留原图；请重试或重画")
		}
	}
	if item.Hard.Error != "" {
		return problem(409, "改字结果未能完成文字核对，已保留原图")
	}
	data, err = pngBytes(edited)
	if err != nil {
		return err
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, job.UserID, item.ListingID, core.CreativeRun); err != nil {
		return err
	}
	next, err := a.replaceItemTx(ctx, tx, old, job.UserID, false, "")
	if err != nil {
		return err
	}
	item.ID, item.Attempt, item.AutoAttempt = next.ID, next.Attempt, next.AutoAttempt
	var parent int64
	if len(item.SourceAssetIDs) > 0 {
		parent = item.SourceAssetIDs[0]
	}
	op := core.Object{"item_id": item.ID, "template_key": item.TemplateKey, "template_version": item.TemplateVersion, "key": key, "text": text}
	if item.ModelID != 0 {
		op["worn"] = core.Object{"model_id": item.ModelID, "model_ref_ids": item.ModelRefIDs, "source_asset_ids": item.SourceAssetIDs}
	}
	item.OutputAssetID, err = assets.SaveOutput(ctx, tx, a.Core, assets.OutputRequest{ProductID: product.ID, ParentID: parent, PNG: data, Source: "ai_edited", Title: "AI 改字 " + item.Slot, Op: op, UserID: job.UserID})
	if err != nil {
		return err
	}
	if err = saveItemResult(ctx, tx, item); err != nil {
		return err
	}
	if err = auditTx(ctx, tx, job.UserID, "creative.retext", "creative_item", item.ID, job.Params); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if item.Route == "auto_redraw" {
		next, err := a.replaceItem(ctx, item, job.UserID, true, strings.Join(item.RouteReasons, "；"))
		if err != nil {
			return err
		}
		return a.generateLoop(ctx, next, job)
	}
	if item.SetID != nil {
		return a.refreshSet(ctx, *item.SetID)
	}
	return nil
}
