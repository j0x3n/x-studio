package sourcing

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"xstudio/internal/core"
)

const (
	maxBundleZipBytes     int64 = 256 << 20
	maxBundleExtractBytes int64 = 512 << 20
	maxBundleFiles              = 5000
	maxSelectionJSONBytes int64 = 20 << 20
)

// BundleSettings 对应旧库 app_settings + sources_cjk.yaml 初始化配置。
type BundleSettings struct {
	Title           string             `json:"title"`
	LaunchDate      string             `json:"launch_date"`
	BudgetCapCNY    float64            `json:"budget_cap_cny"`
	PkgBudgetCNY    float64            `json:"pkg_budget_cny"`
	ReserveNote     string             `json:"reserve_note"`
	CategoryTargets map[string]float64 `json:"category_targets"`
	LeakBlacklist   []string           `json:"leak_blacklist"`
	UpdatedAt       string             `json:"updated_at"`
}

type BundleLink struct {
	LegacyID  int64  `json:"legacy_id"`
	Slot      string `json:"slot"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	Kind      string `json:"kind"`
	CreatedAt string `json:"created_at"`
}

type BundleMedia struct {
	LegacyID  int64  `json:"legacy_id"`
	Slot      string `json:"slot"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	ZipEntry  string `json:"zip_entry"`
	OrigPath  string `json:"orig_path"`
	OrigBytes int64  `json:"orig_bytes"`
	WebPBytes int64  `json:"webp_bytes"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SHA256    string `json:"sha256"`
	SortOrder int    `json:"sort_order"`
	CreatedAt string `json:"created_at"`
}

type BundleNote struct {
	LegacyID  int64  `json:"legacy_id"`
	Slot      string `json:"slot"`
	Author    string `json:"author"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

type BundleDoc struct {
	Version   string         `json:"version"`
	CreatedAt string         `json:"created_at"`
	Settings  BundleSettings `json:"settings"`
	Items     []Item         `json:"items"`
	Links     []BundleLink   `json:"links"`
	Media     []BundleMedia  `json:"media"`
	Notes     []BundleNote   `json:"notes"`
}

type ManifestItem struct {
	Slot              string   `json:"slot"`
	Pool              string   `json:"pool"`
	Status            string   `json:"status"`
	Priority          string   `json:"priority"`
	SupplierQuoteLow  *float64 `json:"supplier_quote_low"`
	SupplierQuoteHigh *float64 `json:"supplier_quote_high"`
	SupplierNote      string   `json:"supplier_note"`
	ActualQuoteLow    *float64 `json:"actual_quote_low"`
	ActualQuoteHigh   *float64 `json:"actual_quote_high"`
	LinksCount        int      `json:"links_count"`
	MediaCount        int      `json:"media_count"`
	NotesCount        int      `json:"notes_count"`
}

type BundleManifest struct {
	MainCount           int                     `json:"main_count"`
	BackupCount         int                     `json:"backup_count"`
	EliminatedCount     int                     `json:"eliminated_count"`
	P0ActiveCount       int                     `json:"p0_active_count"`
	SupplierQuotedCount int                     `json:"supplier_quoted_count"`
	LinksCount          int                     `json:"links_count"`
	MediaCount          int                     `json:"media_count"`
	NotesCount          int                     `json:"notes_count"`
	OrigMediaBytes      int64                   `json:"orig_media_bytes"`
	WebPMediaBytes      int64                   `json:"webp_media_bytes"`
	Items               map[string]ManifestItem `json:"items"`
}

type BundleImportReport struct {
	ItemsInserted   int      `json:"items_inserted"`
	ItemsUpdated    int      `json:"items_updated"`
	ItemsSkipped    int      `json:"items_skipped"`
	LinksInserted   int      `json:"links_inserted"`
	MediaInserted   int      `json:"media_inserted"`
	NotesInserted   int      `json:"notes_inserted"`
	QuoteLogsAdded  int      `json:"quote_logs_added"`
	MainCount       int      `json:"main_count"`
	BackupCount     int      `json:"backup_count"`
	EliminatedCount int      `json:"eliminated_count"`
	P0ActiveCount   int      `json:"p0_active_count"`
	SupplierQuoted  int      `json:"supplier_quoted"`
	LinksCount      int      `json:"links_count"`
	MediaCount      int      `json:"media_count"`
	NotesCount      int      `json:"notes_count"`
	Reconciled      bool     `json:"reconciled"`
	Diffs           []string `json:"diffs,omitempty"`
}

func (m *Module) importBundle(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBundleZipBytes+(1<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
		core.Fail(w, 413, "迁移包过大或表单格式不正确")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, _, err := r.FormFile("file")
	if err != nil {
		core.Fail(w, 400, "请通过 file 字段上传迁移包 zip")
		return
	}
	defer file.Close()
	tmp, err := os.CreateTemp("", "sourcing-bundle-*.zip")
	if err != nil {
		replyError(w, err)
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	n, err := io.Copy(tmp, io.LimitReader(file, maxBundleZipBytes+1))
	cerr := tmp.Close()
	if err != nil {
		core.Fail(w, 400, "读取迁移包失败")
		return
	}
	if cerr != nil {
		replyError(w, cerr)
		return
	}
	if n > maxBundleZipBytes {
		core.Fail(w, 413, "迁移包超过 256 MB 上限")
		return
	}
	report, status, err := m.ImportBundleFile(tmpPath, r)
	if err != nil {
		if status == 422 {
			core.WriteJSON(w, 422, core.Object{"error": err.Error(), "report": report})
			return
		}
		if status >= 400 {
			core.Fail(w, status, err.Error())
			return
		}
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, report)
}

func isSafeZipName(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, ":") {
		return false
	}
	cleaned := path.Clean(name)
	return cleaned == name && cleaned != "." && cleaned != ".." && !strings.HasPrefix(cleaned, "../")
}

func readZipFileLimited(zf *zip.File, limit int64) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("压缩包内文件 %s 超过大小上限", zf.Name)
	}
	return data, nil
}

// ImportBundleFile 在单事务内幂等导入迁移包并与 manifest 逐项对账；任意不符整体回滚并清理新写文件。
func (m *Module) ImportBundleFile(zipPath string, r *http.Request) (BundleImportReport, int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return BundleImportReport{}, 400, fmt.Errorf("无法打开迁移包 zip：%w", err)
	}
	defer zr.Close()
	if len(zr.File) > maxBundleFiles {
		return BundleImportReport{}, 400, fmt.Errorf("迁移包文件数超过 %d 上限", maxBundleFiles)
	}
	entries := map[string]*zip.File{}
	var totalUncomp int64
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if !isSafeZipName(zf.Name) {
			return BundleImportReport{}, 400, fmt.Errorf("迁移包包含非法路径：%s", zf.Name)
		}
		totalUncomp += int64(zf.UncompressedSize64)
		if totalUncomp > maxBundleExtractBytes {
			return BundleImportReport{}, 400, fmt.Errorf("迁移包解压总大小超过上限")
		}
		entries[zf.Name] = zf
	}
	bundleZF, ok := entries["bundle.json"]
	if !ok {
		return BundleImportReport{}, 400, fmt.Errorf("迁移包缺少 bundle.json")
	}
	manifestZF, ok := entries["manifest.json"]
	if !ok {
		return BundleImportReport{}, 400, fmt.Errorf("迁移包缺少 manifest.json")
	}
	bundleBytes, err := readZipFileLimited(bundleZF, 64<<20)
	if err != nil {
		return BundleImportReport{}, 400, err
	}
	manifestBytes, err := readZipFileLimited(manifestZF, 16<<20)
	if err != nil {
		return BundleImportReport{}, 400, err
	}
	var doc BundleDoc
	if err := json.Unmarshal(bundleBytes, &doc); err != nil {
		return BundleImportReport{}, 400, fmt.Errorf("解析 bundle.json 失败：%w", err)
	}
	var manifest BundleManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return BundleImportReport{}, 400, fmt.Errorf("解析 manifest.json 失败：%w", err)
	}

	tx, err := m.DB.Begin()
	if err != nil {
		return BundleImportReport{}, 500, err
	}
	defer tx.Rollback()

	var writtenFiles []string
	cleanupWritten := func() {
		for _, rel := range writtenFiles {
			_ = os.Remove(filepath.Join(m.mediaRoot(), filepath.FromSlash(rel)))
		}
	}

	var existingItems int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_items`).Scan(&existingItems); err != nil {
		return BundleImportReport{}, 500, err
	}
	if err := applyBundleSettings(tx, doc.Settings, existingItems == 0); err != nil {
		return BundleImportReport{}, 500, err
	}

	var report BundleImportReport
	slotToID := map[string]int64{}

	for _, in := range doc.Items {
		in.Slot = strings.TrimSpace(in.Slot)
		if in.Slot == "" {
			return report, 400, fmt.Errorf("迁移包存在空 slot 记录")
		}
		if !validPool(in.Pool) {
			return report, 400, fmt.Errorf("槽位 %s 的 pool 无效：%s", in.Slot, in.Pool)
		}
		if !validStatus(in.Status) {
			return report, 400, fmt.Errorf("槽位 %s 的 status 无效：%s", in.Slot, in.Status)
		}
		if in.Qty <= 0 {
			in.Qty = 1
		}
		if in.FixedCost <= 0 {
			in.FixedCost = 9
		}
		if in.SampleCostMid <= 0 && (in.SampleCostLow > 0 || in.SampleCostHigh > 0) {
			in.SampleCostMid = (in.SampleCostLow + in.SampleCostHigh) / 2
		}
		if in.BulkCostMid <= 0 && (in.BulkCostLow > 0 || in.BulkCostHigh > 0) {
			in.BulkCostMid = (in.BulkCostLow + in.BulkCostHigh) / 2
		}
		if strings.TrimSpace(in.SupplierSpecs) == "" {
			in.SupplierSpecs = sanitizeSupplierSpecs(in.ZhujiSpecs)
		}
		if in.CreatedAt == "" {
			in.CreatedAt = in.UpdatedAt
		}
		if in.UpdatedAt == "" {
			in.UpdatedAt = core.Now()
		}

		var curID int64
		var curUpdated, curSupUpdated string
		err := tx.QueryRow(`SELECT id, updated_at, supplier_updated_at FROM sourcing_items WHERE slot=?`, in.Slot).Scan(&curID, &curUpdated, &curSupUpdated)
		if err == sql.ErrNoRows {
			newID, err := insertItemTx(tx, in.Slot, in)
			if err != nil {
				return report, 500, fmt.Errorf("插入槽位 %s 失败：%w", in.Slot, err)
			}
			slotToID[in.Slot] = newID
			report.ItemsInserted++
			if hasSupplierData(in.SupplierQuoteLow, in.SupplierQuoteHigh, in.SupplierNote) {
				if err := insertInitialQuoteLog(tx, newID, in); err != nil {
					return report, 500, err
				}
				report.QuoteLogsAdded++
			}
			continue
		}
		if err != nil {
			return report, 500, err
		}
		slotToID[in.Slot] = curID

		inNewer := isTimeNewer(in.UpdatedAt, curUpdated)
		supNewer := isTimeNewer(in.SupplierUpdatedAt, curSupUpdated)
		if !inNewer && !supNewer {
			report.ItemsSkipped++
			continue
		}
		if err := mergeNewerBundleItem(tx, curID, in, inNewer, supNewer); err != nil {
			return report, 500, fmt.Errorf("增量更新槽位 %s 失败：%w", in.Slot, err)
		}
		report.ItemsUpdated++
		if supNewer && hasSupplierData(in.SupplierQuoteLow, in.SupplierQuoteHigh, in.SupplierNote) {
			logAt := in.SupplierUpdatedAt
			if logAt == "" {
				logAt = core.Now()
			}
			if _, err := tx.Exec(`INSERT INTO sourcing_quote_log(item_id, slot, quote_low, quote_high, note, ip, user_agent, created_at) VALUES(?,?,?,?,?,?,?,?)`,
				curID, in.Slot, nullFloatPtr(in.SupplierQuoteLow), nullFloatPtr(in.SupplierQuoteHigh), in.SupplierNote, "import", "sourcing-bundle", logAt); err != nil {
				return report, 500, err
			}
			report.QuoteLogsAdded++
		}
	}

	for _, ln := range doc.Links {
		itemID, ok := slotToID[ln.Slot]
		if !ok {
			return report, 400, fmt.Errorf("链接引用未知槽位：%s", ln.Slot)
		}
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_item_links WHERE item_id=? AND legacy_id=?`, itemID, ln.LegacyID).Scan(&exists); err != nil {
			return report, 500, err
		}
		if exists > 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO sourcing_item_links(item_id, legacy_id, label, url, kind, created_at) VALUES(?,?,?,?,?,?)`,
			itemID, ln.LegacyID, ln.Label, ln.URL, ln.Kind, ln.CreatedAt); err != nil {
			return report, 500, err
		}
		report.LinksInserted++
	}

	for _, md := range doc.Media {
		itemID, ok := slotToID[md.Slot]
		if !ok {
			return report, 400, fmt.Errorf("图片引用未知槽位：%s", md.Slot)
		}
		if !validMediaKinds[md.Kind] {
			return report, 400, fmt.Errorf("图片类型无效：%s", md.Kind)
		}
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_item_media WHERE item_id=? AND legacy_id=?`, itemID, md.LegacyID).Scan(&exists); err != nil {
			return report, 500, err
		}
		if exists > 0 {
			continue
		}
		zf, ok := entries[md.ZipEntry]
		if !ok {
			cleanupWritten()
			return report, 400, fmt.Errorf("迁移包缺少图片文件：%s", md.ZipEntry)
		}
		data, err := readZipFileLimited(zf, 32<<20)
		if err != nil {
			cleanupWritten()
			return report, 400, err
		}
		if !isValidWebP(data) {
			cleanupWritten()
			return report, 400, fmt.Errorf("迁移包图片 %s 不是有效的 WebP 文件", md.ZipEntry)
		}
		if md.SHA256 != "" {
			sum := sha256.Sum256(data)
			if hex.EncodeToString(sum[:]) != strings.ToLower(md.SHA256) {
				cleanupWritten()
				return report, 422, fmt.Errorf("迁移包图片 %s 校验和不一致", md.ZipEntry)
			}
		}
		hexName, err := randomHex16()
		if err != nil {
			cleanupWritten()
			return report, 500, err
		}
		relFile := fmt.Sprintf("items/%d/%s.webp", itemID, hexName)
		if err := m.writeWebPFile(relFile, data); err != nil {
			cleanupWritten()
			return report, 500, err
		}
		writtenFiles = append(writtenFiles, relFile)
		var dhash, ahash string
		if md.Kind == "prototype" || md.Kind == "extra" || md.Kind == "stall_photo" {
			dhash, ahash, _ = ComputePerceptualHashesFromBytes(data)
		}
		tmpShare := "tmp-" + hexName
		res, err := tx.Exec(`
INSERT INTO sourcing_item_media(item_id, legacy_id, kind, label, file, share_name, dhash, ahash, width, height, sort_order, created_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			itemID, md.LegacyID, md.Kind, md.Label, relFile, tmpShare, dhash, ahash, md.Width, md.Height, md.SortOrder, md.CreatedAt)
		if err != nil {
			cleanupWritten()
			return report, 500, err
		}
		mediaID, _ := res.LastInsertId()
		shareName := ShareNameForMedia(m.Cfg.SessionSecret, mediaID)
		if _, err := tx.Exec(`UPDATE sourcing_item_media SET share_name=? WHERE id=?`, shareName, mediaID); err != nil {
			cleanupWritten()
			return report, 500, err
		}
		report.MediaInserted++
	}

	for _, nl := range doc.Notes {
		itemID, ok := slotToID[nl.Slot]
		if !ok {
			return report, 400, fmt.Errorf("备注引用未知槽位：%s", nl.Slot)
		}
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_item_notes WHERE item_id=? AND legacy_id=?`, itemID, nl.LegacyID).Scan(&exists); err != nil {
			return report, 500, err
		}
		if exists > 0 {
			continue
		}
		author := strings.TrimSpace(nl.Author)
		if author == "" {
			author = "我"
		}
		if _, err := tx.Exec(`INSERT INTO sourcing_item_notes(item_id, legacy_id, user_id, author, content, created_at) VALUES(?,?,NULL,?,?,?)`,
			itemID, nl.LegacyID, author, nl.Content, nl.CreatedAt); err != nil {
			cleanupWritten()
			return report, 500, err
		}
		report.NotesInserted++
	}

	// 事务内逐项对账：任一不符则整体回滚并删除本次写入的文件。
	diffs, err := reconcileManifest(tx, manifest, &report)
	if err != nil {
		cleanupWritten()
		return report, 500, err
	}
	if len(diffs) > 0 {
		report.Reconciled = false
		report.Diffs = diffs
		cleanupWritten()
		return report, 422, fmt.Errorf("迁移对账发现 %d 项差异，已整体回滚", len(diffs))
	}
	report.Reconciled = true
	if r != nil {
		if err := core.AuditTx(tx, r, "sourcing.import.bundle", "sourcing_settings", 1, core.Object{
			"inserted": report.ItemsInserted,
			"updated":  report.ItemsUpdated,
			"skipped":  report.ItemsSkipped,
			"media":    report.MediaInserted,
		}); err != nil {
			cleanupWritten()
			return report, 500, err
		}
	}
	if err := tx.Commit(); err != nil {
		cleanupWritten()
		return report, 500, err
	}
	return report, 200, nil
}

func applyBundleSettings(tx dbx, in BundleSettings, isFirstImport bool) error {
	cur, err := loadSettings(tx)
	if err != nil {
		return err
	}
	if isFirstImport {
		if strings.TrimSpace(in.Title) != "" {
			cur.Title = strings.TrimSpace(in.Title)
		}
		if strings.TrimSpace(in.LaunchDate) != "" {
			cur.LaunchDate = strings.TrimSpace(in.LaunchDate)
		}
		if in.BudgetCapCNY > 0 {
			cur.BudgetCapCNY = in.BudgetCapCNY
		}
		if in.PkgBudgetCNY >= 0 {
			cur.PkgBudgetCNY = in.PkgBudgetCNY
		}
		if in.ReserveNote != "" {
			cur.ReserveNote = in.ReserveNote
		}
		if len(in.CategoryTargets) > 0 {
			cur.CategoryTargets = in.CategoryTargets
		}
		if len(in.LeakBlacklist) > 0 {
			cur.LeakBlacklist = in.LeakBlacklist
		}
	} else {
		if len(cur.CategoryTargets) == 0 && len(in.CategoryTargets) > 0 {
			cur.CategoryTargets = in.CategoryTargets
		}
		if len(cur.LeakBlacklist) == 0 && len(in.LeakBlacklist) > 0 {
			cur.LeakBlacklist = in.LeakBlacklist
		}
	}
	if in.UpdatedAt != "" && isFirstImport {
		cur.UpdatedAt = in.UpdatedAt
	}
	_, err = tx.Exec(`
UPDATE sourcing_settings SET
	title=?, launch_date=?, budget_cap_cny=?, pkg_budget_cny=?, reserve_note=?,
	category_targets=?, leak_blacklist=?, updated_at=?
WHERE id=1`,
		cur.Title, cur.LaunchDate, cur.BudgetCapCNY, cur.PkgBudgetCNY, cur.ReserveNote,
		core.JS(cur.CategoryTargets), core.JS(cur.LeakBlacklist), cur.UpdatedAt)
	return err
}

func hasSupplierData(lo, hi *float64, note string) bool {
	return lo != nil || hi != nil || strings.TrimSpace(note) != ""
}

func insertInitialQuoteLog(tx dbx, itemID int64, in Item) error {
	var cnt int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sourcing_quote_log WHERE item_id=?`, itemID).Scan(&cnt); err != nil {
		return err
	}
	if cnt > 0 {
		return nil
	}
	logAt := in.SupplierUpdatedAt
	if logAt == "" {
		logAt = in.UpdatedAt
	}
	if logAt == "" {
		logAt = core.Now()
	}
	_, err := tx.Exec(`
INSERT INTO sourcing_quote_log(item_id, slot, quote_low, quote_high, note, ip, user_agent, created_at)
VALUES(?,?,?,?,?,?,?,?)`,
		itemID, in.Slot, nullFloatPtr(in.SupplierQuoteLow), nullFloatPtr(in.SupplierQuoteHigh), in.SupplierNote, "migration", "sourcing-bundle", logAt)
	return err
}

func isTimeNewer(candidate, existing string) bool {
	candidate = strings.TrimSpace(candidate)
	existing = strings.TrimSpace(existing)
	if candidate == "" {
		return false
	}
	if existing == "" {
		return true
	}
	ct, ce := parseAnyTime(candidate)
	et, ee := parseAnyTime(existing)
	if ce == nil && ee == nil {
		return ct.After(et)
	}
	return candidate > existing
}

func parseAnyTime(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("无法解析时间：%s", s)
}

func mergeNewerBundleItem(tx dbx, id int64, in Item, inNewer, supNewer bool) error {
	if inNewer {
		compB, _ := json.Marshal(in.Competitors)
		if in.Competitors == nil {
			compB = []byte("[]")
		}
		xhsS, ccS, auS := "", "", ""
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
		if _, err := tx.Exec(`
UPDATE sourcing_items SET
	pool=?, category=?, sort_ord=?, cn_name=?, orig_title=?, platform=?, source_id=?, merged_id=?,
	craft_mode=?, role=?, metal_tone=?, priority=?, priority_old=?, priority_note=?, score_10=?,
	status=?, stall_name=?, stall_contact=?,
	sample_cost_low=?, sample_cost_high=?, sample_cost_mid=?,
	bulk_cost_low=?, bulk_cost_high=?, bulk_cost_mid=?,
	quality_tier_notes=?, actual_quote_low=?, actual_quote_high=?,
	freight_cny=?, qty=?,
	retail_price=?, fixed_cost=?, bid_keyword=?, ad_cost_est=?, wxt_metric=?,
	asian_fit_note=?, zhuji_specs=?, supplier_specs=?, title_template=?, shoot_note=?,
	match_level=?, opportunity_code=?, rexiao_min_price=?, rexiao_max_sales=?, evidence_summary=?,
	elim_reason=?, v3_reeval_note=?, notes=?,
	competitors_json=?, xhs_metrics_json=?, xhs_crosscheck_json=?, priority_audit_json=?,
	updated_at=?
WHERE id=?`,
			in.Pool, in.Category, in.SortOrd, in.CNName, in.OrigTitle, in.Platform, in.SourceID, in.MergedID,
			in.CraftMode, in.Role, in.MetalTone, in.Priority, in.PriorityOld, in.PriorityNote, in.Score10,
			in.Status, in.StallName, in.StallContact,
			in.SampleCostLow, in.SampleCostHigh, in.SampleCostMid,
			in.BulkCostLow, in.BulkCostHigh, in.BulkCostMid,
			in.QualityTierNotes, nullFloatPtr(in.ActualQuoteLow), nullFloatPtr(in.ActualQuoteHigh),
			in.FreightCNY, in.Qty,
			in.RetailPrice, in.FixedCost, in.BidKeyword, in.AdCostEst, in.WxtMetric,
			in.AsianFitNote, in.ZhujiSpecs, in.SupplierSpecs, in.TitleTemplate, in.ShootNote,
			in.MatchLevel, in.OpportunityCode, in.RexiaoMinPrice, in.RexiaoMaxSales, in.EvidenceSummary,
			in.ElimReason, in.V3ReevalNote, in.Notes,
			string(compB), xhsS, ccS, auS,
			in.UpdatedAt, id); err != nil {
			return err
		}
	}
	if supNewer {
		if _, err := tx.Exec(`
UPDATE sourcing_items SET
	supplier_quote_low=?, supplier_quote_high=?, supplier_note=?, supplier_updated_at=?
WHERE id=?`,
			nullFloatPtr(in.SupplierQuoteLow), nullFloatPtr(in.SupplierQuoteHigh), in.SupplierNote, in.SupplierUpdatedAt, id); err != nil {
			return err
		}
	}
	return nil
}

func reconcileManifest(tx dbx, manifest BundleManifest, report *BundleImportReport) ([]string, error) {
	items, err := loadItems(tx, "all", "", "", "", "", "")
	if err != nil {
		return nil, err
	}
	var diffs []string
	bySlot := map[string]Item{}
	var linksTotal, mediaTotal, notesTotal, sqTotal int
	for _, it := range items {
		bySlot[it.Slot] = it
		switch it.Pool {
		case "main":
			report.MainCount++
			if strings.HasPrefix(it.Priority, "P0") {
				report.P0ActiveCount++
			}
		case "backup":
			report.BackupCount++
			if strings.HasPrefix(it.Priority, "P0") {
				report.P0ActiveCount++
			}
		case "eliminated":
			report.EliminatedCount++
		}
		if hasSupplierData(it.SupplierQuoteLow, it.SupplierQuoteHigh, it.SupplierNote) {
			sqTotal++
		}
		linksTotal += len(it.Links)
		mediaTotal += len(it.Media)
		notesTotal += it.NoteCount
	}
	report.SupplierQuoted = sqTotal
	report.LinksCount = linksTotal
	report.MediaCount = mediaTotal
	report.NotesCount = notesTotal

	if report.MainCount != manifest.MainCount {
		diffs = append(diffs, fmt.Sprintf("main_count: 实际 %d != 清单 %d", report.MainCount, manifest.MainCount))
	}
	if report.BackupCount != manifest.BackupCount {
		diffs = append(diffs, fmt.Sprintf("backup_count: 实际 %d != 清单 %d", report.BackupCount, manifest.BackupCount))
	}
	if report.EliminatedCount != manifest.EliminatedCount {
		diffs = append(diffs, fmt.Sprintf("eliminated_count: 实际 %d != 清单 %d", report.EliminatedCount, manifest.EliminatedCount))
	}
	if report.P0ActiveCount != manifest.P0ActiveCount {
		diffs = append(diffs, fmt.Sprintf("p0_active_count: 实际 %d != 清单 %d", report.P0ActiveCount, manifest.P0ActiveCount))
	}
	if manifest.SupplierQuotedCount > 0 && sqTotal < manifest.SupplierQuotedCount {
		diffs = append(diffs, fmt.Sprintf("supplier_quoted_count: 实际 %d < 清单 %d", sqTotal, manifest.SupplierQuotedCount))
	}
	if linksTotal < manifest.LinksCount {
		diffs = append(diffs, fmt.Sprintf("links_count: 实际 %d < 清单 %d", linksTotal, manifest.LinksCount))
	}
	if mediaTotal < manifest.MediaCount {
		diffs = append(diffs, fmt.Sprintf("media_count: 实际 %d < 清单 %d", mediaTotal, manifest.MediaCount))
	}
	if notesTotal < manifest.NotesCount {
		diffs = append(diffs, fmt.Sprintf("notes_count: 实际 %d < 清单 %d", notesTotal, manifest.NotesCount))
	}

	for slot, want := range manifest.Items {
		got, ok := bySlot[slot]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("slot %s 缺失", slot))
			continue
		}
		if got.Pool != want.Pool {
			diffs = append(diffs, fmt.Sprintf("slot %s pool: 实际 %s != 清单 %s", slot, got.Pool, want.Pool))
		}
		if len(got.Links) < want.LinksCount {
			diffs = append(diffs, fmt.Sprintf("slot %s links: 实际 %d < 清单 %d", slot, len(got.Links), want.LinksCount))
		}
		if len(got.Media) < want.MediaCount {
			diffs = append(diffs, fmt.Sprintf("slot %s media: 实际 %d < 清单 %d", slot, len(got.Media), want.MediaCount))
		}
		if got.NoteCount < want.NotesCount {
			diffs = append(diffs, fmt.Sprintf("slot %s notes: 实际 %d < 清单 %d", slot, got.NoteCount, want.NotesCount))
		}
		// 若库里没有更新过商家报价（同包导入或首次导入），要求报价字段完全一致。
		if !optFloatEqual(got.SupplierQuoteLow, want.SupplierQuoteLow) || !optFloatEqual(got.SupplierQuoteHigh, want.SupplierQuoteHigh) || got.SupplierNote != want.SupplierNote {
			// 允许增量包之外的库中已有更新报价存在，仅在清单有报价而库内丢失时报错。
			if want.SupplierQuoteLow != nil && got.SupplierQuoteLow == nil {
				diffs = append(diffs, fmt.Sprintf("slot %s supplier_quote_low 丢失", slot))
			}
			if want.SupplierQuoteHigh != nil && got.SupplierQuoteHigh == nil {
				diffs = append(diffs, fmt.Sprintf("slot %s supplier_quote_high 丢失", slot))
			}
			if want.SupplierNote != "" && got.SupplierNote == "" {
				diffs = append(diffs, fmt.Sprintf("slot %s supplier_note 丢失", slot))
			}
		}
		if want.ActualQuoteLow != nil && got.ActualQuoteLow == nil {
			diffs = append(diffs, fmt.Sprintf("slot %s actual_quote_low 丢失", slot))
		}
		if want.ActualQuoteHigh != nil && got.ActualQuoteHigh == nil {
			diffs = append(diffs, fmt.Sprintf("slot %s actual_quote_high 丢失", slot))
		}
		if got.Status != want.Status && got.Status == "pending" && want.Status != "pending" {
			diffs = append(diffs, fmt.Sprintf("slot %s status 回退: 实际 %s != 清单 %s", slot, got.Status, want.Status))
		}
	}
	return diffs, nil
}

func optFloatEqual(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// SelectionImportResult 为选品 JSON（SSOT）导入汇总。
type SelectionImportResult struct {
	MainImported       int `json:"main_imported"`
	BackupImported     int `json:"backup_imported"`
	EliminatedImported int `json:"eliminated_imported"`
	UpdatedExisting    int `json:"updated_existing"`
}

func (m *Module) importSelection(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxSelectionJSONBytes+1))
	if err != nil {
		core.Fail(w, 400, "读取 JSON 失败")
		return
	}
	if int64(len(raw)) > maxSelectionJSONBytes {
		core.Fail(w, 413, "选品 JSON 超过 20 MB 上限")
		return
	}
	res, err := m.ImportSelectionJSON(raw, r)
	if err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, res)
}

// ImportSelectionJSON 按 slot 幂等导入研究字段，绝不覆盖人工录入的报价、状态、档口、备注与实拍图。
func (m *Module) ImportSelectionJSON(raw []byte, r *http.Request) (SelectionImportResult, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return SelectionImportResult{}, bad(400, "无效的选品 JSON")
	}
	tx, err := m.DB.Begin()
	if err != nil {
		return SelectionImportResult{}, err
	}
	defer tx.Rollback()

	var res SelectionImportResult
	importList := func(rawList any, pool string, startOrder int) error {
		arr, ok := rawList.([]any)
		if !ok {
			return nil
		}
		for i, entry := range arr {
			em, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			slot := firstNonEmpty(str(em, "slot"), str(em, "id"), fmt.Sprintf("%s-%d", pool, i+1))
			if pool == "eliminated" && !strings.HasPrefix(slot, "ELIM-") {
				slot = "ELIM-" + slot
			}
			cnName := firstNonEmpty(str(em, "cn_name"), str(em, "name"), slot)
			cat := firstNonEmpty(str(em, "category"), str(em, "cat"), "项链")
			sortOrd := startOrder + i
			if ord := intVal(em, "order"); ord > 0 {
				sortOrd = ord
			}
			sLow := firstPos(numVal(em, "sample_cost_low"), numVal(em, "est_cost_low"))
			sHigh := firstPos(numVal(em, "sample_cost_high"), numVal(em, "est_cost_high"), sLow)
			sMid := firstPos(numVal(em, "sample_cost_mid"), (sLow+sHigh)/2)
			bLow := firstPos(numVal(em, "bulk_cost_low"), numVal(em, "est_cost_low"))
			bHigh := firstPos(numVal(em, "bulk_cost_high"), numVal(em, "est_cost_high"), bLow)
			bMid := firstPos(numVal(em, "bulk_cost_mid"), (bLow+bHigh)/2)

			var comps []Competitor
			if rc, ok := em["pailitao_competitors"].([]any); ok {
				b, _ := json.Marshal(rc)
				_ = json.Unmarshal(b, &comps)
			} else if rc, ok := em["competitors"].([]any); ok {
				b, _ := json.Marshal(rc)
				_ = json.Unmarshal(b, &comps)
			}
			var xhs *XHSMetrics
			if str(em, "platform") == "小红书" || strings.Contains(str(em, "source_url"), "xiaohongshu.com") {
				xm := &XHSMetrics{
					URL:            str(em, "source_url"),
					PublishDate:    str(em, "xhs_publish_date"),
					CheckedOn:      str(em, "xhs_checked_on"),
					CommentSamples: strSlice(em, "xhs_comment_samples"),
				}
				if v, ok := optInt(em, "likes"); ok {
					xm.Likes = &v
				}
				if v, ok := optInt(em, "xhs_collects"); ok {
					xm.Collects = &v
				}
				if v, ok := optInt(em, "xhs_comments"); ok {
					xm.Comments = &v
				}
				if v, ok := optInt(em, "xhs_buy_intent_comments"); ok {
					xm.BuyIntentComments = &v
				}
				if v, ok := optInt(em, "xhs_comments_inspected"); ok {
					xm.CommentsInspected = &v
				}
				if b, ok := em["xhs_is_merchant"].(bool); ok {
					xm.IsMerchant = &b
				}
				xhs = xm
			}
			var cc *XHSCrosscheck
			if rcc, ok := em["xhs_crosscheck"].(map[string]any); ok {
				b, _ := json.Marshal(rcc)
				var tmp XHSCrosscheck
				if json.Unmarshal(b, &tmp) == nil {
					cc = &tmp
				}
			}
			var pAudit map[string]any
			if ra, ok := em["priority_audit"].(map[string]any); ok {
				pAudit = ra
			}
			zhujiSpecs := str(em, "zhuji_specs")
			supSpecs := str(em, "supplier_specs")
			if supSpecs == "" {
				supSpecs = sanitizeSupplierSpecs(zhujiSpecs)
			}
			now := core.Now()
			it := Item{
				Slot:             slot,
				Pool:             pool,
				Category:         cat,
				SortOrd:          sortOrd,
				CNName:           cnName,
				OrigTitle:        str(em, "orig_title"),
				Platform:         str(em, "platform"),
				SourceID:         str(em, "source_id"),
				MergedID:         str(em, "merged_id"),
				CraftMode:        str(em, "craft_mode"),
				Role:             str(em, "role"),
				MetalTone:        str(em, "metal_tone"),
				Priority:         firstNonEmpty(str(em, "priority"), "P1 待定"),
				PriorityOld:      str(em, "priority_old"),
				PriorityNote:     str(em, "priority_reason"),
				Score10:          numVal(em, "score_10"),
				Status:           "pending",
				SampleCostLow:    sLow,
				SampleCostHigh:   sHigh,
				SampleCostMid:    sMid,
				BulkCostLow:      bLow,
				BulkCostHigh:     bHigh,
				BulkCostMid:      bMid,
				QualityTierNotes: str(em, "quality_tier_notes"),
				Qty:              1,
				RetailPrice:      numVal(em, "retail_price"),
				FixedCost:        firstPos(numVal(em, "fixed_cost"), 9),
				BidKeyword:       str(em, "bid_keyword"),
				AdCostEst:        numVal(em, "ad_cost_est"),
				WxtMetric:        firstNonEmpty(str(em, "wxt_dec_metric"), str(em, "wxt_metric")),
				AsianFitNote:     str(em, "asian_fit_note"),
				ZhujiSpecs:       zhujiSpecs,
				SupplierSpecs:    supSpecs,
				TitleTemplate:    str(em, "title_template"),
				ShootNote:        str(em, "shoot_note"),
				MatchLevel:       str(em, "match_level"),
				OpportunityCode:  str(em, "opportunity_code"),
				RexiaoMinPrice:   numVal(em, "rexiao_min_price_cny"),
				RexiaoMaxSales:   str(em, "rexiao_max_sales_text"),
				EvidenceSummary:  str(em, "evidence_summary"),
				ElimReason:       str(em, "reason"),
				V3ReevalNote:     str(em, "v3_reeval_note"),
				Competitors:      comps,
				XHSMetrics:       xhs,
				XHSCrosscheck:    cc,
				PriorityAudit:    pAudit,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			var existingID int64
			err := tx.QueryRow(`SELECT id FROM sourcing_items WHERE slot=?`, slot).Scan(&existingID)
			if err == sql.ErrNoRows {
				existingID, err = insertItemTx(tx, slot, it)
				if err != nil {
					return fmt.Errorf("create %s: %w", slot, err)
				}
				switch pool {
				case "main":
					res.MainImported++
				case "backup":
					res.BackupImported++
				default:
					res.EliminatedImported++
				}
			} else if err != nil {
				return err
			} else {
				// 仅更新研究字段，不覆盖人工录入的 status / stall_* / actual_quote_* / supplier_* / freight / qty / notes。
				compB, _ := json.Marshal(it.Competitors)
				if it.Competitors == nil {
					compB = []byte("[]")
				}
				xhsS, ccS, auS := "", "", ""
				if it.XHSMetrics != nil {
					b, _ := json.Marshal(it.XHSMetrics)
					xhsS = string(b)
				}
				if it.XHSCrosscheck != nil {
					b, _ := json.Marshal(it.XHSCrosscheck)
					ccS = string(b)
				}
				if it.PriorityAudit != nil {
					b, _ := json.Marshal(it.PriorityAudit)
					auS = string(b)
				}
				if _, err := tx.Exec(`
UPDATE sourcing_items SET
	pool=?, category=?, sort_ord=?, cn_name=?, orig_title=?, platform=?, source_id=?, merged_id=?,
	craft_mode=?, role=?, metal_tone=?, priority=?, priority_old=?, priority_note=?, score_10=?,
	sample_cost_low=?, sample_cost_high=?, sample_cost_mid=?, bulk_cost_low=?, bulk_cost_high=?, bulk_cost_mid=?,
	quality_tier_notes=?, retail_price=?, fixed_cost=?, bid_keyword=?, ad_cost_est=?, wxt_metric=?,
	asian_fit_note=?, zhuji_specs=?, supplier_specs=?, title_template=?, shoot_note=?,
	match_level=?, opportunity_code=?, rexiao_min_price=?, rexiao_max_sales=?, evidence_summary=?,
	elim_reason=?, v3_reeval_note=?, competitors_json=?, xhs_metrics_json=?, xhs_crosscheck_json=?, priority_audit_json=?, updated_at=?
WHERE id=?`,
					it.Pool, it.Category, it.SortOrd, it.CNName, it.OrigTitle, it.Platform, it.SourceID, it.MergedID,
					it.CraftMode, it.Role, it.MetalTone, it.Priority, it.PriorityOld, it.PriorityNote, it.Score10,
					it.SampleCostLow, it.SampleCostHigh, it.SampleCostMid, it.BulkCostLow, it.BulkCostHigh, it.BulkCostMid,
					it.QualityTierNotes, it.RetailPrice, it.FixedCost, it.BidKeyword, it.AdCostEst, it.WxtMetric,
					it.AsianFitNote, it.ZhujiSpecs, it.SupplierSpecs, it.TitleTemplate, it.ShootNote,
					it.MatchLevel, it.OpportunityCode, it.RexiaoMinPrice, it.RexiaoMaxSales, it.EvidenceSummary,
					it.ElimReason, it.V3ReevalNote, string(compB), xhsS, ccS, auS, now, existingID); err != nil {
					return err
				}
				res.UpdatedExisting++
			}

			keptLinks := map[string]bool{}
			addLinkIfMissing := func(label, u, kind string) {
				u = strings.TrimSpace(u)
				if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
					return
				}
				keptLinks[u] = true
				var cnt int
				_ = tx.QueryRow(`SELECT COUNT(*) FROM sourcing_item_links WHERE item_id=? AND url=?`, existingID, u).Scan(&cnt)
				if cnt == 0 {
					lbl := strings.TrimSpace(label)
					if lbl == "" {
						lbl = "相关链接"
					}
					_, _ = tx.Exec(`INSERT INTO sourcing_item_links(item_id, label, url, kind, created_at) VALUES(?,?,?,?,?)`, existingID, lbl, u, kind, now)
				}
			}
			if srcURL := str(em, "source_url"); srcURL != "" {
				addLinkIfMissing(firstNonEmpty(str(em, "platform"), "原型来源"), srcURL, "source")
			}
			if cc != nil && cc.URL != "" {
				addLinkIfMissing("小红书交叉验证", cc.URL, "xhs_crosscheck")
			}
			if rawLinks, ok := em["links"].([]any); ok {
				for _, rl := range rawLinks {
					if lm, ok := rl.(map[string]any); ok {
						addLinkIfMissing(str(lm, "label"), str(lm, "url"), firstNonEmpty(str(lm, "kind"), "reference"))
					}
				}
			}
			lRows, err := tx.Query(`SELECT id, url FROM sourcing_item_links WHERE item_id=? AND kind IN ('source','xhs_crosscheck','reference')`, existingID)
			if err == nil {
				var stale []int64
				for lRows.Next() {
					var lid int64
					var lurl string
					if err := lRows.Scan(&lid, &lurl); err == nil && !keptLinks[strings.TrimSpace(lurl)] {
						stale = append(stale, lid)
					}
				}
				lRows.Close()
				for _, lid := range stale {
					_, _ = tx.Exec(`DELETE FROM sourcing_item_links WHERE id=?`, lid)
				}
			}
		}
		return nil
	}

	if err := importList(firstPresent(doc["items"], doc["master_20"]), "main", 1); err != nil {
		return res, err
	}
	if err := importList(firstPresent(doc["backups"], doc["backups_5"]), "backup", 101); err != nil {
		return res, err
	}
	if err := importList(firstPresent(doc["eliminated"], doc["round2_eliminated"]), "eliminated", 201); err != nil {
		return res, err
	}
	if r != nil {
		if err := core.AuditTx(tx, r, "sourcing.import.selection", "sourcing_settings", 1, core.Object{
			"main":    res.MainImported,
			"backup":  res.BackupImported,
			"elim":    res.EliminatedImported,
			"updated": res.UpdatedExisting,
		}); err != nil {
			return res, err
		}
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}
	return res, nil
}

func firstPresent(vals ...any) any {
	for _, v := range vals {
		if v != nil {
			return v
		}
	}
	return nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstPos(vals ...float64) float64 {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func str(m map[string]any, key string) string {
	if v, ok := m[key]; ok && v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func numVal(m map[string]any, key string) float64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	f, _ := asFloat(v)
	return f
}

func intVal(m map[string]any, key string) int {
	return int(numVal(m, key))
}

func optInt(m map[string]any, key string) (int, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	f, ok := asFloat(v)
	if !ok {
		return 0, false
	}
	return int(f), true
}

func strSlice(m map[string]any, key string) []string {
	arr, ok := m[key].([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, v := range arr {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}
