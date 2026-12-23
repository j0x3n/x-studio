package market

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"xstudio/internal/core"
	"xstudio/internal/modules/tasks"
)

type advice struct {
	ID          int64    `json:"id"`
	ShopID      int64    `json:"shop_id"`
	ListingID   *int64   `json:"listing_id"`
	Rule        string   `json:"rule"`
	Keyword     string   `json:"keyword"`
	Level       string   `json:"level"`
	Facts       []string `json:"facts"`
	Guesses     []string `json:"guesses"`
	Missing     []string `json:"missing"`
	Explain     string   `json:"explain"`
	Status      string   `json:"status"`
	TaskID      *int64   `json:"task_id"`
	CreatedAt   string   `json:"created_at"`
	UpdatedAt   string   `json:"updated_at"`
	ProductID   *int64   `json:"product_id,omitempty"`
	ProductName *string  `json:"product_name,omitempty"`
}
type evidence struct {
	ID        string `json:"id"`
	ListingID *int64 `json:"listing_id"`
	Fact      string `json:"fact"`
}
type suggestion struct {
	ListingID *int64   `json:"listing_id"`
	Rule      string   `json:"rule"`
	Keyword   string   `json:"keyword"`
	Level     string   `json:"level"`
	Evidence  []string `json:"evidence"`
	Guesses   []string `json:"guesses"`
	Missing   []string `json:"missing"`
}

const advicePrompt = `根据提供的店铺运营数据给出建议。数据可能缺失或陈旧，不能自行设定阈值、虚构事实、因果或证据。只返回 JSON 对象 {"items":[{"listing_id":数字或null,"rule":"简短中文建议标题","keyword":"","level":"info|warn|action","evidence":["证据id"],"guesses":["明确标注推测的建议或原因"],"missing":["缺失信息"]}]}。每条建议必须引用至少一条属于该商品或店铺的证据，不要在猜测和缺失信息中声称确定的数字。可返回空数组。`

func (m *Module) queueDiagnose(shop, uid int64) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	tx, err := m.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	var status string
	err = tx.QueryRow("SELECT id,status FROM jobs WHERE kind='market.diagnose' AND target_type='shop' AND target_id=? AND status IN ('queued','running') ORDER BY id DESC LIMIT 1", shop).Scan(&id, &status)
	if err == nil {
		if status == "running" {
			_, err = tx.Exec("UPDATE jobs SET params=json_set(params,'$.rerun',1) WHERE id=?", id)
		}
	} else if err == sql.ErrNoRows {
		var res sql.Result
		res, err = tx.Exec("INSERT INTO jobs(kind,target_type,target_id,user_id,params,status,created_at,steps) VALUES('market.diagnose','shop',?,?,'{}','queued',?,'diagnose')", shop, uid, core.Now())
		if err == nil {
			id, err = res.LastInsertId()
		}
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec("INSERT INTO audit_log(at,user_id,action,target_type,target_id,detail,ip) VALUES(?,?,'market.diagnose.queue','shop',?,?,'')", core.Now(), uid, shop, core.JS(core.Object{"job_id": id}))
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, err
	}
	m.Wake()
	return id, nil
}
func (m *Module) scheduleDiagnose(shop, uid int64) {
	if _, err := m.queueDiagnose(shop, uid); err != nil {
		m.AuditUser(uid, "", "market.diagnose.queue_failed", "shop", shop, core.Object{"error": err.Error()})
	}
}
func (m *Module) recomputeAdvice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ShopID int64 `json:"shop_id"`
	}
	if !core.Decode(w, r, &in) || !m.requireShop(w, r, in.ShopID) {
		return
	}
	id, err := m.queueDiagnose(in.ShopID, core.CurrentUser(r).ID)
	if err != nil {
		core.Fail(w, 500, "创建诊断任务失败")
		return
	}
	var status string
	if err = m.DB.QueryRow("SELECT status FROM jobs WHERE id=?", id).Scan(&status); err != nil {
		core.Fail(w, 500, "读取任务失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"job_id": id, "status": status})
}
func (m *Module) latestAdviceJob(w http.ResponseWriter, r *http.Request) {
	shop := queryShop(r)
	if !m.requireShop(w, r, shop) {
		return
	}
	j, e := core.ScanJob(m.DB.QueryRow("SELECT "+core.JobColumns+" FROM jobs WHERE kind='market.diagnose' AND target_type='shop' AND target_id=? ORDER BY id DESC LIMIT 1", shop))
	if e == sql.ErrNoRows {
		core.WriteJSON(w, 200, core.Object{"job": nil})
		return
	}
	if e != nil {
		core.Fail(w, 500, "读取任务失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"job": j})
}
func (m *Module) collectEvidence(qtx *sql.Tx, shop int64) ([]evidence, error) {
	out := []evidence{}
	from := addDays(chinaToday(), -29)
	to := chinaToday()
	queries := []struct {
		sql  string
		args []any
	}{
		{`SELECT d.id,d.listing_id,d.date,d.impressions,d.clicks,d.uv,d.add_cart,d.orders,d.gmv_cents FROM listing_daily d JOIN listings l ON l.id=d.listing_id WHERE l.shop_id=? AND d.date BETWEEN ? AND ? ORDER BY d.date DESC,d.id DESC LIMIT 1001`, []any{shop, from, to}},
		{`SELECT id,listing_id,date,cost_cents,impressions,clicks,orders,gmv_cents,campaign,keyword FROM ad_daily WHERE shop_id=? AND date BETWEEN ? AND ? ORDER BY date DESC,id DESC LIMIT 1001`, []any{shop, from, to}},
		{`SELECT id,NULL,date,word,search_volume,clicks,ctr_bps,cvr_bps,competition FROM market_keywords WHERE shop_id=? AND date BETWEEN ? AND ? ORDER BY date DESC,id DESC LIMIT 1001`, []any{shop, from, to}},
		{`SELECT id,NULL,date,keyword,rank,title,price_cents,sales_text,sales,shop_name,material FROM competitor_items WHERE shop_id=? AND date BETWEEN ? AND ? ORDER BY date DESC,id DESC LIMIT 1001`, []any{shop, from, to}},
		{`SELECT id,NULL,captured_at,kind,source,created_at FROM market_snapshots WHERE shop_id=? AND created_at>=? ORDER BY id DESC LIMIT 1001`, []any{shop, from}},
		{`SELECT shop_id,NULL,updated_at,daily_budget_cents FROM market_shop_settings WHERE shop_id=? LIMIT 1001`, []any{shop}},
		{`SELECT l.id,l.id,l.updated_at,p.name,l.status,l.created_at,json_extract(p.info,'$.price') AS price,json_extract(p.info,'$.style') AS style FROM listings l JOIN products p ON p.id=l.product_id WHERE l.shop_id=? ORDER BY l.id LIMIT 1001`, []any{shop}},
		{`SELECT min(d.id),d.listing_id,? || ' 至 ' || ? AS period,CASE WHEN count(d.impressions)=count(*) THEN sum(d.impressions) END AS impressions,CASE WHEN count(d.clicks)=count(*) THEN sum(d.clicks) END AS clicks,CASE WHEN count(d.orders)=count(*) THEN sum(d.orders) END AS orders,CASE WHEN count(d.gmv_cents)=count(*) THEN sum(d.gmv_cents) END AS gmv_cents,CASE WHEN count(d.clicks)=count(*) AND count(d.impressions)=count(*) AND sum(d.impressions)>0 THEN round(10000.0*sum(d.clicks)/sum(d.impressions),2) END AS ctr_bps FROM listing_daily d JOIN listings l ON l.id=d.listing_id WHERE l.shop_id=? AND d.date BETWEEN ? AND ? GROUP BY d.listing_id ORDER BY d.listing_id LIMIT 1001`, []any{from, to, shop, from, to}},
	}
	for i, q := range queries {
		rows, err := qtx.Query(q.sql, q.args...)
		if err != nil {
			return nil, err
		}
		cols, _ := rows.Columns()
		count := 0
		for rows.Next() {
			count++
			if count > 1000 {
				rows.Close()
				return nil, fmt.Errorf("近30天数据超过单次诊断上限，请缩小数据范围")
			}
			v := make([]any, len(cols))
			ptr := make([]any, len(cols))
			for j := range v {
				ptr[j] = &v[j]
			}
			if err = rows.Scan(ptr...); err != nil {
				rows.Close()
				return nil, err
			}
			var lid *int64
			if n, ok := v[1].(int64); ok {
				lid = &n
			}
			labels := map[string]string{"date": "日期", "captured_at": "采集时间", "created_at": "导入时间", "updated_at": "设置更新时间", "kind": "数据类型", "source": "来源", "impressions": "曝光", "clicks": "点击", "uv": "访客", "add_cart": "加购", "orders": "成交", "gmv_cents": "成交额（分）", "cost_cents": "花费（分）", "campaign": "推广计划", "keyword": "关键词", "word": "关键词", "search_volume": "搜索量", "ctr_bps": "点击率（万分比）", "cvr_bps": "转化率（万分比）", "competition": "竞争度", "rank": "排名", "title": "标题", "price_cents": "价格（分）", "sales_text": "销量原文", "sales": "销量", "shop_name": "店铺", "material": "材质描述", "daily_budget_cents": "日预算（分）"}
			parts := []string{}
			for k := 2; k < len(cols); k++ {
				value := v[k]
				display := "未提供"
				if value != nil {
					display = fmt.Sprint(value)
				}
				label := labels[cols[k]]
				if label == "" {
					label = cols[k]
				}
				parts = append(parts, label+"："+display)
			}
			kinds := []string{"商品日数据", "推广日数据", "关键词数据", "竞品数据", "采集记录", "店铺设置", "商品资料", "商品近30天汇总"}
			out = append(out, evidence{ID: fmt.Sprintf("%d:%v", i, v[0]), ListingID: lid, Fact: kinds[i] + "：" + strings.Join(parts, "，")})
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func adviceAuthorizedTx(tx *sql.Tx, uid, shop int64) (bool, error) {
	u, err := core.ScanUser(tx.QueryRow(core.UserQuery+" WHERE u.id=?", uid))
	if err != nil {
		return false, err
	}
	if u.Disabled || u.Role.Scope == "shares" || !u.Has(core.OpsAdvice) {
		return false, nil
	}
	if u.Role.Key == "admin" {
		return true, nil
	}
	if u.Role.Scope != "shops" {
		return false, nil
	}
	var n int
	err = tx.QueryRow("SELECT count(*) FROM user_shops WHERE user_id=? AND shop_id=?", uid, shop).Scan(&n)
	return n > 0, err
}
func (m *Module) diagnose(ctx context.Context, j core.Job) error {
	for {
		retry, err := m.diagnoseOnce(ctx, j)
		if err != nil {
			return err
		}
		if !retry {
			return nil
		}
	}
}
func (m *Module) diagnoseOnce(ctx context.Context, j core.Job) (bool, error) {
	_, _ = m.DB.Exec("UPDATE jobs SET progress=10,message='正在读取店铺数据' WHERE id=?", j.ID)
	u, err := m.User(j.UserID)
	if err != nil || u.Disabled || u.Role.Scope == "shares" || !u.Has(core.OpsAdvice) || !m.CanShop(u, j.TargetID) {
		return false, fmt.Errorf("诊断任务的账号已失去权限")
	}
	policy := m.SettingWithDefaults("market")
	snapshot, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	if _, err = snapshot.Exec("UPDATE jobs SET params=json_set(params,'$.rerun',0) WHERE id=?", j.ID); err != nil {
		snapshot.Rollback()
		return false, err
	}
	ev, err := m.collectEvidence(snapshot, j.TargetID)
	if err != nil {
		snapshot.Rollback()
		return false, err
	}
	if err = snapshot.Commit(); err != nil {
		return false, err
	}
	hasData := false
	for _, e := range ev {
		if strings.HasPrefix(e.ID, "0:") || strings.HasPrefix(e.ID, "1:") || strings.HasPrefix(e.ID, "2:") || strings.HasPrefix(e.ID, "3:") {
			hasData = true
			break
		}
	}
	if !hasData && j.ID != 0 {
		m.mu.Lock()
		tx, e := m.DB.BeginTx(ctx, nil)
		if e != nil {
			m.mu.Unlock()
			return false, e
		}
		var rerun int
		e = tx.QueryRow("SELECT coalesce(json_extract(params,'$.rerun'),0) FROM jobs WHERE id=?", j.ID).Scan(&rerun)
		if e == nil && rerun == 0 {
			_, e = tx.Exec("UPDATE jobs SET status='done',progress=100,message='暂无可诊断数据，请先导入数据',finished_at=? WHERE id=?", core.Now(), j.ID)
		}
		if e == nil {
			e = tx.Commit()
		} else {
			tx.Rollback()
		}
		m.mu.Unlock()
		if e != nil {
			return false, e
		}
		return rerun != 0, nil
	}
	_, _ = m.DB.Exec("UPDATE jobs SET progress=30,message='正在分析数据' WHERE id=?", j.ID)
	var result struct {
		Items []suggestion `json:"items"`
	}
	ctx = core.WithAIActor(core.WithTextProvider(ctx, m.WorkbenchTextProvider()), core.AIActor{UserID: j.UserID, JobID: j.ID, Feature: "ops_advice"})
	if err = m.VisionJSON(ctx, advicePrompt, core.Object{"shop_id": j.TargetID, "from": addDays(chinaToday(), -29), "to": chinaToday(), "evidence": ev, "configured_business_rules": policy}, nil, &result); err != nil {
		return false, err
	}
	if result.Items == nil {
		return false, fmt.Errorf("诊断结果缺少建议列表")
	}
	if len(result.Items) > 100 {
		return false, fmt.Errorf("诊断结果过多")
	}
	byID := map[string]evidence{}
	for _, e := range ev {
		byID[e.ID] = e
	}
	type prepared struct {
		s           suggestion
		facts       []string
		fingerprint string
	}
	all := []prepared{}
	seen := map[string]bool{}
	for _, s := range result.Items {
		if s.Level != "info" && s.Level != "warn" && s.Level != "action" {
			return false, fmt.Errorf("诊断结果等级无效")
		}
		if strings.TrimSpace(s.Rule) == "" || len(s.Rule) > 100 || len(s.Keyword) > 200 || len(s.Evidence) == 0 || len(s.Evidence) > 30 {
			return false, fmt.Errorf("诊断结果依据无效")
		}
		facts := []string{}
		for _, id := range s.Evidence {
			e, ok := byID[id]
			if !ok || e.ListingID != nil && (s.ListingID == nil || *e.ListingID != *s.ListingID) {
				return false, fmt.Errorf("诊断结果引用了无效依据")
			}
			facts = append(facts, e.Fact)
		}
		if s.ListingID != nil {
			var n int
			if err = m.DB.QueryRow("SELECT count(*) FROM listings WHERE id=? AND shop_id=?", *s.ListingID, j.TargetID).Scan(&n); err != nil || n == 0 {
				return false, fmt.Errorf("诊断结果商品无效")
			}
		}
		if s.Guesses == nil {
			s.Guesses = []string{}
		}
		if s.Missing == nil {
			s.Missing = []string{}
		}
		if len(s.Guesses) > 20 || len(s.Missing) > 20 {
			return false, fmt.Errorf("诊断结果内容过长")
		}
		for _, v := range append(append([]string{}, s.Guesses...), s.Missing...) {
			if len(v) > 1000 {
				return false, fmt.Errorf("诊断结果内容过长")
			}
		}
		stableFacts := append([]string{}, facts...)
		sort.Strings(stableFacts)
		b, _ := json.Marshal(struct {
			ListingID *int64
			Rule      string
			Keyword   string
			Facts     []string
		}{s.ListingID, s.Rule, s.Keyword, stableFacts})
		h := sha256.Sum256(b)
		fp := hex.EncodeToString(h[:])
		if seen[fp] {
			continue
		}
		seen[fp] = true
		all = append(all, prepared{s, facts, fp})
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	tx, err := m.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	allowed, e := adviceAuthorizedTx(tx, j.UserID, j.TargetID)
	if e != nil {
		return false, e
	}
	if !allowed {
		return false, fmt.Errorf("诊断任务的账号已失去权限")
	}
	var rerun int
	if j.ID != 0 {
		if err = tx.QueryRow("SELECT coalesce(json_extract(params,'$.rerun'),0) FROM jobs WHERE id=?", j.ID).Scan(&rerun); err != nil {
			return false, err
		}
	}
	if rerun != 0 {
		return true, nil
	}
	now := core.Now()
	if _, err = tx.Exec("UPDATE market_advice SET status='expired',updated_at=? WHERE shop_id=? AND status='open'", now, j.TargetID); err != nil {
		return false, err
	}
	for _, p := range all {
		_, err = tx.Exec(`INSERT INTO market_advice(shop_id,listing_id,fingerprint,rule,keyword,level,facts,guesses,missing,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(shop_id,fingerprint) DO UPDATE SET status=CASE WHEN market_advice.status='expired' THEN 'open' ELSE market_advice.status END,updated_at=excluded.updated_at`, j.TargetID, p.s.ListingID, p.fingerprint, p.s.Rule, p.s.Keyword, p.s.Level, core.JS(p.facts), core.JS(p.s.Guesses), core.JS(p.s.Missing), now, now)
		if err != nil {
			return false, err
		}
	}
	if _, err = tx.Exec("INSERT INTO audit_log(at,user_id,action,target_type,target_id,detail,ip) VALUES(?,?,'market.diagnose.complete','shop',?,?, '')", now, j.UserID, j.TargetID, core.JS(core.Object{"job_id": j.ID, "count": len(all)})); err != nil {
		return false, err
	}
	if j.ID != 0 {
		if _, err = tx.Exec("UPDATE jobs SET status='done',progress=100,message='诊断完成',result=?,finished_at=? WHERE id=?", core.JS(core.Object{"count": len(all)}), core.Now(), j.ID); err != nil {
			return false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	_, _ = m.DB.Exec("UPDATE jobs SET message='诊断完成',result=? WHERE id=?", core.JS(core.Object{"count": len(all)}), j.ID)
	return false, nil
}
func (m *Module) listAdvice(w http.ResponseWriter, r *http.Request) {
	shop := queryShop(r)
	if !m.requireShop(w, r, shop) {
		return
	}
	where := "a.shop_id=?"
	args := []any{shop}
	if v := r.URL.Query().Get("listing_id"); v != "" {
		id, e := strconv.ParseInt(v, 10, 64)
		if e != nil || id < 1 {
			core.Fail(w, 400, "商品不正确")
			return
		}
		where += " AND a.listing_id=?"
		args = append(args, id)
	}
	if v := r.URL.Query().Get("status"); v != "" {
		if v != "open" && v != "done" && v != "ignored" && v != "expired" {
			core.Fail(w, 400, "状态不正确")
			return
		}
		where += " AND a.status=?"
		args = append(args, v)
	}
	var total int
	if err := m.DB.QueryRow("SELECT count(*) FROM market_advice a WHERE "+where, args...).Scan(&total); err != nil {
		core.Fail(w, 500, "读取建议失败")
		return
	}
	off, size := core.Page(r)
	args = append(args, size, off)
	rows, err := m.DB.Query(`SELECT a.id,a.shop_id,a.listing_id,a.rule,a.keyword,a.level,a.facts,a.guesses,a.missing,a.explain,a.status,a.task_id,a.created_at,a.updated_at,l.product_id,p.name FROM market_advice a LEFT JOIN listings l ON l.id=a.listing_id LEFT JOIN products p ON p.id=l.product_id WHERE `+where+` ORDER BY a.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		core.Fail(w, 500, "读取建议失败")
		return
	}
	defer rows.Close()
	items := []advice{}
	for rows.Next() {
		var a advice
		var f, g, mi string
		if rows.Scan(&a.ID, &a.ShopID, &a.ListingID, &a.Rule, &a.Keyword, &a.Level, &f, &g, &mi, &a.Explain, &a.Status, &a.TaskID, &a.CreatedAt, &a.UpdatedAt, &a.ProductID, &a.ProductName) != nil {
			core.Fail(w, 500, "读取建议失败")
			return
		}
		_ = json.Unmarshal([]byte(f), &a.Facts)
		_ = json.Unmarshal([]byte(g), &a.Guesses)
		_ = json.Unmarshal([]byte(mi), &a.Missing)
		items = append(items, a)
	}
	if rows.Err() != nil {
		core.Fail(w, 500, "读取建议失败")
		return
	}
	rows.Close()
	for i := range items {
		if items[i].TaskID != nil {
			lid := int64(0)
			if items[i].ListingID != nil {
				lid = *items[i].ListingID
			}
			ok, e := tasks.CanLinkAdviceTask(m.DB, core.CurrentUser(r), *items[i].TaskID, lid)
			if e != nil {
				core.Fail(w, 500, "读取关联任务失败")
				return
			}
			if !ok {
				items[i].TaskID = nil
			}
		}
	}
	core.WriteJSON(w, 200, core.Object{"items": items, "total": total})
}
func (m *Module) adviceShop(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var shop int64
	err := m.DB.QueryRow("SELECT shop_id FROM market_advice WHERE id=?", id).Scan(&shop)
	if err == sql.ErrNoRows {
		core.Fail(w, 404, "建议不存在")
		return 0, 0, false
	}
	if err != nil {
		core.Fail(w, 500, "读取建议失败")
		return 0, 0, false
	}
	return id, shop, m.requireShop(w, r, shop)
}
func (m *Module) explainAdvice(w http.ResponseWriter, r *http.Request) {
	id, shop, ok := m.adviceShop(w, r)
	if !ok {
		return
	}
	var facts, guesses, missing string
	if err := m.DB.QueryRow("SELECT facts,guesses,missing FROM market_advice WHERE id=?", id).Scan(&facts, &guesses, &missing); err != nil {
		core.Fail(w, 500, "读取建议失败")
		return
	}
	var out struct {
		Explain string `json:"explain"`
	}
	ctx := core.WithAIActor(core.WithTextProvider(r.Context(), m.WorkbenchTextProvider()), core.AIActor{UserID: core.CurrentUser(r).ID, Feature: "ops_advice"})
	err := m.VisionJSON(ctx, "解释这条运营建议，只能使用给出的依据；明确区分事实、推测和缺失，不得编造数字或阈值。返回 JSON 对象 {\"explain\":\"...\"}。", core.Object{"facts": json.RawMessage(facts), "guesses": json.RawMessage(guesses), "missing": json.RawMessage(missing)}, nil, &out)
	if err != nil || strings.TrimSpace(out.Explain) == "" {
		if err != nil {
			core.Fail(w, 502, m.SafeAIError(err.Error()))
		} else {
			core.Fail(w, 502, "解释生成失败，请重试")
		}
		return
	}
	tx, e := m.DB.Begin()
	if e != nil {
		core.Fail(w, 500, "保存解释失败")
		return
	}
	defer tx.Rollback()
	allowed, e := adviceAuthorizedTx(tx, core.CurrentUser(r).ID, shop)
	if e != nil || !allowed {
		core.Fail(w, 403, "没有此操作的权限")
		return
	}
	var f, g, mi string
	if e = tx.QueryRow("SELECT facts,guesses,missing FROM market_advice WHERE id=? AND shop_id=?", id, shop).Scan(&f, &g, &mi); e != nil || f != facts || g != guesses || mi != missing {
		core.Fail(w, 409, "建议已变化，请重试")
		return
	}
	if _, e = tx.Exec("UPDATE market_advice SET explain=?,updated_at=? WHERE id=?", out.Explain, core.Now(), id); e == nil {
		e = core.AuditTx(tx, r, "market.advice.explain", "market_advice", id, nil)
	}
	if e != nil || tx.Commit() != nil {
		core.Fail(w, 500, "保存解释失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"explain": out.Explain})
}
func (m *Module) patchAdvice(w http.ResponseWriter, r *http.Request) {
	id, shop, ok := m.adviceShop(w, r)
	if !ok {
		return
	}
	var in struct {
		Status *string `json:"status"`
		TaskID *int64  `json:"task_id"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	if in.Status == nil && in.TaskID == nil {
		core.Fail(w, 400, "没有要保存的内容")
		return
	}
	if in.Status != nil && *in.Status != "done" && *in.Status != "ignored" {
		core.Fail(w, 400, "状态不正确")
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		core.Fail(w, 500, "保存建议失败")
		return
	}
	defer tx.Rollback()
	allowed, e := adviceAuthorizedTx(tx, core.CurrentUser(r).ID, shop)
	if e != nil || !allowed {
		core.Fail(w, 403, "没有此操作的权限")
		return
	}
	var listing sql.NullInt64
	if err = tx.QueryRow("SELECT listing_id FROM market_advice WHERE id=?", id).Scan(&listing); err != nil {
		core.Fail(w, 404, "建议不存在")
		return
	}
	if in.TaskID != nil {
		allowed, e := tasks.CanLinkAdviceTask(tx, core.CurrentUser(r), *in.TaskID, listing.Int64)
		if e != nil {
			core.Fail(w, 500, "检查任务失败")
			return
		}
		if !allowed {
			core.Fail(w, 404, "任务不存在或不可关联")
			return
		}
		_, err = tx.Exec("UPDATE market_advice SET task_id=?,updated_at=? WHERE id=?", *in.TaskID, core.Now(), id)
	}
	if err == nil && in.Status != nil {
		_, err = tx.Exec("UPDATE market_advice SET status=?,updated_at=? WHERE id=?", *in.Status, core.Now(), id)
	}
	if err == nil {
		err = core.AuditTx(tx, r, "market.advice.update", "market_advice", id, core.Object{"status": in.Status, "task_id": in.TaskID})
	}
	if err != nil || tx.Commit() != nil {
		core.Fail(w, 500, "保存建议失败")
		return
	}
	core.WriteJSON(w, 200, core.Object{"ok": true})
}
