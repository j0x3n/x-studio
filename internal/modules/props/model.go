package props

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"image/png"
	"net/http"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
)

type ModelRecord struct {
	Version     int           `json:"version"`
	Spec        geometry.Spec `json:"spec"`
	Source      string        `json:"source"`
	SizeBasis   string        `json:"size_basis"`
	ConfirmedAt string        `json:"confirmed_at"`
}

func modelVersion(prop Prop) int {
	if prop.Model == nil {
		return 0
	}
	return prop.Model.Version
}

func modelProp(prop Prop, name, description string, spec geometry.Spec) Prop {
	prop.Name, prop.Description = name, description
	prop.SizeCM = SizeCM(spec.SizeCM)
	switch spec.Shape {
	case "box", "hinged_box", "tray", "cylinder":
		prop.Kind = "container"
	case "table":
		prop.Kind = "table"
	case "platform":
		prop.Kind = "ornament"
	}
	return prop
}

func (module *Module) previewModel(writer http.ResponseWriter, request *http.Request) {
	if !canManageModel(core.CurrentUser(request)) {
		core.Fail(writer, 403, "没有维护道具模型的权限")
		return
	}
	var input struct {
		Spec geometry.Spec `json:"spec"`
	}
	if core.Decode(writer, request, &input) {
		writeModelMesh(writer, input.Spec, nil)
	}
}

func (module *Module) readModelMesh(writer http.ResponseWriter, request *http.Request) {
	prop, ok := module.scoped(writer, request)
	if !ok {
		return
	}
	if prop.Model == nil {
		core.Fail(writer, 404, "道具尚未确认模型")
		return
	}
	writeModelMesh(writer, prop.Model.Spec, prop.Model)
}

func writeModelMesh(writer http.ResponseWriter, spec geometry.Spec, record *ModelRecord) {
	mesh, err := geometry.Build(spec)
	if err != nil {
		core.Fail(writer, 400, err.Error())
		return
	}
	body := core.Object{"mesh": mesh, "camera": geometry.DefaultCamera(spec)}
	if record != nil {
		body["model"] = record
	}
	core.WriteJSON(writer, 200, body)
}

func checkConfirmDraft(ctx context.Context, q modelQuery, draft modelDraft, userID int64, revision *int) (Prop, error) {
	if err := draftAccess(ctx, q, draft, userID); err != nil {
		return Prop{}, err
	}
	if draft.Status == "confirmed" {
		return Prop{}, invalid(409, "模型草稿已确认")
	}
	if draft.Status != "done" || draft.Spec == nil {
		return Prop{}, invalid(409, "模型草稿尚未生成成功")
	}
	if revision != nil && draft.Revision != *revision {
		return Prop{}, invalid(409, "道具版本已变化，请重新创建模型草稿")
	}
	return attachedProp(ctx, q, draft)
}

func (module *Module) confirmModelDraft(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Spec        geometry.Spec `json:"spec"`
		Revision    *int          `json:"revision"`
	}
	if !core.Decode(writer, request, &input) {
		return
	}
	ctx := request.Context()
	userID := core.CurrentUser(request).ID
	draft, err := getModelDraft(ctx, module.DB, core.ID(request, "id"))
	if err != nil {
		fail(writer, err)
		return
	}
	prop, err := checkConfirmDraft(ctx, module.DB, draft, userID, input.Revision)
	if err != nil {
		fail(writer, err)
		return
	}
	if known := draft.KnownSizeCM; known != nil {
		size := input.Spec.SizeCM
		if (known.W > 0 && known.W != size.W) || (known.D > 0 && known.D != size.D) || (known.H > 0 && known.H != size.H) {
			core.Fail(writer, 400, "模型尺寸与已填写的已知尺寸不一致")
			return
		}
	}
	record := ModelRecord{Version: modelVersion(prop) + 1, Spec: input.Spec, Source: draft.Mode, SizeBasis: draft.SizeBasis}
	prop, err = module.savePropModel(request, modelProp(prop, input.Name, input.Description, input.Spec), record, &draft)
	if err != nil {
		fail(writer, err)
		return
	}
	core.WriteJSON(writer, 200, core.Object{"prop": prop})
}

func (module *Module) revisePropModel(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		ExpectedVersion int           `json:"expected_version"`
		Name            *string       `json:"name"`
		Description     *string       `json:"description"`
		Spec            geometry.Spec `json:"spec"`
	}
	if !core.Decode(writer, request, &input) {
		return
	}
	prop, ok := module.scoped(writer, request)
	if !ok {
		return
	}
	if err := modelAccess(request.Context(), module.DB, core.CurrentUser(request).ID, prop.ShopID); err != nil {
		fail(writer, err)
		return
	}
	if prop.Archived || prop.Model == nil {
		core.Fail(writer, 409, "道具模型无法编辑")
		return
	}
	if input.ExpectedVersion != prop.Model.Version {
		core.Fail(writer, 409, "道具模型版本已变化，请刷新后编辑")
		return
	}
	if input.Name != nil {
		prop.Name = *input.Name
	}
	if input.Description != nil {
		prop.Description = *input.Description
	}
	record := ModelRecord{Version: input.ExpectedVersion + 1, Spec: input.Spec, Source: "manual", SizeBasis: prop.Model.SizeBasis}
	prop, err := module.savePropModel(request, modelProp(prop, prop.Name, prop.Description, input.Spec), record, nil)
	if err != nil {
		fail(writer, err)
		return
	}
	core.WriteJSON(writer, 200, core.Object{"prop": prop})
}

const modelReferenceSize = 1024

func renderModelReferences(ctx context.Context, spec geometry.Spec) ([][]byte, error) {
	angles := [][2]float64{{30, 30}, {-90, 0}, {90, 0}, {0, 90}, {180, 0}}
	instances := []geometry.Instance{{Spec: spec}}
	rendered := make([][]byte, 0, len(angles))
	for _, angle := range angles {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		camera := geometry.FitCamera(spec, angle[0], angle[1], modelReferenceSize, modelReferenceSize)
		img, err := geometry.Render(instances, camera, modelReferenceSize, modelReferenceSize)
		if err != nil {
			return nil, err
		}
		var data bytes.Buffer
		if err = png.Encode(&data, img); err != nil {
			return nil, err
		}
		rendered = append(rendered, data.Bytes())
	}
	return rendered, nil
}

func (module *Module) savePropModel(request *http.Request, prop Prop, record ModelRecord, draft *modelDraft) (Prop, error) {
	if err := geometry.Validate(record.Spec); err != nil {
		return Prop{}, invalid(400, err.Error())
	}
	if err := validatePropFields(&prop); err != nil {
		return Prop{}, err
	}
	ctx := request.Context()
	userID := core.CurrentUser(request).ID
	pngs, err := renderModelReferences(ctx, record.Spec)
	if err != nil {
		return Prop{}, err
	}
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		return Prop{}, err
	}
	defer tx.Rollback()
	if err = verifyModelWrite(ctx, tx, userID, prop, record, draft); err != nil {
		return Prop{}, err
	}
	record.ConfirmedAt = core.Now()
	prop.Model = &record
	prop.AppearanceID = nil
	prop.UpdatedAt = record.ConfirmedAt
	if prop.ID == 0 {
		result, err := tx.ExecContext(ctx, `INSERT INTO props(shop_id,name,kind,description,size_cm,model_json,created_by,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?)`, prop.ShopID, prop.Name, prop.Kind, prop.Description, core.JS(prop.SizeCM), core.JS(record), userID, record.ConfirmedAt, record.ConfirmedAt)
		if err != nil {
			return Prop{}, err
		}
		if prop.ID, err = result.LastInsertId(); err != nil {
			return Prop{}, err
		}
		prop.CreatedAt = record.ConfirmedAt
	} else {
		if _, err = tx.ExecContext(ctx, `UPDATE props SET name=?,kind=?,description=?,size_cm=?,model_json=?,appearance_id=NULL,updated_at=? WHERE id=?`,
			prop.Name, prop.Kind, prop.Description, core.JS(prop.SizeCM), core.JS(record), record.ConfirmedAt, prop.ID); err != nil {
			return Prop{}, err
		}
	}

	files := make([]string, 0, len(pngs))
	committed := false
	defer func() {
		if !committed {
			for _, file := range files {
				_ = module.removeFile(file)
			}
		}
	}()
	if _, err = tx.ExecContext(ctx, "UPDATE prop_refs SET status='discarded' WHERE prop_id=? AND status<>'discarded'", prop.ID); err != nil {
		return Prop{}, err
	}
	prop.LockedViews = map[string]int{}
	refIDs := make([]int64, 0, len(pngs))
	for i, view := range []string{"main", "left", "right", "top", "back"} {
		ref, err := module.writeReference(prop.ID, pngs[i])
		if err != nil {
			return Prop{}, err
		}
		files = append(files, ref.File)
		result, err := tx.ExecContext(ctx, `INSERT INTO prop_refs(prop_id,view,source,status,file,width,height,model,created_by,created_at)
			VALUES(?,?,'model','locked',?,?,?,?,?,?)`, prop.ID, view, ref.File, ref.Width, ref.Height, fmt.Sprintf("parametric:v%d", record.Version), userID, record.ConfirmedAt)
		if err != nil {
			return Prop{}, err
		}
		refID, err := result.LastInsertId()
		if err != nil {
			return Prop{}, err
		}
		refIDs = append(refIDs, refID)
		prop.LockedViews[view] = 1
	}
	prop.CoverRefID = &refIDs[0]
	prop.CoverURL = refURL(prop.ID, refIDs[0])
	if _, err = tx.ExecContext(ctx, "UPDATE props SET cover_ref_id=? WHERE id=?", prop.CoverRefID, prop.ID); err != nil {
		return Prop{}, err
	}
	action := "prop.model_revise"
	detail := core.Object{"model": record, "ref_ids": refIDs}
	if draft != nil {
		if _, err = tx.ExecContext(ctx, "UPDATE prop_model_drafts SET confirmed_prop_id=? WHERE id=?", prop.ID, draft.ID); err != nil {
			return Prop{}, err
		}
		action = "prop.model_confirm"
		detail["draft_id"] = draft.ID
	}
	if err = core.AuditTx(tx, request, action, "prop", prop.ID, detail); err != nil {
		return Prop{}, err
	}
	if err = loadPropRefs(ctx, tx, &prop); err != nil {
		return Prop{}, err
	}
	if err = tx.Commit(); err != nil {
		return Prop{}, err
	}
	committed = true
	return prop, nil
}

func verifyModelWrite(ctx context.Context, tx *sql.Tx, userID int64, prop Prop, record ModelRecord, draft *modelDraft) error {
	if draft != nil {
		current, err := getModelDraft(ctx, tx, draft.ID)
		if err != nil {
			return err
		}
		if _, err = checkConfirmDraft(ctx, tx, current, userID, &draft.Revision); err != nil {
			return err
		}
		if _, _, err = loadModelPhotos(ctx, tx, current, false); err != nil {
			return err
		}
	} else {
		current, err := get(ctx, tx, prop.ID)
		if err != nil {
			return err
		}
		if err = modelAccess(ctx, tx, userID, current.ShopID); err != nil {
			return err
		}
		if current.Archived || current.UpdatedAt != prop.UpdatedAt || modelVersion(current) != record.Version-1 || shopChanged(current.ShopID, prop.ShopID) {
			return invalid(409, "道具资料已变化，请刷新后编辑")
		}
	}
	if prop.ID != 0 {
		active, err := activePropJob(ctx, tx, prop.ID)
		if err != nil {
			return err
		}
		if active {
			return invalid(409, "道具正在生成参考图，请等任务结束")
		}
	}
	return nil
}
