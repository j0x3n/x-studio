package creative

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"path/filepath"
	"strings"
	"xstudio/internal/core"
)

type ScenePlateUse struct {
	Applied bool   `json:"applied"`
	Reason  string `json:"reason,omitempty"`
}

type scenePlateEdit struct {
	canvas *image.NRGBA
	mask   *image.Alpha // 不透明处锁定，商品框透明处允许编辑。
	box    image.Rectangle
}

// 文字详情接入 HTML 排字前只复用无字静物图；微距、白底和证据位保留各自的构图。
func scenePlateSkipReason(item Item, params Params) string {
	if b := item.TemplateSnapshot.BrandPlan; b != nil && b.Protected == "" {
		return "品牌内容方案采用已确认的逐图画面要求"
	}
	plate := item.SceneSnapshot.Plate
	if plate == nil {
		return "未设置定场图"
	}
	if heroOverridesScene(item) {
		return "首图使用所选摄影风格，未复用定场图"
	}
	if item.TemplateSnapshot.MainVisual != nil {
		return "浅色画册主图组使用整图设计"
	}
	if params.UseScenePlate != nil && !*params.UseScenePlate {
		return "本套已关闭定场图复用"
	}
	if item.ProductMode != "redraw" {
		return "此位置按模特、实拍或独立版式生成"
	}
	if item.TemplateSnapshot.PackagingReference != nil {
		return "包装展示使用锁定道具参考图和独立构图"
	}
	if item.TemplateSnapshot.Inferred || item.Slot == "main3" || item.Slot == "d3" || item.Slot == "white" {
		return "细节、参数示意和白底图使用独立构图"
	}
	for _, text := range item.Texts {
		if text.Text != "" && !composedDetail(item) {
			return "此位置含图上文字，沿用原版式"
		}
	}
	if plate.Box == nil || !validBox(plate.Box[:]) {
		return "锁定定场图没有有效商品框"
	}
	width, height := imageSize(item.TemplateSnapshot.GenSize)
	if plate.Size != item.TemplateSnapshot.GenSize || plate.Width != width || plate.Height != height {
		return "定场图与模板尺寸不同，沿用原构图"
	}
	return ""
}

func (a *Module) prepareScenePlate(item Item, params Params) (*scenePlateEdit, *ScenePlateUse, error) {
	plate := item.SceneSnapshot.Plate
	if plate == nil {
		return nil, nil, nil
	}
	if reason := scenePlateSkipReason(item, params); reason != "" {
		return nil, &ScenePlateUse{Reason: reason}, nil
	}
	width, height := imageSize(item.TemplateSnapshot.GenSize)
	root, err := filepath.Abs(filepath.Join(a.Cfg.DataDir, "scenes"))
	if err != nil {
		return nil, nil, err
	}
	name, err := filepath.Rel(root, plate.Path)
	if err != nil {
		return nil, nil, fmt.Errorf("读取锁定定场图失败，请重新锁定：%w", err)
	}
	canvas, err := loadImage(root, filepath.ToSlash(name))
	if err != nil {
		return nil, nil, fmt.Errorf("读取锁定定场图失败，请重新锁定：%w", err)
	}
	if canvas.Rect.Size() != image.Pt(width, height) {
		return nil, nil, fmt.Errorf("锁定定场图文件尺寸与快照不符，请重新生成并锁定")
	}
	box := image.Rect(
		int(math.Floor(plate.Box[0]*float64(width))),
		int(math.Floor(plate.Box[1]*float64(height))),
		int(math.Ceil((plate.Box[0]+plate.Box[2])*float64(width))),
		int(math.Ceil((plate.Box[1]+plate.Box[3])*float64(height))),
	).Intersect(canvas.Rect)
	mask := image.NewAlpha(canvas.Rect)
	draw.Draw(mask, mask.Rect, image.NewUniform(color.Alpha{A: 255}), image.Point{}, draw.Src)
	draw.Draw(mask, box, image.Transparent, image.Point{}, draw.Src)
	return &scenePlateEdit{canvas: canvas, mask: mask, box: box}, &ScenePlateUse{Applied: true}, nil
}

func (edit *scenePlateEdit) prompt() string {
	return fmt.Sprintf("\nLocked scene plate: reference image 1 is the fixed empty scene, NOT a product reference. References 2 onward show only the target product. Insert that exact product and its natural contact shadow ONLY inside the transparent mask rectangle (pixels x=%d..%d, y=%d..%d, origin at top left). Match the plate's existing camera, perspective and light. The scene rectangle takes priority over decorative template framing and background defaults. Keep the complete product and shadow within this region without clipping. Preserve every background and prop outside it; do not move props, crop, zoom or add text. Change the product viewing angle for an alternative version only within this fixed scene.", edit.box.Min.X, edit.box.Max.X, edit.box.Min.Y, edit.box.Max.Y)
}

// 服务商可能忽略 mask；在本地恢复框外所有像素，不能只依赖提示词。
func (edit *scenePlateEdit) restore(generated *image.NRGBA) (*image.NRGBA, error) {
	if generated.Rect != edit.canvas.Rect {
		return nil, fmt.Errorf("定场图局部重绘返回尺寸不正确")
	}
	out := nrgba(generated)
	draw.DrawMask(out, out.Rect, edit.canvas, image.Point{}, edit.mask, image.Point{}, draw.Over)
	return out, nil
}

func sceneBackgroundCheck(output, canvas *image.NRGBA, mask *image.Alpha) PixelCheck {
	if output.Rect != canvas.Rect || mask.Rect != canvas.Rect {
		return PixelCheck{MaxDiff: 255}
	}
	check := PixelCheck{Pass: true}
	for y := 0; y < canvas.Rect.Dy(); y++ {
		for x := 0; x < canvas.Rect.Dx(); x++ {
			if mask.AlphaAt(x, y).A != 255 {
				continue
			}
			got, want := output.NRGBAAt(x, y), canvas.NRGBAAt(x, y)
			check.MaxDiff = max(check.MaxDiff, abs(int(got.R)-int(want.R)), abs(int(got.G)-int(want.G)), abs(int(got.B)-int(want.B)), abs(int(got.A)-int(want.A)))
		}
	}
	check.Pass = check.MaxDiff == 0
	return check
}

func scenePlateApplied(item Item) bool {
	return item.Hard.ScenePlate != nil && item.Hard.ScenePlate.Applied
}

func packagingGeometryApplied(item Item) bool {
	return item.TemplateSnapshot.PackagingReference != nil && item.TemplateSnapshot.PackagingReference.Geometry != nil
}

func (a *Module) savedScenePlate(item Item) (*scenePlateEdit, error) {
	canvas, err := loadImage(a.ListingDir(item.ListingID), item.CanvasFile)
	if err != nil {
		return nil, err
	}
	maskName := strings.TrimSuffix(item.CanvasFile, filepath.Ext(item.CanvasFile)) + "-mask.png"
	mask, err := loadImage(a.ListingDir(item.ListingID), maskName)
	if err != nil {
		return nil, err
	}
	return &scenePlateEdit{canvas: canvas, mask: alphaImage(mask)}, nil
}

func scenePlateOp(use *ScenePlateUse, item Item) core.Object {
	if use == nil {
		return nil
	}
	out := core.Object{"applied": use.Applied, "reason": use.Reason}
	if use.Applied {
		out["scene_id"] = item.SceneSnapshot.ID
		out["size"] = item.SceneSnapshot.Plate.Size
		out["product_box"] = item.SceneSnapshot.Plate.Box
	}
	return out
}
