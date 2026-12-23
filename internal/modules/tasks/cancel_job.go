package tasks

import (
	"database/sql"
	"net/http"
	"xstudio/internal/core"
)

// 当前用户可以从全局出图进度终止自己的任务；他人任务按不存在处理。
func (a *Module) cancelJob(w http.ResponseWriter, r *http.Request) {
	id := core.ID(r, "id")
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		writeErr(w, err, "终止后台任务失败：", "终止后台任务失败")
		return
	}
	defer tx.Rollback()
	var owner int64
	var kind, targetType, status string
	var targetID int64
	err = tx.QueryRowContext(r.Context(), "SELECT user_id,kind,target_type,target_id,status FROM jobs WHERE id=?", id).Scan(&owner, &kind, &targetType, &targetID, &status)
	if err == sql.ErrNoRows || (err == nil && owner != core.CurrentUser(r).ID) {
		core.Fail(w, 404, "后台任务不存在")
		return
	}
	if err != nil {
		writeErr(w, err, "读取后台任务失败：", "读取后台任务失败")
		return
	}
	if status == "canceled" {
		core.WriteJSON(w, 200, core.Object{"ok": true, "job_id": id, "status": status})
		return
	}
	if status != "queued" && status != "running" {
		core.Fail(w, 409, "任务已经结束，无需终止")
		return
	}
	result, err := tx.ExecContext(r.Context(), "UPDATE jobs SET status='canceled',message='已终止',finished_at=? WHERE id=? AND status IN ('queued','running')", core.Now(), id)
	if err != nil {
		writeErr(w, err, "终止后台任务失败：", "终止后台任务失败")
		return
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		core.Fail(w, 409, "任务状态已变化，请刷新后重试")
		return
	}
	// 商品套图终止后回到复核，保留已经生成的图片，不再继续排后续图片。
	if targetType == "creative_set" {
		_, err = tx.ExecContext(r.Context(), "UPDATE creative_sets SET status='reviewing',updated_at=? WHERE id=? AND status='generating'", core.Now(), targetID)
	} else if targetType == "creative_item" {
		_, err = tx.ExecContext(r.Context(), "UPDATE creative_sets SET status='reviewing',updated_at=? WHERE id=(SELECT set_id FROM creative_items WHERE id=?) AND status='generating'", core.Now(), targetID)
	}
	if err != nil {
		writeErr(w, err, "恢复套图审核状态失败：", "终止后台任务失败")
		return
	}
	if err = core.AuditTx(tx, r, "job.cancel", "job", id, core.Object{"kind": kind, "target_type": targetType, "target_id": targetID}); err != nil {
		writeErr(w, err, "记录终止任务日志失败：", "终止后台任务失败")
		return
	}
	if err = tx.Commit(); err != nil {
		writeErr(w, err, "提交终止任务失败：", "终止后台任务失败")
		return
	}
	a.SignalJobCancel(id)
	core.WriteJSON(w, 200, core.Object{"ok": true, "job_id": id, "status": "canceled"})
}
