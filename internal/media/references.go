package media

import (
	"encoding/json"
	"slices"
	"strings"
	"xstudio/internal/core"
)

// ReferenceIDs 为空时自动挑选；指定时只使用选中的图，避免混入别的颜色或款式。
func ReferenceIDs(p core.Product) []int64 {
	var ids []int64
	_ = json.Unmarshal([]byte(core.JS(p.Info["image_reference_ids"])), &ids)
	return ids
}

func ImageBrief(p core.Product) string {
	brief, _ := p.Info["image_brief"].(string)
	return strings.TrimSpace(brief)
}

func References(p core.Product, photos []core.Photo, limit int, allowAI bool) []core.Photo {
	out := []core.Photo{}
	ids := ReferenceIDs(p)
	add := func(ph core.Photo) {
		if len(out) >= limit || ph.Media == "video" || ph.Kind == "output" || (!allowAI && AIMade(ph)) || ph.EnhanceCheck["pending"] == true {
			return
		}
		if slices.ContainsFunc(out, func(v core.Photo) bool { return v.ID == ph.ID }) {
			return
		}
		out = append(out, ph)
	}
	if len(ids) > 0 {
		for _, id := range ids {
			for _, ph := range photos {
				if ph.ID == id {
					add(ph)
				}
			}
		}
		return out
	}
	for _, ph := range photos {
		if !AIMade(ph) && (ph.Code != "" || ph.ViewCode == "") {
			add(ph)
		}
	}
	if allowAI {
		for _, ph := range photos {
			if AIMade(ph) {
				add(ph)
			}
		}
	}
	return out
}

// GeneratedBase 允许各品类的视角补图；旧 HTML 流程的 FillBase 仍只允许场景和白底图。
func GeneratedBase(code string) (string, bool) {
	base, ok := strings.CutSuffix(code, AISuffix)
	return base, ok && CodePattern.MatchString(base) && !strings.Contains(base, "_")
}
