package tasks

import (
	"fmt"
	"testing"
)

func TestCancelOwnActiveJob(t *testing.T) {
	f := boot(t, "", true)
	f.login(t, "admin")
	owner := f.user(t, "job-owner", "任务用户", "admin")
	jobID := f.job(t, "props.generate", "prop", 1, owner, "running", "处理中", f.m.ts(), "")
	f.req(t, "POST", fmt.Sprintf("/api/jobs/%d/cancel", jobID), nil, 404)
	f.login(t, "job-owner")
	f.req(t, "POST", fmt.Sprintf("/api/jobs/%d/cancel", jobID), nil, 200)
	if got := f.scalar(t, "SELECT status FROM jobs WHERE id=?", jobID); got != "canceled" {
		t.Fatalf("任务未取消：%s", got)
	}
	if got := f.scalar(t, "SELECT message FROM jobs WHERE id=?", jobID); got != "已终止" {
		t.Fatalf("取消提示不正确：%s", got)
	}
	if f.count(t, "SELECT count(*) FROM audit_log WHERE action='job.cancel' AND target_id=?", jobID) != 1 {
		t.Fatal("缺少终止任务审计")
	}
	f.req(t, "POST", fmt.Sprintf("/api/jobs/%d/cancel", jobID), nil, 200)
	listed := f.req(t, "GET", "/api/jobs/active", nil, 200)
	items := listed["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["status"] != "canceled" {
		t.Fatalf("全局进度没有保留刚取消的任务：%+v", listed)
	}
}
