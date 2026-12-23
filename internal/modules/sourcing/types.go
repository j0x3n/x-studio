package sourcing

// CategoryOrder 固定六大选品品类顺序（总览缺口卡片与统计沿用）。
var CategoryOrder = []string{"耳饰", "项链", "手链", "耳骨夹", "戒指", "胸针"}

// Settings 保存全局选品工作台配置（sourcing_settings 单行）。
type Settings struct {
	ID              int                `json:"id"`
	Title           string             `json:"title"`
	LaunchDate      string             `json:"launch_date"`
	LastLaunchDate  string             `json:"last_launch_date"`
	BudgetCapCNY    float64            `json:"budget_cap_cny"`
	PkgBudgetCNY    float64            `json:"pkg_budget_cny"`
	ReserveNote     string             `json:"reserve_note"`
	CategoryTargets map[string]float64 `json:"category_targets"`
	LeakBlacklist   []string           `json:"leak_blacklist"`
	UpdatedAt       string             `json:"updated_at"`
}

// ItemLink 为款式关联的外链。
type ItemLink struct {
	ID        int64  `json:"id"`
	ItemID    int64  `json:"item_id"`
	LegacyID  *int64 `json:"legacy_id,omitempty"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	Kind      string `json:"kind"`
	CreatedAt string `json:"created_at"`
}

// ItemMedia 为款式关联的图片记录。
type ItemMedia struct {
	ID        int64  `json:"id"`
	ItemID    int64  `json:"item_id"`
	LegacyID  *int64 `json:"legacy_id,omitempty"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	File      string `json:"-"`
	FilePath  string `json:"file_path"`
	ShareName string `json:"-"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	SortOrder int    `json:"sort_order"`
	CreatedBy *int64 `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
}

// NoteLog 为时间戳追记备注流水。
type NoteLog struct {
	ID        int64  `json:"id"`
	ItemID    int64  `json:"item_id"`
	LegacyID  *int64 `json:"legacy_id,omitempty"`
	UserID    *int64 `json:"user_id,omitempty"`
	Author    string `json:"author"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
}

// QuoteLog 为商家端报价流水记录。
type QuoteLog struct {
	ID        int64    `json:"id"`
	ItemID    int64    `json:"item_id"`
	Slot      string   `json:"slot"`
	QuoteLow  *float64 `json:"quote_low"`
	QuoteHigh *float64 `json:"quote_high"`
	Note      string   `json:"note"`
	IP        string   `json:"ip"`
	UserAgent string   `json:"user_agent"`
	CreatedAt string   `json:"created_at"`
}

// Competitor 记录一条拍立淘竞品审计条目。
type Competitor struct {
	Tab           string  `json:"tab"`
	Rank          int     `json:"rank"`
	ShopName      string  `json:"shop_name"`
	PriceCNY      float64 `json:"price_cny"`
	SalesText     string  `json:"sales_text"`
	SalesEst      int     `json:"sales_est"`
	TitleSeen     string  `json:"title_seen"`
	MaterialLabel string  `json:"material_label"`
	IsMatch       string  `json:"is_match"`
}

// XHSMetrics 记录小红书笔记指标。
type XHSMetrics struct {
	URL               string   `json:"url,omitempty"`
	Likes             *int     `json:"likes,omitempty"`
	Collects          *int     `json:"collects,omitempty"`
	Comments          *int     `json:"comments,omitempty"`
	BuyIntentComments *int     `json:"buy_intent_comments,omitempty"`
	CommentsInspected *int     `json:"comments_inspected,omitempty"`
	PublishDate       string   `json:"publish_date,omitempty"`
	IsMerchant        *bool    `json:"is_merchant,omitempty"`
	CheckedOn         string   `json:"checked_on,omitempty"`
	CommentSamples    []string `json:"comment_samples,omitempty"`
}

// XHSCrosscheck 记录非小红书款式的小红书交叉验证。
type XHSCrosscheck struct {
	Found             *bool    `json:"found,omitempty"`
	URL               string   `json:"url,omitempty"`
	Title             string   `json:"title,omitempty"`
	Match             string   `json:"match,omitempty"`
	Likes             *int     `json:"likes,omitempty"`
	Collects          *int     `json:"collects,omitempty"`
	Comments          *int     `json:"comments,omitempty"`
	BuyIntentComments *int     `json:"buy_intent_comments,omitempty"`
	PublishDate       string   `json:"publish_date,omitempty"`
	IsMerchant        *bool    `json:"is_merchant,omitempty"`
	CheckedOn         string   `json:"checked_on,omitempty"`
	CommentSamples    []string `json:"comment_samples,omitempty"`
	Queries           []string `json:"queries,omitempty"`
}

// Item 为内部选品款完整结构。
type Item struct {
	ID       int64  `json:"id"`
	Slot     string `json:"slot"`
	Pool     string `json:"pool"`
	Category string `json:"category"`
	SortOrd  int    `json:"sort_ord"`

	CNName       string  `json:"cn_name"`
	OrigTitle    string  `json:"orig_title"`
	Platform     string  `json:"platform"`
	SourceID     string  `json:"source_id"`
	MergedID     string  `json:"merged_id"`
	CraftMode    string  `json:"craft_mode"`
	Role         string  `json:"role"`
	MetalTone    string  `json:"metal_tone"`
	Priority     string  `json:"priority"`
	PriorityOld  string  `json:"priority_old"`
	PriorityNote string  `json:"priority_note"`
	Score10      float64 `json:"score_10"`

	Status       string `json:"status"`
	StallName    string `json:"stall_name"`
	StallContact string `json:"stall_contact"`

	SampleCostLow    float64 `json:"sample_cost_low"`
	SampleCostHigh   float64 `json:"sample_cost_high"`
	SampleCostMid    float64 `json:"sample_cost_mid"`
	BulkCostLow      float64 `json:"bulk_cost_low"`
	BulkCostHigh     float64 `json:"bulk_cost_high"`
	BulkCostMid      float64 `json:"bulk_cost_mid"`
	QualityTierNotes string  `json:"quality_tier_notes"`

	ActualQuoteLow  *float64 `json:"actual_quote_low"`
	ActualQuoteHigh *float64 `json:"actual_quote_high"`
	FreightCNY      float64  `json:"freight_cny"`
	Qty             int      `json:"qty"`

	SupplierQuoteLow  *float64 `json:"supplier_quote_low"`
	SupplierQuoteHigh *float64 `json:"supplier_quote_high"`
	SupplierNote      string   `json:"supplier_note"`
	SupplierUpdatedAt string   `json:"supplier_updated_at"`

	RetailPrice float64 `json:"retail_price"`
	FixedCost   float64 `json:"fixed_cost"`
	BidKeyword  string  `json:"bid_keyword"`
	AdCostEst   float64 `json:"ad_cost_est"`
	WxtMetric   string  `json:"wxt_metric"`

	AsianFitNote    string  `json:"asian_fit_note"`
	ZhujiSpecs      string  `json:"zhuji_specs"`
	SupplierSpecs   string  `json:"supplier_specs"`
	TitleTemplate   string  `json:"title_template"`
	ShootNote       string  `json:"shoot_note"`
	MatchLevel      string  `json:"match_level"`
	OpportunityCode string  `json:"opportunity_code"`
	RexiaoMinPrice  float64 `json:"rexiao_min_price"`
	RexiaoMaxSales  string  `json:"rexiao_max_sales"`
	EvidenceSummary string  `json:"evidence_summary"`
	ElimReason      string  `json:"elim_reason"`
	V3ReevalNote    string  `json:"v3_reeval_note"`

	Notes string `json:"notes"`

	Competitors   []Competitor   `json:"competitors"`
	XHSMetrics    *XHSMetrics    `json:"xhs_metrics,omitempty"`
	XHSCrosscheck *XHSCrosscheck `json:"xhs_crosscheck,omitempty"`
	PriorityAudit map[string]any `json:"priority_audit,omitempty"`

	// 新增 CJK / 候选转正字段
	CandidateID  *int64         `json:"candidate_id,omitempty"`
	BatchDate    string         `json:"batch_date"`
	CJKStyleTag  string         `json:"cjk_style_tag"`
	CJKFitScore  float64        `json:"cjk_fit_score"`
	CJKFitDetail map[string]any `json:"cjk_fit_detail,omitempty"`
	CraftGrade   string         `json:"craft_grade"`
	AdaptNote    string         `json:"adapt_note"`
	TrendStage   string         `json:"trend_stage"`
	RecheckDueOn string         `json:"recheck_due_on"`
	ProductID    *int64         `json:"product_id,omitempty"`
	CreatedBy    *int64         `json:"created_by,omitempty"`
	CreatedAt    string         `json:"created_at"`

	// 关联
	Links     []ItemLink  `json:"links"`
	Media     []ItemMedia `json:"media"`
	NoteCount int         `json:"note_count"`

	// 衍生字段（服务端计算）
	OrganicSampleLow  float64 `json:"organic_sample_low"`
	OrganicSampleHigh float64 `json:"organic_sample_high"`
	PaidSampleLow     float64 `json:"paid_sample_low"`
	PaidSampleHigh    float64 `json:"paid_sample_high"`
	OrganicBulkLow    float64 `json:"organic_bulk_low"`
	OrganicBulkHigh   float64 `json:"organic_bulk_high"`
	PaidBulkLow       float64 `json:"paid_bulk_low"`
	PaidBulkHigh      float64 `json:"paid_bulk_high"`
	EffectiveLow      float64 `json:"effective_low"`
	EffectiveHigh     float64 `json:"effective_high"`
	IsOverBudget      bool    `json:"is_over_budget"`

	UpdatedAt string `json:"updated_at"`
}

// CategoryGap 表示某个品类相对于目标占比的缺口。
type CategoryGap struct {
	Category    string  `json:"category"`
	Count       int     `json:"count"`
	TargetShare float64 `json:"target_share"`
	TargetCount float64 `json:"target_count"`
	Gap         float64 `json:"gap"`
}

// RecentSupplierQuote 为最新商家报价动态条目。
type RecentSupplierQuote struct {
	ID        int64    `json:"id"`
	Slot      string   `json:"slot"`
	CNName    string   `json:"cn_name"`
	Category  string   `json:"category"`
	QuoteLow  *float64 `json:"quote_low"`
	QuoteHigh *float64 `json:"quote_high"`
	Note      string   `json:"note"`
	UpdatedAt string   `json:"updated_at"`
}

// BudgetSummary 为选品总览汇总。
type BudgetSummary struct {
	MainCount              int                   `json:"main_count"`
	BackupCount            int                   `json:"backup_count"`
	EliminatedCount        int                   `json:"eliminated_count"`
	ActiveCount            int                   `json:"active_count"`
	P0Count                int                   `json:"p0_count"`
	P0PendingCount         int                   `json:"p0_pending_count"`
	TakenCount             int                   `json:"taken_count"`
	QuotedCount            int                   `json:"quoted_count"`
	PendingQuoteCount      int                   `json:"pending_quote_count"`
	QuotedNotTakenCount    int                   `json:"quoted_not_taken_count"`
	SupplierQuotedCount    int                   `json:"supplier_quoted_count"`
	SkipCount              int                   `json:"skip_count"`
	EarringsMain           int                   `json:"earrings_main"`
	BraceletsMain          int                   `json:"bracelets_main"`
	NecklacesMain          int                   `json:"necklaces_main"`
	CategoryCounts         map[string]int        `json:"category_counts"`
	Gaps                   []CategoryGap         `json:"gaps"`
	InboxCount             int                   `json:"inbox_count"`
	QueuedCount            int                   `json:"queued_count"`
	FeedPendingCount       int                   `json:"feed_pending_count"`
	EarlyTrendDue          int                   `json:"early_trend_due"`
	WeekStart              string                `json:"week_start"`
	WeekItemsAdded         int                   `json:"week_items_added"`
	MonthItemsAdded        int                   `json:"month_items_added"`
	WeekCandidatesAdded    int                   `json:"week_candidates_added"`
	WeekTaken              int                   `json:"week_taken"`
	WeekSupplierQuoted     int                   `json:"week_supplier_quoted"`
	WeekProductsCreated    int                   `json:"week_products_created"`
	LastSourcingAt         string                `json:"last_sourcing_at"`
	DaysSinceSourcing      *int                  `json:"days_since_sourcing"`
	LastListingAt          string                `json:"last_listing_at"`
	DaysSinceListing       *int                  `json:"days_since_listing"`
	LastListingSource      string                `json:"last_listing_source"`
	LastSupplierQuoteAt    string                `json:"last_supplier_quote_at"`
	DaysSinceSupplierQuote *int                  `json:"days_since_supplier_quote"`
	RecentSupplierQuotes   []RecentSupplierQuote `json:"recent_supplier_quotes"`
	PlannedLow             float64               `json:"planned_low"`
	PlannedMid             float64               `json:"planned_mid"`
	PlannedHigh            float64               `json:"planned_high"`
	EffectiveLow           float64               `json:"effective_low"`
	EffectiveMid           float64               `json:"effective_mid"`
	EffectiveHigh          float64               `json:"effective_high"`
	FreightTotal           float64               `json:"freight_total"`
	PkgBudget              float64               `json:"pkg_budget"`
	GrandTotalLow          float64               `json:"grand_total_low"`
	GrandTotalMid          float64               `json:"grand_total_mid"`
	GrandTotalHigh         float64               `json:"grand_total_high"`
	BudgetCap              float64               `json:"budget_cap"`
	BulkMainLow            float64               `json:"bulk_main_low"`
	BulkMainMid            float64               `json:"bulk_main_mid"`
	BulkMainHigh           float64               `json:"bulk_main_high"`
	BackupPlannedLow       float64               `json:"backup_planned_low"`
	BackupPlannedHigh      float64               `json:"backup_planned_high"`
	OverCapHigh            bool                  `json:"over_cap_high"`
	OverCapMid             bool                  `json:"over_cap_mid"`
}

// ShareItem 商家端严格白名单结构：恰好 8 个字段，UpdatedAt 不可加 omitempty。
type ShareItem struct {
	Slot      string     `json:"slot"`
	Category  string     `json:"category"`
	Specs     string     `json:"specs"`
	Images    []ShareImg `json:"images"`
	QuoteLow  *float64   `json:"quote_low"`
	QuoteHigh *float64   `json:"quote_high"`
	Note      string     `json:"note"`
	UpdatedAt string     `json:"updated_at"`
}

// ShareImg 商家端图片条目，仅含 file_path 一个字段。
type ShareImg struct {
	FilePath string `json:"file_path"`
}

// CandidateMedia 为待审候选款关联的图片记录。
type CandidateMedia struct {
	ID          int64  `json:"id"`
	CandidateID int64  `json:"candidate_id"`
	Kind        string `json:"kind"`
	File        string `json:"-"`
	FilePath    string `json:"file_path"`
	DownloadURL string `json:"download_url,omitempty"`
	DHash       string `json:"dhash"`
	AHash       string `json:"ahash"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	SortOrder   int    `json:"sort_order"`
	CreatedAt   string `json:"created_at"`
}

// Candidate 为待审池候选款结构（与在选表物理隔离，商家端不可达）。
type Candidate struct {
	ID             int64            `json:"id"`
	BatchDate      string           `json:"batch_date"`
	State          string           `json:"state"`
	Channel        string           `json:"channel"`
	Platform       string           `json:"platform"`
	SourceURL      string           `json:"source_url"`
	URLNorm        string           `json:"url_norm"`
	NoteID         string           `json:"note_id"`
	Title          string           `json:"title"`
	Category       string           `json:"category"`
	PriceHint      *float64         `json:"price_hint"`
	CJKStyleTag    string           `json:"cjk_style_tag"`
	CJKFitScore    float64          `json:"cjk_fit_score"`
	CJKFitDetail   map[string]any   `json:"cjk_fit_detail,omitempty"`
	CraftGrade     string           `json:"craft_grade"`
	AdaptNote      string           `json:"adapt_note"`
	TrendStage     string           `json:"trend_stage"`
	RecheckDueOn   string           `json:"recheck_due_on"`
	XHSMetrics     *XHSMetrics      `json:"xhs_metrics,omitempty"`
	DedupInfo      map[string]any   `json:"dedup_info,omitempty"`
	PailitaoStatus string           `json:"pailitao_status"`
	PailitaoResult map[string]any   `json:"pailitao_result,omitempty"`
	Competitors    []Competitor     `json:"competitors,omitempty"`
	PromotedItemID *int64           `json:"promoted_item_id,omitempty"`
	PromotedSlot   string           `json:"promoted_slot,omitempty"`
	TriagedBy      *int64           `json:"triaged_by,omitempty"`
	TriagedAt      string           `json:"triaged_at"`
	PrevState      string           `json:"prev_state"`
	Media          []CandidateMedia `json:"media"`
	CreatedAt      string           `json:"created_at"`
	UpdatedAt      string           `json:"updated_at"`
}

// FeedLink 为随手投喂链接记录。
type FeedLink struct {
	ID          int64  `json:"id"`
	URL         string `json:"url"`
	URLNorm     string `json:"url_norm"`
	Channel     string `json:"channel"`
	Note        string `json:"note"`
	Status      string `json:"status"`
	CandidateID *int64 `json:"candidate_id,omitempty"`
	Error       string `json:"error"`
	CreatedBy   *int64 `json:"created_by,omitempty"`
	AuthorName  string `json:"author_name,omitempty"`
	CreatedAt   string `json:"created_at"`
	FetchedAt   string `json:"fetched_at"`
}
