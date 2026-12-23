package creative

import (
	"context"
	"slices"
	"xstudio/internal/core"
)

// 文案来源保留在模板快照；任务排队后不再读取会变化的公共段。
type CopyBlockSnapshot struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	Title   string `json:"title"`
	Body    string `json:"body"`
}

func blockKindsForSlot(slot string) []string {
	switch slot {
	case "d8":
		return []string{"care", "service"}
	case "d9":
		return []string{"about"}
	case "d2":
		return []string{"authenticity"}
	}
	return nil
}

func (a *Module) applyCopyBlocks(ctx context.Context, product core.Product, item *Item, refs map[string]int64, workbench bool) error {
	for _, kind := range blockKindsForSlot(item.Slot) {
		if workbench && kind == "authenticity" && item.ProductMode != "photo" && item.ProductMode != "pixel_lock" {
			continue
		}
		id := refs[kind]
		if id == 0 {
			continue
		}
		block, err := a.ResolveCopyBlock(ctx, id, product.ShopID, kind, product.Category.Key)
		if err != nil {
			return problem(409, err.Error())
		}
		if workbench && kind == "about" {
			u, err := a.User(item.CreatedBy)
			if err != nil || !a.CanCopyBlock(u, block, false) {
				return problem(409, "当前账号无法使用所选品牌文案")
			}
		}
		snapshot := CopyBlockSnapshot{ID: block.ID, Kind: block.Kind, Name: block.Name, Version: block.Version, Title: block.Title, Body: block.Body}
		item.TemplateSnapshot.DetailLayout.CopyBlocks = append(item.TemplateSnapshot.DetailLayout.CopyBlocks, snapshot)
		titleKey, bodyKey, title := "", "", ""
		switch kind {
		case "care":
			titleKey, bodyKey, title = "care_title", "care", "保养"
		case "service":
			titleKey, bodyKey, title = "service_title", "service", "发货与售后"
		case "about":
			titleKey, bodyKey, title = "about_title", "about", "关于我们"
		case "authenticity":
			// 替换模板比较表文字，但不改变证据模式、选图或缺素材预检。
			item.Texts = []ExpectedText{}
			titleKey, bodyKey, title = "title", "text", "鉴别说明"
		}
		position := len(item.Texts)
		for index, text := range item.Texts {
			if text.Key == titleKey || text.Key == bodyKey || (kind == "about" && text.Key == "about_text") {
				position = min(position, index)
			}
		}
		item.Texts = slices.DeleteFunc(item.Texts, func(text ExpectedText) bool {
			return text.Key == titleKey || text.Key == bodyKey || (kind == "about" && text.Key == "about_text")
		})
		if block.Title != "" {
			title = block.Title
		}
		item.Texts = slices.Insert(item.Texts, position, ExpectedText{Key: titleKey, Text: title, Critical: critical(title)}, ExpectedText{Key: bodyKey, Text: block.Body, Critical: critical(block.Body)})
	}
	return nil
}
