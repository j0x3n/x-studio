package creative

import (
	"context"
	"strings"
	"xstudio/internal/core"
)

func (a *Module) workbenchTemplates(ctx context.Context, p core.Product, brandMode ...bool) ([]Template, map[string]string, error) {
	automaticBrand := len(brandMode) > 0 && brandMode[0]
	rows, err := objects(ctx, a.DB, "SELECT * FROM creative_templates WHERE enabled=1 ORDER BY key")
	if err != nil {
		return nil, nil, err
	}
	all, err := typed[[]Template](rows)
	if err != nil {
		return nil, nil, err
	}
	shop, err := a.shopSettings(ctx, p.ShopID)
	if err != nil {
		return nil, nil, err
	}
	plan, err := a.EffectivePlan(ctx, p.ID)
	if err != nil {
		return nil, nil, err
	}
	defaults := map[string]string{"main1": "workbench_hero", "main2": "workbench_main2", "main3": "workbench_main3", "main4": "workbench_main4", "main5": "workbench_main5", "sku": "workbench_sku", "d1": "workbench_scene", "d2": "workbench_feature", "d3": "workbench_detail", "d4": "workbench_usage_detail", "d5": "workbench_spec", "d6": "workbench_use", "d7": "workbench_pack", "d8": "workbench_information", "d9": "workbench_about"}
	jewelry := p.Category != nil && (p.Category.Key == "pearl" || p.Category.Key == "crystal" || p.Category.Key == "accessories")
	if jewelry && wearType(stringValue(p.Info["style"])) != "" {
		defaults["main1"] = "main_hero_stone"
		defaults["main2"] = "main_wear"
		defaults["main3"] = "main_detail_macro"
		defaults["main4"] = "main_size_ruler"
		defaults["main5"] = "main_spec"
		defaults["sku"] = "main_sku"
		defaults["d1"] = "detail_hero_vertical"
		defaults["d3"] = "detail_macro"
		defaults["d4"] = "detail_wear"
		defaults["d5"] = "detail_size"
		defaults["d7"] = "detail_pack"
		defaults["d8"] = "detail_care"
		if _, err := a.variantSources(p); !automaticBrand && err == nil {
			defaults["d6"] = "detail_variants"
		}
		if p.Category != nil {
			switch p.Category.Key {
			case "pearl":
				defaults["d2"] = "detail_real_pearl"
			case "crystal":
				defaults["d2"] = "detail_real_crystal"
			}
		}
	}
	if plan.Effective.PackagingPropID != nil && *plan.Effective.PackagingPropID > 0 {
		defaults["d7"] = packagingTemplate
	}
	if p.Category != nil && p.Category.Key == "apparel" {
		defaults["d4"] = "workbench_wear"
	}
	slots := []string{"main1", "main2", "main3", "main4", "main5", "sku", "d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "d9"}
	chosen := []Template{}
	sources := map[string]string{}
	for _, slot := range slots {
		if slot == "sku" && len(skuInputs(p)) == 0 {
			continue
		}
		key := defaults[slot]
		source := "default"
		if value := strings.TrimSpace(shop.TemplateSet[slot]); value != "" {
			key = value
			source = "shop"
		}
		if value := strings.TrimSpace(plan.Effective.TemplateSet[slot]); value != "" {
			key = value
			source = "product"
		}
		if automaticBrand && (strings.HasPrefix(key, "workbench_ivory_detail_") || key == "detail_variants") {
			key, source = defaults[slot], "default"
		}
		var found *Template
		for _, t := range all {
			if t.Key == key && t.Slot == slot && (len(t.Categories) == 0 || (p.Category != nil && contains(t.Categories, p.Category.Key))) {
				copy := t
				found = &copy
				break
			}
		}
		if found == nil {
			return nil, nil, problem(409, "已设置的内容模板不可用："+slot+"（"+key+"）")
		}
		chosen = append(chosen, *found)
		sources[key] = source
	}
	return chosen, sources, nil
}
func (a *Module) workbenchTheme(ctx context.Context, p core.Product) (core.Object, error) {
	settings, err := a.shopSettings(ctx, p.ShopID)
	if err != nil {
		return nil, err
	}
	plan, err := a.EffectivePlan(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	name, source := "", "default"
	if len(settings.TemplateSet) > 0 {
		name = "店铺设置"
		source = "shop"
	}
	if plan.Plan != nil {
		name = plan.Plan.Name
		source = "product"
	} else if len(plan.Effective.TemplateSet) > 0 {
		name = "商品方案"
		source = "product"
	}
	var sceneID int64
	if plan.Effective.SceneID != nil {
		sceneID = *plan.Effective.SceneID
	}
	scene, err := a.workbenchScene(ctx, p, sceneID)
	if err != nil {
		return nil, err
	}
	layout := plan.Effective.DetailLayout
	if layout == "" && p.Category != nil {
		layout, err = a.ShopDetailTemplate(ctx, p.ShopID, p.Category)
		if err != nil {
			return nil, err
		}
	}
	ratios := settings.MainRatios
	if ratios == nil {
		ratios = []string{}
	}
	return core.Object{"name": name, "source": source, "scene_name": scene.Name, "detail_layout": layout, "main_ratios": ratios}, nil
}
