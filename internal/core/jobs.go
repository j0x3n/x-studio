package core

import (
	"context"
	"fmt"
	"time"
)

type aiActorKey struct{}
type AIActor struct {
	UserID, JobID int64
	Feature       string
}

func WithAIActor(ctx context.Context, actor AIActor) context.Context {
	return context.WithValue(ctx, aiActorKey{}, actor)
}
func Actor(ctx context.Context) AIActor { v, _ := ctx.Value(aiActorKey{}).(AIActor); return v }
func (a *Core) Wake() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}
func (a *Core) claim() *Job {
	a.Mu.Lock()
	defer a.Mu.Unlock()
	j, e := ScanJob(a.DB.QueryRow("SELECT " + JobColumns + " FROM jobs WHERE status='queued' ORDER BY id LIMIT 1"))
	if e != nil {
		return nil
	}
	res, e := a.DB.Exec("UPDATE jobs SET status='running',message='开始处理' WHERE id=? AND status='queued'", j.ID)
	if e != nil {
		return nil
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return nil
	}
	j.Status = "running"
	return &j
}
func (a *Core) worker() {
	defer a.wg.Done()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if a.ctx.Err() != nil {
			return
		}
		if a.BaseURL() != "" {
			if j := a.claim(); j != nil {
				a.execute(*j)
				continue
			}
		}
		select {
		case <-a.ctx.Done():
			return
		case <-a.wake:
		case <-ticker.C:
		}
	}
}

// SignalJobCancel 中断正在执行的单条后台任务；数据库状态由已鉴权的接口在同一事务内更新。
func (a *Core) SignalJobCancel(id int64) {
	a.Mu.Lock()
	cancel := a.jobCancels[id]
	a.Mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *Core) execute(j Job) {
	ctx, cancel := context.WithCancel(a.ctx)
	a.Mu.Lock()
	if a.jobCancels == nil {
		a.jobCancels = map[int64]context.CancelFunc{}
	}
	a.jobCancels[j.ID] = cancel
	a.Mu.Unlock()
	defer func() {
		cancel()
		a.Mu.Lock()
		delete(a.jobCancels, j.ID)
		a.Mu.Unlock()
	}()
	// 排队任务可能在 claim 与 execute 之间被用户取消。
	var status string
	if err := a.DB.QueryRow("SELECT status FROM jobs WHERE id=?", j.ID).Scan(&status); err != nil || status != "running" {
		return
	}
	var err error
	defer func() {
		if recover() != nil {
			err = fmt.Errorf("任务处理异常")
		}
		// 取消接口已经写好终态，不能再覆盖成失败或完成，也不能另排后续任务。
		if e := a.DB.QueryRow("SELECT status FROM jobs WHERE id=?", j.ID).Scan(&status); e == nil && status == "canceled" {
			return
		}
		if a.ctx.Err() != nil {
			err = fmt.Errorf("服务重启中断")
		}
		if err != nil {
			msg := a.SafeAIError(err.Error())
			_, _ = a.DB.Exec("UPDATE jobs SET status='failed',message=?,finished_at=? WHERE id=? AND status='running'", msg, Now(), j.ID)
			if j.TargetType == "listing" {
				_, _ = a.DB.Exec("UPDATE listings SET pipeline_status='failed',pipeline_error=?,updated_at=? WHERE id=?", msg, Now(), j.TargetID)
			}
		} else {
			_, _ = a.DB.Exec("UPDATE jobs SET status='done',progress=100,finished_at=? WHERE id=? AND status='running'", Now(), j.ID)
		}
	}()
	h, ok := a.jobHandlers[j.Kind]
	if !ok {
		err = fmt.Errorf("任务类型未注册：%s", j.Kind)
		return
	}
	err = h(WithAIActor(ctx, AIActor{UserID: j.UserID, JobID: j.ID}), j)
}
