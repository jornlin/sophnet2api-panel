package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 全账号账单汇总：每账号只返回 cost/estimate/tokens/projects（不带日序列，列表页用不到，
// 避免 200+ 账号把响应撑到 200KB）；顶层 summary 正确累加。
func TestBillingAllOmitsDailySeries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/orgs/1/billing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"status":0,"result":{"currentMonthFee":1.5,"estimateMonthFee":2.5,"dates":["2026-12-01","2026-12-02"],"totalCost":[1,0.5],"totalToken":[10,20],"projects":[{"projectId":"p1","projectName":"proj"}]}}`))
	}))
	defer srv.Close()
	accts := pool.New("")
	up := sophnet.New()
	up.SetHosts(srv.URL, srv.URL, srv.URL)
	for _, uid := range []string{"1", "2"} {
		accts.Add(&auth.Auth{Data: auth.Data{
			UID: uid, Nickname: "号" + uid, Token: "tok-" + uid, OrgID: "1", ProjectID: "1",
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339),
		}})
	}
	p := New(Config{Pool: accts, Upstream: up, AuthDir: t.TempDir(), Version: "test"})
	rec := doPanel(t, p, http.MethodGet, "/panel/api/billing?begin=2026-12-01&end=2026-12-02", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Accounts []map[string]any `json:"accounts"`
		Summary  map[string]any   `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Accounts) != 2 {
		t.Fatalf("accounts = %d", len(out.Accounts))
	}
	for _, a := range out.Accounts {
		if _, has := a["days"]; has {
			t.Fatalf("account row should not include days: %v", a)
		}
		if a["tokens"].(float64) != 30 {
			t.Fatalf("tokens = %v, want 30", a["tokens"])
		}
	}
	if out.Summary["cost"].(float64) != 3 || out.Summary["tokens"].(float64) != 60 || out.Summary["projects"].(float64) != 2 {
		t.Fatalf("summary = %v", out.Summary)
	}
}

// 缓存过期（TTL 已过但 sig 未变）时返回旧数据并后台刷新（stale-while-revalidate），
// 不让 TTL 到期那一下的请求阻塞在 200+ 账号的上游聚合上。
func TestCacheStaleWhileRevalidate(t *testing.T) {
	c := &panelResourceCache{}
	calls := 0
	fetch := func() map[string]any {
		calls++
		time.Sleep(10 * time.Millisecond)
		return map[string]any{"n": calls}
	}
	d, _, cached := c.get("sig", false, time.Minute, fetch)
	if cached || d["n"] != 1 {
		t.Fatalf("first get: cached=%v d=%v", cached, d)
	}
	// 过期后：返回旧数据（n=1）不阻塞，后台再刷一次（n=2）
	d, _, ok, watcher := c.getStale("sig", 0, fetch)
	if !ok || d["n"] != 1 {
		t.Fatalf("stale get: ok=%v d=%v", ok, d)
	}
	if watcher == nil {
		t.Fatal("expected background refresh")
	}
	<-watcher
	// 有效期内再取：命中新数据
	d, _, ok, w2 := c.getStale("sig", time.Minute, fetch)
	if !ok || d["n"] != 2 || w2 != nil || calls != 2 {
		t.Fatalf("after refresh: ok=%v d=%v w=%v calls=%d", ok, d, w2, calls)
	}
	// sig 变化：不返回旧数据
	if _, _, ok, _ := c.getStale("other-sig", time.Minute, fetch); ok {
		t.Fatal("sig change must not return stale data")
	}
}
