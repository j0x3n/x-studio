package sourcing

import (
	"math"
	"sort"
	"strings"
	"time"
)

func ComputeSummary(items []Item, st Settings) BudgetSummary {
	sum := BudgetSummary{
		BudgetCap:            st.BudgetCapCNY,
		PkgBudget:            st.PkgBudgetCNY,
		CategoryCounts:       map[string]int{},
		RecentSupplierQuotes: []RecentSupplierQuote{},
	}
	for _, c := range CategoryOrder {
		sum.CategoryCounts[c] = 0
	}
	for _, it := range items {
		hasQuote := hasActualOrSupplierQuote(it)
		switch it.Pool {
		case "main":
			sum.MainCount++
			sum.ActiveCount++
			sum.CategoryCounts[it.Category]++
			switch {
			case strings.Contains(it.Category, "耳"):
				sum.EarringsMain++
			case strings.Contains(it.Category, "手"):
				sum.BraceletsMain++
			case strings.Contains(it.Category, "项"):
				sum.NecklacesMain++
			}
			if strings.HasPrefix(it.Priority, "P0") {
				sum.P0Count++
				if it.Status != "taken" && it.Status != "skip" {
					sum.P0PendingCount++
				}
			}
			if it.Status == "skip" {
				sum.SkipCount++
				continue
			}
			if it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil {
				sum.SupplierQuotedCount++
			}
			if it.Status == "taken" {
				sum.TakenCount++
			} else if it.Status == "quoted" {
				sum.QuotedCount++
			}
			if it.Status == "pending" && !hasQuote {
				sum.PendingQuoteCount++
			} else if (hasQuote || it.Status == "quoted") && it.Status != "taken" {
				sum.QuotedNotTakenCount++
			}
			q := float64(it.Qty)
			if q <= 0 {
				q = 1
			}
			sum.PlannedLow += it.SampleCostLow * q
			sum.PlannedMid += it.SampleCostMid * q
			sum.PlannedHigh += it.SampleCostHigh * q
			sum.EffectiveLow += it.EffectiveLow * q
			sum.EffectiveHigh += it.EffectiveHigh * q
			sum.EffectiveMid += ((it.EffectiveLow + it.EffectiveHigh) / 2) * q
			sum.FreightTotal += it.FreightCNY
			sum.BulkMainLow += it.BulkCostLow
			sum.BulkMainMid += it.BulkCostMid
			sum.BulkMainHigh += it.BulkCostHigh
		case "backup":
			sum.BackupCount++
			sum.ActiveCount++
			sum.CategoryCounts[it.Category]++
			if strings.HasPrefix(it.Priority, "P0") && it.Status != "taken" && it.Status != "skip" {
				sum.P0PendingCount++
			}
			if it.Status != "skip" && (it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil) {
				sum.SupplierQuotedCount++
			}
			if it.Status == "taken" {
				sum.TakenCount++
				q := float64(it.Qty)
				if q <= 0 {
					q = 1
				}
				sum.EffectiveLow += it.EffectiveLow * q
				sum.EffectiveHigh += it.EffectiveHigh * q
				sum.EffectiveMid += ((it.EffectiveLow + it.EffectiveHigh) / 2) * q
				sum.FreightTotal += it.FreightCNY
			} else if it.Status != "skip" {
				if it.Status == "pending" && !hasQuote {
					sum.PendingQuoteCount++
				} else if hasQuote || it.Status == "quoted" {
					sum.QuotedNotTakenCount++
				}
			}
			sum.BackupPlannedLow += it.SampleCostLow
			sum.BackupPlannedHigh += it.SampleCostHigh
		case "eliminated":
			sum.EliminatedCount++
		}
	}
	sum.GrandTotalLow = sum.EffectiveLow + sum.FreightTotal + sum.PkgBudget
	sum.GrandTotalMid = sum.EffectiveMid + sum.FreightTotal + sum.PkgBudget
	sum.GrandTotalHigh = sum.EffectiveHigh + sum.FreightTotal + sum.PkgBudget
	sum.OverCapMid = sum.BudgetCap > 0 && sum.GrandTotalMid > sum.BudgetCap
	sum.OverCapHigh = sum.BudgetCap > 0 && sum.GrandTotalHigh > sum.BudgetCap

	sum.Gaps = make([]CategoryGap, 0, len(CategoryOrder))
	seen := map[string]bool{}
	for _, cat := range CategoryOrder {
		seen[cat] = true
		share := st.CategoryTargets[cat]
		cnt := sum.CategoryCounts[cat]
		targetCount := round1(share * float64(sum.ActiveCount))
		gap := round1(share*float64(sum.ActiveCount) - float64(cnt))
		sum.Gaps = append(sum.Gaps, CategoryGap{
			Category:    cat,
			Count:       cnt,
			TargetShare: share,
			TargetCount: targetCount,
			Gap:         gap,
		})
	}
	for cat, share := range st.CategoryTargets {
		if seen[cat] {
			continue
		}
		cnt := sum.CategoryCounts[cat]
		targetCount := round1(share * float64(sum.ActiveCount))
		gap := round1(share*float64(sum.ActiveCount) - float64(cnt))
		sum.Gaps = append(sum.Gaps, CategoryGap{
			Category:    cat,
			Count:       cnt,
			TargetShare: share,
			TargetCount: targetCount,
			Gap:         gap,
		})
	}
	return sum
}

func hasActualOrSupplierQuote(it Item) bool {
	return it.ActualQuoteLow != nil || it.ActualQuoteHigh != nil || it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func chinaLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Local
	}
	return loc
}

func parseFlexTime(raw string, loc *time.Location) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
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

func startOfWeekMonday(now time.Time, loc *time.Location) time.Time {
	local := now.In(loc)
	y, m, d := local.Date()
	offset := (int(local.Weekday()) + 6) % 7 // 周一=0, 周日=6
	return time.Date(y, m, d, 0, 0, 0, 0, loc).AddDate(0, 0, -offset)
}

func daysBetween(from, now time.Time, loc *time.Location) int {
	fy, fm, fd := from.In(loc).Date()
	ny, nm, nd := now.In(loc).Date()
	fromDay := time.Date(fy, fm, fd, 0, 0, 0, 0, loc)
	nowDay := time.Date(ny, nm, nd, 0, 0, 0, 0, loc)
	diff := int(nowDay.Sub(fromDay).Hours() / 24)
	if diff < 0 {
		return 0
	}
	return diff
}

func pickLater(cur time.Time, okCur bool, candRaw string, loc *time.Location) (time.Time, bool) {
	t, ok := parseFlexTime(candRaw, loc)
	if !ok {
		return cur, okCur
	}
	if !okCur || t.After(cur) {
		return t, true
	}
	return cur, true
}

func computeActivity(sum *BudgetSummary, items []Item, now time.Time, loc *time.Location) {
	weekStart := startOfWeekMonday(now, loc)
	monthStart := now.In(loc).AddDate(0, 0, -30)
	sum.WeekStart = weekStart.Format("2006-01-02")

	var lastSourcing time.Time
	var hasSourcing bool
	var lastSup time.Time
	var hasSup bool

	type quoteEntry struct {
		t time.Time
		q RecentSupplierQuote
	}
	quotes := make([]quoteEntry, 0)

	for _, it := range items {
		isActive := it.Pool == "main" || it.Pool == "backup"
		if isActive {
			addedRaw := it.BatchDate
			if addedRaw == "" {
				addedRaw = it.CreatedAt
			}
			if addedRaw == "" {
				addedRaw = it.UpdatedAt
			}
			if t, ok := parseFlexTime(addedRaw, loc); ok {
				if !t.Before(weekStart) {
					sum.WeekItemsAdded++
				}
				if !t.Before(monthStart) {
					sum.MonthItemsAdded++
				}
				if !hasSourcing || t.After(lastSourcing) {
					lastSourcing = t
					hasSourcing = true
				}
			}
			if it.Status == "taken" {
				if t, ok := parseFlexTime(it.UpdatedAt, loc); ok && !t.Before(weekStart) {
					sum.WeekTaken++
				}
			}
			if it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil || strings.TrimSpace(it.SupplierNote) != "" {
				if t, ok := parseFlexTime(it.SupplierUpdatedAt, loc); ok {
					if !t.Before(weekStart) {
						sum.WeekSupplierQuoted++
					}
					if !hasSup || t.After(lastSup) {
						lastSup = t
						hasSup = true
					}
					quotes = append(quotes, quoteEntry{
						t: t,
						q: RecentSupplierQuote{
							ID:        it.ID,
							Slot:      it.Slot,
							CNName:    it.CNName,
							Category:  it.Category,
							QuoteLow:  it.SupplierQuoteLow,
							QuoteHigh: it.SupplierQuoteHigh,
							Note:      it.SupplierNote,
							UpdatedAt: it.SupplierUpdatedAt,
						},
					})
				} else {
					quotes = append(quotes, quoteEntry{
						q: RecentSupplierQuote{
							ID:        it.ID,
							Slot:      it.Slot,
							CNName:    it.CNName,
							Category:  it.Category,
							QuoteLow:  it.SupplierQuoteLow,
							QuoteHigh: it.SupplierQuoteHigh,
							Note:      it.SupplierNote,
							UpdatedAt: it.SupplierUpdatedAt,
						},
					})
				}
			}
		}
	}

	sort.Slice(quotes, func(i, j int) bool {
		if !quotes[i].t.Equal(quotes[j].t) {
			return quotes[i].t.After(quotes[j].t)
		}
		return quotes[i].q.ID > quotes[j].q.ID
	})
	limit := min(5, len(quotes))
	sum.RecentSupplierQuotes = make([]RecentSupplierQuote, 0, limit)
	for i := 0; i < limit; i++ {
		sum.RecentSupplierQuotes = append(sum.RecentSupplierQuotes, quotes[i].q)
	}

	if hasSourcing {
		sum.LastSourcingAt = lastSourcing.Format(time.RFC3339)
		d := daysBetween(lastSourcing, now, loc)
		sum.DaysSinceSourcing = &d
	}
	if hasSup {
		sum.LastSupplierQuoteAt = lastSup.Format(time.RFC3339)
		d := daysBetween(lastSup, now, loc)
		sum.DaysSinceSupplierQuote = &d
	}
}

func dateOnly(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

func (m *Module) fillActivitySummary(sum *BudgetSummary, items []Item, st Settings) {
	m.fillActivitySummaryAt(sum, items, st, time.Now())
}

func (m *Module) fillActivitySummaryAt(sum *BudgetSummary, items []Item, st Settings, now time.Time) {
	loc := chinaLocation()
	computeActivity(sum, items, now, loc)

	today := now.In(loc).Format("2006-01-02")
	weekStart := startOfWeekMonday(now, loc)

	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE state='inbox'`).Scan(&sum.InboxCount)
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE state='queued'`).Scan(&sum.QueuedCount)
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_feed_links WHERE status='pending'`).Scan(&sum.FeedPendingCount)

	var itemDue, candDue int
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_items WHERE pool IN ('main','backup') AND trend_stage='EARLY_TREND' AND recheck_due_on<>'' AND recheck_due_on<=?`, today).Scan(&itemDue)
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE state IN ('inbox','queued','inspiration') AND trend_stage='EARLY_TREND' AND recheck_due_on<>'' AND recheck_due_on<=?`, today).Scan(&candDue)
	sum.EarlyTrendDue = itemDue + candDue

	// 候选池本周新增与最近选品时间
	lastSourcing, hasSourcing := parseFlexTime(sum.LastSourcingAt, loc)
	if rows, err := m.DB.Query(`SELECT batch_date, created_at FROM sourcing_candidates WHERE state!='dismissed'`); err == nil {
		for rows.Next() {
			var batchDate, createdAt string
			if err := rows.Scan(&batchDate, &createdAt); err == nil {
				raw := batchDate
				if raw == "" {
					raw = createdAt
				}
				if t, ok := parseFlexTime(raw, loc); ok && !t.Before(weekStart) {
					sum.WeekCandidatesAdded++
				}
				lastSourcing, hasSourcing = pickLater(lastSourcing, hasSourcing, createdAt, loc)
				lastSourcing, hasSourcing = pickLater(lastSourcing, hasSourcing, batchDate, loc)
			}
		}
		rows.Close()
	}
	if hasSourcing {
		sum.LastSourcingAt = lastSourcing.Format(time.RFC3339)
		d := daysBetween(lastSourcing, now, loc)
		sum.DaysSinceSourcing = &d
	}

	// 只读查询商品库上新节奏（优先 listings WHERE status='published' 与手动打卡取较晚者，同天优先 published；均无则回退 products 最新 created_at）
	var pubRaw string
	var pubTime time.Time
	var hasPub bool
	if err := m.DB.QueryRow(`SELECT COALESCE(MAX(updated_at), '') FROM listings WHERE status='published'`).Scan(&pubRaw); err == nil && pubRaw != "" {
		pubTime, hasPub = parseFlexTime(pubRaw, loc)
	}
	manTime, hasMan := parseFlexTime(st.LastLaunchDate, loc)

	var chosen time.Time
	var src string
	switch {
	case hasPub && hasMan:
		if dateOnly(manTime, loc).After(dateOnly(pubTime, loc)) {
			chosen, src = manTime, "manual"
		} else {
			chosen, src = pubTime, "published"
		}
	case hasPub:
		chosen, src = pubTime, "published"
	case hasMan:
		chosen, src = manTime, "manual"
	default:
		var prodRaw string
		if err := m.DB.QueryRow(`SELECT COALESCE(MAX(created_at), '') FROM products`).Scan(&prodRaw); err == nil && prodRaw != "" {
			if t, ok := parseFlexTime(prodRaw, loc); ok {
				chosen, src = t, "product"
			}
		}
	}
	if src != "" {
		sum.LastListingAt = chosen.Format(time.RFC3339)
		sum.LastListingSource = src
		d := daysBetween(chosen, now, loc)
		sum.DaysSinceListing = &d
	}
	if rows, err := m.DB.Query(`SELECT created_at FROM products`); err == nil {
		for rows.Next() {
			var ca string
			if err := rows.Scan(&ca); err == nil {
				if t, ok := parseFlexTime(ca, loc); ok && !t.Before(weekStart) {
					sum.WeekProductsCreated++
				}
			}
		}
		rows.Close()
	}
}
