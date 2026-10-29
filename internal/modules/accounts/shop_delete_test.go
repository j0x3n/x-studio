package accounts

import (
	"database/sql"
	"strconv"
	"testing"

	"xstudio/internal/core"
	"xstudio/internal/modules/assets"
	"xstudio/internal/modules/creative"
	"xstudio/internal/modules/finance"
	"xstudio/internal/modules/market"
	"xstudio/internal/modules/scenes"
)

func newShopDeletionFixture(t *testing.T) *shopFixture {
	t.Helper()
	return newShopFixtureWith(t, func(c *core.Core) []core.Module {
		return []core.Module{assets.New(c), finance.New(c), scenes.New(c), creative.New(c), market.New(c)}
	})
}

func shopExec(t *testing.T, f *shopFixture, query string, args ...any) int64 {
	t.Helper()
	res, err := f.db.Exec(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func shopCount(t *testing.T, f *shopFixture, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDeleteArchivedShopCleansSettingsAndRollsBack(t *testing.T) {
	f := newShopDeletionFixture(t)
	shop := f.call(t, "POST", "/api/shops", core.Object{"name": "待删除店铺", "platform": "taobao", "language": "zh-CN"}, 201)["shop"].(map[string]any)
	id := int64(shop["id"].(float64))
	path := "/api/shops/" + strconv.FormatInt(id, 10)
	f.call(t, "DELETE", path, nil, 409)
	f.call(t, "PATCH", path, core.Object{"archived": true}, 200)
	shopExec(t, f, "INSERT INTO user_shops(user_id,shop_id) VALUES(1,?)", id)
	shopExec(t, f, "INSERT INTO creative_shop_settings(shop_id,about_text,updated_at) VALUES(?,'店铺文案',?)", id, core.Now())
	shopExec(t, f, "INSERT INTO market_shop_settings(shop_id,updated_at) VALUES(?,?)", id, core.Now())
	sceneID := shopExec(t, f, "INSERT INTO scenes(name,created_by,created_at,updated_at) VALUES('通用场景',1,?,?)", core.Now(), core.Now())
	shopExec(t, f, "INSERT INTO scene_bindings(target_type,target_id,scene_id,updated_by,updated_at) VALUES('shop',?,?,1,?)", id, sceneID, core.Now())
	assertRetained := func() {
		t.Helper()
		for _, query := range []string{
			"SELECT count(*) FROM shops WHERE id=?",
			"SELECT count(*) FROM user_shops WHERE shop_id=?",
			"SELECT count(*) FROM creative_shop_settings WHERE shop_id=?",
			"SELECT count(*) FROM market_shop_settings WHERE shop_id=?",
			"SELECT count(*) FROM scene_bindings WHERE target_type='shop' AND target_id=?",
		} {
			if shopCount(t, f, query, id) != 1 {
				t.Fatal("删除失败后数据未回滚：", query)
			}
		}
		if shopCount(t, f, "SELECT count(*) FROM audit_log WHERE action='shop.delete' AND target_id=?", id) != 0 {
			t.Fatal("失败的删除写入了成功审计")
		}
	}
	// 上架版本阻止删除，清理账号分配及各模块设置必须整体回滚。
	productID := shopExec(t, f, "INSERT INTO products(name,category_id,created_by,created_at,updated_at) VALUES('商品',1,1,?,?)", core.Now(), core.Now())
	shopExec(t, f, "INSERT INTO listings(product_id,shop_id,created_by,created_at,updated_at) VALUES(?,?,1,?,?)", productID, id, core.Now(), core.Now())
	f.call(t, "DELETE", path, nil, 409)
	assertRetained()
	shopExec(t, f, "DELETE FROM listings WHERE product_id=?", productID)
	// 审计失败也不能留下已删除的店铺或被清掉的设置。
	shopExec(t, f, "CREATE TRIGGER reject_shop_audit BEFORE INSERT ON audit_log WHEN NEW.action='shop.delete' BEGIN SELECT RAISE(ABORT,'audit unavailable'); END")
	f.call(t, "DELETE", path, nil, 500)
	assertRetained()
	shopExec(t, f, "DROP TRIGGER reject_shop_audit")
	f.call(t, "DELETE", path, nil, 200)
	for _, query := range []string{
		"SELECT count(*) FROM shops WHERE id=?",
		"SELECT count(*) FROM user_shops WHERE shop_id=?",
		"SELECT count(*) FROM creative_shop_settings WHERE shop_id=?",
		"SELECT count(*) FROM market_shop_settings WHERE shop_id=?",
		"SELECT count(*) FROM scene_bindings WHERE target_type='shop' AND target_id=?",
	} {
		if shopCount(t, f, query, id) != 0 {
			t.Fatal("删除后仍有残留：", query)
		}
	}
	if shopCount(t, f, "SELECT count(*) FROM scenes WHERE id=?", sceneID) != 1 || shopCount(t, f, "SELECT count(*) FROM products WHERE id=?", productID) != 1 {
		t.Fatal("删除店铺影响了商品或全局场景")
	}
	if shopCount(t, f, "SELECT count(*) FROM audit_log WHERE action='shop.delete' AND target_id=? AND json_extract(detail,'$.name')='待删除店铺'", id) != 1 {
		t.Fatal("缺少删除审计")
	}
	for _, url := range []string{"/api/shops", "/api/me"} {
		key := "items"
		if url == "/api/me" {
			key = "shops"
		}
		for _, item := range f.call(t, "GET", url, nil, 200)[key].([]any) {
			if int64(item.(map[string]any)["id"].(float64)) == id {
				t.Fatal("已删除店铺仍在列表中：", url)
			}
		}
	}
	f.call(t, "DELETE", path, nil, 404)
	rows, err := f.db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() || rows.Err() != nil {
		t.Fatal("删除破坏了外键完整性", rows.Err())
	}
}

func TestDeleteArchivedShopProtectsFinanceHistory(t *testing.T) {
	f := newShopDeletionFixture(t)
	shopExec(t, f, "UPDATE shops SET archived=1 WHERE id=1")
	accountID := shopExec(t, f, "INSERT INTO fin_accounts(name,kind,currency,opening_balance,created_by,created_at,updated_at) VALUES('全局账户','cash','CNY',0,1,?,?)", core.Now(), core.Now())
	// 全局账户的店铺流水没有店铺外键，必须单独拦截以保留账务归属。
	shopExec(t, f, "INSERT INTO fin_entries(account_id,direction,amount,category,occurred_at,shop_id,source_type,created_by,created_at) VALUES(?,'in',100,'其他',?,1,'manual',1,?)", accountID, core.Now(), core.Now())
	f.call(t, "DELETE", "/api/shops/1", nil, 409)
	if shopCount(t, f, "SELECT count(*) FROM shops WHERE id=1") != 1 || shopCount(t, f, "SELECT count(*) FROM fin_entries WHERE shop_id=1") != 1 {
		t.Fatal("有财务历史的店铺被删除")
	}
}

func TestDeleteArchivedShopNamesModelDependency(t *testing.T) {
	f := newShopDeletionFixture(t)
	shopExec(t, f, "UPDATE shops SET archived=1 WHERE id=1")
	shopExec(t, f, "INSERT INTO shop_models(shop_id,name,created_by,created_at,updated_at) VALUES(1,'小林',1,?,?)", core.Now(), core.Now())
	got := f.call(t, "DELETE", "/api/shops/1", nil, 409)
	if got["error"] != "该店铺还有 1 个店铺模特，请到「模特库」把模特改到其他店铺或设为全局后再删除" {
		t.Fatal(got)
	}
	if shopCount(t, f, "SELECT count(*) FROM shops WHERE id=1") != 1 {
		t.Fatal("关联模特时店铺被删除")
	}
}

func TestDeleteArchivedShopPermissions(t *testing.T) {
	f := newShopFixture(t)
	operator := shopCount(t, f, "SELECT id FROM roles WHERE key='operator'")
	user := f.call(t, "POST", "/api/users", core.Object{"username": "shop-operator", "password": "password123", "role_id": operator, "shop_ids": []int{1}}, 201)["user"].(map[string]any)
	shopExec(t, f, "UPDATE shops SET archived=1 WHERE id=1")
	f.call(t, "POST", "/api/logout", nil, 200)
	f.call(t, "POST", "/api/login", core.Object{"username": "shop-operator", "password": "password123"}, 200)
	f.call(t, "DELETE", "/api/shops/1", nil, 403)
	// 有店铺管理权限的分店角色仍只能删自己有权访问的店。
	role := shopExec(t, f, "INSERT INTO roles(key,name,scope,perms,created_at) VALUES('shop-manager','店铺管理','shops',?,?)", core.JS([]string{core.AdminShops}), core.Now())
	shopExec(t, f, "UPDATE users SET role_id=? WHERE id=?", role, int64(user["id"].(float64)))
	shopExec(t, f, "DELETE FROM user_shops WHERE user_id=?", int64(user["id"].(float64)))
	f.call(t, "DELETE", "/api/shops/1", nil, 404)
	shopExec(t, f, "INSERT INTO user_shops(user_id,shop_id) VALUES(?,1)", int64(user["id"].(float64)))
	f.call(t, "DELETE", "/api/shops/1", nil, 200)
	if err := f.db.QueryRow("SELECT id FROM shops WHERE id=1").Scan(&role); err != sql.ErrNoRows {
		t.Fatal("已分配店铺未删除", err)
	}
}
