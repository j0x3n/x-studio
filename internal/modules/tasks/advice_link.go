package tasks

import "xstudio/internal/core"

// CanLinkAdviceTask uses the same visibility rules as the task list and accepts
// the caller's transaction, so advice updates never open a second DB connection.
func CanLinkAdviceTask(q dbx, u core.User, taskID, listingID int64) (bool, error) {
	if taskID <= 0 || u.Disabled || u.Role.Scope == "shares" || !u.Has(core.TaskView) {
		return false, nil
	}
	a := &Module{}
	vis, args := a.visibleWhereQ(q, u)
	query := "SELECT count(*) FROM tasks t WHERE t.id=? AND (" + vis + ")"
	params := append([]any{taskID}, args...)
	if listingID > 0 {
		query += " AND t.target_type='listing' AND t.target_id=? AND (" + liveTarget + ")"
		params = append(params, listingID)
	} else {
		query += " AND t.target_type IS NULL AND t.created_by=?"
		params = append(params, u.ID)
	}
	var n int
	err := q.QueryRow(query, params...).Scan(&n)
	return n == 1, err
}
