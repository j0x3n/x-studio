package pipeline

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
	"xstudio/internal/core"
	"xstudio/internal/media"
)

var codePattern = regexp.MustCompile(`^[A-Z][0-9]{1,2}(?:_[\p{L}\p{N}_-]+)?$`)

func validatePhoto(p Photo, categories ...*core.Category) error {
	_, generatedView := media.GeneratedBase(p.Code)
	generatedView = generatedView && p.Op["feature"] == "views_generate"
	if p.AIGenerated && p.Code != "" && !allowedFillCode(p.Code) && !generatedView {
		var category *core.Category
		if len(categories) > 0 {
			category = categories[0]
		}
		return errors.New("AI 生成照片只能使用 " + photoCodeLabels(category, "A1_AI", "E1_AI", "E2_AI", "E3_AI") + " 编号")
	}
	if !p.AIGenerated && strings.HasSuffix(p.Code, media.AISuffix) {
		return errors.New("_AI 是 AI 补图保留后缀，请换一个拍摄编号")
	}
	if p.Code != "" && (!codePattern.MatchString(p.Code) || utf8.RuneCountInString(p.Code) > 60) {
		return errors.New("拍摄编号格式不正确")
	}
	if strings.HasSuffix(p.Code, "_白底") || strings.HasSuffix(p.Code, "_透明") {
		return errors.New("白底、透明是输出文件保留后缀，请换一个拍摄编号")
	}
	if p.Rotate != 0 && p.Rotate != 90 && p.Rotate != 180 && p.Rotate != 270 {
		return errors.New("旋转角度只能是 0、90、180、270")
	}
	if p.Crop != nil {
		if len(p.Crop) != 4 {
			return errors.New("裁剪必须是 [x,y,w,h]")
		}
		c := p.Crop
		if c[0] < 0 || c[1] < 0 || c[2] <= 0 || c[3] <= 0 || c[0]+c[2] > 1.00000001 || c[1]+c[3] > 1.00000001 {
			return errors.New("裁剪范围必须在图片比例 0–1 之间")
		}
	}
	return nil
}
