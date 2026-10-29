package copywriting

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"os"

	"xstudio/internal/core"
	"xstudio/internal/imaging"
	"xstudio/internal/media"
)

// 标题沿用商品的原图选择和目标款说明，不能从其他颜色或 AI 图猜本款事实。
func (a *Module) titleContent(p core.Product, input core.Object) (any, int, error) {
	photos, err := a.Photos(p.ID)
	if err != nil {
		return nil, 0, fmt.Errorf("读取商品原图失败")
	}
	current := []core.Photo{}
	for _, ph := range photos {
		if !ph.Stale {
			current = append(current, ph)
		}
	}
	refs := media.References(p, current, 3, false)
	if ids := media.ReferenceIDs(p); len(ids) > 0 && len(refs) != len(ids) {
		return nil, 0, fmt.Errorf("部分指定原图已不可用，请在出图依据中重新选择")
	}
	if len(refs) == 0 {
		return core.JS(input), 0, nil
	}
	input["image_brief"] = media.ImageBrief(p)
	ids := []int64{}
	for _, ph := range refs {
		ids = append(ids, ph.ID)
	}
	input["reference_asset_ids"] = ids
	content := []core.Object{{"type": "text", "text": core.JS(input)}}
	root, err := os.OpenRoot(a.Dir(p.ID))
	if err != nil {
		return nil, 0, fmt.Errorf("商品原图目录无法读取")
	}
	defer root.Close()
	for _, ph := range refs {
		raw, err := root.ReadFile(ph.File)
		if err != nil {
			return nil, 0, fmt.Errorf("商品原图无法读取，请检查或重新上传")
		}
		im, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, 0, fmt.Errorf("商品原图格式不正确，请重新上传")
		}
		im = imaging.Geometry(im, imaging.ReadExif(raw).Orientation, ph.Rotate, ph.Crop)
		var data bytes.Buffer
		if err := jpeg.Encode(&data, imaging.Resize(im, 1024), &jpeg.Options{Quality: 85}); err != nil {
			return nil, 0, fmt.Errorf("准备标题参考图失败")
		}
		content = append(content, core.Object{"type": "image_url", "image_url": core.Object{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data.Bytes())}})
	}
	return content, len(refs), nil
}
