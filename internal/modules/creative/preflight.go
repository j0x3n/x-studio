package creative

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"xstudio/internal/core"
)

type Missing struct {
	Slot        string `json:"slot"`
	Label       string `json:"label"`
	TemplateKey string `json:"template_key"`
	Reason      string `json:"reason"`
}

func (a *Module) configuredModel(ctx context.Context, product core.Product, t Template, seq int) (int64, error) {
	if t.Wear == nil {
		return 0, problem(409, "模特模板缺少穿戴配置")
	}
	plan, err := a.EffectivePlan(ctx, product.ID)
	if err != nil {
		return 0, err
	}
	if ids, ok := plan.Effective.Models[t.Wear.Slot]; ok {
		if len(ids) == 0 {
			return 0, problem(409, "商品出图方案的模特位为空，请选择模特")
		}
		return ids[max(0, seq-1)%len(ids)], nil
	}
	obj, err := a.one(ctx, "SELECT models FROM creative_shop_settings WHERE shop_id=?", product.ShopID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	models, _ := typed[map[string]int64](obj["models"])
	if models[t.Wear.Slot] == 0 {
		return 0, problem(409, "先在 AI 出图设置里给店铺选模特")
	}
	return models[t.Wear.Slot], nil
}

func (a *Module) preflight(ctx context.Context, product core.Product, items []Item, options ...Params) ([]Missing, error) {
	params := Params{}
	if len(options) > 0 {
		params = options[0]
	}
	workbench := params.SelectedTemplates != nil
	usable := map[int64]bool{}
	missing := []Missing{}
	for index := range items {
		item := &items[index]
		var photos []core.Photo
		var photoErr error
		if item.Error != "" {
			photoErr = problem(409, item.Error)
		} else if item.TemplateKey == packagingTemplate {
			_, item.SourceAssetIDs, photoErr = a.packagingImages(ctx, product, *item, false)
		} else {
			photos, photoErr = a.generationPhotos(product, *item, params)
		}
		if workbench && item.TemplateKey != packagingTemplate {
			item.SourceAssetIDs = []int64{}
			for _, ph := range photos {
				ok, checked := usable[ph.ID]
				if !checked {
					_, err := a.sourceImage(ph)
					ok = err == nil
					usable[ph.ID] = ok
				}
				if !ok {
					photoErr = problem(409, "商品原图不可用，请重新上传")
					continue
				}
				item.SourceAssetIDs = append(item.SourceAssetIDs, ph.ID)
			}
		}
		reasons := []string{}
		checks := []error{photoErr}
		if item.TemplateKey == "detail_variants" {
			_, variantsErr := a.variantPanels(*item)
			checks = append(checks, variantsErr)
		}
		if composedDetail(*item) && item.ProductMode == "none" && len(item.Texts) == 0 {
			checks = append(checks, problem(409, "未提供此文字屏的正文，可补充文案或略过"))
		}
		if item.ProductMode == "model" {
			if item.TemplateSnapshot.Photography == nil {
				item.WearType = wearType(stringValue(product.Info["style"]))
			}
			if _, bodyErr := resolveBodyPart(item.TemplateSnapshot.Wear, item.WearType); bodyErr != nil {
				checks = append(checks, problem(409, "未配置可用的穿戴部位；可在模板选择部位，或略过此模特位"))
			}
			seq := item.Seq
			if item.SizeCompare {
				seq = 1
			}
			var modelErr error
			if item.ModelID == 0 {
				item.ModelID, modelErr = a.configuredModel(ctx, product, item.TemplateSnapshot, seq)
			}
			checks = append(checks, modelErr)
		}
		for _, err := range checks {
			if err == nil {
				continue
			}
			var status *statusError
			if !errors.As(err, &status) || status.status != 409 {
				return nil, err
			}
			reasons = append(reasons, err.Error())
		}
		if len(reasons) == 0 {
			continue
		}
		item.Error = strings.Join(reasons, "；")
		item.Route = "manual"
		item.RouteReasons = []string{"缺少素材，未生成"}
		missing = append(missing, Missing{Slot: item.Slot, Label: slotLabel(item.Slot), TemplateKey: item.TemplateKey, Reason: item.Error})
	}
	return missing, nil
}

func writeMissing(w http.ResponseWriter, missing []Missing) {
	messages := []string{}
	for _, item := range missing {
		messages = append(messages, item.Label+"："+item.Reason)
	}
	core.WriteJSON(w, 409, core.Object{"error": strings.Join(messages, "；"), "missing": missing})
}

func (a *Module) preflightItem(w http.ResponseWriter, r *http.Request, item Item) bool {
	product, err := a.PipelineProduct(item.ListingID)
	if err != nil {
		fail(w, err)
		return false
	}
	if item.TemplateKey == packagingTemplate && !core.CurrentUser(r).Has(core.ProductView) {
		core.Fail(w, 403, "当前账号无法使用包装道具")
		return false
	}
	item.Error = "" // Ignore errors from a previous attempt and check the frozen inputs again.
	missing, err := a.preflight(r.Context(), product, []Item{item})
	if err != nil {
		fail(w, err)
		return false
	}
	if len(missing) > 0 {
		writeMissing(w, missing)
		return false
	}
	return true
}
