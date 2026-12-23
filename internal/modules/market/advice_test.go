package market

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"xstudio/internal/core"
)

func TestDiagnoseAtomicRefreshAndEvidence(t *testing.T) {
	f := boot(t)
	shop := f.shop()
	day := chinaToday()
	f.exec("INSERT INTO market_keywords(shop_id,word,date,search_volume,updated_at) VALUES(?,?,?,?,?)", shop, "耳钉", day, 100, core.Now())
	bad := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bad {
			fmt.Fprint(w, `{"json":{"items":[{"rule":"bad","level":"warn","evidence":["invented"]}]}}`)
			return
		}
		fmt.Fprint(w, `{"json":{"items":[{"rule":"keyword","level":"info","evidence":["2:1"],"guesses":["可以继续观察"],"missing":[]}]}}`)
	}))
	defer server.Close()
	f.c.Cfg.LocalCodexURL = server.URL
	f.c.Cfg.LocalCodexToken = "test"
	j := core.Job{ID: 0, TargetID: shop, UserID: 1}
	if err := f.m.diagnose(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	id := f.n("SELECT id FROM market_advice WHERE shop_id=? AND status='open'", shop)
	f.exec("UPDATE market_advice SET status='done' WHERE id=?", id)
	if err := f.m.diagnose(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if n := f.n("SELECT count(*) FROM market_advice WHERE id=? AND status='done'", id); n != 1 {
		t.Fatal("recompute lost done state")
	}
	bad = true
	if err := f.m.diagnose(context.Background(), j); err == nil {
		t.Fatal("invented evidence accepted")
	}
	if n := f.n("SELECT count(*) FROM market_advice WHERE id=? AND status='done'", id); n != 1 {
		t.Fatal("failure erased advice")
	}
	f.login("admin")
	f.call("GET", fmt.Sprintf("/api/market/advice?shop_id=%d", shop), nil, "", 200)
}

func TestDiagnosisRunningIngestCoalescesAndRevocationStopsWrite(t *testing.T) {
	f := boot(t)
	shop := f.shop()
	uid := f.n("SELECT id FROM users WHERE username='admin'")
	id, err := f.m.queueDiagnose(shop, uid)
	if err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE jobs SET status='running' WHERE id=?", id)
	next, err := f.m.queueDiagnose(shop, uid)
	if err != nil || next != id {
		t.Fatalf("running queue: id=%d err=%v", next, err)
	}
	if f.n("SELECT coalesce(json_extract(params,'$.rerun'),0) FROM jobs WHERE id=?", id) != 1 {
		t.Fatal("new data did not request rerun")
	}
	f.exec("UPDATE users SET disabled=1 WHERE id=?", uid)
	if err = f.m.diagnose(context.Background(), core.Job{ID: id, TargetID: shop, UserID: uid}); err == nil {
		t.Fatal("disabled user executed diagnosis")
	}
	if f.n("SELECT count(*) FROM market_advice WHERE shop_id=?", shop) != 0 {
		t.Fatal("disabled user wrote advice")
	}
}

func TestAdviceRejectsOtherShop(t *testing.T) {
	f := boot(t)
	shop := f.shop()
	other := f.exec("INSERT INTO shops(name,platform,language,created_at) VALUES('other','taobao','zh-CN',?)", core.Now())
	op := f.user("marketop", "operator")
	f.link(op, shop)
	f.login("marketop")
	f.call("GET", fmt.Sprintf("/api/market/advice?shop_id=%d", other), nil, "", 403)
	f.call("POST", "/api/market/advice/recompute", []byte(fmt.Sprintf(`{"shop_id":%d}`, other)), "", 403)
}
