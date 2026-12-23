package sourcing

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"xstudio/internal/core"
)

func loadSettings(q dbx) (Settings, error) {
	var st Settings
	var targetsRaw, blacklistRaw string
	err := q.QueryRow(`SELECT id, title, launch_date, budget_cap_cny, pkg_budget_cny, reserve_note, category_targets, leak_blacklist, updated_at FROM sourcing_settings WHERE id=1`).
		Scan(&st.ID, &st.Title, &st.LaunchDate, &st.BudgetCapCNY, &st.PkgBudgetCNY, &st.ReserveNote, &targetsRaw, &blacklistRaw, &st.UpdatedAt)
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

func (m *Module) patchSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title           *string            `json:"title"`
		LaunchDate      *string            `json:"launch_date"`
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
	title=?, launch_date=?, budget_cap_cny=?, pkg_budget_cny=?, reserve_note=?,
	category_targets=?, leak_blacklist=?, updated_at=?
WHERE id=1`,
		cur.Title, cur.LaunchDate, cur.BudgetCapCNY, cur.PkgBudgetCNY, cur.ReserveNote,
		core.JS(cur.CategoryTargets), core.JS(cur.LeakBlacklist), cur.UpdatedAt); err != nil {
		replyError(w, err)
		return
	}
	if err := core.AuditTx(tx, r, "sourcing.settings.update", "sourcing_settings", 1, core.Object{"budget_cap_cny": cur.BudgetCapCNY, "blacklist_count": len(cur.LeakBlacklist)}); err != nil {
		replyError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		replyError(w, err)
		return
	}
	core.WriteJSON(w, 200, core.Object{"settings": cur, "summary": m.currentSummary()})
}
