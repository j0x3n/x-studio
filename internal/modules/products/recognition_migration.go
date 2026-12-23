package products

import (
	"database/sql"
	"xstudio/internal/core"
)

func migrateRecognition(tx *sql.Tx) error {
	_, err := tx.Exec(`CREATE TABLE product_recognitions(id INTEGER PRIMARY KEY,product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,job_id INTEGER NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,source_asset_ids TEXT NOT NULL,source_hash TEXT NOT NULL,suggestions TEXT NOT NULL DEFAULT '{}',confirmed_fields TEXT NOT NULL DEFAULT '[]',confirmed_at TEXT,created_at TEXT NOT NULL,updated_at TEXT NOT NULL); CREATE INDEX product_recognitions_product ON product_recognitions(product_id,id);`)
	if err != nil {
		return err
	}
	attrs := []core.CategoryAttr{{Key: "style", Label: "款式", Type: "text"}, {Key: "material", Label: "材质", Type: "text"}, {Key: "colors", Label: "颜色", Type: "multi", Free: true}, {Key: "size", Label: "尺寸", Type: "text"}}
	for _, item := range []struct {
		key, name string
		sort      int
	}{{"general", "通用商品", 0}, {"apparel", "服装", 20}, {"home", "家居", 30}, {"electronics", "数码", 40}, {"accessories", "饰品", 50}} {
		if _, err = tx.Exec(`INSERT OR IGNORE INTO categories(key,name,sort,attrs,created_at,updated_at) VALUES(?,?,?,?,?,?)`, item.key, item.name, item.sort, core.JS(attrs), core.Now(), core.Now()); err != nil {
			return err
		}
	}
	return nil
}
