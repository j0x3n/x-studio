package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
)

// ShopDetailTemplate 为 AI 文字排版读取店铺和品类的默认版式。
func (a *Core) ShopDetailTemplate(ctx context.Context, shopID int64, category *Category) (string, error) {
	var chosen, raw string
	err := a.DB.QueryRowContext(ctx, "SELECT default_detail,disabled FROM template_prefs WHERE shop_id=?", shopID).Scan(&chosen, &raw)
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}
	var disabled []string
	if raw != "" && json.Unmarshal([]byte(raw), &disabled) != nil {
		return "", fmt.Errorf("店铺详情模板设置格式不正确")
	}
	list, def := a.DetailLayouts()
	if len(list) == 0 {
		return def, nil
	}
	candidates := []string{chosen, category.DefaultTemplate, def}
	for _, entry := range list {
		candidates = append(candidates, entry.Key)
	}
	for _, key := range candidates {
		for _, entry := range list {
			if entry.Key == key && entry.Applies(category.Key) && !slices.Contains(disabled, key) {
				return key, nil
			}
		}
	}
	return "", fmt.Errorf("店铺没有适用于%s的可用详情版式", category.Name)
}

type DetailTemplate struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	File       string   `json:"file"`
	Fit        string   `json:"fit"`
	Optional   Object   `json:"optional"`
	ThumbURL   string   `json:"thumb_url"`
	Disabled   bool     `json:"disabled"`
	IsDefault  bool     `json:"is_default"`
	Categories []string `json:"categories"`
}

func (t DetailTemplate) Applies(key string) bool {
	return len(t.Categories) == 0 || slices.Contains(t.Categories, key)
}
