package panel

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 余额批量刷新必须并发：4 个账号各 200ms，串行 ≥800ms，并发 4 应远小于 600ms。
func TestBalanceRefreshConcurrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":0,"result":{"currentBalance":12.5,"balanceThreshold":10}}`))
	}))
	defer srv.Close()
	accts := pool.New("")
	up := sophnet.New()
	up.SetHosts(srv.URL, srv.URL+"/api/open-apis", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: t.TempDir(), Version: "test"})
	for _, uid := range []string{"1", "2", "3", "4"} {
		raw := `{"token":"tok-` + uid + `","uid":"` + uid + `","org_id":"1","project_id":"2","expires":"2099-01-01T00:00:00+08:00"}`
		if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
			t.Fatalf("import %s: %d %s", uid, rec.Code, rec.Body.String())
		}
	}
	start := time.Now()
	pv := doBatch(t, p, "/panel/api/balance", "{}")
	elapsed := time.Since(start)
	if pv.OK != 4 || pv.Failed != 0 {
		t.Fatalf("progress = %+v", pv)
	}
	if elapsed > 600*time.Millisecond {
		t.Fatalf("balance batch took %v; want concurrent (<600ms)", elapsed)
	}
}
