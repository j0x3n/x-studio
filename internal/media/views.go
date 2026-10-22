package media

import (
	"slices"
	"strings"
	"xstudio/internal/core"
)

func ViewGroup(style string) string {
	switch {
	case strings.Contains(style, "项链"), strings.Contains(style, "颈链"), strings.Contains(style, "锁骨链"):
		return "strand"
	case strings.Contains(style, "耳"):
		return "small"
	case strings.Contains(style, "手链"), strings.Contains(style, "手串"), strings.Contains(style, "手镯"):
		return "strand"
	default:
		return "small"
	}
}

func ProductViews(p core.Product) []core.CategoryView {
	style, _ := p.Info["style"].(string)
	group := ViewGroup(style)
	out := []core.CategoryView{}
	if p.Category != nil {
		for _, view := range p.Category.Views {
			if slices.Contains(view.Groups, group) {
				out = append(out, view)
			}
		}
	}
	if len(out) == 0 {
		// 没配置专属视角的品类也能从一张货源图开始。
		for _, v := range []struct{ key, name, code, hint string }{
			{"front", "商品全貌", "A1", "能看清目标商品即可，不限拍摄角度"},
			{"angle", "侧面视角", "A2", "补充厚度、结构和立体感"},
			{"close", "局部近景", "B2", "放大已有照片中可见的局部"},
			{"macro", "表面微距", "B1", "展示可见的材质和表面纹理"},
			{"back", "背面和连接处", "B5", "背面、开口、扣头等，可补充文字描述"},
			{"scene", "使用场景", "E1", "根据商品类型生成使用或陈列场景"},
		} {
			out = append(out, core.CategoryView{Key: v.key, Name: v.name, Code: v.code, Hint: v.hint})
		}
	}
	return out
}
