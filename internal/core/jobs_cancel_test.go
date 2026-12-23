package core

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestJobCancellationInterruptsHandlerAndKeepsCanceledStatus(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE jobs(id INTEGER PRIMARY KEY,status TEXT,progress INTEGER DEFAULT 0,message TEXT DEFAULT '',finished_at TEXT DEFAULT '')"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO jobs(id,status) VALUES(1,'running')"); err != nil {
		t.Fatal(err)
	}
	a := &Core{DB: db, ctx: context.Background(), jobHandlers: map[string]JobHandler{}, jobCancels: map[int64]context.CancelFunc{}}
	started := make(chan struct{})
	finished := make(chan struct{})
	a.jobHandlers["test"] = func(ctx context.Context, _ Job) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	go func() {
		a.execute(Job{ID: 1, Kind: "test"})
		close(finished)
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("任务没有开始")
	}
	if _, err = db.Exec("UPDATE jobs SET status='canceled',message='已终止',finished_at=? WHERE id=1", Now()); err != nil {
		t.Fatal(err)
	}
	a.SignalJobCancel(1)
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("取消没有中断任务")
	}
	var status, message string
	if err = db.QueryRow("SELECT status,message FROM jobs WHERE id=1").Scan(&status, &message); err != nil {
		t.Fatal(err)
	}
	if status != "canceled" || message != "已终止" {
		t.Fatalf("取消状态被覆盖：%s %s", status, message)
	}
}

func TestCanceledJobDoesNotStartHandler(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE jobs(id INTEGER PRIMARY KEY,status TEXT,progress INTEGER DEFAULT 0,message TEXT DEFAULT '',finished_at TEXT DEFAULT ''); INSERT INTO jobs(id,status) VALUES(1,'canceled')"); err != nil {
		t.Fatal(err)
	}
	called := false
	a := &Core{DB: db, ctx: context.Background(), jobCancels: map[int64]context.CancelFunc{}, jobHandlers: map[string]JobHandler{"test": func(context.Context, Job) error {
		called = true
		return nil
	}}}
	a.execute(Job{ID: 1, Kind: "test"})
	if called {
		t.Fatal("已取消任务仍进入处理器")
	}
}
