package creative

import (
	"fmt"
	"testing"
	"xstudio/internal/core"
)

func insertCancelTestJob(t *testing.T, f *fixture, kind, targetType string, targetID int64, status string) int64 {
	t.Helper()
	result, err := f.c.DB.Exec("INSERT INTO jobs(target_id,target_type,user_id,kind,status,created_at,steps) VALUES(?,?,1,?,?,?,'')", targetID, targetType, kind, status, core.Now())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := result.LastInsertId()
	return id
}

func cancelTestText(t *testing.T, f *fixture, query string, args ...any) string {
	t.Helper()
	var value string
	if err := f.c.DB.QueryRow(query, args...).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestSetCancelStopsSetAndItemJobsAndKeepsOutputs(t *testing.T) {
	f := newFixture(t)
	set, items := f.makeSet(t, testTemplate("none"), 1)
	source := f.source(t)
	f.exec(t, "UPDATE creative_sets SET status='generating' WHERE id=?", set.ID)
	f.exec(t, "UPDATE creative_items SET output_asset_id=? WHERE id=?", source, items[0].ID)
	setJob := insertCancelTestJob(t, f, "creative.main", "creative_set", set.ID, "running")
	itemJob := insertCancelTestJob(t, f, "creative.item", "creative_item", items[0].ID, "queued")
	response := f.request(t, "POST", setPath(set.ID, "cancel"), nil, 200)
	if int64(number(response["canceled"])) != 2 {
		t.Fatalf("终止任务数量不正确：%+v", response)
	}
	for _, id := range []int64{setJob, itemJob} {
		if got := cancelTestText(t, f, "SELECT status FROM jobs WHERE id=?", id); got != "canceled" {
			t.Fatalf("任务 %d 未取消：%s", id, got)
		}
	}
	if got := cancelTestText(t, f, "SELECT status FROM creative_sets WHERE id=?", set.ID); got != "reviewing" {
		t.Fatalf("套图没有回到复核：%s", got)
	}
	if got := f.scalar(t, "SELECT output_asset_id FROM creative_items WHERE id=?", items[0].ID); got != source {
		t.Fatalf("已生成图片引用被修改：%d", got)
	}
	if f.scalar(t, "SELECT count(*) FROM audit_log WHERE action='creative.cancel' AND target_id=?", set.ID) != 1 {
		t.Fatal("缺少终止套图审计")
	}
	f.request(t, "POST", setPath(set.ID, "cancel"), nil, 409)
}

func TestSetCancelRequiresPermission(t *testing.T) {
	f := newFixture(t)
	set, _ := f.makeSet(t, testTemplate("none"), 1)
	insertCancelTestJob(t, f, "creative.main", "creative_set", set.ID, "running")
	role := f.request(t, "POST", "/api/roles", core.Object{"key": "cancel-test", "name": "取消测试", "scope": "shops", "perms": []string{}}, 201)["role"].(map[string]any)
	f.request(t, "POST", "/api/users", core.Object{"username": "cancel-test", "password": "password123", "role_id": role["id"]}, 201)
	f.request(t, "POST", "/api/login", core.Object{"username": "cancel-test", "password": "password123"}, 200)
	f.request(t, "POST", fmt.Sprintf("/api/creative/sets/%d/cancel", set.ID), nil, 403)
	if got := cancelTestText(t, f, "SELECT status FROM jobs WHERE target_id=?", set.ID); got != "running" {
		t.Fatalf("无权限用户取消了任务：%s", got)
	}
}
