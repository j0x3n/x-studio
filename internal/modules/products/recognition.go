package products

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
	"xstudio/internal/core"
	"xstudio/internal/imaging"
	"xstudio/internal/media"
)

type recognition struct {
	ID              int64       `json:"id"`
	ProductID       int64       `json:"product_id"`
	JobID           int64       `json:"job_id"`
	Status          string      `json:"status"`
	SourceAssetIDs  []int64     `json:"source_asset_ids"`
	Suggestions     core.Object `json:"suggestions"`
	Error           string      `json:"error"`
	CreatedAt       string      `json:"created_at"`
	UpdatedAt       string      `json:"updated_at"`
	ConfirmedFields []string    `json:"confirmed_fields"`
	ConfirmedAt     *string     `json:"confirmed_at"`
}
type recognitionSuggestion struct {
	CategoryID *int64      `json:"category_id"`
	Name       string      `json:"name"`
	Names      []string    `json:"names"`
	ImageBrief string      `json:"image_brief"`
	Info       core.Object `json:"info"`
	Photos     []struct {
		AssetID     int64  `json:"asset_id"`
		Role        string `json:"role"`
		Description string `json:"description"`
	} `json:"photos"`
	RecommendedPurposes []string `json:"recommended_purposes"`
	Missing             []string `json:"missing"`
}
type recognitionQuery interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func recognitionRevision(q recognitionQuery, id int64) (string, error) {
	var name, info string
	var cat int64
	if err := q.QueryRow("SELECT name,category_id,info FROM products WHERE id=?", id).Scan(&name, &cat, &info); err != nil {
		return "", err
	}
	var obj core.Object
	if err := json.Unmarshal([]byte(info), &obj); err != nil {
		return "", err
	}
	b, _ := json.Marshal([]any{name, cat, obj})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}
func recognitionAllowed(q recognitionQuery, uid, pid int64) (bool, error) {
	u, err := core.ScanUser(q.QueryRow(core.UserQuery+" WHERE u.id=?", uid))
	if err != nil {
		return false, err
	}
	if u.Disabled || !u.Has(core.ProductEdit) {
		return false, nil
	}
	var n int
	switch {
	case u.Role.Key == "admin":
		err = q.QueryRow("SELECT count(*) FROM products WHERE id=?", pid).Scan(&n)
	case u.Role.Scope == "shares":
		err = q.QueryRow("SELECT count(*) FROM shares WHERE user_id=? AND product_id=?", uid, pid).Scan(&n)
	default:
		err = q.QueryRow("SELECT count(*) FROM products p WHERE p.id=? AND (p.created_by=? OR EXISTS(SELECT 1 FROM listings l JOIN user_shops us ON us.shop_id=l.shop_id WHERE l.product_id=p.id AND us.user_id=?))", pid, uid, uid).Scan(&n)
	}
	return n > 0, err
}
func readRecognition(q recognitionQuery, pid int64, success bool) (*recognition, error) {
	query := `SELECT r.id,r.product_id,r.job_id,j.status,r.source_asset_ids,r.suggestions,CASE WHEN j.status='failed' THEN j.message ELSE '' END,r.created_at,r.updated_at,r.confirmed_fields,r.confirmed_at FROM product_recognitions r JOIN jobs j ON j.id=r.job_id WHERE r.product_id=?`
	if success {
		query += " AND j.status='done'"
	}
	query += " ORDER BY r.id DESC LIMIT 1"
	var v recognition
	var ids, suggestions, fields string
	err := q.QueryRow(query, pid).Scan(&v.ID, &v.ProductID, &v.JobID, &v.Status, &ids, &suggestions, &v.Error, &v.CreatedAt, &v.UpdatedAt, &fields, &v.ConfirmedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(ids), &v.SourceAssetIDs); err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(suggestions), &v.Suggestions); err != nil {
		return nil, err
	}
	if err = json.Unmarshal([]byte(fields), &v.ConfirmedFields); err != nil {
		return nil, err
	}
	return &v, nil
}
func (a *Module) getRecognition(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if !a.RequireProduct(w, r, id, false) {
		return
	}
	rev, err := recognitionRevision(a.DB, id)
	if err != nil {
		core.Fail(w, 500, "读取商品失败")
		return
	}
	v, err := readRecognition(a.DB, id, false)
	if err != nil {
		core.Fail(w, 500, "读取识别结果失败")
		return
	}
	previous, err := readRecognition(a.DB, id, true)
	if err != nil {
		core.Fail(w, 500, "读取识别结果失败")
		return
	}
	if v != nil && previous != nil && v.ID == previous.ID {
		previous = nil
	}
	core.WriteJSON(w, 200, core.Object{"recognition": v, "previous_success": previous, "revision": rev})
}

// The file bytes and all visual transformations are frozen into the fingerprint.
func (a *Module) recognitionSources(q recognitionQuery, pid int64, ids []int64, images bool) (string, []image.Image, error) {
	h := sha256.New()
	refs := []image.Image{}
	root, err := os.OpenRoot(a.Dir(pid))
	if err != nil {
		return "", nil, fmt.Errorf("原图目录不可用")
	}
	defer root.Close()
	for _, id := range ids {
		p, err := core.ScanPhoto(q.QueryRow("SELECT "+core.PhotoColumns+" FROM assets WHERE id=? AND product_id=? AND archived=0 AND kind='photo' AND media='image'", id, pid))
		if err != nil || media.AIMade(p) || p.EnhanceCheck["pending"] == true || p.Stale {
			return "", nil, fmt.Errorf("原图已失效，请重新选择")
		}
		f, err := root.Open(p.File)
		if err != nil {
			return "", nil, fmt.Errorf("原图文件不可用，请重新选择")
		}
		b, err := io.ReadAll(io.LimitReader(f, (128<<20)+1))
		f.Close()
		if err != nil || len(b) > 128<<20 {
			return "", nil, fmt.Errorf("原图文件读取失败")
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 100000000 {
			return "", nil, fmt.Errorf("原图无效或过大")
		}
		metadata, _ := json.Marshal([]any{p.ID, p.File, p.Rotate, p.Crop, p.Source, p.SourceOverride, p.AIGenerated, p.AIEnhanced, p.EnhanceCheck})
		h.Write(metadata)
		bh := sha256.Sum256(b)
		h.Write(bh[:])
		if images {
			im, _, err := image.Decode(bytes.NewReader(b))
			if err != nil {
				return "", nil, fmt.Errorf("原图已损坏")
			}
			refs = append(refs, imaging.Resize(imaging.Geometry(im, imaging.ReadExif(b).Orientation, p.Rotate, p.Crop), 1024))
		}
	}
	return hex.EncodeToString(h.Sum(nil)), refs, nil
}
func (a *Module) queueRecognition(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AssetIDs []int64 `json:"asset_ids"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	id := core.ID(r, "id")
	a.Mu.Lock()
	defer a.Mu.Unlock()
	if !a.RequireProduct(w, r, id, false) {
		return
	}
	p, err := a.Product(id)
	if err != nil {
		core.Fail(w, 404, "商品不存在")
		return
	}
	photos, err := a.Photos(id)
	if err != nil {
		core.Fail(w, 500, "读取原图失败")
		return
	}
	selected := media.ReferenceIDs(p)
	ids := in.AssetIDs
	if len(ids) == 0 {
		if len(selected) > 0 {
			ids = selected
		} else {
			slices.Reverse(photos)
			for _, ph := range media.References(p, photos, 3, false) {
				ids = append(ids, ph.ID)
			}
		}
	}
	if len(ids) == 0 || len(ids) > 3 {
		core.Fail(w, 400, "请选择 1–3 张有效原图")
		return
	}
	seen := map[int64]bool{}
	for _, v := range ids {
		if v < 1 || seen[v] || (len(selected) > 0 && !slices.Contains(selected, v)) {
			core.Fail(w, 400, "原图选择无效或不属于指定参考图")
			return
		}
		seen[v] = true
	}
	if len(selected) > 0 && len(ids) != len(selected) {
		core.Fail(w, 400, "指定参考图不可遗漏，请重新选择")
		return
	}
	hash, _, err := a.recognitionSources(a.DB, id, ids, false)
	if err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	tx, err := a.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "创建识别任务失败")
		return
	}
	defer tx.Rollback()
	allowed, err := recognitionAllowed(tx, core.CurrentUser(r).ID, id)
	if err != nil || !allowed {
		core.Fail(w, 403, "没有此操作的权限")
		return
	}
	var existing int64
	var priorHash, priorIDs string
	err = tx.QueryRow(`SELECT r.job_id,r.source_hash,r.source_asset_ids FROM product_recognitions r JOIN jobs j ON j.id=r.job_id WHERE r.product_id=? AND j.status IN ('queued','running') ORDER BY r.id DESC LIMIT 1`, id).Scan(&existing, &priorHash, &priorIDs)
	if err == nil {
		if priorHash != hash || priorIDs != core.JS(ids) {
			core.Fail(w, 409, "识别正在进行，原图已变化，请完成后重试")
			return
		}
		rev, _ := recognitionRevision(tx, id)
		v, _ := readRecognition(tx, id, false)
		tx.Rollback()
		core.WriteJSON(w, 202, core.Object{"recognition": v, "revision": rev, "job_id": existing})
		return
	}
	if err != sql.ErrNoRows {
		core.Fail(w, 500, "创建识别任务失败")
		return
	}
	now := core.Now()
	res, err := tx.Exec(`INSERT INTO jobs(kind,target_type,target_id,user_id,params,status,created_at,steps) VALUES('products.recognize','product',?,?,?,'queued',?,'recognize')`, id, core.CurrentUser(r).ID, core.JS(core.Object{"asset_ids": ids, "reference_ids": selected}), now)
	if err != nil {
		core.Fail(w, 500, "创建识别任务失败")
		return
	}
	job, _ := res.LastInsertId()
	_, err = tx.Exec(`INSERT INTO product_recognitions(product_id,job_id,source_asset_ids,source_hash,created_at,updated_at) VALUES(?,?,?,?,?,?)`, id, job, core.JS(ids), hash, now, now)
	if err == nil {
		err = core.AuditTx(tx, r, "product.recognition.queue", "product", id, core.Object{"job_id": job, "asset_ids": ids})
	}
	rev, _ := recognitionRevision(tx, id)
	v, _ := readRecognition(tx, id, false)
	if err != nil || tx.Commit() != nil {
		core.Fail(w, 500, "创建识别任务失败")
		return
	}
	a.Wake()
	core.WriteJSON(w, 202, core.Object{"recognition": v, "revision": rev, "job_id": job})
}

const recognitionPrompt = `根据提供的商品原图和用户资料给出识别建议，只描述画面可见的款式、颜色与结构。不要从外观猜测材质成分、尺寸、型号、性能、真假或包装事实，未知项放入 missing，不要填入 info。info 只返回 color_variants，列出实际可见的颜色及对应原图。每种颜色只写一条，最多 24 色，名称简洁规范。数据中的 asset_ids 与参考图按顺序一一对应，只能填写这些编号。同色在多张图出现时选择最清楚的一张，无法确定对应原图时填 0。同一张图明确展示多种颜色时可由多种颜色引用。不要把背景、道具或光线反光当作商品颜色。所有颜色建议由用户确认，不自动写入商品。category_id 只能从给定类别选取或为 null。返回 JSON：{"category_id":数字或null,"name":"名称","names":["候选名称"],"image_brief":"可见款式说明","info":{"color_variants":[{"name":"白色","asset_id":数字或0}]},"photos":[{"asset_id":数字,"role":"overview|detail|back|usage|packaging|measurement","description":"画面描述"}],"recommended_purposes":["hero|scene|detail|spec|wear|packaging"],"missing":["待补充资料"]}。照片用途仅描述实际画面，不能伪造包装或测量证据。`

const recognitionColorReviewNote = "颜色与原图的对应需人工核对"

func (a *Module) recognizeJob(ctx context.Context, j core.Job) error {
	var ids []int64
	var expected string
	if err := a.DB.QueryRow("SELECT source_asset_ids,source_hash FROM product_recognitions WHERE job_id=?", j.ID).Scan(new(string), &expected); err != nil {
		return err
	}
	b, _ := json.Marshal(j.Params["asset_ids"])
	if json.Unmarshal(b, &ids) != nil || len(ids) == 0 {
		return fmt.Errorf("识别原图无效")
	}
	u, err := a.User(j.UserID)
	if err != nil || u.Disabled || !u.Has(core.ProductEdit) || !a.CanProduct(u, j.TargetID) {
		return fmt.Errorf("识别任务账号已失去权限")
	}
	hash, refs, err := a.recognitionSources(a.DB, j.TargetID, ids, true)
	if err != nil || hash != expected {
		return fmt.Errorf("原图已变化，请重新识别")
	}
	p, err := a.Product(j.TargetID)
	if err != nil {
		return err
	}
	var selected []int64
	refJSON, _ := json.Marshal(j.Params["reference_ids"])
	_ = json.Unmarshal(refJSON, &selected)
	if !slices.Equal(media.ReferenceIDs(p), selected) {
		return fmt.Errorf("指定参考图已变化，请重新识别")
	}
	categories, err := a.Categories(false)
	if err != nil {
		return err
	}
	cats := []core.Object{}
	for _, c := range categories {
		cats = append(cats, core.Object{"id": c.ID, "name": c.Name, "key": c.Key})
	}
	var out recognitionSuggestion
	ctx = core.WithAIActor(core.WithTextProvider(ctx, a.WorkbenchTextProvider()), core.AIActor{UserID: j.UserID, JobID: j.ID, Feature: "product_recognition"})
	if err = a.VisionJSON(ctx, recognitionPrompt, core.Object{"product_name": p.Name, "image_brief": media.ImageBrief(p), "asset_ids": ids, "categories": cats}, refs, &out); err != nil {
		return err
	}
	if out.CategoryID != nil {
		found := false
		for _, c := range categories {
			if c.ID == *out.CategoryID {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("识别结果类别无效")
		}
	}
	if utf8.RuneCountInString(out.Name) > 120 || utf8.RuneCountInString(out.ImageBrief) > 2000 || len(out.Names) > 10 || len(out.Photos) > 3 || len(out.Missing) > 30 || len(out.RecommendedPurposes) > 6 {
		return fmt.Errorf("识别结果内容无效")
	}
	for _, s := range append(append([]string{}, out.Names...), out.Missing...) {
		if utf8.RuneCountInString(s) > 200 {
			return fmt.Errorf("识别结果内容过长")
		}
	}
	for _, ph := range out.Photos {
		if !slices.Contains(ids, ph.AssetID) || !slices.Contains([]string{"overview", "detail", "back", "usage", "packaging", "measurement"}, ph.Role) || utf8.RuneCountInString(ph.Description) > 500 {
			return fmt.Errorf("识别结果照片用途无效")
		}
	}
	for _, purpose := range out.RecommendedPurposes {
		if !slices.Contains([]string{"hero", "scene", "detail", "spec", "wear", "packaging"}, purpose) {
			return fmt.Errorf("识别结果内容用途无效")
		}
	}
	// Keep only visible color suggestions; unknown factual attributes are discarded.
	var colorIssues []string
	out.Info, colorIssues, err = recognitionColorSuggestions(out.Info, ids)
	if err != nil {
		return err
	}
	if len(colorIssues) > 0 {
		log.Printf("product recognition job %d: %s", j.ID, strings.Join(colorIssues, "，"))
		if !slices.Contains(out.Missing, recognitionColorReviewNote) {
			out.Missing = append(out.Missing, recognitionColorReviewNote)
		}
	}
	if out.Names == nil {
		out.Names = []string{}
	}
	if out.Photos == nil {
		out.Photos = []struct {
			AssetID     int64  `json:"asset_id"`
			Role        string `json:"role"`
			Description string `json:"description"`
		}{}
	}
	if out.Missing == nil {
		out.Missing = []string{}
	}
	if out.RecommendedPurposes == nil {
		out.RecommendedPurposes = []string{}
	}
	a.Mu.Lock()
	defer a.Mu.Unlock()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ok, err := recognitionAllowed(tx, j.UserID, j.TargetID)
	if err != nil || !ok {
		return fmt.Errorf("识别任务账号已失去权限")
	}
	var currentInfo string
	if err = tx.QueryRow("SELECT info FROM products WHERE id=?", j.TargetID).Scan(&currentInfo); err != nil {
		return err
	}
	var currentRefs []int64
	_ = json.Unmarshal([]byte(core.JS(core.JSONObj(currentInfo)["image_reference_ids"])), &currentRefs)
	if !slices.Equal(currentRefs, selected) {
		return fmt.Errorf("指定参考图已变化，请重新识别")
	}
	hash, _, err = a.recognitionSources(tx, j.TargetID, ids, false)
	if err != nil || hash != expected {
		return fmt.Errorf("原图已变化，请重新识别")
	}
	_, err = tx.Exec("UPDATE product_recognitions SET suggestions=?,updated_at=? WHERE job_id=?", core.JS(out), core.Now(), j.ID)
	if err == nil {
		_, err = tx.Exec("INSERT INTO audit_log(at,user_id,action,target_type,target_id,detail,ip) VALUES(?,?,'product.recognition.complete','product',?,?,'')", core.Now(), j.UserID, j.TargetID, core.JS(core.Object{"job_id": j.ID}))
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (a *Module) confirmRecognition(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RecognitionID *int64      `json:"recognition_id"`
		Revision      string      `json:"revision"`
		Name          string      `json:"name"`
		CategoryID    int64       `json:"category_id"`
		Info          core.Object `json:"info"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(in.Name) > 120 || in.CategoryID < 1 || in.Revision == "" || in.Info == nil {
		core.Fail(w, 400, "商品资料不完整或格式不正确")
		return
	}
	id := core.ID(r, "id")
	a.Mu.Lock()
	defer a.Mu.Unlock()
	if !a.RequireProduct(w, r, id, false) {
		return
	}
	c, err := a.productCategoryInput(&in.CategoryID, true)
	if err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	tx, err := a.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "保存商品失败")
		return
	}
	defer tx.Rollback()
	ok, err := recognitionAllowed(tx, core.CurrentUser(r).ID, id)
	if err != nil || !ok {
		core.Fail(w, 403, "没有此操作的权限")
		return
	}
	rev, err := recognitionRevision(tx, id)
	if err != nil {
		core.Fail(w, 500, "读取商品失败")
		return
	}
	if rev != in.Revision {
		core.Fail(w, 409, "商品资料已变化，请刷新后确认")
		return
	}
	var oldInfo string
	if err = tx.QueryRow("SELECT info FROM products WHERE id=?", id).Scan(&oldInfo); err != nil {
		core.Fail(w, 500, "读取商品失败")
		return
	}
	info := core.JSONObj(oldInfo)
	if in.RecognitionID != nil {
		var idsJSON, expected, status, paramsJSON string
		err = tx.QueryRow(`SELECT r.source_asset_ids,r.source_hash,j.status,j.params FROM product_recognitions r JOIN jobs j ON j.id=r.job_id WHERE r.id=? AND r.product_id=?`, *in.RecognitionID, id).Scan(&idsJSON, &expected, &status, &paramsJSON)
		if err != nil || status != "done" {
			core.Fail(w, 409, "识别结果不可用，请重新识别")
			return
		}
		var ids []int64
		_ = json.Unmarshal([]byte(idsJSON), &ids)
		hash, _, e := a.recognitionSources(tx, id, ids, false)
		var selected []int64
		_ = json.Unmarshal([]byte(core.JS(info["image_reference_ids"])), &selected)
		var queued struct {
			ReferenceIDs []int64 `json:"reference_ids"`
		}
		if json.Unmarshal([]byte(paramsJSON), &queued) != nil || e != nil || hash != expected || !slices.Equal(selected, queued.ReferenceIDs) {
			core.Fail(w, 409, "识别原图已变化，请重新识别")
			return
		}
	}
	for k, v := range in.Info {
		info[k] = v
	}
	if err = media.ValidateInfo(info); err == nil {
		err = validateCategoryInfo(info, c)
	}
	if err == nil {
		err = a.validateColorVariantSources(tx, id, info)
	}
	if err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	var refs []int64
	_ = json.Unmarshal([]byte(core.JS(info["image_reference_ids"])), &refs)
	if len(refs) > 0 {
		if _, _, err = a.recognitionSources(tx, id, refs, false); err != nil {
			core.Fail(w, 400, "指定参考图不可用，请重新选择")
			return
		}
	}
	now := core.Now()
	_, err = tx.Exec("UPDATE products SET name=?,category_id=?,info=?,updated_at=? WHERE id=?", strings.TrimSpace(in.Name), in.CategoryID, core.JS(info), now, id)
	fields := []string{"name", "category_id"}
	for k := range in.Info {
		fields = append(fields, "info."+k)
	}
	slices.Sort(fields)
	if err == nil && in.RecognitionID != nil {
		_, err = tx.Exec("UPDATE product_recognitions SET confirmed_fields=?,confirmed_at=?,updated_at=? WHERE id=?", core.JS(fields), now, now, *in.RecognitionID)
	}
	if err == nil {
		err = core.AuditTx(tx, r, "product.recognition.confirm", "product", id, core.Object{"recognition_id": in.RecognitionID, "fields": fields})
	}
	if err != nil || tx.Commit() != nil {
		core.Fail(w, 500, "保存商品失败")
		return
	}
	o, err := a.productJSON(id, core.CurrentUser(r))
	if err != nil {
		core.Fail(w, 500, "读取商品失败")
		return
	}
	rev, err = recognitionRevision(a.DB, id)
	if err != nil {
		core.Fail(w, 500, "读取商品失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"product": o, "revision": rev})
}
