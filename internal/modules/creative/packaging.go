package creative

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/media"
	"xstudio/internal/propappearance"
)

const packagingTemplate = "workbench_packaging_display"
const packagingLabel = "包装展示（AI 示意）"

type PackagingReference struct {
	core.PackagingProp
	SHA256   string                   `json:"sha256"`
	Products []packagingProductSource `json:"products,omitempty"`
	Brief    string                   `json:"image_brief,omitempty"`
	Geometry *PackagingGeometry       `json:"geometry,omitempty"`
}

type PackagingGeometry struct {
	Version    int                                `json:"version"`
	Spec       geometry.Spec                      `json:"spec"`
	Camera     geometry.Camera                    `json:"camera"`
	ProductBox [4]float64                         `json:"product_box"`
	SizeBasis  string                             `json:"size_basis"`
	Appearance *propappearance.AppearanceSnapshot `json:"appearance,omitempty"`
}

type packagingProductSource struct {
	AssetID int64  `json:"asset_id"`
	SHA256  string `json:"sha256"`
}

func (a *Module) packagingReference(ctx context.Context, p core.Product, id int64, allowArchived bool) (PackagingReference, image.Image, error) {
	ref, err := a.PackagingProp(ctx, id, allowArchived)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && ref.ShopID != nil && *ref.ShopID != p.ShopID) {
		return PackagingReference{}, nil, problem(409, "所选包装道具不可用，请为当前店铺选择已锁定主参考图的盒子托盘")
	}
	if err != nil {
		return PackagingReference{}, nil, err
	}
	return a.readPackagingReference(ref)
}

func (a *Module) readPackagingReference(ref core.PackagingProp) (PackagingReference, image.Image, error) {
	root, err := filepath.Abs(filepath.Join(a.Cfg.DataDir, "props"))
	if err != nil {
		return PackagingReference{}, nil, err
	}
	name, err := filepath.Rel(root, ref.File)
	if err != nil || !filepath.IsLocal(name) || !strings.HasPrefix(filepath.ToSlash(name), strconv.FormatInt(ref.ID, 10)+"/") {
		return PackagingReference{}, nil, problem(409, "包装主参考图不可用，请重新锁定主参考图")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return PackagingReference{}, nil, problem(409, "包装主参考图不可用，请重新锁定主参考图")
	}
	defer dir.Close()
	file, err := dir.Open(name)
	if err != nil {
		return PackagingReference{}, nil, problem(409, "包装主参考图不可用，请重新锁定主参考图")
	}
	defer file.Close()
	limit := int64(20 << 20)
	if ref.AppearanceID != nil {
		limit = propappearance.MaxFileBytes
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return PackagingReference{}, nil, problem(409, "包装主参考图不可用，请重新锁定主参考图")
	}
	if ref.AppearanceID != nil {
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || format != "png" || !propappearance.ValidImageSize(config.Width, config.Height) {
			return PackagingReference{}, nil, problem(409, "包装材质主图不可用，请重新确认材质效果图")
		}
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return PackagingReference{}, nil, problem(409, "包装主参考图不可用，请重新锁定主参考图")
	}
	ref.File = filepath.ToSlash(name)
	return PackagingReference{PackagingProp: ref, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}, im, nil
}

func (a *Module) preparePackaging(ctx context.Context, p core.Product, item *Item, binding *int64, workbench bool) error {
	id := int64(0)
	if binding != nil {
		id = *binding
	}
	if item.TemplateKey != packagingTemplate {
		if workbench && item.Slot == "d7" && id != 0 {
			return problem(409, "此包装模板不使用道具库参考图，请改用包装展示模板或取消包装道具")
		}
		return nil
	}
	if id == 0 {
		return problem(409, "请选择已锁定主参考图的包装道具")
	}
	u, err := a.User(item.CreatedBy)
	if err != nil || u.Disabled || u.Role.Scope == "shares" || !u.Has(core.ProductView) {
		return problem(409, "当前账号无法使用包装道具")
	}
	ref, _, err := a.packagingReference(ctx, p, id, false)
	if err != nil {
		return err
	}
	if !a.CanUsePackagingProp(u, ref.PackagingProp) {
		return problem(409, "当前账号无法使用包装道具")
	}
	if len(media.ReferenceIDs(p)) > 2 {
		return problem(409, "包装展示最多使用两张指定商品原图，请减少出图参考图或略过包装展示")
	}
	photos, err := a.Photos(p.ID)
	if err != nil {
		return err
	}
	photos = media.References(p, slices.DeleteFunc(photos, func(ph core.Photo) bool { return ph.Stale }), 2, false)
	if len(photos) == 0 || (len(media.ReferenceIDs(p)) > 0 && len(photos) != len(media.ReferenceIDs(p))) {
		return problem(409, "包装展示缺少可用的商品原图")
	}
	for _, photo := range photos {
		im, err := a.sourceImage(photo)
		if err != nil {
			return problem(409, "包装展示的商品原图不可用，请重新选择")
		}
		data, err := pngBytes(im)
		if err != nil {
			return err
		}
		ref.Products = append(ref.Products, packagingProductSource{AssetID: photo.ID, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	ref.Brief = media.ImageBrief(p)
	if ref.Source == "model" || ref.AppearanceID != nil {
		var model struct {
			Version     int           `json:"version"`
			Spec        geometry.Spec `json:"spec"`
			SizeBasis   string        `json:"size_basis"`
			ConfirmedAt string        `json:"confirmed_at"`
		}
		if json.Unmarshal([]byte(core.JS(ref.Model)), &model) != nil || model.Version < 1 || model.ConfirmedAt == "" {
			return problem(409, "包装模型未确认，请重新选择")
		}
		if err = geometry.Validate(model.Spec); err != nil {
			return problem(409, "包装模型参数不可用，请重新确认")
		}
		width, height := imageSize(item.TemplateSnapshot.GenSize)
		camera := geometry.FitCamera(model.Spec, 30, 30, int(float64(width)*0.45), int(float64(height)*0.50))
		camera.SpanCM /= 0.50
		yaw, pitch := camera.Yaw*math.Pi/180, camera.Pitch*math.Pi/180
		right := [3]float64{math.Cos(yaw), math.Sin(yaw), 0}
		up := [3]float64{-math.Sin(yaw) * math.Sin(pitch), math.Cos(yaw) * math.Sin(pitch), math.Cos(pitch)}
		dx, dy := 0.22*float64(width)/float64(height)*camera.SpanCM, -0.01*camera.SpanCM
		for i := range camera.Target {
			camera.Target[i] -= right[i] * dx
			camera.Target[i] += up[i] * dy
		}
		ref.Geometry = &PackagingGeometry{Version: model.Version, Spec: model.Spec, Camera: camera, ProductBox: [4]float64{0.06, 0.34, 0.34, 0.40}, SizeBasis: model.SizeBasis}
		if ref.AppearanceID != nil {
			appearance, err := propappearance.ResolveAppearance(ctx, a.DB, ref.ID, *ref.AppearanceID, model.Version)
			if err != nil || core.JS(appearance.Spec) != core.JS(model.Spec) {
				return problem(409, "包装材质效果图与模型不一致，请重新确认")
			}
			if err = propappearance.VerifyAppearanceTextures(a.Cfg.DataDir, appearance); err != nil {
				return problem(409, "包装材质效果图不可用，请重新确认")
			}
			ref.Geometry.Appearance = &appearance
		}
	}
	item.TemplateSnapshot.PackagingReference = &ref
	item.TemplateSnapshot.Inferred = true
	item.Texts = []ExpectedText{{Key: "title", Text: packagingLabel, Critical: true}}
	return nil
}

// The packaging photo is always the last reference. Product reference IDs refer
// only to real assets owned by this product, never to a prop library file.
func (a *Module) packagingImages(ctx context.Context, p core.Product, item Item, allowArchived bool) ([]image.Image, []int64, error) {
	snap := item.TemplateSnapshot.PackagingReference
	if snap == nil || item.ProductMode != "redraw" || len(snap.Products) == 0 || len(snap.Products) > 2 {
		return nil, nil, problem(409, "包装展示缺少有效的参考快照，请重新生成方案")
	}
	var ref PackagingReference
	var packaging image.Image
	var err error
	if allowArchived && snap.Geometry != nil {
		// A revised model does not invalidate exported images using its retained version.
		var file, source string
		var shop *int64
		err = a.DB.QueryRowContext(ctx, "SELECT r.file,r.source,p.shop_id FROM prop_refs r JOIN props p ON p.id=r.prop_id WHERE r.id=? AND r.prop_id=?", snap.RefID, snap.ID).Scan(&file, &source, &shop)
		if err != nil || source != snap.Source || (source != "model" && (source != "ai" || snap.Geometry.Appearance == nil)) || (shop != nil && *shop != p.ShopID) {
			return nil, nil, problem(409, "原包装模型参考不可用")
		}
		frozen := snap.PackagingProp
		frozen.File = file
		ref, packaging, err = a.readPackagingReference(frozen)
	} else {
		ref, packaging, err = a.packagingReference(ctx, p, snap.ID, allowArchived)
	}
	if err != nil {
		return nil, nil, err
	}
	// Older frozen sets predate structured dimensions and model metadata.
	if snap.SizeCM == nil {
		ref.SizeCM = nil
	}
	if len(snap.Model) == 0 {
		ref.Model = nil
	}
	if core.JS(ref.PackagingProp) != core.JS(snap.PackagingProp) || ref.SHA256 != snap.SHA256 {
		return nil, nil, problem(409, "包装道具或主参考图已变化，请重新生成方案")
	}
	if snap.Geometry != nil && snap.Geometry.Appearance != nil {
		if err = propappearance.VerifyAppearanceTextures(a.Cfg.DataDir, *snap.Geometry.Appearance); err != nil {
			return nil, nil, problem(409, "包装材质效果图已变化或不可用，请重新生成方案")
		}
	}
	photos, err := a.Photos(p.ID)
	if err != nil {
		return nil, nil, err
	}
	images := make([]image.Image, 0, len(snap.Products)+1)
	ids := make([]int64, 0, len(snap.Products))
	for _, source := range snap.Products {
		index := slices.IndexFunc(photos, func(ph core.Photo) bool {
			return ph.ID == source.AssetID && !ph.Stale && ph.Media != "video" && ph.Kind != "output" && !media.AIMade(ph) && ph.EnhanceCheck["pending"] != true
		})
		if index < 0 {
			return nil, nil, problem(409, "包装展示的商品原图已不可用，请重新生成方案")
		}
		im, err := a.sourceImage(photos[index])
		if err != nil {
			return nil, nil, problem(409, "包装展示的商品原图已不可用，请重新生成方案")
		}
		data, err := pngBytes(im)
		if err != nil {
			return nil, nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != source.SHA256 {
			return nil, nil, problem(409, "包装展示的商品原图已变化，请重新生成方案")
		}
		images = append(images, im)
		ids = append(ids, source.AssetID)
	}
	return append(images, packaging), ids, nil
}

func (a *Module) packagingGeometryCanvas(item Item) (*scenePlateEdit, error) {
	ref := item.TemplateSnapshot.PackagingReference
	if ref == nil || ref.Geometry == nil {
		return nil, nil
	}
	g := ref.Geometry
	w, h := imageSize(item.TemplateSnapshot.GenSize)
	if !validBox(g.ProductBox[:]) {
		return nil, problem(409, "包装模型构图不可用，请重新生成方案")
	}
	instance := geometry.Instance{Spec: g.Spec}
	if g.Appearance != nil {
		views, err := propappearance.LoadAppearanceTextures(a.Cfg.DataDir, *g.Appearance)
		if err != nil {
			return nil, problem(409, "包装材质效果图不可用，请重新生成方案")
		}
		instance.Textures = views
	}
	layer, err := geometry.Render([]geometry.Instance{instance}, g.Camera, w, h)
	if err != nil {
		return nil, err
	}
	canvas := image.NewNRGBA(layer.Bounds())
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.NRGBA{R: 246, G: 246, B: 246, A: 255}), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), layer, image.Point{}, draw.Over)
	box := image.Rect(int(g.ProductBox[0]*float64(w)), int(g.ProductBox[1]*float64(h)), int((g.ProductBox[0]+g.ProductBox[2])*float64(w)), int((g.ProductBox[1]+g.ProductBox[3])*float64(h)))
	mask := image.NewAlpha(layer.Bounds())
	draw.Draw(mask, mask.Bounds(), image.NewUniform(color.Alpha{A: 255}), image.Point{}, draw.Src)
	draw.Draw(mask, box, image.Transparent, image.Point{}, draw.Src)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if layer.NRGBAAt(x, y).A > 0 {
				return nil, problem(409, "包装模型与商品区域重叠，请重新生成方案")
			}
		}
	}
	return &scenePlateEdit{canvas: canvas, mask: mask, box: box}, nil
}
