package sourcing

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"xstudio/internal/core"
)

func loadSettings(q dbx) (Settings, error) {
	var st Settings
	var targetsRaw, blacklistRaw string
	err := q.QueryRow(`SELECT id, title, launch_date, last_launch_date, budget_cap_cny, pkg_budget_cny, reserve_note, category_targets, leak_blacklist, updated_at FROM sourcing_settings WHERE id=1`).
		Scan(&st.ID, &st.Title, &st.LaunchDate, &st.LastLaunchDate, &st.BudgetCapCNY, &st.PkgBudgetCNY, &st.ReserveNote, &targetsRaw, &blacklistRaw, &st.UpdatedAt)
	if err != nil {
		return st, err
	}
	st.CategoryTargets = map[string]float64{}
	_ = json.Unmarshal([]byte(targetsRaw), &st.CategoryTargets)
	st.LeakBlacklist = []string{}
	_ = json.Unmarshal([]byte(blacklistRaw), &st.LeakBlacklist)
	return st, nil
}

func (m *Module) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := loadSettings(m.DB)
	if err != nil {
		replyError(w, err)
		return
	}
	quoteURL := ""
	if h := core.NormalizeHost(m.Cfg.QuoteHost); h != "" {
		quoteURL = "https://" + h
	}
	core.WriteJSON(w, 200, core.Object{
		"settings":   st,
		"quote_host": core.NormalizeHost(m.Cfg.QuoteHost),
		"quote_url":  quoteURL,
	})
}

func validatePastOrTodayDate(raw string, now time.Time, loc *time.Location) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	t, err := time.ParseInLocation("2006-01-02", s, loc)
	if err != nil || t.Format("2006-01-02") != s {
		return "", bad(400, "最近上新日期格式应为 YYYY-MM-DD")
	}
	if s > now.In(loc).Format("2006-01-02") {
		return "", bad(400, "最近上新日期不能晚于今天")
	}
	return s, nil
}

func (m *Module) patchSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title           *string            `json:"title"`
		LaunchDate      *string            `json:"launch_date"`
		LastLaunchDate  *string            `json:"last_launch_date"`
		BudgetCapCNY    *float64           `json:"budget_cap_cny"`
		PkgBudgetCNY    *float64           `json:"pkg_budget_cny"`
		ReserveNote     *string            `json:"reserve_note"`
		CategoryTargets map[string]float64 `json:"category_targets"`
		LeakBlacklist   []string           `json:"leak_blacklist"`
	}
	if !core.Decode(w, r, &in) {
		return
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	cur, err := loadSettings(tx)
	if err != nil {
		replyError(w, err)
		return
	}
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" {
		cur.Title = strings.TrimSpace(*in.Title)
	}
	if in.LaunchDate != nil {
		cur.LaunchDate = strings.TrimSpace(*in.LaunchDate)
	}
	if in.LastLaunchDate != nil {
		d, err := validatePastOrTodayDate(*in.LastLaunchDate, time.Now(), chinaLocation())
		if err != nil {
			replyError(w, err)
			return
		}
		cur.LastLaunchDate = d
	}
	if in.BudgetCapCNY != nil && *in.BudgetCapCNY >= 0 {
		cur.BudgetCapCNY = *in.BudgetCapCNY
	}
	if in.PkgBudgetCNY != nil && *in.PkgBudgetCNY >= 0 {
		cur.PkgBudgetCNY = *in.PkgBudgetCNY
	}
	if in.ReserveNote != nil {
		cur.ReserveNote = strings.TrimSpace(*in.ReserveNote)
	}
	if in.CategoryTargets != nil {
		total := 0.0
		clean := map[string]float64{}
		for k, v := range in.CategoryTargets {
			k = strings.TrimSpace(k)
			if k == "" || v < 0 || v > 1 || math.IsNaN(v) || math.IsInf(v, 0) {
				core.Fail(w, 400, "品类目标占比必须是 0–1 之间的数字")
				return
			}
			clean[k] = v
			total += v
		}
		if len(clean) == 0 || math.Abs(total-1.0) > 0.01 {
			core.Fail(w, 400, "品类目标占比合计必须等于 100%")
			return
		}
		cur.CategoryTargets = clean
	}
	if in.LeakBlacklist != nil {
		seen := map[string]bool{}
		clean := make([]string, 0, len(in.LeakBlacklist))
		for _, w := range in.LeakBlacklist {
			w = strings.TrimSpace(w)
			if w == "" {
				continue
			}
			key := strings.ToLower(w)
			if !seen[key] {
				seen[key] = true
				clean = append(clean, w)
			}
		}
		cur.LeakBlacklist = clean
	}
	cur.UpdatedAt = core.Now()
	if _, err := tx.Exec(`
UPDATE sourcing_settings SET
	title=?, launch_date=?, last_launch_date=?, budget_cap_cny=?, pkg_budget_cny=?, reserve_note=?,
	category_targets=?, leak_blacklist=?, updated_at=?
WHERE id=1`,
		cur.Title, cur.LaunchDate, cur.LastLaunchDate, cur.BudgetCapCNY, cur.PkgBudgetCNY, cur.ReserveNote,
		core.JS(cur.CategoryTargets), core.JS(cur.LeakBlacklist), cur.UpdatedAt); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.settings.update", "sourcing_settings", 1, core.Object{"budget_cap_cny": cur.BudgetCapCNY, "blacklist_count": len(cur.LeakBlacklist), "last_launch_date": cur.LastLaunchDate}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"settings": cur, "summary": m.currentSummary()})
}

func (m *Module) launchCheckin(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
	if err != nil {
		core.Fail(w, 400, "读取请求失败")
		return
	}
	var in struct {
		Date string `json:"date"`
	}
	if strings.TrimSpace(string(body)) != "" {
		if err := json.Unmarshal(body, &in); err != nil {
			core.Fail(w, 400, "请求体必须是合法 JSON")
			return
		}
	}
	loc := chinaLocation()
	now := time.Now()
	date := strings.TrimSpace(in.Date)
	if date == "" {
		date = now.In(loc).Format("2006-01-02")
	} else {
		date, err = validatePastOrTodayDate(date, now, loc)
		if err != nil {
			replyError(w, err)
			return
		}
	}
	tx, err := m.DB.Begin()
	if err != nil {
		replyError(w, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE sourcing_settings SET last_launch_date=?, updated_at=? WHERE id=1`, date, core.Now()); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.launch.checkin", "sourcing_settings", 1, core.Object{"last_launch_date": date}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	cur, err := loadSettings(m.DB)
	if err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{
		"last_launch_date": date,
		"settings":         cur,
		"summary":          m.currentSummary(),
	})
}
