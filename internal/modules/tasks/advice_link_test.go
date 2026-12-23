package tasks

import (
	"testing"
	"xstudio/internal/core"
)

func TestAdviceTaskLinkRequiresVisibleMatchingLiveTarget(t *testing.T) {
	f := boot(t, "", true)
	f.login(t, "admin")
	uid := f.user(t, "advice_operator", "运营", "operator", 1)
	other := f.user(t, "other_operator", "另一运营", "operator", 1)
	_, lid := f.product(t, "建议商品", uid, 1)
	u, err := core.ScanUser(f.c.DB.QueryRow(core.UserQuery+" WHERE u.id=?", uid))
	if err != nil {
		t.Fatal(err)
	}
	id := createTestTask(t, f, object{"title": "优化首图", "assignee_id": uid, "target_type": "listing", "target_id": lid})
	for _, tc := range []struct {
		user          core.User
		task, listing int64
		want          bool
	}{
		{u, id, lid, true}, {u, id, lid + 1, false}, {u, id, 0, false},
	} {
		tx, e := f.c.DB.Begin()
		if e != nil {
			t.Fatal(e)
		}
		got, e := CanLinkAdviceTask(tx, tc.user, tc.task, tc.listing)
		tx.Rollback()
		if e != nil || got != tc.want {
			t.Fatalf("link=%v want=%v err=%v", got, tc.want, e)
		}
	}
	f.exec(t, "UPDATE tasks SET target_deleted=1 WHERE id=?", id)
	if ok, e := CanLinkAdviceTask(f.c.DB, u, id, lid); e != nil || ok {
		t.Fatalf("deleted link=%v err=%v", ok, e)
	}
	general := createTestTask(t, f, object{"title": "店铺诊断", "assignee_id": uid})
	f.exec(t, "UPDATE tasks SET created_by=? WHERE id=?", uid, general)
	if ok, e := CanLinkAdviceTask(f.c.DB, u, general, 0); e != nil || !ok {
		t.Fatalf("own general link=%v err=%v", ok, e)
	}
	f.exec(t, "UPDATE tasks SET created_by=? WHERE id=?", other, general)
	if ok, e := CanLinkAdviceTask(f.c.DB, u, general, 0); e != nil || ok {
		t.Fatalf("other general link=%v err=%v", ok, e)
	}
	u.Role.Perms = nil
	if ok, e := CanLinkAdviceTask(f.c.DB, u, general, 0); e != nil || ok {
		t.Fatalf("permission link=%v err=%v", ok, e)
	}
}
