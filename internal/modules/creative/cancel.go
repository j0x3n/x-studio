package creative

import (
	"net/http"
	"xstudio/internal/core"
)

const activeSetJobs = `(target_type='creative_set' AND target_id=?) OR (target_type='creative_item' AND target_id IN (SELECT id FROM creative_items WHERE set_id=?))`

// 终止整套的排队和运行任务；已生成图片及其审核状态全部保留。
func (a *Module) setCancel(w http.ResponseWriter, r *http.Request) {
	set, ok := a.setScope(w, r)
	if !ok {
		return
	}
	tx, err := a.DB.BeginTx(r.Context(), nil)
	if err != nil {
		fail(w, err)
		return
	}
	defer tx.Rollback()
	uid := core.CurrentUser(r).ID
	if err = authorizeTx(r.Context(), tx, uid, set.ListingID, core.CreativeRun); err != nil {
		fail(w, err)
		return
	}
	rows, err := tx.QueryContext(r.Context(), "SELECT id FROM jobs WHERE ("+activeSetJobs+") AND status IN ('queued','running')", set.ID, set.ID)
	if err != nil {
		fail(w, err)
		return
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			fail(w, err)
			return
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		fail(w, err)
		return
	}
	rows.Close()
	if len(ids) == 0 {
		core.Fail(w, 409, "这套没有正在排队或生成的任务")
		return
	}
	if _, err = tx.ExecContext(r.Context(), "UPDATE jobs SET status='canceled',message='已终止',finished_at=? WHERE ("+activeSetJobs+") AND status IN ('queued','running')", core.Now(), set.ID, set.ID); err != nil {
		fail(w, err)
		return
	}
	if _, err = tx.ExecContext(r.Context(), "UPDATE creative_sets SET status='reviewing',updated_at=? WHERE id=? AND status='generating'", core.Now(), set.ID); err != nil {
		fail(w, err)
		return
	}
	if err = auditTx(r.Context(), tx, uid, "creative.cancel", "creative_set", set.ID, core.Object{"job_ids": ids}); err != nil {
		fail(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		fail(w, err)
		return
	}
	for _, id := range ids {
		a.SignalJobCancel(id)
	}
	core.WriteJSON(w, 200, core.Object{"ok": true, "canceled": len(ids)})
}
