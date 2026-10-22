package assets

import (
	"context"
	"crypto/rand"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/imaging"
	"xstudio/internal/media"
)

type generateViewRequest struct {
	Brief    string   `json:"brief"`
	Codes    []string `json:"codes"`
	Note     string   `json:"note"`
	Size     string   `json:"size"`
	AssetIDs []int64  `json:"asset_ids"`
}

func (a *Module) generationSources(p core.Product) ([]Asset, error) {
	items, err := a.readAssets("SELECT "+assetColumns+" FROM assets WHERE product_id=? AND media='image' AND kind<>'output' AND archived=0 ORDER BY id DESC", p.ID)
	if err != nil {
		return nil, err
	}
	photos := []core.Photo{}
	for _, item := range items {
		photos = append(photos, item.Photo)
	}
	out := []Asset{}
	for _, ph := range media.References(p, photos, 3, false) {
		for _, item := range items {
			if item.ID == ph.ID {
				out = append(out, item)
			}
		}
	}
	return out, nil
}

func generationViews(p core.Product) map[string]string {
	out := map[string]string{"G1": "自定义商品图（按补充要求）"}
	for _, v := range media.ProductViews(p) {
		// 测量、包装和真人佩戴保持各自流程；本入口补充商品外观。
		if strings.HasPrefix(v.Code, "C") || strings.HasPrefix(v.Code, "F") || strings.HasPrefix(v.Code, "D") {
			continue
		}
		out[v.Code] = v.Name + "。" + v.Hint
	}
	return out
}

func (a *Module) viewsGenerate(w http.ResponseWriter, r *http.Request) {
	var raw Object
	if !decode(w, r, &raw) {
		return
	}
	var in generateViewRequest
	if strictDecode(raw, &in) != nil || len(in.Codes) == 0 || len(in.Codes) > 6 || !bounded(in.Note, 4000) {
		fail(w, 400, "请选择 1–6 个补图视角，说明不超过 4000 字")
		return
	}
	if in.Size == "" {
		in.Size = "1024x1024"
	}
	if in.Size != "1024x1024" && in.Size != "1024x1536" && in.Size != "1536x1024" {
		fail(w, 400, "补图尺寸不正确")
		return
	}
	a.Mu.Lock()
	defer a.Mu.Unlock()
	p, ok := a.authorizedProduct(w, r, idParam(r, "id"), true)
	if !ok {
		return
	}
	allowed, seen := generationViews(p), map[string]bool{}
	for _, code := range in.Codes {
		if allowed[code] == "" || seen[code] || (code == "G1" && strings.TrimSpace(in.Note) == "") {
			fail(w, 400, "补图视角不正确、重复，或自定义要求为空")
			return
		}
		seen[code] = true
	}
	sources, err := a.generationSources(p)
	if err != nil {
		fail(w, 500, "读取出图参考图失败")
		return
	}
	if len(sources) == 0 {
		fail(w, 400, "先上传至少一张原图，或重新选择有效的参考图")
		return
	}
	if selected := media.ReferenceIDs(p); len(selected) > 0 && len(sources) != len(selected) {
		fail(w, 400, "部分出图参考图已不可用，请重新选择原图")
		return
	}
	in.Brief = media.ImageBrief(p)
	in.AssetIDs = nil // 来源由当前商品配置决定，不接受跨商品引用。
	for _, source := range sources {
		in.AssetIDs = append(in.AssetIDs, source.ID)
	}
	j, err := a.enqueue("assets.views_generate", p.ID, currentUser(r).ID, in)
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	a.Audit(r, "assets.views_generate", "product", p.ID, Object{"job_id": j.ID, "codes": in.Codes, "asset_ids": in.AssetIDs})
	writeJSON(w, 202, Object{"job_id": j.ID, "job": j})
}

func (a *Module) executeViewsGenerate(ctx context.Context, j core.Job) error {
	unlock := a.lockAI(j.UserID)
	defer unlock()
	ctx = core.WithAIActor(ctx, core.AIActor{UserID: j.UserID, JobID: j.ID})
	var in generateViewRequest
	if err := decodeObject(j.Params, &in); err != nil {
		return err
	}
	_, sources, err := a.jobAssets(ctx, j, in.AssetIDs, core.AssetProcess)
	if err != nil {
		return err
	}
	p, err := a.Product(j.TargetID)
	if err != nil {
		return err
	}
	prompt, err := a.prompt("商品-补视角.md")
	if err != nil {
		return err
	}
	if err = a.checkQuota(j.UserID, len(in.Codes), 0); err != nil {
		return err
	}
	refs := []image.Image{}
	for _, source := range sources {
		fresh, e := a.freshViewAsset(ctx, j, source.ID, core.AssetProcess)
		if e != nil {
			return e
		}
		im, ex, e := a.load(fresh)
		if e != nil {
			return e
		}
		refs = append(refs, imaging.Geometry(im, ex.Orientation, fresh.Rotate, fresh.Crop))
	}
	results := []Object{}
	for _, code := range in.Codes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		result := Object{"code": code + media.AISuffix}
		view := generationViews(p)[code]
		if view == "" {
			return fmt.Errorf("商品视角配置已变化，请重新提交补图")
		}
		for _, id := range in.AssetIDs {
			if _, e := a.freshViewAsset(ctx, j, id, core.AssetProcess); e != nil {
				return e
			}
		}
		text := strings.NewReplacer("{view}", view, "{info}", p.Name+"；"+js(p.Info), "{brief}", in.Brief, "{note}", in.Note).Replace(prompt)
		data, e := a.EditImageSize(core.WithFeature(ctx, "fill"), text, refs, in.Size)
		if e == nil {
			var id int64
			id, e = a.publishGeneratedView(ctx, j, in, code, view, text, data)
			result["new_asset_id"] = id
		}
		if e != nil {
			result["error"] = a.SafeAIError(e.Error())
		}
		results = append(results, result)
		if _, err = a.DB.ExecContext(ctx, "UPDATE jobs SET result=?,progress=? WHERE id=?", js(Object{"items": results}), len(results)*100/len(in.Codes), j.ID); err != nil {
			return err
		}
	}
	return a.saveResults(j, results)
}

func (a *Module) publishGeneratedView(ctx context.Context, j core.Job, in generateViewRequest, code, view, prompt string, data []byte) (int64, error) {
	cfg, _, err := imageConfig(data)
	if err != nil {
		return 0, err
	}
	dir := filepath.Join(a.Dir(j.TargetID), "原图")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return 0, err
	}
	file := "原图/view_" + rand.Text() + ".png"
	path := filepath.Join(a.Dir(j.TargetID), filepath.FromSlash(file))
	if err = os.WriteFile(path, data, 0600); err != nil {
		return 0, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(path)
		}
	}()
	a.Mu.Lock()
	defer a.Mu.Unlock()
	for _, id := range in.AssetIDs {
		if _, err = a.freshViewAsset(ctx, j, id, core.AssetProcess); err != nil {
			return 0, err
		}
	}
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// 每次补图都保留新版本，不覆盖原图。相同 AI 视角只保留最新编号供下游取用。
	aiCode := code + media.AISuffix
	if _, err = tx.ExecContext(ctx, "UPDATE assets SET code='',updated_at=? WHERE product_id=? AND code=? AND ai_generated=1", now(), j.TargetID, aiCode); err != nil {
		return 0, err
	}
	op := Object{"feature": "views_generate", "code": code, "reference_ids": in.AssetIDs, "brief": in.Brief, "prompt": prompt, "note": in.Note, "inferred": true}
	res, err := tx.ExecContext(ctx, `INSERT INTO assets(product_id,file,orig_name,width,height,code,view_code,ai_generated,source,parent_id,created_by,created_at,updated_at,ai_note,op) VALUES(?,?,?,?,?,?,?,1,'ai_generated',?,?,?,?,?,?)`, j.TargetID, file, view+".png", cfg.Width, cfg.Height, aiCode, aiCode, in.AssetIDs[0], j.UserID, now(), now(), "AI 补图 · 未拍到的结构为推测，请对照实物核对", js(op))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err = auditViewTx(ctx, tx, j, "assets.views.generate", id, Object{"references": in.AssetIDs, "code": aiCode, "job_id": j.ID}); err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	committed = true
	return id, nil
}
