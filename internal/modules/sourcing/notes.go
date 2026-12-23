package sourcing

import (
	"database/sql"
	"net/http"
	"strings"

	"xstudio/internal/core"
)

func (m *Module) listNotes(w http.ResponseWriter, r *http.Request) {
	itemID := core.ID(r, "id")
	if itemID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	rows, err := m.DB.Query(`SELECT id, item_id, legacy_id, user_id, author, content, created_at FROM sourcing_item_notes WHERE item_id=? ORDER BY id DESC`, itemID)
	if err != nil {
		replyError(w, err)
		return
	}
	defer rows.Close()
	out := []NoteLog{}
	for rows.Next() {
		var nl NoteLog
		var leg, uid sql.NullInt64
		if err := rows.Scan(&nl.ID, &nl.ItemID, &leg, &uid, &nl.Author, &nl.Content, &nl.CreatedAt); err != nil {
			replyError(w, err)
			return
		}
		if leg.Valid {
			v := leg.Int64
			nl.LegacyID = &v
		}
		if uid.Valid {
			v := uid.Int64
			nl.UserID = &v
		}
		out = append(out, nl)
	}
	if err := rows.Err(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, out)
}

func (m *Module) addNote(w http.ResponseWriter, r *http.Request) {
	itemID := core.ID(r, "id")
	if itemID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var body struct {
		Author  string `json:"author"`
		Content string `json:"content"`
	}
	if !core.Decode(w, r, &body) {
		return
	}
	content := strings.TrimSpace(body.Content)
	if content == "" {
		core.Fail(w, 400, "备注内容不能为空")
		return
	}
	u := core.CurrentUser(r)
	author := strings.TrimSpace(body.Author)
	if author == "" {
		author = strings.TrimSpace(u.DisplayName)
	}
	if author == "" {
		author = u.Username
	}
	if author == "" {
		author = "我"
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
	uid := u.ID
	res, err := tx.Exec(`INSERT INTO sourcing_item_notes(item_id,user_id,author,content,created_at) VALUES(?,?,?,?,?)`, itemID, uid, author, content, now)
	if err != nil {
		replyError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	if err := core.AuditTx(tx, r, "sourcing.note.create", "sourcing_item", itemID, core.Object{"note_id": id}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 201, NoteLog{ID: id, ItemID: itemID, UserID: &uid, Author: author, Content: content, CreatedAt: now})
}

func (m *Module) deleteNote(w http.ResponseWriter, r *http.Request) {
	noteID := core.ID(r, "id")
	if noteID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	u := core.CurrentUser(r)
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	var itemID int64
	var owner sql.NullInt64
	if err := tx.QueryRow(`SELECT item_id, user_id FROM sourcing_item_notes WHERE id=?`, noteID).Scan(&itemID, &owner); err != nil {
		replyError(w, err)
		return
	}
	isOwner := owner.Valid && owner.Int64 == u.ID
	if !isOwner && !u.Has(core.SourcingAdmin) {
		core.Fail(w, 403, "只能删除自己写的备注")
		return
	}
	if _, err := tx.Exec(`DELETE FROM sourcing_item_notes WHERE id=?`, noteID); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.note.delete", "sourcing_item", itemID, core.Object{"note_id": noteID}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"ok": true})
}

func (m *Module) listQuotes(w http.ResponseWriter, r *http.Request) {
	itemID := core.ID(r, "id")
	if itemID == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	rows, err := m.DB.Query(`SELECT id, item_id, slot, quote_low, quote_high, note, ip, user_agent, created_at FROM sourcing_quote_log WHERE item_id=? ORDER BY id DESC`, itemID)
	if err != nil {
		replyError(w, err)
		return
	}
	defer rows.Close()
	out := []QuoteLog{}
	for rows.Next() {
		var q QuoteLog
		var lo, hi sql.NullFloat64
		if err := rows.Scan(&q.ID, &q.ItemID, &q.Slot, &lo, &hi, &q.Note, &q.IP, &q.UserAgent, &q.CreatedAt); err != nil {
			replyError(w, err)
			return
		}
		if lo.Valid {
			v := lo.Float64
			q.QuoteLow = &v
		}
		if hi.Valid {
			v := hi.Float64
			q.QuoteHigh = &v
		}
		out = append(out, q)
	}
	if err := rows.Err(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, out)
}
