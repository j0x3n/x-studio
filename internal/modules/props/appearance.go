package props

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/propappearance"
)

const (
	appearanceMainJob       = "props.appearance_main"
	appearanceViewsJob      = "props.appearance_views"
	appearanceOutdatedViews = "请重新生成多角度效果图"
	appearanceMissingBottom = "请先补充底面效果图"
)

type appearanceSet struct {
	ID                    int64                           `json:"id"`
	PropID                int64                           `json:"prop_id"`
	ModelVersion          int                             `json:"model_version"`
	BatchID               int64                           `json:"batch_id"`
	VariantIndex          int                             `json:"variant_index"`
	VariantCount          int                             `json:"variant_count"`
	Description           string                          `json:"description"`
	Status                string                          `json:"status"`
	JobID                 *int64                          `json:"job_id,omitempty"`
	Error                 string                          `json:"error,omitempty"`
	Active                bool                            `json:"active"`
	ReferenceRefID        *int64                          `json:"reference_ref_id,omitempty"`
	Views                 []propappearance.AppearanceView `json:"views"`
	NeedsViewRegeneration bool                            `json:"needs_view_regeneration,omitempty"`
	NeedsBottomView       bool                            `json:"needs_bottom_view,omitempty"`
	CreatedAt             string                          `json:"created_at"`
	shopID                *int64
	spec                  geometry.Spec
	phase                 string
	inputFile             string
	inputHash             string
	approvedMain          string
	previewError          string
}

const appearanceSelect = `SELECT a.id,a.prop_id,a.shop_id,a.model_version,a.spec,a.description,a.phase,a.job_id,
	a.input_ref_id,a.input_file,a.input_sha256,a.approved_main_sha256,a.views,a.created_at,
	coalesce(p.appearance_id=a.id,0),coalesce(j.status,''),coalesce(j.message,''),
	coalesce(nullif(a.batch_id,0),a.id),a.variant_index,a.variant_count,a.preview_error
	FROM prop_appearance_sets a JOIN props p ON p.id=a.prop_id LEFT JOIN jobs j ON j.id=a.job_id`

func scanAppearance(row core.Scanner) (appearanceSet, error) {
	var set appearanceSet
	var spec, views, jobStatus, jobMessage string
	err := row.Scan(&set.ID, &set.PropID, &set.shopID, &set.ModelVersion, &spec, &set.Description, &set.phase, &set.JobID,
		&set.ReferenceRefID, &set.inputFile, &set.inputHash, &set.approvedMain, &views, &set.CreatedAt, &set.Active, &jobStatus, &jobMessage,
		&set.BatchID, &set.VariantIndex, &set.VariantCount, &set.previewError)
	if err != nil {
		return set, err
	}
	if err = json.Unmarshal([]byte(spec), &set.spec); err != nil {
		return set, err
	}
	if err = json.Unmarshal([]byte(views), &set.Views); err != nil {
		return set, err
	}
	set.Status = set.phase
	switch {
	case set.phase == "preview_pending" && set.previewError != "":
		set.Status, set.Error = "failed", set.previewError
	case jobStatus == "failed" && (set.phase == "preview_pending" || set.phase == "views_pending"):
		set.Status, set.Error = "failed", jobMessage
	case jobStatus == "running" && set.phase == "preview_ready":
		set.Status = "preview_pending"
	case jobStatus == "running" && set.phase == "ready":
		set.Status = "views_pending"
	case (set.JobID == nil || jobStatus == "done") && (set.phase == "preview_pending" || set.phase == "views_pending"):
		set.Status, set.Error = "failed", "材质效果图任务已中断，请重试"
	}
	if !set.Active && (set.Status == "ready" || set.Status == "failed") {
		set.NeedsViewRegeneration = set.hasOutdatedViews()
		set.NeedsBottomView = !set.NeedsViewRegeneration && set.hasOnlyBaseViews()
	}
	return set, nil
}

func getAppearance(ctx context.Context, q modelQuery, propID, setID int64) (appearanceSet, error) {
	set, err := scanAppearance(q.QueryRowContext(ctx, appearanceSelect+" WHERE a.prop_id=? AND a.id=?", propID, setID))
	if errors.Is(err, sql.ErrNoRows) {
		err = invalid(404, "材质效果图组不存在")
	}
	return set, err
}

func (set appearanceSet) public() appearanceSet {
	set.Views = append([]propappearance.AppearanceView{}, set.Views...)
	for i := range set.Views {
		set.Views[i].File = ""
	}
	return set
}

func (set appearanceSet) view(name string) (propappearance.AppearanceView, bool) {
	for _, view := range set.Views {
		if view.View == name {
			return view, true
		}
	}
	return propappearance.AppearanceView{}, false
}

func (set appearanceSet) hasOnlyBaseViews() bool {
	if len(set.Views) != len(appearanceAngles)-1 || set.approvedMain == "" {
		return false
	}
	for _, angle := range appearanceAngles[:len(appearanceAngles)-1] {
		view, ok := set.view(angle.view)
		if !ok || (view.View == "main" && view.SHA256 != set.approvedMain) {
			return false
		}
	}
	return true
}

func (set appearanceSet) snapshot() propappearance.AppearanceSnapshot {
	return propappearance.AppearanceSnapshot{ID: set.ID, ModelVersion: set.ModelVersion, Description: set.Description, Spec: set.spec, Views: set.Views}
}

func (module *Module) listAppearances(writer http.ResponseWriter, request *http.Request) {
	prop, ok := module.scoped(writer, request)
	if !ok {
		return
	}
	user := core.CurrentUser(request)
	rows, err := module.DB.QueryContext(request.Context(), appearanceSelect+` WHERE a.prop_id=?
		AND (p.shop_id IS NULL OR ? OR (? AND EXISTS(SELECT 1 FROM user_shops WHERE user_id=? AND shop_id=p.shop_id)))
		ORDER BY a.id DESC`, prop.ID, user.Role.Key == "admin", user.Role.Scope == "shops", user.ID)
	if err != nil {
		fail(writer, err)
		return
	}
	defer rows.Close()
	sets := []appearanceSet{}
	for rows.Next() {
		set, err := scanAppearance(rows)
		if err != nil {
			fail(writer, err)
			return
		}
		sets = append(sets, set.public())
	}
	if err = rows.Err(); err != nil {
		fail(writer, err)
		return
	}
	core.WriteJSON(writer, 200, core.Object{"items": sets})
}

func appearanceProp(ctx context.Context, q modelQuery, userID, propID int64) (Prop, error) {
	prop, err := get(ctx, q, propID)
	if err != nil {
		return prop, err
	}
	if err = modelAccess(ctx, q, userID, prop.ShopID); err != nil {
		return prop, err
	}
	if prop.Archived {
		return prop, invalid(409, "道具已归档")
	}
	if prop.Model == nil || prop.Model.Version < 1 {
		return prop, invalid(409, "请先确认道具的三维模型")
	}
	return prop, nil
}

func checkAppearanceModel(set appearanceSet, prop Prop) error {
	if prop.Model.Version != set.ModelVersion || prop.Model.Spec != set.spec || shopChanged(prop.ShopID, set.shopID) {
		return invalid(409, "道具模型或所属店铺已变化，请重新生成材质预览")
	}
	return nil
}

func (module *Module) uploadAppearanceSource(ctx context.Context, q modelQuery, propID, refID int64) (string, []byte, error) {
	var file string
	err := q.QueryRowContext(ctx, "SELECT file FROM prop_refs WHERE id=? AND prop_id=? AND source='upload'", refID, propID).Scan(&file)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, invalid(400, "请选择本道具上传的原始参考图")
	}
	if err != nil {
		return "", nil, err
	}
	relative, err := module.relativeFile(file)
	if err != nil || filepath.Dir(relative) != strconv.FormatInt(propID, 10) || !filepath.IsLocal(relative) {
		return "", nil, invalid(409, "原始参考图路径已失效")
	}
	root, err := module.fileRoot()
	if err != nil {
		return "", nil, invalid(409, "原始参考图文件不可用")
	}
	defer root.Close()
	f, err := root.Open(relative)
	if err != nil {
		return "", nil, invalid(409, "原始参考图文件不可用")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxReferenceBytes+1))
	if err != nil {
		return "", nil, invalid(409, "原始参考图文件不可用")
	}
	_, w, h, err := imageInfo(raw)
	if err != nil || int64(w)*int64(h) > 40_000_000 {
		return "", nil, invalid(400, "原始参考图无法读取或分辨率过高")
	}
	return filepath.ToSlash(relative), raw, nil
}

func (module *Module) verifyAppearanceSource(ctx context.Context, q modelQuery, set appearanceSet) ([]byte, error) {
	if set.ReferenceRefID == nil {
		return nil, nil
	}
	file, raw, err := module.uploadAppearanceSource(ctx, q, set.PropID, *set.ReferenceRefID)
	if err != nil || file != set.inputFile || photoHash(raw) != set.inputHash {
		return nil, invalid(409, "原始参考图已变化，请重新生成材质预览")
	}
	return raw, nil
}

func (module *Module) createAppearance(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Description    string          `json:"description"`
		ReferenceRefID *int64          `json:"reference_ref_id"`
		Count          json.RawMessage `json:"count"`
	}
	if !core.Decode(writer, request, &input) {
		return
	}
	input.Description = strings.TrimSpace(input.Description)
	if n := utf8.RuneCountInString(input.Description); n < 1 || n > 1000 {
		core.Fail(writer, 400, "材质描述要填 1–1000 字")
		return
	}
	count := 1
	if len(input.Count) != 0 {
		count = 0
		if err := json.Unmarshal(input.Count, &count); err != nil || count < 1 || count > 3 {
			core.Fail(writer, 400, "一次可生成 1–3 个材质候选")
			return
		}
	}
	ctx := request.Context()
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		fail(writer, err)
		return
	}
	defer tx.Rollback()
	prop, err := appearanceProp(ctx, tx, core.CurrentUser(request).ID, core.ID(request, "id"))
	if err != nil {
		fail(writer, err)
		return
	}
	var sourceFile, sourceHash string
	if input.ReferenceRefID != nil {
		file, raw, err := module.uploadAppearanceSource(ctx, tx, prop.ID, *input.ReferenceRefID)
		if err != nil {
			fail(writer, err)
			return
		}
		sourceFile, sourceHash = file, photoHash(raw)
	}
	setIDs := make([]int64, 0, count)
	var batchID int64
	now := core.Now()
	for index := 1; index <= count; index++ {
		res, err := tx.ExecContext(ctx, `INSERT INTO prop_appearance_sets(prop_id,shop_id,model_version,spec,description,phase,input_ref_id,input_file,input_sha256,created_by,created_at,batch_id,variant_index,variant_count)
			VALUES(?,?,?,?,?,'preview_pending',?,?,?,?,?,?,?,?)`, prop.ID, prop.ShopID, prop.Model.Version, core.JS(prop.Model.Spec), input.Description,
			input.ReferenceRefID, sourceFile, sourceHash, core.CurrentUser(request).ID, now, batchID, index, count)
		if err != nil {
			fail(writer, err)
			return
		}
		setID, err := res.LastInsertId()
		if err != nil {
			fail(writer, err)
			return
		}
		if index == 1 {
			batchID = setID
			if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET batch_id=? WHERE id=?", batchID, setID); err != nil {
				fail(writer, err)
				return
			}
		}
		setIDs = append(setIDs, setID)
	}
	module.enqueueAppearance(writer, request, tx, prop.ID, setIDs, appearanceMainJob, nil)
}

func (module *Module) approveAppearanceMain(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Regenerate bool `json:"regenerate"`
	}
	if request.ContentLength != 0 && !core.Decode(writer, request, &input) {
		return
	}
	ctx := request.Context()
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		fail(writer, err)
		return
	}
	defer tx.Rollback()
	prop, err := appearanceProp(ctx, tx, core.CurrentUser(request).ID, core.ID(request, "id"))
	if err != nil {
		fail(writer, err)
		return
	}
	set, err := getAppearance(ctx, tx, prop.ID, core.ID(request, "appearance"))
	if err == nil {
		err = checkAppearanceModel(set, prop)
	}
	if err != nil {
		fail(writer, err)
		return
	}
	main, hasMain := set.view("main")
	if set.NeedsViewRegeneration && !input.Regenerate {
		core.Fail(writer, 409, appearanceOutdatedViews)
		return
	}
	canGenerate := set.Status == "preview_ready" || set.Status == "failed" || set.NeedsBottomView
	if input.Regenerate {
		canGenerate = set.approvedMain != "" && (set.Status == "ready" || set.Status == "failed")
	}
	if set.Active || !hasMain || !canGenerate {
		core.Fail(writer, 409, "材质预览当前无法确认")
		return
	}
	if set.approvedMain != "" && set.approvedMain != main.SHA256 {
		core.Fail(writer, 409, "已确认的材质预览已变化")
		return
	}
	if err = module.checkAppearanceCandidate(ctx, tx, set.PropID, main); err != nil {
		fail(writer, err)
		return
	}
	if err = propappearance.VerifyView(module.Cfg.DataDir, main); err != nil {
		core.Fail(writer, 409, err.Error())
		return
	}
	if _, err = module.verifyAppearanceSource(ctx, tx, set); err != nil {
		fail(writer, err)
		return
	}
	var replaced []propappearance.AppearanceView
	if input.Regenerate {
		for _, view := range set.Views {
			if view.View == "main" {
				continue
			}
			if err = module.checkAppearanceCandidate(ctx, tx, set.PropID, view); err != nil {
				fail(writer, err)
				return
			}
			if _, err = tx.ExecContext(ctx, "UPDATE prop_refs SET status='discarded' WHERE id=?", view.RefID); err != nil {
				fail(writer, err)
				return
			}
			view.File = ""
			replaced = append(replaced, view)
		}
		if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET views=? WHERE id=?", core.JS([]propappearance.AppearanceView{main}), set.ID); err != nil {
			fail(writer, err)
			return
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET phase='views_pending',approved_main_sha256=? WHERE id=?", main.SHA256, set.ID); err != nil {
		fail(writer, err)
		return
	}
	module.enqueueAppearance(writer, request, tx, prop.ID, []int64{set.ID}, appearanceViewsJob, replaced)
}

func (module *Module) enqueueAppearance(writer http.ResponseWriter, request *http.Request, tx *sql.Tx, propID int64, setIDs []int64, kind string, replaced []propappearance.AppearanceView) {
	ctx := request.Context()
	active, err := activePropJob(ctx, tx, propID)
	if err != nil {
		fail(writer, err)
		return
	}
	if active {
		core.Fail(writer, 409, "这个道具已经有进行中的任务")
		return
	}
	params := core.Object{"appearance_id": setIDs[0]}
	if kind == appearanceMainJob {
		params["batch_id"] = setIDs[0]
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO jobs(kind,target_type,target_id,user_id,params,status,steps,created_at)
		VALUES(?,'prop',?,?,?,'queued',?,?)`, kind, propID, core.CurrentUser(request).ID,
		core.JS(params), kind, core.Now())
	if err != nil {
		fail(writer, err)
		return
	}
	jobID, err := result.LastInsertId()
	if err != nil {
		fail(writer, err)
		return
	}
	items := make([]appearanceSet, 0, len(setIDs))
	for _, setID := range setIDs {
		if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET job_id=? WHERE id=?", jobID, setID); err != nil {
			fail(writer, err)
			return
		}
		set, err := getAppearance(ctx, tx, propID, setID)
		if err != nil {
			fail(writer, err)
			return
		}
		items = append(items, set.public())
	}
	params["job_id"] = jobID
	params["appearance_ids"] = setIDs
	if len(replaced) > 0 {
		params["replaced_views"] = replaced
	}
	err = core.AuditTx(tx, request, kind, "prop", propID, params)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(writer, err)
		return
	}
	module.Wake()
	body := core.Object{"appearance": items[0], "job_id": jobID}
	if kind == appearanceMainJob {
		body["items"] = items
	}
	core.WriteJSON(writer, 202, body)
}

func (module *Module) checkAppearanceCandidate(ctx context.Context, q modelQuery, propID int64, view propappearance.AppearanceView) error {
	var file, name string
	var width, height int
	err := q.QueryRowContext(ctx, "SELECT file,view,width,height FROM prop_refs WHERE id=? AND prop_id=? AND source='ai' AND status='candidate'",
		view.RefID, propID).Scan(&file, &name, &width, &height)
	if errors.Is(err, sql.ErrNoRows) {
		return invalid(409, "材质效果图候选记录已变化")
	}
	if err != nil {
		return err
	}
	relative, err := module.relativeFile(file)
	if err != nil || filepath.ToSlash(relative) != view.File || name != view.View || width != view.Width || height != view.Height {
		return invalid(409, "材质效果图候选记录已变化")
	}
	return nil
}

func (module *Module) confirmAppearance(writer http.ResponseWriter, request *http.Request) {
	prop, err := module.saveConfirmedAppearance(request)
	if err != nil {
		fail(writer, err)
		return
	}
	core.WriteJSON(writer, 200, core.Object{"prop": prop})
}

func (module *Module) saveConfirmedAppearance(request *http.Request) (Prop, error) {
	ctx := request.Context()
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		return Prop{}, err
	}
	defer tx.Rollback()
	prop, err := appearanceProp(ctx, tx, core.CurrentUser(request).ID, core.ID(request, "id"))
	if err != nil {
		return prop, err
	}
	set, err := getAppearance(ctx, tx, prop.ID, core.ID(request, "appearance"))
	if err != nil {
		return prop, err
	}
	if err = checkAppearanceModel(set, prop); err != nil {
		return prop, err
	}
	main, hasMain := set.view("main")
	if set.Active || set.Status != "ready" || !hasMain || set.approvedMain != main.SHA256 {
		return prop, invalid(409, "六张材质效果图齐全后才能确认")
	}
	if set.hasOutdatedViews() {
		return prop, invalid(409, appearanceOutdatedViews)
	}
	if set.NeedsBottomView {
		return prop, invalid(409, appearanceMissingBottom)
	}
	if len(set.Views) != len(appearanceAngles) {
		return prop, invalid(409, "六张材质效果图齐全后才能确认")
	}
	if _, err = module.verifyAppearanceSource(ctx, tx, set); err != nil {
		return prop, err
	}
	for _, view := range set.Views {
		if err = module.checkAppearanceCandidate(ctx, tx, prop.ID, view); err != nil {
			return prop, err
		}
	}
	if err = propappearance.VerifyAppearanceTextures(module.Cfg.DataDir, set.snapshot()); err != nil {
		return prop, invalid(409, err.Error())
	}
	if _, err = tx.ExecContext(ctx, "UPDATE prop_refs SET status='discarded' WHERE prop_id=? AND status='locked'", prop.ID); err != nil {
		return prop, err
	}
	prop.LockedViews = map[string]int{}
	refIDs := make([]int64, 0, len(set.Views))
	for _, view := range set.Views {
		if _, err = tx.ExecContext(ctx, "UPDATE prop_refs SET status='locked' WHERE id=?", view.RefID); err != nil {
			return prop, err
		}
		prop.LockedViews[view.View] = 1
		refIDs = append(refIDs, view.RefID)
	}
	prop.AppearanceID, prop.CoverRefID = &set.ID, &main.RefID
	prop.UpdatedAt, prop.CoverURL = core.Now(), main.URL
	if _, err = tx.ExecContext(ctx, "UPDATE props SET appearance_id=?,cover_ref_id=?,updated_at=? WHERE id=?",
		set.ID, main.RefID, prop.UpdatedAt, prop.ID); err != nil {
		return prop, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE prop_appearance_sets SET phase='confirmed',confirmed_at=? WHERE id=?", prop.UpdatedAt, set.ID); err != nil {
		return prop, err
	}
	if err = core.AuditTx(tx, request, "prop.appearance_confirm", "prop", prop.ID,
		core.Object{"appearance_id": set.ID, "model_version": set.ModelVersion, "ref_ids": refIDs}); err != nil {
		return prop, err
	}
	if err = loadPropRefs(ctx, tx, &prop); err != nil {
		return prop, err
	}
	return prop, tx.Commit()
}
