package sourcing

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

func (m *Module) exportData(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(r.PathValue("fmt"))
	switch format {
	case "csv":
		b, err := m.ExportCSV()
		if err != nil {
			replyError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="sourcing_list.csv"`)
		_, _ = w.Write(b)
	case "md", "markdown":
		b, err := m.ExportMarkdown()
		if err != nil {
			replyError(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="sourcing_list.md"`)
		_, _ = w.Write(b)
	case "json":
		b, err := m.ExportJSON()
		if err != nil {
			replyError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="sourcing_backup.json"`)
		_, _ = w.Write(b)
	default:
		http.Error(w, `{"error":"仅支持 csv / md / json"}`, http.StatusBadRequest)
	}
}

func (m *Module) ExportCSV() ([]byte, error) {
	items, err := loadItems(m.DB, "all", "", "", "", "", "")
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"池子", "编号", "优先级", "状态", "品类", "工艺模式", "款式名称", "金属色调",
		"计划拿样区间(元)", "实际报价区间(元)", "商家报价区间(元)", "数量", "运费(元)", "品质/珠径档位说明",
		"建议售价(元)", "投放词", "真实CPA(元)", "测款付费净赚区间(元)", "档口/联系方式",
		"匹配度", "机会类型", "竞品证据(逐家)", "相关链接", "商家备注", "备注", "拿货规格",
	})
	for _, it := range items {
		if it.Pool == "eliminated" {
			continue
		}
		actual := ""
		if it.ActualQuoteLow != nil || it.ActualQuoteHigh != nil {
			actual = fmtOptRange(it.ActualQuoteLow, it.ActualQuoteHigh)
		}
		supQuote := ""
		if it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil {
			supQuote = fmtOptRange(it.SupplierQuoteLow, it.SupplierQuoteHigh)
		}
		var lnks []string
		for _, ln := range it.Links {
			lnks = append(lnks, fmt.Sprintf("%s: %s", ln.Label, ln.URL))
		}
		poolLabel := "主推"
		if it.Pool == "backup" {
			poolLabel = "替补"
		}
		_ = w.Write([]string{
			poolLabel, it.Slot, it.Priority, statusCN(it.Status), it.Category, it.CraftMode, it.CNName, it.MetalTone,
			fmtRange(it.SampleCostLow, it.SampleCostHigh), actual, supQuote, fmt.Sprintf("%d", it.Qty), fmt.Sprintf("%.0f", it.FreightCNY),
			it.QualityTierNotes,
			fmt.Sprintf("%.0f", it.RetailPrice), it.BidKeyword, fmt.Sprintf("%.1f", it.AdCostEst),
			fmtRange(it.PaidSampleLow, it.PaidSampleHigh), strings.TrimSpace(it.StallName + " " + it.StallContact),
			it.MatchLevel, it.OpportunityCode, it.EvidenceSummary, strings.Join(lnks, " | "), it.SupplierNote, it.Notes, it.ZhujiSpecs,
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func (m *Module) ExportMarkdown() ([]byte, error) {
	st, err := loadSettings(m.DB)
	if err != nil {
		return nil, err
	}
	items, err := loadItems(m.DB, "all", "", "", "", "", "")
	if err != nil {
		return nil, err
	}
	sum := ComputeSummary(items, st)
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", st.Title)
	fmt.Fprintf(&b, "> 上架目标：**%s**｜主推 **%d 款**（耳饰 %d / 手链 %d / 项链 %d）+ 替补 **%d 款**  \n",
		st.LaunchDate, sum.MainCount, sum.EarringsMain, sum.BraceletsMain, sum.NecklacesMain, sum.BackupCount)
	fmt.Fprintf(&b, "> **计划拿样区间（不含包材）**：¥%.0f–¥%.0f｜**当前有效总计（含运费+包材¥%.0f）**：**¥%.0f–¥%.0f** / 预算红线 **≤ ¥%.0f**\n\n",
		sum.PlannedLow, sum.PlannedHigh, sum.PkgBudget, sum.GrandTotalLow, sum.GrandTotalHigh, sum.BudgetCap)

	b.WriteString("## 一、拿货总览（含预算区间与备注）\n\n")
	b.WriteString("| 池子 | 编号 | 优先级 | 状态 | 款式 | 计划区间 | 实录区间 | 商家报价 | 售价 | 投放词/CPA | 付费净赚区间 | 档口 | 商家备注 | 备注 |\n")
	b.WriteString("| :-: | :-: | :-: | :-: | :-- | :-: | :-: | :-: | :-: | :-: | :-: | :-- | :-- | :-- |\n")
	for _, it := range items {
		if it.Pool == "eliminated" {
			continue
		}
		pool := "主推"
		if it.Pool == "backup" {
			pool = "替补"
		}
		act := "-"
		if it.ActualQuoteLow != nil || it.ActualQuoteHigh != nil {
			act = "¥" + fmtOptRange(it.ActualQuoteLow, it.ActualQuoteHigh)
		}
		supQuote := "-"
		if it.SupplierQuoteLow != nil || it.SupplierQuoteHigh != nil {
			supQuote = "¥" + fmtOptRange(it.SupplierQuoteLow, it.SupplierQuoteHigh)
		}
		fmt.Fprintf(&b, "| %s | **%s** | %s | %s | %s | ¥%s | %s | %s | ¥%.0f | %s ¥%.1f | ¥%s | %s | %s | %s |\n",
			pool, it.Slot, it.Priority, statusCN(it.Status), it.CNName,
			fmtRange(it.SampleCostLow, it.SampleCostHigh), act, supQuote, it.RetailPrice,
			it.BidKeyword, it.AdCostEst, fmtRange(it.PaidSampleLow, it.PaidSampleHigh),
			strings.ReplaceAll(it.StallName, "|", "/"),
			strings.ReplaceAll(strings.ReplaceAll(it.SupplierNote, "\n", " "), "|", "/"),
			strings.ReplaceAll(strings.ReplaceAll(it.Notes, "\n", " "), "|", "/"))
	}

	b.WriteString("\n## 二、逐款链接与规格备注\n\n")
	for _, it := range items {
		if it.Pool == "eliminated" {
			continue
		}
		fmt.Fprintf(&b, "### `%s` %s（%s · %s）\n\n", it.Slot, it.CNName, it.Category, it.Priority)
		if it.QualityTierNotes != "" {
			fmt.Fprintf(&b, "- **品质/大小区间说明**：%s\n", it.QualityTierNotes)
		}
		fmt.Fprintf(&b, "- **拿货规格**：%s\n", it.ZhujiSpecs)
		if len(it.Links) > 0 {
			var parts []string
			for _, ln := range it.Links {
				parts = append(parts, fmt.Sprintf("[%s](%s)", ln.Label, ln.URL))
			}
			fmt.Fprintf(&b, "- **相关链接**：%s\n", strings.Join(parts, " · "))
		}
		if it.SupplierNote != "" {
			fmt.Fprintf(&b, "- **商家备注**：%s\n", it.SupplierNote)
		}
		if it.Notes != "" {
			fmt.Fprintf(&b, "- **我的备注**：%s\n", it.Notes)
		}
		b.WriteString("\n")
	}
	return []byte(b.String()), nil
}

func (m *Module) ExportJSON() ([]byte, error) {
	st, err := loadSettings(m.DB)
	if err != nil {
		return nil, err
	}
	items, err := loadItems(m.DB, "all", "", "", "", "", "")
	if err != nil {
		return nil, err
	}
	sum := ComputeSummary(items, st)
	m.fillActivitySummary(&sum, items, st)
	payload := map[string]any{
		"settings": st,
		"summary":  sum,
		"items":    items,
	}
	return json.MarshalIndent(payload, "", "  ")
}

func fmtRange(a, b float64) string {
	if a == b {
		return fmt.Sprintf("%.0f", a)
	}
	return fmt.Sprintf("%.0f–%.0f", a, b)
}

func fmtOptRange(low, high *float64) string {
	var lo, hi float64
	if low != nil {
		lo = *low
		hi = lo
		if high != nil && *high >= lo {
			hi = *high
		}
	} else if high != nil {
		lo = *high
		hi = *high
	} else {
		return ""
	}
	if lo == hi {
		return fmt.Sprintf("%g", lo)
	}
	return fmt.Sprintf("%g–%g", lo, hi)
}

func statusCN(st string) string {
	switch st {
	case "quoted":
		return "已询价"
	case "taken":
		return "已拿样"
	case "skip":
		return "放弃"
	default:
		return "待拿样"
	}
}
