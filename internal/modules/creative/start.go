package creative

import (
	"context"
	"slices"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/modules/scenes"
)

type StartResult struct {
	SetID   int64
	JobID   int64
	Missing []Missing
}

type missingError struct {
	Items []Missing
}

func (e *missingError) Error() string {
	messages := make([]string, 0, len(e.Items))
	for _, item := range e.Items {
		messages = append(messages, item.Label+"："+item.Reason)
	}
	return strings.Join(messages, "；")
}

type createDetail struct {
	Parts  []string `json:"parts"`
	Params Params   `json:"params"`
	Source string   `json:"source,omitempty"`
}

func StartSet(ctx context.Context, c *core.Core, listingID, userID int64, parts []string, params Params) (StartResult, error) {
	return New(c).startSet(ctx, listingID, userID, parts, params, "pipeline")
}

func (a *Module) startSet(ctx context.Context, listingID, userID int64, parts []string, params Params, source string) (StartResult, error) {
	if err := a.ValidateProviderRef(params.AIProvider); err != nil {
		return StartResult{}, problem(400, err.Error())
	}
	if err := a.ValidateProviderRef(params.TextAIProvider); err != nil {
		return StartResult{}, problem(400, err.Error())
	}
	applyWorkbenchProvider := func() {
		if params.AIProvider == "" {
			params.AIProvider = a.WorkbenchImageProvider()
		}
		if params.TextAIProvider == "" {
			if tp := a.WorkbenchTextProvider(); tp != "codex" || params.AIProvider != "codex" {
				params.TextAIProvider = tp
			}
		}
	}
	if params.MainGroup != nil {
		if !slices.Equal(parts, []string{"main"}) || len(params.SelectedTemplates) == 0 {
			return StartResult{}, problem(400, "请选择浅色画册的主图位置")
		}
		if err := validateMainGroupDemo(params.MainGroup.Demo); err != nil {
			return StartResult{}, err
		}
		applyWorkbenchProvider()
		params.HeroConcept = "ivory_editorial"
	}
	if params.DetailGroup != nil {
		if params.MainGroup != nil || !slices.Equal(parts, []string{"detail"}) || len(params.SelectedTemplates) == 0 || params.RecommendationID != 0 {
			return StartResult{}, problem(400, "请选择浅色画册的详情位置")
		}
		if err := validateMainGroupDemo(params.DetailGroup.Demo); err != nil {
			return StartResult{}, err
		}
		applyWorkbenchProvider()
	}
	for _, key := range params.SelectedTemplates {
		if strings.HasPrefix(key, "workbench_") {
			applyWorkbenchProvider()
			break
		}
	}
	if params.RecommendationID != 0 {
		applyWorkbenchProvider()
		if len(params.SelectedTemplates) == 0 {
			return StartResult{}, problem(400, "请选择内容模板")
		}
	}
	if params.HeroConcept != "" && params.HeroConcept != heroScene {
		if !validHeroConcept(params.HeroConcept) {
			return StartResult{}, problem(400, "首图摄影风格不正确")
		}
		if params.HeroB != nil && *params.HeroB {
			return StartResult{}, problem(400, "选择首图摄影风格时只能生成一张首图")
		}
		applyWorkbenchProvider()
		disabled := false
		params.HeroB = &disabled
	}
	params.ExportSettings = nil
	params.Skipped = nil // 跳过清单只由本次预检生成，不能由请求伪造。
	if len(parts) == 0 || len(parts) > 2 {
		return StartResult{}, problem(400, "请选择 main 或 detail")
	}
	seen := map[string]bool{}
	for _, part := range parts {
		if !slices.Contains([]string{"main", "detail"}, part) || seen[part] {
			return StartResult{}, problem(400, "出图部分不正确或重复")
		}
		seen[part] = true
	}
	if params.SceneID < 0 {
		return StartResult{}, problem(400, "场景编号不正确")
	}
	if len(params.Sizes) > 40 || len([]rune(params.Note)) > 4000 {
		return StartResult{}, problem(400, "尺寸数量或补充要求过长")
	}
	for _, size := range params.Sizes {
		if size.MM <= 0 {
			return StartResult{}, problem(400, "尺寸必须大于 0")
		}
	}
	product, err := a.PipelineProduct(listingID)
	if err != nil {
		return StartResult{}, err
	}
	if _, err = a.authorize(ctx, userID, listingID, core.CreativeRun); err != nil {
		return StartResult{}, err
	}
	if err = a.checkSelectedReferences(product); err != nil {
		return StartResult{}, err
	}
	var recommendation *recommendationRecord
	if params.RecommendationID != 0 {
		if err = a.validateRecommendation(ctx, listingID, params.RecommendationID, params.SelectedTemplates); err != nil {
			return StartResult{}, err
		}
		recommendation, err = a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE listing_id=? AND id=?", listingID, params.RecommendationID)
		if err != nil || recommendation == nil {
			return StartResult{}, problem(409, "内容方案不存在，请重新推荐")
		}
		if recommendation.BrandContext != nil && (params.MainGroup != nil || params.DetailGroup != nil || params.HeroCopy != nil ||
			params.HeroB != nil && *params.HeroB || params.HeroConcept != "" || params.HeroLayout != "" || params.HeroStyle != "" ||
			params.HeroColor != "" || params.HeroSourceAssetID != 0 || params.HeroStyleRefID != 0 || params.SceneID != 0 ||
			len(params.Sizes) > 0 || strings.TrimSpace(params.Note) != "" || params.UseScenePlate != nil) {
			return StartResult{}, problem(400, "品牌内容方案的画面要求请先在方案中保存")
		}
	}
	if params.SelectedTemplates != nil && params.HeroB == nil {
		disabled := false
		params.HeroB = &disabled
	}
	if params.SceneID == 0 {
		plan, planErr := a.EffectivePlan(ctx, product.ID)
		if planErr != nil {
			return StartResult{}, planErr
		}
		if plan.Effective.SceneID != nil {
			params.SceneID = *plan.Effective.SceneID
		}
	}
	var scene scenes.Snapshot
	if params.SelectedTemplates != nil {
		scene, err = a.workbenchScene(ctx, product, params.SceneID)
	} else {
		scene, err = scenes.Resolve(ctx, a.DB, listingID, params.SceneID)
	}
	if err != nil {
		return StartResult{}, problem(400, err.Error())
	}

	if source == "pipeline" {
		// 一键出图重复跑时，上一套还在生成就不再开新的一套
		var active int
		if err = a.DB.QueryRowContext(ctx, `SELECT count(*) FROM jobs j JOIN creative_sets s ON j.target_type='creative_set' AND j.target_id=s.id WHERE s.listing_id=? AND j.status IN ('queued','running')`, listingID).Scan(&active); err != nil {
			return StartResult{}, err
		}
		if active > 0 {
			return StartResult{}, problem(409, "这款已有一套 AI 出图在生成，等它跑完再出图")
		}
	}
	if params.SelectedTemplates != nil {
		settings, settingsErr := a.shopSettings(ctx, product.ShopID)
		if settingsErr != nil {
			return StartResult{}, settingsErr
		}
		if params.MainGroup != nil && len(settings.MainRatios) == 0 {
			settings.MainRatios = []string{"1x1"}
		}
		params.ExportSettings = &settings
	}
	templates, err := a.selectTemplates(ctx, product, parts, params)
	if err != nil {
		return StartResult{}, err
	}
	if slices.ContainsFunc(templates, nativeDetailTemplate) {
		applyWorkbenchProvider()
	}
	if params.DetailGroup != nil {
		if slices.ContainsFunc(templates, func(t Template) bool { return !nativeDetailTemplate(t) }) {
			return StartResult{}, problem(400, "详情组只支持已选的原生画册详情模板")
		}
		if params.DetailGroup.Demo != nil && !slices.ContainsFunc(templates, func(t Template) bool { return t.Slot == "d8" }) {
			return StartResult{}, problem(400, "使用演示信息时请选择材质与保障图位")
		}
	}
	if params.ExportSettings != nil {
		freezeMainRatios(templates, params.ExportSettings.MainRatios)
	}
	if params.MainGroup != nil {
		for i := range templates {
			templates[i].Count, templates[i].SizeCompare = 1, false
		}
	}
	keys := map[string]string{}
	for _, template := range templates {
		keys[template.Slot] = template.Key
	}
	allowance := int(number(a.settings()["max_images_per_listing"]))
	planned := planItems(0, listingID, userID, templates, params, product)
	if len(planned) == 0 {
		return StartResult{}, problem(409, "所选内容没有可生成的图片")
	}
	var missing []Missing
	if params.MainGroup != nil {
		plan, planErr := a.EffectivePlan(ctx, product.ID)
		if planErr != nil {
			return StartResult{}, planErr
		}
		missing, err = a.prepareMainGroup(ctx, product, plan.Effective, planned, params, scene)
		for _, item := range planned {
			keys[item.Slot] = item.TemplateKey
		}
	} else if recommendation != nil && recommendation.BrandContext != nil {
		missing, err = a.applyBrandRecommendation(ctx, product, recommendation, planned, params)
	} else {
		missing, err = a.prepareSetItems(ctx, product, planned, &params, scene)
	}
	if err != nil {
		return StartResult{}, err
	}
	if len(missing) > 0 && (!params.SkipMissing || len(missing) == len(planned)) {
		return StartResult{}, &missingError{Items: missing}
	}
	if params.SkipMissing && len(missing) > 0 {
		params.Skipped = missing
		available := []Item{}
		keys = map[string]string{}
		for _, item := range planned {
			if contains(item.RouteReasons, "缺少素材，未生成") {
				continue
			}
			available = append(available, item)
			keys[item.Slot] = item.TemplateKey
		}
		planned = available
	}
	if params.RecommendationID != 0 {
		if err = a.validateRecommendation(ctx, listingID, params.RecommendationID, nil); err != nil {
			return StartResult{}, err
		}
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return StartResult{}, err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, userID, listingID, core.CreativeRun); err != nil {
		return StartResult{}, err
	}
	if recommendation != nil {
		var latest int64
		if err = tx.QueryRowContext(ctx, "SELECT id FROM creative_recommendations WHERE listing_id=? ORDER BY id DESC LIMIT 1", listingID).Scan(&latest); err != nil {
			return StartResult{}, err
		}
		if latest != recommendation.ID {
			return StartResult{}, problem(409, "内容方案已更新，请重新确认后生成")
		}
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0)+1 FROM creative_sets WHERE listing_id=?", listingID).Scan(&version); err != nil {
		return StartResult{}, err
	}
	inserted, err := tx.ExecContext(ctx, `INSERT INTO creative_sets(listing_id,version,status,template_keys,params,parts,images_allowance,created_by,created_at,updated_at) VALUES(?,?,'generating',?,?,?,?,?,?,?)`, listingID, version, core.JS(keys), core.JS(params), core.JS(parts), allowance, userID, core.Now(), core.Now())
	if err != nil {
		return StartResult{}, err
	}
	id, _ := inserted.LastInsertId()
	for _, item := range planned {
		item.SetID = &id
		itemID, err := insertItem(ctx, tx, item)
		if err != nil {
			return StartResult{}, err
		}
		if item.Variant == "B" {
			if _, err = tx.ExecContext(ctx, "UPDATE creative_sets SET hero_b_item_id=? WHERE id=?", itemID, id); err != nil {
				return StartResult{}, err
			}
		}
	}
	kind := "creative.detail"
	if contains(parts, "main") {
		kind = "creative.main"
	}
	jobID, err := enqueueTx(ctx, tx, kind, "creative_set", id, userID, core.Object{})
	if err != nil {
		return StartResult{}, err
	}
	if err = auditTx(ctx, tx, userID, "creative.create", "creative_set", id, createDetail{Parts: parts, Params: params, Source: source}); err != nil {
		return StartResult{}, err
	}
	if err = tx.Commit(); err != nil {
		return StartResult{}, err
	}
	a.Wake()
	return StartResult{SetID: id, JobID: jobID, Missing: missing}, nil
}

func (a *Module) prepareSetItems(ctx context.Context, product core.Product, items []Item, params *Params, scene scenes.Snapshot, brandMode ...bool) ([]Missing, error) {
	if params.SelectedTemplates != nil {
		if err := a.prepareSKU(product, items); err != nil {
			return nil, err
		}
	}
	if err := a.adaptDetailItems(product, items, *params); err != nil {
		return nil, err
	}
	for i := range items {
		items[i].SceneSnapshot = scene
	}
	preparePhotography(product, items)
	if params.SelectedTemplates != nil {
		detailOrder := map[string]int{}
		for _, key := range params.SelectedTemplates {
			if slices.ContainsFunc(items, func(item Item) bool { return item.TemplateKey == key && item.TemplateSnapshot.Kind == "detail" }) {
				detailOrder[key] = (len(detailOrder) + 1) * 10
			}
		}
		for i := range items {
			items[i].TemplateSnapshot.DisplayOrder = detailOrder[items[i].TemplateKey]
			if items[i].TemplateSnapshot.Kind == "main" {
				if _, err := a.prepareItemTexts(&items[i], product, *params); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(brandMode) > 0 && brandMode[0] {
		if err := a.prepareBrandTexts(ctx, product, items, *params); err != nil {
			return nil, err
		}
	} else {
		if err := a.prepareHeroDesign(product, items, params); err != nil {
			return nil, err
		}
		if err := a.prepareDetailLayouts(ctx, product, items, *params); err != nil {
			return nil, err
		}
	}
	return a.preflight(ctx, product, items, *params)
}
