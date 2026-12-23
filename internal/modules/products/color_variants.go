package products

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

type colorVariant struct {
	Name    string `json:"name"`
	AssetID int64  `json:"asset_id"`
}

// Model output remains an unconfirmed suggestion and cannot introduce a source
// image that was not supplied to this recognition request.
func recognitionColorSuggestions(info core.Object, sourceIDs []int64) (core.Object, []string, error) {
	result := core.Object{}
	var colors []string
	if v, ok := info["colors"]; ok {
		if json.Unmarshal([]byte(core.JS(v)), &colors) != nil || len(colors) > 24 {
			return nil, nil, fmt.Errorf("识别结果颜色无效")
		}
	}
	var variants []colorVariant
	if v, ok := info["color_variants"]; ok {
		if json.Unmarshal([]byte(core.JS(v)), &variants) != nil || len(variants) > 24 {
			return nil, nil, fmt.Errorf("识别结果颜色原图无效")
		}
	}
	seen := map[string]bool{}
	for i, name := range colors {
		name = strings.TrimSpace(name)
		key := strings.ToLower(name)
		if name == "" || utf8.RuneCountInString(name) > 80 || seen[key] {
			return nil, nil, fmt.Errorf("识别结果颜色名称无效")
		}
		seen[key], colors[i] = true, name
	}
	hasColors := len(colors) > 0
	mappings := map[string]colorVariant{}
	var conflictingSources, unmatchedNames, unbound bool
	for _, variant := range variants {
		variant.Name = strings.TrimSpace(variant.Name)
		key := strings.ToLower(variant.Name)
		if variant.Name == "" || utf8.RuneCountInString(variant.Name) > 80 || variant.AssetID < 0 {
			return nil, nil, fmt.Errorf("识别结果颜色原图无效")
		}
		if variant.AssetID > 0 && !slices.Contains(sourceIDs, variant.AssetID) {
			return nil, nil, fmt.Errorf("识别结果引用了未提交的原图")
		}
		if hasColors && !seen[key] {
			unmatchedNames = true
			continue
		}
		if prior, exists := mappings[key]; exists {
			if prior.AssetID != variant.AssetID {
				conflictingSources = true
				prior.AssetID = 0
				mappings[key] = prior
			}
			continue
		}
		mappings[key] = variant
		if !hasColors {
			colors = append(colors, variant.Name)
		}
	}
	if len(colors) == 0 {
		return result, nil, nil
	}
	resolved := make([]colorVariant, 0, len(colors))
	for _, name := range colors {
		variant, found := mappings[strings.ToLower(name)]
		if !found && len(variants) > 0 {
			unmatchedNames = true
		}
		if variant.AssetID == 0 {
			unbound = true
		}
		variant.Name = name
		resolved = append(resolved, variant)
	}
	var issues []string
	if conflictingSources {
		issues = append(issues, "重复颜色的原图关联冲突")
	}
	if unmatchedNames {
		issues = append(issues, "颜色字段与原图关联字段的名称不一致")
	}
	if unbound {
		issues = append(issues, "有颜色缺少原图关联")
	}
	result["colors"], result["color_variants"] = colors, resolved
	return result, issues, nil
}

func (a *Module) validateColorVariantSources(q recognitionQuery, pid int64, info core.Object) error {
	if _, ok := info["color_variants"]; !ok {
		return nil
	}
	if err := media.ValidateInfo(info); err != nil {
		return err
	}
	var variants []colorVariant
	_ = json.Unmarshal([]byte(core.JS(info["color_variants"])), &variants)
	ids := []int64{}
	for _, variant := range variants {
		if variant.AssetID > 0 && !slices.Contains(ids, variant.AssetID) {
			ids = append(ids, variant.AssetID)
		}
	}
	// An unbound color can be saved; generation reports that color as missing.
	if len(ids) == 0 {
		return nil
	}
	if pid < 1 {
		return fmt.Errorf("请先创建商品并上传原图，再关联颜色规格")
	}
	if _, _, err := a.recognitionSources(q, pid, ids, false); err != nil {
		return fmt.Errorf("颜色规格原图不可用，请选择本商品的有效原图")
	}
	return nil
}
