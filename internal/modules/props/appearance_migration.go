package props

import "database/sql"

func migratePropAppearances(tx *sql.Tx) error {
	_, err := tx.Exec(`
ALTER TABLE props ADD COLUMN appearance_id INTEGER;
CREATE TABLE prop_appearance_sets(
	id INTEGER PRIMARY KEY,
	prop_id INTEGER NOT NULL REFERENCES props(id) ON DELETE CASCADE,
	shop_id INTEGER,
	model_version INTEGER NOT NULL,
	spec TEXT NOT NULL,
	description TEXT NOT NULL,
	phase TEXT NOT NULL CHECK(phase IN ('preview_pending','preview_ready','views_pending','ready','confirmed')),
	job_id INTEGER REFERENCES jobs(id) ON DELETE SET NULL,
	input_ref_id INTEGER,
	input_file TEXT NOT NULL DEFAULT '',
	input_sha256 TEXT NOT NULL DEFAULT '',
	approved_main_sha256 TEXT NOT NULL DEFAULT '',
	views TEXT NOT NULL DEFAULT '[]',
	created_by INTEGER NOT NULL,
	created_at TEXT NOT NULL,
	confirmed_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX prop_appearance_sets_prop ON prop_appearance_sets(prop_id,id);
`)
	return err
}

func migratePropAppearanceBatches(tx *sql.Tx) error {
	_, err := tx.Exec(`
ALTER TABLE prop_appearance_sets ADD COLUMN batch_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE prop_appearance_sets ADD COLUMN variant_index INTEGER NOT NULL DEFAULT 1 CHECK(variant_index BETWEEN 1 AND 3);
ALTER TABLE prop_appearance_sets ADD COLUMN variant_count INTEGER NOT NULL DEFAULT 1 CHECK(variant_count BETWEEN 1 AND 3);
ALTER TABLE prop_appearance_sets ADD COLUMN preview_error TEXT NOT NULL DEFAULT '';
UPDATE prop_appearance_sets SET batch_id=id;
CREATE UNIQUE INDEX prop_appearance_sets_batch ON prop_appearance_sets(prop_id,batch_id,variant_index) WHERE batch_id>0;
`)
	return err
}

func migratePropBottomView(tx *sql.Tx) error {
	// Widen the view constraint while keeping reference IDs and frozen paths.
	_, err := tx.Exec(`
CREATE TABLE prop_refs_v5(
	id INTEGER PRIMARY KEY,prop_id INTEGER NOT NULL REFERENCES props(id) ON DELETE CASCADE,
	view TEXT NOT NULL CHECK(view IN ('main','left','right','top','back','bottom','other')),
	source TEXT NOT NULL CHECK(source IN ('upload','ai','model')),
	status TEXT NOT NULL CHECK(status IN ('candidate','locked','discarded')),
	file TEXT NOT NULL,width INTEGER NOT NULL,height INTEGER NOT NULL,
	prompt TEXT NOT NULL DEFAULT '',model TEXT NOT NULL DEFAULT '',created_by INTEGER NOT NULL,created_at TEXT NOT NULL
);
INSERT INTO prop_refs_v5(id,prop_id,view,source,status,file,width,height,prompt,model,created_by,created_at)
SELECT id,prop_id,view,source,status,file,width,height,prompt,model,created_by,created_at FROM prop_refs;
DROP TABLE prop_refs;
ALTER TABLE prop_refs_v5 RENAME TO prop_refs;
CREATE INDEX prop_refs_prop ON prop_refs(prop_id,view,status);
CREATE UNIQUE INDEX prop_refs_one_locked_view ON prop_refs(prop_id,view) WHERE status='locked';
`)
	return err
}
