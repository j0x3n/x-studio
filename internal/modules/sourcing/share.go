package sourcing

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"xstudio/internal/core"
)

//go:embed share/share.html
var shareHTML []byte

var (
	reMoney      = regexp.MustCompile(`[¥￥]\s*[\d.,\-–~+]+(?:元|/\s*单)?`)
	reBrackets   = regexp.MustCompile(`（[^）]*(?:¥|￥|元|测款|起量|让利|批拿|毛利|售价|成本|超预算|DELTA|代差|引流|连带|加购|凑单|替补|备选|破零|复用|朋友|档口|替代)[^）]*）`)
	reBold       = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	forbiddenTok = []string{"¥", "￥", "测款", "起量", "让利", "批拿", "毛利", "售价", "成本", "破零", "引流", "连带", "加购", "凑单", "预算", "CPA", "万相台", "拍立淘", "小红书", "DELTA", "Mejuri", "Missoma", "Ana Luisa"}

	reNoPrivateMold   = regexp.MustCompile(`；?零私模[^；。]*`)
	reMerchantTail    = regexp.MustCompile(`；?商家定制钢丝线直接收尾`)
	reMerchantDirect  = regexp.MustCompile(`[，,]?商家定制(?:直接穿制|组装)`)
	reDupSemicolon    = regexp.MustCompile(`；{2,}`)
	reBadCommaClose   = regexp.MustCompile(`[，,]\s*）`)
	reEmptyParens     = regexp.MustCompile(`（\s*）`)
	reTrailingBadPunc = regexp.MustCompile(`[，,；;+]+\s*。`)
	reDupPlus         = regexp.MustCompile(`\+\s*\+`)
	reMultiSpace      = regexp.MustCompile(`\s{2,}`)
	reShareMediaName  = regexp.MustCompile(`^[0-9a-f]{24}\.(webp|jpg|png)$`)
)

func sanitizeSupplierSpecs(raw string) string {
	s := reBold.ReplaceAllString(raw, "$1")
	s = reBrackets.ReplaceAllString(s, "")
	s = reMoney.ReplaceAllString(s, "")
	parts := strings.Split(s, "；")
	var kept []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		skip := false
		for _, tok := range forbiddenTok {
			if strings.Contains(p, tok) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		p = strings.TrimRight(p, "，,；;。 ")
		if p != "" {
			kept = append(kept, p)
		}
	}
	res := strings.Join(kept, "；")
	if res != "" && !strings.HasSuffix(res, "。") {
		res += "。"
	}
	return res
}

func cleanShareSpecs(raw string) string {
	s := strings.ReplaceAll(raw, "现成公模", "现成")
	s = strings.ReplaceAll(s, "公模", "通用")
	s = reNoPrivateMold.ReplaceAllString(s, "")
	s = reMerchantTail.ReplaceAllString(s, "；钢丝线收尾")
	s = reMerchantDirect.ReplaceAllString(s, "")
	for _, tok := range []string{"空托点胶", "针式穿链", "点胶"} {
		s = strings.ReplaceAll(s, tok, "")
	}
	s = reBadCommaClose.ReplaceAllString(s, "）")
	s = reEmptyParens.ReplaceAllString(s, "")
	s = reDupSemicolon.ReplaceAllString(s, "；")
	s = reDupPlus.ReplaceAllString(s, "+")
	s = reTrailingBadPunc.ReplaceAllString(s, "。")
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "；;，,+ ")
	return strings.TrimSpace(s)
}

func isPureASCII(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func applyLeakBlacklist(s string, blacklist []string) string {
	if s == "" || len(blacklist) == 0 {
		return s
	}
	words := make([]string, 0, len(blacklist))
	for _, w := range blacklist {
		w = strings.TrimSpace(w)
		if w != "" {
			words = append(words, w)
		}
	}
	// 长词优先，防止短词提前打断复合品牌名。
	sort.Slice(words, func(i, j int) bool {
		return len([]rune(words[i])) > len([]rune(words[j]))
	})
	for _, w := range words {
		quoted := regexp.QuoteMeta(w)
		var pat string
		if isPureASCII(w) {
			// 纯 ASCII 词只要求前后不是英文字母，避免误伤 diameter/height 内部，同时能命中 "ete同款"。
			pat = `(?i)(?:^|[^A-Za-z])` + quoted + `(?:$|[^A-Za-z])`
			re := regexp.MustCompile(pat)
			s = re.ReplaceAllStringFunc(s, func(m string) string {
				var lead, trail string
				if len(m) > 0 && !isASCIILetter(m[0]) {
					lead = m[:1]
				}
				if len(m) > 0 && !isASCIILetter(m[len(m)-1]) {
					trail = m[len(m)-1:]
				}
				return lead + trail
			})
		} else {
			re := regexp.MustCompile(`(?i)` + quoted)
			s = re.ReplaceAllString(s, "")
		}
	}
	s = reBadCommaClose.ReplaceAllString(s, "）")
	s = reEmptyParens.ReplaceAllString(s, "")
	s = reDupSemicolon.ReplaceAllString(s, "；")
	s = reDupPlus.ReplaceAllString(s, "+")
	s = reTrailingBadPunc.ReplaceAllString(s, "。")
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "；;，,+ ")
	return strings.TrimSpace(s)
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func toShareItem(it Item, blacklist []string) ShareItem {
	imgs := make([]ShareImg, 0, len(it.Media))
	for _, md := range it.Media {
		if md.Kind != "prototype" && md.Kind != "stall_photo" && md.Kind != "extra" {
			continue
		}
		if md.ShareName == "" {
			continue
		}
		imgs = append(imgs, ShareImg{FilePath: "/media/" + md.ShareName})
	}
	specs := it.SupplierSpecs
	if strings.TrimSpace(specs) == "" {
		specs = sanitizeSupplierSpecs(it.ZhujiSpecs)
	}
	specs = cleanShareSpecs(specs)
	specs = applyLeakBlacklist(specs, blacklist)
	return ShareItem{
		Slot:      it.Slot,
		Category:  it.Category,
		Specs:     specs,
		Images:    imgs,
		QuoteLow:  it.SupplierQuoteLow,
		QuoteHigh: it.SupplierQuoteHigh,
		Note:      it.SupplierNote,
		UpdatedAt: it.SupplierUpdatedAt,
	}
}

func (m *Module) shareHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		p := r.URL.Path
		switch {
		case (r.Method == http.MethodGet || r.Method == http.MethodHead) && p == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			if r.Method == http.MethodHead {
				w.WriteHeader(http.StatusOK)
				return
			}
			_, _ = w.Write(shareHTML)
		case r.Method == http.MethodGet && p == "/api/share/items":
			m.handleShareItems(w, r)
		case r.Method == http.MethodPatch && strings.HasPrefix(p, "/api/share/items/"):
			slot := strings.TrimPrefix(p, "/api/share/items/")
			if slot == "" || strings.Contains(slot, "/") {
				http.NotFound(w, r)
				return
			}
			m.handleShareUpdateItem(w, r, slot)
		case (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(p, "/media/"):
			shareName := strings.TrimPrefix(p, "/media/")
			m.handleShareMedia(w, r, shareName)
		case (r.Method == http.MethodGet || r.Method == http.MethodHead) && p == "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
}

func (m *Module) allowSharePatch(ip string) bool {
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	m.shareLimitMu.Lock()
	defer m.shareLimitMu.Unlock()
	if m.shareHits == nil {
		m.shareHits = map[string][]time.Time{}
	}
	prev := m.shareHits[ip]
	kept := prev[:0]
	for _, ts := range prev {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= 60 {
		m.shareHits[ip] = kept
		return false
	}
	m.shareHits[ip] = append(kept, now)
	return true
}

func (m *Module) handleShareItems(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	st, err := loadSettings(m.DB)
	if err != nil {
		core.Fail(w, 500, "加载配置失败")
		return
	}
	items, err := loadItems(m.DB, "active", "", "", "", "", "")
	if err != nil {
		core.Fail(w, 500, "加载清单失败")
		return
	}
	out := make([]ShareItem, 0, len(items))
	for _, it := range items {
		if (it.Pool != "main" && it.Pool != "backup") || it.Status == "skip" {
			continue
		}
		out = append(out, toShareItem(it, st.LeakBlacklist))
	}
	core.WriteJSON(w, 200, core.Object{"items": out})
}

func parseOptionalPrice(v any) (*float64, error) {
	if v == nil {
		return nil, nil
	}
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		t := strings.TrimSpace(x)
		if t == "" {
			return nil, nil
		}
		var err error
		f, err = strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, errors.New("价格格式不正确")
		}
	default:
		return nil, errors.New("价格格式不正确")
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 1000000 {
		return nil, errors.New("价格超出有效范围")
	}
	if f == 0 {
		return nil, nil
	}
	return &f, nil
}

func (m *Module) handleShareUpdateItem(w http.ResponseWriter, r *http.Request, slot string) {
	w.Header().Set("Cache-Control", "no-store")
	ip := core.ClientIP(r)
	if !m.allowSharePatch(ip) {
		core.Fail(w, 429, "提交过于频繁，请稍后重试")
		return
	}
	slot = strings.TrimSpace(slot)
	if slot == "" {
		core.Fail(w, 400, "无效序号")
		return
	}
	var raw map[string]any
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&raw); err != nil {
		core.Fail(w, 400, "无效请求数据")
		return
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		core.Fail(w, 400, "无效请求数据")
		return
	}
	qLow, err := parseOptionalPrice(raw["quote_low"])
	if err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	qHigh, err := parseOptionalPrice(raw["quote_high"])
	if err != nil {
		core.Fail(w, 400, err.Error())
		return
	}
	if qLow == nil && qHigh != nil {
		v := *qHigh
		qLow = &v
		qHigh = nil
	} else if qLow != nil && qHigh != nil {
		if *qLow > *qHigh {
			lo, hi := *qHigh, *qLow
			qLow = &lo
			qHigh = &hi
		}
		if *qLow == *qHigh {
			qHigh = nil
		}
	}
	var note string
	if nv, ok := raw["note"].(string); ok {
		note = strings.TrimSpace(nv)
		if runes := []rune(note); len(runes) > 500 {
			note = string(runes[:500])
		}
	}
	ua := r.UserAgent()
	if runes := []rune(ua); len(runes) > 200 {
		ua = string(runes[:200])
	}

	tx, err := m.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	defer tx.Rollback()
	st, err := loadSettings(tx)
	if err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	var id int64
	var curStatus string
	err = tx.QueryRow(`SELECT id, status FROM sourcing_items WHERE slot=? AND pool IN ('main','backup') AND status != 'skip'`, slot).
		Scan(&id, &curStatus)
	if errors.Is(err, sql.ErrNoRows) {
		core.Fail(w, 404, "未找到该款式")
		return
	}
	if err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	newStatus := curStatus
	if (qLow != nil || qHigh != nil) && curStatus == "pending" {
		newStatus = "quoted"
	}
	now := core.Now()
	if _, err := tx.Exec(`
UPDATE sourcing_items SET
	supplier_quote_low=?, supplier_quote_high=?, supplier_note=?, supplier_updated_at=?,
	status=?, updated_at=?
WHERE id=?`,
		nullFloatPtr(qLow), nullFloatPtr(qHigh), note, now, newStatus, now, id); err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	if _, err := tx.Exec(`
INSERT INTO sourcing_quote_log(item_id, slot, quote_low, quote_high, note, ip, user_agent, created_at)
VALUES(?,?,?,?,?,?,?,?)`,
		id, slot, nullFloatPtr(qLow), nullFloatPtr(qHigh), note, ip, ua, now); err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	it, err := loadItemByID(tx, id)
	if err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	if err := tx.Commit(); err != nil {
		core.Fail(w, 500, "保存失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"item": toShareItem(it, st.LeakBlacklist)})
}

func (m *Module) handleShareMedia(w http.ResponseWriter, r *http.Request, shareName string) {
	if !reShareMediaName.MatchString(shareName) {
		http.NotFound(w, r)
		return
	}
	var relFile string
	err := m.DB.QueryRow(`
SELECT m.file
FROM sourcing_item_media m
JOIN sourcing_items i ON i.id = m.item_id
WHERE m.share_name = ?
  AND i.pool IN ('main','backup')
  AND i.status != 'skip'
  AND m.kind IN ('prototype','stall_photo','extra')`, shareName).Scan(&relFile)
	if err != nil || relFile == "" {
		http.NotFound(w, r)
		return
	}
	switch strings.ToLower(filepath.Ext(relFile)) {
	case ".webp":
		w.Header().Set("Content-Type", "image/webp")
	case ".jpg", ".jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	}
	core.ServeRoot(w, r, m.mediaRoot(), relFile)
}
