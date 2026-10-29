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
				out = append(out, adaptView(view, style))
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
			out = append(out, adaptView(core.CategoryView{Key: v.key, Name: v.name, Code: v.code, Hint: v.hint}, style))
		}
	}
	return out
}

func adaptView(view core.CategoryView, style string) core.CategoryView {
	wear := WearType(style)
	if view.Key == "back" && (view.Hint == "" || view.Hint == "耳针、耳夹、扣头、绳结" || view.Hint == "扣头、绳结、背面或固定结构") {
		switch wear {
		case "bracelet":
			view.Hint = "扣头、调节链、弹力绳结等连接处"
		case "necklace":
			view.Hint = "龙虾扣、延长链、吊坠扣头或背面"
		case "ring":
			view.Hint = "戒托背面、活口调节处或内圈结构"
		case "hair_accessory":
			view.Hint = "夹齿、弹簧夹、发簪背面等固定结构"
		case "earring":
			view.Hint = "耳针、耳夹、耳堵或背面结构"
		}
	}
	if view.Key == "wear" && view.Hint == "" {
		switch wear {
		case "bracelet":
			view.Hint = "手腕正面或自然抬手佩戴"
		case "necklace":
			view.Hint = "颈部锁骨正面或半身佩戴"
		case "ring":
			view.Hint = "手指自然佩戴"
		case "hair_accessory":
			view.Hint = "发间或脑后实际佩戴效果"
		case "earring":
			view.Hint = "耳部正面、侧脸或半身佩戴"
		}
	}
	return view
}
