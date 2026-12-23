package creative

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/media"
	"xstudio/internal/modules/scenes"
)

type recommendationVariant struct {
	Name           string  `json:"name"`
	Available      bool    `json:"available"`
	Missing        string  `json:"missing"`
	SourceAssetIDs []int64 `json:"source_asset_ids"`
}
type recommendationItem struct {
	Images          []RecommendationImage   `json:"images,omitempty"`
	Texts           []ExpectedText          `json:"texts,omitempty"`
	Demo            bool                    `json:"demo,omitempty"`
	ReuseItemID     int64                   `json:"reuse_item_id,omitempty"`
	PackagingSource string                  `json:"packaging_source,omitempty"`
	Group           string                  `json:"group"`
	TotalCount      int                     `json:"total_count"`
	Variants        []recommendationVariant `json:"variants"`
	TemplateSource  string                  `json:"template_source"`
	TemplateKey     string                  `json:"template_key"`
	Slot            string                  `json:"slot"`
	Name            string                  `json:"name"`
	Purpose         string                  `json:"purpose"`
	ProductMode     string                  `json:"product_mode"`
	Count           int                     `json:"count"`
	SourceAssetIDs  []int64                 `json:"source_asset_ids"`
	Available       bool                    `json:"available"`
	Missing         string                  `json:"missing"`
	Recommended     bool                    `json:"recommended"`
	Reason          string                  `json:"reason"`
}
type recommendationRecord struct {
	BrandContext *BrandPlanContext    `json:"brand_context,omitempty"`
	ID           int64                `json:"id"`
	ListingID    int64                `json:"listing_id"`
	JobID        int64                `json:"job_id"`
	Status       string               `json:"status"`
	Items        []recommendationItem `json:"items"`
	Error        string               `json:"error"`
	CreatedAt    string               `json:"created_at"`
	UpdatedAt    string               `json:"updated_at"`
}

func (a *Module) recommendationSnapshot(ctx context.Context, lid int64, brandContexts ...*BrandPlanContext) (core.Product, []Template, string, error) {
	p, err := a.PipelineProduct(lid)
	if err != nil {
		return p, nil, "", err
	}
	if err = a.checkSelectedReferences(p); err != nil {
		return p, nil, "", err
	}
	photos, err := a.Photos(p.ID)
	if err != nil {
		return p, nil, "", err
	}
	refs := media.References(p, slices.DeleteFunc(slices.Clone(photos), func(ph core.Photo) bool { return ph.Stale }), 8, false)
	if len(refs) == 0 {
		return p, nil, "", problem(409, "请先添加商品原图")
	}
	root, err := os.OpenRoot(a.Dir(p.ID))
	if err != nil {
		return p, nil, "", problem(409, "商品原图不可用")
	}
	defer root.Close()
	images := []core.Object{}
	for _, ph := range photos {
		if ph.Media == "video" || ph.Kind == "output" || ph.Stale || media.AIMade(ph) {
			continue
		}
		data, e := root.ReadFile(ph.File)
		if e != nil {
			images = append(images, core.Object{"photo": ph, "missing": true})
			continue
		}
		sum := sha256.Sum256(data)
		entry := core.Object{"photo": ph, "hash": hex.EncodeToString(sum[:])}
		if ph.HasVerifiedEnhancement() {
			enhanced, readErr := root.ReadFile(ph.EnhancedFile)
			if readErr != nil {
				entry["enhanced_missing"] = true
			} else {
				digest := sha256.Sum256(enhanced)
				entry["enhanced_hash"] = hex.EncodeToString(digest[:])
			}
		}
		images = append(images, entry)
	}
	templates, _, err := a.workbenchTemplates(ctx, p, true)
	if err != nil {
		return p, nil, "", err
	}

	plan, err := a.EffectivePlan(ctx, p.ID)
	if err != nil {
		return p, nil, "", err
	}
	shopSettings, err := a.shopSettings(ctx, p.ShopID)
	if err != nil && err != sql.ErrNoRows {
		return p, nil, "", err
	}
	brand, err := a.activeHeroBrand(ctx, p.ShopID)
	if err != nil {
		return p, nil, "", err
	}
	if len(brandContexts) > 0 {
		*brandContexts[0] = BrandPlanContext{Version: brandPlanVersion, Brand: brand, Style: shopSettings.BrandStyle,
			Facts: productFacts(p), Brief: media.ImageBrief(p)}
	}
	shop, err := a.recommendationShop(ctx, p)
	if err != nil {
		return p, nil, "", err
	}
	productFacts := core.Object{"id": p.ID, "name": p.Name, "category": p.Category, "info": p.Info, "content": p.Content, "listing": p.Listing, "shop_id": p.ShopID}
	var sceneID int64
	if plan.Effective.SceneID != nil {
		sceneID = *plan.Effective.SceneID
	}
	scene, err := a.workbenchScene(ctx, p, sceneID)
	if err != nil {
		return p, nil, "", err
	}
	layout := plan.Effective.DetailLayout
	if layout == "" {
		layout, err = a.ShopDetailTemplate(ctx, p.ShopID, p.Category)
		if err != nil {
			return p, nil, "", err
		}
	}
	input := core.Object{"product": productFacts, "photos": images, "templates": templates, "plan": plan.Effective, "shop_settings": shopSettings, "shop": shop, "scene": scene, "detail_layout": layout, "brand": brand, "brand_plan_version": brandPlanVersion}
	modelIDs := map[int64]bool{}
	for _, id := range shopSettings.Models {
		modelIDs[id] = id > 0
	}
	for _, ids := range plan.Effective.Models {
		for _, id := range ids {
			modelIDs[id] = id > 0
		}
	}
	if len(modelIDs) > 0 {
		modelRefs, err := objects(ctx, a.DB, `SELECT r.id,r.model_id,r.file,r.body_part,m.archived,m.cover_reference_id,m.description
			FROM model_references r JOIN shop_models m ON m.id=r.model_id
			WHERE (m.shop_id=? OR m.shop_id IS NULL) AND r.deleted_at='' ORDER BY r.model_id,r.id`, p.ShopID)
		if err != nil {
			return p, nil, "", err
		}
		input["model_references"] = slices.DeleteFunc(modelRefs, func(row core.Object) bool {
			return !modelIDs[int64(number(row["model_id"]))]
		})
	}
	if id := plan.Effective.PackagingPropID; id != nil && *id > 0 {
		ref, _, err := a.packagingReference(ctx, p, *id, false)
		if err != nil {
			if status, ok := err.(*statusError); !ok || status.status != 409 {
				return p, nil, "", err
			}
			input["packaging"] = err.Error()
		} else {
			input["packaging"] = ref
		}
	}
	copyBlocks := map[string]any{}
	for kind, id := range plan.Effective.CopyBlocks {
		if id > 0 {
			block, err := a.ResolveCopyBlock(ctx, id, p.ShopID, kind, p.Category.Key)
			if err != nil {
				copyBlocks[kind] = err.Error()
			} else {
				copyBlocks[kind] = block
			}
		}
	}
	input["copy_blocks"] = copyBlocks
	hash := sha256.Sum256([]byte(core.JS(input)))
	return p, templates, hex.EncodeToString(hash[:]), nil
}
func (a *Module) recommendation(ctx context.Context, query string, args ...any) (*recommendationRecord, error) {
	obj, err := a.one(ctx, query, args...)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v, err := typed[recommendationRecord](obj)
	if err != nil {
		return nil, err
	}
	if v.Status == "queued" || v.Status == "running" {
		var jobStatus string
		err = a.DB.QueryRowContext(ctx, "SELECT status FROM jobs WHERE id=?", v.JobID).Scan(&jobStatus)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		if jobStatus == "queued" || jobStatus == "running" {
			v.Status = jobStatus
		} else {
			v.Status = "failed"
			v.Error = "推荐任务已中断，请重新推荐"
		}
	}
	return &v, nil
}
func (a *Module) recommendationResponse(ctx context.Context, lid int64, rev string) (core.Object, error) {
	last, err := a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE listing_id=? ORDER BY id DESC LIMIT 1", lid)
	if err != nil {
		return nil, err
	}
	previous, err := a.recommendation(ctx, "SELECT * FROM creative_recommendations WHERE listing_id=? AND status='done' ORDER BY id DESC LIMIT 1", lid)
	if err != nil {
		return nil, err
	}
	stale := false
	if last != nil {
		var stored string
		if err := a.DB.QueryRowContext(ctx, "SELECT revision FROM creative_recommendations WHERE id=?", last.ID).Scan(&stored); err != nil {
			return nil, err
		}
		stale = stored != rev
	}
	product, err := a.PipelineProduct(lid)
	if err != nil {
		return nil, err
	}
	theme, err := a.workbenchTheme(ctx, product)
	if err != nil {
		return nil, err
	}
	brand, err := a.activeHeroBrand(ctx, product.ShopID)
	if err != nil {
		return nil, err
	}
	settings, err := a.shopSettings(ctx, product.ShopID)
	if err != nil {
		return nil, err
	}
	out := core.Object{"recommendation": last, "revision": rev, "stale": stale, "theme": theme, "adaptive": true,
		"hero_brand": brand, "brand_style": settings.BrandStyle, "hero_copy_facts": productHeroCopyFacts(product, heroColors(product)),
	}
	if previous != nil && (last == nil || previous.ID != last.ID) {
		out["previous_success"] = previous
	}
	return out, nil
}
func (a *Module) contentPlanGet(w http.ResponseWriter, r *http.Request) {
	lid := core.ID(r, "id")
	if !a.listingScope(w, r, lid) {
		return
	}
	_, _, rev, err := a.recommendationSnapshot(r.Context(), lid)
	if err != nil {
		if status, ok := err.(*statusError); !ok || status.status != 409 || (status.message != "请先添加商品原图" && status.message != "商品原图不可用" && status.message != "选中的出图参考图已不可用，请重新选择原图") {
			fail(w, err)
			return
		}
		rev = ""
	}
	out, err := a.recommendationResponse(r.Context(), lid, rev)
	if err != nil {
		fail(w, err)
		return
	}
	product, err := a.PipelineProduct(lid)
	if err != nil {
		fail(w, err)
		return
	}
	group, err := a.mainGroupPreview(r.Context(), product, r.URL.Query().Get("demo") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	if group != nil {
		out["main_group"] = group
	}
	details, err := a.detailGroupPreview(r.Context(), product, r.URL.Query().Get("detail_demo") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	if details != nil {
		out["detail_group"] = details
	}
	core.WriteJSON(w, 200, out)
}
func (a *Module) contentPlanPost(w http.ResponseWriter, r *http.Request) {
	ctx, lid, uid := r.Context(), core.ID(r, "id"), core.CurrentUser(r).ID
	if !a.listingScope(w, r, lid) {
		return
	}
	var brandContext BrandPlanContext
	_, _, rev, err := a.recommendationSnapshot(ctx, lid, &brandContext)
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
	var id, jobID int64
	var activeRevision string
	err = tx.QueryRowContext(ctx, "SELECT c.id,c.job_id,c.revision FROM creative_recommendations c JOIN jobs j ON j.id=c.job_id WHERE c.listing_id=? AND c.status IN ('queued','running') AND j.status IN ('queued','running') ORDER BY c.id DESC LIMIT 1", lid).Scan(&id, &jobID, &activeRevision)
	if err == nil && activeRevision != rev {
		fail(w, problem(409, "推荐进行中，完成后重新推荐"))
		return
	}
	if err == sql.ErrNoRows {
		now := core.Now()
		var result sql.Result
		result, err = tx.ExecContext(ctx, "INSERT INTO creative_recommendations(listing_id,revision,status,brand_context,created_at,updated_at) VALUES(?,?,'queued',?,?,?)", lid, rev, core.JS(brandContext), now, now)
		if err == nil {
			id, _ = result.LastInsertId()
			jobID, err = enqueueTx(ctx, tx, "creative.recommend", "creative_recommendation", id, uid, core.Object{})
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE creative_recommendations SET job_id=? WHERE id=?", jobID, id)
		}
		if err == nil {
			err = auditTx(ctx, tx, uid, "creative.recommend", "listing", lid, core.Object{"recommendation_id": id})
		}
	}
	if err != nil {
		fail(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, err)
		return
	}
	a.Wake()
	out, err := a.recommendationResponse(ctx, lid, rev)
	if err != nil {
		fail(w, err)
		return
	}
	out["job_id"] = jobID
	core.WriteJSON(w, 202, out)
}
func (a *Module) recommendExecute(ctx context.Context, job core.Job) (retErr error) {
	var lid int64
	var revision string
	var rawBrand string
	if err := a.DB.QueryRowContext(ctx, "SELECT listing_id,revision,brand_context FROM creative_recommendations WHERE id=?", job.TargetID).Scan(&lid, &revision, &rawBrand); err != nil {
		return err
	}
	defer func() {
		if retErr != nil {
			_, _ = a.DB.ExecContext(context.Background(), "UPDATE creative_recommendations SET status='failed',error=?,updated_at=? WHERE id=?", a.SafeAIError(retErr.Error()), core.Now(), job.TargetID)
		}
	}()
	if _, err := a.authorize(ctx, job.UserID, lid, core.CreativeRun); err != nil {
		return err
	}
	if _, err := a.DB.ExecContext(ctx, "UPDATE creative_recommendations SET status='running',updated_at=? WHERE id=?", core.Now(), job.TargetID); err != nil {
		return err
	}
	product, _, rev, err := a.recommendationSnapshot(ctx, lid)
	if err != nil {
		return err
	}
	if rev != revision {
		return problem(409, "商品资料已变更，请重新推荐")
	}
	var brand *BrandPlanContext
	if err = json.Unmarshal([]byte(rawBrand), &brand); err != nil {
		return err
	}
	items := []recommendationItem{}
	candidates := []core.Object{}
	templates, sources, err := a.workbenchTemplates(ctx, product, brand != nil)
	if err != nil {
		return err
	}
	plan, err := a.EffectivePlan(ctx, product.ID)
	if err != nil {
		return err
	}
	var sceneID int64
	if plan.Effective.SceneID != nil {
		sceneID = *plan.Effective.SceneID
	}
	scene, err := a.workbenchScene(ctx, product, sceneID)
	if err != nil {
		return err
	}
	params := Params{SelectedTemplates: []string{}, HeroB: new(bool)}
	var exportSettings ShopSettings
	if brand != nil {
		exportSettings, err = a.shopSettings(ctx, product.ShopID)
		if err != nil {
			return err
		}
		freezeMainRatios(templates, exportSettings.MainRatios)
	}
	for _, t := range templates {
		params.SelectedTemplates = append(params.SelectedTemplates, t.Key)
	}
	planned := planItems(0, lid, job.UserID, templates, params, product)
	if _, err = a.prepareSetItems(ctx, product, planned, &params, scene, brand != nil); err != nil {
		return err
	}
	byTemplate := map[string][]Item{}
	for _, item := range planned {
		byTemplate[item.TemplateKey] = append(byTemplate[item.TemplateKey], item)
	}
	for _, t := range templates {
		planned := byTemplate[t.Key]
		group := t.Kind
		if t.Slot == "sku" {
			group = "sku"
		}
		item := recommendationItem{TemplateKey: t.Key, Slot: t.Slot, Name: t.Name, Purpose: t.Purpose, ProductMode: t.ProductMode, TotalCount: len(planned), SourceAssetIDs: []int64{}, Variants: []recommendationVariant{}, Group: group, TemplateSource: sources[t.Key]}
		if t.Key == packagingTemplate {
			item.Name, item.PackagingSource = packagingLabel, "prop"
		} else if t.Slot == "d7" && (t.ProductMode == "photo" || t.ProductMode == "pixel_lock") {
			item.PackagingSource = "photo"
		}
		for _, plannedItem := range planned {
			variant := recommendationVariant{Available: !contains(plannedItem.RouteReasons, "缺少素材，未生成"), Missing: plannedItem.Error, SourceAssetIDs: plannedItem.SourceAssetIDs}
			if snap := plannedItem.TemplateSnapshot.SKUReference; snap != nil {
				variant.Name = snap.Name
			}
			if variant.Available {
				item.Count++
				item.SourceAssetIDs = append(item.SourceAssetIDs, variant.SourceAssetIDs...)
			} else if item.Missing == "" {
				item.Missing = variant.Missing
			}
			if group == "sku" {
				item.Variants = append(item.Variants, variant)
			}
		}
		item.Available = item.Count > 0
		if len(planned) > 0 {
			item.ProductMode = planned[0].ProductMode
		}
		if group == "main" || group == "sku" || t.Slot == "d1" || t.Slot == "d2" || t.Slot == "d3" || t.Key == packagingTemplate || (t.Slot == "d9" && plan.Effective.CopyBlocks["about"] > 0) {
			item.Recommended = true
			item.Reason = t.Purpose
		}
		items = append(items, item)
		candidates = append(candidates, core.Object{"key": t.Key, "name": item.Name, "purpose": t.Purpose})
	}

	shop, err := a.recommendationShop(ctx, product)
	if err != nil {
		return err
	}
	facts := core.Object{"name": product.Name, "category": product.Category, "image_brief": product.Info["image_brief"], "size": product.Info["size"], "shop": shop, "visual_plan": plan.Effective, "candidates": candidates}
	var answer struct {
		Items []struct {
			Key    string `json:"template_key"`
			Reason string `json:"reason"`
		} `json:"items"`
	}
	aiCtx := core.WithTextProvider(core.WithAIActor(ctx, core.AIActor{UserID: job.UserID, JobID: job.ID, Feature: "creative_recommend"}), a.WorkbenchTextProvider())
	if brand != nil {
		if err = a.recommendBrandImages(aiCtx, product, *brand, scene, exportSettings, items, byTemplate); err != nil {
			return err
		}
	} else {
		prompt := "根据商品资料从候选模板中选择适用项目。只返回 JSON 对象 {items:[{template_key,reason}]}；只能选择候选 key，理由简短，不推断未知事实。"
		if err = a.AIJSON(aiCtx, "", prompt, facts, &answer); err != nil {
			return err
		}
		if len(answer.Items) == 0 {
			return fmt.Errorf("内容方案未返回有效推荐")
		}
		seen := map[string]bool{}
		for _, chosen := range answer.Items {
			found := false
			for i := range items {
				if items[i].TemplateKey == chosen.Key {
					if seen[chosen.Key] {
						return fmt.Errorf("内容方案包含重复模板")
					}
					seen[chosen.Key] = true
					items[i].Recommended = true
					items[i].Reason = strings.TrimSpace(chosen.Reason)
					if len([]rune(items[i].Reason)) > 200 {
						return fmt.Errorf("内容方案理由过长")
					}
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("内容方案包含不可用模板")
			}
		}
	}
	_, _, rev, err = a.recommendationSnapshot(ctx, lid)
	if err != nil {
		return err
	}
	if rev != revision {
		return problem(409, "商品资料已变更，请重新推荐")
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeTx(ctx, tx, job.UserID, lid, core.CreativeRun); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE creative_recommendations SET status='done',items=?,error='',updated_at=? WHERE id=?", core.JS(items), core.Now(), job.TargetID); err != nil {
		return err
	}
	if err = auditTx(ctx, tx, job.UserID, "creative.recommend.done", "listing", lid, core.Object{"recommendation_id": job.TargetID}); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *Module) validateRecommendation(ctx context.Context, lid, id int64, keys []string) error {
	var revision, status, items string
	err := a.DB.QueryRowContext(ctx, "SELECT revision,status,items FROM creative_recommendations WHERE id=? AND listing_id=?", id, lid).Scan(&revision, &status, &items)
	if err == sql.ErrNoRows {
		return problem(409, "内容方案不存在，请重新推荐")
	}
	if err != nil {
		return err
	}
	var latest int64
	if err = a.DB.QueryRowContext(ctx, "SELECT id FROM creative_recommendations WHERE listing_id=? ORDER BY id DESC LIMIT 1", lid).Scan(&latest); err != nil {
		return err
	}
	if latest != id {
		return problem(409, "内容方案已更新，请使用最新推荐")
	}
	if status != "done" {
		return problem(409, "内容方案尚未完成，请重新推荐")
	}
	_, _, current, err := a.recommendationSnapshot(ctx, lid)
	if err != nil {
		return err
	}
	if revision != current {
		return problem(409, "商品资料已变更，请重新推荐")
	}
	if len(keys) > 0 {
		var candidates []recommendationItem
		if err = json.Unmarshal([]byte(items), &candidates); err != nil {
			return err
		}
		for _, key := range keys {
			if !slices.ContainsFunc(candidates, func(item recommendationItem) bool { return item.TemplateKey == key }) {
				return problem(400, "所选模板不在当前内容方案中："+key)
			}
		}
	}
	return nil
}

func (a *Module) recommendationShop(ctx context.Context, p core.Product) (core.Object, error) {
	shop, err := a.one(ctx, "SELECT id,name,platform,language FROM shops WHERE id=?", p.ShopID)
	if err != nil {
		return nil, err
	}
	plan, err := a.EffectivePlan(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	var sceneID int64
	if plan.Effective.SceneID != nil {
		sceneID = *plan.Effective.SceneID
	}
	scene, err := a.workbenchScene(ctx, p, sceneID)
	if err != nil {
		return nil, err
	}
	shop["scene"] = core.Object{"id": scene.ID, "name": scene.Name, "still": scene.Still, "wear": scene.Wear, "light": scene.Light, "props": scene.Props, "camera": scene.Camera, "brief": scene.Brief}
	return shop, nil
}

func (a *Module) workbenchScene(ctx context.Context, product core.Product, sceneID int64) (scenes.Snapshot, error) {
	if sceneID == 0 {
		for _, binding := range []struct {
			kind string
			id   int64
		}{{"listing", product.ListingID}, {"shop", product.ShopID}} {
			err := a.DB.QueryRowContext(ctx, "SELECT scene_id FROM scene_bindings WHERE target_type=? AND target_id=?", binding.kind, binding.id).Scan(&sceneID)
			if err != nil && err != sql.ErrNoRows {
				return scenes.Snapshot{}, err
			}
			if err == nil {
				break
			}
		}
	}
	if sceneID == 0 {
		return scenes.Snapshot{}, nil
	}
	return scenes.Resolve(ctx, a.DB, product.ListingID, sceneID)
}
