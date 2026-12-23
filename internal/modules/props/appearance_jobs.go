package props

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"path/filepath"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/imaging"
	"xstudio/internal/propappearance"
)

var appearanceAngles = []struct {
	view, label string
	yaw, pitch  float64
}{
	{"main", "主视角", 30, 30},
	{"left", "左侧正视", -90, 0},
	{"right", "右侧正视", 90, 0},
	{"top", "俯视", 0, 90},
	{"back", "后侧正视", 180, 0},
	{"bottom", "底面正视", 0, -90},
}

func (set appearanceSet) hasOutdatedViews() bool {
	for _, angle := range appearanceAngles[1:] {
		if view, ok := set.view(angle.view); ok && (view.Camera.Yaw != angle.yaw || view.Camera.Pitch != angle.pitch) {
			return true
		}
	}
	return false
}

const appearancePrompt = `生成同一个拍摄道具的写实材质效果图，以最高原生分辨率直接输出 1:1 方形 PNG，保留高清纹理细节，避免插值放大。
图一是当前机位的白模，图二是同一机位的结构参考。严格保持两图的视角、画面位置、外轮廓和尺寸比例，沿用图二可见的开口、内沿、壁厚、转角和各表面的交界及遮挡关系。图二的灰阶只表示表面朝向与深度，不能复制为成品的色块、描线或装饰。
只在白模已有表面增加符合材质描述的真实纹理、颜色和细微反光。若材质有包边，沿对应边缘贴合，保持边沿比例，不能把包边做成额外凸起或加宽边框。使用均匀柔和的摄影棚光线和纯浅灰背景，不添加商品、文字、标志、其他道具或投影。`

type appearanceJobInput struct {
	AppearanceID int64 `json:"appearance_id"`
	BatchID      int64 `json:"batch_id"`
}

func decodeAppearanceJob(job core.Job) (appearanceJobInput, error) {
	var input appearanceJobInput
	if json.Unmarshal([]byte(core.JS(job.Params)), &input) != nil || input.AppearanceID < 1 || job.TargetType != "prop" {
		return input, fmt.Errorf("材质效果图任务参数不正确")
	}
	return input, nil
}

func appearanceJobSet(ctx context.Context, q modelQuery, job core.Job, setID int64, phase string) (appearanceSet, error) {
	prop, err := appearanceProp(ctx, q, job.UserID, job.TargetID)
	if err != nil {
		return appearanceSet{}, err
	}
	set, err := getAppearance(ctx, q, job.TargetID, setID)
	if err != nil {
		return set, err
	}
	if set.phase != phase || set.JobID == nil || *set.JobID != job.ID || (phase == "preview_pending" && set.previewError != "") {
		return set, fmt.Errorf("材质效果图任务状态已变化")
	}
	return set, checkAppearanceModel(set, prop)
}

func (module *Module) runAppearanceMain(ctx context.Context, job core.Job) error {
	input, err := decodeAppearanceJob(job)
	if err != nil {
		return err
	}
	sets, err := module.appearanceMainSets(ctx, job, input)
	if err != nil {
		return err
	}
	ready := 0
	var lastFailure error
	for _, candidate := range sets {
		if candidate.phase == "preview_ready" {
			ready++
			continue
		}
		if candidate.previewError != "" {
			lastFailure = errors.New(candidate.previewError)
			continue
		}
		set, err := appearanceJobSet(ctx, module.DB, job, candidate.ID, "preview_pending")
		if err != nil {
			return err
		}
		source, err := module.appearanceSourceImage(ctx, set)
		if err != nil {
			return err
		}
		if err = module.generateAppearanceView(ctx, job, set, 0, source); err != nil {
			if saveErr := module.saveAppearancePreviewFailure(ctx, job, set, err); saveErr != nil {
				return saveErr
			}
			lastFailure = err
			continue
		}
		ready++
	}
	if ready == 0 {
		return lastFailure
	}
	if len(sets) == 1 {
		return nil
	}
	_, err = module.DB.ExecContext(ctx, "UPDATE jobs SET message=?,result=? WHERE id=?",
		fmt.Sprintf("已生成 %d/%d 个材质候选", ready, len(sets)),
		core.JS(core.Object{"appearance_id": input.AppearanceID, "batch_id": input.BatchID, "ready_count": ready, "candidate_count": len(sets)}), job.ID)
	return err
}

func (module *Module) appearanceMainSets(ctx context.Context, job core.Job, input appearanceJobInput) ([]appearanceSet, error) {
	if input.BatchID == 0 {
		// Jobs queued before v4 only know about one appearance.
		set, err := getAppearance(ctx, module.DB, job.TargetID, input.AppearanceID)
		if err != nil {
			return nil, err
		}
		if set.JobID == nil || *set.JobID != job.ID || set.VariantCount != 1 {
			return nil, fmt.Errorf("材质效果图任务状态已变化")
		}
		return []appearanceSet{set}, nil
	}
	rows, err := module.DB.QueryContext(ctx, appearanceSelect+" WHERE a.prop_id=? AND a.batch_id=? ORDER BY a.variant_index", job.TargetID, input.BatchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sets []appearanceSet
	for rows.Next() {
		set, err := scanAppearance(rows)
		if err != nil {
			return nil, err
		}
		sets = append(sets, set)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(sets) < 1 || len(sets) > 3 || sets[0].ID != input.AppearanceID {
		return nil, fmt.Errorf("材质候选批次记录不完整")
	}
	first := sets[0]
	for i, set := range sets {
		if set.JobID == nil || *set.JobID != job.ID || set.VariantCount != len(sets) || set.VariantIndex != i+1 ||
			set.ModelVersion != first.ModelVersion || set.spec != first.spec || shopChanged(set.shopID, first.shopID) ||
			set.Description != first.Description || set.inputFile != first.inputFile || set.inputHash != first.inputHash {
			return nil, fmt.Errorf("材质候选批次记录已变化")
		}
	}
	return sets, nil
}

func (module *Module) appearanceSourceImage(ctx context.Context, set appearanceSet) (image.Image, error) {
	raw, err := module.verifyAppearanceSource(ctx, module.DB, set)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	source, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("原始参考图无法读取")
	}
	if orientation := imaging.ReadExif(raw).Orientation; orientation > 1 {
		source = imaging.Geometry(source, orientation, 0, nil)
	}
	return source, nil
}

func (module *Module) saveAppearancePreviewFailure(ctx context.Context, job core.Job, set appearanceSet, cause error) error {
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = appearanceJobSet(ctx, tx, job, set.ID, "preview_pending"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET preview_error=? WHERE id=?", module.SafeAIError(cause.Error()), set.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET progress=?,message=? WHERE id=?", set.VariantIndex*100/set.VariantCount,
		fmt.Sprintf("已处理 %d/%d 个材质候选", set.VariantIndex, set.VariantCount), job.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_log(at,user_id,action,target_type,target_id,detail,ip)
		VALUES(?,?,'prop.appearance_preview_failed','prop',?,?,'')`, core.Now(), job.UserID, set.PropID,
		core.JS(core.Object{"appearance_id": set.ID, "batch_id": set.BatchID, "job_id": job.ID})); err != nil {
		return err
	}
	return tx.Commit()
}

func (module *Module) runAppearanceViews(ctx context.Context, job core.Job) error {
	input, err := decodeAppearanceJob(job)
	if err != nil {
		return err
	}
	set, err := appearanceJobSet(ctx, module.DB, job, input.AppearanceID, "views_pending")
	if err != nil {
		return err
	}
	if set.hasOutdatedViews() {
		return errors.New(appearanceOutdatedViews)
	}
	seen := make(map[string]bool, len(set.Views))
	for _, view := range set.Views {
		if seen[view.View] {
			return fmt.Errorf("材质效果图视角记录重复")
		}
		seen[view.View] = true
		if err = module.checkAppearanceCandidate(ctx, module.DB, set.PropID, view); err != nil {
			return err
		}
		if err = propappearance.VerifyView(module.Cfg.DataDir, view); err != nil {
			return err
		}
	}
	for index, angle := range appearanceAngles[1:] {
		if _, exists := set.view(angle.view); exists {
			continue
		}
		set, err = appearanceJobSet(ctx, module.DB, job, input.AppearanceID, "views_pending")
		if err != nil {
			return err
		}
		if _, err = module.verifyAppearanceSource(ctx, module.DB, set); err != nil {
			return err
		}
		main, err := module.approvedAppearanceImage(ctx, module.DB, set)
		if err != nil {
			return err
		}
		if err = module.generateAppearanceView(ctx, job, set, index+1, main); err != nil {
			return err
		}
	}
	return nil
}

func (module *Module) approvedAppearanceImage(ctx context.Context, q modelQuery, set appearanceSet) (image.Image, error) {
	main, err := module.checkApprovedAppearanceMain(ctx, q, set)
	if err != nil {
		return nil, err
	}
	return propappearance.LoadView(module.Cfg.DataDir, main)
}

func (module *Module) checkApprovedAppearanceMain(ctx context.Context, q modelQuery, set appearanceSet) (propappearance.AppearanceView, error) {
	main, ok := set.view("main")
	if !ok || main.SHA256 != set.approvedMain {
		return main, invalid(409, "已确认的材质预览已变化")
	}
	return main, module.checkAppearanceCandidate(ctx, q, set.PropID, main)
}

func (module *Module) generateAppearanceView(ctx context.Context, job core.Job, set appearanceSet, index int, source image.Image) error {
	angle := appearanceAngles[index]
	white := set.spec
	white.Color = ""
	model := []geometry.Instance{{Spec: white}}
	camera := geometry.FitCamera(white, angle.yaw, angle.pitch, modelReferenceSize, modelReferenceSize)
	render, err := geometry.Render(model, camera, modelReferenceSize, modelReferenceSize)
	if err != nil {
		return err
	}
	structure, err := geometry.RenderStructure(model, camera, modelReferenceSize, modelReferenceSize)
	if err != nil {
		return err
	}
	refs := []image.Image{render, structure}
	prompt := appearancePrompt + "\n当前机位：" + angle.label + "。材质描述：" + set.Description
	sizeCM := white.SizeCM
	prompt += fmt.Sprintf("\n白模外部尺寸（翻盖盒按闭合尺寸）为宽 %g、深 %g、高 %g 厘米。尺寸只约束比例，画面不标注尺寸。", sizeCM.W, sizeCM.D, sizeCM.H)
	if white.WallCM > 0 {
		prompt += fmt.Sprintf("白模壁厚为 %g 厘米。", white.WallCM)
	}
	if white.RadiusCM > 0 {
		prompt += fmt.Sprintf("白模外圆角半径为 %g 厘米。", white.RadiusCM)
	}
	if angle.pitch == 0 {
		prompt += "\n镜头与地面平行。沿用当前机位的水平轮廓和遮挡关系，不露出结构参考中不可见的顶面、开口内底或其他表面。"
	}
	if angle.view == "bottom" {
		prompt += "\n镜头从正下方垂直向上。保留结构参考可见的外底、轮廓和其他已有结构，不露出被外底遮挡的开口或内底。把已确认材质延续到白模已有的外底表面，保持宽深比例，不加脚垫、贴纸、标志、拼缝或其他未有依据的结构和细节。"
	}
	if index == 0 && set.VariantCount > 1 {
		focus := []string{"自然均衡的表面质感", "细密可见的触感纹理", "柔和的表面反光层次"}
		prompt += fmt.Sprintf("\n这是第 %d/%d 个独立候选，优先表现%s。用户未限定的材质或表面处理可选择符合用途的不同方案，明确指定的材质、颜色、光泽和纹理都须保持。白模的几何、尺寸和机位不变。", set.VariantIndex, set.VariantCount, focus[set.VariantIndex-1])
	}
	if source != nil {
		refs = append(refs, source)
		if index == 0 {
			prompt += "\n图三是原始参考图，只用于参考材质、颜色与表面细节。道具结构和构图以图一、图二为准。"
		} else {
			prompt += "\n图三是该道具已确认的材质主视角。保持同一材质的颜色、光泽、纹理尺度和走向，包边等已有表面细节跟随各自所在的边缘和表面。图三只提供材质信息，当前机位和可见结构以图一、图二为准。"
		}
	}
	info := &core.ImageInfo{}
	callCtx := core.WithAIActor(core.WithImageProvider(ctx, module.WorkbenchImageProvider()), core.AIActor{UserID: job.UserID, JobID: job.ID, Feature: "prop_appearance"})
	generated, err := module.EditImageNative(core.WithImageInfo(callCtx, info), prompt, refs, propImageSize)
	if err != nil {
		return err
	}
	clipped, size, capture, err := clipAppearance(generated, white, camera)
	if err != nil {
		return err
	}
	err = module.saveAppearanceView(ctx, job, set, propappearance.AppearanceView{
		View: angle.view, Width: size.X, Height: size.Y, Camera: capture, SHA256: photoHash(clipped),
	}, clipped, prompt, info.Model)
	var problem *propError
	if err != nil && !errors.As(err, &problem) {
		log.Printf("保存道具材质效果图 %d/%s: %v", set.ID, angle.view, err)
		return fmt.Errorf("材质效果图保存失败，请重试")
	}
	return err
}

func clipAppearance(generated []byte, spec geometry.Spec, camera geometry.Camera) ([]byte, image.Point, geometry.Camera, error) {
	config, err := png.DecodeConfig(bytes.NewReader(generated))
	if err != nil {
		return nil, image.Point{}, camera, fmt.Errorf("材质效果图无法解码")
	}
	size := image.Pt(config.Width, config.Height)
	if !propappearance.ValidImageSize(size.X, size.Y) {
		return nil, size, camera, fmt.Errorf("材质效果图尺寸无效或超过 4000 万像素")
	}
	source, err := png.Decode(bytes.NewReader(generated))
	if err != nil {
		return nil, size, camera, fmt.Errorf("材质效果图无法解码")
	}
	// Keep the reference angle. Fit the orthographic framing to the returned
	// viewport so the mask and the frozen texture camera use the same scale.
	if size.X != size.Y {
		camera = geometry.FitCamera(spec, camera.Yaw, camera.Pitch, size.X, size.Y)
	}
	silhouette, err := geometry.Silhouette([]geometry.Instance{{Spec: spec}}, camera, size.X, size.Y)
	if err != nil {
		return nil, size, camera, err
	}
	// Copy the material colors at native size and replace only their alpha.
	var result draw.Image
	var pixels []byte
	var stride, pixelBytes int
	switch source.(type) {
	case *image.NRGBA64, *image.RGBA64, *image.Gray16:
		native := image.NewNRGBA64(silhouette.Bounds())
		result, pixels, stride, pixelBytes = native, native.Pix, native.Stride, 8
	default:
		native := image.NewNRGBA(silhouette.Bounds())
		result, pixels, stride, pixelBytes = native, native.Pix, native.Stride, 4
	}
	alphaOffset := pixelBytes * 3 / 4
	draw.Draw(result, result.Bounds(), source, source.Bounds().Min, draw.Src)
	for y := 0; y < size.Y; y++ {
		mask := silhouette.Pix[y*silhouette.Stride:][:size.X]
		row := pixels[y*stride:][:size.X*pixelBytes]
		for x, alpha := range mask {
			pixel := row[x*pixelBytes : (x+1)*pixelBytes]
			if alpha == 0 {
				clear(pixel)
				continue
			}
			for i := alphaOffset; i < pixelBytes; i++ {
				pixel[i] = alpha
			}
		}
	}
	var output bytes.Buffer
	if err = png.Encode(&output, result); err != nil {
		return nil, size, camera, err
	}
	if output.Len() > propappearance.MaxFileBytes {
		return nil, size, camera, fmt.Errorf("材质效果图文件不能超过 64 MB")
	}
	return output.Bytes(), size, camera, nil
}

func (module *Module) saveAppearanceView(ctx context.Context, job core.Job, set appearanceSet, view propappearance.AppearanceView, data []byte, prompt, model string) error {
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := appearanceJobSet(ctx, tx, job, set.ID, set.phase)
	if err != nil {
		return err
	}
	if _, exists := current.view(view.View); exists {
		return fmt.Errorf("材质效果图视角已经生成")
	}
	if _, err = module.verifyAppearanceSource(ctx, tx, current); err != nil {
		return err
	}
	if current.phase == "views_pending" {
		if current.approvedMain != set.approvedMain {
			return fmt.Errorf("已确认的材质预览已变化")
		}
		main, err := module.checkApprovedAppearanceMain(ctx, tx, current)
		if err != nil {
			return err
		}
		if err = propappearance.VerifyView(module.Cfg.DataDir, main); err != nil {
			return invalid(409, err.Error())
		}
	}
	ref, err := module.writeReferenceFile(set.PropID, data, "png", view.Width, view.Height)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = module.removeFile(ref.File)
		}
	}()
	result, err := tx.ExecContext(ctx, `INSERT INTO prop_refs(prop_id,view,source,status,file,width,height,prompt,model,created_by,created_at)
		VALUES(?,?,'ai','candidate',?,?,?,?,?,?,?)`, set.PropID, view.View, ref.File, view.Width, view.Height, prompt, model, job.UserID, core.Now())
	if err != nil {
		return err
	}
	if view.RefID, err = result.LastInsertId(); err != nil {
		return err
	}
	relative, err := module.relativeFile(ref.File)
	if err != nil {
		return err
	}
	view.File, view.URL = filepath.ToSlash(relative), refURL(set.PropID, view.RefID)
	current.Views = append(current.Views, view)
	phase, message := current.phase, fmt.Sprintf("已生成 %d/%d 个材质视角", len(current.Views), len(appearanceAngles))
	progress := 100 * (len(current.Views) - 1) / (len(appearanceAngles) - 1)
	switch {
	case view.View == "main":
		phase, message, progress = "preview_ready", "材质预览待确认", current.VariantIndex*100/current.VariantCount
		if current.VariantCount > 1 {
			message = fmt.Sprintf("已处理 %d/%d 个材质候选", current.VariantIndex, current.VariantCount)
		}
	case len(current.Views) == len(appearanceAngles):
		phase, message = "ready", "材质效果图待确认"
	}
	if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET views=?,phase=? WHERE id=?", core.JS(current.Views), phase, current.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE jobs SET progress=?,message=?,result=? WHERE id=?", progress, message,
		core.JS(core.Object{"appearance_id": set.ID, "view_count": len(current.Views)}), job.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_log(at,user_id,action,target_type,target_id,detail,ip)
		VALUES(?,?,'prop.appearance_view_save','prop',?,?,'')`, core.Now(), job.UserID, set.PropID,
		core.JS(core.Object{"appearance_id": set.ID, "job_id": job.ID, "ref_id": view.RefID, "view": view.View})); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}
