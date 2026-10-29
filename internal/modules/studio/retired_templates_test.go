package studio_test

import (
	"testing"

	"xstudio/internal/modules/studio"
)

func TestHTMLTemplateEndpointsRetired(t *testing.T) {
	env := newTestEnv(t, nil)
	env.login(t, "admin", "AdminPassword123!")
	for _, test := range []struct {
		method, path string
		body         Object
	}{
		{"GET", "/api/templates", nil},
		{"PUT", "/api/shops/1/template-prefs", Object{"default_detail": "cream"}},
		{"PUT", "/api/listings/1/render", Object{"mode": "html"}},
		{"POST", "/api/render/batch", Object{"listing_ids": []int64{1}, "detail_template": "cream"}},
	} {
		env.req(t, test.method, test.path, test.body, 410)
	}
	var jobs int
	if err := env.c.DB.QueryRow("SELECT count(*) FROM jobs").Scan(&jobs); err != nil || jobs != 0 {
		t.Fatal("retired endpoints created jobs", jobs, err)
	}
}

func TestRetiredHTMLMigrationPreservesHistory(t *testing.T) {
	env := newTestEnv(t, nil)
	env.login(t, "admin", "AdminPassword123!")
	env.req(t, "POST", "/api/products", Object{"name": "历史商品", "shop_ids": []int64{1}}, 201)
	if _, err := env.c.DB.Exec("UPDATE listing_render SET mode='html',rendered_template='cream',review_status='approved',render_note='历史成品'"); err != nil {
		t.Fatal(err)
	}
	tx, err := env.c.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	migrations := studio.New(env.c).Migrations()
	if err := migrations[len(migrations)-1].Up(tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var mode, rendered, review, note string
	if err := env.c.DB.QueryRow("SELECT mode,rendered_template,review_status,render_note FROM listing_render LIMIT 1").Scan(&mode, &rendered, &review, &note); err != nil {
		t.Fatal(err)
	}
	if mode != "ai" || rendered != "cream" || review != "approved" || note != "历史成品" {
		t.Fatal(mode, rendered, review, note)
	}
}
