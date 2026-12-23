package props

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"xstudio/internal/core"
	"xstudio/internal/geometry"
	"xstudio/internal/imaging"
)

const modelJobKind = "props.model_suggest"

type modelQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type modelDraftInput struct {
	Mode        string  `json:"mode"`
	Prompt      string  `json:"prompt"`
	ShopID      *int64  `json:"shop_id"`
	PropID      *int64  `json:"prop_id,omitempty"`
	KnownSizeCM *SizeCM `json:"known_size_cm,omitempty"`
}

type modelSuggestion struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Spec        *geometry.Spec `json:"spec"`
	Warnings    []string       `json:"warnings"`
}

type modelDraft struct {
	modelDraftInput
	modelSuggestion
	ID              int64  `json:"id"`
	JobID           int64  `json:"job_id"`
	Status          string `json:"status"`
	SizeBasis       string `json:"size_basis"`
	Error           string `json:"error"`
	CreatedAt       string `json:"created_at"`
	ConfirmedPropID *int64 `json:"confirmed_prop_id,omitempty"`
	Revision        int    `json:"revision"`
	owner           int64
	propUpdatedAt   string
}

const modelDraftSelect = `SELECT d.id,d.job_id,d.created_by,d.shop_id,d.prop_id,d.prop_updated_at,d.revision,d.mode,d.prompt,d.known_size_cm,
	d.suggestion,d.confirmed_prop_id,d.created_at,j.status,j.message FROM prop_model_drafts d JOIN jobs j ON j.id=d.job_id`

func scanModelDraft(row core.Scanner) (modelDraft, error) {
	var draft modelDraft
	var sizes, suggestion, message string
	err := row.Scan(&draft.ID, &draft.JobID, &draft.owner, &draft.ShopID, &draft.PropID, &draft.propUpdatedAt, &draft.Revision, &draft.Mode,
		&draft.Prompt, &sizes, &suggestion, &draft.ConfirmedPropID, &draft.CreatedAt, &draft.Status, &message)
	if err != nil {
		return draft, err
	}
	if err = json.Unmarshal([]byte(sizes), &draft.KnownSizeCM); err != nil {
		return draft, err
	}
	if err = json.Unmarshal([]byte(suggestion), &draft.modelSuggestion); err != nil {
		return draft, err
	}
	if draft.Warnings == nil {
		draft.Warnings = []string{}
	}
	draft.SizeBasis = "suggested"
	if known := draft.KnownSizeCM; known != nil && known.W > 0 && known.D > 0 && known.H > 0 {
		draft.SizeBasis = "provided"
	}
	if draft.ConfirmedPropID != nil {
		draft.Status = "confirmed"
	} else if draft.Status == "failed" {
		draft.Error = message
	}
	return draft, nil
}

func getModelDraft(ctx context.Context, q modelQuery, id int64) (modelDraft, error) {
	draft, err := scanModelDraft(q.QueryRowContext(ctx, modelDraftSelect+" WHERE d.id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		err = invalid(404, "模型草稿不存在")
	}
	return draft, err
}

func modelAccess(ctx context.Context, q modelQuery, userID int64, shopID *int64) error {
	user, err := core.ScanUser(q.QueryRowContext(ctx, core.UserQuery+" WHERE u.id=?", userID))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !canManageModel(user)) {
		return invalid(403, "没有维护道具模型的权限")
	}
	if err != nil {
		return err
	}
	return modelShopAccess(ctx, q, user, shopID)
}

func canManageModel(user core.User) bool {
	return !user.Disabled && user.Role.Scope != "shares" && user.Has(core.CreativeTemplate)
}

func modelShopAccess(ctx context.Context, q modelQuery, user core.User, shopID *int64) error {
	if shopID == nil {
		return nil
	}
	var allowed bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM shops s WHERE s.id=? AND s.archived=0
		AND (? OR (? AND EXISTS(SELECT 1 FROM user_shops WHERE user_id=? AND shop_id=s.id))))`,
		*shopID, user.Role.Key == "admin", user.Role.Scope == "shops", user.ID).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return invalid(404, "店铺不存在或已归档")
	}
	return nil
}

func draftAccess(ctx context.Context, q modelQuery, draft modelDraft, userID int64) error {
	if draft.owner != userID {
		return invalid(404, "模型草稿不存在")
	}
	return modelAccess(ctx, q, userID, draft.ShopID)
}

func attachedProp(ctx context.Context, q modelQuery, draft modelDraft) (Prop, error) {
	if draft.PropID == nil {
		return Prop{ShopID: draft.ShopID}, nil
	}
	prop, err := get(ctx, q, *draft.PropID)
	if err != nil {
		return prop, err
	}
	if prop.Archived || shopChanged(draft.ShopID, prop.ShopID) || prop.UpdatedAt != draft.propUpdatedAt || modelVersion(prop) != draft.Revision {
		return prop, invalid(409, "道具资料已变化，请重新创建模型草稿")
	}
	return prop, nil
}

func (module *Module) createModelDraft(writer http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	request.Body = http.MaxBytesReader(writer, request.Body, 32<<20)
	if err := request.ParseMultipartForm(1 << 20); err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			core.Fail(writer, 413, "照片合计不能超过 32 MB")
		} else {
			core.Fail(writer, 400, "模型草稿上传格式不正确")
		}
		return
	}
	defer request.MultipartForm.RemoveAll()
	var input modelDraftInput
	inputs := request.MultipartForm.Value["input"]
	files := request.MultipartForm.File["photos"]
	if len(inputs) != 1 || len(inputs[0]) > 16<<10 || json.Unmarshal([]byte(inputs[0]), &input) != nil {
		core.Fail(writer, 400, "模型草稿参数不正确")
		return
	}
	input.Prompt = strings.TrimSpace(input.Prompt)
	if !contains([]string{"description", "recommend", "photo"}, input.Mode) {
		core.Fail(writer, 400, "建模方式不正确")
		return
	}
	if utf8.RuneCountInString(input.Prompt) > 2000 || (input.Mode != "photo" && input.Prompt == "") {
		core.Fail(writer, 400, "请填写 1–2000 字的建模要求")
		return
	}
	if (input.Mode == "photo" && (len(files) < 1 || len(files) > 4)) || (input.Mode != "photo" && len(files) > 0) {
		core.Fail(writer, 400, "照片建模需要上传 1–4 张原始照片")
		return
	}
	if input.KnownSizeCM != nil {
		if *input.KnownSizeCM == (SizeCM{}) {
			input.KnownSizeCM = nil
		} else if err := validSize(*input.KnownSizeCM); err != nil {
			fail(writer, err)
			return
		}
		if known := input.KnownSizeCM; known != nil {
			for _, size := range []float64{known.W, known.D, known.H} {
				if size != 0 && size < geometry.MinSizeCM {
					core.Fail(writer, 400, fmt.Sprintf("已知尺寸至少为 %g 厘米", geometry.MinSizeCM))
					return
				}
			}
		}
	}
	userID := core.CurrentUser(request).ID
	if err := modelAccess(ctx, module.DB, userID, input.ShopID); err != nil {
		fail(writer, err)
		return
	}
	photos := make([][]byte, 0, len(files))
	for _, file := range files {
		part, err := file.Open()
		if err != nil {
			fail(writer, err)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(part, maxReferenceBytes+1))
		part.Close()
		if err != nil {
			fail(writer, err)
			return
		}
		_, width, height, err := imageInfo(raw)
		if err != nil {
			fail(writer, err)
			return
		}
		if int64(width)*int64(height) > 40_000_000 {
			core.Fail(writer, 400, "原始照片分辨率过高")
			return
		}
		photos = append(photos, raw)
	}
	draft, err := module.queueModelDraft(request, input, photos)
	if err != nil {
		fail(writer, err)
		return
	}
	module.Wake()
	core.WriteJSON(writer, 202, core.Object{"draft": draft, "job_id": draft.JobID})
}

func (module *Module) queueModelDraft(request *http.Request, input modelDraftInput, photos [][]byte) (modelDraft, error) {
	ctx := request.Context()
	userID := core.CurrentUser(request).ID
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		return modelDraft{}, err
	}
	defer tx.Rollback()
	if err = modelAccess(ctx, tx, userID, input.ShopID); err != nil {
		return modelDraft{}, err
	}
	var updatedAt string
	var revision int
	if input.PropID != nil {
		prop, err := get(ctx, tx, *input.PropID)
		if err != nil {
			return modelDraft{}, err
		}
		if shopChanged(input.ShopID, prop.ShopID) {
			return modelDraft{}, invalid(404, "道具不存在")
		}
		if prop.Archived {
			return modelDraft{}, invalid(409, "道具已归档")
		}
		updatedAt, revision = prop.UpdatedAt, modelVersion(prop)
	}
	now := core.Now()
	result, err := tx.ExecContext(ctx, `INSERT INTO prop_model_drafts(created_by,shop_id,prop_id,prop_updated_at,revision,mode,prompt,known_size_cm,created_at)
		VALUES(?,?,?,?,?,?,?,?,?)`, userID, input.ShopID, input.PropID, updatedAt, revision, input.Mode, input.Prompt, core.JS(input.KnownSizeCM), now)
	if err != nil {
		return modelDraft{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return modelDraft{}, err
	}
	for index, raw := range photos {
		if _, err = tx.ExecContext(ctx, "INSERT INTO prop_model_photos(draft_id,position,source,sha256,data) VALUES(?,?,'upload',?,?)", id, index, photoHash(raw), raw); err != nil {
			return modelDraft{}, err
		}
	}
	jobID, err := enqueueModelSuggestion(ctx, tx, id, userID)
	if err != nil {
		return modelDraft{}, err
	}
	if err = core.AuditTx(tx, request, "prop.model_queue", "prop_model", id, core.Object{"job_id": jobID, "mode": input.Mode, "photo_count": len(photos), "prop_id": input.PropID}); err != nil {
		return modelDraft{}, err
	}
	draft, err := getModelDraft(ctx, tx, id)
	if err != nil {
		return modelDraft{}, err
	}
	return draft, tx.Commit()
}

func enqueueModelSuggestion(ctx context.Context, tx *sql.Tx, draftID, userID int64) (int64, error) {
	result, err := tx.ExecContext(ctx, `INSERT INTO jobs(kind,target_type,target_id,user_id,status,steps,created_at) VALUES(?,'prop_model',?,?,'queued','suggest',?)`,
		modelJobKind, draftID, userID, core.Now())
	if err != nil {
		return 0, err
	}
	jobID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE prop_model_drafts SET job_id=?,suggestion='{}' WHERE id=?", jobID, draftID)
	return jobID, err
}

func (module *Module) retryModelDraft(writer http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	id, userID := core.ID(request, "id"), core.CurrentUser(request).ID
	var input struct {
		JobID int64 `json:"job_id"`
	}
	if !core.Decode(writer, request, &input) {
		return
	}
	check := func(q modelQuery) error {
		draft, err := getModelDraft(ctx, q, id)
		if err != nil {
			return err
		}
		if err = draftAccess(ctx, q, draft, userID); err != nil {
			return err
		}
		if draft.Status != "failed" || draft.JobID != input.JobID {
			return invalid(409, "草稿状态已更新，请重新读取")
		}
		_, err = attachedProp(ctx, q, draft)
		return err
	}
	if err := check(module.DB); err != nil {
		fail(writer, err)
		return
	}
	if tp := module.WorkbenchTextProvider(); tp == "codex" {
		if status := module.LocalCodexStatus(ctx); !status.Available {
			core.Fail(writer, http.StatusServiceUnavailable, status.Message)
			return
		}
	} else if !module.HasTextAI(core.WithTextProvider(ctx, tp)) {
		core.Fail(writer, http.StatusServiceUnavailable, "当前文本 AI 渠道不可用，请检查设置")
		return
	}
	tx, err := module.DB.BeginTx(ctx, nil)
	if err != nil {
		fail(writer, err)
		return
	}
	defer tx.Rollback()
	if err = check(tx); err != nil {
		fail(writer, err)
		return
	}
	jobID, err := enqueueModelSuggestion(ctx, tx, id, userID)
	if err == nil {
		err = core.AuditTx(tx, request, "prop.model_retry", "prop_model", id, core.Object{"job_id": jobID, "previous_job_id": input.JobID})
	}
	if err != nil {
		fail(writer, err)
		return
	}
	draft, err := getModelDraft(ctx, tx, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		fail(writer, err)
		return
	}
	module.Wake()
	core.WriteJSON(writer, 202, core.Object{"draft": draft, "job_id": jobID})
}

func (module *Module) readModelDraft(writer http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	draft, err := getModelDraft(ctx, module.DB, core.ID(request, "id"))
	if err == nil {
		err = draftAccess(ctx, module.DB, draft, core.CurrentUser(request).ID)
	}
	if err != nil {
		fail(writer, err)
		return
	}
	core.WriteJSON(writer, 200, core.Object{"draft": draft})
}

func (module *Module) listModelDrafts(writer http.ResponseWriter, request *http.Request) {
	ctx := request.Context()
	user := core.CurrentUser(request)
	if !canManageModel(user) {
		core.Fail(writer, 403, "没有维护道具模型的权限")
		return
	}
	args := []any{user.ID, user.Role.Key == "admin", user.Role.Scope == "shops", user.ID}
	query := modelDraftSelect + ` WHERE d.created_by=? AND (d.shop_id IS NULL OR EXISTS(
		SELECT 1 FROM shops s WHERE s.id=d.shop_id AND s.archived=0
		AND (? OR (? AND EXISTS(SELECT 1 FROM user_shops WHERE user_id=? AND shop_id=s.id)))))`
	if raw := request.URL.Query().Get("prop_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			core.Fail(writer, 400, "道具编号不正确")
			return
		}
		query += " AND d.prop_id=?"
		args = append(args, id)
	}
	rows, err := module.DB.QueryContext(ctx, query+" ORDER BY d.id DESC LIMIT 30", args...)
	if err != nil {
		fail(writer, err)
		return
	}
	defer rows.Close()
	items := []modelDraft{}
	for rows.Next() {
		draft, err := scanModelDraft(rows)
		if err != nil {
			fail(writer, err)
			return
		}
		items = append(items, draft)
	}
	if err = rows.Err(); err != nil {
		fail(writer, err)
		return
	}
	core.WriteJSON(writer, 200, core.Object{"items": items})
}

func photoHash(raw []byte) string {
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func loadModelPhotos(ctx context.Context, q modelQuery, draft modelDraft, decode bool) ([]image.Image, string, error) {
	rows, err := q.QueryContext(ctx, "SELECT position,source,sha256,data FROM prop_model_photos WHERE draft_id=? ORDER BY position", draft.ID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	hashes := []string{}
	photos := [][]byte{}
	for rows.Next() {
		var position int
		var source, hash string
		var raw []byte
		if err = rows.Scan(&position, &source, &hash, &raw); err != nil {
			return nil, "", err
		}
		if position != len(hashes) || position >= 4 || source != "upload" || photoHash(raw) != hash {
			return nil, "", invalid(409, "原始照片已变化，请重新提交")
		}
		hashes = append(hashes, hash)
		if decode {
			photos = append(photos, raw)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	if err = rows.Close(); err != nil {
		return nil, "", err
	}
	if (draft.Mode == "photo") != (len(hashes) > 0) {
		return nil, "", invalid(409, "原始照片已变化，请重新提交")
	}
	refs := make([]image.Image, 0, len(photos))
	for _, raw := range photos {
		im, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, "", fmt.Errorf("原始照片无法读取，请重新上传")
		}
		if orientation := imaging.ReadExif(raw).Orientation; orientation > 1 {
			im = imaging.Geometry(im, orientation, 0, nil)
		}
		refs = append(refs, imaging.Resize(im, 1024))
	}
	return refs, strings.Join(hashes, ","), nil
}
