package scenes

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"net/http"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/propappearance"
)

type ModelScene struct {
	Camera    geometry.Camera      `json:"camera"`
	Instances []ModelInstance      `json:"instances"`
	Snapshots []SceneModelSnapshot `json:"snapshots,omitempty"`
}
type ModelInstance struct {
	ID       string     `json:"id"`
	PropID   int64      `json:"prop_id"`
	Position [3]float64 `json:"position"`
	Rotation float64    `json:"rotation"`
}
type SceneModelSnapshot struct {
	PropID     int64                              `json:"prop_id"`
	Version    int                                `json:"version"`
	Spec       geometry.Spec                      `json:"spec"`
	SizeBasis  string                             `json:"size_basis"`
	Appearance *propappearance.AppearanceSnapshot `json:"appearance,omitempty"`
}
type storedPropModel struct {
	Version     int           `json:"version"`
	Spec        geometry.Spec `json:"spec"`
	SizeBasis   string        `json:"size_basis"`
	ConfirmedAt string        `json:"confirmed_at"`
}
type modelQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func finiteRange(v, lo, hi float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= lo && v <= hi
}
func normalizeModelScene(layout *Layout) error {
	if layout.ModelScene == nil {
		return nil
	}
	m := layout.ModelScene
	m.Snapshots = nil // Only server-generated plate snapshots may contain geometry.
	if len(m.Instances) < 1 || len(m.Instances) > 12 {
		return invalid(400, "三维布局需添加 1–12 个已确认模型")
	}
	c := m.Camera
	if !finiteRange(c.Yaw, -360, 360) || !finiteRange(c.Pitch, 5, 90) || !finiteRange(c.SpanCM, 0.1, 100000) {
		return invalid(400, "请设置有效机位和取景范围")
	}
	for _, v := range c.Target {
		if !finiteRange(v, -100000, 100000) {
			return invalid(400, "机位中心超出范围")
		}
	}
	seen := map[string]bool{}
	for _, el := range layout.Elements {
		if el.Type != "product" {
			return invalid(400, "三维布局请使用模型位置，不能同时设置二维道具框")
		}
	}
	for _, el := range m.Instances {
		if strings.TrimSpace(el.ID) == "" || len(el.ID) > 80 || seen[el.ID] || el.PropID <= 0 {
			return invalid(400, "模型实例编号或道具不正确")
		}
		seen[el.ID] = true
		for _, v := range el.Position {
			if !finiteRange(v, -10000, 10000) {
				return invalid(400, "模型位置超出范围")
			}
		}
		if el.Position[2] < 0 || !finiteRange(el.Rotation, -360, 360) {
			return invalid(400, "模型高度或旋转角度不正确")
		}
	}
	return nil
}
func modelLayoutKey(layout Layout) string {
	if layout.ModelScene != nil {
		clone := *layout.ModelScene
		clone.Snapshots = nil
		layout.ModelScene = &clone
	}
	return canonicalLayout(layout)
}
func modelScope(ctx context.Context, q modelQuery, uid int64, shop *int64) error {
	u, err := core.ScanUser(q.QueryRowContext(ctx, core.UserQuery+" WHERE u.id=?", uid))
	if err != nil || u.Disabled || !u.Has(core.CreativeTemplate) || u.Role.Scope == "shares" {
		return invalid(403, "无模型场景编辑权限")
	}
	if shop == nil {
		return nil
	}
	var n int
	if err = q.QueryRowContext(ctx, "SELECT count(*) FROM shops WHERE id=? AND archived=0", *shop).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalid(409, "店铺不可用")
	}
	if u.Role.Key == "admin" {
		return nil
	}
	if u.Role.Scope != "shops" {
		return invalid(403, "无当前店铺编辑权限")
	}
	if err = q.QueryRowContext(ctx, "SELECT count(*) FROM user_shops WHERE user_id=? AND shop_id=?", uid, *shop).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return invalid(403, "无当前店铺编辑权限")
	}
	return nil
}
func loadSceneModel(ctx context.Context, q modelQuery, id int64, shop *int64) (SceneModelSnapshot, error) {
	var raw string
	var owner *int64
	var archived bool
	var appearanceID *int64
	err := q.QueryRowContext(ctx, "SELECT model_json,shop_id,archived,appearance_id FROM props WHERE id=?", id).Scan(&raw, &owner, &archived, &appearanceID)
	if err == sql.ErrNoRows {
		return SceneModelSnapshot{}, invalid(409, "场景模型不存在，请重新选择")
	}
	if err != nil {
		return SceneModelSnapshot{}, err
	}
	if archived || (owner != nil && (shop == nil || *owner != *shop)) {
		return SceneModelSnapshot{}, invalid(409, "场景模型已归档或不属于当前店铺")
	}
	var m storedPropModel
	if json.Unmarshal([]byte(raw), &m) != nil || m.Version < 1 || m.ConfirmedAt == "" {
		return SceneModelSnapshot{}, invalid(409, "请先确认道具模型和尺寸")
	}
	if err = geometry.Validate(m.Spec); err != nil {
		return SceneModelSnapshot{}, invalid(409, "道具模型参数不可用，请重新确认")
	}
	snapshot := SceneModelSnapshot{PropID: id, Version: m.Version, Spec: m.Spec, SizeBasis: m.SizeBasis}
	if appearanceID != nil {
		appearance, err := propappearance.ResolveAppearance(ctx, q, id, *appearanceID, m.Version)
		if err != nil || core.JS(appearance.Spec) != core.JS(m.Spec) {
			return SceneModelSnapshot{}, invalid(409, "道具材质效果图与模型不一致，请重新确认")
		}
		snapshot.Appearance = &appearance
	}
	return snapshot, nil
}
func (module *Module) renderModelScene(ctx context.Context, scene Scene) (*image.NRGBA, []SceneModelSnapshot, []string, error) {
	if scene.Layout.ModelScene == nil {
		return nil, nil, nil, invalid(400, "请先启用三维布局")
	}
	w, h, ok := parseImageSize(scene.Layout.Size)
	if !ok {
		return nil, nil, nil, invalid(400, "画布尺寸不正确")
	}
	instances := []geometry.Instance{}
	snaps := []SceneModelSnapshot{}
	warnings := []string{}
	outside := false
	textures := map[int64][]geometry.TextureView{}
	var texturePixels int64
	for _, el := range scene.Layout.ModelScene.Instances {
		snap, err := loadSceneModel(ctx, module.DB, el.PropID, scene.ShopID)
		if err != nil {
			return nil, nil, nil, err
		}
		instance := geometry.Instance{Spec: snap.Spec, Position: el.Position, Rotation: el.Rotation}
		if snap.Appearance != nil {
			views, loaded := textures[snap.Appearance.ID]
			if !loaded {
				for _, view := range snap.Appearance.Views {
					texturePixels += int64(view.Width) * int64(view.Height)
				}
				// Reused instances share decoded images; independent groups have a
				// bounded working set without resampling their original pixels.
				if texturePixels > 5*propappearance.MaxImagePixels {
					return nil, nil, nil, invalid(400, "场景材质总像素过高，请减少不同材质的道具数量")
				}
				views, err = propappearance.LoadAppearanceTextures(module.Cfg.DataDir, *snap.Appearance)
				if err != nil {
					return nil, nil, nil, invalid(409, "道具材质效果图不可用，请重新确认")
				}
				textures[snap.Appearance.ID] = views
			}
			instance.Textures = views
		}
		instances = append(instances, instance)
		snaps = append(snaps, snap)
		mesh, err := geometry.Build(snap.Spec)
		if err != nil {
			return nil, nil, nil, err
		}
		sin, cos := math.Sincos(el.Rotation * math.Pi / 180)
		for _, vertex := range mesh.Vertices {
			point := [3]float64{vertex[0]*cos - vertex[1]*sin + el.Position[0], vertex[0]*sin + vertex[1]*cos + el.Position[1], vertex[2] + el.Position[2]}
			x, y, _ := geometry.Project(point, scene.Layout.ModelScene.Camera, w, h)
			if x < 2 || y < 2 || x >= float64(w-2) || y >= float64(h-2) {
				outside = true
			}
		}
	}
	im, err := geometry.Render(instances, scene.Layout.ModelScene.Camera, w, h)
	if err != nil {
		return nil, nil, nil, invalid(400, err.Error())
	}
	clipped := false
	visible := false
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if im.NRGBAAt(x, y).A > 0 {
				visible = true
				if x < 2 || y < 2 || x >= w-2 || y >= h-2 {
					clipped = true
				}
			}
		}
	}
	if !visible {
		warnings = append(warnings, "模型位于画面外，请调整位置或取景范围")
	} else if clipped || outside {
		warnings = append(warnings, "模型超出画面，请调整位置或取景范围")
	}
	for _, el := range scene.Layout.Elements {
		if el.Type == "product" {
			r := boxRect(el.Box, w, h).Intersect(im.Bounds())
			overlap := false
			for y := r.Min.Y; y < r.Max.Y && !overlap; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					if im.NRGBAAt(x, y).A > 0 {
						overlap = true
						break
					}
				}
			}
			if overlap {
				warnings = append(warnings, "商品区域与模型重叠，请调整商品区域或模型位置")
			}
		}
	}
	return im, snaps, warnings, nil
}
func (module *Module) modelPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Layout Layout `json:"layout"`
		ShopID *int64 `json:"shop_id"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	if err := normalizeLayout(&in.Layout); err != nil {
		fail(w, err)
		return
	}
	if err := modelScope(r.Context(), module.DB, core.CurrentUser(r).ID, in.ShopID); err != nil {
		fail(w, err)
		return
	}
	im, snaps, warnings, err := module.renderModelScene(r.Context(), Scene{ShopID: in.ShopID, Layout: in.Layout})
	if err != nil {
		fail(w, err)
		return
	}
	var b bytes.Buffer
	if err = png.Encode(&b, im); err != nil {
		fail(w, err)
		return
	}
	if warnings == nil {
		warnings = []string{}
	}
	core.WriteJSON(w, 200, core.Object{"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), "models": snaps, "warnings": warnings})
}
func (module *Module) modelSceneChanged(ctx context.Context, q modelQuery, scene Scene) error {
	var raw string
	var archived bool
	var shop *int64
	if err := q.QueryRowContext(ctx, "SELECT layout,archived,shop_id FROM scenes WHERE id=?", scene.ID).Scan(&raw, &archived, &shop); err != nil {
		return err
	}
	var current Layout
	if archived || json.Unmarshal([]byte(raw), &current) != nil || modelLayoutKey(current) != modelLayoutKey(scene.Layout) || core.JS(shop) != core.JS(scene.ShopID) {
		return invalid(409, "场景已修改，请重新生成定场图")
	}
	for _, snap := range scene.Layout.ModelScene.Snapshots {
		now, err := loadSceneModel(ctx, q, snap.PropID, shop)
		if err != nil {
			return err
		}
		if core.JS(now) != core.JS(snap) {
			return invalid(409, "道具模型已修改，请重新生成定场图")
		}
	}
	return nil
}

func validateSceneModels(ctx context.Context, q modelQuery, scene Scene, uid int64) error {
	if scene.Layout.ModelScene == nil {
		return nil
	}
	if err := modelScope(ctx, q, uid, scene.ShopID); err != nil {
		return err
	}
	for _, instance := range scene.Layout.ModelScene.Instances {
		if _, err := loadSceneModel(ctx, q, instance.PropID, scene.ShopID); err != nil {
			return err
		}
	}
	return nil
}
func (module *Module) runModelPlate(ctx context.Context, job core.Job, scene Scene, params plateParams) error {
	if err := modelScope(ctx, module.DB, job.UserID, scene.ShopID); err != nil {
		return err
	}
	if params.LayoutRevision != "" && params.LayoutRevision != modelLayoutKey(scene.Layout) {
		return invalid(409, "场景已修改，请重新生成定场图")
	}
	layer, snaps, warnings, err := module.renderModelScene(ctx, scene)
	if err != nil {
		return err
	}
	if len(warnings) > 0 {
		return invalid(409, strings.Join(warnings, "；"))
	}
	if len(params.ModelSnapshots) > 0 && core.JS(snaps) != core.JS(params.ModelSnapshots) {
		return invalid(409, "道具模型已修改，请重新生成定场图")
	}
	scene.Layout.ModelScene.Snapshots = snaps
	canvas := image.NewNRGBA(layer.Bounds())
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.NRGBA{R: 245, G: 245, B: 245, A: 255}), image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), layer, image.Point{}, draw.Over)
	mask := image.NewAlpha(layer.Bounds())
	for y := 0; y < layer.Bounds().Dy(); y++ {
		for x := 0; x < layer.Bounds().Dx(); x++ {
			mask.SetAlpha(x, y, color.Alpha{A: layer.NRGBAAt(x, y).A})
		}
	}
	var sketchBytes bytes.Buffer
	if err = png.Encode(&sketchBytes, canvas); err != nil {
		return err
	}
	sketch, err := module.writeReference(scene.ID, sketchBytes.Bytes())
	if err != nil {
		return err
	}
	files := []string{sketch.File}
	committed := false
	defer func() {
		if !committed {
			for _, f := range files {
				_ = module.removeFile(f)
			}
		}
	}()
	prompt := "Create an empty commercial photography background around the supplied fixed 3D props. The reference image contains actual locked geometry, not disposable guide boxes. Preserve all prop pixels, silhouettes, positions, sizes, colors, camera and perspective. Only add the surrounding background and subtle contact shadows outside props. No product, additional props, text, logos, labels or dimension marks. Keep the designated product region empty. Do not invent texture or change the props. Scene: " + scene.Still + ". Light: " + scene.Light + ". Brief: " + scene.Brief + ". Request: " + params.Extra + ". Camera and cm model placement: " + core.JS(scene.Layout)
	info := &core.ImageInfo{}
	if !core.HasExplicitImageProvider(ctx) {
		ctx = core.WithImageProvider(ctx, module.WorkbenchImageProvider())
	}
	data, err := module.EditImageMask(core.WithImageInfo(core.WithFeature(ctx, "scene_plate"), info), prompt, []image.Image{canvas}, mask, scene.Layout.Size)
	if err != nil {
		return err
	}
	w, h, err := pngSize(data, scene.Layout.Size)
	if err != nil {
		return err
	}
	generated, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	final := image.NewNRGBA(layer.Bounds())
	draw.Draw(final, final.Bounds(), generated, image.Point{}, draw.Src)
	draw.Draw(final, final.Bounds(), layer, image.Point{}, draw.Over)
	var out bytes.Buffer
	if err = png.Encode(&out, final); err != nil {
		return err
	}
	ref, err := module.writeReference(scene.ID, out.Bytes())
	if err != nil {
		return err
	}
	files = append(files, ref.File)
	return module.savePlate(ctx, job, scene, ref.File, sketch.File, w, h, prompt, info.Model, &committed)
}

// Returns true when the locked plate still holds an earlier confirmed geometry version.
func (module *Module) modelPlateOutdated(scene Scene, plate Plate) bool {
	if plate.LayoutSnapshot.ModelScene == nil {
		return false
	}
	for _, snap := range plate.LayoutSnapshot.ModelScene.Snapshots {
		current, err := loadSceneModel(context.Background(), module.DB, snap.PropID, scene.ShopID)
		if err != nil || core.JS(current) != core.JS(snap) {
			return true
		}
	}
	return false
}
