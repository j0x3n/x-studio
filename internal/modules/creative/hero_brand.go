package creative

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"xstudio/internal/core"
)

const heroBrandImageLimit = 2 << 20

type HeroBrand struct {
	ID         int64  `json:"id"`
	ShopID     int64  `json:"shop_id"`
	Version    int64  `json:"version"`
	Name       string `json:"name"`
	FullSHA256 string `json:"full_sha256"`
	FullURL    string `json:"full_url"`
	UpdatedAt  string `json:"updated_at"`
}

func (brand *HeroBrand) setURL() {
	brand.FullURL = fmt.Sprintf("/api/creative/shops/%d/hero-brand/%d/full", brand.ShopID, brand.Version)
}

func (a *Module) activeHeroBrand(ctx context.Context, shopID int64) (*HeroBrand, error) {
	var brand HeroBrand
	err := a.DB.QueryRowContext(ctx, `SELECT id,shop_id,version,name,full_sha256,updated_at
FROM creative_hero_brands WHERE shop_id=? ORDER BY version DESC LIMIT 1`, shopID).
		Scan(&brand.ID, &brand.ShopID, &brand.Version, &brand.Name, &brand.FullSHA256, &brand.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	brand.setURL()
	return &brand, nil
}

func heroBrandSHA(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func readHeroBrandUpload(r *http.Request) ([]byte, error) {
	f, _, err := r.FormFile("full")
	if err != nil {
		return nil, problem(400, "请上传店标原图 PNG")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, heroBrandImageLimit+1))
	if err != nil {
		return nil, problem(400, "店标读取失败，请重新上传")
	}
	if len(data) == 0 || len(data) > heroBrandImageLimit {
		return nil, problem(400, "每张店标须为不超过 2 MB 的 PNG")
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 256 || config.Height < 256 || config.Width > 2048 || config.Height > 2048 {
		return nil, problem(400, "店标须为 256–2048 像素的 PNG")
	}
	if _, err = png.Decode(bytes.NewReader(data)); err != nil {
		return nil, problem(400, "店标 PNG 无法读取，请重新上传")
	}
	return data, nil
}

func (a *Module) heroBrandReadScope(w http.ResponseWriter, r *http.Request) bool {
	user := core.CurrentUser(r)
	if !user.Has(core.CreativeRun) && !user.Has(core.CreativeTemplate) && !user.Has(core.CreativeReview) {
		core.Fail(w, 403, "没有查看店标的权限")
		return false
	}
	return a.shopScope(w, r)
}

func (a *Module) heroBrandGet(w http.ResponseWriter, r *http.Request) {
	if !a.heroBrandReadScope(w, r) {
		return
	}
	brand, err := a.activeHeroBrand(r.Context(), core.ID(r, "id"))
	if err != nil {
		fail(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"brand": brand})
}

func (a *Module) heroBrandUpload(w http.ResponseWriter, r *http.Request) {
	if !a.shopScope(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, heroBrandImageLimit+(64<<10))
	if err := r.ParseMultipartForm(heroBrandImageLimit); err != nil {
		core.Fail(w, 400, "店标上传格式不正确或文件过大")
		return
	}
	defer r.MultipartForm.RemoveAll()
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		core.Fail(w, 400, "品牌名称须为 1–80 个字")
		return
	}
	full, err := readHeroBrandUpload(r)
	if err != nil {
		fail(w, err)
		return
	}
	shopID, uid := core.ID(r, "id"), core.CurrentUser(r).ID
	brand := HeroBrand{ShopID: shopID, Name: name, FullSHA256: heroBrandSHA(full), UpdatedAt: core.Now()}
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(version),0)+1 FROM creative_hero_brands WHERE shop_id=?", shopID).Scan(&brand.Version); err != nil {
		fail(w, err)
		return
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO creative_hero_brands(shop_id,version,name,full_png,full_sha256,updated_by,updated_at)
VALUES(?,?,?,?,?,?,?)`, shopID, brand.Version, name, full, brand.FullSHA256, uid, brand.UpdatedAt)
	if err == nil {
		brand.ID, err = result.LastInsertId()
	}
	if err != nil {
		fail(w, err)
		return
	}
	brand.setURL()
	if err = auditTx(ctx, tx, uid, "creative.hero_brand_upload", "shop", shopID, brand); err != nil {
		fail(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, err)
		return
	}
	core.WriteJSON(w, 201, core.Object{"brand": brand})
}

func (a *Module) heroBrandImage(w http.ResponseWriter, r *http.Request) {
	if !a.heroBrandReadScope(w, r) {
		return
	}
	var data []byte
	err := a.DB.QueryRowContext(r.Context(), "SELECT full_png FROM creative_hero_brands WHERE shop_id=? AND version=?", core.ID(r, "id"), core.ID(r, "version")).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		core.Fail(w, 404, "店标不存在")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

func (a *Module) frozenHeroBrand(ctx context.Context, brand *HeroBrand) (*image.NRGBA, error) {
	var fullPNG []byte
	err := a.DB.QueryRowContext(ctx, "SELECT full_png FROM creative_hero_brands WHERE id=? AND shop_id=? AND version=?", brand.ID, brand.ShopID, brand.Version).Scan(&fullPNG)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, problem(409, "冻结店标版本已不可用，请重新配置品牌")
	}
	if err != nil {
		return nil, err
	}
	if heroBrandSHA(fullPNG) != brand.FullSHA256 {
		return nil, problem(409, "冻结店标文件已变化，请重新配置品牌")
	}
	return decodePNG(fullPNG)
}
