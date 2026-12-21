package scheduler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

func TestBalanceRoundCallbacks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":0,"result":{"currentBalance":12.5,"balanceThreshold":10}}`))
	}))
	defer srv.Close()

	p := pool.New(t.TempDir() + "/state.json")
	p.Add(&auth.Auth{Data: auth.Data{
		UID: "1", Token: "tok", OrgID: "1", ProjectID: "1", Expires: "2099-01-01T00:00:00+08:00",
	}})
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)

	var perAccount, done int
	s := New(Config{Pool: p, Upstream: up})
	s.SetOnBalance(func(uid string, b *sophnet.Balance) { perAccount++ })
	s.SetOnBalanceDone(func() { done++ })

	run := s.RunBalanceRefreshPaced(Pace{Concurrency: 1})
	if run.OK != 1 {
		t.Fatalf("run = %+v", run)
	}
	if perAccount != 1 || done != 1 {
		t.Fatalf("perAccount=%d done=%d", perAccount, done)
	}
}

// Status 的 balance_next 应该是真实的下一轮排程时刻，而不是「现在 + 周期」。
func TestStatusBalanceNextTracksSchedule(t *testing.T) {
	s := New(Config{})
	if got := s.Status().BalanceNext; got != "" {
		t.Fatalf("未启动 Run 不应有 next: %q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.ApplySchedule(time.Hour, Pace{})
	go s.Run(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status(); st.BalanceNext != "" {
			next, err := time.Parse(time.RFC3339, st.BalanceNext)
			if err != nil {
				t.Fatalf("parse %q: %v", st.BalanceNext, err)
			}
			// 计时器启动后一小时触发；允许调度误差，但不应晚于 now+interval。
			if d := time.Until(next); d < 59*time.Minute || d > time.Hour+5*time.Second {
				t.Fatalf("next = %v, distance = %v", next, d)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("等不到 BalanceNext")
}
