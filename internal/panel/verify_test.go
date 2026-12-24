package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

func TestAccountDeadSignal(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   bool
	}{
		{401, `{"message":"授权信息不正确"}`, true},
		{422, `{"status":20014,"error":{"code":"APIKEY_DISABLED","message":"API Key已被禁用"}}`, true},
		{422, `{"message":"当前组织已被停用，请联系管理员"}`, true},
		{400, `{"status":10011,"message":"The resource you are trying to access was not found"}`, false},
		{429, `{"message":"too many requests"}`, false},
		{502, `bad gateway`, false},
		{200, `{"choices":[{"message":{"content":"pong"}}]}`, false},
	}
	for _, c := range cases {
		if got := accountDeadSignal(c.status, c.body); got != c.want {
			t.Errorf("accountDeadSignal(%d, %q) = %v, want %v", c.status, c.body, got, c.want)
		}
	}
}

func TestVerifyAccountAndBatchDisable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch key {
		case "live-key":
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
		case "org-dead-key":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"当前组织已被停用，请联系管理员"}`))
		case "rate-key":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"too many requests"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"授权信息不正确"}`))
		}
	}))
	defer srv.Close()

	accts := pool.New("")
	up := sophnet.New()
	up.SetHosts(srv.URL, srv.URL+"/api/open-apis", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: t.TempDir(), APIKey: "", Version: "test"})

	keys := map[string]string{"1": "live-key", "2": "org-dead-key", "3": "rate-key", "4": "evil-key"}
	for uid, key := range keys {
		raw := `{"token":"tok-` + uid + `","uid":"` + uid + `","api_key":"` + key + `","org_id":"1","project_id":"2"}`
		if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
			t.Fatalf("import %s: %d %s", uid, rec.Code, rec.Body.String())
		}
	}

	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/verify-all", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("verify-all: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK     bool   `json:"ok"`
		TaskID string `json:"task_id"`
		Total  int    `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.TaskID == "" || out.Total != 4 {
		t.Fatalf("out = %+v", out)
	}
	var snap BatchProgress
	for i := 0; i < 400; i++ {
		tk := p.batch.get(out.TaskID)
		if tk != nil {
			if snap = tk.Snapshot(); snap.Finished {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !snap.Finished {
		t.Fatal("verify task did not finish")
	}
	if snap.OK != 1 || snap.Failed != 3 {
		t.Fatalf("snap = %+v", snap)
	}

	// 1 存活不禁用；2 组织停用、4 401 自动禁用并写原因；3 限流只失败不禁用。
	st1, _ := accts.Status("1")
	st2, _ := accts.Status("2")
	st3, _ := accts.Status("3")
	st4, _ := accts.Status("4")
	if st1.Disabled {
		t.Errorf("live account disabled: %+v", st1)
	}
	if !st2.Disabled || !strings.Contains(st2.Reason, "当前组织已被停用") {
		t.Errorf("org-dead account: %+v", st2)
	}
	if st3.Disabled {
		t.Errorf("rate-limited account should not be disabled: %+v", st3)
	}
	if !st4.Disabled || !strings.Contains(st4.Reason, "401") {
		t.Errorf("401 account: %+v", st4)
	}

	// 单账号验活：?disable=0 关闭自动禁用。
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/2/verify?disable=0", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("single verify: %d %s", rec.Code, rec.Body.String())
	}
	var one struct {
		OK       bool `json:"ok"`
		Dead     bool `json:"dead"`
		Disabled bool `json:"disabled"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if one.OK || !one.Dead || one.Disabled {
		t.Fatalf("single verify = %+v", one)
	}
}
