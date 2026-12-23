package sourcing

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "golang.org/x/image/webp"
	"xstudio/internal/core"
	"xstudio/internal/modules/accounts"
	"xstudio/internal/modules/products"
)

type obj = map[string]any

type fixture struct {
	c      *core.Core
	m      *Module
	s      *httptest.Server
	client *http.Client
}

func boot(t *testing.T, configure ...func(*core.Config)) *fixture {
	t.Helper()
	dir := t.TempDir()
	cfg := core.Config{
		DataDir:       filepath.Join(dir, "data"),
		PromptDir:     filepath.Join(dir, "prompts"),
		TemplateDir:   filepath.Join(dir, "templates"),
		AdminUser:     "admin",
		AdminPassword: "password123",
		SessionSecret: strings.Repeat("k", 32),
		Workers:       1,
		QuoteHost:     "quote.localhost",
	}
	for _, fn := range configure {
		fn(&cfg)
	}
	if err := os.MkdirAll(cfg.PromptDir, 0700); err != nil {
		t.Fatal(err)
	}
	c, err := core.New(cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := New(c)
	if err = c.Start(accounts.New(c), products.New(c), m); err != nil {
		c.Close()
		t.Fatal(err)
	}
	s := httptest.NewServer(c.Handler())
	jar, _ := cookiejar.New(nil)
	f := &fixture{c: c, m: m, s: s, client: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	t.Cleanup(func() {
		s.Close()
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	f.login(t, "admin")
	return f
}

func (f *fixture) login(t *testing.T, name string) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	f.client.Jar = jar
	f.req(t, "POST", "/api/login", obj{"username": name, "password": "password123"}, 200)
}

func (f *fixture) addUser(t *testing.T, username, roleKey string) int64 {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.c.DB.Exec(`INSERT INTO users(username,password_hash,display_name,role_id,created_at) SELECT ?,?,?,id,? FROM roles WHERE key=?`,
		username, hash, username, core.Now(), roleKey)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func (f *fixture) rawReq(t *testing.T, method, path string, body io.Reader, contentType string, wantStatus int) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, f.s.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", "fetch")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d want %d: %s", method, path, res.StatusCode, wantStatus, string(b))
	}
	return res, b
}

func (f *fixture) req(t *testing.T, method, path string, body any, wantStatus int) obj {
	t.Helper()
	var r io.Reader
	ct := ""
	if body != nil {
		r = strings.NewReader(core.JS(body))
		ct = "application/json"
	}
	_, b := f.rawReq(t, method, path, r, ct, wantStatus)
	var out obj
	if len(b) > 0 {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func makePNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x % 256), uint8(y % 256), 180, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestComputeDerivedAndSummaryGaps(t *testing.T) {
	aLow, aHigh := 38.0, 56.0
	sLow, sHigh := 45.0, 60.0
	it := Item{
		Pool:              "main",
		Category:          "耳饰",
		SampleCostLow:     30,
		SampleCostHigh:    50,
		BulkCostLow:       20,
		BulkCostHigh:      32,
		RetailPrice:       119,
		FixedCost:         9,
		AdCostEst:         17,
		ActualQuoteLow:    &aLow,
		ActualQuoteHigh:   &aHigh,
		SupplierQuoteLow:  &sLow,
		SupplierQuoteHigh: &sHigh,
	}
	it.ComputeDerived()
	// 实录报价优先于商家报价
	if it.EffectiveLow != 38 || it.EffectiveHigh != 56 || !it.IsOverBudget {
		t.Fatalf("unexpected effective: %.1f..%.1f over=%v", it.EffectiveLow, it.EffectiveHigh, it.IsOverBudget)
	}
	if it.PaidSampleLow != 37 || it.PaidSampleHigh != 55 {
		t.Fatalf("unexpected paid sample profit: %.1f..%.1f", it.PaidSampleLow, it.PaidSampleHigh)
	}
	// 无实录时回退商家报价
	it.ActualQuoteLow, it.ActualQuoteHigh = nil, nil
	it.ComputeDerived()
	if it.EffectiveLow != 45 || it.EffectiveHigh != 60 {
		t.Fatalf("expected fallback to supplier quote, got %.1f..%.1f", it.EffectiveLow, it.EffectiveHigh)
	}

	// 验证 42 款在选时耳骨夹缺口 = 0.12*42 - 0 = +5.0
	var items []Item
	for i := 0; i < 10; i++ {
		items = append(items, Item{Pool: "main", Category: "耳饰", Priority: "P0 必拿", SampleCostLow: 20, SampleCostHigh: 30, Qty: 1, EffectiveLow: 20, EffectiveHigh: 30})
	}
	for i := 0; i < 16; i++ {
		items = append(items, Item{Pool: "main", Category: "手链", SampleCostLow: 20, SampleCostHigh: 30, Qty: 1, EffectiveLow: 20, EffectiveHigh: 30})
	}
	for i := 0; i < 16; i++ {
		items = append(items, Item{Pool: "backup", Category: "项链", SampleCostLow: 20, SampleCostHigh: 30, Qty: 1, EffectiveLow: 20, EffectiveHigh: 30})
	}
	st := Settings{
		BudgetCapCNY: 3000,
		PkgBudgetCNY: 200,
		CategoryTargets: map[string]float64{
			"耳饰": 0.24, "项链": 0.24, "手链": 0.22, "耳骨夹": 0.12, "戒指": 0.10, "胸针": 0.08,
		},
	}
	sum := ComputeSummary(items, st)
	if sum.ActiveCount != 42 || sum.MainCount != 26 || sum.BackupCount != 16 {
		t.Fatalf("unexpected counts: %+v", sum)
	}
	foundEC := false
	for _, g := range sum.Gaps {
		if g.Category == "耳骨夹" {
			foundEC = true
			if g.Gap != 5.0 {
				t.Fatalf("expected 耳骨夹 gap=5.0, got %.2f", g.Gap)
			}
		}
	}
	if !foundEC {
		t.Fatal("missing 耳骨夹 gap")
	}
}

func TestSlotAllocation(t *testing.T) {
	existing := []string{"E1", "E7", "EC1", "EC2", "B1", "B10", "ELIM-B12", "BK16", "N9"}
	cases := []struct {
		pool, cat, want string
	}{
		{"main", "耳饰", "E8"},
		{"backup", "耳饰", "BK17"},
		{"backup", "胸针", "BK17"},
		{"main", "耳骨夹", "EC3"},
		{"main", "戒指", "R1"},
		{"main", "胸针", "BR1"},
		{"main", "手链", "B13"},
		{"main", "项链", "N10"},
		{"eliminated", "手链", "ELIM-B13"},
	}
	for _, c := range cases {
		if got := nextSlotFromExisting(existing, c.pool, c.cat); got != c.want {
			t.Fatalf("nextSlot(%s,%s)=%s want %s", c.pool, c.cat, got, c.want)
		}
	}
	// 空品类耳骨夹从 EC1 开始，且不影响 E。
	if got := nextSlotFromExisting([]string{"E7"}, "main", "耳骨夹"); got != "EC1" {
		t.Fatalf("expected EC1, got %s", got)
	}
}

func TestMediaUploadWebP2KAndPermissions(t *testing.T) {
	f := boot(t)
	created := f.req(t, "POST", "/api/sourcing/items", obj{
		"cn_name": "WebP测试耳饰", "pool": "main", "category": "耳饰",
		"sample_cost_low": 30, "sample_cost_high": 50, "retail_price": 119,
	}, 201)
	it := created["item"].(obj)
	itemID := int64(it["id"].(float64))
	if it["slot"] != "E1" {
		t.Fatalf("expected auto slot E1, got %v", it["slot"])
	}

	upload := func(filename string, raw []byte, wantStatus int) obj {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", filename)
		_, _ = fw.Write(raw)
		_ = mw.Close()
		_, b := f.rawReq(t, "POST", fmt.Sprintf("/api/sourcing/items/%d/media", itemID), &buf, mw.FormDataContentType(), wantStatus)
		var out obj
		_ = json.Unmarshal(b, &out)
		return out
	}

	// 大图 3000x2000 -> WebP 长边封顶 2048
	big := makePNGBytes(t, 3000, 2000)
	md := upload("big.png", big, 201)
	if md["width"] != float64(2048) || md["height"] != float64(1365) {
		t.Fatalf("expected 2048x1365, got %vx%v", md["width"], md["height"])
	}
	fp := md["file_path"].(string)
	if !strings.HasPrefix(fp, "/files/sourcing/items/") || !strings.HasSuffix(fp, ".webp") {
		t.Fatalf("unexpected file_path: %s", fp)
	}
	res, rawWebP := f.rawReq(t, "GET", fp, nil, "", 200)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/webp") {
		t.Fatalf("expected image/webp, got %s", ct)
	}
	if gotSize := binary.LittleEndian.Uint32(rawWebP[4:8]); gotSize != uint32(len(rawWebP)-8) {
		t.Fatalf("webp RIFF size mismatch: header=%d want=%d", gotSize, len(rawWebP)-8)
	}
	cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(rawWebP))
	if err != nil || fmtName != "webp" || cfg.Width != 2048 || cfg.Height != 1365 {
		t.Fatalf("decoded webp mismatch: fmt=%s %dx%d err=%v", fmtName, cfg.Width, cfg.Height, err)
	}

	// 检查 share_name 格式
	var shareName string
	if err := f.c.DB.QueryRow(`SELECT share_name FROM sourcing_item_media WHERE id=?`, int64(md["id"].(float64))).Scan(&shareName); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{24}\.webp$`).MatchString(shareName) {
		t.Fatalf("unexpected share_name: %s", shareName)
	}

	// 小图 800x600 不放大
	small := makePNGBytes(t, 800, 600)
	mdSmall := upload("small.png", small, 201)
	if mdSmall["width"] != float64(800) || mdSmall["height"] != float64(600) {
		t.Fatalf("small image should not upscale, got %vx%v", mdSmall["width"], mdSmall["height"])
	}

	// 非图片拒绝
	upload("evil.txt", []byte("not an image"), 400)

	// Notes 删除权限：其他人不可删他人备注，admin 可删
	noteObj := f.req(t, "POST", fmt.Sprintf("/api/sourcing/items/%d/notes", itemID), obj{"content": "管理员备注"}, 201)
	noteID := int64(noteObj["id"].(float64))

	if _, err := f.c.DB.Exec(`INSERT INTO roles(key,name,builtin,scope,perms,created_at) VALUES('buyer_edit','买手',0,'all',?,?)`, core.JS([]string{core.SourcingView, core.SourcingEdit}), core.Now()); err != nil {
		t.Fatal(err)
	}
	f.addUser(t, "buyer2", "buyer_edit")
	f.login(t, "buyer2")
	f.req(t, "DELETE", fmt.Sprintf("/api/sourcing/notes/%d", noteID), nil, 403)
	// buyer2 可删自己写的备注
	ownNote := f.req(t, "POST", fmt.Sprintf("/api/sourcing/items/%d/notes", itemID), obj{"content": "我的备注"}, 201)
	f.req(t, "DELETE", fmt.Sprintf("/api/sourcing/notes/%d", int64(ownNote["id"].(float64))), nil, 200)

	// shares 角色即使拥有权限也 403
	if _, err := f.c.DB.Exec(`INSERT INTO roles(key,name,builtin,scope,perms,created_at) VALUES('ext_share','外部',0,'shares',?,?)`, core.JS([]string{core.SourcingView}), core.Now()); err != nil {
		t.Fatal(err)
	}
	f.addUser(t, "ext1", "ext_share")
	f.login(t, "ext1")
	f.req(t, "GET", "/api/sourcing/items", nil, 403)
	f.rawReq(t, "GET", fp, nil, "", 403)

	// 导出 CSV / MD / JSON
	f.login(t, "admin")
	_, csvB := f.rawReq(t, "GET", "/api/sourcing/export/csv", nil, "", 200)
	if !strings.Contains(string(csvB), "WebP测试耳饰") {
		t.Fatal("CSV missing item")
	}
	_, mdB := f.rawReq(t, "GET", "/api/sourcing/export/md", nil, "", 200)
	if !strings.Contains(string(mdB), "WebP测试耳饰") {
		t.Fatal("MD missing item")
	}
	_, jsonB := f.rawReq(t, "GET", "/api/sourcing/export/json", nil, "", 200)
	if !strings.Contains(string(jsonB), "WebP测试耳饰") {
		t.Fatal("JSON missing item")
	}
	// 删除 admin 备注
	f.req(t, "DELETE", fmt.Sprintf("/api/sourcing/notes/%d", noteID), nil, 200)
}

func TestSummaryCadenceAndFreshness(t *testing.T) {
	f := boot(t)
	loc := chinaLocation()
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, loc) // 周三，本周一为 2026-12-21

	insItem := func(slot, pool, cat, prio, status, created, updated, supAt string, supLo *float64, supNote string) {
		t.Helper()
		_, err := f.c.DB.Exec(`
INSERT INTO sourcing_items(slot, pool, category, cn_name, priority, status, supplier_quote_low, supplier_note, supplier_updated_at, created_at, updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			slot, pool, cat, slot+" 款", prio, status, nullFloatPtr(supLo), supNote, supAt, created, updated)
		if err != nil {
			t.Fatal(err)
		}
	}
	q1, q2, q3, q4, q5, q6 := 10.0, 20.0, 30.0, 40.0, 50.0, 60.0
	insItem("E1", "main", "耳饰", "P0 必拿", "quoted", "2026-12-21T10:00:00+08:00", "2026-12-22T10:00:00+08:00", "2026-12-22T10:00:00+08:00", &q1, "n1")
	insItem("E2", "main", "耳饰", "P0 必拿", "pending", "2026-12-10T10:00:00+08:00", "2026-12-10T10:00:00+08:00", "", nil, "")
	insItem("E3", "main", "耳饰", "P1 优选", "taken", "2026-12-22T09:00:00+08:00", "2026-12-23T09:00:00+08:00", "2026-12-22T11:00:00+08:00", &q2, "n2")
	insItem("B1", "backup", "手链", "P1 替补", "quoted", "2026-12-20T23:59:00+08:00", "2026-12-22T12:00:00+08:00", "2026-12-22T12:00:00+08:00", &q3, "n3")
	insItem("B2", "main", "手链", "P1 优选", "quoted", "2026-12-01T10:00:00+08:00", "2026-12-22T13:00:00+08:00", "2026-12-22T13:00:00+08:00", &q4, "n4")
	insItem("B3", "main", "手链", "P1 优选", "quoted", "2026-11-01T10:00:00+08:00", "2026-12-22T14:00:00+08:00", "2026-12-22T14:00:00+08:00", &q5, "n5")
	insItem("N1", "main", "项链", "P1 优选", "quoted", "2026-11-01T10:00:00+08:00", "2026-12-22T15:00:00+08:00", "2026-12-22T15:00:00+08:00", &q6, "n6")

	// 1. 尚无 published listing，回退到 products.created_at（2026-12-03 -> 距今 20 天）
	_, err := f.c.DB.Exec(`INSERT INTO products(name, created_by, created_at, updated_at) VALUES('测试商品', 1, '2026-12-03T12:00:00+08:00', '2026-12-03T12:00:00+08:00')`)
	if err != nil {
		t.Fatal(err)
	}
	items, err := loadItems(f.c.DB, "all", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := loadSettings(f.c.DB)
	sum := ComputeSummary(items, st)
	f.m.fillActivitySummaryAt(&sum, items, st, now)

	if sum.WeekStart != "2026-12-21" || sum.WeekItemsAdded != 2 || sum.WeekTaken != 1 || sum.WeekSupplierQuoted != 6 {
		t.Fatalf("unexpected week stats: start=%s added=%d taken=%d sq=%d", sum.WeekStart, sum.WeekItemsAdded, sum.WeekTaken, sum.WeekSupplierQuoted)
	}
	if sum.P0PendingCount != 2 || sum.PendingQuoteCount != 1 || sum.QuotedNotTakenCount != 5 {
		t.Fatalf("unexpected funnel: p0Pending=%d pendingQ=%d qNotTaken=%d", sum.P0PendingCount, sum.PendingQuoteCount, sum.QuotedNotTakenCount)
	}
	if sum.DaysSinceSourcing == nil || *sum.DaysSinceSourcing != 1 {
		t.Fatalf("expected days_since_sourcing=1, got %v", sum.DaysSinceSourcing)
	}
	if sum.LastListingSource != "product" || sum.DaysSinceListing == nil || *sum.DaysSinceListing != 20 {
		t.Fatalf("expected product fallback 20d, got src=%s days=%v", sum.LastListingSource, sum.DaysSinceListing)
	}
	if len(sum.RecentSupplierQuotes) != 5 || sum.RecentSupplierQuotes[0].Slot != "N1" || sum.RecentSupplierQuotes[4].Slot != "E3" {
		t.Fatalf("unexpected recent quotes: %+v", sum.RecentSupplierQuotes)
	}

	// 1b. 无 published，仅手动打卡 2026-12-20（早于今天但晚于旧 product 2026-12-03）-> 应采用 manual
	stManOnly := st
	stManOnly.LastLaunchDate = "2026-12-20"
	sumManOnly := ComputeSummary(items, stManOnly)
	f.m.fillActivitySummaryAt(&sumManOnly, items, stManOnly, now)
	if sumManOnly.LastListingSource != "manual" || sumManOnly.DaysSinceListing == nil || *sumManOnly.DaysSinceListing != 3 {
		t.Fatalf("expected manual 3d over product fallback, got src=%s days=%v", sumManOnly.LastListingSource, sumManOnly.DaysSinceListing)
	}

	// 2. 增加已上架 listing（2026-12-21 -> 距今 2 天），应优先采用 published
	var pid int64
	_ = f.c.DB.QueryRow(`SELECT id FROM products LIMIT 1`).Scan(&pid)
	var sid int64
	_ = f.c.DB.QueryRow(`SELECT id FROM shops LIMIT 1`).Scan(&sid)
	if _, err := f.c.DB.Exec(`INSERT INTO listings(product_id, shop_id, status, created_by, created_at, updated_at) VALUES(?, ?, 'published', 1, '2026-12-21T10:00:00+08:00', '2026-12-21T10:00:00+08:00')`, pid, sid); err != nil {
		t.Fatal(err)
	}
	sum2 := ComputeSummary(items, st)
	f.m.fillActivitySummaryAt(&sum2, items, st, now)
	if sum2.LastListingSource != "published" || sum2.DaysSinceListing == nil || *sum2.DaysSinceListing != 2 {
		t.Fatalf("expected published 2d, got src=%s days=%v", sum2.LastListingSource, sum2.DaysSinceListing)
	}

	// 3. 手动打卡 2026-12-22 晚于 published 2026-12-21 -> 应采用 manual (1 天)
	stLater := st
	stLater.LastLaunchDate = "2026-12-22"
	sum3 := ComputeSummary(items, stLater)
	f.m.fillActivitySummaryAt(&sum3, items, stLater, now)
	if sum3.LastListingSource != "manual" || sum3.DaysSinceListing == nil || *sum3.DaysSinceListing != 1 {
		t.Fatalf("expected manual 1d later than published, got src=%s days=%v", sum3.LastListingSource, sum3.DaysSinceListing)
	}

	// 4. 手动打卡 2026-12-21 与 published 2026-12-21 同日 -> 同天优先 published (2 天)
	stSame := st
	stSame.LastLaunchDate = "2026-12-21"
	sum4 := ComputeSummary(items, stSame)
	f.m.fillActivitySummaryAt(&sum4, items, stSame, now)
	if sum4.LastListingSource != "published" || sum4.DaysSinceListing == nil || *sum4.DaysSinceListing != 2 {
		t.Fatalf("expected published 2d on same day tie, got src=%s days=%v", sum4.LastListingSource, sum4.DaysSinceListing)
	}
}

func TestLaunchCheckinAndMigrateV2Backfill(t *testing.T) {
	f := boot(t)
	today := time.Now().In(chinaLocation()).Format("2006-01-02")
	yesterday := time.Now().In(chinaLocation()).AddDate(0, 0, -1).Format("2006-01-02")
	tomorrow := time.Now().In(chinaLocation()).AddDate(0, 0, 1).Format("2006-01-02")

	// 普通查看角色（仅 sourcing.view）不可打卡
	if _, err := f.c.DB.Exec(`INSERT INTO roles(key,name,builtin,scope,perms,created_at) VALUES('sc_viewer','选品只读',0,'all',?,?)`, core.JS([]string{core.SourcingView}), core.Now()); err != nil {
		t.Fatal(err)
	}
	f.addUser(t, "viewer_c", "sc_viewer")
	f.login(t, "viewer_c")
	f.req(t, "POST", "/api/sourcing/launch-checkin", nil, 403)

	// 编辑角色可空 body 打卡（默认今天）
	if _, err := f.c.DB.Exec(`INSERT INTO roles(key,name,builtin,scope,perms,created_at) VALUES('sc_editor','选品编辑',0,'all',?,?)`, core.JS([]string{core.SourcingView, core.SourcingEdit}), core.Now()); err != nil {
		t.Fatal(err)
	}
	f.addUser(t, "editor_c", "sc_editor")
	f.login(t, "editor_c")
	resp := f.req(t, "POST", "/api/sourcing/launch-checkin", nil, 200)
	sumMap := resp["summary"].(map[string]any)
	if resp["last_launch_date"] != today || sumMap["last_listing_source"] != "manual" || sumMap["days_since_listing"] != float64(0) {
		t.Fatalf("unexpected checkin resp: %+v", resp)
	}

	// 指定过去日期成功
	resp = f.req(t, "POST", "/api/sourcing/launch-checkin", obj{"date": yesterday}, 200)
	sumMap = resp["summary"].(map[string]any)
	if resp["last_launch_date"] != yesterday || sumMap["days_since_listing"] != float64(1) {
		t.Fatalf("unexpected yesterday resp: %+v", resp)
	}

	// 未来日期 / 非法格式应返回 400
	f.req(t, "POST", "/api/sourcing/launch-checkin", obj{"date": tomorrow}, 400)
	f.req(t, "POST", "/api/sourcing/launch-checkin", obj{"date": "2026/12/20"}, 400)

	// admin 可通过 PATCH /api/sourcing/settings 清空 last_launch_date
	f.login(t, "admin")
	f.req(t, "PATCH", "/api/sourcing/settings", obj{"last_launch_date": ""}, 200)
	st, err := loadSettings(f.c.DB)
	if err != nil {
		t.Fatal(err)
	}
	if st.LastLaunchDate != "" {
		t.Fatalf("expected cleared last_launch_date, got %q", st.LastLaunchDate)
	}

	// 测试 migrateV2 回填：仅回填 legacy_id 非空且早于当前 created_at 的项，非 legacy 媒体不影响正常项
	resLegacy, err := f.c.DB.Exec(`INSERT INTO sourcing_items(slot, pool, category, cn_name, created_at, updated_at) VALUES('E99','main','耳饰','旧迁移款','2026-12-22T14:27:46+08:00','2026-12-22T14:27:46+08:00')`)
	if err != nil {
		t.Fatal(err)
	}
	legacyItemID, _ := resLegacy.LastInsertId()
	if _, err := f.c.DB.Exec(`INSERT INTO sourcing_item_media(item_id, legacy_id, kind, label, file, share_name, created_at) VALUES(?, 1, 'prototype', '主图', 'a.webp', 'sn_legacy_1', '2026-12-19T21:53:04+08:00')`, legacyItemID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.c.DB.Exec(`INSERT INTO sourcing_item_links(item_id, legacy_id, label, url, kind, created_at) VALUES(?, 1, '原帖', 'https://example.com', 'source', '2026-12-20T09:00:00+08:00')`, legacyItemID); err != nil {
		t.Fatal(err)
	}

	resNormal, err := f.c.DB.Exec(`INSERT INTO sourcing_items(slot, pool, category, cn_name, created_at, updated_at) VALUES('E100','main','耳饰','正常新加款','2026-12-22T10:00:00+08:00','2026-12-22T10:00:00+08:00')`)
	if err != nil {
		t.Fatal(err)
	}
	normalItemID, _ := resNormal.LastInsertId()
	if _, err := f.c.DB.Exec(`INSERT INTO sourcing_item_media(item_id, legacy_id, kind, label, file, share_name, created_at) VALUES(?, NULL, 'prototype', '主图', 'b.webp', 'sn_normal_1', '2026-12-10T09:00:00+08:00')`, normalItemID); err != nil {
		t.Fatal(err)
	}

	tx, err := f.c.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateV2(tx); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var gotLegacy, gotNormal string
	_ = f.c.DB.QueryRow(`SELECT created_at FROM sourcing_items WHERE id=?`, legacyItemID).Scan(&gotLegacy)
	_ = f.c.DB.QueryRow(`SELECT created_at FROM sourcing_items WHERE id=?`, normalItemID).Scan(&gotNormal)
	if gotLegacy != "2026-12-19T21:53:04+08:00" {
		t.Fatalf("expected legacy created_at backfilled to 2026-12-19T21:53:04+08:00, got %s", gotLegacy)
	}
	if gotNormal != "2026-12-22T10:00:00+08:00" {
		t.Fatalf("expected normal created_at untouched, got %s", gotNormal)
	}
}
