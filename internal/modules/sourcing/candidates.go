package sourcing

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"xstudio/internal/core"
)

var validCandidateStates = map[string]bool{
	"inbox":       true,
	"queued":      true,
	"inspiration": true,
	"dismissed":   true,
	"promoted":    true,
}

var validTriageStates = map[string]bool{
	"inbox":       true,
	"queued":      true,
	"inspiration": true,
	"dismissed":   true,
}

var validCandidateMediaKinds = map[string]bool{
	"source": true,
	"zh_png": true,
	"rx_png": true,
}

func scanCandidate(sc scanner) (Candidate, error) {
	var c Candidate
	var priceHint sql.NullFloat64
	var promotedID, triagedBy sql.NullInt64
	var fitJSON, xhsJSON, dedupJSON, paoJSON string
	err := sc.Scan(
		&c.ID, &c.BatchDate, &c.State, &c.Channel, &c.Platform, &c.SourceURL, &c.URLNorm, &c.NoteID,
		&c.Title, &c.Category, &priceHint, &c.CJKStyleTag, &c.CJKFitScore, &fitJSON,
		&c.CraftGrade, &c.AdaptNote, &c.TrendStage, &c.RecheckDueOn,
		&xhsJSON, &dedupJSON, &c.PailitaoStatus, &paoJSON,
		&promotedID, &c.PromotedSlot, &triagedBy, &c.TriagedAt, &c.PrevState, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return c, err
	}
	if priceHint.Valid {
		v := priceHint.Float64
		c.PriceHint = &v
	}
	if promotedID.Valid {
		v := promotedID.Int64
		c.PromotedItemID = &v
	}
	if triagedBy.Valid {
		v := triagedBy.Int64
		c.TriagedBy = &v
	}
	if fitJSON != "" {
		var m map[string]any
		if json.Unmarshal([]byte(fitJSON), &m) == nil {
			c.CJKFitDetail = m
		}
	}
	if xhsJSON != "" {
		var xm XHSMetrics
		if json.Unmarshal([]byte(xhsJSON), &xm) == nil {
			c.XHSMetrics = &xm
		}
	}
	if dedupJSON != "" {
		var dm map[string]any
		if json.Unmarshal([]byte(dedupJSON), &dm) == nil {
			c.DedupInfo = dm
		}
	}
	if paoJSON != "" {
		var pm map[string]any
		if json.Unmarshal([]byte(paoJSON), &pm) == nil {
			c.PailitaoResult = pm
			c.Competitors = extractCompetitorsFromPailitao(pm)
		}
	}
	c.Media = []CandidateMedia{}
	return c, nil
}

func extractCompetitorsFromPailitao(pm map[string]any) []Competitor {
	if pm == nil {
		return nil
	}
	raw, ok := pm["competitors"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var out []Competitor
	if json.Unmarshal(b, &out) != nil {
		return nil
	}
	return out
}

const candidateSelectCols = `
SELECT
	c.id, c.batch_date, c.state, c.channel, c.platform, c.source_url, c.url_norm, c.note_id,
	c.title, c.category, c.price_hint, c.cjk_style_tag, c.cjk_fit_score, c.cjk_fit_json,
	c.craft_grade, c.adapt_note, c.trend_stage, c.recheck_due_on,
	c.xhs_metrics_json, c.dedup_json, c.pailitao_status, c.pailitao_json,
	c.promoted_item_id, COALESCE(i.slot, ''), c.triaged_by, c.triaged_at, c.prev_state, c.created_at, c.updated_at
FROM sourcing_candidates c
LEFT JOIN sourcing_items i ON i.id = c.promoted_item_id`

func loadCandidateMediaMap(q dbx, ids []int64) (map[int64][]CandidateMedia, error) {
	out := map[int64][]CandidateMedia{}
	if len(ids) == 0 {
		return out, nil
	}
	ph := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		ph[i] = "?"
		args[i] = id
	}
	rows, err := q.Query(`
SELECT id, candidate_id, kind, file, dhash, ahash, width, height, sort_order, created_at
FROM sourcing_candidate_media
WHERE candidate_id IN (`+strings.Join(ph, ",")+`)
ORDER BY sort_order ASC, id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cm CandidateMedia
		if err := rows.Scan(&cm.ID, &cm.CandidateID, &cm.Kind, &cm.File, &cm.DHash, &cm.AHash, &cm.Width, &cm.Height, &cm.SortOrder, &cm.CreatedAt); err != nil {
			return nil, err
		}
		cm.FilePath = "/files/sourcing/" + cm.File
		out[cm.CandidateID] = append(out[cm.CandidateID], cm)
	}
	return out, rows.Err()
}

func loadCandidateByID(q dbx, id int64) (Candidate, error) {
	row := q.QueryRow(candidateSelectCols+` WHERE c.id=?`, id)
	c, err := scanCandidate(row)
	if err != nil {
		return c, err
	}
	mm, err := loadCandidateMediaMap(q, []int64{id})
	if err != nil {
		return c, err
	}
	if imgs := mm[id]; len(imgs) > 0 {
		c.Media = imgs
	}
	return c, nil
}

func (m *Module) listCandidates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := strings.TrimSpace(q.Get("state"))
	if state == "" {
		state = "inbox"
	}
	var where []string
	var args []any
	if state != "all" {
		if !validCandidateStates[state] {
			core.Fail(w, 400, "state 无效")
			return
		}
		where = append(where, "c.state=?")
		args = append(args, state)
	}
	if cat := strings.TrimSpace(q.Get("category")); cat != "" {
		where = append(where, "c.category=?")
		args = append(args, cat)
	}
	if ch := strings.TrimSpace(q.Get("channel")); ch != "" {
		where = append(where, "c.channel=?")
		args = append(args, ch)
	}
	if batch := strings.TrimSpace(q.Get("batch")); batch != "" {
		where = append(where, "c.batch_date=?")
		args = append(args, batch)
	}
	if ts := strings.TrimSpace(q.Get("trend_stage")); ts != "" {
		where = append(where, "c.trend_stage=?")
		args = append(args, ts)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates c`+whereSQL, args...).Scan(&total); err != nil {
		replyError(w, err)
		return
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(q.Get("page_size"))
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}
	offset := (page - 1) * pageSize
	queryArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := m.DB.Query(candidateSelectCols+whereSQL+` ORDER BY c.batch_date DESC, c.cjk_fit_score DESC, c.id DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		replyError(w, err)
		return
	}
	items := []Candidate{}
	ids := []int64{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			_ = rows.Close()
			replyError(w, err)
			return
		}
		items = append(items, c)
		ids = append(ids, c.ID)
	}
	if err := rows.Close(); err != nil {
		replyError(w, err)
		return
	}
	if err := rows.Err(); err != nil {
		replyError(w, err)
		return
	}
	mm, err := loadCandidateMediaMap(m.DB, ids)
	if err != nil {
		replyError(w, err)
		return
	}
	for i := range items {
		if imgs := mm[items[i].ID]; len(imgs) > 0 {
			items[i].Media = imgs
		}
	}

	stateCounts := map[string]int{
		"inbox": 0, "queued": 0, "inspiration": 0, "dismissed": 0, "promoted": 0,
	}
	if scRows, err := m.DB.Query(`SELECT state, COUNT(*) FROM sourcing_candidates GROUP BY state`); err == nil {
		for scRows.Next() {
			var st string
			var cnt int
			if scRows.Scan(&st, &cnt) == nil {
				stateCounts[st] = cnt
			}
		}
		_ = scRows.Close()
	}

	batches := []string{}
	if bRows, err := m.DB.Query(`SELECT DISTINCT batch_date FROM sourcing_candidates WHERE batch_date<>'' ORDER BY batch_date DESC LIMIT 60`); err == nil {
		for bRows.Next() {
			var bd string
			if bRows.Scan(&bd) == nil && bd != "" {
				batches = append(batches, bd)
			}
		}
		_ = bRows.Close()
	}

	core.WriteJSON(w, 200, core.Object{
		"items":        items,
		"total":        total,
		"page":         page,
		"page_size":    pageSize,
		"state_counts": stateCounts,
		"batches":      batches,
	})
}

func (m *Module) getCandidate(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	c, err := loadCandidateByID(m.DB, id)
	if err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, c)
}

func applyTriageTx(tx dbx, id int64, requested string, undo bool, uid int64, now string) (string, string, error) {
	var oldState, prevState, paoStatus string
	if err := tx.QueryRow(`SELECT state, prev_state, pailitao_status FROM sourcing_candidates WHERE id=?`, id).Scan(&oldState, &prevState, &paoStatus); err != nil {
		return "", "", err
	}
	if oldState == "promoted" {
		return "", "", bad(400, "已转正的候选不能再变更审图状态")
	}
	target := strings.TrimSpace(requested)
	if undo || target == "undo" {
		if validTriageStates[prevState] {
			target = prevState
		} else {
			target = "inbox"
		}
	}
	if !validTriageStates[target] {
		return "", "", bad(400, "state 仅支持 inbox / queued / inspiration / dismissed / undo")
	}
	nextPao := paoStatus
	if target == "queued" {
		if nextPao == "none" || nextPao == "failed" || nextPao == "" {
			nextPao = "queued"
		}
	} else if nextPao == "queued" {
		nextPao = "none"
	}
	if _, err := tx.Exec(`
UPDATE sourcing_candidates
SET prev_state=?, state=?, pailitao_status=?, triaged_by=?, triaged_at=?, updated_at=?
WHERE id=?`,
		oldState, target, nextPao, uid, now, now, id); err != nil {
		return "", "", err
	}
	return oldState, target, nil
}

func (m *Module) triageCandidate(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var in struct {
		State string `json:"state"`
		Undo  bool   `json:"undo"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	uid := core.CurrentUser(r).ID
	oldState, newState, err := applyTriageTx(tx, id, in.State, in.Undo, uid, core.Now())
	if err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.candidate.triage", "sourcing_candidate", id, core.Object{"from": oldState, "to": newState}); err != nil {
		replyError(w, err)
		return
	}
	updated, err := loadCandidateByID(tx, id)
	if err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"candidate": updated, "summary": m.currentSummary()})
}

func (m *Module) batchTriageCandidates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs   []int64 `json:"ids"`
		State string  `json:"state"`
		Undo  bool    `json:"undo"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 {
		core.Fail(w, 400, "请选择至少一条候选款")
		return
	}
	if len(in.IDs) > 200 {
		core.Fail(w, 400, "单次批量操作最多 200 条")
		return
	}
	if !in.Undo && in.State != "undo" && !validTriageStates[in.State] {
		core.Fail(w, 400, "state 仅支持 inbox / queued / inspiration / dismissed / undo")
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	uid := core.CurrentUser(r).ID
	now := core.Now()
	updatedCount := 0
	skipped := 0
	seen := map[int64]bool{}
	for _, id := range in.IDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if _, _, err := applyTriageTx(tx, id, in.State, in.Undo, uid, now); err != nil {
			skipped++
			continue
		}
		updatedCount++
	}
	if err := core.AuditTx(tx, r, "sourcing.candidate.batch_triage", "sourcing_candidate", 0, core.Object{"to": in.State, "updated": updatedCount, "skipped": skipped}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"updated": updatedCount, "skipped": skipped, "summary": m.currentSummary()})
}

func (m *Module) promotePreview(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var candCat string
	if err := m.DB.QueryRow(`SELECT category FROM sourcing_candidates WHERE id=?`, id).Scan(&candCat); err != nil {
		replyError(w, err)
		return
	}
	pool := strings.TrimSpace(r.URL.Query().Get("pool"))
	if pool == "" {
		pool = "main"
	}
	if pool != "main" && pool != "backup" {
		core.Fail(w, 400, "pool 仅支持 main / backup")
		return
	}
	cat := strings.TrimSpace(r.URL.Query().Get("category"))
	if cat == "" {
		cat = strings.TrimSpace(candCat)
	}
	if cat == "" {
		cat = "项链"
	}
	slot, err := nextSlotTx(m.DB, pool, cat)
	if err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{
		"next_slot": slot,
		"pool":      pool,
		"category":  cat,
	})
}

func strFromMap(m map[string]any, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func floatFromMap(m map[string]any, keys ...string) float64 {
	if m == nil {
		return 0
	}
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if f, ok := asFloat(v); ok {
				return f
			}
		}
	}
	return 0
}

func (m *Module) promoteCandidate(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var in struct {
		Pool     string `json:"pool"`
		Category string `json:"category"`
		CNName   string `json:"cn_name"`
		Priority string `json:"priority"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	pool := strings.TrimSpace(in.Pool)
	if pool == "" {
		pool = "main"
	}
	if pool != "main" && pool != "backup" {
		core.Fail(w, 400, "pool 仅支持 main / backup")
		return
	}

	var createdItem Item
	var updatedCand Candidate
	var assignedSlot string
	uid := core.CurrentUser(r).ID

	for attempt := 0; attempt < 2; attempt++ {
		tx, err := m.DB.Begin()
		if err != nil {
			replyError(w, err)
			return
		}
		cand, err := loadCandidateByID(tx, id)
		if err != nil {
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		if cand.State == "promoted" || cand.PromotedItemID != nil {
			_ = tx.Rollback()
			existingID := int64(0)
			if cand.PromotedItemID != nil {
				existingID = *cand.PromotedItemID
			}
			core.WriteJSON(w, 409, core.Object{
				"error":            "该候选款已转正",
				"promoted_item_id": existingID,
				"promoted_slot":    cand.PromotedSlot,
			})
			return
		}

		cat := strings.TrimSpace(in.Category)
		if cat == "" {
			cat = strings.TrimSpace(cand.Category)
		}
		if cat == "" {
			cat = "项链"
		}
		cnName := strings.TrimSpace(in.CNName)
		if cnName == "" {
			cnName = strings.TrimSpace(cand.Title)
		}
		if cnName == "" {
			cnName = fmt.Sprintf("候选款 #%d", cand.ID)
		}
		priority := strings.TrimSpace(in.Priority)
		if priority == "" {
			if pool == "backup" {
				priority = "P1 替补"
			} else {
				priority = "P1 待验证"
			}
		}

		slot, err := nextSlotTx(tx, pool, cat)
		if err != nil {
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		now := core.Now()
		zhujiSpecs := strFromMap(cand.PailitaoResult, "zhuji_specs", "specs")
		supplierSpecs := strFromMap(cand.PailitaoResult, "supplier_specs")
		if supplierSpecs == "" && zhujiSpecs != "" {
			supplierSpecs = sanitizeSupplierSpecs(zhujiSpecs)
		}
		cid := cand.ID
		item := Item{
			Pool:            pool,
			Category:        cat,
			SortOrd:         100,
			CNName:          cnName,
			OrigTitle:       cand.Title,
			Platform:        cand.Platform,
			SourceID:        cand.NoteID,
			Priority:        priority,
			Status:          "pending",
			Qty:             1,
			FixedCost:       9,
			ZhujiSpecs:      zhujiSpecs,
			SupplierSpecs:   supplierSpecs,
			MatchLevel:      strFromMap(cand.PailitaoResult, "match_level"),
			OpportunityCode: strFromMap(cand.PailitaoResult, "opportunity_code"),
			RexiaoMinPrice:  floatFromMap(cand.PailitaoResult, "rexiao_min_price"),
			RexiaoMaxSales:  strFromMap(cand.PailitaoResult, "rexiao_max_sales"),
			EvidenceSummary: strFromMap(cand.PailitaoResult, "evidence_summary", "summary"),
			Competitors:     cand.Competitors,
			XHSMetrics:      cand.XHSMetrics,
			CandidateID:     &cid,
			BatchDate:       cand.BatchDate,
			CJKStyleTag:     cand.CJKStyleTag,
			CJKFitScore:     cand.CJKFitScore,
			CJKFitDetail:    cand.CJKFitDetail,
			CraftGrade:      cand.CraftGrade,
			AdaptNote:       cand.AdaptNote,
			TrendStage:      cand.TrendStage,
			RecheckDueOn:    cand.RecheckDueOn,
			CreatedBy:       &uid,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if item.Competitors == nil {
			item.Competitors = []Competitor{}
		}
		if item.BatchDate == "" {
			item.BatchDate = now[:10]
		}
		itemID, err := insertItemTx(tx, slot, item)
		if err != nil {
			_ = tx.Rollback()
			if attempt == 0 && isUniqueConstraintErr(err) {
				continue
			}
			replyError(w, err)
			return
		}
		if u := strings.TrimSpace(cand.SourceURL); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			if _, err := tx.Exec(`INSERT INTO sourcing_item_links(item_id, label, url, kind, created_at) VALUES(?,?,?,?,?)`,
				itemID, "来源原帖", u, "source", now); err != nil {
				_ = tx.Rollback()
				replyError(w, err)
				return
			}
		}

		// 复制候选图片到在选款式目录：source -> prototype, rx_png -> rx_png, zh_png -> zh_png。
		var copiedFiles []string
		cleanupCopied := func() {
			for _, rel := range copiedFiles {
				_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(rel)))
			}
		}
		for idx, cm := range cand.Media {
			itemKind := "prototype"
			label := "原图"
			sortOrd := cm.SortOrder
			switch cm.Kind {
			case "rx_png":
				itemKind = "rx_png"
				label = "拍立淘-热销"
				if sortOrd == 0 {
					sortOrd = 30 + idx
				}
			case "zh_png":
				itemKind = "zh_png"
				label = "拍立淘-综合"
				if sortOrd == 0 {
					sortOrd = 20 + idx
				}
			default:
				itemKind = "prototype"
				label = "主图"
				if sortOrd == 0 {
					sortOrd = idx + 1
				}
			}
			srcPath := filepath.Join(m.mediaRoot(), filepath.FromSlash(cm.File))
			data, err := os.ReadFile(srcPath)
			if err != nil {
				cleanupCopied()
				_ = tx.Rollback()
				replyError(w, fmt.Errorf("复制候选图失败：%w", err))
				return
			}
			hexName, err := randomHex16()
			if err != nil {
				cleanupCopied()
				_ = tx.Rollback()
				replyError(w, err)
				return
			}
			relFile := fmt.Sprintf("items/%d/%s.webp", itemID, hexName)
			if err := m.writeWebPFile(relFile, data); err != nil {
				cleanupCopied()
				_ = tx.Rollback()
				replyError(w, err)
				return
			}
			copiedFiles = append(copiedFiles, relFile)
			tmpShare := "tmp-" + hexName
			res, err := tx.Exec(`
INSERT INTO sourcing_item_media(item_id, kind, label, file, share_name, dhash, ahash, width, height, sort_order, created_by, created_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
				itemID, itemKind, label, relFile, tmpShare, cm.DHash, cm.AHash, cm.Width, cm.Height, sortOrd, uid, now)
			if err != nil {
				cleanupCopied()
				_ = tx.Rollback()
				replyError(w, err)
				return
			}
			mediaID, _ := res.LastInsertId()
			shareName := ShareNameForMedia(m.Cfg.SessionSecret, mediaID)
			if _, err := tx.Exec(`UPDATE sourcing_item_media SET share_name=? WHERE id=?`, shareName, mediaID); err != nil {
				cleanupCopied()
				_ = tx.Rollback()
				replyError(w, err)
				return
			}
		}

		if _, err := tx.Exec(`UPDATE sourcing_candidates SET prev_state=state, state='promoted', promoted_item_id=?, triaged_by=?, triaged_at=?, updated_at=? WHERE id=?`,
			itemID, uid, now, now, cand.ID); err != nil {
			cleanupCopied()
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		if err := core.AuditTx(tx, r, "sourcing.candidate.promote", "sourcing_item", itemID, core.Object{"candidate_id": cand.ID, "slot": slot, "pool": pool}); err != nil {
			cleanupCopied()
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		createdItem, err = loadItemByID(tx, itemID)
		if err != nil {
			cleanupCopied()
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		updatedCand, err = loadCandidateByID(tx, cand.ID)
		if err != nil {
			cleanupCopied()
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		if err := tx.Commit(); err != nil {
			cleanupCopied()
			replyError(w, err)
			return
		}
		assignedSlot = slot
		break
	}

	core.WriteJSON(w, 201, core.Object{
		"slot":      assignedSlot,
		"item":      createdItem,
		"candidate": updatedCand,
		"summary":   m.currentSummary(),
	})
}
