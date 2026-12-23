package creative

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"xstudio/internal/core"
)

var (
	numberRE      = regexp.MustCompile(`\d+(?:\.\d+)?`)
	lengthRE      = regexp.MustCompile(`(\d+(?:\.\d+)?)(?:\s*(?:cm|厘米)?\s*[/／、或]\s*\d+(?:\.\d+)?)*\s*(?:cm|厘米)`)
	diameterRE    = regexp.MustCompile(`(?i)^\s*(\d+(?:\.\d+)?)\s*(mm|毫米|cm|厘米)?(?:\s*[-–—~～至]\s*(\d+(?:\.\d+)?)\s*(mm|毫米|cm|厘米)?)?\s*$`)
	bareMeasureRE = regexp.MustCompile(`^[\d\s.\-–—~～至×xX*/／、,，]+$`)
)

// productFacts 把商品资料按品类字段的中文名和单位写出来（如「珠径：3.3–3.8 mm」），跳过 auto_* 开关。
func productFacts(product core.Product) string {
	done := map[string]bool{}
	facts := []string{}
	add := func(key, label, unit string) {
		done[key] = true
		value := factValue(product.Info[key])
		if value == "" || strings.HasPrefix(key, "auto_") || key == "image_reference_ids" || key == "image_brief" || key == "color_variants" {
			return
		}
		value = factUnit(value, unit)
		facts = append(facts, label+"："+value)
	}
	if product.Category != nil {
		for _, attr := range product.Category.Attrs {
			add(attr.Key, attr.Label, attr.Unit)
		}
	}
	keys := []string{}
	for key := range product.Info {
		if !done[key] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		add(key, key, "")
	}
	return strings.Join(facts, "；")
}

func factUnit(value, unit string) string {
	if unit != "" && numberRE.MatchString(value) && bareMeasureRE.MatchString(value) {
		return value + " " + unit
	}
	return value
}

// Only an explicitly identified bead diameter can drive bead counts or ear scale.
// Generic dimensions (a bottle, hoop or pendant) are not bead diameters.
func beadDiameter(product core.Product) (float64, float64, bool) {
	unit, bead := "", false
	if product.Category != nil {
		for _, attr := range product.Category.Attrs {
			if attr.Key == "size" {
				unit = attr.Unit
				bead = strings.Contains(attr.Label, "珠径") || strings.Contains(attr.Hint, "珠径")
			}
		}
	}
	cut := stringValue(product.Info["cut"])
	style := stringValue(product.Info["style"])
	if !bead && (cut == "圆珠" || strings.Contains(style, "手串") || strings.Contains(style, "珠链")) && (unit == "mm" || unit == "毫米" || unit == "") {
		bead = true
	}
	if cut != "" && cut != "圆珠" {
		return 0, 0, false
	}
	if strings.Contains(style, "摆件") || strings.Contains(style, "吊坠") {
		return 0, 0, false
	}
	if !bead {
		return 0, 0, false
	}
	m := diameterRE.FindStringSubmatch(stringValue(product.Info["size"]))
	if m == nil {
		return 0, 0, false
	}
	leftUnit, rightUnit := strings.ToLower(m[2]), strings.ToLower(m[4])
	if leftUnit == "" {
		leftUnit = rightUnit
	}
	if leftUnit == "" {
		leftUnit = strings.ToLower(unit)
	}
	if rightUnit == "" {
		rightUnit = leftUnit
	}
	convert := func(raw, u string) float64 {
		v, _ := strconv.ParseFloat(raw, 64)
		switch u {
		case "cm", "厘米":
			return v * 10
		case "mm", "毫米":
			return v
		}
		return 0
	}
	lo := convert(m[1], leftUnit)
	hi := lo
	if m[3] != "" {
		hi = convert(m[3], rightUnit)
	}
	return lo, hi, lo >= 1 && hi >= lo && hi <= 30
}
func factValue(value any) string {
	if list, ok := value.([]any); ok {
		words := []string{}
		for _, v := range list {
			words = append(words, stringValue(v))
		}
		return strings.Join(words, "、")
	}
	if b, ok := value.(bool); ok && !b {
		return ""
	}
	return strings.TrimSpace(stringValue(value))
}

// beadScale 按珠径和链长算出真实比例：满串大约多少颗、佩戴时颈宽/腕宽里大约几颗。
// 返回给生图的英文说明和给复核的中文说明；资料不够时都为空。
func beadScale(product core.Product) (string, string) {
	lo, hi, ok := beadDiameter(product)
	if !ok {
		return "", ""
	}
	mm := (lo + hi) / 2
	label := factUnit(strings.TrimSpace(stringValue(product.Info["size"])), "mm")
	en := []string{fmt.Sprintf("Real-world scale: each bead or pearl is about %.1f mm in diameter (provided specification: %s). Keep the supplied range; the midpoint is only a composition guide.", mm, label)}
	zh := []string{fmt.Sprintf("珠径约 %.1f mm（资料 %s，范围中值仅作构图参考）", mm, label)}
	wear := wearType(stringValue(product.Info["style"]))
	length := strandLength(product)
	if (wear == "necklace" || wear == "bracelet") && length > 0 {
		count := int(math.Round(length * 10 / mm))
		en = append(en, fmt.Sprintf("A %g cm strand fully beaded with them holds about %d beads packed closely side by side.", length, count))
		zh = append(zh, fmt.Sprintf("%g cm 满串约 %d 颗", length, count))
	}
	switch {
	case wear == "necklace" && length > 0:
		half := int(math.Round(length * 5 / mm))
		en = append(en, fmt.Sprintf("Worn and seen from the front, the visible half of the strand (about %g cm, from one side of the neck around the collarbone to the other) holds about %d beads; in a flat lay the whole strand is a long, dense line of tiny beads.", length/2, half))
		zh = append(zh, fmt.Sprintf("佩戴正面能看到约半串（约 %g cm，沿链子从颈侧绕到另一侧）约 %d 颗", length/2, half))
	case wear == "bracelet" && length > 0:
		half := int(math.Round(length * 5 / mm))
		en = append(en, fmt.Sprintf("Worn, the visible top half of the bracelet (about %g cm) holds about %d beads.", length/2, half))
		zh = append(zh, fmt.Sprintf("佩戴时手腕正面能看到约半圈（约 %g cm）约 %d 颗", length/2, half))
	case wear == "earring":
		en = append(en, fmt.Sprintf("Worn, the pearl is about %.0f%% of the earlobe height (earlobe about 17 mm).", mm/17*100))
		zh = append(zh, fmt.Sprintf("约为耳垂高度（约 17 mm）的 %.0f%%", mm/17*100))
	}
	if mm <= 5 && (wear == "necklace" || wear == "bracelet") {
		en = append(en, "These are small seed-size beads: draw many small beads at true scale, never fewer and larger beads. If the reference shows only part of the strand beaded, keep the same proportion as the reference.")
	}
	return strings.Join(en, " "), strings.Join(zh, "；")
}

// strandLength 从上架参数的链长/手围行，或资料亮点里找第一个厘米数。
func strandLength(product core.Product) float64 {
	texts := []string{}
	if rows, ok := product.Content["params"].([]any); ok {
		for _, row := range rows {
			if cells, ok := row.([]any); ok && len(cells) >= 2 {
				name := stringValue(cells[0])
				if strings.Contains(name, "长") || strings.Contains(name, "围") {
					texts = append(texts, stringValue(cells[1]))
				}
			}
		}
	}
	texts = append(texts, stringValue(product.Info["highlights"]))
	for _, text := range texts {
		if m := lengthRE.FindStringSubmatch(text); m != nil {
			v, _ := strconv.ParseFloat(m[1], 64)
			if v >= 5 && v <= 120 {
				return v
			}
		}
	}
	return 0
}
