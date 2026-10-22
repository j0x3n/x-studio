package creative

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"xstudio/internal/core"
)

func (f *fixture) createBlock(t *testing.T, kind, body string, shop any) core.CopyBlock {
	t.Helper()
	response := f.request(t, "POST", "/api/copy-blocks", core.Object{"name": "公共" + kind, "kind": kind, "body": body, "title": "标题" + kind, "shop_id": shop, "categories": []string{"pearl"}}, 201)
	block, err := typed[core.CopyBlock](response["block"])
	if err != nil {
		t.Fatal(err)
	}
	return block
}

func TestCopyBlockPlanMergeAndFrozenDetailText(t *testing.T) {
	f := newFixture(t)
	care := f.createBlock(t, "care", "公共保养原文\n0.8 cm / 8 mm", nil)
	service := f.createBlock(t, "service", "按店铺实际售后规则处理。", nil)
	about := f.createBlock(t, "about", "本店简介原文。", nil)
	created := f.request(t, "POST", "/api/creative/plans", core.Object{"name": "公共段方案", "copy_blocks": map[string]int64{"care": care.ID, "service": service.ID, "about": about.ID}}, 201)
	planID := int64(number(created["plan"].(map[string]any)["id"]))
	f.request(t, "PATCH", fmt.Sprintf("/api/products/%d", f.productID), core.Object{"plan_id": planID, "plan_overrides": core.Object{"copy_blocks": map[string]int64{"service": 0}}}, 200)
	resolved, err := f.a.EffectivePlan(context.Background(), f.productID)
	if err != nil || resolved.Effective.CopyBlocks["care"] != care.ID || resolved.Effective.CopyBlocks["service"] != 0 || resolved.Effective.CopyBlocks["about"] != about.ID {
		t.Fatal(resolved, err)
	}
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	product.Content = core.Object{"care": "商品保养", "service": []string{"商品售后正文"}}
	tpl := testTemplate("none")
	tpl.Key, tpl.Slot = "detail_care", "d8"
	tpl.Texts = []TextSpec{{Key: "care_title", From: "literal:保养"}, {Key: "care", From: "content.care"}, {Key: "service_title", From: "literal:售后"}, {Key: "service", From: "content.service"}}
	items := []Item{{ListingID: f.listingID, Slot: "d8", Seq: 1, ProductMode: "none", TemplateSnapshot: tpl}}
	if err = f.a.prepareDetailLayouts(context.Background(), product, items, Params{}); err != nil {
		t.Fatal(err)
	}
	first := items[0]
	if len(first.TemplateSnapshot.DetailLayout.CopyBlocks) != 1 || first.TemplateSnapshot.DetailLayout.CopyBlocks[0].Version != 1 {
		t.Fatal(first)
	}
	text := core.JS(first.Texts)
	if !strings.Contains(text, "公共保养原文") || !strings.Contains(text, "商品售后正文") || strings.Contains(text, "商品保养") {
		t.Fatal(text)
	}
	if first.Texts[0].Key != "care_title" || first.Texts[2].Key != "service_title" {
		t.Fatal("replacing care changed the care/service section order", first.Texts)
	}
	// 库更新和归档不改变已排队的文字；新套装使用新版本。
	f.request(t, "PATCH", fmt.Sprintf("/api/copy-blocks/%d", care.ID), core.Object{"version": 1, "body": "公共保养第二版"}, 200)
	if _, err = f.a.prepareItemTexts(&first, product, Params{}); err != nil || core.JS(first.Texts) != text {
		t.Fatal("frozen text changed", err)
	}
	newItems := []Item{{ListingID: f.listingID, Slot: "d8", Seq: 1, ProductMode: "none", TemplateSnapshot: tpl}}
	if err = f.a.prepareDetailLayouts(context.Background(), product, newItems, Params{}); err != nil || !strings.Contains(core.JS(newItems[0].Texts), "第二版") || newItems[0].TemplateSnapshot.DetailLayout.CopyBlocks[0].Version != 2 {
		t.Fatal(newItems, err)
	}
	f.request(t, "PATCH", fmt.Sprintf("/api/copy-blocks/%d", care.ID), core.Object{"version": 2, "archived": true}, 200)
	if _, err = f.a.prepareItemTexts(&first, product, Params{}); err != nil || core.JS(first.Texts) != text {
		t.Fatal("archive changed queued item", err)
	}
	newItems = []Item{{ListingID: f.listingID, Slot: "d8", Seq: 1, ProductMode: "none", TemplateSnapshot: tpl}}
	if err = f.a.prepareDetailLayouts(context.Background(), product, newItems, Params{}); err == nil {
		t.Fatal("archived reference silently fell back")
	}
	if f.fake.images.Load() != 0 || f.fake.texts.Load() != 0 {
		t.Fatal("reference resolution called AI")
	}
}

func TestCopyBlockEligibilityAndAuthenticityStillNeedsEvidence(t *testing.T) {
	f := newFixture(t)
	block := f.createBlock(t, "authenticity", "文字说明不代表该商品经过鉴定。", nil)
	f.request(t, "POST", "/api/creative/plans", core.Object{"name": "错用途", "copy_blocks": map[string]int64{"care": block.ID}}, 400)
	f.request(t, "POST", "/api/creative/plans", core.Object{"name": "错编号", "copy_blocks": map[string]int64{"care": 99999}}, 400)
	f.request(t, "POST", "/api/creative/plans", core.Object{"name": "错字段", "copy_blocks": map[string]int64{"unknown": 0}}, 400)
	product, err := f.a.PipelineProduct(f.listingID)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE products SET plan_overrides=? WHERE id=?", core.JS(core.Object{"copy_blocks": map[string]int64{"authenticity": block.ID}}), f.productID)
	tpl := testTemplate("pixel_lock")
	tpl.Slot = "d2"
	tpl.PhotoCodes = []string{"B4"}
	items := []Item{{ListingID: f.listingID, Slot: "d2", Seq: 1, ProductMode: "pixel_lock", TemplateSnapshot: tpl}}
	if err = f.a.prepareDetailLayouts(context.Background(), product, items, Params{}); err != nil {
		t.Fatal(err)
	}
	missing, err := f.a.preflight(context.Background(), product, items)
	if err != nil || len(missing) != 1 || items[0].ProductMode != "pixel_lock" || !strings.Contains(core.JS(items[0].Texts), "经过鉴定") {
		t.Fatal(items, missing, err)
	}
	// 店铺或品类不匹配的公共段必须报错。
	shop := int64(2)
	f.exec(t, "INSERT INTO shops(id,name,platform,language,created_at) VALUES(2,'另店','taobao','zh-CN',?)", core.Now())
	other := f.createBlock(t, "care", "另店文案", shop)
	if _, err = f.a.ResolveCopyBlock(context.Background(), other.ID, 1, "care", "pearl"); err == nil {
		t.Fatal("cross-shop reference applied")
	}
	if _, err = f.a.ResolveCopyBlock(context.Background(), other.ID, 2, "care", "crystal"); err == nil {
		t.Fatal("wrong category reference applied")
	}
}

func TestPublicCopyBlockFlowsIntoHTMLSetAndExport(t *testing.T) {
	f := newFixture(t)
	requireDetailChrome(t, f)
	block := f.createBlock(t, "care", "佩戴后擦拭。\n资料原文：0.8 cm / 8 mm；未提供的材质不作承诺。", nil)
	f.exec(t, "UPDATE products SET plan_overrides=? WHERE id=?", core.JS(core.Object{"copy_blocks": map[string]int64{"care": block.ID}}), f.productID)
	templates := map[string]string{}
	for seq := 1; seq <= 9; seq++ {
		tpl := testTemplate("none")
		tpl.Slot = fmt.Sprintf("d%d", seq)
		tpl.Key = "public_" + tpl.Slot
		if seq == 8 {
			tpl.Texts = []TextSpec{{Key: "care_title", From: "literal:保养"}, {Key: "care", From: "content.care"}}
		}
		if err := f.a.storeTemplate(context.Background(), tpl, 1); err != nil {
			t.Fatal(err)
		}
		templates[tpl.Slot] = tpl.Key
	}
	f.exec(t, "INSERT INTO creative_shop_settings(shop_id,template_set,updated_at) VALUES(1,?,?)", core.JS(templates), core.Now())
	result, err := f.a.startSet(context.Background(), f.listingID, 1, []string{"detail"}, Params{SkipMissing: true}, "api")
	if err != nil {
		t.Fatal(err)
	}
	// 建套装后修改公共段；排队任务仍必须用第一版。
	f.request(t, "PATCH", fmt.Sprintf("/api/copy-blocks/%d", block.ID), core.Object{"version": 1, "body": "新版不应出现在旧套装"}, 200)
	if err = f.runJob(t, result.JobID); err != nil {
		t.Fatal(err)
	}
	items, err := f.a.currentItems(context.Background(), result.SetID)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	item := items[0]
	if item.Hard.Layout == nil || !item.Hard.Layout.Pass || !strings.Contains(core.JS(item.Texts), "0.8 cm / 8 mm") || strings.Contains(core.JS(item.Texts), "新版") {
		t.Fatal(item)
	}
	if _, _, _, err = f.a.exportImage(item, ExportSize{W: 750}); err != nil {
		t.Fatal(err)
	}
	if f.fake.images.Load() != 0 || f.fake.texts.Load() != 0 || f.fake.reviews.Load() != 0 {
		t.Fatal("public text-only page called AI")
	}
	obj, err := f.a.setObject(context.Background(), result.SetID, false)
	if err != nil || !strings.Contains(core.JS(obj), `"copy_blocks"`) || !strings.Contains(core.JS(obj), `"version":1`) {
		t.Fatal(obj, err)
	}
}
