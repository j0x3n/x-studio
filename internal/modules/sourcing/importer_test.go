package sourcing

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTestBundleZip(t *testing.T, zipPath string, doc BundleDoc, manifest BundleManifest, files map[string][]byte) {
	t.Helper()
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name string, b []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	db, _ := json.Marshal(doc)
	mb, _ := json.Marshal(manifest)
	add("bundle.json", db)
	add("manifest.json", mb)
	for k, v := range files {
		add(k, v)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBundleImportIdempotentIncrementalAndRollback(t *testing.T) {
	f := boot(t)
	webp, w, h, err := EncodeWebP2K(makePNGBytes(t, 400, 300))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(webp)
	sha := hex.EncodeToString(sum[:])
	sqLo, sqHi := 22.0, 29.0
	doc := BundleDoc{
		Version: "sourcing-bundle-v1",
		Settings: BundleSettings{
			Title:           "测试工作台",
			LaunchDate:      "2027-01-10",
			BudgetCapCNY:    3000,
			PkgBudgetCNY:    200,
			CategoryTargets: map[string]float64{"耳饰": 0.24, "项链": 0.24, "手链": 0.22, "耳骨夹": 0.12, "戒指": 0.10, "胸针": 0.08},
			LeakBlacklist:   []string{"ripsalis", "ete"},
			UpdatedAt:       "2026-12-20T10:00:00+08:00",
		},
		Items: []Item{
			{
				Slot: "E1", Pool: "main", Category: "耳饰", CNName: "耳饰一",
				Priority: "P0 必拿", Status: "quoted",
				SupplierQuoteLow: &sqLo, SupplierQuoteHigh: &sqHi, SupplierNote: "注金4-7mm",
				SupplierUpdatedAt: "2026-12-22T14:00:00+08:00",
				UpdatedAt:         "2026-12-22T14:00:00+08:00",
				ZhujiSpecs:        "7mm 淡水珠 ripsalis 风格",
				SupplierSpecs:     "7mm 淡水珠 ripsalis 风格",
			},
			{
				Slot: "ELIM-X1", Pool: "eliminated", Category: "手链", CNName: "淘汰一",
				Status: "pending", UpdatedAt: "2026-12-20T10:00:00+08:00",
			},
		},
		Links: []BundleLink{{LegacyID: 1, Slot: "E1", Label: "小红书", URL: "https://www.xiaohongshu.com/explore/abc", Kind: "source", CreatedAt: "2026-12-20T10:00:00+08:00"}},
		Media: []BundleMedia{{LegacyID: 10, Slot: "E1", Kind: "prototype", Label: "原型", ZipEntry: "media/10.webp", Width: w, Height: h, SHA256: sha, SortOrder: 1, CreatedAt: "2026-12-20T10:00:00+08:00"}},
		Notes: []BundleNote{{LegacyID: 100, Slot: "E1", Author: "我", Content: "初看不错", CreatedAt: "2026-12-20T10:00:00+08:00"}},
	}
	manifest := BundleManifest{
		MainCount: 1, EliminatedCount: 1, P0ActiveCount: 1, SupplierQuotedCount: 1,
		LinksCount: 1, MediaCount: 1, NotesCount: 1,
		Items: map[string]ManifestItem{
			"E1":      {Slot: "E1", Pool: "main", Status: "quoted", Priority: "P0 必拿", SupplierQuoteLow: &sqLo, SupplierQuoteHigh: &sqHi, SupplierNote: "注金4-7mm", LinksCount: 1, MediaCount: 1, NotesCount: 1},
			"ELIM-X1": {Slot: "ELIM-X1", Pool: "eliminated", Status: "pending"},
		},
	}

	zip1 := filepath.Join(t.TempDir(), "b1.zip")
	writeTestBundleZip(t, zip1, doc, manifest, map[string][]byte{"media/10.webp": webp})

	rep1, status, err := f.m.ImportBundleFile(zip1, nil)
	if err != nil || status != 200 || !rep1.Reconciled || rep1.ItemsInserted != 2 || rep1.MediaInserted != 1 || rep1.QuoteLogsAdded != 1 {
		t.Fatalf("first import failed: status=%d err=%v rep=%+v", status, err, rep1)
	}

	// 同包重复导入零变更
	rep2, status, err := f.m.ImportBundleFile(zip1, nil)
	if err != nil || status != 200 || !rep2.Reconciled || rep2.ItemsInserted != 0 || rep2.ItemsUpdated != 0 || rep2.MediaInserted != 0 || rep2.LinksInserted != 0 || rep2.NotesInserted != 0 || rep2.QuoteLogsAdded != 0 {
		t.Fatalf("repeat import should be no-op: status=%d err=%v rep=%+v", status, err, rep2)
	}

	// 增量包：更新商家报价并追加新备注
	newLo := 20.0
	doc.Items[0].SupplierQuoteLow = &newLo
	doc.Items[0].SupplierNote = "降价啦"
	doc.Items[0].SupplierUpdatedAt = "2026-12-23T10:00:00+08:00"
	doc.Items[0].UpdatedAt = "2026-12-23T10:00:00+08:00"
	doc.Notes = append(doc.Notes, BundleNote{LegacyID: 101, Slot: "E1", Author: "我", Content: "二次确认", CreatedAt: "2026-12-23T10:00:00+08:00"})
	manifest.NotesCount = 2
	mi := manifest.Items["E1"]
	mi.SupplierQuoteLow = &newLo
	mi.SupplierNote = "降价啦"
	mi.NotesCount = 2
	manifest.Items["E1"] = mi
	zip2 := filepath.Join(t.TempDir(), "b2.zip")
	writeTestBundleZip(t, zip2, doc, manifest, map[string][]byte{"media/10.webp": webp})
	rep3, status, err := f.m.ImportBundleFile(zip2, nil)
	if err != nil || status != 200 || rep3.ItemsUpdated != 1 || rep3.NotesInserted != 1 || rep3.QuoteLogsAdded != 1 {
		t.Fatalf("incremental import failed: status=%d err=%v rep=%+v", status, err, rep3)
	}
	var gotNote string
	var logCnt int
	_ = f.c.DB.QueryRow(`SELECT supplier_note FROM sourcing_items WHERE slot='E1'`).Scan(&gotNote)
	_ = f.c.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_quote_log WHERE slot='E1'`).Scan(&logCnt)
	if gotNote != "降价啦" || logCnt != 2 {
		t.Fatalf("unexpected incremental state: note=%q logs=%d", gotNote, logCnt)
	}

	// 清单篡改 -> 422 整体回滚且无残留文件
	f2 := boot(t)
	badManifest := manifest
	badManifest.MainCount = 99
	badZip := filepath.Join(t.TempDir(), "bad.zip")
	writeTestBundleZip(t, badZip, doc, badManifest, map[string][]byte{"media/10.webp": webp})
	badRep, status, err := f2.m.ImportBundleFile(badZip, nil)
	if err == nil || status != 422 || badRep.Reconciled || len(badRep.Diffs) == 0 {
		t.Fatalf("expected 422 rollback, got status=%d err=%v rep=%+v", status, err, badRep)
	}
	var itemCnt int
	_ = f2.c.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_items`).Scan(&itemCnt)
	if itemCnt != 0 {
		t.Fatalf("rollback failed, found %d items", itemCnt)
	}
	if _, err := os.Stat(filepath.Join(f2.m.mediaRoot(), "items")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(f2.m.mediaRoot(), "items"))
		for _, e := range entries {
			sub, _ := os.ReadDir(filepath.Join(f2.m.mediaRoot(), "items", e.Name()))
			if len(sub) > 0 {
				t.Fatalf("rollback leaked media files: %v", sub)
			}
		}
	}
}

func TestImportSelectionPreservesEdits(t *testing.T) {
	f := boot(t)
	payload := []byte(`{
		"items": [{
			"order": 1, "slot": "E1", "category": "耳饰", "cn_name": "研究款",
			"sample_cost_low": 30, "sample_cost_high": 50, "retail_price": 119,
			"source_url": "https://www.xiaohongshu.com/explore/123"
		}]
	}`)
	f.req(t, "POST", "/api/sourcing/import/selection", json.RawMessage(payload), 200)
	items := f.req(t, "GET", "/api/sourcing/items", nil, 200)["items"].([]any)
	id := int64(items[0].(obj)["id"].(float64))
	f.req(t, "PATCH", "/api/sourcing/items/"+itoa(id), obj{
		"status": "quoted", "actual_quote_low": 35, "actual_quote_high": 45,
		"supplier_quote_low": 36, "supplier_note": "有现货", "notes": "私人备注", "stall_name": "A档口",
	}, 200)
	// 再次导入研究 JSON 不可覆盖人工字段
	f.req(t, "POST", "/api/sourcing/import/selection", json.RawMessage(payload), 200)
	after := f.req(t, "GET", "/api/sourcing/items/"+itoa(id), nil, 200)
	if after["status"] != "quoted" || after["notes"] != "私人备注" || after["stall_name"] != "A档口" || after["supplier_note"] != "有现货" {
		t.Fatalf("selection re-import overwrote user edits: %+v", after)
	}
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
