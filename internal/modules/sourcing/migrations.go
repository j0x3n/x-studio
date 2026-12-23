package sourcing

import (
	"database/sql"
	"time"

	"xstudio/internal/core"
)

const defaultCategoryTargetsJSON = `{"耳饰":0.24,"项链":0.24,"手链":0.22,"耳骨夹":0.12,"戒指":0.10,"胸针":0.08}`

var defaultLeakBlacklist = []string{
	"ripsalis", "MAAYA", "LARICA", "STELLAR HOLLYWOOD", "ete", "Jouete", "agete",
	"NOJESS", "Lilas", "les bon bon", "ARTIDA OUD", "Hirotaka", "Creema", "Minne",
	"29CM", "W Concept", "Musinsa", "hei", "TATIANA", "ROAJU", "engbrox",
	"NUMBERING", "WING BLING", "Hanna543", "STONEHENgE", "Didier Dubot",
	"YIN", "HEFANG", "YVMIN", "OOAK",
}

func (m *Module) Migrations() []core.Migration {
	return []core.Migration{
		{Version: 1, Up: migrateV1},
		{Version: 2, Up: migrateV2},
		{Version: 3, Up: migrateV3},
	}
}

func migrateV1(tx *sql.Tx) error {
	schema := `
CREATE TABLE IF NOT EXISTS sourcing_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	title TEXT NOT NULL DEFAULT '选品拿样工作台',
	launch_date TEXT NOT NULL DEFAULT '',
	budget_cap_cny REAL NOT NULL DEFAULT 3000,
	pkg_budget_cny REAL NOT NULL DEFAULT 200,
	reserve_note TEXT NOT NULL DEFAULT '',
	category_targets TEXT NOT NULL DEFAULT '{}',
	leak_blacklist TEXT NOT NULL DEFAULT '[]',
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sourcing_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slot TEXT NOT NULL UNIQUE,
	pool TEXT NOT NULL DEFAULT 'main' CHECK (pool IN ('main','backup','eliminated')),
	category TEXT NOT NULL DEFAULT '项链',
	sort_ord INTEGER NOT NULL DEFAULT 100,
	cn_name TEXT NOT NULL,
	orig_title TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT '',
	source_id TEXT NOT NULL DEFAULT '',
	merged_id TEXT NOT NULL DEFAULT '',
	craft_mode TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT '',
	metal_tone TEXT NOT NULL DEFAULT '',
	priority TEXT NOT NULL DEFAULT 'P1 待定',
	priority_old TEXT NOT NULL DEFAULT '',
	priority_note TEXT NOT NULL DEFAULT '',
	score_10 REAL NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','quoted','taken','skip')),
	stall_name TEXT NOT NULL DEFAULT '',
	stall_contact TEXT NOT NULL DEFAULT '',
	sample_cost_low REAL NOT NULL DEFAULT 0,
	sample_cost_high REAL NOT NULL DEFAULT 0,
	sample_cost_mid REAL NOT NULL DEFAULT 0,
	bulk_cost_low REAL NOT NULL DEFAULT 0,
	bulk_cost_high REAL NOT NULL DEFAULT 0,
	bulk_cost_mid REAL NOT NULL DEFAULT 0,
	quality_tier_notes TEXT NOT NULL DEFAULT '',
	actual_quote_low REAL,
	actual_quote_high REAL,
	supplier_quote_low REAL,
	supplier_quote_high REAL,
	supplier_note TEXT NOT NULL DEFAULT '',
	supplier_updated_at TEXT NOT NULL DEFAULT '',
	freight_cny REAL NOT NULL DEFAULT 0,
	qty INTEGER NOT NULL DEFAULT 1,
	retail_price REAL NOT NULL DEFAULT 0,
	fixed_cost REAL NOT NULL DEFAULT 9,
	bid_keyword TEXT NOT NULL DEFAULT '',
	ad_cost_est REAL NOT NULL DEFAULT 0,
	wxt_metric TEXT NOT NULL DEFAULT '',
	asian_fit_note TEXT NOT NULL DEFAULT '',
	zhuji_specs TEXT NOT NULL DEFAULT '',
	supplier_specs TEXT NOT NULL DEFAULT '',
	title_template TEXT NOT NULL DEFAULT '',
	shoot_note TEXT NOT NULL DEFAULT '',
	match_level TEXT NOT NULL DEFAULT '',
	opportunity_code TEXT NOT NULL DEFAULT '',
	rexiao_min_price REAL NOT NULL DEFAULT 0,
	rexiao_max_sales TEXT NOT NULL DEFAULT '',
	evidence_summary TEXT NOT NULL DEFAULT '',
	elim_reason TEXT NOT NULL DEFAULT '',
	v3_reeval_note TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	competitors_json TEXT NOT NULL DEFAULT '[]',
	xhs_metrics_json TEXT NOT NULL DEFAULT '',
	xhs_crosscheck_json TEXT NOT NULL DEFAULT '',
	priority_audit_json TEXT NOT NULL DEFAULT '',
	candidate_id INTEGER,
	batch_date TEXT NOT NULL DEFAULT '',
	cjk_style_tag TEXT NOT NULL DEFAULT '',
	cjk_fit_score REAL NOT NULL DEFAULT 0,
	cjk_fit_json TEXT NOT NULL DEFAULT '',
	craft_grade TEXT NOT NULL DEFAULT '',
	adapt_note TEXT NOT NULL DEFAULT '',
	trend_stage TEXT NOT NULL DEFAULT '',
	recheck_due_on TEXT NOT NULL DEFAULT '',
	product_id INTEGER,
	created_by INTEGER,
	created_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sourcing_items_pool_sort ON sourcing_items(pool, sort_ord, id);
CREATE INDEX IF NOT EXISTS idx_sourcing_items_category ON sourcing_items(category, pool);

CREATE TABLE IF NOT EXISTS sourcing_item_links (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL REFERENCES sourcing_items(id) ON DELETE CASCADE,
	legacy_id INTEGER,
	label TEXT NOT NULL,
	url TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'custom',
	created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_sourcing_links_legacy ON sourcing_item_links(item_id, legacy_id) WHERE legacy_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_sourcing_links_item ON sourcing_item_links(item_id);

CREATE TABLE IF NOT EXISTS sourcing_item_media (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL REFERENCES sourcing_items(id) ON DELETE CASCADE,
	legacy_id INTEGER,
	kind TEXT NOT NULL DEFAULT 'stall_photo' CHECK (kind IN ('prototype','rx_png','zh_png','stall_photo','extra')),
	label TEXT NOT NULL,
	file TEXT NOT NULL,
	share_name TEXT NOT NULL UNIQUE,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 10,
	created_by INTEGER,
	created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_sourcing_media_legacy ON sourcing_item_media(item_id, legacy_id) WHERE legacy_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_sourcing_media_item ON sourcing_item_media(item_id, sort_order, id);

CREATE TABLE IF NOT EXISTS sourcing_item_notes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL REFERENCES sourcing_items(id) ON DELETE CASCADE,
	legacy_id INTEGER,
	user_id INTEGER,
	author TEXT NOT NULL DEFAULT '我',
	content TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_sourcing_notes_legacy ON sourcing_item_notes(item_id, legacy_id) WHERE legacy_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_sourcing_notes_item ON sourcing_item_notes(item_id, id DESC);

CREATE TABLE IF NOT EXISTS sourcing_quote_log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	item_id INTEGER NOT NULL REFERENCES sourcing_items(id) ON DELETE CASCADE,
	slot TEXT NOT NULL,
	quote_low REAL,
	quote_high REAL,
	note TEXT NOT NULL DEFAULT '',
	ip TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sourcing_quote_log_item ON sourcing_quote_log(item_id, id DESC);

CREATE TABLE IF NOT EXISTS sourcing_candidates (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	batch_date TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL DEFAULT 'inbox' CHECK (state IN ('inbox','queued','inspiration','dismissed','promoted')),
	channel TEXT NOT NULL DEFAULT 'xhs',
	platform TEXT NOT NULL DEFAULT '',
	source_url TEXT NOT NULL DEFAULT '',
	url_norm TEXT NOT NULL UNIQUE,
	note_id TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	price_hint REAL,
	cjk_style_tag TEXT NOT NULL DEFAULT '',
	cjk_fit_score REAL NOT NULL DEFAULT 0,
	cjk_fit_json TEXT NOT NULL DEFAULT '',
	craft_grade TEXT NOT NULL DEFAULT '',
	adapt_note TEXT NOT NULL DEFAULT '',
	trend_stage TEXT NOT NULL DEFAULT '',
	recheck_due_on TEXT NOT NULL DEFAULT '',
	xhs_metrics_json TEXT NOT NULL DEFAULT '',
	dedup_json TEXT NOT NULL DEFAULT '',
	pailitao_status TEXT NOT NULL DEFAULT 'none' CHECK (pailitao_status IN ('none','queued','done','failed')),
	pailitao_json TEXT NOT NULL DEFAULT '',
	promoted_item_id INTEGER,
	triaged_by INTEGER,
	triaged_at TEXT NOT NULL DEFAULT '',
	prev_state TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sourcing_cand_state_batch ON sourcing_candidates(state, batch_date DESC);
CREATE INDEX IF NOT EXISTS idx_sourcing_cand_cat_state ON sourcing_candidates(category, state);
CREATE INDEX IF NOT EXISTS idx_sourcing_cand_recheck ON sourcing_candidates(recheck_due_on) WHERE trend_stage='EARLY_TREND';
CREATE UNIQUE INDEX IF NOT EXISTS idx_sourcing_cand_note_id ON sourcing_candidates(note_id) WHERE note_id<>'';

CREATE TABLE IF NOT EXISTS sourcing_candidate_media (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	candidate_id INTEGER NOT NULL REFERENCES sourcing_candidates(id) ON DELETE CASCADE,
	kind TEXT NOT NULL DEFAULT 'source' CHECK (kind IN ('source','zh_png','rx_png')),
	file TEXT NOT NULL,
	dhash TEXT NOT NULL DEFAULT '',
	ahash TEXT NOT NULL DEFAULT '',
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sourcing_cand_media_cand ON sourcing_candidate_media(candidate_id, sort_order, id);

CREATE TABLE IF NOT EXISTS sourcing_feed_links (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	url TEXT NOT NULL,
	url_norm TEXT NOT NULL UNIQUE,
	channel TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','fetched','failed','ignored')),
	candidate_id INTEGER,
	error TEXT NOT NULL DEFAULT '',
	created_by INTEGER,
	created_at TEXT NOT NULL,
	fetched_at TEXT NOT NULL DEFAULT ''
);
`
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	_, err := tx.Exec(`
INSERT OR IGNORE INTO sourcing_settings(
	id, title, launch_date, budget_cap_cny, pkg_budget_cny, reserve_note,
	category_targets, leak_blacklist, updated_at
) VALUES(1, '2027 春节/情人节 · 淡水珍珠×水晶选品拿样台', '2027-01-10', 3000, 200,
	'预算含包材打样约 ¥200，按大小/品质档位以区间值核算', ?, ?, ?)`,
		defaultCategoryTargetsJSON, core.JS(defaultLeakBlacklist), core.Now())
	return err
}

func migrateV2(tx *sql.Tx) error {
	// 1. sourcing_settings 新增 last_launch_date 列（幂等检查）
	hasCol := false
	colRows, err := tx.Query(`PRAGMA table_info(sourcing_settings)`)
	if err != nil {
		return err
	}
	for colRows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := colRows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = colRows.Close()
			return err
		}
		if name == "last_launch_date" {
			hasCol = true
		}
	}
	if err := colRows.Close(); err != nil {
		return err
	}
	if err := colRows.Err(); err != nil {
		return err
	}
	if !hasCol {
		if _, err := tx.Exec(`ALTER TABLE sourcing_settings ADD COLUMN last_launch_date TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}

	// 2. 回填因历史迁移包误写而偏晚的 sourcing_items.created_at
	type itemRow struct {
		id        int64
		createdAt string
	}
	var items []itemRow
	iRows, err := tx.Query(`SELECT id, created_at FROM sourcing_items`)
	if err != nil {
		return err
	}
	for iRows.Next() {
		var ir itemRow
		if err := iRows.Scan(&ir.id, &ir.createdAt); err != nil {
			_ = iRows.Close()
			return err
		}
		items = append(items, ir)
	}
	if err := iRows.Close(); err != nil {
		return err
	}
	if err := iRows.Err(); err != nil {
		return err
	}

	loc := chinaLocation()
	type childTime struct {
		raw string
		t   time.Time
	}
	earliest := map[int64]childTime{}
	cRows, err := tx.Query(`
SELECT item_id, created_at FROM sourcing_item_media WHERE legacy_id IS NOT NULL
UNION ALL
SELECT item_id, created_at FROM sourcing_item_links WHERE legacy_id IS NOT NULL`)
	if err != nil {
		return err
	}
	for cRows.Next() {
		var itemID int64
		var raw string
		if err := cRows.Scan(&itemID, &raw); err != nil {
			_ = cRows.Close()
			return err
		}
		t, ok := parseFlexTime(raw, loc)
		if !ok {
			continue
		}
		if cur, exists := earliest[itemID]; !exists || t.Before(cur.t) {
			earliest[itemID] = childTime{raw: raw, t: t}
		}
	}
	if err := cRows.Close(); err != nil {
		return err
	}
	if err := cRows.Err(); err != nil {
		return err
	}

	for _, it := range items {
		ct, ok := earliest[it.id]
		if !ok {
			continue
		}
		curT, curOK := parseFlexTime(it.createdAt, loc)
		if !curOK || ct.t.Before(curT) {
			if _, err := tx.Exec(`UPDATE sourcing_items SET created_at=? WHERE id=?`, ct.raw, it.id); err != nil {
				return err
			}
		}
	}
	return nil
}

func migrateV3(tx *sql.Tx) error {
	cols := map[string]bool{}
	rows, err := tx.Query(`PRAGMA table_info(sourcing_item_media)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		cols[name] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !cols["dhash"] {
		if _, err := tx.Exec(`ALTER TABLE sourcing_item_media ADD COLUMN dhash TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !cols["ahash"] {
		if _, err := tx.Exec(`ALTER TABLE sourcing_item_media ADD COLUMN ahash TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}
