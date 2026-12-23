package sourcing

import (
	"math"
	"strings"
	"time"
)

func ComputeSummary(items []Item, st Settings) BudgetSummary {
	sum := BudgetSummary{
		BudgetCap:      st.BudgetCapCNY,
		PkgBudget:      st.PkgBudgetCNY,
		CategoryCounts: map[string]int{},
	}
	for _, c := range CategoryOrder {
		sum.CategoryCounts[c] = 0
	}
	for _, it := range items {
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

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func (m *Module) fillCandidateSummary(sum *BudgetSummary) {
	today := time.Now().Format("2006-01-02")
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE state='inbox'`).Scan(&sum.InboxCount)
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE state='queued'`).Scan(&sum.QueuedCount)
	var itemDue, candDue int
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_items WHERE pool IN ('main','backup') AND trend_stage='EARLY_TREND' AND recheck_due_on<>'' AND recheck_due_on<=?`, today).Scan(&itemDue)
	_ = m.DB.QueryRow(`SELECT COUNT(*) FROM sourcing_candidates WHERE state IN ('inbox','queued','inspiration') AND trend_stage='EARLY_TREND' AND recheck_due_on<>'' AND recheck_due_on<=?`, today).Scan(&candDue)
	sum.EarlyTrendDue = itemDue + candDue
}
