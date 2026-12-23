package props

import "database/sql"

func migratePropModels(tx *sql.Tx) error {
	// SQLite cannot widen a CHECK constraint in place. Keep the same IDs,
	// paths, lock state and indexes so old covers and snapshots still resolve.
	_, err := tx.Exec(`
ALTER TABLE props ADD COLUMN model_json TEXT NOT NULL DEFAULT '';
CREATE TABLE prop_refs_v2(
	id INTEGER PRIMARY KEY,prop_id INTEGER NOT NULL REFERENCES props(id) ON DELETE CASCADE,
	view TEXT NOT NULL CHECK(view IN ('main','left','right','top','back','other')),
	source TEXT NOT NULL CHECK(source IN ('upload','ai','model')),
	status TEXT NOT NULL CHECK(status IN ('candidate','locked','discarded')),
	file TEXT NOT NULL,width INTEGER NOT NULL,height INTEGER NOT NULL,
	prompt TEXT NOT NULL DEFAULT '',model TEXT NOT NULL DEFAULT '',created_by INTEGER NOT NULL,created_at TEXT NOT NULL
);
INSERT INTO prop_refs_v2(id,prop_id,view,source,status,file,width,height,prompt,model,created_by,created_at)
SELECT id,prop_id,view,source,status,file,width,height,prompt,model,created_by,created_at FROM prop_refs;
DROP TABLE prop_refs;
ALTER TABLE prop_refs_v2 RENAME TO prop_refs;
CREATE INDEX prop_refs_prop ON prop_refs(prop_id,view,status);
CREATE UNIQUE INDEX prop_refs_one_locked_view ON prop_refs(prop_id,view) WHERE status='locked';

CREATE TABLE prop_model_drafts(
	id INTEGER PRIMARY KEY,
	job_id INTEGER UNIQUE REFERENCES jobs(id) ON DELETE CASCADE,
	created_by INTEGER NOT NULL,
	shop_id INTEGER,
	prop_id INTEGER,
	prop_updated_at TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 0,
	mode TEXT NOT NULL CHECK(mode IN ('description','recommend','photo')),
	prompt TEXT NOT NULL,
	known_size_cm TEXT NOT NULL DEFAULT '{}',
	suggestion TEXT NOT NULL DEFAULT '{}',
	confirmed_prop_id INTEGER,
	created_at TEXT NOT NULL
);
CREATE INDEX prop_model_drafts_owner ON prop_model_drafts(created_by,id);
CREATE TABLE prop_model_photos(
	draft_id INTEGER NOT NULL REFERENCES prop_model_drafts(id) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	source TEXT NOT NULL CHECK(source='upload'),
	sha256 TEXT NOT NULL,
	data BLOB NOT NULL,
	PRIMARY KEY(draft_id,position)
);
`)
	return err
}
