package copywriting_test

import (
	"fmt"
	"testing"
)

func TestPublicCopyBlocksScopeVersionsAndArchive(t *testing.T) {
	e := newTestEnv(t, nil)
	e.login(t, "admin", "AdminPassword123!")
	shop2 := e.req(t, "POST", "/api/shops", Object{"name": "另一店", "platform": "taobao", "language": "zh-CN"}, 201)["shop"].(Object)["id"]
	create := func(name string, shop any) Object {
		return e.req(t, "POST", "/api/copy-blocks", Object{"name": name, "kind": "care", "title": "保养", "body": "避免直接接触香水。\n12.345 mm 仅为测试原文。", "shop_id": shop, "categories": []string{"pearl"}}, 201)["block"].(Object)
	}
	global := create("共用保养", nil)
	local := create("本店保养", 1)
	other := create("别店保养", shop2)
	path := func(b Object) string { return fmt.Sprintf("/api/copy-blocks/%.0f", b["id"].(float64)) }
	updated := e.req(t, "PATCH", path(global), Object{"version": 1, "body": "新保养正文"}, 200)["block"].(Object)
	if updated["version"] != float64(2) || updated["body"] != "新保养正文" {
		t.Fatal(updated)
	}
	e.req(t, "PATCH", path(global), Object{"version": 1, "body": "过期编辑"}, 409)
	e.req(t, "POST", "/api/copy-blocks", Object{"name": "空正文", "kind": "care", "body": " "}, 400)
	e.req(t, "POST", "/api/copy-blocks", Object{"name": "坏品类", "kind": "care", "body": "正文", "categories": []string{"missing"}}, 400)
	e.req(t, "PATCH", path(global), Object{"version": 2, "unknown": true}, 400)
	for _, user := range []struct{ name, role string }{{"block_op", "operator"}, {"block_designer", "designer"}, {"block_photo", "photographer"}} {
		e.req(t, "POST", "/api/users", Object{"username": user.name, "password": "Password123!", "role_id": e.roleIDByKey(t, user.role), "shop_ids": []int64{1}}, 201)
	}
	e.login(t, "block_op", "Password123!")
	list := e.req(t, "GET", "/api/copy-blocks", nil, 200)
	if list["total"] != float64(2) {
		t.Fatal("other shop leaked", list)
	}
	e.req(t, "GET", path(other), nil, 404)
	e.req(t, "PATCH", path(other), Object{"version": 1, "body": "跨店修改"}, 404)
	e.req(t, "PATCH", path(global), Object{"version": 2, "body": "修改全局"}, 404)
	e.req(t, "POST", "/api/copy-blocks", Object{"name": "擅建全局", "kind": "care", "body": "正文"}, 403)
	e.req(t, "PATCH", path(local), Object{"version": 1, "shop_id": nil}, 403)
	e.req(t, "PATCH", path(local), Object{"version": 1, "body": "本店修改"}, 200)
	e.req(t, "GET", fmt.Sprintf("/api/copy-blocks?shop_id=%.0f", shop2.(float64)), nil, 404)
	e.login(t, "block_designer", "Password123!")
	e.req(t, "GET", path(global), nil, 200)
	e.req(t, "POST", "/api/copy-blocks", Object{"name": "只读", "kind": "care", "body": "正文"}, 403)
	e.login(t, "block_photo", "Password123!")
	e.req(t, "GET", "/api/copy-blocks", nil, 403)
	e.login(t, "admin", "AdminPassword123!")
	e.req(t, "PATCH", path(global), Object{"version": 2, "archived": true}, 200)
	archived := e.req(t, "GET", "/api/copy-blocks?archived=1", nil, 200)
	if archived["total"] != float64(1) {
		t.Fatal(archived)
	}
	e.req(t, "PATCH", path(global), Object{"version": 3, "archived": false}, 200)
	var audits int
	if err := e.c.DB.QueryRow("SELECT count(*) FROM audit_log WHERE target_type='copy_block'").Scan(&audits); err != nil || audits != 7 {
		t.Fatal(audits, err)
	}
}
