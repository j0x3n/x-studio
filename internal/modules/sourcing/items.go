package sourcing

import (
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"xstudio/internal/core"
)

const itemColumns = `
	id, slot, pool, category, sort_ord, cn_name, orig_title, platform, source_id, merged_id,
	craft_mode, role, metal_tone, priority, priority_old, priority_note, score_10,
	status, stall_name, stall_contact,
	sample_cost_low, sample_cost_high, sample_cost_mid, bulk_cost_low, bulk_cost_high, bulk_cost_mid,
	quality_tier_notes, actual_quote_low, actual_quote_high,
	supplier_quote_low, supplier_quote_high, supplier_note, supplier_updated_at,
	freight_cny, qty,
	retail_price, fixed_cost, bid_keyword, ad_cost_est, wxt_metric,
	asian_fit_note, zhuji_specs, supplier_specs, title_template, shoot_note,
	match_level, opportunity_code, rexiao_min_price, rexiao_max_sales, evidence_summary,
	elim_reason, v3_reeval_note, notes,
	competitors_json, xhs_metrics_json, xhs_crosscheck_json, priority_audit_json,
	candidate_id, batch_date, cjk_style_tag, cjk_fit_score, cjk_fit_json,
	craft_grade, adapt_note, trend_stage, recheck_due_on,
	product_id, created_by, created_at, updated_at`

func scanItem(sc scanner) (Item, error) {
	var it Item
	var aLow, aHigh, sLow, sHigh sql.NullFloat64
	var candID, prodID, createdBy sql.NullInt64
	var compJSON, xhsJSON, ccJSON, auditJSON, fitJSON string
	err := sc.Scan(
		&it.ID, &it.Slot, &it.Pool, &it.Category, &it.SortOrd, &it.CNName, &it.OrigTitle, &it.Platform, &it.SourceID, &it.MergedID,
		&it.CraftMode, &it.Role, &it.MetalTone, &it.Priority, &it.PriorityOld, &it.PriorityNote, &it.Score10,
		&it.Status, &it.StallName, &it.StallContact,
		&it.SampleCostLow, &it.SampleCostHigh, &it.SampleCostMid, &it.BulkCostLow, &it.BulkCostHigh, &it.BulkCostMid,
		&it.QualityTierNotes, &aLow, &aHigh, &sLow, &sHigh, &it.SupplierNote, &it.SupplierUpdatedAt,
		&it.FreightCNY, &it.Qty,
		&it.RetailPrice, &it.FixedCost, &it.BidKeyword, &it.AdCostEst, &it.WxtMetric,
		&it.AsianFitNote, &it.ZhujiSpecs, &it.SupplierSpecs, &it.TitleTemplate, &it.ShootNote,
		&it.MatchLevel, &it.OpportunityCode, &it.RexiaoMinPrice, &it.RexiaoMaxSales, &it.EvidenceSummary,
		&it.ElimReason, &it.V3ReevalNote, &it.Notes,
		&compJSON, &xhsJSON, &ccJSON, &auditJSON,
		&candID, &it.BatchDate, &it.CJKStyleTag, &it.CJKFitScore, &fitJSON,
		&it.CraftGrade, &it.AdaptNote, &it.TrendStage, &it.RecheckDueOn,
		&prodID, &createdBy, &it.CreatedAt, &it.UpdatedAt,
	)
	if err != nil {
		return it, err
	}
	if aLow.Valid {
		v := aLow.Float64
		it.ActualQuoteLow = &v
	}
	if aHigh.Valid {
		v := aHigh.Float64
		it.ActualQuoteHigh = &v
	}
	if sLow.Valid {
		v := sLow.Float64
		it.SupplierQuoteLow = &v
	}
	if sHigh.Valid {
		v := sHigh.Float64
		it.SupplierQuoteHigh = &v
	}
	if candID.Valid {
		v := candID.Int64
		it.CandidateID = &v
	}
	if prodID.Valid {
		v := prodID.Int64
		it.ProductID = &v
	}
	if createdBy.Valid {
		v := createdBy.Int64
		it.CreatedBy = &v
	}
	it.Competitors = []Competitor{}
	if compJSON != "" {
		_ = json.Unmarshal([]byte(compJSON), &it.Competitors)
	}
	if xhsJSON != "" {
		var xm XHSMetrics
		if json.Unmarshal([]byte(xhsJSON), &xm) == nil {
			it.XHSMetrics = &xm
		}
	}
	if ccJSON != "" {
		var cc XHSCrosscheck
		if json.Unmarshal([]byte(ccJSON), &cc) == nil {
			it.XHSCrosscheck = &cc
		}
	}
	if auditJSON != "" {
		var au map[string]any
		if json.Unmarshal([]byte(auditJSON), &au) == nil {
			it.PriorityAudit = au
		}
	}
	if fitJSON != "" {
		var fd map[string]any
		if json.Unmarshal([]byte(fitJSON), &fd) == nil {
			it.CJKFitDetail = fd
		}
	}
	it.Links = []ItemLink{}
	it.Media = []ItemMedia{}
	it.ComputeDerived()
	return it, nil
}

func loadItems(q dbx, pool, category, status, priority, query, sortBy string) ([]Item, error) {
	var conds []string
	var args []any
	switch pool {
	case "", "all":
	case "active":
		conds = append(conds, "pool IN ('main','backup')")
	case "main", "backup", "eliminated":
		conds = append(conds, "pool = ?")
		args = append(args, pool)
	default:
		return nil, bad(400, "pool 参数无效")
	}
	if category != "" && category != "all" {
		conds = append(conds, "category = ?")
		args = append(args, category)
	}
	if status != "" && status != "all" {
		conds = append(conds, "status = ?")
		args = append(args, status)
	}
	if priority != "" && priority != "all" {
		conds = append(conds, "priority LIKE ?")
		args = append(args, priority+"%")
	}
	if s := strings.TrimSpace(query); s != "" {
		like := "%" + s + "%"
		conds = append(conds, "(slot LIKE ? OR cn_name LIKE ? OR notes LIKE ? OR stall_name LIKE ? OR zhuji_specs LIKE ? OR bid_keyword LIKE ? OR supplier_note LIKE ?)")
		args = append(args, like, like, like, like, like, like, like)
	}
	orderSQL := "CASE pool WHEN 'main' THEN 0 WHEN 'backup' THEN 1 ELSE 2 END, sort_ord ASC, id ASC"
	switch sortBy {
	case "updated_desc":
		orderSQL = "updated_at DESC, id DESC"
	case "fit_desc":
		orderSQL = "cjk_fit_score DESC, sort_ord ASC, id ASC"
	case "price_asc":
		orderSQL = "sample_cost_low ASC, sort_ord ASC, id ASC"
	case "price_desc":
		orderSQL = "sample_cost_high DESC, sort_ord ASC, id ASC"
	case "slot":
		orderSQL = "slot ASC"
	}

	sqlStr := "SELECT " + itemColumns + " FROM sourcing_items"
	if len(conds) > 0 {
		sqlStr += " WHERE " + strings.Join(conds, " AND ")
	}
	sqlStr += " ORDER BY " + orderSQL

	rows, err := q.Query(sqlStr, args...)
	if err != nil {
		return nil, err
	}
	var items []Item
	idx := map[int64]int{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		idx[it.ID] = len(items)
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(items) == 0 {
		return []Item{}, nil
	}

	lRows, err := q.Query(`SELECT id, item_id, legacy_id, label, url, kind, created_at FROM sourcing_item_links ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	for lRows.Next() {
		var ln ItemLink
		var leg sql.NullInt64
		if err := lRows.Scan(&ln.ID, &ln.ItemID, &leg, &ln.Label, &ln.URL, &ln.Kind, &ln.CreatedAt); err != nil {
			lRows.Close()
			return nil, err
		}
		if leg.Valid {
			v := leg.Int64
			ln.LegacyID = &v
		}
		if pos, ok := idx[ln.ItemID]; ok {
			items[pos].Links = append(items[pos].Links, ln)
		}
	}
	lRows.Close()

	mRows, err := q.Query(`SELECT id, item_id, legacy_id, kind, label, file, share_name, width, height, sort_order, created_by, created_at FROM sourcing_item_media ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	for mRows.Next() {
		var md ItemMedia
		var leg, cb sql.NullInt64
		if err := mRows.Scan(&md.ID, &md.ItemID, &leg, &md.Kind, &md.Label, &md.File, &md.ShareName, &md.Width, &md.Height, &md.SortOrder, &cb, &md.CreatedAt); err != nil {
			mRows.Close()
			return nil, err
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
		if pos, ok := idx[md.ItemID]; ok {
			items[pos].Media = append(items[pos].Media, md)
		}
	}
	mRows.Close()

	nRows, err := q.Query(`SELECT item_id, COUNT(*) FROM sourcing_item_notes GROUP BY item_id`)
	if err != nil {
		return nil, err
	}
	for nRows.Next() {
		var itemID int64
		var cnt int
		if err := nRows.Scan(&itemID, &cnt); err != nil {
			nRows.Close()
			return nil, err
		}
		if pos, ok := idx[itemID]; ok {
			items[pos].NoteCount = cnt
		}
	}
	nRows.Close()
	return items, nil
}

func loadItemByID(q dbx, id int64) (Item, error) {
	var it Item
	it, err := scanItem(q.QueryRow("SELECT "+itemColumns+" FROM sourcing_items WHERE id=?", id))
	if err != nil {
		return it, err
	}
	lRows, err := q.Query(`SELECT id, item_id, legacy_id, label, url, kind, created_at FROM sourcing_item_links WHERE item_id=? ORDER BY id ASC`, id)
	if err != nil {
		return it, err
	}
	for lRows.Next() {
		var ln ItemLink
		var leg sql.NullInt64
		if err := lRows.Scan(&ln.ID, &ln.ItemID, &leg, &ln.Label, &ln.URL, &ln.Kind, &ln.CreatedAt); err != nil {
			lRows.Close()
			return it, err
		}
		if leg.Valid {
			v := leg.Int64
			ln.LegacyID = &v
		}
		it.Links = append(it.Links, ln)
	}
	lRows.Close()

	mRows, err := q.Query(`SELECT id, item_id, legacy_id, kind, label, file, share_name, width, height, sort_order, created_by, created_at FROM sourcing_item_media WHERE item_id=? ORDER BY sort_order ASC, id ASC`, id)
	if err != nil {
		return it, err
	}
	for mRows.Next() {
		var md ItemMedia
		var leg, cb sql.NullInt64
		if err := mRows.Scan(&md.ID, &md.ItemID, &leg, &md.Kind, &md.Label, &md.File, &md.ShareName, &md.Width, &md.Height, &md.SortOrder, &cb, &md.CreatedAt); err != nil {
			mRows.Close()
			return it, err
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
		it.Media = append(it.Media, md)
	}
	mRows.Close()
	_ = q.QueryRow(`SELECT COUNT(*) FROM sourcing_item_notes WHERE item_id=?`, id).Scan(&it.NoteCount)
	return it, nil
}

func (m *Module) getSummary(w http.ResponseWriter, r *http.Request) {
	st, err := loadSettings(m.DB)
	if err != nil {
		replyError(w, err)
		return
	}
	items, err := loadItems(m.DB, "all", "", "", "", "", "")
	if err != nil {
		replyError(w, err)
		return
	}
	sum := ComputeSummary(items, st)
	m.fillActivitySummary(&sum, items, st)
	core.WriteJSON(w, 200, sum)
}

func (m *Module) listItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := loadItems(m.DB, q.Get("pool"), q.Get("category"), q.Get("status"), q.Get("priority"), q.Get("q"), q.Get("sort"))
	if err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"items": items, "total": len(items)})
}

func (m *Module) getItem(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	it, err := loadItemByID(m.DB, id)
	if err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, it)
}

func validPool(p string) bool { return p == "main" || p == "backup" || p == "eliminated" }
func validStatus(s string) bool {
	return s == "pending" || s == "quoted" || s == "taken" || s == "skip"
}

func (m *Module) createItem(w http.ResponseWriter, r *http.Request) {
	var in Item
	if !core.Decode(w, r, &in) {
		return
	}
	in.CNName = strings.TrimSpace(in.CNName)
	if in.CNName == "" {
		core.Fail(w, 400, "款式名称不能为空")
		return
	}
	if in.Pool == "" {
		in.Pool = "main"
	}
	if !validPool(in.Pool) {
		core.Fail(w, 400, "pool 仅支持 main / backup / eliminated")
		return
	}
	if strings.TrimSpace(in.Category) == "" {
		in.Category = "项链"
	}
	if in.Status == "" {
		in.Status = "pending"
	}
	if !validStatus(in.Status) {
		core.Fail(w, 400, "status 仅支持 pending / quoted / taken / skip")
		return
	}
	if in.Priority == "" {
		in.Priority = "P1 待定"
	}
	if in.Qty <= 0 {
		in.Qty = 1
	}
	if in.FixedCost <= 0 {
		in.FixedCost = 9
	}
	if in.SampleCostMid <= 0 {
		in.SampleCostMid = (in.SampleCostLow + in.SampleCostHigh) / 2
	}
	if in.BulkCostMid <= 0 {
		in.BulkCostMid = (in.BulkCostLow + in.BulkCostHigh) / 2
	}
	if strings.TrimSpace(in.SupplierSpecs) == "" {
		in.SupplierSpecs = sanitizeSupplierSpecs(in.ZhujiSpecs)
	}
	uid := core.CurrentUser(r).ID
	now := core.Now()
	in.CreatedBy = &uid
	in.CreatedAt = now
	in.UpdatedAt = now
	autoSlot := strings.TrimSpace(in.Slot) == ""

	var created Item
	for attempt := 0; attempt < 2; attempt++ {
		tx, err := m.DB.Begin()
		if err != nil {
			replyError(w, err)
			return
		}
		slot := strings.TrimSpace(in.Slot)
		if autoSlot {
			slot, err = nextSlotTx(tx, in.Pool, in.Category)
			if err != nil {
				_ = tx.Rollback()
				replyError(w, err)
				return
			}
		}
		id, err := insertItemTx(tx, slot, in)
		if err != nil {
			_ = tx.Rollback()
			if autoSlot && attempt == 0 && isUniqueConstraintErr(err) {
				continue
			}
			if isUniqueConstraintErr(err) {
				core.Fail(w, 409, "槽位编号已存在")
				return
			}
			replyError(w, err)
			return
		}
		for _, ln := range in.Links {
			u := strings.TrimSpace(ln.URL)
			if u != "" && (strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")) {
				lbl := strings.TrimSpace(ln.Label)
				if lbl == "" {
					lbl = "相关链接"
				}
				kind := strings.TrimSpace(ln.Kind)
				if kind == "" {
					kind = "custom"
				}
				if _, err := tx.Exec(`INSERT INTO sourcing_item_links(item_id,label,url,kind,created_at) VALUES(?,?,?,?,?)`, id, lbl, u, kind, now); err != nil {
					_ = tx.Rollback()
					replyError(w, err)
					return
				}
			}
		}
		if err := core.AuditTx(tx, r, "sourcing.item.create", "sourcing_item", id, core.Object{"slot": slot, "pool": in.Pool, "cn_name": in.CNName}); err != nil {
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		created, err = loadItemByID(tx, id)
		if err != nil {
			_ = tx.Rollback()
			replyError(w, err)
			return
		}
		if err := tx.Commit(); err != nil {
			replyError(w, err)
			return
		}
		break
	}
	sum := m.currentSummary()
	core.WriteJSON(w, 201, core.Object{"item": created, "summary": sum})
}

func insertItemTx(tx dbx, slot string, in Item) (int64, error) {
	compB, _ := json.Marshal(in.Competitors)
	if in.Competitors == nil {
		compB = []byte("[]")
	}
	xhsS, ccS, auS, fitS := "", "", "", ""
	if in.XHSMetrics != nil {
		b, _ := json.Marshal(in.XHSMetrics)
		xhsS = string(b)
	}
	if in.XHSCrosscheck != nil {
		b, _ := json.Marshal(in.XHSCrosscheck)
		ccS = string(b)
	}
	if in.PriorityAudit != nil {
		b, _ := json.Marshal(in.PriorityAudit)
		auS = string(b)
	}
	if in.CJKFitDetail != nil {
		b, _ := json.Marshal(in.CJKFitDetail)
		fitS = string(b)
	}
	res, err := tx.Exec(`
INSERT INTO sourcing_items (
	slot, pool, category, sort_ord, cn_name, orig_title, platform, source_id, merged_id,
	craft_mode, role, metal_tone, priority, priority_old, priority_note, score_10,
	status, stall_name, stall_contact,
	sample_cost_low, sample_cost_high, sample_cost_mid, bulk_cost_low, bulk_cost_high, bulk_cost_mid,
	quality_tier_notes, actual_quote_low, actual_quote_high,
	supplier_quote_low, supplier_quote_high, supplier_note, supplier_updated_at,
	freight_cny, qty,
	retail_price, fixed_cost, bid_keyword, ad_cost_est, wxt_metric,
	asian_fit_note, zhuji_specs, supplier_specs, title_template, shoot_note,
	match_level, opportunity_code, rexiao_min_price, rexiao_max_sales, evidence_summary,
	elim_reason, v3_reeval_note, notes,
	competitors_json, xhs_metrics_json, xhs_crosscheck_json, priority_audit_json,
	candidate_id, batch_date, cjk_style_tag, cjk_fit_score, cjk_fit_json,
	craft_grade, adapt_note, trend_stage, recheck_due_on,
	product_id, created_by, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		slot, in.Pool, in.Category, in.SortOrd, in.CNName, in.OrigTitle, in.Platform, in.SourceID, in.MergedID,
		in.CraftMode, in.Role, in.MetalTone, in.Priority, in.PriorityOld, in.PriorityNote, in.Score10,
		in.Status, in.StallName, in.StallContact,
		in.SampleCostLow, in.SampleCostHigh, in.SampleCostMid, in.BulkCostLow, in.BulkCostHigh, in.BulkCostMid,
		in.QualityTierNotes, nullFloatPtr(in.ActualQuoteLow), nullFloatPtr(in.ActualQuoteHigh),
		nullFloatPtr(in.SupplierQuoteLow), nullFloatPtr(in.SupplierQuoteHigh), in.SupplierNote, in.SupplierUpdatedAt,
		in.FreightCNY, in.Qty,
		in.RetailPrice, in.FixedCost, in.BidKeyword, in.AdCostEst, in.WxtMetric,
		in.AsianFitNote, in.ZhujiSpecs, in.SupplierSpecs, in.TitleTemplate, in.ShootNote,
		in.MatchLevel, in.OpportunityCode, in.RexiaoMinPrice, in.RexiaoMaxSales, in.EvidenceSummary,
		in.ElimReason, in.V3ReevalNote, in.Notes,
		string(compB), xhsS, ccS, auS,
		nullIntPtr(in.CandidateID), in.BatchDate, in.CJKStyleTag, in.CJKFitScore, fitS,
		in.CraftGrade, in.AdaptNote, in.TrendStage, in.RecheckDueOn,
		nullIntPtr(in.ProductID), nullIntPtr(in.CreatedBy), in.CreatedAt, in.UpdatedAt,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func nullFloatPtr(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullIntPtr(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func asInt(v any) (int, bool) {
	f, ok := asFloat(v)
	if !ok {
		return 0, false
	}
	return int(f), true
}

func (m *Module) patchItem(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	if id == 0 {
		core.Fail(w, 400, "无效 ID")
		return
	}
	var patch map[string]any
	if !core.Decode(w, r, &patch) {
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	cur, err := loadItemByID(tx, id)
	if err != nil {
		replyError(w, err)
		return
	}

	changed := []string{}
	strField := func(key string, dst *string) {
		raw, ok := patch[key]
		if !ok {
			return
		}
		if v, ok := raw.(string); ok {
			*dst = v
			changed = append(changed, key)
		}
	}
	floatField := func(key string, dst *float64) {
		raw, ok := patch[key]
		if !ok {
			return
		}
		if v, ok := asFloat(raw); ok {
			*dst = v
			changed = append(changed, key)
		}
	}
	nullFloatField := func(key string, dst **float64) {
		raw, ok := patch[key]
		if !ok {
			return
		}
		if raw == nil {
			*dst = nil
			changed = append(changed, key)
			return
		}
		if v, ok := asFloat(raw); ok {
			if v <= 0 {
				*dst = nil
			} else {
				vv := v
				*dst = &vv
			}
			changed = append(changed, key)
		} else if str, ok := raw.(string); ok && strings.TrimSpace(str) == "" {
			*dst = nil
			changed = append(changed, key)
		}
	}

	strField("pool", &cur.Pool)
	strField("category", &cur.Category)
	strField("cn_name", &cur.CNName)
	strField("craft_mode", &cur.CraftMode)
	strField("role", &cur.Role)
	strField("metal_tone", &cur.MetalTone)
	strField("priority", &cur.Priority)
	strField("status", &cur.Status)
	strField("stall_name", &cur.StallName)
	strField("stall_contact", &cur.StallContact)
	strField("quality_tier_notes", &cur.QualityTierNotes)
	strField("bid_keyword", &cur.BidKeyword)
	strField("wxt_metric", &cur.WxtMetric)
	strField("asian_fit_note", &cur.AsianFitNote)
	strField("zhuji_specs", &cur.ZhujiSpecs)
	strField("supplier_specs", &cur.SupplierSpecs)
	strField("title_template", &cur.TitleTemplate)
	strField("shoot_note", &cur.ShootNote)
	strField("notes", &cur.Notes)
	strField("elim_reason", &cur.ElimReason)
	strField("adapt_note", &cur.AdaptNote)
	strField("craft_grade", &cur.CraftGrade)
	strField("cjk_style_tag", &cur.CJKStyleTag)
	strField("trend_stage", &cur.TrendStage)
	strField("recheck_due_on", &cur.RecheckDueOn)

	floatField("sample_cost_low", &cur.SampleCostLow)
	floatField("sample_cost_high", &cur.SampleCostHigh)
	floatField("bulk_cost_low", &cur.BulkCostLow)
	floatField("bulk_cost_high", &cur.BulkCostHigh)
	floatField("freight_cny", &cur.FreightCNY)
	floatField("retail_price", &cur.RetailPrice)
	floatField("fixed_cost", &cur.FixedCost)
	floatField("ad_cost_est", &cur.AdCostEst)
	nullFloatField("actual_quote_low", &cur.ActualQuoteLow)
	nullFloatField("actual_quote_high", &cur.ActualQuoteHigh)
	nullFloatField("supplier_quote_low", &cur.SupplierQuoteLow)
	nullFloatField("supplier_quote_high", &cur.SupplierQuoteHigh)
	strField("supplier_note", &cur.SupplierNote)

	if v, ok := asInt(patch["qty"]); ok && v >= 1 {
		cur.Qty = v
		changed = append(changed, "qty")
	}
	if v, ok := asInt(patch["sort_ord"]); ok {
		cur.SortOrd = v
		changed = append(changed, "sort_ord")
	}

	if !validPool(cur.Pool) {
		core.Fail(w, 400, "pool 仅支持 main / backup / eliminated")
		return
	}
	if !validStatus(cur.Status) {
		core.Fail(w, 400, "status 仅支持 pending / quoted / taken / skip")
		return
	}
	if strings.TrimSpace(cur.CNName) == "" {
		core.Fail(w, 400, "款式名称不能为空")
		return
	}
	cur.SampleCostMid = (cur.SampleCostLow + cur.SampleCostHigh) / 2
	cur.BulkCostMid = (cur.BulkCostLow + cur.BulkCostHigh) / 2
	if _, hasSup := patch["supplier_specs"]; !hasSup {
		if _, hasZj := patch["zhuji_specs"]; hasZj {
			cur.SupplierSpecs = sanitizeSupplierSpecs(cur.ZhujiSpecs)
		}
	}
	cur.UpdatedAt = core.Now()
	_, err = tx.Exec(`
UPDATE sourcing_items SET
	pool=?, category=?, sort_ord=?, cn_name=?, craft_mode=?, role=?, metal_tone=?, priority=?,
	status=?, stall_name=?, stall_contact=?,
	sample_cost_low=?, sample_cost_high=?, sample_cost_mid=?,
	bulk_cost_low=?, bulk_cost_high=?, bulk_cost_mid=?,
	quality_tier_notes=?, actual_quote_low=?, actual_quote_high=?,
	supplier_quote_low=?, supplier_quote_high=?, supplier_note=?,
	freight_cny=?, qty=?,
	retail_price=?, fixed_cost=?, bid_keyword=?, ad_cost_est=?, wxt_metric=?,
	asian_fit_note=?, zhuji_specs=?, supplier_specs=?, title_template=?, shoot_note=?,
	notes=?, elim_reason=?, adapt_note=?, craft_grade=?, cjk_style_tag=?, trend_stage=?, recheck_due_on=?,
	updated_at=?
WHERE id=?`,
		cur.Pool, cur.Category, cur.SortOrd, cur.CNName, cur.CraftMode, cur.Role, cur.MetalTone, cur.Priority,
		cur.Status, cur.StallName, cur.StallContact,
		cur.SampleCostLow, cur.SampleCostHigh, cur.SampleCostMid,
		cur.BulkCostLow, cur.BulkCostHigh, cur.BulkCostMid,
		cur.QualityTierNotes, nullFloatPtr(cur.ActualQuoteLow), nullFloatPtr(cur.ActualQuoteHigh),
		nullFloatPtr(cur.SupplierQuoteLow), nullFloatPtr(cur.SupplierQuoteHigh), cur.SupplierNote,
		cur.FreightCNY, cur.Qty,
		cur.RetailPrice, cur.FixedCost, cur.BidKeyword, cur.AdCostEst, cur.WxtMetric,
		cur.AsianFitNote, cur.ZhujiSpecs, cur.SupplierSpecs, cur.TitleTemplate, cur.ShootNote,
		cur.Notes, cur.ElimReason, cur.AdaptNote, cur.CraftGrade, cur.CJKStyleTag, cur.TrendStage, cur.RecheckDueOn,
		cur.UpdatedAt, id,
	)
	if err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.item.update", "sourcing_item", id, core.Object{"slot": cur.Slot, "fields": changed}); err != nil {
		replyError(w, err)
		return
	}
	updated, err := loadItemByID(tx, id)
	if err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	sum := m.currentSummary()
	core.WriteJSON(w, 200, core.Object{"item": updated, "summary": sum})
}

func (m *Module) deleteItem(w http.ResponseWriter, r *http.Request) {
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
	var slot string
	if err := tx.QueryRow(`SELECT slot FROM sourcing_items WHERE id=?`, id).Scan(&slot); err != nil {
		replyError(w, err)
		return
	}
	mRows, err := tx.Query(`SELECT file FROM sourcing_item_media WHERE item_id=?`, id)
	if err != nil {
		replyError(w, err)
		return
	}
	var files []string
	for mRows.Next() {
		var f string
		if err := mRows.Scan(&f); err == nil {
			files = append(files, f)
		}
	}
	mRows.Close()
	if _, err := tx.Exec(`DELETE FROM sourcing_items WHERE id=?`, id); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.item.delete", "sourcing_item", id, core.Object{"slot": slot}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	for _, f := range files {
		m.removeMediaFileIfUnused(f)
	}
	core.WriteJSON(w, 200, core.Object{"ok": true, "summary": m.currentSummary()})
}

func (m *Module) currentSummary() BudgetSummary {
	st, err := loadSettings(m.DB)
	if err != nil {
		return BudgetSummary{}
	}
	items, err := loadItems(m.DB, "all", "", "", "", "", "")
	if err != nil {
		return BudgetSummary{}
	}
	sum := ComputeSummary(items, st)
	m.fillActivitySummary(&sum, items, st)
	return sum
}
