package sourcing

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xstudio/internal/core"
)

const maxPailitaoUploadBytes int64 = 64 << 20

func signAgentMediaURL(secret string, mediaID int64, relFile string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "sourcing-agent-media:%d:%s:%d", mediaID, relFile, exp)
	sig := hex.EncodeToString(mac.Sum(nil))
	return fmt.Sprintf("/api/sourcing/agent/media?id=%d&exp=%d&sig=%s", mediaID, exp, sig)
}

func verifyAgentMediaSig(secret string, mediaID int64, relFile string, exp int64, sigHex string) bool {
	if mediaID <= 0 || exp <= time.Now().Unix() || sigHex == "" {
		return false
	}
	got, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(sigHex)))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "sourcing-agent-media:%d:%s:%d", mediaID, relFile, exp)
	return hmac.Equal(got, mac.Sum(nil))
}

type knownImageEntry struct {
	Bucket string `json:"bucket"`
	RefID  string `json:"ref_id"`
	Name   string `json:"name"`
	Cat    string `json:"category"`
	Reason string `json:"reason,omitempty"`
	DHash  string `json:"dhash"`
	AHash  string `json:"ahash"`
}

type knownURLEntry struct {
	URLNorm string `json:"url_norm"`
	NoteID  string `json:"note_id,omitempty"`
	Bucket  string `json:"bucket"`
	RefID   string `json:"ref_id"`
	Name    string `json:"name"`
	Cat     string `json:"category"`
	Reason  string `json:"reason,omitempty"`
}

func (m *Module) agentKnown(w http.ResponseWriter, r *http.Request) {
	urlSet := map[string]bool{}
	noteIDSet := map[string]bool{}
	urlEntriesMap := map[string]knownURLEntry{}
	addURLEntry := func(e knownURLEntry) {
		if e.URLNorm == "" {
			return
		}
		urlSet[e.URLNorm] = true
		if e.NoteID != "" {
			noteIDSet[strings.ToLower(e.NoteID)] = true
		}
		// active 优先，不覆盖已存在的在选记录。
		if cur, exists := urlEntriesMap[e.URLNorm]; !exists || (cur.Bucket != "active" && e.Bucket == "active") {
			urlEntriesMap[e.URLNorm] = e
		}
	}
	images := []knownImageEntry{}

	// 1. sourcing_items 基础信息与 note_id
	itemMeta := map[int64]struct {
		pool, slot, name, cat, reason string
	}{}
	if rows, err := m.DB.Query(`SELECT id, pool, slot, cn_name, category, source_id, elim_reason FROM sourcing_items`); err == nil {
		for rows.Next() {
			var id int64
			var pool, slot, name, cat, sourceID, reason string
			if rows.Scan(&id, &pool, &slot, &name, &cat, &sourceID, &reason) == nil {
				itemMeta[id] = struct {
					pool, slot, name, cat, reason string
				}{pool, slot, name, cat, reason}
				if sid := strings.ToLower(strings.TrimSpace(sourceID)); len(sid) == 24 {
					bucket := "active"
					if pool == "eliminated" {
						bucket = "eliminated"
					}
					addURLEntry(knownURLEntry{
						URLNorm: "xhs:" + sid,
						NoteID:  sid,
						Bucket:  bucket,
						RefID:   slot,
						Name:    name,
						Cat:     cat,
						Reason:  reason,
					})
				}
			}
		}
		_ = rows.Close()
	}

	// 2. sourcing_item_links 归一化 URL
	if rows, err := m.DB.Query(`SELECT item_id, url FROM sourcing_item_links`); err == nil {
		for rows.Next() {
			var itemID int64
			var rawURL string
			if rows.Scan(&itemID, &rawURL) == nil {
				norm, nid := NormalizeSourceURL(rawURL)
				if norm != "" {
					meta := itemMeta[itemID]
					bucket := "active"
					if meta.pool == "eliminated" {
						bucket = "eliminated"
					}
					addURLEntry(knownURLEntry{
						URLNorm: norm,
						NoteID:  nid,
						Bucket:  bucket,
						RefID:   meta.slot,
						Name:    meta.name,
						Cat:     meta.cat,
						Reason:  meta.reason,
					})
				}
			}
		}
		_ = rows.Close()
	}

	// 3. sourcing_item_media 哈希（缺失的存量图懒计算并回写 DB 缓存）
	type mediaHashRow struct {
		id           int64
		itemID       int64
		file         string
		dhash, ahash string
	}
	var itemMediaRows []mediaHashRow
	if rows, err := m.DB.Query(`SELECT id, item_id, file, dhash, ahash FROM sourcing_item_media WHERE kind IN ('prototype','extra','stall_photo') ORDER BY item_id, sort_order, id`); err == nil {
		for rows.Next() {
			var mr mediaHashRow
			if rows.Scan(&mr.id, &mr.itemID, &mr.file, &mr.dhash, &mr.ahash) == nil {
				itemMediaRows = append(itemMediaRows, mr)
			}
		}
		_ = rows.Close()
	}
	for _, mr := range itemMediaRows {
		dh, ah := mr.dhash, mr.ahash
		if dh == "" || ah == "" {
			if raw, err := os.ReadFile(filepath.Join(m.mediaRoot(), filepath.FromSlash(mr.file))); err == nil {
				if ndh, nah, err := ComputePerceptualHashesFromBytes(raw); err == nil && ndh != "" && nah != "" {
					dh, ah = ndh, nah
					_, _ = m.DB.Exec(`UPDATE sourcing_item_media SET dhash=?, ahash=? WHERE id=?`, dh, ah, mr.id)
				}
			}
		}
		if dh == "" || ah == "" {
			continue
		}
		meta := itemMeta[mr.itemID]
		bucket := "active"
		if meta.pool == "eliminated" {
			bucket = "eliminated"
		}
		images = append(images, knownImageEntry{
			Bucket: bucket,
			RefID:  meta.slot,
			Name:   meta.name,
			Cat:    meta.cat,
			Reason: meta.reason,
			DHash:  dh,
			AHash:  ah,
		})
	}

	// 4. 非 promoted 的 sourcing_candidates 与其 source 图哈希
	candMeta := map[int64]struct {
		state, title, cat string
	}{}
	if rows, err := m.DB.Query(`SELECT id, state, url_norm, note_id, title, category FROM sourcing_candidates WHERE state!='promoted'`); err == nil {
		for rows.Next() {
			var id int64
			var state, urlNorm, noteID, title, cat string
			if rows.Scan(&id, &state, &urlNorm, &noteID, &title, &cat) == nil {
				candMeta[id] = struct {
					state, title, cat string
				}{state, title, cat}
				if urlNorm != "" {
					addURLEntry(knownURLEntry{
						URLNorm: urlNorm,
						NoteID:  strings.ToLower(noteID),
						Bucket:  state,
						RefID:   fmt.Sprintf("CAND-%d", id),
						Name:    title,
						Cat:     cat,
					})
				} else if noteID != "" {
					noteIDSet[strings.ToLower(noteID)] = true
				}
			}
		}
		_ = rows.Close()
	}
	if rows, err := m.DB.Query(`SELECT cm.candidate_id, cm.dhash, cm.ahash FROM sourcing_candidate_media cm JOIN sourcing_candidates c ON c.id=cm.candidate_id WHERE c.state!='promoted' AND cm.kind='source'`); err == nil {
		for rows.Next() {
			var cid int64
			var dh, ah string
			if rows.Scan(&cid, &dh, &ah) == nil && dh != "" && ah != "" {
				cm := candMeta[cid]
				images = append(images, knownImageEntry{
					Bucket: cm.state,
					RefID:  fmt.Sprintf("CAND-%d", cid),
					Name:   cm.title,
					Cat:    cm.cat,
					DHash:  dh,
					AHash:  ah,
				})
			}
		}
		_ = rows.Close()
	}

	urls := make([]string, 0, len(urlSet))
	for u := range urlSet {
		urls = append(urls, u)
	}
	urlEntries := make([]knownURLEntry, 0, len(urlEntriesMap))
	for _, e := range urlEntriesMap {
		urlEntries = append(urlEntries, e)
	}
	noteIDs := make([]string, 0, len(noteIDSet))
	for nid := range noteIDSet {
		noteIDs = append(noteIDs, nid)
	}
	sum := m.currentSummary()
	core.WriteJSON(w, 200, core.Object{
		"urls":        urls,
		"url_entries": urlEntries,
		"note_ids":    noteIDs,
		"images":      images,
		"gaps":     sum.Gaps,
	})
}

func (m *Module) agentFeed(w http.ResponseWriter, r *http.Request) {
	rows, err := m.DB.Query(`
SELECT f.id, f.url, f.url_norm, f.channel, f.note, f.status, f.candidate_id, f.error, f.created_by, COALESCE(u.display_name, u.username, ''), f.created_at, f.fetched_at
FROM sourcing_feed_links f
LEFT JOIN users u ON u.id = f.created_by
WHERE f.status='pending'
ORDER BY f.id ASC LIMIT 200`)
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
	core.WriteJSON(w, 200, core.Object{"items": items, "total": len(items)})
}

func (m *Module) agentFeedStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID          int64  `json:"id"`
		Status      string `json:"status"`
		CandidateID *int64 `json:"candidate_id"`
		Error       string `json:"error"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	if in.ID <= 0 || !validFeedStatuses[in.Status] {
		core.Fail(w, 400, "id 或 status 无效")
		return
	}
	fetchedAt := ""
	if in.Status == "fetched" {
		fetchedAt = core.Now()
	}
	res, err := m.DB.Exec(`
UPDATE sourcing_feed_links
SET status=?, candidate_id=COALESCE(?, candidate_id), error=?, fetched_at=CASE WHEN ?<>'' THEN ? ELSE fetched_at END
WHERE id=?`,
		in.Status, nullIntPtr(in.CandidateID), strings.TrimSpace(in.Error), fetchedAt, fetchedAt, in.ID)
	if err != nil {
		replyError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		core.Fail(w, 404, "投喂链接不存在")
		return
	}
	core.WriteJSON(w, 200, core.Object{"ok": true, "id": in.ID, "status": in.Status})
}

type agentCandidateInput struct {
	BatchDate    string         `json:"batch_date"`
	Channel      string         `json:"channel"`
	Platform     string         `json:"platform"`
	SourceURL    string         `json:"source_url"`
	NoteID       string         `json:"note_id"`
	Title        string         `json:"title"`
	Category     string         `json:"category"`
	PriceHint    *float64       `json:"price_hint"`
	CJKStyleTag  string         `json:"cjk_style_tag"`
	CJKFitScore  float64        `json:"cjk_fit_score"`
	CJKFitDetail map[string]any `json:"cjk_fit_detail"`
	CraftGrade   string         `json:"craft_grade"`
	AdaptNote    string         `json:"adapt_note"`
	TrendStage   string         `json:"trend_stage"`
	RecheckDueOn string         `json:"recheck_due_on"`
	XHSMetrics   *XHSMetrics    `json:"xhs_metrics"`
	DedupInfo    map[string]any `json:"dedup_info"`
}

func (m *Module) agentUpsertCandidates(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		core.Fail(w, 400, "读取请求失败")
		return
	}
	trimmed := strings.TrimSpace(string(body))
	var list []agentCandidateInput
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(body, &list); err != nil {
			core.Fail(w, 400, "JSON 数组解析失败")
			return
		}
	} else {
		var wrap struct {
			Candidates []agentCandidateInput `json:"candidates"`
		}
		if err := json.Unmarshal(body, &wrap); err != nil {
			core.Fail(w, 400, "JSON 解析失败")
			return
		}
		list = wrap.Candidates
	}
	if len(list) == 0 {
		core.Fail(w, 400, "candidates 不能为空")
		return
	}
	if len(list) > 200 {
		core.Fail(w, 400, "单批最多推送 200 条候选")
		return
	}

	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()

	now := core.Now()
	today := time.Now().In(chinaLocation()).Format("2006-01-02")
	type resultRow struct {
		URLNorm string `json:"url_norm"`
		NoteID  string `json:"note_id,omitempty"`
		ID      int64  `json:"id"`
		Created bool   `json:"created"`
		State   string `json:"state"`
	}
	results := make([]resultRow, 0, len(list))
	createdCount := 0
	updatedCount := 0

	for _, in := range list {
		srcURL := strings.TrimSpace(in.SourceURL)
		urlNorm, extNoteID := NormalizeSourceURL(srcURL)
		noteID := strings.ToLower(strings.TrimSpace(in.NoteID))
		if noteID == "" {
			noteID = extNoteID
		}
		if urlNorm == "" && noteID != "" {
			urlNorm = "xhs:" + noteID
		}
		if urlNorm == "" {
			core.Fail(w, 400, "候选缺少有效的 source_url 或 note_id")
			return
		}
		channel := strings.TrimSpace(in.Channel)
		if channel == "" {
			channel = DetectChannel(srcURL)
		}
		if channel == "" {
			channel = "xhs"
		}
		batchDate := strings.TrimSpace(in.BatchDate)
		if batchDate == "" {
			batchDate = today
		}
		fitJSON, xhsJSON, dedupJSON := "", "", ""
		if in.CJKFitDetail != nil {
			b, _ := json.Marshal(in.CJKFitDetail)
			fitJSON = string(b)
		}
		if in.XHSMetrics != nil {
			b, _ := json.Marshal(in.XHSMetrics)
			xhsJSON = string(b)
		}
		if in.DedupInfo != nil {
			b, _ := json.Marshal(in.DedupInfo)
			dedupJSON = string(b)
		}

		var existingID int64
		var existingState string
		err := tx.QueryRow(`SELECT id, state FROM sourcing_candidates WHERE url_norm=?`, urlNorm).Scan(&existingID, &existingState)
		if err != nil && noteID != "" {
			err = tx.QueryRow(`SELECT id, state FROM sourcing_candidates WHERE note_id=?`, noteID).Scan(&existingID, &existingState)
		}
		if err == sql.ErrNoRows {
			res, err := tx.Exec(`
INSERT INTO sourcing_candidates(
	batch_date, state, channel, platform, source_url, url_norm, note_id,
	title, category, price_hint, cjk_style_tag, cjk_fit_score, cjk_fit_json,
	craft_grade, adapt_note, trend_stage, recheck_due_on,
	xhs_metrics_json, dedup_json, pailitao_status, pailitao_json,
	triaged_at, prev_state, created_at, updated_at
) VALUES(?, 'inbox', ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?, 'none', '', '', '', ?,?)`,
				batchDate, channel, strings.TrimSpace(in.Platform), srcURL, urlNorm, noteID,
				strings.TrimSpace(in.Title), strings.TrimSpace(in.Category), nullFloatPtr(in.PriceHint),
				strings.TrimSpace(in.CJKStyleTag), in.CJKFitScore, fitJSON,
				strings.TrimSpace(in.CraftGrade), strings.TrimSpace(in.AdaptNote),
				strings.TrimSpace(in.TrendStage), strings.TrimSpace(in.RecheckDueOn),
				xhsJSON, dedupJSON, now, now)
			if err != nil {
				replyError(w, err)
				return
			}
			newID, _ := res.LastInsertId()
			createdCount++
			results = append(results, resultRow{URLNorm: urlNorm, NoteID: noteID, ID: newID, Created: true, State: "inbox"})
			continue
		}
		if err != nil {
			replyError(w, err)
			return
		}
		// 已存在时只刷新研究/质检元数据，绝不覆盖 state / pailitao_status。
		if _, err := tx.Exec(`
UPDATE sourcing_candidates SET
	title=CASE WHEN ?<>'' THEN ? ELSE title END,
	category=CASE WHEN ?<>'' THEN ? ELSE category END,
	price_hint=COALESCE(?, price_hint),
	cjk_style_tag=CASE WHEN ?<>'' THEN ? ELSE cjk_style_tag END,
	cjk_fit_score=CASE WHEN ?>0 THEN ? ELSE cjk_fit_score END,
	cjk_fit_json=CASE WHEN ?<>'' THEN ? ELSE cjk_fit_json END,
	craft_grade=CASE WHEN ?<>'' THEN ? ELSE craft_grade END,
	adapt_note=CASE WHEN ?<>'' THEN ? ELSE adapt_note END,
	trend_stage=CASE WHEN ?<>'' THEN ? ELSE trend_stage END,
	recheck_due_on=CASE WHEN ?<>'' THEN ? ELSE recheck_due_on END,
	xhs_metrics_json=CASE WHEN ?<>'' THEN ? ELSE xhs_metrics_json END,
	dedup_json=CASE WHEN ?<>'' THEN ? ELSE dedup_json END,
	updated_at=?
WHERE id=?`,
			strings.TrimSpace(in.Title), strings.TrimSpace(in.Title),
			strings.TrimSpace(in.Category), strings.TrimSpace(in.Category),
			nullFloatPtr(in.PriceHint),
			strings.TrimSpace(in.CJKStyleTag), strings.TrimSpace(in.CJKStyleTag),
			in.CJKFitScore, in.CJKFitScore,
			fitJSON, fitJSON,
			strings.TrimSpace(in.CraftGrade), strings.TrimSpace(in.CraftGrade),
			strings.TrimSpace(in.AdaptNote), strings.TrimSpace(in.AdaptNote),
			strings.TrimSpace(in.TrendStage), strings.TrimSpace(in.TrendStage),
			strings.TrimSpace(in.RecheckDueOn), strings.TrimSpace(in.RecheckDueOn),
			xhsJSON, xhsJSON,
			dedupJSON, dedupJSON,
			now, existingID); err != nil {
			replyError(w, err)
			return
		}
		updatedCount++
		results = append(results, resultRow{URLNorm: urlNorm, NoteID: noteID, ID: existingID, Created: false, State: existingState})
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{
		"results":       results,
		"created_count": createdCount,
		"updated_count": updatedCount,
	})
}

func (m *Module) saveCandidateMediaBytes(tx dbx, candidateID int64, kind string, raw []byte, sortOrder int, now string) (CandidateMedia, string, error) {
	webp, width, height, err := EncodeWebP2K(raw)
	if err != nil {
		return CandidateMedia{}, "", bad(400, err.Error())
	}
	dhash, ahash, _ := ComputePerceptualHashesFromBytes(webp)
	hexName, err := randomHex16()
	if err != nil {
		return CandidateMedia{}, "", err
	}
	relFile := fmt.Sprintf("candidates/%d/%s.webp", candidateID, hexName)
	if err := m.writeWebPFile(relFile, webp); err != nil {
		return CandidateMedia{}, "", err
	}
	res, err := tx.Exec(`
INSERT INTO sourcing_candidate_media(candidate_id, kind, file, dhash, ahash, width, height, sort_order, created_at)
VALUES(?,?,?,?,?,?,?,?,?)`,
		candidateID, kind, relFile, dhash, ahash, width, height, sortOrder, now)
	if err != nil {
		_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(relFile)))
		return CandidateMedia{}, "", err
	}
	mid, _ := res.LastInsertId()
	return CandidateMedia{
		ID:          mid,
		CandidateID: candidateID,
		Kind:        kind,
		File:        relFile,
		FilePath:    "/files/sourcing/" + relFile,
		DHash:       dhash,
		AHash:       ahash,
		Width:       width,
		Height:      height,
		SortOrder:   sortOrder,
		CreatedAt:   now,
	}, relFile, nil
}

func (m *Module) agentUploadMedia(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		core.Fail(w, 413, "图片不能超过 15 MB 或表单格式不正确")
		return
	}
	defer r.MultipartForm.RemoveAll()

	candID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("candidate_id")), 10, 64)
	if candID <= 0 {
		core.Fail(w, 400, "candidate_id 无效")
		return
	}
	kind := strings.TrimSpace(r.FormValue("kind"))
	if kind == "" {
		kind = "source"
	}
	if !validCandidateMediaKinds[kind] {
		core.Fail(w, 400, "kind 仅支持 source / zh_png / rx_png")
		return
	}
	sortOrder, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("sort_order")))

	file, header, err := r.FormFile("file")
	if err != nil {
		core.Fail(w, 400, "缺少 file 字段")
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

	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE id=?`, candID).Scan(&exists); err != nil || exists == 0 {
		core.Fail(w, 404, "候选款不存在")
		return
	}
	cm, relFile, err := m.saveCandidateMediaBytes(tx, candID, kind, raw, sortOrder, core.Now())
	if err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(relFile)))
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 201, cm)
}

func (m *Module) agentQueue(w http.ResponseWriter, r *http.Request) {
	rows, err := m.DB.Query(candidateSelectCols + ` WHERE c.state='queued' AND c.pailitao_status='queued' ORDER BY c.batch_date ASC, c.id ASC LIMIT 100`)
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
	exp := time.Now().Add(30 * time.Minute).Unix()
	for i := range items {
		imgs := mm[items[i].ID]
		filtered := make([]CandidateMedia, 0, len(imgs))
		for _, img := range imgs {
			if img.Kind != "source" {
				continue
			}
			img.DownloadURL = signAgentMediaURL(m.Cfg.SessionSecret, img.ID, img.File, exp)
			filtered = append(filtered, img)
		}
		items[i].Media = filtered
	}
	core.WriteJSON(w, 200, core.Object{"items": items, "total": len(items), "expires_at": exp})
}

func (m *Module) agentDownloadMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, _ := strconv.ParseInt(q.Get("id"), 10, 64)
	exp, _ := strconv.ParseInt(q.Get("exp"), 10, 64)
	sig := q.Get("sig")
	if id <= 0 || exp <= 0 || sig == "" {
		core.Fail(w, 403, "缺少有效签名参数")
		return
	}
	var relFile string
	if err := m.DB.QueryRow(`SELECT file FROM sourcing_candidate_media WHERE id=?`, id).Scan(&relFile); err != nil {
		core.Fail(w, 404, "图片不存在")
		return
	}
	if !verifyAgentMediaSig(m.Cfg.SessionSecret, id, relFile, exp, sig) {
		core.Fail(w, 403, "下载签名无效或已过期")
		return
	}
	w.Header().Set("Content-Type", "image/webp")
	core.ServeRoot(w, r, m.mediaRoot(), relFile)
}

func (m *Module) agentPailitao(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPailitaoUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		core.Fail(w, 413, "拍立淘回传包超过 64 MB 或表单格式不正确")
		return
	}
	defer r.MultipartForm.RemoveAll()

	candID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("candidate_id")), 10, 64)
	if candID <= 0 {
		core.Fail(w, 400, "candidate_id 无效")
		return
	}
	status := strings.TrimSpace(r.FormValue("status"))
	if status == "" {
		status = "done"
	}
	if status != "done" && status != "failed" {
		core.Fail(w, 400, "status 仅支持 done / failed")
		return
	}
	resultRaw := strings.TrimSpace(r.FormValue("result"))
	if resultRaw != "" {
		var tmp any
		if err := json.Unmarshal([]byte(resultRaw), &tmp); err != nil {
			core.Fail(w, 400, "result 必须是合法 JSON")
			return
		}
	}

	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE id=?`, candID).Scan(&exists); err != nil || exists == 0 {
		core.Fail(w, 404, "候选款不存在")
		return
	}

	var written []string
	cleanup := func() {
		for _, rel := range written {
			_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(rel)))
		}
	}
	now := core.Now()
	for _, field := range []string{"zh_png", "rx_png"} {
		files := r.MultipartForm.File[field]
		for idx, fh := range files {
			if fh.Size > maxUploadBytes {
				cleanup()
				core.Fail(w, 413, "单张截图不能超过 15 MB")
				return
			}
			f, err := fh.Open()
			if err != nil {
				cleanup()
				core.Fail(w, 400, "打开截图失败")
				return
			}
			raw, err := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
			_ = f.Close()
			if err != nil || int64(len(raw)) > maxUploadBytes {
				cleanup()
				core.Fail(w, 400, "读取截图失败或超过上限")
				return
			}
			sortOrd := 20 + idx
			if field == "rx_png" {
				sortOrd = 40 + idx
			}
			_, relFile, err := m.saveCandidateMediaBytes(tx, candID, field, raw, sortOrd, now)
			if err != nil {
				cleanup()
				replyError(w, err)
				return
			}
			written = append(written, relFile)
		}
	}

	if _, err := tx.Exec(`UPDATE sourcing_candidates SET pailitao_status=?, pailitao_json=CASE WHEN ?<>'' THEN ? ELSE pailitao_json END, updated_at=? WHERE id=?`,
		status, resultRaw, resultRaw, now, candID); err != nil {
		cleanup()
		replyError(w, err)
		return
	}
	updated, err := loadCandidateByID(tx, candID)
	if err != nil {
		cleanup()
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		cleanup()
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"candidate": updated})
}
