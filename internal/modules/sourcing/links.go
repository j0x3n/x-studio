package sourcing

import (
	"net/http"
	"strings"

	"xstudio/internal/core"
)

func (m *Module) addLink(w http.ResponseWriter, r *http.Request) {
	itemID := core.ID(r, "id")
	if itemID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var body struct {
		Label string `json:"label"`
		URL   string `json:"url"`
		Kind  string `json:"kind"`
	}
	if !core.Decode(w, r, &body) {
		return
	}
	u := strings.TrimSpace(body.URL)
	if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
		core.Fail(w, 400, "链接必须以 http:// 或 https:// 开头")
		return
	}
	lbl := strings.TrimSpace(body.Label)
	if lbl == "" {
		lbl = "相关链接"
	}
	kind := strings.TrimSpace(body.Kind)
	if kind == "" {
		kind = "custom"
	}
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
	now := core.Now()
	res, err := tx.Exec(`INSERT INTO sourcing_item_links(item_id,label,url,kind,created_at) VALUES(?,?,?,?,?)`, itemID, lbl, u, kind, now)
	if err != nil {
		replyError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := core.AuditTx(tx, r, "sourcing.link.create", "sourcing_item", itemID, core.Object{"link_id": id, "kind": kind}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 201, ItemLink{ID: id, ItemID: itemID, Label: lbl, URL: u, Kind: kind, CreatedAt: now})
}

func (m *Module) updateLink(w http.ResponseWriter, r *http.Request) {
	linkID := core.ID(r, "id")
	if linkID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var body struct {
		Label string `json:"label"`
		URL   string `json:"url"`
		Kind  string `json:"kind"`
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
	var cur ItemLink
	err = tx.QueryRow(`SELECT id, item_id, label, url, kind, created_at FROM sourcing_item_links WHERE id=?`, linkID).
		Scan(&cur.ID, &cur.ItemID, &cur.Label, &cur.URL, &cur.Kind, &cur.CreatedAt)
	if err != nil {
		replyError(w, err)
		return
	}
	if s := strings.TrimSpace(body.Label); s != "" {
		cur.Label = s
	}
	if s := strings.TrimSpace(body.URL); s != "" {
		if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
			core.Fail(w, 400, "链接必须以 http:// 或 https:// 开头")
			return
		}
		cur.URL = s
	}
	if s := strings.TrimSpace(body.Kind); s != "" {
		cur.Kind = s
	}
	if _, err := tx.Exec(`UPDATE sourcing_item_links SET label=?, url=?, kind=? WHERE id=?`, cur.Label, cur.URL, cur.Kind, linkID); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.link.update", "sourcing_item", cur.ItemID, core.Object{"link_id": linkID}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, cur)
}

func (m *Module) deleteLink(w http.ResponseWriter, r *http.Request) {
	linkID := core.ID(r, "id")
	if linkID == 0 {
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
	if err := tx.QueryRow(`SELECT item_id FROM sourcing_item_links WHERE id=?`, linkID).Scan(&itemID); err != nil {
		replyError(w, err)
		return
	}
	if _, err := tx.Exec(`DELETE FROM sourcing_item_links WHERE id=?`, linkID); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.link.delete", "sourcing_item", itemID, core.Object{"link_id": linkID}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"ok": true})
}
