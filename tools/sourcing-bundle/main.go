package main

import (
	"archive/zip"
	"bufio"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
	"xstudio/internal/modules/sourcing"
)

func main() {
	dbPath := flag.String("db", "", "旧 sourcing.db 路径")
	uploadsDir := flag.String("uploads", "", "旧 uploads 目录路径")
	yamlPath := flag.String("yaml", "", "sources_cjk.yaml 路径")
	outPath := flag.String("out", "", "输出 bundle.zip 路径")
	workers := flag.Int("workers", min(6, max(2, runtime.NumCPU())), "并发 WebP 压缩数")
	flag.Parse()

	if *dbPath == "" || *uploadsDir == "" || *yamlPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "用法: go run ./tools/sourcing-bundle --db <sourcing.db> --uploads <uploads目录> --yaml <sources_cjk.yaml> --out <bundle.zip>")
		os.Exit(2)
	}
	manifest, err := buildBundle(*dbPath, *uploadsDir, *yamlPath, *outPath, *workers)
	if err != nil {
		fmt.Fprintf(os.Stderr, "打包失败：%v\n", err)
		os.Exit(1)
	}
	ratio := 0.0
	if manifest.OrigMediaBytes > 0 {
		ratio = float64(manifest.WebPMediaBytes) * 100 / float64(manifest.OrigMediaBytes)
	}
	fmt.Printf("打包完成：%s\n", *outPath)
	fmt.Printf("主推=%d 替补=%d 淘汰=%d P0=%d 商家报价=%d 链接=%d 图片=%d 备注=%d\n",
		manifest.MainCount, manifest.BackupCount, manifest.EliminatedCount,
		manifest.P0ActiveCount, manifest.SupplierQuotedCount,
		manifest.LinksCount, manifest.MediaCount, manifest.NotesCount)
	fmt.Printf("图片体积：%.2f MB -> %.2f MB (%.1f%%)\n",
		float64(manifest.OrigMediaBytes)/(1024*1024),
		float64(manifest.WebPMediaBytes)/(1024*1024),
		ratio)
}

func parseSourcesYAML(yamlPath string) (map[string]float64, []string, error) {
	f, err := os.Open(yamlPath)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	targets := map[string]float64{}
	var blacklist []string

	section := ""
	curCat := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		raw := sc.Text()
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " "))
		if indent == 0 {
			if strings.HasSuffix(trimmed, ":") {
				section = strings.TrimSuffix(trimmed, ":")
			} else {
				section = ""
			}
			curCat = ""
			continue
		}
		switch section {
		case "categories":
			if indent == 2 && strings.HasSuffix(trimmed, ":") {
				curCat = strings.TrimSuffix(trimmed, ":")
			} else if indent == 4 && curCat != "" && strings.HasPrefix(trimmed, "target_pool_share:") {
				valStr := strings.TrimSpace(strings.TrimPrefix(trimmed, "target_pool_share:"))
				v, err := strconv.ParseFloat(valStr, 64)
				if err != nil {
					return nil, nil, fmt.Errorf("解析品类占比 %s 失败：%w", curCat, err)
				}
				targets[curCat] = v
			}
		case "supplier_leak_blacklist":
			if strings.HasPrefix(trimmed, "- ") {
				w := strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
				w = strings.Trim(w, `"'`)
				if w != "" {
					blacklist = append(blacklist, w)
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	if len(targets) == 0 {
		return nil, nil, fmt.Errorf("yaml 未解析到 categories.*.target_pool_share")
	}
	total := 0.0
	for _, v := range targets {
		total += v
	}
	if math.Abs(total-1.0) > 0.01 {
		return nil, nil, fmt.Errorf("品类目标占比合计 %.4f != 1.0", total)
	}
	if len(blacklist) == 0 {
		return nil, nil, fmt.Errorf("yaml 未解析到 supplier_leak_blacklist")
	}
	return targets, blacklist, nil
}

type rawMediaRow struct {
	id        int64
	slot      string
	kind      string
	label     string
	filePath  string
	sortOrder int
	createdAt string
}

type encodedMedia struct {
	meta sourcing.BundleMedia
	data []byte
	err  error
}

func buildBundle(dbPath, uploadsDir, yamlPath, outPath string, workers int) (sourcing.BundleManifest, error) {
	targets, blacklist, err := parseSourcesYAML(yamlPath)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	absDB, err := filepath.Abs(dbPath)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	dsn := "file:" + filepath.ToSlash(absDB) + "?mode=ro&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	defer db.Close()

	var settings sourcing.BundleSettings
	err = db.QueryRow(`SELECT title, launch_date, budget_cap_cny, pkg_budget_cny, reserve_note, updated_at FROM app_settings WHERE id=1`).
		Scan(&settings.Title, &settings.LaunchDate, &settings.BudgetCapCNY, &settings.PkgBudgetCNY, &settings.ReserveNote, &settings.UpdatedAt)
	if err != nil {
		return sourcing.BundleManifest{}, fmt.Errorf("读取 app_settings：%w", err)
	}
	settings.CategoryTargets = targets
	settings.LeakBlacklist = blacklist

	items, err := readOldItems(db)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	links, err := readOldLinks(db)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	notes, err := readOldNotes(db)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	mediaRows, err := readOldMediaRows(db)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	inferLegacyCreatedAt(items, mediaRows, links, notes, settings.UpdatedAt)

	if workers < 1 {
		workers = 1
	}
	results := make([]encodedMedia, len(mediaRows))
	jobs := make(chan int, len(mediaRows))
	for i := range mediaRows {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				rm := mediaRows[idx]
				rel := strings.TrimPrefix(rm.filePath, "/media/")
				rel = strings.TrimLeft(rel, "/")
				srcPath := filepath.Join(uploadsDir, filepath.FromSlash(rel))
				raw, err := os.ReadFile(srcPath)
				if err != nil {
					results[idx].err = fmt.Errorf("读取图片 %d (%s)：%w", rm.id, srcPath, err)
					continue
				}
				webp, width, height, err := sourcing.EncodeWebP2K(raw)
				if err != nil {
					results[idx].err = fmt.Errorf("压缩图片 %d (%s)：%w", rm.id, srcPath, err)
					continue
				}
				sum := sha256.Sum256(webp)
				results[idx] = encodedMedia{
					data: webp,
					meta: sourcing.BundleMedia{
						LegacyID:  rm.id,
						Slot:      rm.slot,
						Kind:      rm.kind,
						Label:     rm.label,
						ZipEntry:  fmt.Sprintf("media/%d.webp", rm.id),
						OrigPath:  rm.filePath,
						OrigBytes: int64(len(raw)),
						WebPBytes: int64(len(webp)),
						Width:     width,
						Height:    height,
						SHA256:    hex.EncodeToString(sum[:]),
						SortOrder: rm.sortOrder,
						CreatedAt: rm.createdAt,
					},
				}
			}
		}()
	}
	wg.Wait()

	media := make([]sourcing.BundleMedia, 0, len(results))
	var origTotal, webpTotal int64
	for _, r := range results {
		if r.err != nil {
			return sourcing.BundleManifest{}, r.err
		}
		media = append(media, r.meta)
		origTotal += r.meta.OrigBytes
		webpTotal += r.meta.WebPBytes
	}

	manifest := sourcing.BundleManifest{
		LinksCount:     len(links),
		MediaCount:     len(media),
		NotesCount:     len(notes),
		OrigMediaBytes: origTotal,
		WebPMediaBytes: webpTotal,
		Items:          map[string]sourcing.ManifestItem{},
	}
	for _, it := range items {
		switch it.Pool {
		case "main":
			manifest.MainCount++
			if strings.HasPrefix(it.Priority, "P0") {
				manifest.P0ActiveCount++
			}
		case "backup":
			manifest.BackupCount++
			if strings.HasPrefix(it.Priority, "P0") {
				manifest.P0ActiveCount++
			}
		case "eliminated":
			manifest.EliminatedCount++
		}
		if it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil || strings.TrimSpace(it.SupplierNote) != "" {
			manifest.SupplierQuotedCount++
		}
		manifest.Items[it.Slot] = sourcing.ManifestItem{
			Slot:              it.Slot,
			Pool:              it.Pool,
			Status:            it.Status,
			Priority:          it.Priority,
			SupplierQuoteLow:  it.SupplierQuoteLow,
			SupplierQuoteHigh: it.SupplierQuoteHigh,
			SupplierNote:      it.SupplierNote,
			ActualQuoteLow:    it.ActualQuoteLow,
			ActualQuoteHigh:   it.ActualQuoteHigh,
		}
	}
	for _, ln := range links {
		mi := manifest.Items[ln.Slot]
		mi.LinksCount++
		manifest.Items[ln.Slot] = mi
	}
	for _, md := range media {
		mi := manifest.Items[md.Slot]
		mi.MediaCount++
		manifest.Items[md.Slot] = mi
	}
	for _, nl := range notes {
		mi := manifest.Items[nl.Slot]
		mi.NotesCount++
		manifest.Items[nl.Slot] = mi
	}

	doc := sourcing.BundleDoc{
		Version:   "sourcing-bundle-v1",
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Settings:  settings,
		Items:     items,
		Links:     links,
		Media:     media,
		Notes:     notes,
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return sourcing.BundleManifest{}, err
	}
	outFile, err := os.Create(outPath)
	if err != nil {
		return sourcing.BundleManifest{}, err
	}
	zw := zip.NewWriter(outFile)

	writeJSONEntry := func(name string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	}
	if err := writeJSONEntry("bundle.json", doc); err != nil {
		_ = zw.Close()
		_ = outFile.Close()
		return sourcing.BundleManifest{}, err
	}
	if err := writeJSONEntry("manifest.json", manifest); err != nil {
		_ = zw.Close()
		_ = outFile.Close()
		return sourcing.BundleManifest{}, err
	}
	for _, r := range results {
		// WebP 已压缩，用 Store 模式避免无意义的 CPU 消耗。
		hdr := &zip.FileHeader{Name: r.meta.ZipEntry, Method: zip.Store}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			_ = outFile.Close()
			return sourcing.BundleManifest{}, err
		}
		if _, err := w.Write(r.data); err != nil {
			_ = zw.Close()
			_ = outFile.Close()
			return sourcing.BundleManifest{}, err
		}
	}
	if err := zw.Close(); err != nil {
		_ = outFile.Close()
		return sourcing.BundleManifest{}, err
	}
	if err := outFile.Close(); err != nil {
		return sourcing.BundleManifest{}, err
	}
	return manifest, nil
}

func readOldItems(db *sql.DB) ([]sourcing.Item, error) {
	rows, err := db.Query(`SELECT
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
		competitors_json, xhs_metrics_json, xhs_crosscheck_json, priority_audit_json, updated_at
	FROM items ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取 items：%w", err)
	}
	defer rows.Close()
	var out []sourcing.Item
	for rows.Next() {
		var it sourcing.Item
		var aLow, aHigh, sLow, sHigh sql.NullFloat64
		var compJSON, xhsJSON, ccJSON, auditJSON string
		if err := rows.Scan(
			&it.Slot, &it.Pool, &it.Category, &it.SortOrd, &it.CNName, &it.OrigTitle, &it.Platform, &it.SourceID, &it.MergedID,
			&it.CraftMode, &it.Role, &it.MetalTone, &it.Priority, &it.PriorityOld, &it.PriorityNote, &it.Score10,
			&it.Status, &it.StallName, &it.StallContact,
			&it.SampleCostLow, &it.SampleCostHigh, &it.SampleCostMid, &it.BulkCostLow, &it.BulkCostHigh, &it.BulkCostMid,
			&it.QualityTierNotes, &aLow, &aHigh, &sLow, &sHigh, &it.SupplierNote, &it.SupplierUpdatedAt,
			&it.FreightCNY, &it.Qty,
			&it.RetailPrice, &it.FixedCost, &it.BidKeyword, &it.AdCostEst, &it.WxtMetric,
			&it.AsianFitNote, &it.ZhujiSpecs, &it.SupplierSpecs, &it.TitleTemplate, &it.ShootNote,
			&it.MatchLevel, &it.OpportunityCode, &it.RexiaoMinPrice, &it.RexiaoMaxSales, &it.EvidenceSummary,
			&it.ElimReason, &it.V3ReevalNote, &it.Notes,
			&compJSON, &xhsJSON, &ccJSON, &auditJSON, &it.UpdatedAt,
		); err != nil {
			return nil, err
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
		it.Competitors = []sourcing.Competitor{}
		if compJSON != "" {
			_ = json.Unmarshal([]byte(compJSON), &it.Competitors)
		}
		if xhsJSON != "" {
			var xm sourcing.XHSMetrics
			if json.Unmarshal([]byte(xhsJSON), &xm) == nil {
				it.XHSMetrics = &xm
			}
		}
		if ccJSON != "" {
			var cc sourcing.XHSCrosscheck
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
		it.CreatedAt = it.UpdatedAt
		out = append(out, it)
	}
	return out, rows.Err()
}

func readOldLinks(db *sql.DB) ([]sourcing.BundleLink, error) {
	rows, err := db.Query(`SELECT l.id, i.slot, l.label, l.url, l.kind, l.created_at FROM item_links l JOIN items i ON i.id = l.item_id ORDER BY l.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取 item_links：%w", err)
	}
	defer rows.Close()
	out := []sourcing.BundleLink{}
	for rows.Next() {
		var l sourcing.BundleLink
		if err := rows.Scan(&l.LegacyID, &l.Slot, &l.Label, &l.URL, &l.Kind, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func readOldNotes(db *sql.DB) ([]sourcing.BundleNote, error) {
	rows, err := db.Query(`SELECT n.id, i.slot, n.author, n.content, n.created_at FROM item_note_logs n JOIN items i ON i.id = n.item_id ORDER BY n.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取 item_note_logs：%w", err)
	}
	defer rows.Close()
	out := []sourcing.BundleNote{}
	for rows.Next() {
		var n sourcing.BundleNote
		if err := rows.Scan(&n.LegacyID, &n.Slot, &n.Author, &n.Content, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func readOldMediaRows(db *sql.DB) ([]rawMediaRow, error) {
	rows, err := db.Query(`SELECT m.id, i.slot, m.kind, m.label, m.file_path, m.sort_order, m.created_at FROM item_media m JOIN items i ON i.id = m.item_id ORDER BY m.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("读取 item_media：%w", err)
	}
	defer rows.Close()
	var out []rawMediaRow
	for rows.Next() {
		var rm rawMediaRow
		if err := rows.Scan(&rm.id, &rm.slot, &rm.kind, &rm.label, &rm.filePath, &rm.sortOrder, &rm.createdAt); err != nil {
			return nil, err
		}
		out = append(out, rm)
	}
	return out, rows.Err()
}

func parseBundleTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.Local
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.In(loc), true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return t, true
	}
	return time.Time{}, false
}

func earlierTime(a, b string) string {
	ta, okA := parseBundleTime(a)
	tb, okB := parseBundleTime(b)
	switch {
	case okA && okB:
		if ta.Before(tb) {
			return strings.TrimSpace(a)
		}
		return strings.TrimSpace(b)
	case okA:
		return strings.TrimSpace(a)
	case okB:
		return strings.TrimSpace(b)
	default:
		return ""
	}
}

// inferLegacyCreatedAt 从旧库 media/links/notes 最早创建时间推断款式真实入库时间，避免被 updated_at 覆写。
func inferLegacyCreatedAt(items []sourcing.Item, mediaRows []rawMediaRow, links []sourcing.BundleLink, notes []sourcing.BundleNote, settingsUpdatedAt string) {
	earliestBySlot := map[string]string{}
	record := func(slot, raw string) {
		if slot == "" || strings.TrimSpace(raw) == "" {
			return
		}
		if prev, ok := earliestBySlot[slot]; !ok {
			if _, valid := parseBundleTime(raw); valid {
				earliestBySlot[slot] = strings.TrimSpace(raw)
			}
		} else {
			if picked := earlierTime(prev, raw); picked != "" {
				earliestBySlot[slot] = picked
			}
		}
	}
	for _, m := range mediaRows {
		record(m.slot, m.createdAt)
	}
	for _, l := range links {
		record(l.Slot, l.CreatedAt)
	}
	for _, n := range notes {
		record(n.Slot, n.CreatedAt)
	}
	for i := range items {
		slot := items[i].Slot
		var picked string
		if child, ok := earliestBySlot[slot]; ok {
			picked = earlierTime(child, items[i].UpdatedAt)
		} else {
			picked = earlierTime(settingsUpdatedAt, items[i].UpdatedAt)
		}
		if picked != "" {
			items[i].CreatedAt = picked
		}
	}
}
