package sourcing

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"xstudio/internal/core"
)

const maxUploadBytes int64 = 15 << 20

var validMediaKinds = map[string]bool{
	"prototype":   true,
	"rx_png":      true,
	"zh_png":      true,
	"stall_photo": true,
	"extra":       true,
}

// ShareNameForMedia 基于 SESSION_SECRET 与媒体 ID 生成商家端不透明文件名。
func ShareNameForMedia(secret string, mediaID int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "sourcing-share:%d", mediaID)
	return hex.EncodeToString(mac.Sum(nil))[:24] + ".webp"
}

func randomHex16() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (m *Module) mediaRoot() string {
	return filepath.Join(m.Cfg.DataDir, "sourcing")
}

func (m *Module) writeWebPFile(relPath string, webp []byte) error {
	dst := filepath.Join(m.mediaRoot(), filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return err
	}
	return os.WriteFile(dst, webp, 0600)
}

func (m *Module) removeMediaFileIfUnused(relPath string) {
	if !fs.ValidPath(relPath) || strings.ContainsAny(relPath, `\:`) {
		return
	}
	var cnt int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_item_media WHERE file=?`, relPath).Scan(&cnt); err != nil || cnt > 0 {
		return
	}
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidate_media WHERE file=?`, relPath).Scan(&cnt); err != nil || cnt > 0 {
		return
	}
	_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(relPath)))
}

func (m *Module) uploadMedia(w http.ResponseWriter, r *http.Request) {
	itemID := core.ID(r, "id")
	if itemID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		core.Fail(w, 413, "图片不能超过 15 MB 或表单格式不正确")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		core.Fail(w, 400, "未收到上传文件（字段名 file）")
		return
	}
	defer file.Close()
	if header.Size > maxUploadBytes {
		core.Fail(w, 413, "图片不能超过 15 MB")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		core.Fail(w, 400, "读取图片失败")
		return
	}
	if int64(len(raw)) > maxUploadBytes {
		core.Fail(w, 413, "图片不能超过 15 MB")
		return
	}
	webp, width, height, err := EncodeWebP2K(raw)
	if err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	dhash, ahash, _ := ComputePerceptualHashesFromBytes(webp)
	kind := strings.TrimSpace(r.FormValue("kind"))
	if kind == "" {
		kind = "stall_photo"
	}
	if !validMediaKinds[kind] {
		core.Fail(w, 400, "图片类型无效")
		return
	}
	label := strings.TrimSpace(r.FormValue("label"))
	if label == "" {
		base := strings.TrimSuffix(filepath.Base(header.Filename), filepath.Ext(header.Filename))
		if base == "" {
			base = "档口实拍"
		}
		label = base
	}
	name, err := randomHex16()
	if err != nil {
		replyError(w, err)
		return
	}
	relFile := fmt.Sprintf("items/%d/%s.webp", itemID, name)

	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_items WHERE id=?`, itemID).Scan(&exists); err != nil || exists == 0 {
		core.Fail(w, 404, "款式不存在")
		return
	}
	if err := m.writeWebPFile(relFile, webp); err != nil {
		replyError(w, err)
		return
	}
	keepFile := false
	defer func() {
		if !keepFile {
			_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(relFile)))
		}
	}()
	uid := core.CurrentUser(r).ID
	now := core.Now()
	tmpShare := "tmp-" + name
	sortOrder := 20
	if kind == "prototype" {
		sortOrder = 1
	} else if kind == "extra" {
		sortOrder = 10
	}
	res, err := tx.Exec(`
INSERT INTO sourcing_item_media(item_id, kind, label, file, share_name, dhash, ahash, width, height, sort_order, created_by, created_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		itemID, kind, label, relFile, tmpShare, dhash, ahash, width, height, sortOrder, uid, now)
	if err != nil {
		replyError(w, err)
		return
	}
	mediaID, _ := res.LastInsertId()
	shareName := ShareNameForMedia(m.Cfg.SessionSecret, mediaID)
	if _, err := tx.Exec(`UPDATE sourcing_item_media SET share_name=? WHERE id=?`, shareName, mediaID); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.media.upload", "sourcing_item", itemID, core.Object{"media_id": mediaID, "kind": kind, "width": width, "height": height, "bytes": len(webp)}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	keepFile = true
	core.WriteJSON(w, 201, ItemMedia{
		ID:        mediaID,
		ItemID:    itemID,
		Kind:      kind,
		Label:     label,
		File:      relFile,
		FilePath:  "/files/sourcing/" + relFile,
		ShareName: shareName,
		Width:     width,
		Height:    height,
		SortOrder: sortOrder,
		CreatedBy: &uid,
		CreatedAt: now,
	})
}

func (m *Module) patchMedia(w http.ResponseWriter, r *http.Request) {
	mediaID := core.ID(r, "id")
	if mediaID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var body struct {
		Label     *string `json:"label"`
		SortOrder *int    `json:"sort_order"`
	}
	if !core.Decode(w, r, &body) {
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	var md ItemMedia
	var leg, cb sql.NullInt64
	err = tx.QueryRow(`SELECT id, item_id, legacy_id, kind, label, file, share_name, width, height, sort_order, created_by, created_at FROM sourcing_item_media WHERE id=?`, mediaID).
		Scan(&md.ID, &md.ItemID, &leg, &md.Kind, &md.Label, &md.File, &md.ShareName, &md.Width, &md.Height, &md.SortOrder, &cb, &md.CreatedAt)
	if err != nil {
		replyError(w, err)
		return
	}
	if body.Label != nil {
		md.Label = strings.TrimSpace(*body.Label)
	}
	if body.SortOrder != nil {
		md.SortOrder = *body.SortOrder
	}
	if _, err := tx.Exec(`UPDATE sourcing_item_media SET label=?, sort_order=? WHERE id=?`, md.Label, md.SortOrder, mediaID); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.media.update", "sourcing_item", md.ItemID, core.Object{"media_id": mediaID, "label": md.Label, "sort_order": md.SortOrder}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	if leg.Valid {
		v := leg.Int64
		md.LegacyID = &v
	}
	if cb.Valid {
		v := cb.Int64
		md.CreatedBy = &v
	}
	md.FilePath = "/files/sourcing/" + md.File
	core.WriteJSON(w, 200, md)
}

func (m *Module) deleteMedia(w http.ResponseWriter, r *http.Request) {
	mediaID := core.ID(r, "id")
	if mediaID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	var itemID int64
	var relFile string
	if err := tx.QueryRow(`SELECT item_id, file FROM sourcing_item_media WHERE id=?`, mediaID).Scan(&itemID, &relFile); err != nil {
		replyError(w, err)
		return
	}
	if _, err := tx.Exec(`DELETE FROM sourcing_item_media WHERE id=?`, mediaID); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.media.delete", "sourcing_item", itemID, core.Object{"media_id": mediaID}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	m.removeMediaFileIfUnused(relFile)
	core.WriteJSON(w, 200, core.Object{"ok": true})
}

func (m *Module) serveFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) {
		core.Fail(w, 400, "文件路径不合法")
		return
	}
	var exists int
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_item_media WHERE file=?`, name).Scan(&exists)
	if exists == 0 {
		_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidate_media WHERE file=?`, name).Scan(&exists)
	}
	if exists == 0 {
		core.Fail(w, 404, "文件不存在")
		return
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".webp":
		w.Header().Set("Content-Type", "image/webp")
	case ".jpg", ".jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	}
	core.ServeRoot(w, r, m.mediaRoot(), name)
}
