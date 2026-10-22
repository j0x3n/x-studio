package creative

import (
	"errors"
	"fmt"
	"strings"
	"xstudio/internal/core"
)

// 细节缺实拍时生成示意；尺寸可按已填资料展示参数，真假和包装不能猜测。
func (a *Module) adaptDetailItems(product core.Product, items []Item, options ...Params) error {
	params := Params{}
	if len(options) > 0 {
		params = options[0]
	}
	for i := range items {
		item := &items[i]
		detail := item.Slot == "main3" || item.Slot == "d3"
		size := item.Slot == "main4" || item.Slot == "d5"
		if (!detail && !size) || (item.ProductMode != "photo" && item.ProductMode != "pixel_lock") {
			continue
		}
		_, err := a.selectedPhotos(product, item.TemplateSnapshot)
		if err == nil {
			continue
		}
		var status *statusError
		if !errors.As(err, &status) || status.status != 409 {
			return err
		}
		t := item.TemplateSnapshot
		if size {
			label := knownSizeLabel(product, params)
			if label == "" {
				continue
			}
			t.ProductMode, t.Inferred = "redraw", true
			t.Name += "（资料参数展示）"
			t.Purpose = "按提供的尺寸资料展示参数，画面不作为实物测量证据"
			t.Prompt = "Product specification image. Show the exact product from the references on a simple neutral background with a clean, legible size label. Product: {商品}. Typeset only the supplied size text: {文字}. These are user-supplied specifications, not a photographed measurement. No ruler, coins, measuring hands, measurement marks or invented values. Do not estimate dimensions from the photo."
			t.PhotoCodes = []string{"A1", "A2"}
			t.Texts, t.ProductBox, t.StyleRefs = nil, nil, nil
			item.Texts = []ExpectedText{{Key: "size", Text: "尺寸：" + label, Critical: true}}
			item.ProductMode, item.TemplateSnapshot = "redraw", t
			continue
		}
		t.ProductMode, t.Inferred = "redraw", true
		t.Name += "（AI 示意）"
		t.Purpose = "根据已有商品图补充的细节示意，未拍到的结构需人工核对"
		t.Prompt = "Tightly cropped macro product photograph of the exact target product. Focus on one detail region {i} that is actually visible in the source, such as the surface, an edge or a visible connection. The detail must occupy 70–90% of the frame with very little empty background; crop part of the product at the image edges instead of showing the full assortment or a small complete product in the distance. Preserve its actual design, natural surface and true colors. Do not invent unseen backs, fasteners, markings or microscopic texture. Product: {商品}. No text, no hallmark, no measurement ruler, no authenticity comparison."
		t.Texts, t.ProductBox, t.StyleRefs = nil, nil, nil
		item.ProductMode, item.TemplateSnapshot = "redraw", t
	}
	return nil
}

func knownSizeLabel(product core.Product, params Params) string {
	labels := []string{}
	for _, size := range params.Sizes {
		if size.MM <= 0 {
			continue
		}
		label := strings.TrimSpace(size.Label)
		if label == "" {
			label = fmt.Sprintf("%g mm", size.MM)
		} else if !strings.Contains(strings.ToLower(label), "mm") && !strings.Contains(label, "毫米") {
			label += fmt.Sprintf("（%g mm）", size.MM)
		}
		labels = append(labels, label)
	}
	if len(labels) > 0 {
		return strings.Join(labels, " / ")
	}
	label := factValue(product.Info["size"])
	if label == "" || strings.Contains(label, "待") || strings.Contains(label, "未知") || strings.Contains(label, "未测") || strings.Contains(label, "不详") || strings.Contains(label, "不确定") {
		return ""
	}
	if product.Category != nil {
		for _, attr := range product.Category.Attrs {
			if attr.Key == "size" {
				label = factUnit(label, attr.Unit)
				break
			}
		}
	}
	return label
}
