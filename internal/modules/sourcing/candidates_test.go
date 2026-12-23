package sourcing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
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

	"xstudio/internal/core"
	"xstudio/internal/modules/accounts"
	"xstudio/internal/modules/market"
	"xstudio/internal/modules/products"
)

func bootWithMarket(t *testing.T) *fixture {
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
	if err := os.MkdirAll(cfg.PromptDir, 0700); err != nil {
		t.Fatal(err)
	}
	c, err := core.New(cfg, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := New(c)
	if err = c.Start(accounts.New(c), products.New(c), market.New(c), m); err != nil {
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

func bearerReq(t *testing.T, f *fixture, method, path, token string, body io.Reader, contentType string, wantStatus int) []byte {
	t.Helper()
	req, err := http.NewRequest(method, f.s.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if method != "GET" && method != "HEAD" {
		req.Header.Set("X-Requested-With", "fetch")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != wantStatus {
		t.Fatalf("%s %s status=%d want %d body=%s", method, path, res.StatusCode, wantStatus, string(b))
	}
	return b
}

func TestPerceptualHashMatchesPythonPillow(t *testing.T) {
	// 确定性合成图测试
	im := image.NewNRGBA(image.Rect(0, 0, 128, 96))
	for y := 0; y < 96; y++ {
		for x := 0; x < 128; x++ {
			im.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 2) % 256),
				G: uint8((y * 2) % 256),
				B: uint8(((x + y) * 3) % 256),
				A: 255,
			})
		}
	}
	dh1, ah1 := ComputePerceptualHashes(im)
	dh2, ah2 := ComputePerceptualHashes(im)
	if len(dh1) != 16 || len(ah1) != 16 || dh1 != dh2 || ah1 != ah2 {
		t.Fatalf("hash not deterministic or bad length: %s %s vs %s %s", dh1, ah1, dh2, ah2)
	}
	// 无损合成图与 Python Pillow dedup_candidates.py 必须零误差完全一致。
	const wantSynD, wantSynA = "0408102041c38604", "000103070f1fffff"
	if dh1 != wantSynD || ah1 != wantSynA {
		t.Fatalf("synthetic hash mismatch: got d=%s a=%s, want d=%s a=%s", dh1, ah1, wantSynD, wantSynA)
	}

	// 与本机 Python Pillow dedup_candidates.py 黄金值逐张比对（跨 WebP 解码器存在 ±1–3 舍入差，门槛与 strong_dhash=5 对齐）。
	goldens := []struct {
		file  string
		dhash string
		ahash string
	}{
		{"B1_extra.webp", "33e38723d3ccb69a", "ff8f0f6ff7c08000"},
		{"B1_prototype.webp", "d99819e1d8dab5db", "f7b30387dbc0f0c0"},
		{"E1_prototype.webp", "7afcf0e8cc3c7cd0", "fffffffb0000c083"},
		{"E1_rx_png.webp", "311ada980ac38a98", "00fff0f3ff0007ff"},
		{"E1_zh_png.webp", "318a8e282efb9898", "00ff98fffd0030ff"},
	}
	qaDir := filepath.Join("..", "..", "..", ".cache", "sourcing-snapshot", "qa")
	if _, err := os.Stat(qaDir); err != nil {
		t.Skip("qa 样图目录不存在，跳过 Pillow 实图对照")
	}
	for _, g := range goldens {
		raw, err := os.ReadFile(filepath.Join(qaDir, g.file))
		if err != nil {
			t.Fatalf("read %s: %v", g.file, err)
		}
		gotD, gotA, err := ComputePerceptualHashesFromBytes(raw)
		if err != nil {
			t.Fatalf("hash %s: %v", g.file, err)
		}
		dDist := HammingHex(gotD, g.dhash)
		aDist := HammingHex(gotA, g.ahash)
		t.Logf("%s: dhash=%s (want %s dist=%d) ahash=%s (want %s dist=%d)", g.file, gotD, g.dhash, dDist, gotA, g.ahash, aDist)
		if dDist > 5 || aDist > 2 {
			t.Errorf("%s hash drift too large: dDist=%d aDist=%d", g.file, dDist, aDist)
		}
	}
}

func TestURLNormalizationAndChannel(t *testing.T) {
	u1, n1 := NormalizeSourceURL("https://www.xiaohongshu.com/explore/6ae2a833000000003703b4a2?xsec_token=abc&utm_source=app")
	u2, n2 := NormalizeSourceURL("https://www.xiaohongshu.com/discovery/item/6ae2a833000000003703b4a2?xsec_token=xyz&share_id=1")
	if u1 != "xhs:6ae2a833000000003703b4a2" || u1 != u2 || n1 != n2 || n1 != "6ae2a833000000003703b4a2" {
		t.Fatalf("XHS norm mismatch: %s/%s vs %s/%s", u1, n1, u2, n2)
	}
	sh, _ := NormalizeSourceURL("http://www.ripsalis.com/products/foo/?variant=123&utm_medium=social#bar")
	if sh != "https://ripsalis.com/products/foo" {
		t.Fatalf("shopify norm unexpected: %s", sh)
	}
	tb, _ := NormalizeSourceURL("https://item.taobao.com/item.htm?spm=a230r&id=99887766&utm_campaign=x")
	if tb != "https://item.taobao.com/item.htm?id=99887766" {
		t.Fatalf("taobao norm unexpected: %s", tb)
	}
	cases := map[string]string{
		"https://xhslink.com/o/abc":           "xhs",
		"https://www.creema.jp/item/123":      "jp",
		"https://www.29cm.co.kr/product/456":  "kr",
		"https://detail.1688.com/offer/7.html": "cn",
		"https://example.com/item/1":          "",
	}
	for u, want := range cases {
		if got := DetectChannel(u); got != want {
			t.Fatalf("DetectChannel(%s)=%q want %q", u, got, want)
		}
	}
}

func TestCandidatesFeedAgentPromoteAndShareRedline(t *testing.T) {
	f := bootWithMarket(t)

	// 1. 签发 sourcing.agent 与仅 market.ingest 两种令牌
	agentTokObj := f.req(t, "POST", "/api/market/tokens", obj{"name": "选品脚本", "scopes": []string{core.SourcingAgent}}, 201)
	agentToken := agentTokObj["token"].(string)
	ingestTokObj := f.req(t, "POST", "/api/market/tokens", obj{"name": "采集脚本", "scopes": []string{core.MarketIngest}}, 201)
	ingestToken := ingestTokObj["token"].(string)

	// 仅 market.ingest 令牌访问 agent 接口必须 401
	bearerReq(t, f, "GET", "/api/sourcing/agent/known", ingestToken, nil, "", 401)
	// sourcing.agent 令牌访问普通登录接口必须 401
	bearerReq(t, f, "GET", "/api/sourcing/items", agentToken, nil, "", 401)

	// 2. 投喂与去重
	feedRes := f.req(t, "POST", "/api/sourcing/feed", obj{
		"url":  "https://www.xiaohongshu.com/explore/111111111111111111111111?xsec_token=aaa",
		"note": "好看耳骨夹",
	}, 201)
	feedItem := feedRes["item"].(map[string]any)
	feedID := int64(feedItem["id"].(float64))
	// 相同 note_id 换 xsec_token 应判重复
	dupFeed := f.req(t, "POST", "/api/sourcing/feed", obj{
		"url": "https://www.xiaohongshu.com/discovery/item/111111111111111111111111?xsec_token=bbb",
	}, 200)
	if dupFeed["duplicate"] != true {
		t.Fatalf("expected duplicate feed, got %+v", dupFeed)
	}
	// agent 拉 pending feed
	afBytes := bearerReq(t, f, "GET", "/api/sourcing/agent/feed", agentToken, nil, "", 200)
	var afResp struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(afBytes, &afResp)
	if afResp.Total != 1 {
		t.Fatalf("expected 1 pending feed, got %d", afResp.Total)
	}

	// 3. agent 推送 5 条候选（含 1 条重复 XHS URL，应落库 4 条）
	pushPayload := obj{
		"candidates": []obj{
			{
				"batch_date":    "2026-12-23",
				"channel":       "xhs",
				"platform":      "小红书",
				"source_url":    "https://www.xiaohongshu.com/explore/111111111111111111111111?xsec_token=t1",
				"title":         "极简无痛珍珠耳骨夹",
				"category":      "耳骨夹",
				"price_hint":    59,
				"cjk_style_tag": "JP-极简通勤",
				"cjk_fit_score": 88,
				"cjk_fit_detail": obj{
					"asian_tone": 16, "daily_wear": 15, "pearl_focus": 18,
					"craft_simple": 14, "visual_hook": 13, "price_fit": 12,
				},
				"craft_grade":    "A",
				"adapt_note":     "S925 耳夹托 + 淡水小米珠",
				"trend_stage":    "EARLY_TREND",
				"recheck_due_on": "2026-12-30",
			},
			{
				"batch_date": "2026-12-23", "channel": "xhs",
				"source_url": "https://www.xiaohongshu.com/discovery/item/111111111111111111111111?xsec_token=t2",
				"title":      "极简无痛珍珠耳骨夹（重复URL）", "category": "耳骨夹", "cjk_fit_score": 90,
			},
			{
				"batch_date": "2026-12-23", "channel": "jp",
				"source_url": "https://www.creema.jp/item/222222/?utm_source=x",
				"title":      "日系细链锁骨链", "category": "项链", "cjk_fit_score": 76,
			},
			{
				"batch_date": "2026-12-23", "channel": "kr",
				"source_url": "https://www.29cm.co.kr/product/333333",
				"title":      "清冷叠戴手链", "category": "手链", "cjk_fit_score": 72,
			},
			{
				"batch_date": "2026-12-23", "channel": "cn",
				"source_url": "https://detail.1688.com/offer/444444.html",
				"title":      "新中式珍珠胸针", "category": "胸针", "cjk_fit_score": 69,
			},
		},
	}
	pb, _ := json.Marshal(pushPayload)
	pushRespB := bearerReq(t, f, "POST", "/api/sourcing/agent/candidates", agentToken, bytes.NewReader(pb), "application/json", 200)
	var pushResp struct {
		CreatedCount int `json:"created_count"`
		UpdatedCount int `json:"updated_count"`
		Results      []struct {
			ID      int64  `json:"id"`
			Created bool   `json:"created"`
			State   string `json:"state"`
		} `json:"results"`
	}
	if err := json.Unmarshal(pushRespB, &pushResp); err != nil {
		t.Fatal(err)
	}
	if pushResp.CreatedCount != 4 || pushResp.UpdatedCount != 1 {
		t.Fatalf("expected created=4 updated=1, got %+v", pushResp)
	}
	cand1ID := pushResp.Results[0].ID
	cand2ID := pushResp.Results[2].ID
	cand3ID := pushResp.Results[3].ID

	// 更新 feed 状态为 fetched
	fsBody, _ := json.Marshal(obj{"id": feedID, "status": "fetched", "candidate_id": cand1ID})
	bearerReq(t, f, "POST", "/api/sourcing/agent/feed-status", agentToken, bytes.NewReader(fsBody), "application/json", 200)

	// 4. 上传候选 source 图
	uploadCandMedia := func(cid int64, kind string, data []byte) map[string]any {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("candidate_id", fmt.Sprintf("%d", cid))
		_ = mw.WriteField("kind", kind)
		fw, _ := mw.CreateFormFile("file", "src.png")
		_, _ = fw.Write(data)
		_ = mw.Close()
		rb := bearerReq(t, f, "POST", "/api/sourcing/agent/media", agentToken, &buf, mw.FormDataContentType(), 201)
		var out map[string]any
		_ = json.Unmarshal(rb, &out)
		return out
	}
	srcMedia := uploadCandMedia(cand1ID, "source", makePNGBytes(t, 900, 900))
	if srcMedia["dhash"] == "" || srcMedia["ahash"] == "" {
		t.Fatalf("candidate media missing hashes: %+v", srcMedia)
	}

	// 候选图片在商家域下绝不可达（404）
	candShareRes, _ := hostReq(t, f, "GET", "quote.localhost", "/media/"+filepath.Base(srcMedia["file_path"].(string)), "", "")
	if candShareRes.StatusCode != 404 {
		t.Fatalf("candidate media must be 404 on quote host, got %d", candShareRes.StatusCode)
	}

	// 5. 审图：cand1 -> queued, cand2 -> dismissed, cand3 -> inspiration -> undo 恢复 inbox
	f.req(t, "POST", fmt.Sprintf("/api/sourcing/candidates/%d/triage", cand1ID), obj{"state": "queued"}, 200)
	f.req(t, "POST", fmt.Sprintf("/api/sourcing/candidates/%d/triage", cand2ID), obj{"state": "dismissed"}, 200)
	f.req(t, "POST", fmt.Sprintf("/api/sourcing/candidates/%d/triage", cand3ID), obj{"state": "inspiration"}, 200)
	undoRes := f.req(t, "POST", fmt.Sprintf("/api/sourcing/candidates/%d/triage", cand3ID), obj{"undo": true}, 200)
	if undoRes["candidate"].(map[string]any)["state"] != "inbox" {
		t.Fatalf("expected undo to restore inbox, got %+v", undoRes)
	}

	// 再次推送重复 cand1 不得覆盖 queued 状态
	rePushB, _ := json.Marshal(obj{"candidates": []obj{{"source_url": "https://www.xiaohongshu.com/explore/111111111111111111111111?xsec_token=t9", "title": "刷新标题"}}})
	reRespB := bearerReq(t, f, "POST", "/api/sourcing/agent/candidates", agentToken, bytes.NewReader(rePushB), "application/json", 200)
	if !strings.Contains(string(reRespB), `"state":"queued"`) {
		t.Fatalf("upsert overwrote queued state: %s", string(reRespB))
	}

	// 6. agent/known 返回 urls、url_entries、note_ids、images 与 6 品类 gaps
	knownB := bearerReq(t, f, "GET", "/api/sourcing/agent/known", agentToken, nil, "", 200)
	var known struct {
		URLs       []string         `json:"urls"`
		URLEntries []map[string]any `json:"url_entries"`
		NoteIDs    []string         `json:"note_ids"`
		Images     []map[string]any `json:"images"`
		Gaps       []CategoryGap    `json:"gaps"`
	}
	_ = json.Unmarshal(knownB, &known)
	if len(known.URLs) < 4 || len(known.URLEntries) < 4 || len(known.NoteIDs) != 1 || len(known.Images) < 1 || len(known.Gaps) != 6 {
		t.Fatalf("unexpected known resp: urls=%d entries=%d nids=%d imgs=%d gaps=%d", len(known.URLs), len(known.URLEntries), len(known.NoteIDs), len(known.Images), len(known.Gaps))
	}

	// 7. agent/queue 仅返回 queued 且带短期签名 download_url
	qB := bearerReq(t, f, "GET", "/api/sourcing/agent/queue", agentToken, nil, "", 200)
	var qResp struct {
		Total int         `json:"total"`
		Items []Candidate `json:"items"`
	}
	if err := json.Unmarshal(qB, &qResp); err != nil {
		t.Fatal(err)
	}
	if qResp.Total != 1 || qResp.Items[0].ID != cand1ID || len(qResp.Items[0].Media) != 1 {
		t.Fatalf("unexpected agent queue: %+v", qResp)
	}
	dlURL := qResp.Items[0].Media[0].DownloadURL
	if !strings.HasPrefix(dlURL, "/api/sourcing/agent/media?") {
		t.Fatalf("unexpected download_url: %s", dlURL)
	}
	// 有效签名 + Bearer 令牌 -> 200 WebP
	dlBytes := bearerReq(t, f, "GET", dlURL, agentToken, nil, "", 200)
	if !isValidWebP(dlBytes) {
		t.Fatal("downloaded candidate image is not valid WebP")
	}
	// 篡改签名 -> 403
	bearerReq(t, f, "GET", dlURL+"0", agentToken, nil, "", 403)

	// 8. agent/pailitao 回传竞品 JSON + zh_png + rx_png（含黑名单词检验商家端脱敏）
	var pBuf bytes.Buffer
	pmw := multipart.NewWriter(&pBuf)
	_ = pmw.WriteField("candidate_id", fmt.Sprintf("%d", cand1ID))
	_ = pmw.WriteField("status", "done")
	_ = pmw.WriteField("result", `{"match_level":"低同款","opportunity_code":"A1","rexiao_min_price":48,"rexiao_max_sales":"200+","evidence_summary":"蓝海可做","zhuji_specs":"参考 ripsalis 无痛耳骨夹，淡水小米珠 3mm，¥15 拿样","competitors":[{"tab":"热销","rank":1,"shop_name":"测试店","price_cny":48,"sales_text":"200+","sales_est":200,"title_seen":"珍珠耳骨夹","material_label":"淡水","is_match":"近似"}]}`)
	zhW, _ := pmw.CreateFormFile("zh_png", "zh.png")
	_, _ = zhW.Write(makePNGBytes(t, 400, 600))
	rxW, _ := pmw.CreateFormFile("rx_png", "rx.png")
	_, _ = rxW.Write(makePNGBytes(t, 400, 600))
	_ = pmw.Close()
	bearerReq(t, f, "POST", "/api/sourcing/agent/pailitao", agentToken, &pBuf, pmw.FormDataContentType(), 200)

	// 9. promote-preview -> promote 转正（耳骨夹主推得 EC1）
	prev := f.req(t, "GET", fmt.Sprintf("/api/sourcing/candidates/%d/promote-preview?pool=main", cand1ID), nil, 200)
	if prev["next_slot"] != "EC1" {
		t.Fatalf("expected preview slot EC1, got %+v", prev)
	}
	prom := f.req(t, "POST", fmt.Sprintf("/api/sourcing/candidates/%d/promote", cand1ID), obj{"pool": "main"}, 201)
	if prom["slot"] != "EC1" {
		t.Fatalf("expected promoted slot EC1, got %+v", prom)
	}
	// 重复转正返回 409
	f.req(t, "POST", fmt.Sprintf("/api/sourcing/candidates/%d/promote", cand1ID), obj{"pool": "main"}, 409)

	// 10. 商家端红线验收：EC1 自动可见、严格 8 字段、脱敏去掉 ripsalis 与 ¥15、仅 prototype 1 张不透明 WebP
	shRes, shBody := hostReq(t, f, "GET", "quote.localhost", "/api/share/items", "", "")
	if shRes.StatusCode != 200 {
		t.Fatalf("share items status=%d body=%s", shRes.StatusCode, string(shBody))
	}
	var shResp struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(shBody, &shResp); err != nil {
		t.Fatal(err)
	}
	shItems := shResp.Items
	if len(shItems) != 1 {
		t.Fatalf("expected 1 share item after promote, got %d: %s", len(shItems), string(shBody))
	}
	it := shItems[0]
	if len(it) != 8 {
		t.Fatalf("share item must have exactly 8 keys, got %d: %+v", len(it), it)
	}
	if it["slot"] != "EC1" {
		t.Fatalf("expected EC1 on share host, got %+v", it["slot"])
	}
	specs := it["specs"].(string)
	if strings.Contains(strings.ToLower(specs), "ripsalis") || strings.Contains(specs, "¥") {
		t.Fatalf("share specs leaked forbidden content: %q", specs)
	}
	imgs := it["images"].([]any)
	if len(imgs) != 1 {
		t.Fatalf("expected only 1 prototype image (no rx_png/zh_png), got %d: %+v", len(imgs), imgs)
	}
	fp := imgs[0].(map[string]any)["file_path"].(string)
	if !regexp.MustCompile(`^/media/[0-9a-f]{24}\.webp$`).MatchString(fp) {
		t.Fatalf("unexpected opaque share media path: %s", fp)
	}
	imgRes, imgBytes := hostReq(t, f, "GET", "quote.localhost", fp, "", "")
	if imgRes.StatusCode != 200 || !isValidWebP(imgBytes) {
		t.Fatalf("share image fetch failed: status=%d valid=%v", imgRes.StatusCode, isValidWebP(imgBytes))
	}
}
