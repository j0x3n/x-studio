package creative

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"xstudio/internal/core"
)

const (
	heroCopyVersion = 4
	heroHeadlineKey = "hero_headline"
)

type HeroCopy struct {
	Headline string `json:"headline"`
}

type heroCopyFacts struct {
	Category string `json:"category,omitempty"`
	Fact     string `json:"fact,omitempty"`
	Colors   string `json:"colors,omitempty"`
}

func marketingHero(item Item) bool {
	design := item.TemplateSnapshot.HeroDesign
	return design != nil && design.Version == heroCopyVersion
}

func shortHeroLine(text string, maxLength int) bool {
	return strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= maxLength &&
		strings.IndexFunc(text, unicode.IsControl) < 0 && !strings.ContainsAny(text, "\u2028\u2029")
}

func validateHeroHeadline(text string) error {
	if !shortHeroLine(text, 8) {
		return problem(400, "首图创作标题须为 1–8 个字的单行短句")
	}
	// This field is for a creative line. Specs and choices come from product data.
	upper := strings.ToUpper(text)
	if strings.IndexFunc(upper, unicode.IsDigit) >= 0 || strings.ContainsAny(upper, "¥￥%％") {
		return problem(400, "首图创作标题不能填写规格、价格或优惠")
	}
	for _, claim := range []string{
		"天然", "纯银", "纯金", "真金", "镀", "金针", "银针", "无瑕", "强光", "特级", "顶级", "珠径",
		"低敏", "过敏", "不掉色", "证书", "质保", "包邮", "包退", "包换", "退换", "只换不修",
		"限时", "立减", "到手价", "优惠", "特价", "免息",
	} {
		if strings.Contains(upper, claim) {
			return problem(400, "首图创作标题请使用情绪或穿搭表达")
		}
	}
	return nil
}

func productHeroCopyFacts(product core.Product, colors []string) heroCopyFacts {
	out := heroCopyFacts{}
	if c := product.Category; c != nil {
		name, style := strings.TrimSpace(c.Name), factValue(product.Info["style"])
		category := name
		if c.Key == "pearl" {
			switch pearl := factValue(product.Info["pearl_type"]); pearl {
			case "淡水", "海水", "爱迪生", "巴洛克":
				category = pearl + category
			}
		}
		if style != "" {
			if strings.HasPrefix(style, category) {
				category = style
			} else {
				category += strings.TrimPrefix(style, name)
			}
		}
		if shortHeroLine(category, 10) {
			out.Category = category
		}
		for _, attr := range c.Attrs {
			unit := strings.ToLower(strings.TrimSpace(attr.Unit))
			if attr.Key != "size" || !strings.Contains(attr.Label, "珠径") || (unit != "mm" && unit != "毫米") {
				continue
			}
			if lo, hi, ok := beadDiameter(product); ok {
				if lo == hi {
					out.Fact = fmt.Sprintf("珠径 %g mm", lo)
				} else {
					out.Fact = fmt.Sprintf("珠径 %g–%g mm", lo, hi)
				}
			}
			break
		}
	}
	if len(colors) > 1 {
		out.Colors = heroLabel(len(colors))
	}
	return out
}

func heroCopyTexts(headline string, facts heroCopyFacts) []ExpectedText {
	texts := []ExpectedText{{Key: heroHeadlineKey, Text: strings.TrimSpace(headline), Critical: true}}
	for _, text := range []ExpectedText{
		{Key: "hero_category", Text: facts.Category, Critical: true},
		{Key: "hero_fact", Text: facts.Fact, Critical: true},
		{Key: "hero_colors", Text: facts.Colors, Critical: true},
	} {
		if text.Text != "" {
			texts = append(texts, text)
		}
	}
	return texts
}

func validateHeroCopyTexts(texts []ExpectedText) error {
	if len(texts) == 0 || texts[0].Key != heroHeadlineKey {
		return problem(400, "缺少首图创作标题")
	}
	if err := validateHeroHeadline(texts[0].Text); err != nil {
		return err
	}
	last := 0
	for _, text := range texts[1:] {
		var order, limit int
		switch text.Key {
		case "hero_category":
			order, limit = 1, 10
		case "hero_fact":
			order, limit = 2, 18
		case "hero_colors":
			order, limit = 3, 8
		}
		if order <= last || !shortHeroLine(text.Text, limit) {
			return problem(400, "首图事实标签格式不正确")
		}
		last = order
	}
	return nil
}

func (a *Module) validateHeroCopyWords(product core.Product, texts []ExpectedText) error {
	var hard Hard
	err := a.applyWordChecks(product, &hard, texts)
	if err != nil {
		return err
	}
	if len(hard.Banned) != 0 {
		return problem(400, "首图文案含有不可使用的词语，请调整")
	}
	return nil
}

func heroCopyRevision(item Item) string {
	base := ""
	if item.Hard.Layout != nil {
		base = item.Hard.Layout.BaseSHA256
	}
	data := core.JS(core.Object{
		"item": item.ID, "base_asset": item.OutputAssetID, "base": base,
		"design": item.TemplateSnapshot.HeroDesign, "export": item.TemplateSnapshot.Export, "texts": item.Texts,
	})
	return fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
}
