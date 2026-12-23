package creative

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"xstudio/internal/core"
	"xstudio/internal/media"
	"xstudio/internal/modules/assets"
)

var errLimit = errors.New("已达上限，等人确认")

func (a *Module) Jobs() map[string]core.JobHandler {
	return map[string]core.JobHandler{"creative.main": a.execute, "creative.detail": a.execute, "creative.item": a.execute, "creative.verify": a.execute, "creative.recommend": a.recommendExecute}
}
func (a *Module) set(ctx context.Context, id int64) (Set, error) {
	obj, err := a.one(ctx, "SELECT * FROM creative_sets WHERE id=?", id)
	if err != nil {
		return Set{}, problem(404, "出图套装不存在")
	}
	set, err := typed[Set](obj)
	if err != nil {
		return set, err
	}
	snapshot, err := a.setScene(ctx, id)
	set.Scene = sceneSummary(snapshot)
	return set, err
}
func (a *Module) item(ctx context.Context, id int64) (Item, error) {
	obj, err := a.one(ctx, "SELECT * FROM creative_items WHERE id=?", id)
	if err != nil {
		return Item{}, problem(404, "出图图片不存在")
	}
	item, err := typed[Item](obj)
	item.Scene = sceneSummary(item.SceneSnapshot)
	return item, err
}
func (a *Module) currentItems(ctx context.Context, setID int64) ([]Item, error) {
	objs, err := objects(ctx, a.DB, "SELECT * FROM creative_items WHERE set_id=? AND superseded=0 ORDER BY slot,seq,variant", setID)
	if err != nil {
		return nil, err
	}
	items, err := typed[[]Item](objs)
	for index := range items {
		items[index].Scene = sceneSummary(items[index].SceneSnapshot)
	}
	sortItems(items)
	return items, err
}
func enqueueTx(ctx context.Context, tx *sql.Tx, kind, target string, id, uid int64, params core.Object) (int64, error) {
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM jobs WHERE target_type=? AND target_id=? AND status IN ('queued','running')", target, id).Scan(&count); err != nil {
		return 0, err
	}
	if count > 0 {
		return 0, problem(409, "这个目标正在排队或处理中")
	}
	result, err := tx.ExecContext(ctx, "INSERT INTO jobs(kind,target_type,target_id,user_id,params,status,steps,created_at) VALUES(?,?,?,?,?,'queued','',?)", kind, target, id, uid, core.JS(params), core.Now())
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}
func (a *Module) reserve(ctx context.Context, item Item, uid, jobID int64) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, uid, item.ListingID, core.CreativeRun); err != nil {
		return err
	}
	if item.SetID != nil {
		result, err := tx.ExecContext(ctx, "UPDATE creative_sets SET images_used=images_used+1,status='generating',glanced_at='',glanced_by=NULL,updated_at=? WHERE id=? AND images_used<images_allowance", core.Now(), *item.SetID)
		if err != nil {
			return err
		}
		count, _ := result.RowsAffected()
		if count == 0 {
			if _, err = tx.ExecContext(ctx, "UPDATE creative_sets SET status='paused_limit',updated_at=? WHERE id=?", core.Now(), *item.SetID); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE jobs SET message=? WHERE id=?", errLimit.Error(), jobID); err != nil {
				return err
			}
			if err = auditTx(ctx, tx, uid, "creative.limit", "creative_set", *item.SetID, core.Object{}); err != nil {
				return err
			}
			if err = tx.Commit(); err != nil {
				return err
			}
			return errLimit
		}
	}
	if err = auditTx(ctx, tx, uid, "creative.generate", "creative_item", item.ID, core.Object{"attempt": item.Attempt}); err != nil {
		return err
	}
	return tx.Commit()
}
func (a *Module) execute(ctx context.Context, job core.Job) (executionErr error) {
	defer func() {
		if errors.Is(executionErr, errLimit) {
			_, _ = a.DB.ExecContext(ctx, "UPDATE jobs SET message=? WHERE id=?", errLimit.Error(), job.ID)
			executionErr = nil
		}
	}()
	ctx = core.WithAIActor(ctx, core.AIActor{UserID: job.UserID, JobID: job.ID})
	if job.TargetType == "creative_item" {
		item, err := a.item(ctx, job.TargetID)
		if err != nil {
			return err
		}
		u, err := a.authorize(ctx, job.UserID, item.ListingID, core.CreativeRun)
		if err != nil {
			return err
		}
		if item.Superseded {
			return problem(409, "图片已有新版本")
		}
		if item.SetID != nil {
			set, err := a.set(ctx, *item.SetID)
			if err != nil {
				return err
			}
			ctx = a.applySetProviders(ctx, set.Params)
		}
		if item.TemplateKey == packagingTemplate {
			if !u.Has(core.ProductView) {
				return problem(403, "当前账号无法使用包装道具")
			}
		}
		if job.Kind == "creative.verify" {
			return a.verifyExisting(ctx, item, job)
		}
		if stringValue(job.Params["operation"]) == "retext" {
			return a.retextItem(ctx, item, job)
		}
		if version := int(number(job.Params["detail_template_version"])); version > 0 {
			item, err = a.refreshNativeDetailTemplate(ctx, item)
			if err != nil {
				return err
			}
			if item.TemplateVersion != version {
				return problem(409, "模板在排队后发生变化，请重新提交重画")
			}
		}
		if job.Params["new"] != true {
			if raw := job.Params["repair_model_identity"]; raw != nil {
				repair, err := typed[brandModelRepair](raw)
				if err != nil {
					return err
				}
				product, err := a.PipelineProduct(item.ListingID)
				if err != nil {
					return err
				}
				if _, err = a.brandModelRepairInputs(ctx, u, product, item, &repair, false); err != nil {
					return err
				}
				plan := *item.TemplateSnapshot.BrandPlan
				plan.ModelDescription = repair.ModelDescription
				item.TemplateSnapshot.BrandPlan = &plan
			}
			if raw := job.Params["repair_framing"]; raw != nil {
				repair, err := typed[brandFramingRepair](raw)
				if err != nil {
					return err
				}
				product, err := a.PipelineProduct(item.ListingID)
				if err != nil {
					return err
				}
				if _, err = a.checkedBrandFramingBase(ctx, product, item, repair); err != nil {
					return err
				}
			}
			if item.TemplateKey == packagingTemplate {
				product, err := a.PipelineProduct(item.ListingID)
				if err != nil {
					return err
				}
				if _, _, err = a.packagingImages(ctx, product, item, false); err != nil {
					return err
				}
			}
			item, err = a.replaceItem(ctx, item, job.UserID, false, stringValue(job.Params["note"]))
			if err != nil {
				return err
			}
		}
		err = a.generateLoop(ctx, item, job)
		return err
	}
	if job.TargetType != "creative_set" {
		return fmt.Errorf("任务目标不正确")
	}
	set, err := a.set(ctx, job.TargetID)
	if err != nil {
		return err
	}
	if _, err = a.authorize(ctx, job.UserID, set.ListingID, core.CreativeRun); err != nil {
		return err
	}
	ctx = a.applySetProviders(ctx, set.Params)
	items, err := a.currentItems(ctx, set.ID)
	if err != nil {
		return err
	}
	kind := strings.TrimPrefix(job.Kind, "creative.")
	for _, item := range items {
		if item.TemplateSnapshot.Kind != kind || (item.OutputAssetID != 0 && item.Route != "auto_redraw") || item.Human == "discard" || contains(item.RouteReasons, "缺少素材，未生成") {
			continue
		}
		if awaitingMainGroupWearTile(item) {
			continue
		}
		if item.OutputAssetID != 0 {
			item, err = a.replaceItem(ctx, item, job.UserID, true, strings.Join(item.RouteReasons, "；"))
			if err != nil {
				return err
			}
		}
		if err = a.generateLoop(ctx, item, job); stopGeneration(ctx, err) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}
	for {
		current, readErr := a.currentItems(ctx, set.ID)
		if readErr != nil {
			return readErr
		}
		redrawn := false
		for _, candidate := range current {
			if candidate.TemplateSnapshot.Kind != kind || candidate.Route != "auto_redraw" || candidate.Human != "" {
				continue
			}
			next, replaceErr := a.replaceItem(ctx, candidate, job.UserID, true, strings.Join(candidate.RouteReasons, "；"))
			if replaceErr != nil {
				return replaceErr
			}
			if err = a.generateLoop(ctx, next, job); stopGeneration(ctx, err) {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return err
			}
			redrawn = true
		}
		if !redrawn {
			break
		}
	}
	if err = a.refreshSet(ctx, set.ID); err != nil {
		return err
	}
	if err = a.failureMessage(ctx, set.ID, kind, job.ID); err != nil {
		return err
	}
	if kind == "main" && contains(set.Parts, "detail") {
		tx, err := a.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = authorizeTx(ctx, tx, job.UserID, set.ListingID, core.CreativeRun); err != nil {
			return err
		}
		result, updateErr := tx.ExecContext(ctx, "UPDATE jobs SET status='done',progress=100,finished_at=? WHERE id=? AND status='running'", core.Now(), job.ID)
		if updateErr != nil {
			return updateErr
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			return context.Canceled
		}
		if _, err = tx.ExecContext(ctx, "UPDATE creative_sets SET status='generating',updated_at=? WHERE id=?", core.Now(), set.ID); err != nil {
			return err
		}
		if _, err = enqueueTx(ctx, tx, "creative.detail", "creative_set", set.ID, job.UserID, core.Object{}); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		a.Wake()
	}
	return nil
}
func stopGeneration(ctx context.Context, err error) bool {
	if ctx.Err() != nil || errors.Is(err, errLimit) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var status *statusError
	return errors.As(err, &status) && (status.status == 403 || status.status == 404)
}
func (a *Module) failureMessage(ctx context.Context, setID int64, kind string, jobID int64) error {
	items, err := a.currentItems(ctx, setID)
	if err != nil {
		return err
	}
	failures := []string{}
	for _, item := range items {
		if item.TemplateSnapshot.Kind != kind || item.Error == "" {
			continue
		}
		message := []rune(item.Slot + item.Variant + " " + item.Error)
		if len(message) > 60 {
			message = append(message[:59], '…')
		}
		failures = append(failures, string(message))
	}
	if len(failures) == 0 {
		return nil
	}
	_, err = a.DB.ExecContext(ctx, "UPDATE jobs SET message=? WHERE id=?", fmt.Sprintf("%d 张生成失败：%s", len(failures), strings.Join(failures, "；")), jobID)
	return err
}
func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
func (a *Module) generateLoop(ctx context.Context, item Item, job core.Job) error {
	manualNote := strings.TrimSpace(stringValue(job.Params["note"]))
	for {
		// 自动重试叠加复核问题时，仍要保留本次人工指定的构图和商品要求。
		if manualNote != "" && !strings.Contains(item.Prompt, manualNote) {
			item.Prompt = strings.TrimSpace(item.Prompt + "\n" + manualNote)
		}
		if err := a.generateOne(ctx, &item, job); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !errors.Is(err, errLimit) {
				if _, authErr := a.authorize(ctx, job.UserID, item.ListingID, core.CreativeRun); authErr != nil {
					return authErr
				}
				a.recordError(ctx, item, job.UserID, err)
			}
			return err
		}
		if item.Route != "auto_redraw" {
			if item.SetID != nil {
				return a.refreshSet(ctx, *item.SetID)
			}
			return nil
		}
		note := strings.Join(item.RouteReasons, "；")
		for _, review := range []Review{item.ReviewA, item.ReviewB} {
			for _, issue := range review.Issues {
				note += "；" + issue.Reason
			}
		}
		next, err := a.replaceItem(ctx, item, job.UserID, true, note)
		if err != nil {
			return err
		}
		item = next
	}
}
func (a *Module) recordError(ctx context.Context, item Item, uid int64, cause error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if authorizeTx(ctx, tx, uid, item.ListingID, core.CreativeRun) != nil {
		return
	}
	_, _ = tx.ExecContext(ctx, "UPDATE creative_items SET error=?,route='manual',route_reasons=? WHERE id=?", a.SafeAIError(cause.Error()), core.JS([]string{"生成失败"}), item.ID)
	if item.SetID != nil {
		_, _ = tx.ExecContext(ctx, "UPDATE creative_sets SET status='reviewing',updated_at=? WHERE id=? AND status<>'paused_limit'", core.Now(), *item.SetID)
	}
	_ = auditTx(ctx, tx, uid, "creative.failed", "creative_item", item.ID, core.Object{"error": a.SafeAIError(cause.Error())})
	_ = tx.Commit()
}
func (a *Module) checkSelectedReferences(product core.Product) error {
	ids := media.ReferenceIDs(product)
	if len(ids) == 0 {
		return nil
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return err
	}
	photos = slices.DeleteFunc(photos, func(ph core.Photo) bool { return ph.Stale })
	selected := media.References(product, photos, len(ids), false)
	if len(selected) != len(ids) {
		return problem(409, "选中的出图参考图已不可用，请重新选择原图")
	}
	for _, photo := range selected {
		if _, err := a.sourceImage(photo); err != nil {
			return problem(409, "选中的出图参考图已不可用，请重新选择原图")
		}
	}
	return nil
}

func (a *Module) selectedPhotos(product core.Product, t Template, workbench ...bool) ([]core.Photo, error) {
	if t.ProductMode == "none" {
		return []core.Photo{}, nil
	}
	photos, err := a.Photos(product.ID)
	if err != nil {
		return nil, err
	}
	photos = slices.DeleteFunc(photos, func(ph core.Photo) bool { return ph.Stale })
	selected := []core.Photo{}
	if ids := media.ReferenceIDs(product); (t.ProductMode == "redraw" || t.ProductMode == "model") && len(ids) > 0 {
		limit := 2
		strict := len(workbench) > 0 && workbench[0]
		if strict && t.ProductMode == "model" && len(ids) > limit {
			return nil, problem(409, "模特图最多使用两张指定商品原图，请减少出图参考图后重新推荐")
		}
		if strict && t.ProductMode == "redraw" {
			limit = 3
		}
		selected = media.References(product, photos, limit, false)
		if len(selected) == 0 || (strict && len(selected) != len(ids)) {
			return nil, problem(409, "选中的出图参考图已不可用，请重新选择原图")
		}
		return selected, nil
	}
	if t.Key == "workbench_detail" {
		selected = media.References(product, photos, 1, false)
		if len(selected) == 0 {
			return nil, problem(409, "缺少商品原图")
		}
		return selected, nil
	}
	codes := t.PhotoCodes
	if t.Slot == "main4" && t.ProductMode == "photo" {
		codes = []string{"C1", "C2", "C3"}
	}
	// 重画位：某个编号没有实拍时，用这个编号的 AI 补图（A1_AI 等）顶上；模特位（试戴只收实拍）、实拍原图和像素锁定位只认实拍
	aiFill := t.ProductMode == "redraw"
	for _, code := range codes {
		var pick *core.Photo
		for i, ph := range photos {
			if ph.Code == code && ph.Media != "video" && ph.Kind != "output" && ph.EnhanceCheck["pending"] != true && !media.AIMade(ph) {
				pick = &photos[i]
				break
			}
		}
		for i, ph := range photos {
			if pick != nil || !aiFill {
				break
			}
			if base, ok := media.GeneratedBase(ph.Code); ok && base == code && media.AIMade(ph) {
				pick = &photos[i]
			}
		}
		if pick != nil {
			selected = append(selected, *pick)
		}
		if len(selected) == 2 {
			break
		}
	}
	if aiFill && len(selected) > 0 && !slices.ContainsFunc(selected, func(ph core.Photo) bool { return !media.AIMade(ph) }) {
		if originals := media.References(product, photos, 1, false); len(originals) > 0 {
			selected = append(selected[:1], originals[0])
		}
	}
	if len(selected) == 0 && (t.ProductMode == "redraw" || t.ProductMode == "model") {
		selected = media.References(product, photos, 2, false)
	}
	if t.ProductMode != "none" && len(selected) == 0 {
		return nil, problem(409, fmt.Sprintf("缺少实拍参考图（%s）", photoCodeNames(product.Category, codes)))
	}
	return selected, nil
}

// 多色 SKU 可明确绑定原图编号，防止把其他颜色或合照当成该规格的商品。
func (a *Module) selectedItemPhotos(product core.Product, item Item, workbench ...bool) ([]core.Photo, error) {
	if brand := item.TemplateSnapshot.BrandPlan; brand != nil {
		if item.TemplateSnapshot.SKUReference != nil {
			return a.frozenSKUPhoto(product, item.TemplateSnapshot.SKUReference)
		}
		return a.frozenProductPhotos(product, brand.References, brand.Evidence)
	}
	if design := item.TemplateSnapshot.HeroDesign; design != nil {
		return a.heroPhotos(product, *design)
	}
	if detail := item.TemplateSnapshot.NativeDetail; detail != nil {
		return a.heroPhotos(product, HeroDesign{References: detail.References})
	}
	if visual := item.TemplateSnapshot.MainVisual; visual != nil {
		return a.heroPhotos(product, HeroDesign{References: visual.References})
	}
	if item.Slot == "sku" && item.TemplateSnapshot.SKUReference != nil {
		return a.frozenSKUPhoto(product, item.TemplateSnapshot.SKUReference)
	}
	if item.Slot == "sku" {
		if sku, ok := product.Listing["sku"].([]any); ok && item.Seq > 0 && item.Seq <= len(sku) {
			if spec, ok := sku[item.Seq-1].(map[string]any); ok {
				if code := stringValue(spec["photo_code"]); code != "" {
					photos, err := a.Photos(product.ID)
					if err != nil {
						return nil, err
					}
					for _, ph := range photos {
						if ph.Code == code && !ph.Stale && !media.AIMade(ph) {
							return []core.Photo{ph}, nil
						}
					}
					return nil, problem(409, "规格「"+stringValue(spec["name"])+"」的原图已不可用，请重新选择")
				}
			}
		}
	}
	return a.selectedPhotos(product, item.TemplateSnapshot, workbench...)
}

func (a *Module) generationPhotos(product core.Product, item Item, params Params) ([]core.Photo, error) {
	workbench := params.SelectedTemplates != nil
	photos, err := a.selectedItemPhotos(product, item, workbench)
	if err != nil {
		return nil, err
	}
	limit := 3
	if item.ProductMode == "model" || (!workbench && scenePlateSkipReason(item, params) == "") {
		limit = 2 // The model or locked plate occupies the remaining image input.
	} else if workbench && item.ProductMode == "photo" {
		limit = 1
	}
	return photos[:min(len(photos), limit)], nil
}

func lookup(root core.Object, path string) string {
	var value any
	if json.Unmarshal([]byte(core.JS(root)), &value) != nil {
		return ""
	}
	for _, key := range strings.Split(path, ".") {
		switch current := value.(type) {
		case map[string]any:
			value = current[key]
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil || index < 0 || index >= len(current) {
				return ""
			}
			value = current[index]
		default:
			return ""
		}
	}
	if value == nil {
		return ""
	}
	if _, ok := value.(map[string]any); ok {
		return core.JS(value)
	}
	if array, ok := value.([]any); ok {
		lines := []string{}
		for _, row := range array {
			if cells, ok := row.([]any); ok {
				words := []string{}
				for _, cell := range cells {
					words = append(words, stringValue(cell))
				}
				lines = append(lines, strings.Join(words, " "))
			} else {
				lines = append(lines, stringValue(row))
			}
		}
		return strings.Join(lines, "\n")
	}
	return stringValue(value)
}
func makeTexts(t Template, product core.Product, seq int, size *Size) []ExpectedText {
	out := []ExpectedText{}
	root := core.Object{"content": product.Content, "listing": product.Listing, "info": product.Info}
	if size != nil {
		root["size"] = core.Object{"label": size.Label}
	}
	for _, spec := range t.Texts {
		from := strings.ReplaceAll(spec.From, "{i}", strconv.Itoa(max(0, seq-1)))
		text := lookup(root, from)
		if strings.HasPrefix(spec.From, "literal:") {
			text = strings.TrimPrefix(spec.From, "literal:")
		}
		isCritical := spec.Critical || critical(text)
		if t.DetailLayout == nil && !isCritical && spec.Max > 0 && len([]rune(text)) > spec.Max {
			text = shortenText(text, spec.Max)
		}
		if text != "" {
			out = append(out, ExpectedText{Key: spec.Key, Text: text, Critical: isCritical})
		}
	}
	return out
}

var bracketText = regexp.MustCompile(`（[^）]*）|\([^)]*\)|【[^】]*】|\[[^\]]*\]`)

// shortenText 把装饰性文字缩到 max 个字以内：先去掉括号里的补充，再按语言缩。
// 中文款名核心词在后（锁骨链、手串），去掉夹在里面的英文规格后保留末尾；英文按单词截。
func shortenText(text string, max int) string {
	text = strings.TrimSpace(bracketText.ReplaceAllString(text, ""))
	if len([]rune(text)) <= max {
		return text
	}
	hasCJK := false
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			hasCJK = true
			break
		}
	}
	if !hasCJK {
		out := ""
		for _, word := range strings.Fields(text) {
			next := strings.TrimSpace(out + " " + word)
			if len([]rune(next)) > max {
				break
			}
			out = next
		}
		if out == "" {
			out = string([]rune(text)[:max])
		}
		return out
	}
	kept := []string{}
	for _, word := range strings.Fields(text) {
		ascii := true
		for _, r := range word {
			if r > unicode.MaxASCII {
				ascii = false
				break
			}
		}
		if !ascii {
			kept = append(kept, word)
		}
	}
	runes := []rune(strings.Join(kept, ""))
	if len(runes) > max {
		runes = runes[len(runes)-max:]
	}
	return string(runes)
}

// 文案快照不依赖提示词文件或生图服务，新建套装时即可冻结。
func (a *Module) prepareItemTexts(item *Item, product core.Product, params Params) (string, error) {
	t := item.TemplateSnapshot
	if t.HeroDesign != nil {
		return "", nil
	}
	if t.DetailLayout != nil && t.DetailLayout.TextsFrozen {
		return "", nil
	}
	sizes := expectedSizes(*item, params)
	var currentSize *Size
	if len(sizes) == 1 {
		currentSize = &sizes[0]
	}
	if len(item.Texts) == 0 && (t.DetailLayout == nil || !t.DetailLayout.TextsFrozen) {
		item.Texts = makeTexts(t, product, item.Seq, currentSize)
	}
	if t.Key == "workbench_spec" {
		if label := knownSizeLabel(product, params); label != "" {
			item.Texts = []ExpectedText{{Key: "size", Text: "尺寸：" + label, Critical: true}}
		}
	}
	if t.Key == "detail_care" {
		// 没有售后/保养正文时，字面量标题也不能单独出现。
		item.Texts = slices.DeleteFunc(item.Texts, func(text ExpectedText) bool {
			return (text.Key == "care_title" && lookup(core.Object{"content": product.Content}, "content.care") == "") || (text.Key == "service_title" && lookup(core.Object{"content": product.Content}, "content.service") == "")
		})
	}
	about := ""
	if item.Slot == "d9" && (t.DetailLayout == nil || !t.DetailLayout.TextsFrozen) {
		if err := a.DB.QueryRow("SELECT about_text FROM creative_shop_settings WHERE shop_id=?", product.ShopID).Scan(&about); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if strings.TrimSpace(about) != "" {
			texts := []ExpectedText{}
			for _, text := range item.Texts {
				isAbout := text.Key == "about" || text.Key == "about_text"
				for _, spec := range t.Texts {
					if spec.Key == text.Key && strings.HasPrefix(spec.From, "content.about") {
						isAbout = true
					}
				}
				if !isAbout {
					texts = append(texts, text)
				}
			}
			item.Texts = append(texts, ExpectedText{Key: "about", Text: about, Critical: critical(about)})
		}
	}
	if item.SizeCompare && len(sizes) == 1 {
		label := fmt.Sprintf("%gmm", sizes[0].MM)
		found := false
		for _, spec := range t.Texts {
			if spec.From == "size.label" {
				found = true
			}
		}
		for index := range item.Texts {
			if item.Texts[index].Key == "size_mm" {
				item.Texts[index].Text = label
				found = true
			}
		}
		if !found {
			item.Texts = append(item.Texts, ExpectedText{Key: "size_mm", Text: label, Critical: true})
		}
	}
	if item.Slot == "sku" && item.TemplateSnapshot.SKUReference != nil {
		name := item.TemplateSnapshot.SKUReference.Name
		found := false
		for i := range item.Texts {
			if item.Texts[i].Key == "sku_name" {
				item.Texts[i].Text = name
				item.Texts[i].Critical = item.Texts[i].Critical || critical(name)
				found = true
				break
			}
		}
		if !found {
			item.Texts = append(item.Texts, ExpectedText{Key: "sku_name", Text: name, Critical: critical(name)})
		}
	} else if item.Slot == "sku" {
		if sku, ok := product.Listing["sku"].([]any); ok && item.Seq > 0 && item.Seq <= len(sku) {
			if spec, ok := sku[item.Seq-1].(map[string]any); ok {
				found := false
				for _, text := range item.Texts {
					if text.Key == "sku_name" {
						found = true
					}
				}
				if !found {
					item.Texts = append(item.Texts, ExpectedText{Key: "sku_name", Text: stringValue(spec["name"]), Critical: critical(stringValue(spec["name"]))})
				}
			}
		}
	}
	return about, nil
}

func (a *Module) generationPrompt(item *Item, product core.Product, params Params) (string, error) {
	t := item.TemplateSnapshot
	if t.BrandPlan != nil && t.BrandPlan.Protected == "" {
		prompt := brandImagePrompt(*item)
		if t.BrandPlan.Evidence {
			return prompt, nil
		}
		rules, err := a.Prompt("生图-品牌画面.md")
		if err != nil {
			return "", err
		}
		return prompt + "\n\n" + rules, nil
	}
	if t.NativeDetail != nil {
		return nativeDetailPrompt(*item), nil
	}
	if nativeBrandHero(*item) {
		return nativeBrandPrompt(*item, params.Note), nil
	}
	if t.MainVisual != nil {
		return mainGroupPrompt(*item), nil
	}
	if item.ProductMode == "photo" {
		if !composedDetail(*item) {
			item.Texts = []ExpectedText{}
		}
		return "实拍原图，仅裁切和缩放", nil
	}
	name := "生图-主图.md"
	if t.Kind == "detail" {
		name = "生图-详情.md"
	}
	wrapper, err := a.Prompt(name)
	if err != nil {
		return "", err
	}
	sizes := expectedSizes(*item, params)
	var currentSize *Size
	if len(sizes) == 1 {
		currentSize = &sizes[0]
	}
	about, err := a.prepareItemTexts(item, product, params)
	if err != nil {
		return "", err
	}
	textLines := []string{}
	for _, text := range item.Texts {
		if !localTypography(*item) {
			textLines = append(textLines, fmt.Sprintf("【%s】“%s”", text.Key, text.Text))
		}
	}
	modelDescription := ""
	if item.ModelID != 0 {
		_ = a.DB.QueryRow("SELECT description FROM shop_models WHERE id=?", item.ModelID).Scan(&modelDescription)
	}
	color := stringValue(product.Info["color"])
	if t.SKUReference != nil {
		color = t.SKUReference.Name
	}
	values := map[string]string{"款名": product.Name, "商品": productFacts(product), "尺寸": core.JS(sizes), "颜色": color, "品类": product.Category.Name, "文字": strings.Join(textLines, " / "), "模特": modelDescription, "佩戴位置": itemPlacement(*item, product), "i": strconv.Itoa(max(1, item.Seq)), "问题": item.Prompt}
	values["英文名"] = stringValue(product.Content["nameEn"])
	if !heroOverridesScene(*item) {
		values["场景"], values["穿搭"] = scenePrompts(item.SceneSnapshot)
	}
	values["一句话"] = stringValue(product.Content["oneLiner"])
	if currentSize != nil {
		values["尺寸"] = fmt.Sprintf("%gmm（%s）", currentSize.MM, currentSize.Label)
	}
	mainDoc := wrapper
	if t.Kind == "detail" {
		mainDoc, err = a.Prompt("生图-主图.md")
		if err != nil {
			return "", err
		}
	}
	common := promptSection(wrapper, "通用要求")
	mode := promptSection(mainDoc, item.ProductMode)
	if common == "" || mode == "" {
		return "", fmt.Errorf("生图提示词缺少通用要求或商品模式：%s", item.ProductMode)
	}
	if t.Kind == "main" && len(textLines) > 0 {
		common = strings.ReplaceAll(common, "No text, no logo, no watermark, no border, no collage unless this prompt explicitly asks for text.", "Text is allowed only as explicitly specified below.")
	}
	sections := []string{common, mode, t.Prompt}
	if composedDetail(*item) {
		sections = []string{common, mode, detailImagePrompt(t)}
	}
	scale, _ := beadScale(product)
	if section := promptSection(mainDoc, "比例"); section != "" && scale != "" && (item.ProductMode == "model" || item.ProductMode == "redraw") {
		sections = append(sections, strings.ReplaceAll(section, "{比例}", scale))
	}
	if t.Kind == "detail" && len(textLines) == 0 {
		// 模板版式里写了标题条，没有文案时模型会自己编字，这里明确不要
		sections = append(sections, "This image has no text. Leave the area the layout reserves for text as plain background: no title band, no characters, no letters, no numbers, no placeholder text.")
	} else if t.Kind == "detail" {
		sections = append(sections, promptSection(wrapper, "图上的字"))
	} else if len(textLines) > 0 {
		sections = append(sections, "Render the following Chinese text exactly, character by character, no extra characters, no typos, crisp and legible: {文字}")
	}
	if item.Prompt != "" {
		sections = append(sections, promptSection(mainDoc, "上一次的问题"))
	}
	prompt := core.FillPrompt(strings.Join(sections, "\n\n"), product.Category)
	if strings.TrimSpace(about) != "" && !composedDetail(*item) {
		prompt = aboutPrompt(prompt, product.Category, about)
	}
	for key, value := range values {
		prompt = strings.ReplaceAll(prompt, "{"+key+"}", value)
	}
	prompt += "\n" + params.Note
	brief := media.ImageBrief(product)
	if design := t.HeroDesign; design != nil {
		brief = design.Brief
	}
	if packaging := t.PackagingReference; packaging != nil {
		brief = packaging.Brief
	}
	if design := t.HeroDesign; design != nil && design.Display != "" {
		if brief != "" {
			prompt += "\nRecorded target product and visible structure: " + brief + ". The recorded brief describes the whole product range; follow the shot's visible target colors for this photograph."
		}
	} else if brief != "" {
		prompt += "\nTarget product selection and known structure (applies to every reference): " + brief + ". When several colors or products appear, use only the specified target. Never mix variants."
	} else if t.SKUReference == nil {
		prompt += "\nIf several color variants appear together, preserve the visible group and its original colors; do not merge variants or arbitrarily recolor them."
	}
	if item.Slot == "sku" {
		name := ""
		if t.SKUReference != nil {
			name = t.SKUReference.Name
		} else if sku, ok := product.Listing["sku"].([]any); ok && item.Seq > 0 && item.Seq <= len(sku) {
			if spec, ok := sku[item.Seq-1].(map[string]any); ok {
				name = stringValue(spec["name"])
			}
		}
		if name != "" {
			prompt += "\nThis is a SINGLE SKU image for: " + name + ". Select only the product in this exact visible color from the bound product reference, preserving its construction and the piece count of one unit. Any other colors in the reference are context only. This target takes priority over product-range descriptions or scene colors. Never recolor another variant or include multiple colors."
		}
	}
	if t.Inferred {
		prompt += "\nThis is an AI product visualization, not a photographed measurement or authenticity proof. Unseen structure may only follow supplied descriptions; never fabricate hallmarks, microscopic evidence, rulers or measurement scales."
		if item.Slot == "main3" || item.Slot == "d3" {
			prompt += " Final framing for this slot: a tightly cropped MACRO DETAIL, with one actually visible surface or connection filling 70–90% of the frame and extending beyond the image edges. Do not show a small complete product, a complete pair or the full color assortment. Range and group instructions describe overview slots only; this detail crop takes priority. Preserve visible surface imperfections without inventing microscopic texture. No text."
		}
	}
	if item.Variant == "B" {
		prompt += "\nThis is an alternative version B: use a clearly different camera angle and composition from version A while keeping the same style."
		if item.ProductMode == "redraw" && len(item.SourceAssetIDs) == 1 {
			prompt += "\nShow the product from a different angle than variant A."
		}
	}
	if item.SizeCompare {
		prompt += "\n多尺寸对比：所有图使用同一模特同一侧，构图距离固定，按本图尺寸真实还原。耳饰统一左耳，腕饰统一左腕，戒指统一左手中指，项链统一正面角度。"
	}
	if shot := shotPrompt(*item); shot != "" {
		prompt += "\nFinal shot requirement (takes priority over generic crop instructions above): " + shot
	}
	if heroOverridesScene(*item) {
		prompt += "\nFor this hero image, the chosen photography concept controls composition, background, camera and light. Ignore conflicting set-wide scene and styling notes. Actual product identity, color and structure always follow the recorded product and original photos."
	} else if values["场景"] != "" || values["穿搭"] != "" {
		setting := values["场景"]
		if item.ProductMode == "model" {
			setting = values["穿搭"]
		}
		if item.ProductMode != "none" {
			prompt += "\nSelected scene (background, wardrobe and light take priority over decorative template defaults): " + setting + ". Preserve the product's real color and natural skin tone. Shot framing takes priority over a generic scene camera distance. Explicit user changes in this request take priority over scene defaults."
		}
	}
	if localTypography(*item) {
		prompt += "\nFinal output is a photograph ONLY. All titles, labels, specifications, branding and page typography are added separately by HTML. Ignore any earlier instruction to render lettering. Do not draw text, numbers, placeholder characters, title bands, comparison tables, badges or decorative page borders. Preserve only real markings already present in locked source photographs; never invent measurement or authenticity evidence."
	}
	if packaging := t.PackagingReference; packaging != nil {
		if packaging.Geometry != nil {
			prompt += "\nThis packaging illustration uses a locked procedural 3D model. Reference 1 will be the fixed model scene; all following references show the actual target product. Add the product only inside the designated empty product region. Preserve the entire model and background outside that region. Do not redraw the model, add contents, logos, labels, accessories or gifts. Product display size is composition only, not a measurement or package-fit claim. The local layout labels this as an AI illustration. Confirmed model: " + core.JS(packaging.Geometry)
		} else {
			prompt += "\nFinal packaging illustration requirements take precedence: the LAST reference is the sole packaging prop (" + packaging.Name + "). Its recorded appearance is: " + packaging.Description + ". All preceding references show the actual target product only. Place the exact product beside the supplied packaging. Preserve the prop's silhouette, structure, color and finish. Do not add logos, text, extra props, accessories or gifts. Do not invent box interiors, dimensions, package contents or what a customer will receive. The local layout labels this as an AI illustration."
		}
	}
	for _, text := range item.Texts {
		if localTypography(*item) {
			break
		}
		if text.Critical || critical(text.Text) {
			prompt += "\nNumbers and units must be exactly as given."
			break
		}
	}
	return prompt, nil
}
func (a *Module) imageContext(ctx context.Context, item Item, info *core.ImageInfo) (context.Context, error) {
	ctx = core.WithFeature(ctx, "creative")
	if item.AutoAttempt > 0 && item.SetID != nil {
		var previousModel string
		var previousAutoAttempt int
		err := a.DB.QueryRowContext(ctx, `SELECT model,auto_attempt FROM creative_items WHERE set_id=? AND slot=? AND seq=? AND variant=? AND attempt<? ORDER BY attempt DESC,id DESC LIMIT 1`, *item.SetID, item.Slot, item.Seq, item.Variant, item.Attempt).Scan(&previousModel, &previousAutoAttempt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		primary, alternate := a.ImageModels(ctx)
		if err == nil && item.AutoAttempt > previousAutoAttempt && previousModel == primary && alternate != "" {
			ctx = core.WithImageModel(ctx, alternate)
		}
	}
	return core.WithImageInfo(ctx, info), nil
}

func (a *Module) applySetProviders(ctx context.Context, params Params) context.Context {
	if params.AIProvider != "" {
		ctx = core.WithImageProvider(ctx, params.AIProvider)
		if params.TextAIProvider == "" && params.AIProvider == "codex" {
			ctx = core.WithTextProvider(ctx, "codex")
		}
	}
	if params.TextAIProvider != "" {
		ctx = core.WithTextProvider(ctx, params.TextAIProvider)
	}
	return ctx
}

func (a *Module) ensureWorkbenchProviders(ctx context.Context) context.Context {
	if !core.HasExplicitImageProvider(ctx) {
		ctx = core.WithImageProvider(ctx, a.WorkbenchImageProvider())
	}
	if !core.HasExplicitTextProvider(ctx) {
		ctx = core.WithTextProvider(ctx, a.WorkbenchTextProvider())
	}
	return ctx
}

func (a *Module) generateOne(ctx context.Context, item *Item, job core.Job) error {
	uid := job.UserID
	u, err := a.authorize(ctx, uid, item.ListingID, core.CreativeRun)
	if err != nil {
		return err
	}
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
	}
	t := item.TemplateSnapshot
	if t.NativeDetail != nil || t.BrandPlan != nil {
		ctx = a.ensureWorkbenchProviders(ctx)
	}
	if t.MainVisual != nil && t.MainVisual.ReuseItemID > 0 {
		return a.saveMainGroupReuse(ctx, product, item, uid)
	}
	repairBrand, repairPost := job.Params["repair_brand"] == true, job.Params["repair_post"] == true
	wearTile := awaitingMainGroupWearTile(*item) && job.Params["wear_image"] != nil
	var photos []core.Photo
	refs := []image.Image{}
	item.SourceAssetIDs = []int64{}
	if item.TemplateKey == packagingTemplate {
		if !u.Has(core.ProductView) {
			return problem(403, "当前账号无法使用包装道具")
		}
		ctx = a.ensureWorkbenchProviders(ctx)
		refs, item.SourceAssetIDs, err = a.packagingImages(ctx, product, *item, false)
	} else {
		photos, err = a.generationPhotos(product, *item, set.Params)
	}
	if err != nil {
		return err
	}
	photos = variantPhotos(*item, photos)
	var mask *image.Alpha
	var cutout *CutoutCheck
	cutoutErrors := []string{}
	for _, ph := range photos {
		im, err := a.sourceImage(ph)
		if err != nil {
			return err
		}
		if item.ProductMode == "pixel_lock" && t.LockShape != "rect" {
			var mode string
			mask, mode = a.ProductMask(ctx, nrgba(im))
			if err = ctx.Err(); err != nil {
				return err
			}
			coverage := maskCoverage(mask)
			if !trustedCutout(mode, coverage) {
				algorithm := "rembg"
				if mode == "fallback" {
					algorithm = "兜底算法"
				}
				cutoutErrors = append(cutoutErrors, fmt.Sprintf("%s 识别出的商品区域占画面 %.1f%%（%s）", photoCodeNames(product.Category, []string{ph.Code}), coverage*100, algorithm))
				continue
			}
			cutout = &CutoutCheck{Mode: mode, Coverage: coverage, Code: ph.Code}
		}
		refs = append(refs, im)
		item.SourceAssetIDs = append(item.SourceAssetIDs, ph.ID)
		if item.ProductMode == "pixel_lock" {
			break
		}
	}
	if item.ProductMode == "pixel_lock" && len(refs) == 0 {
		return fmt.Errorf("抠图失败：%s，请配置 REMBG_URL 或补拍背景干净的白底实拍", strings.Join(cutoutErrors, "；"))
	}
	if item.TemplateKey == "detail_variants" && t.DetailLayout != nil {
		for _, source := range t.DetailLayout.Variants {
			item.SourceAssetIDs = append(item.SourceAssetIDs, source.AssetID)
		}
	}
	if item.ProductMode == "model" {
		if item.ModelID == 0 {
			seq := item.Seq
			if item.SizeCompare {
				seq = 1
			}
			item.ModelID, err = a.configuredModel(ctx, product, t, seq)
		}
		if err != nil {
			return err
		}
		if item.SizeCompare && item.SetID != nil {
			var fixedID int64
			if a.DB.QueryRowContext(ctx, "SELECT model_id FROM creative_items WHERE set_id=? AND slot=? AND superseded=0 AND model_id>0 ORDER BY seq LIMIT 1", *item.SetID, item.Slot).Scan(&fixedID) == nil {
				item.ModelID = fixedID
			}
		}
		if item.TemplateSnapshot.Photography == nil {
			item.WearType = wearType(stringValue(product.Info["style"]))
		}
	}
	bodyPart := ""
	if item.ProductMode == "model" {
		bodyPart, err = resolveBodyPart(t.Wear, item.WearType)
		if err != nil {
			return err
		}
	}
	prompt, err := a.generationPrompt(item, product, set.Params)
	if err != nil {
		return err
	}
	var plateEdit *scenePlateEdit
	var plateUse *ScenePlateUse
	if set.Params.SelectedTemplates != nil && len(refs) > 2 && scenePlateSkipReason(*item, set.Params) == "" {
		plateUse = &ScenePlateUse{Reason: "已使用三张指定商品原图，本图沿用场景描述"}
	} else {
		plateEdit, plateUse, err = a.prepareScenePlate(*item, set.Params)
	}
	if err != nil {
		return err
	}
	if t.PackagingReference != nil && t.PackagingReference.Geometry != nil {
		plateEdit, err = a.packagingGeometryCanvas(*item)
		if err != nil {
			return err
		}
	}
	if plateEdit != nil {
		prompt += plateEdit.prompt()
		// Legacy main templates can acquire on-image text after selecting sources.
		// Keep the final request within the plate plus two product inputs.
		if t.PackagingReference == nil || t.PackagingReference.Geometry == nil {
			refs = refs[:min(2, len(refs))]
			item.SourceAssetIDs = item.SourceAssetIDs[:min(2, len(item.SourceAssetIDs))]
		}
	}
	item.Prompt = prompt
	styleLimit := 3 - len(refs)
	if item.ProductMode == "pixel_lock" {
		styleLimit = 2
	}
	if item.ProductMode == "model" {
		styleLimit = 2 - len(refs)
	}
	if item.ProductMode == "photo" {
		styleLimit = 0
	}
	if plateEdit != nil || (composedDetail(*item) && item.ProductMode == "none") {
		styleLimit = 0 // 定场图 + 最多两张商品图，不再混入其他风格参考。
	}
	if t.PackagingReference != nil {
		styleLimit = 0 // Packaging remains the final image input and the only prop reference.
	}
	if heroOverridesScene(*item) {
		styleLimit = 0 // The selected concept replaces scene/style images on this item only.
	}
	if t.MainVisual != nil || t.NativeDetail != nil || t.BrandPlan != nil {
		styleLimit = 0
	}
	styles := []image.Image{}
	sceneLimit := styleLimit
	if set.Params.SelectedTemplates != nil && len(t.StyleRefs) > 0 {
		sceneLimit-- // Keep a configured template style even when a scene also supplies images.
	}
	for _, path := range sceneStylePaths(item.SceneSnapshot, item.ProductMode) {
		if len(styles) >= sceneLimit {
			break
		}
		base, err := filepath.Abs(filepath.Join(a.Cfg.DataDir, "scenes"))
		if err != nil {
			return err
		}
		name, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		im, err := loadImage(base, filepath.ToSlash(name))
		if err != nil {
			return fmt.Errorf("读取场景参考失败：%w", err)
		}
		styles = append(styles, im)
	}
	for _, name := range t.StyleRefs {
		if len(styles) >= styleLimit {
			break
		}
		im, err := loadImage(filepath.Join(a.Cfg.TemplateDir, "生图模板"), name)
		if err != nil {
			return fmt.Errorf("读取风格参考失败：%w", err)
		}
		styles = append(styles, im)
	}
	aiRefs := append(append([]image.Image{}, refs...), styles...)
	if nativeBrandHero(*item) {
		brand := t.HeroDesign.Brand
		if brand.ShopID != product.ShopID || len(refs) == 0 || len(refs) > 2 {
			return problem(409, "冻结店标或商品参考不适用于当前店铺")
		}
		brandImage, err := a.frozenHeroBrand(ctx, brand)
		if err != nil {
			return err
		}
		aiRefs = append(append([]image.Image{}, refs...), brandImage)
		if style := t.HeroDesign.StyleReference; style != nil {
			if len(refs) != 1 {
				return problem(409, "品牌首图使用风格参考时只支持一张商品原图")
			}
			styleImage, hash, err := a.heroStyleImage(ctx, product.ShopID, style.RefID)
			if err != nil {
				return err
			}
			if hash != style.SHA256 {
				return problem(409, "冻结的静物风格参考图已变化，请重新创建套图")
			}
			aiRefs = append(aiRefs, styleImage)
		}
	} else if b := t.BrandPlan; b != nil && b.Protected == "" {
		if !b.Evidence && b.Brand != nil {
			if b.Brand.ShopID != product.ShopID {
				return problem(409, "冻结的品牌标识不属于当前店铺")
			}
			logo, err := a.frozenHeroBrand(ctx, b.Brand)
			if err != nil {
				return err
			}
			styles = []image.Image{logo}
			aiRefs = append(aiRefs, logo)
		}
	} else if detail := t.NativeDetail; detail != nil {
		if detail.Brand == nil || detail.Brand.ShopID != product.ShopID || len(refs) != 1 {
			return problem(409, "冻结的详情商品原图或简标不可用")
		}
		logo, err := a.frozenHeroBrand(ctx, detail.Brand)
		if err != nil {
			return err
		}
		styles = []image.Image{logo}
		aiRefs = append(aiRefs, logo)
		style, err := a.nativeDetailStyle(ctx, u, product, *item)
		if err != nil {
			return err
		}
		if style != nil {
			aiRefs = append(aiRefs, style)
			if item.ProductMode == "model" {
				item.ModelRefIDs = []int64{detail.ModelRefID}
			}
		}
	} else if visual := t.MainVisual; visual != nil {
		if visual.Brand == nil || visual.Brand.ShopID != product.ShopID || len(refs) != 1 {
			return problem(409, "冻结的主图组商品原图或简标不可用")
		}
		logo, err := a.frozenHeroBrand(ctx, visual.Brand)
		if err != nil {
			return err
		}
		styles = []image.Image{logo} // The worn path places this after the fixed model reference.
		aiRefs = append(aiRefs, logo)
		if wearTile {
			aiRefs, err = a.mainGroupWearTileInputs(ctx, product, item, job, refs[0])
			if err != nil {
				return err
			}
			prompt = mainGroupWearTilePrompt(*item)
			item.Prompt = prompt
		} else if repairBrand || repairPost {
			previous, err := a.mainGroupRepairInput(ctx, product, item, job)
			if err != nil {
				return err
			}
			if repairPost {
				aiRefs = []image.Image{previous, refs[0], logo}
				prompt = mainGroupPostRepairPrompt(*item)
			} else {
				aiRefs = []image.Image{previous, logo, refs[0]}
				prompt = mainGroupLogoRepairPrompt(*item)
			}
			item.Prompt = prompt
		}
	}
	var framingRepair *brandFramingRepair
	if raw := job.Params["repair_framing"]; raw != nil {
		repair, err := typed[brandFramingRepair](raw)
		if err != nil {
			return err
		}
		base, err := a.checkedBrandFramingBase(ctx, product, *item, repair)
		if err != nil {
			return err
		}
		index := slices.Index(item.SourceAssetIDs, repair.SourceAssetID)
		if index < 0 || index >= len(refs) {
			return problem(409, "冻结的取景修正商品原图不可用")
		}
		aiRefs = append([]image.Image{base, refs[index]}, styles...)
		prompt = brandFramingRepairPrompt(prompt, repair)
		item.Prompt = prompt
		framingRepair = &repair
	}
	var modelRepair *brandModelRepair
	if raw := job.Params["repair_model_identity"]; raw != nil {
		repair, err := typed[brandModelRepair](raw)
		if err != nil {
			return err
		}
		aiRefs, err = a.brandModelRepairInputs(ctx, u, product, *item, &repair, true)
		if err != nil {
			return err
		}
		prompt = brandModelRepairPrompt(*item, repair)
		item.Prompt = prompt
		item.ModelRefIDs = []int64{repair.ReferenceID}
		modelRepair = &repair
	}
	width, height := imageSize(t.GenSize)
	info := core.ImageInfo{}
	featureCtx, err := a.imageContext(ctx, *item, &info)
	if err != nil {
		return err
	}
	pixel := PixelCheck{Pass: true}
	var output *image.NRGBA
	var data []byte
	op := core.Object{"item_id": item.ID, "template_key": t.Key, "template_version": t.Version, "prompt_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))}
	if t.BrandPlan != nil {
		op["brand_plan"] = t.BrandPlan
	}
	if t.NativeDetail != nil {
		op["native_detail"] = t.NativeDetail
	}
	if t.MainVisual != nil {
		op["main_visual"] = t.MainVisual
	}
	if repairBrand {
		op["brand_repair"] = core.Object{"item_id": job.TargetID, "asset_id": job.Params["repair_asset_id"], "sha256": job.Params["repair_sha256"]}
	}
	if repairPost {
		op["post_repair"] = core.Object{"item_id": job.TargetID, "asset_id": job.Params["repair_asset_id"], "sha256": job.Params["repair_sha256"]}
	}
	if framingRepair != nil {
		op["framing_repair"] = framingRepair
	}
	if modelRepair != nil {
		op["model_identity_repair"] = modelRepair
		op["worn"] = core.Object{"model_id": item.ModelID, "model_ref_ids": item.ModelRefIDs, "source_asset_ids": item.SourceAssetIDs}
	}
	if wearTile {
		op["wear_tile"] = core.Object{"base": t.MainVisual.WearTileBase, "wear_illustration": job.Params["wear_image"], "model_id": item.ModelID, "model_ref_ids": item.ModelRefIDs}
	}
	if nativeBrandHero(*item) {
		op["hero_brand"] = t.HeroDesign.Brand
		if style := t.HeroDesign.StyleReference; style != nil {
			op["hero_style_reference"] = style
		}
	}
	if t.PackagingReference != nil {
		op["packaging_reference"] = t.PackagingReference
	}
	if item.TemplateKey == "detail_variants" && t.DetailLayout != nil {
		op["variant_sources"] = t.DetailLayout.Variants
	}
	if plateUse != nil {
		op["scene_plate"] = scenePlateOp(plateUse, *item)
	}
	if !(composedDetail(*item) && item.ProductMode == "none") && !(t.BrandPlan != nil && t.BrandPlan.Evidence) {
		if err = a.reserve(ctx, *item, uid, job.ID); err != nil {
			return err
		}
	}
	switch item.ProductMode {
	case "pixel_lock":
		src := nrgba(refs[0])
		if t.LockShape == "rect" {
			mask = image.NewAlpha(src.Rect)
			draw.Draw(mask, mask.Rect, image.NewUniform(color.Alpha{A: 255}), image.Point{}, draw.Src)
		}
		canvas, alpha, err := lockCanvas(src, mask, t.ProductBox, width, height, t.LockShape)
		if err != nil {
			return err
		}
		name := fmt.Sprintf("AI出图/canvas-%d.png", item.ID)
		item.CanvasFile = name
		for suffix, im := range map[string]image.Image{"": canvas, "-mask": alpha, "-source": src, "-source-mask": mask} {
			if err = writePNG(a.ListingDir(item.ListingID), strings.TrimSuffix(name, ".png")+suffix+".png", im); err != nil {
				return err
			}
		}
		maskedRefs := []image.Image{canvas}
		for _, style := range styles {
			if len(maskedRefs) >= 3 {
				break
			}
			maskedRefs = append(maskedRefs, style)
		}
		data, err = a.EditImageMask(featureCtx, prompt, maskedRefs, alpha, t.GenSize)
		if err != nil {
			return err
		}
		generated, decodeErr := decodePNG(data)
		if decodeErr != nil {
			return decodeErr
		}
		output = pasteLocked(generated, canvas, alpha)
		pixel = pixelCheck(output, canvas, alpha)
	case "model":
		if modelRepair != nil || repairPost || wearTile || (t.NativeDetail != nil && t.NativeDetail.StyleReference != nil) {
			data, err = a.EditImageSize(featureCtx, prompt, aiRefs, t.GenSize)
			break
		}
		worn := assets.WornRequest{UserID: uid, ModelID: item.ModelID, ProductID: product.ID, SourceAssets: item.SourceAssetIDs, BodyPart: bodyPart, Framing: wearShot(*item).Framing, Size: t.GenSize, Prompt: prompt, StyleRefs: styles}
		if t.MainVisual != nil {
			worn.ReferenceID = t.MainVisual.ModelRefID
		}
		if t.NativeDetail != nil {
			worn.ReferenceID = t.NativeDetail.ModelRefID
		}
		if t.BrandPlan != nil {
			worn.ReferenceID = t.BrandPlan.ModelRefID
			if freeBrandImage(*item) {
				worn.FrozenComposition = true
				worn.Prompt = worn.GenerationPrompt()
				item.Prompt = worn.Prompt
				op["prompt_sha256"] = fmt.Sprintf("%x", sha256.Sum256([]byte(worn.Prompt)))
			}
		}
		data, opWorn, err := assets.GenerateWorn(featureCtx, a.Core, worn)
		if err != nil {
			return err
		}
		item.ModelRefIDs, _ = typed[[]int64](opWorn["model_ref_ids"])
		op["worn"] = opWorn
		output, err = decodePNG(data)
		if err != nil {
			return err
		}
	case "redraw":
		if plateEdit == nil {
			data, err = a.EditImageSize(featureCtx, prompt, aiRefs, t.GenSize)
			break
		}
		item.CanvasFile = fmt.Sprintf("AI出图/scene-%d.png", item.ID)
		if err = writePNG(a.ListingDir(item.ListingID), item.CanvasFile, plateEdit.canvas); err != nil {
			return err
		}
		if err = writePNG(a.ListingDir(item.ListingID), strings.TrimSuffix(item.CanvasFile, ".png")+"-mask.png", plateEdit.mask); err != nil {
			return err
		}
		productRefs := refs
		if t.PackagingReference != nil && t.PackagingReference.Geometry != nil {
			productRefs = refs[:len(refs)-1]
		}
		plateRefs := append([]image.Image{plateEdit.canvas}, productRefs...)
		data, err = a.EditImageMask(featureCtx, prompt, plateRefs, plateEdit.mask, t.GenSize)
		if err != nil {
			return err
		}
		generated, decodeErr := decodePNG(data)
		if decodeErr != nil {
			return decodeErr
		}
		output, err = plateEdit.restore(generated)
		if err != nil {
			return err
		}
		pixel = sceneBackgroundCheck(output, plateEdit.canvas, plateEdit.mask)
	case "none":
		if composedDetail(*item) {
			output = image.NewNRGBA(image.Rect(0, 0, width, height))
			draw.Draw(output, output.Rect, image.White, image.Point{}, draw.Src)
		} else {
			data, err = a.GenerateImage(featureCtx, prompt, t.GenSize, styles...)
		}
	case "photo":
		output = nrgba(refs[0])
		if t.BrandPlan == nil || !t.BrandPlan.Evidence {
			output = resizeCrop(output, width, height)
		}
	default:
		return fmt.Errorf("商品模式不正确")
	}
	if err != nil {
		return err
	}
	if output == nil {
		output, err = decodePNG(data)
		if err != nil {
			return err
		}
	}
	item.Model, item.ModelReturned = info.Model, info.Returned
	if _, err = a.authorize(ctx, uid, item.ListingID, core.CreativeRun); err != nil {
		return err
	}
	hard, hardErr := a.hardChecks(ctx, *item, product, output, pixel)
	hard.Cutout = cutout
	hard.ScenePlate = plateUse
	if localTypography(*item) {
		layout, checks, err := a.composeDetail(ctx, *item, output)
		if err != nil {
			return err
		}
		hard.Layout, hard.Text = layout, checks
		err = a.applyWordChecks(product, &hard, item.Texts)
		if err != nil {
			return err
		}
	}
	item.Hard = hard
	if hardErr != nil {
		item.Error = a.SafeAIError(hardErr.Error())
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
	if item.SetID == nil && item.Route == "auto_redraw" {
		item.Route = "manual"
	}
	data, err = pngBytes(output)
	if err != nil {
		return err
	}
	source := "ai_generated"
	if item.ProductMode == "pixel_lock" || item.ProductMode == "photo" || repairBrand || repairPost || wearTile || modelRepair != nil {
		source = "ai_edited"
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, uid, item.ListingID, core.CreativeRun); err != nil {
		return err
	}
	var current bool
	if err = tx.QueryRowContext(ctx, "SELECT superseded FROM creative_items WHERE id=?", item.ID).Scan(&current); err != nil {
		return err
	}
	if current {
		return problem(409, "图片已有新版本")
	}
	var parent int64
	if len(item.SourceAssetIDs) > 0 {
		parent = item.SourceAssetIDs[0]
	}
	title := "AI " + item.Slot + item.Variant
	if t.PackagingReference != nil {
		title = packagingLabel
	}
	item.OutputAssetID, err = assets.SaveOutput(ctx, tx, a.Core, assets.OutputRequest{ProductID: product.ID, ParentID: parent, PNG: data, Source: source, Title: title, Op: op, UserID: uid})
	if err != nil {
		return err
	}
	if err = saveItemResult(ctx, tx, *item); err != nil {
		return err
	}
	if err = auditTx(ctx, tx, uid, "creative.output", "creative_item", item.ID, core.Object{"asset_id": item.OutputAssetID, "route": item.Route}); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if item.SizeCompare && item.SetID != nil {
		if err = a.compareSizes(ctx, *item.SetID, uid); err != nil {
			return err
		}
		*item, err = a.item(ctx, item.ID)
		return err
	}
	return nil
}
func decodePNG(data []byte) (*image.NRGBA, error) {
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return nrgba(im), nil
}
func saveItemResult(ctx context.Context, tx *sql.Tx, item Item) error {
	_, err := tx.ExecContext(ctx, `UPDATE creative_items SET source_asset_ids=?,model_id=?,model_ref_ids=?,wear_type=?,prompt=?,texts=?,output_asset_id=?,canvas_file=?,hard=?,review_a=?,review_b=?,route=?,route_reasons=?,risk=?,error=?,model=?,model_returned=? WHERE id=?`, core.JS(item.SourceAssetIDs), item.ModelID, core.JS(item.ModelRefIDs), item.WearType, item.Prompt, core.JS(item.Texts), item.OutputAssetID, item.CanvasFile, core.JS(item.Hard), core.JS(item.ReviewA), core.JS(item.ReviewB), item.Route, core.JS(item.RouteReasons), item.Risk, item.Error, item.Model, item.ModelReturned, item.ID)
	return err
}
func (a *Module) replaceItem(ctx context.Context, old Item, uid int64, automatic bool, note string) (Item, error) {
	if old.SetID != nil {
		set, err := a.set(ctx, *old.SetID)
		if err != nil {
			return Item{}, err
		}
		if set.ImagesUsed >= set.ImagesAllowance {
			_, _ = a.DB.ExecContext(ctx, "UPDATE creative_sets SET status='paused_limit' WHERE id=?", set.ID)
			return Item{}, errLimit
		}
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return Item{}, err
	}
	defer tx.Rollback()
	next, err := a.replaceItemTx(ctx, tx, old, uid, automatic, note)
	if err != nil {
		return Item{}, err
	}
	return next, tx.Commit()
}

func (a *Module) replaceItemTx(ctx context.Context, tx *sql.Tx, old Item, uid int64, automatic bool, note string) (Item, error) {
	if err := authorizeTx(ctx, tx, uid, old.ListingID, core.CreativeRun); err != nil {
		return Item{}, err
	}
	result, err := tx.ExecContext(ctx, "UPDATE creative_items SET superseded=1 WHERE id=? AND superseded=0", old.ID)
	if err != nil {
		return Item{}, err
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return Item{}, problem(409, "图片已有新版本")
	}
	if err = assets.MarkStale(ctx, tx, []int64{old.OutputAssetID}, true); err != nil {
		return Item{}, err
	}
	next := old
	next.ID = 0
	next.Attempt++
	if automatic {
		next.AutoAttempt++
	}
	next.Prompt = note
	next.OutputAssetID = 0
	next.Model = ""
	next.ModelReturned = ""
	next.CanvasFile = ""
	next.Hard = Hard{}
	next.ReviewA = Review{}
	next.ReviewB = Review{}
	next.Route = "pending"
	next.RouteReasons = []string{}
	next.Human = ""
	next.Error = ""
	next.CreatedBy = uid
	id, err := insertItem(ctx, tx, next)
	if err != nil {
		return Item{}, err
	}
	next.ID = id
	if old.SetID != nil {
		_, err = tx.ExecContext(ctx, "UPDATE creative_sets SET glanced_at='',glanced_by=NULL,status='generating',hero_b_item_id=CASE WHEN hero_b_item_id=? THEN ? ELSE hero_b_item_id END,updated_at=? WHERE id=?", old.ID, id, core.Now(), *old.SetID)
		if err != nil {
			return Item{}, err
		}
	}
	if err = auditTx(ctx, tx, uid, "creative.redraw", "creative_item", id, core.Object{"previous_id": old.ID, "automatic": automatic, "note": note}); err != nil {
		return Item{}, err
	}
	return next, nil
}
func insertItem(ctx context.Context, tx *sql.Tx, item Item) (int64, error) {
	if item.Route == "" {
		item.Route = "pending"
	}
	if item.RouteReasons == nil {
		item.RouteReasons = []string{}
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO creative_items(set_id,listing_id,slot,seq,template_key,template_version,template_snapshot,attempt,auto_attempt,variant,product_mode,prompt,texts,size_compare,created_by,created_at,error,route,route_reasons,scene_snapshot,model_id,wear_type) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, item.SetID, item.ListingID, item.Slot, item.Seq, item.TemplateKey, item.TemplateVersion, core.JS(item.TemplateSnapshot), item.Attempt, item.AutoAttempt, item.Variant, item.ProductMode, item.Prompt, core.JS(item.Texts), item.SizeCompare, item.CreatedBy, core.Now(), item.Error, item.Route, core.JS(item.RouteReasons), core.JS(item.SceneSnapshot), item.ModelID, item.WearType)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}
func (a *Module) refreshSet(ctx context.Context, id int64) error {
	set, err := a.set(ctx, id)
	if err != nil {
		return err
	}
	if set.Status == "paused_limit" {
		return nil
	}
	items, err := a.currentItems(ctx, id)
	if err != nil {
		return err
	}
	status := "ready"
	for _, item := range items {
		if item.OutputAssetID == 0 || item.Human == "discard" || !hardPass(item.Hard) || (item.Route != "auto_pass" && item.Human != "pass") {
			status = "reviewing"
			break
		}
	}
	_, err = a.DB.ExecContext(ctx, "UPDATE creative_sets SET status=?,updated_at=? WHERE id=?", status, core.Now(), id)
	return err
}
func (a *Module) compareSizes(ctx context.Context, setID, uid int64) error {
	set, err := a.set(ctx, setID)
	if err != nil {
		return err
	}
	items, err := a.currentItems(ctx, setID)
	if err != nil {
		return err
	}
	siblings := []Item{}
	for _, item := range items {
		if item.SizeCompare && item.OutputAssetID != 0 {
			siblings = append(siblings, item)
		}
	}
	tolerance := number(a.settings()["size_compare_tolerance"])
	for _, item := range siblings {
		changed := false
		for _, other := range siblings {
			if item.ID == other.ID || item.Seq > len(set.Params.Sizes) || other.Seq > len(set.Params.Sizes) {
				continue
			}
			expected := set.Params.Sizes[item.Seq-1].MM / set.Params.Sizes[other.Seq-1].MM
			for _, pair := range [][2]*Review{{&item.ReviewA, &other.ReviewA}, {&item.ReviewB, &other.ReviewB}} {
				if len(pair[0].SizeMM) == 1 && len(pair[1].SizeMM) == 1 && pair[1].SizeMM[0] > 0 && ratioDeviation(pair[0].SizeMM[0]/pair[1].SizeMM[0]/expected) > tolerance {
					pair[0].Checks["size"] = "fail"
					changed = true
				}
			}
		}
		if changed {
			a.decide(ctx, &item, set)
			item.RouteReasons = append(item.RouteReasons, "多尺寸图比例偏差超出上限")
			item.Human = ""
			tx, err := a.DB.BeginTx(ctx, nil)
			if err != nil {
				return err
			}
			if err = authorizeTx(ctx, tx, uid, item.ListingID, core.CreativeRun); err == nil {
				err = saveItemResult(ctx, tx, item)
			}
			if err == nil {
				_, err = tx.ExecContext(ctx, "UPDATE creative_items SET human='',human_by=NULL,human_at='' WHERE id=?", item.ID)
			}
			if err == nil {
				err = assets.MarkStale(ctx, tx, []int64{item.OutputAssetID}, false)
			}
			if err == nil {
				_, err = tx.ExecContext(ctx, "UPDATE creative_sets SET glanced_at='',glanced_by=NULL WHERE id=?", setID)
			}
			if err == nil {
				err = auditTx(ctx, tx, uid, "creative.size_compare", "creative_item", item.ID, core.Object{})
			}
			if err == nil {
				err = tx.Commit()
			} else {
				_ = tx.Rollback()
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}
func ratioDeviation(value float64) float64 {
	if value <= 0 {
		return 1
	}
	return max(value, 1/value) - 1
}
func alphaImage(im *image.NRGBA) *image.Alpha {
	alpha := image.NewAlpha(im.Rect)
	for y := 0; y < im.Rect.Dy(); y++ {
		for x := 0; x < im.Rect.Dx(); x++ {
			alpha.SetAlpha(x, y, color.Alpha{A: im.NRGBAAt(x, y).A})
		}
	}
	return alpha
}
