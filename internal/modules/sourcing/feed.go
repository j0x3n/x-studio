package sourcing

import (
	"database/sql"
	"net/http"
	"strings"

	"xstudio/internal/core"
)

var validFeedStatuses = map[string]bool{
	"pending": true,
	"fetched": true,
	"failed":  true,
	"ignored": true,
}

func scanFeedLink(sc scanner) (FeedLink, error) {
	var f FeedLink
	var candID, createdBy sql.NullInt64
	if err := sc.Scan(
		&f.ID, &f.URL, &f.URLNorm, &f.Channel, &f.Note, &f.Status,
		&candID, &f.Error, &createdBy, &f.AuthorName, &f.CreatedAt, &f.FetchedAt,
	); err != nil {
		return f, err
	}
	if candID.Valid {
		v := candID.Int64
		f.CandidateID = &v
	}
	if createdBy.Valid {
		v := createdBy.Int64
		f.CreatedBy = &v
	}
	return f, nil
}

func (m *Module) listFeed(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	where := ""
	var args []any
	if status != "" && status != "all" {
		if !validFeedStatuses[status] {
			core.Fail(w, 400, "status 无效")
			return
		}
		where = " WHERE f.status=?"
		args = append(args, status)
	}
	rows, err := m.DB.Query(`
SELECT f.id, f.url, f.url_norm, f.channel, f.note, f.status, f.candidate_id, f.error, f.created_by, COALESCE(u.display_name, u.username, ''), f.created_at, f.fetched_at
FROM sourcing_feed_links f
LEFT JOIN users u ON u.id = f.created_by`+where+`
ORDER BY f.id DESC LIMIT 300`, args...)
	if err != nil {
		replyError(w, err)
		return
	}
	defer rows.Close()
	items := []FeedLink{}
	for rows.Next() {
		fl, err := scanFeedLink(rows)
		if err != nil {
			replyError(w, err)
			return
		}
		items = append(items, fl)
	}
	if err := rows.Err(); err != nil {
		replyError(w, err)
		return
	}
	counts := map[string]int{"pending": 0, "fetched": 0, "failed": 0, "ignored": 0}
	if cRows, err := m.DB.Query(`SELECT status, COUNT(*) FROM sourcing_feed_links GROUP BY status`); err == nil {
		for cRows.Next() {
			var st string
			var cnt int
			if cRows.Scan(&st, &cnt) == nil {
				counts[st] = cnt
			}
		}
		_ = cRows.Close()
	}
	core.WriteJSON(w, 200, core.Object{"items": items, "total": len(items), "counts": counts})
}

type feedInsertOutcome struct {
	URL         string    `json:"url"`
	URLNorm     string    `json:"url_norm,omitempty"`
	Duplicate   bool      `json:"duplicate"`
	Reason      string    `json:"reason,omitempty"`
	CandidateID int64     `json:"candidate_id,omitempty"`
	ItemID      int64     `json:"item_id,omitempty"`
	Slot        string    `json:"slot,omitempty"`
	Item        *FeedLink `json:"item,omitempty"`
	Error       string    `json:"error,omitempty"`
}

func (m *Module) checkAndInsertFeedOne(rawURL, note string, uid int64, now string, itemURLToSlot map[string]string) (feedInsertOutcome, error) {
	u := strings.TrimSpace(rawURL)
	out := feedInsertOutcome{URL: u}
	if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
		out.Error = "仅支持 http:// 或 https:// 链接"
		return out, nil
	}
	urlNorm, noteID := NormalizeSourceURL(u)
	if urlNorm == "" {
		out.Error = "无法解析链接地址"
		return out, nil
	}
	out.URLNorm = urlNorm

	// 1. 投喂队列去重
	var existingFeedID int64
	if err := m.DB.QueryRow(`SELECT id FROM sourcing_feed_links WHERE url_norm=?`, urlNorm).Scan(&existingFeedID); err == nil {
		out.Duplicate = true
		out.Reason = "已在投喂队列"
		return out, nil
	}
	// 2. 待审池去重
	var candID int64
	var candState string
	err := m.DB.QueryRow(`SELECT id, state FROM sourcing_candidates WHERE url_norm=?`, urlNorm).Scan(&candID, &candState)
	if err != nil && noteID != "" {
		err = m.DB.QueryRow(`SELECT id, state FROM sourcing_candidates WHERE note_id=?`, noteID).Scan(&candID, &candState)
	}
	if err == nil {
		out.Duplicate = true
		out.CandidateID = candID
		out.Reason = "已收录在待审池"
		return out, nil
	}
	// 3. 在选/淘汰库去重
	if noteID != "" {
		var itemID int64
		var slot string
		if err := m.DB.QueryRow(`SELECT id, slot FROM sourcing_items WHERE LOWER(source_id)=LOWER(?)`, noteID).Scan(&itemID, &slot); err == nil {
			out.Duplicate = true
			out.ItemID = itemID
			out.Slot = slot
			out.Reason = "已在选品库 " + slot
			return out, nil
		}
	}
	if slot, ok := itemURLToSlot[urlNorm]; ok {
		var itemID int64
		_ = m.DB.QueryRow(`SELECT id FROM sourcing_items WHERE slot=?`, slot).Scan(&itemID)
		out.Duplicate = true
		out.ItemID = itemID
		out.Slot = slot
		out.Reason = "已在选品库 " + slot
		return out, nil
	}

	channel := DetectChannel(u)
	res, err := m.DB.Exec(`
INSERT INTO sourcing_feed_links(url, url_norm, channel, note, status, error, created_by, created_at, fetched_at)
VALUES(?,?,?,?, 'pending', '', ?, ?, '')`,
		u, urlNorm, channel, strings.TrimSpace(note), uid, now)
	if err != nil {
		if isUniqueConstraintErr(err) {
			out.Duplicate = true
			out.Reason = "已在投喂队列"
			return out, nil
		}
		return out, err
	}
	id, _ := res.LastInsertId()
	fl, err := scanFeedLink(m.DB.QueryRow(`
SELECT f.id, f.url, f.url_norm, f.channel, f.note, f.status, f.candidate_id, f.error, f.created_by, COALESCE(u.display_name, u.username, ''), f.created_at, f.fetched_at
FROM sourcing_feed_links f LEFT JOIN users u ON u.id=f.created_by WHERE f.id=?`, id))
	if err != nil {
		return out, err
	}
	out.Item = &fl
	return out, nil
}

func (m *Module) loadItemURLToSlotMap() map[string]string {
	out := map[string]string{}
	rows, err := m.DB.Query(`SELECT i.slot, l.url FROM sourcing_item_links l JOIN sourcing_items i ON i.id = l.item_id`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var slot, rawURL string
		if rows.Scan(&slot, &rawURL) == nil {
			if norm, _ := NormalizeSourceURL(rawURL); norm != "" {
				if _, exists := out[norm]; !exists {
					out[norm] = slot
				}
			}
		}
	}
	return out
}

func (m *Module) createFeed(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL  string   `json:"url"`
		URLs []string `json:"urls"`
		Note string   `json:"note"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	uid := core.CurrentUser(r).ID
	now := core.Now()
	itemURLMap := m.loadItemURLToSlotMap()

	if len(in.URLs) > 0 {
		if len(in.URLs) > 100 {
			core.Fail(w, 400, "单次最多投喂 100 条链接")
			return
		}
		results := make([]feedInsertOutcome, 0, len(in.URLs))
		created := 0
		dupes := 0
		for _, raw := range in.URLs {
			res, err := m.checkAndInsertFeedOne(raw, in.Note, uid, now, itemURLMap)
			if err != nil {
				replyError(w, err)
				return
			}
			if res.Item != nil {
				created++
				m.Audit(r, "sourcing.feed.create", "sourcing_feed_link", res.Item.ID, core.Object{"channel": res.Item.Channel, "url_norm": res.Item.URLNorm})
			} else if res.Duplicate {
				dupes++
			}
			results = append(results, res)
		}
		core.WriteJSON(w, 200, core.Object{
			"results":    results,
			"created":    created,
			"duplicates": dupes,
		})
		return
	}

	res, err := m.checkAndInsertFeedOne(in.URL, in.Note, uid, now, itemURLMap)
	if err != nil {
		replyError(w, err)
		return
	}
	if res.Error != "" {
		core.Fail(w, 400, res.Error)
		return
	}
	if res.Duplicate {
		core.WriteJSON(w, 200, res)
		return
	}
	if res.Item != nil {
		m.Audit(r, "sourcing.feed.create", "sourcing_feed_link", res.Item.ID, core.Object{"channel": res.Item.Channel, "url_norm": res.Item.URLNorm})
	}
	core.WriteJSON(w, 201, res)
}

func (m *Module) deleteFeed(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM sourcing_feed_links WHERE id=?`, id)
	if err != nil {
		replyError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		core.Fail(w, 404, "记录不存在")
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.feed.delete", "sourcing_feed_link", id, nil); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"ok": true})
}
