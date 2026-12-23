package sourcing

// ComputeDerived 按原 sourcing-web 口径计算区间利润、有效报价与超预算标记。
func (it *Item) ComputeDerived() {
	if it.Qty <= 0 {
		it.Qty = 1
	}
	if it.SampleCostMid <= 0 && (it.SampleCostLow > 0 || it.SampleCostHigh > 0) {
		it.SampleCostMid = (it.SampleCostLow + it.SampleCostHigh) / 2
	}
	if it.BulkCostMid <= 0 && (it.BulkCostLow > 0 || it.BulkCostHigh > 0) {
		it.BulkCostMid = (it.BulkCostLow + it.BulkCostHigh) / 2
	}

	effLow := it.SampleCostLow
	effHigh := it.SampleCostHigh
	if lo, hi, ok := quoteRange(it.ActualQuoteLow, it.ActualQuoteHigh); ok {
		effLow, effHigh = lo, hi
	} else if lo, hi, ok := quoteRange(it.SupplierQuoteLow, it.SupplierQuoteHigh); ok {
		effLow, effHigh = lo, hi
	}
	it.EffectiveLow = effLow
	it.EffectiveHigh = effHigh
	it.IsOverBudget = it.SampleCostHigh > 0 && effHigh > it.SampleCostHigh

	// 利润区间：低成本对应高利润，高成本对应低利润。
	it.OrganicSampleHigh = it.RetailPrice - effLow - it.FixedCost
	it.OrganicSampleLow = it.RetailPrice - effHigh - it.FixedCost
	it.PaidSampleHigh = it.OrganicSampleHigh - it.AdCostEst
	it.PaidSampleLow = it.OrganicSampleLow - it.AdCostEst

	it.OrganicBulkHigh = it.RetailPrice - it.BulkCostLow - it.FixedCost
	it.OrganicBulkLow = it.RetailPrice - it.BulkCostHigh - it.FixedCost
	it.PaidBulkHigh = it.OrganicBulkHigh - it.AdCostEst
	it.PaidBulkLow = it.OrganicBulkLow - it.AdCostEst
}

func quoteRange(low, high *float64) (float64, float64, bool) {
	if low != nil && *low > 0 {
		lo := *low
		if high != nil && *high >= lo {
			return lo, *high, true
		}
		return lo, lo, true
	}
	if high != nil && *high > 0 {
		return *high, *high, true
	}
	return 0, 0, false
}
