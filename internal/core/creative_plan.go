package core

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

type MainVisualPlan struct {
	Style         string   `json:"style"`
	CoverSurface  string   `json:"cover_surface,omitempty"`
	HeroItemID    int64    `json:"hero_item_id,omitempty"`
	HeroListingID int64    `json:"hero_listing_id,omitempty"`
	ColorOrder    []string `json:"color_order,omitempty"`
}

const CreamCeramicCover = "cream_ceramic"

func (a *Core) ValidatePlanFields(ctx context.Context, u User, fields map[string]json.RawMessage) error {
	for key, raw := range fields {
		switch key {
		case "main_visual":
			var visual *MainVisualPlan
			if json.Unmarshal(raw, &visual) != nil || (visual != nil && (visual.Style != "ivory_editorial" || visual.HeroItemID < 0 ||
				visual.HeroListingID < 0 || (visual.HeroItemID > 0) != (visual.HeroListingID > 0) || len(visual.ColorOrder) > 6 ||
				(visual.CoverSurface != "" && visual.CoverSurface != CreamCeramicCover))) {
				return fmt.Errorf("主图组风格或首图编号不正确")
			}
		case "copy_blocks":
			if err := a.ValidateCopyBlockRefs(ctx, u, raw); err != nil {
				return err
			}
		case "template_set":
			var templates map[string]string
			if json.Unmarshal(raw, &templates) != nil || templates == nil {
				return fmt.Errorf("template_set 必须是位置到模板 key 的对象")
			}
			for slot, template := range templates {
				var count int
				if err := a.DB.QueryRowContext(ctx, "SELECT count(*) FROM creative_templates WHERE key=? AND slot=? AND enabled=1", template, slot).Scan(&count); err != nil {
					return fmt.Errorf("读取模板失败：%w", err)
				}
				if count != 1 {
					return fmt.Errorf("模板不存在、已停用或位置不匹配：%s", template)
				}
			}
		case "models":
			var models map[string][]int64
			if json.Unmarshal(raw, &models) != nil || models == nil {
				return fmt.Errorf("models 必须是位置到模特 ID 数组的对象")
			}
			for slot, ids := range models {
				if !slices.Contains([]string{"female_main", "male", "hand"}, slot) || ids == nil {
					return fmt.Errorf("模特位置或列表不正确")
				}
				seen := map[int64]bool{}
				for _, id := range ids {
					if id < 1 || seen[id] || !a.VisibleModel(ctx, u, id, true) {
						return fmt.Errorf("模特不存在、不可见、已归档或重复")
					}
					seen[id] = true
				}
			}
		case "scene_id":
			if string(raw) == "null" {
				continue
			}
			var id int64
			if json.Unmarshal(raw, &id) != nil || id < 1 {
				return fmt.Errorf("scene_id 必须是正整数或 null")
			}
		case "packaging_prop_id":
			var id *int64
			if json.Unmarshal(raw, &id) != nil || (id != nil && *id < 0) {
				return fmt.Errorf("包装道具编号不正确")
			}
			if id == nil || *id == 0 {
				continue
			}
			prop, err := a.PackagingProp(ctx, *id, false)
			if err != nil || !a.CanUsePackagingProp(u, prop) {
				return fmt.Errorf("包装道具不可用，请选择可见且已锁定主参考图的盒子托盘")
			}
		case "detail_layout":
			var key string
			if string(raw) == "null" || json.Unmarshal(raw, &key) != nil {
				return fmt.Errorf("detail_layout 必须是文本")
			}
			if key == "" {
				continue
			}
			templates, _ := a.DetailLayouts()
			found := false
			for _, template := range templates {
				if template.Key == key {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("详情版式不存在")
			}
		default:
			return fmt.Errorf("不支持的方案覆盖字段：%s", key)
		}
	}
	return nil
}

type PackagingProp struct {
	ID           int64              `json:"prop_id"`
	ShopID       *int64             `json:"shop_id,omitempty"`
	Name         string             `json:"name"`
	Description  string             `json:"description"`
	RefID        int64              `json:"ref_id"`
	Source       string             `json:"source"`
	File         string             `json:"file"`
	SizeCM       map[string]float64 `json:"size_cm,omitempty"`
	Model        Object             `json:"model,omitempty"`
	AppearanceID *int64             `json:"appearance_id,omitempty"`
}

func (a *Core) PackagingProp(ctx context.Context, id int64, allowArchived bool) (prop PackagingProp, err error) {
	var size, model string
	err = a.DB.QueryRowContext(ctx, `SELECT p.id,p.shop_id,p.name,p.description,r.id,r.source,r.file,p.size_cm,p.model_json,p.appearance_id
FROM props p JOIN prop_refs r ON r.prop_id=p.id AND r.view='main' AND r.status='locked'
WHERE p.id=? AND p.kind='container' AND (p.archived=0 OR ?)
AND (p.shop_id IS NULL OR EXISTS(SELECT 1 FROM shops s WHERE s.id=p.shop_id AND s.archived=0))
ORDER BY r.id DESC LIMIT 1`, id, allowArchived).Scan(&prop.ID, &prop.ShopID, &prop.Name, &prop.Description, &prop.RefID, &prop.Source, &prop.File, &size, &model, &prop.AppearanceID)
	if err == nil {
		err = json.Unmarshal([]byte(size), &prop.SizeCM)
		if model != "" && model != "null" {
			err = json.Unmarshal([]byte(model), &prop.Model)
		}
	}
	return prop, err
}

func (a *Core) CanUsePackagingProp(u User, prop PackagingProp) bool {
	return !u.Disabled && u.Role.Scope != "shares" && u.Has(ProductView) && (prop.ShopID == nil || a.CanShop(u, *prop.ShopID))
}

func (a *Core) VisibleModel(ctx context.Context, u User, id int64, active bool) bool {
	if u.Disabled || u.Role.Scope == "shares" || !u.Has(ModelView) {
		return false
	}
	var shop *int64
	var archived bool
	if a.DB.QueryRowContext(ctx, "SELECT shop_id,archived FROM shop_models WHERE id=?", id).Scan(&shop, &archived) != nil || (active && archived) {
		return false
	}
	if shop == nil {
		return true
	}
	if !a.CanShop(u, *shop) {
		return false
	}
	if active {
		if a.DB.QueryRowContext(ctx, "SELECT archived FROM shops WHERE id=?", *shop).Scan(&archived) != nil || archived {
			return false
		}
	}
	return true
}
