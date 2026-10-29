package creative

import (
	"fmt"
	"testing"
	"xstudio/internal/core"
)

func TestSetDeletePartialOutputAndAuditRollback(t *testing.T) {
	f := newFixture(t)
	source := f.source(t)
	result, err := f.c.DB.Exec(`INSERT INTO assets(product_id,file,orig_name,width,height,kind,created_by,created_at) VALUES(?,'output.png','output',160,120,'output',1,?)`, f.productID, core.Now())
	if err != nil {
		t.Fatal(err)
	}
	output, _ := result.LastInsertId()
	set, items := f.makeSet(t, testTemplate("none"), 3)
	other, _ := f.makeSet(t, testTemplate("none"), 1)
	f.exec(t, "UPDATE creative_sets SET status='reviewing' WHERE id=?", set.ID)
	f.exec(t, "UPDATE creative_items SET source_asset_ids=? WHERE set_id=?", core.JS([]int64{source}), set.ID)
	f.exec(t, "UPDATE creative_items SET output_asset_id=? WHERE id=?", output, items[0].ID)
	f.exec(t, "UPDATE creative_items SET error='生成中断' WHERE id=?", items[1].ID)
	f.exec(t, "UPDATE creative_items SET superseded=1,output_asset_id=? WHERE id=?", output, items[2].ID)
	path := fmt.Sprintf("/api/creative/sets/%d", set.ID)

	f.exec(t, `CREATE TRIGGER fail_set_delete_audit BEFORE INSERT ON audit_log WHEN NEW.action='creative.delete' BEGIN SELECT RAISE(ABORT,'test audit failure'); END`)
	f.request(t, "DELETE", path, nil, 500)
	if f.scalar(t, "SELECT count(*) FROM creative_sets WHERE id=?", set.ID) != 1 || f.scalar(t, "SELECT count(*) FROM creative_items WHERE set_id=?", set.ID) != 3 || f.scalar(t, "SELECT stale FROM assets WHERE id=?", output) != 0 {
		t.Fatal("审计失败后删除或旧图标记没有回滚")
	}
	f.exec(t, "DROP TRIGGER fail_set_delete_audit")
	f.request(t, "DELETE", path, nil, 200)
	f.request(t, "GET", path, nil, 404)
	f.request(t, "DELETE", path, nil, 404)
	if f.scalar(t, "SELECT count(*) FROM creative_items WHERE set_id=?", set.ID) != 0 || f.scalar(t, "SELECT stale FROM assets WHERE id=?", output) != 1 {
		t.Fatal("未清理整套记录、重画历史或生成图片的旧版本标记")
	}
	if f.scalar(t, "SELECT count(*) FROM assets WHERE id=? AND stale=0", source) != 1 || f.scalar(t, "SELECT count(*) FROM creative_items WHERE set_id=?", other.ID) != 1 {
		t.Fatal("删除影响了原图或其他套装")
	}
	if f.scalar(t, "SELECT count(*) FROM audit_log WHERE action='creative.delete' AND target_id=?", set.ID) != 1 {
		t.Fatal("缺少删除审计")
	}
	listed := f.request(t, "GET", fmt.Sprintf("/api/listings/%d/creative", f.listingID), nil, 200)
	remaining := listed["items"].([]any)
	if len(remaining) != 1 || int64(number(remaining[0].(map[string]any)["id"])) != other.ID {
		t.Fatal("列表没有保留其他套装", listed)
	}
}

func TestSetDeleteBlocksActiveSetAndItemJobs(t *testing.T) {
	f := newFixture(t)
	set, items := f.makeSet(t, testTemplate("none"), 1)
	path := fmt.Sprintf("/api/creative/sets/%d", set.ID)
	for _, target := range []struct {
		kind string
		id   int64
	}{{"creative_set", set.ID}, {"creative_item", items[0].ID}} {
		for _, status := range []string{"queued", "running"} {
			f.exec(t, "INSERT INTO jobs(target_id,target_type,user_id,kind,status,created_at,steps) VALUES(?,?,1,'creative.item',?,?, '')", target.id, target.kind, status, core.Now())
			f.request(t, "DELETE", path, nil, 409)
			if f.scalar(t, "SELECT count(*) FROM creative_sets WHERE id=?", set.ID) != 1 || f.scalar(t, "SELECT count(*) FROM creative_items WHERE set_id=?", set.ID) != 1 {
				t.Fatal("删除了处理中的套装", target.kind, status)
			}
			f.exec(t, "UPDATE jobs SET status='failed'")
		}
	}
	f.request(t, "DELETE", path, nil, 200)
}

func TestSetDeleteRequiresPermissionAndShopScope(t *testing.T) {
	f := newFixture(t)
	set, _ := f.makeSet(t, testTemplate("none"), 1)
	path := fmt.Sprintf("/api/creative/sets/%d", set.ID)
	role := f.request(t, "POST", "/api/roles", core.Object{"key": "set-delete-test", "name": "套装删除测试", "scope": "shops", "perms": []string{}}, 201)["role"].(map[string]any)
	f.request(t, "POST", "/api/users", core.Object{"username": "set-deleter", "password": "password123", "role_id": role["id"]}, 201)
	f.request(t, "POST", "/api/login", core.Object{"username": "set-deleter", "password": "password123"}, 200)
	f.request(t, "DELETE", path, nil, 403)
	f.exec(t, "UPDATE roles SET perms=? WHERE id=?", core.JS([]string{core.CreativeRun}), role["id"])
	f.request(t, "DELETE", path, nil, 404)
	if f.scalar(t, "SELECT count(*) FROM creative_sets WHERE id=?", set.ID) != 1 {
		t.Fatal("未授权用户删除了套装")
	}
}
