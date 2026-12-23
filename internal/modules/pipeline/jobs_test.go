package pipeline

import (
	"fmt"
	"testing"
	"xstudio/internal/core"
)

func TestPropModelJobVisibility(t *testing.T) {
	f := newFixture(t, nil)
	f.login(t, "admin")
	owner := f.newUser(t, "model_owner", 2, 1)
	f.newUser(t, "model_other", 2, 1)
	if _, err := f.a.DB.Exec(`CREATE TABLE prop_model_drafts(id INTEGER PRIMARY KEY,shop_id INTEGER,created_by INTEGER);
INSERT INTO prop_model_drafts VALUES(1,1,?)`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.DB.Exec("UPDATE roles SET perms=? WHERE id=2", core.JS([]string{core.CreativeTemplate})); err != nil {
		t.Fatal(err)
	}
	result, err := f.a.DB.Exec("INSERT INTO jobs(target_id,target_type,user_id,kind,status,created_at,steps) VALUES(1,'prop_model',?,'props.model_suggest','done',?,'')", owner, now())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	path := fmt.Sprintf("/api/jobs/%d", id)
	f.login(t, "model_owner")
	f.req(t, "GET", path, nil, 200)
	f.login(t, "model_other")
	f.req(t, "GET", path, nil, 404)
	if _, err = f.a.DB.Exec("DELETE FROM user_shops WHERE user_id=?", owner); err != nil {
		t.Fatal(err)
	}
	f.login(t, "model_owner")
	f.req(t, "GET", path, nil, 404)
	if _, err = f.a.DB.Exec("UPDATE prop_model_drafts SET shop_id=NULL"); err != nil {
		t.Fatal(err)
	}
	f.req(t, "GET", path, nil, 200)
	if _, err = f.a.DB.Exec("UPDATE roles SET perms='[]' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	f.login(t, "model_owner")
	f.req(t, "GET", path, nil, 404)
}

func TestMarketJobShopVisibility(t *testing.T) {
	f := newFixture(t, nil)
	f.login(t, "admin")
	shop := idOf(f.req(t, "POST", "/api/shops", Object{"name": "另一店", "platform": "other", "language": "en"}, 201), "shop")
	f.newUser(t, "ops_reader", 2, 1)
	f.newUser(t, "other_ops", 2, shop)
	if _, err := f.a.DB.Exec("UPDATE roles SET perms=? WHERE id=2", core.JS([]string{core.OpsAdvice})); err != nil {
		t.Fatal(err)
	}
	result, err := f.a.DB.Exec("INSERT INTO jobs(target_id,target_type,user_id,kind,status,created_at,steps) VALUES(1,'shop',1,'market.diagnose','done',?,'')", now())
	if err != nil {
		t.Fatal(err)
	}
	jid, _ := result.LastInsertId()
	path := fmt.Sprintf("/api/jobs/%d", jid)
	f.login(t, "ops_reader")
	f.req(t, "GET", path, nil, 200)
	f.login(t, "other_ops")
	f.req(t, "GET", path, nil, 404)
	if _, err = f.a.DB.Exec("UPDATE roles SET perms='[]' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	f.login(t, "ops_reader")
	f.req(t, "GET", path, nil, 404)
}

func TestCreativeJobListingVisibility(t *testing.T) {
	f := newFixture(t, nil)
	f.login(t, "admin")
	lid := f.product(t)
	shop := idOf(f.req(t, "POST", "/api/shops", Object{"name": "另一店", "platform": "other", "language": "en"}, 201), "shop")
	f.newUser(t, "creative_reader", 2, 1)
	f.newUser(t, "other_reader", 2, shop)
	if _, err := f.a.DB.Exec(`CREATE TABLE creative_sets(id INTEGER PRIMARY KEY,listing_id INTEGER);
CREATE TABLE creative_items(id INTEGER PRIMARY KEY,set_id INTEGER,listing_id INTEGER);`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.DB.Exec("INSERT INTO creative_sets VALUES(1,?); INSERT INTO creative_items VALUES(1,1,NULL),(2,NULL,?)", lid, lid); err != nil {
		t.Fatal(err)
	}
	for index, target := range []string{"creative_set", "creative_item", "creative_item"} {
		targetID := 1
		if index == 2 {
			targetID = 2
		}
		result, err := f.a.DB.Exec("INSERT INTO jobs(target_id,target_type,user_id,kind,status,created_at,steps) VALUES(?,?,1,'creative.item','done',?,'')", targetID, target, now())
		if err != nil {
			t.Fatal(err)
		}
		jid, _ := result.LastInsertId()
		f.login(t, "creative_reader")
		f.req(t, "GET", fmt.Sprintf("/api/jobs/%d", jid), nil, 200)
		f.login(t, "other_reader")
		f.req(t, "GET", fmt.Sprintf("/api/jobs/%d", jid), nil, 404)
	}
}

func TestContentPlanJobListingVisibility(t *testing.T) {
	f := newFixture(t, nil)
	f.login(t, "admin")
	lid := f.product(t)
	shop := idOf(f.req(t, "POST", "/api/shops", Object{"name": "另一店", "platform": "other", "language": "en"}, 201), "shop")
	f.newUser(t, "plan_reader", 2, 1)
	f.newUser(t, "other_plan_reader", 2, shop)
	if _, err := f.a.DB.Exec(`CREATE TABLE creative_recommendations(id INTEGER PRIMARY KEY,listing_id INTEGER); INSERT INTO creative_recommendations VALUES(1,?)`, lid); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.DB.Exec("UPDATE roles SET perms=? WHERE id=2", core.JS([]string{core.CreativeRun})); err != nil {
		t.Fatal(err)
	}
	result, err := f.a.DB.Exec("INSERT INTO jobs(target_id,target_type,user_id,kind,status,created_at,steps) VALUES(1,'creative_recommendation',1,'creative.recommend','done',?,'')", now())
	if err != nil {
		t.Fatal(err)
	}
	jid, _ := result.LastInsertId()
	path := fmt.Sprintf("/api/jobs/%d", jid)
	f.login(t, "plan_reader")
	f.req(t, "GET", path, nil, 200)
	f.login(t, "other_plan_reader")
	f.req(t, "GET", path, nil, 404)
	if _, err = f.a.DB.Exec("UPDATE roles SET perms='[]' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	f.login(t, "plan_reader")
	f.req(t, "GET", path, nil, 404)
}
