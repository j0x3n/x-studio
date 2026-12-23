package creative

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

type ShopSettings struct {
	Models      map[string]int64  `json:"models"`
	TemplateSet map[string]string `json:"template_set"`
	MainRatios  []string          `json:"main_ratios"`
	DetailWidth int               `json:"detail_width"`
	AboutText   string            `json:"about_text"`
	BrandStyle  *BrandStyle       `json:"brand_style,omitempty"`
}

type BrandStyle struct {
	Name       string `json:"name"`
	Palette    string `json:"palette"`
	Light      string `json:"light"`
	Typography string `json:"typography"`
	Mark       string `json:"mark"`
}

func (module *Module) shopSettings(ctx context.Context, shopID int64) (ShopSettings, error) {
	obj, err := module.one(ctx, "SELECT models,template_set,main_ratios,detail_width,about_text,brand_style FROM creative_shop_settings WHERE shop_id=?", shopID)
	if errors.Is(err, sql.ErrNoRows) {
		return ShopSettings{Models: map[string]int64{}, TemplateSet: map[string]string{}, MainRatios: []string{}}, nil
	}
	if err != nil {
		return ShopSettings{}, err
	}
	return typed[ShopSettings](obj)
}
func validateShopSettings(settings ShopSettings) error {
	seen := map[string]bool{}
	for _, ratio := range settings.MainRatios {
		if !slices.Contains([]string{"3x4", "1x1"}, ratio) || seen[ratio] {
			return problem(400, "主图比例只能选 3x4、1x1，不能重复")
		}
		seen[ratio] = true
	}
	if settings.DetailWidth != 0 && (settings.DetailWidth < 480 || settings.DetailWidth > 1500) {
		return problem(400, "详情图宽度要填 480–1500 的整数，填 0 表示按模板")
	}
	if utf8.RuneCountInString(settings.AboutText) > 300 {
		return problem(400, "关于我们不能超过 300 字")
	}
	if style := settings.BrandStyle; style != nil {
		style.Name = strings.TrimSpace(style.Name)
		style.Palette, style.Light = strings.TrimSpace(style.Palette), strings.TrimSpace(style.Light)
		style.Typography, style.Mark = strings.TrimSpace(style.Typography), strings.TrimSpace(style.Mark)
		if style.Name == "" || utf8.RuneCountInString(style.Name) > 60 {
			return problem(400, "品牌风格名称须为 1–60 字")
		}
		for _, value := range []string{style.Palette, style.Light, style.Typography, style.Mark} {
			if utf8.RuneCountInString(value) > 160 {
				return problem(400, "品牌风格各项说明最多 160 字")
			}
		}
	}
	return nil
}
func exportSizes(item Item, settings ShopSettings) []ExportSize {
	sizes := append([]ExportSize{}, item.TemplateSnapshot.Export...)
	if strings.HasPrefix(item.Slot, "main") && len(settings.MainRatios) > 0 {
		selected := []ExportSize{}
		for _, size := range sizes {
			if slices.Contains(settings.MainRatios, size.Name) {
				selected = append(selected, size)
			}
		}
		if len(selected) > 0 {
			sizes = selected
		}
	}
	if strings.HasPrefix(item.Slot, "d") && settings.DetailWidth != 0 {
		for index := range sizes {
			if sizes[index].H > 0 {
				sizes[index].H = max(1, int(float64(sizes[index].H)*float64(settings.DetailWidth)/float64(sizes[index].W)+0.5))
			}
			sizes[index].W = settings.DetailWidth
		}
	}
	return sizes
}

// Freeze the shop ratios into new template snapshots, including ratios absent from the template.
func freezeMainRatios(templates []Template, ratios []string) {
	if len(ratios) == 0 {
		return
	}
	for i := range templates {
		t := &templates[i]
		if !strings.HasPrefix(t.Slot, "main") || len(t.Export) == 0 {
			continue
		}
		existing := t.Export
		selected := make([]ExportSize, 0, len(ratios))
		for _, ratio := range ratios {
			var size ExportSize
			for _, candidate := range existing {
				matches := (ratio == "1x1" && candidate.W == candidate.H) || (ratio == "3x4" && candidate.W*4 == candidate.H*3)
				if candidate.Name == ratio && matches {
					size = candidate
					break
				}
			}
			if size.Name == "" {
				width := existing[0].W
				if width <= 0 {
					width = 1024
				}
				height := width
				if ratio == "3x4" {
					unit := max(1, min(width/3, 2000))
					width, height = unit*3, unit*4
				}
				size = ExportSize{Name: ratio, W: width, H: height}
			}
			selected = append(selected, size)
		}
		t.Export = selected
	}
}
