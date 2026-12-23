package sourcing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

const wantShareHTMLSHA256 = "a7d9be9c197f8d757792705f5d0c5477f8f59c586be15e633e19b5eb76157a44"

func hostReq(t *testing.T, f *fixture, method, host, path, body, ua string) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, f.s.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	// 不带 cookie 和 X-Requested-With，模拟商家端真实访问。
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, b
}

func TestShareHTMLByteIdentical(t *testing.T) {
	sum := sha256.Sum256(shareHTML)
	got := hex.EncodeToString(sum[:])
	if got != wantShareHTMLSHA256 {
		t.Fatalf("embedded share.html sha256=%s want %s", got, wantShareHTMLSHA256)
	}
	if src, err := os.ReadFile(`d:\02-ecommerce\research\jewelry\sourcing-web\internal\web\static\share.html`); err == nil {
		srcSum := sha256.Sum256(src)
		if !bytes.Equal(srcSum[:], sum[:]) {
			t.Fatal("embedded share.html differs from original sourcing-web share.html")
		}
	}
}

func TestShareHostNoTokenWhitelistAndIsolation(t *testing.T) {
	f := boot(t)
	// 插入主推可见款、跳过款、淘汰款及多类图片与黑名单词
	e1 := f.req(t, "POST", "/api/sourcing/items", obj{
		"slot": "E1", "pool": "main", "category": "耳饰", "cn_name": "保密款式名",
		"craft_mode": "公模空托点胶", "status": "pending",
		"zhuji_specs":   "7.5mm淡水珠 diameter 8mm；ripsalis / ete同款 / MAAYA 风格；¥120 测款；公模空托点胶；零私模",
		"supplier_specs": "",
		"retail_price":  199, "notes": "绝密内部备注",
	}, 201)["item"].(obj)
	e1ID := int64(e1["id"].(float64))

	f.req(t, "POST", "/api/sourcing/items", obj{
		"slot": "E2", "pool": "main", "category": "耳饰", "cn_name": "已跳过款", "status": "skip",
	}, 201)
	f.req(t, "POST", "/api/sourcing/items", obj{
		"slot": "ELIM-X1", "pool": "eliminated", "category": "耳饰", "cn_name": "已淘汰款",
	}, 201)

	webp, _, _, err := EncodeWebP2K(makePNGBytes(t, 200, 200))
	if err != nil {
		t.Fatal(err)
	}
	insertMedia := func(itemID int64, kind, rel string) string {
		if err := f.m.writeWebPFile(rel, webp); err != nil {
			t.Fatal(err)
		}
		res, err := f.c.DB.Exec(`INSERT INTO sourcing_item_media(item_id,kind,label,file,share_name,width,height,sort_order,created_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			itemID, kind, kind, rel, "tmp-"+kind, 200, 200, 1, "2026-12-23T00:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
		mid, _ := res.LastInsertId()
		sn := ShareNameForMedia(f.c.Cfg.SessionSecret, mid)
		if _, err := f.c.DB.Exec(`UPDATE sourcing_item_media SET share_name=? WHERE id=?`, sn, mid); err != nil {
			t.Fatal(err)
		}
		return sn
	}
	protoSN := insertMedia(e1ID, "prototype", "items/1/proto_xhs_secret.webp")
	rxSN := insertMedia(e1ID, "rx_png", "items/1/rx.webp")
	zhSN := insertMedia(e1ID, "zh_png", "items/1/zh.webp")

	// 插入候选池图片（绝不可在 quote host 可达）
	if err := f.m.writeWebPFile("cand/1/xhs.webp", webp); err != nil {
		t.Fatal(err)
	}

	// 1. quote host 根路径免 token 返回原样 share.html
	res, body := hostReq(t, f, "GET", "quote.localhost:8080", "/", "", "")
	if res.StatusCode != 200 {
		t.Fatalf("quote / expected 200, got %d", res.StatusCode)
	}
	if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != wantShareHTMLSHA256 {
		t.Fatal("quote / body does not match share.html")
	}

	// 2. /api/share/items 免 token 与带任意 token 均返回 200
	for _, p := range []string{"/api/share/items", "/api/share/items?token=anything"} {
		res, body = hostReq(t, f, "GET", "quote.localhost", p, "", "")
		if res.StatusCode != 200 {
			t.Fatalf("quote %s expected 200, got %d: %s", p, res.StatusCode, body)
		}
	}
	var payload struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 1 {
		t.Fatalf("expected strictly 1 visible item (E1), got %d: %s", len(payload.Items), body)
	}
	it := payload.Items[0]
	// 恰好 8 个字段
	wantKeys := []string{"slot", "category", "specs", "images", "quote_low", "quote_high", "note", "updated_at"}
	if len(it) != len(wantKeys) {
		t.Fatalf("expected 8 keys, got %d: %+v", len(it), it)
	}
	for _, k := range wantKeys {
		if _, ok := it[k]; !ok {
			t.Fatalf("missing key %s in share item", k)
		}
	}
	// 零泄露检查 + diameter 中的 ete 不被误伤
	rawStr := string(body)
	for _, bad := range []string{"ripsalis", "MAAYA", "ete同款", "空托点胶", "点胶", "零私模", "¥", "120", "保密款式名", "绝密内部备注", "199", "xhs", "rx_png", "zh_png", "E2", "ELIM-X1"} {
		if strings.Contains(strings.ToLower(rawStr), strings.ToLower(bad)) {
			t.Fatalf("share API leaked %q: %s", bad, rawStr)
		}
	}
	if !strings.Contains(it["specs"].(string), "diameter") {
		t.Fatalf("ASCII boundary check damaged 'diameter': %q", it["specs"])
	}
	imgs := it["images"].([]any)
	if len(imgs) != 1 {
		t.Fatalf("expected 1 allowed image, got %+v", imgs)
	}
	imgObj := imgs[0].(map[string]any)
	if len(imgObj) != 1 {
		t.Fatalf("expected image object with only file_path, got %+v", imgObj)
	}
	fp := imgObj["file_path"].(string)
	if !regexp.MustCompile(`^/media/[0-9a-f]{24}\.webp$`).MatchString(fp) || fp != "/media/"+protoSN {
		t.Fatalf("unexpected opaque share image path: %s", fp)
	}

	// 3. 图片白名单与隔离
	imgRes, _ := hostReq(t, f, "GET", "quote.localhost", "/media/"+protoSN, "", "")
	if imgRes.StatusCode != 200 || !strings.HasPrefix(imgRes.Header.Get("Content-Type"), "image/webp") {
		t.Fatalf("allowed image failed: code=%d ct=%s", imgRes.StatusCode, imgRes.Header.Get("Content-Type"))
	}
	for _, blocked := range []string{
		"/media/" + rxSN,
		"/media/" + zhSN,
		"/media/cand/1/xhs.webp",
		"/media/items/1/proto_xhs_secret.webp",
		"/files/sourcing/cand/1/xhs.webp",
		"/api/sourcing/items",
		"/api/login",
		"/share",
	} {
		r, _ := hostReq(t, f, "GET", "quote.localhost", blocked, "", "")
		if r.StatusCode != 404 {
			t.Fatalf("quote host %s expected 404, got %d", blocked, r.StatusCode)
		}
	}

	// 4. 主域不可访问商家端任何入口
	for _, p := range []string{"/api/share/items", "/media/" + protoSN, "/share"} {
		req, _ := http.NewRequest("GET", f.s.URL+p, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want := 404
		if strings.HasPrefix(p, "/api/share/") {
			want = 401 // 未登录主域 /api/* 先走鉴权
		}
		if res.StatusCode != want {
			t.Fatalf("main host %s expected %d, got %d", p, want, res.StatusCode)
		}
	}
	// 已登录主域仍必须返回 404（未注册 /api/share/*、/media/*、/share）。
	f.rawReq(t, "GET", "/api/share/items", nil, "", 404)
	f.rawReq(t, "GET", "/media/"+protoSN, nil, "", 404)
	f.rawReq(t, "GET", "/share", nil, "", 404)

	// 5. 免 token、免 X-Requested-With 提交报价并记录流水
	longUA := strings.Repeat("U", 260)
	pr, pb := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/E1", `{"quote_low":65,"quote_high":45,"note":"按档位"}`, longUA)
	if pr.StatusCode != 200 {
		t.Fatalf("PATCH quote failed: %d %s", pr.StatusCode, pb)
	}
	var lo, hi float64
	var note, ua, status string
	if err := f.c.DB.QueryRow(`SELECT supplier_quote_low, supplier_quote_high, supplier_note, status FROM sourcing_items WHERE slot='E1'`).Scan(&lo, &hi, &note, &status); err != nil {
		t.Fatal(err)
	}
	if lo != 45 || hi != 65 || note != "按档位" || status != "quoted" {
		t.Fatalf("unexpected quote state: %.1f..%.1f %q %s", lo, hi, note, status)
	}
	if err := f.c.DB.QueryRow(`SELECT user_agent FROM sourcing_quote_log WHERE slot='E1'`).Scan(&ua); err != nil {
		t.Fatal(err)
	}
	if len([]rune(ua)) != 200 {
		t.Fatalf("expected truncated UA len=200, got %d", len([]rune(ua)))
	}

	// 非法价格 / 超 4KB / 不可见槽位
	if r, _ := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/E1", `{"quote_low":-1}`, ""); r.StatusCode != 400 {
		t.Fatalf("negative price expected 400, got %d", r.StatusCode)
	}
	if r, _ := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/E1", `{"note":"`+strings.Repeat("a", 4200)+`"}`, ""); r.StatusCode != 400 {
		t.Fatalf(">4KB body expected 400, got %d", r.StatusCode)
	}
	for _, hidden := range []string{"E2", "ELIM-X1", "NOPE"} {
		if r, _ := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/"+hidden, `{"quote_low":10}`, ""); r.StatusCode != 404 {
			t.Fatalf("hidden slot %s expected 404, got %d", hidden, r.StatusCode)
		}
	}

	// 清空报价
	if r, _ := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/E1", `{"quote_low":0,"quote_high":null,"note":""}`, ""); r.StatusCode != 200 {
		t.Fatalf("clear quote expected 200, got %d", r.StatusCode)
	}

	// 限流：第 61 次 PATCH 返回 429（已用 2 次成功 PATCH + 1 次清空 = 3 次，再发 57 次仍 200，第 61 次 429）
	f.shareHitsReset()
	for i := 0; i < 60; i++ {
		r, _ := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/E1", `{"quote_low":10}`, "")
		if r.StatusCode != 200 {
			t.Fatalf("request %d expected 200, got %d", i+1, r.StatusCode)
		}
	}
	if r, _ := hostReq(t, f, "PATCH", "quote.localhost", "/api/share/items/E1", `{"quote_low":10}`, ""); r.StatusCode != 429 {
		t.Fatalf("expected 429 after 60 PATCH/min, got %d", r.StatusCode)
	}
}

func (f *fixture) shareHitsReset() {
	f.m.shareLimitMu.Lock()
	f.m.shareHits = nil
	f.m.shareLimitMu.Unlock()
}
