package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/reqlog"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
	"github.com/jornlin/sophnet2api-panel/internal/usage"
)

func newTestPanel(t *testing.T) *Panel {
	t.Helper()
	p := pool.New("")
	up := sophnet.New()
	return New(Config{
		Pool: p, Upstream: up, AuthDir: t.TempDir(), APIKey: "", Version: "test",
		Models: func() []map[string]any { return []map[string]any{{"id": "cn:DeepSeek-Flash"}} },
	})
}

func doPanel(t *testing.T, p *Panel, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Content-Type", "application/json")
	p.ServeHTTP(rec, req)
	return rec
}

func TestPanelImportAndRemove(t *testing.T) {
	p := newTestPanel(t)
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMX0.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("import status=%d body=%s", rec.Code, rec.Body.String())
	}
	if p.cfg.Pool.AuthByUID("100001") == nil {
		t.Fatal("account not added to pool")
	}
	rec = doPanel(t, p, http.MethodGet, "/panel/api/overview", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"uid":"100001"`) {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/disable", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("disable: %d", rec.Code)
	}
	if st, _ := p.cfg.Pool.Status("100001"); !st.Disabled {
		t.Fatal("not disabled")
	}
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/enable", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("enable: %d", rec.Code)
	}
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/remove", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("remove: %d", rec.Code)
	}
	if p.cfg.Pool.AuthByUID("100001") != nil {
		t.Fatal("account not removed")
	}
}

func TestPanelRequiresAuthWhenKeySet(t *testing.T) {
	p := pool.New("")
	up := sophnet.New()
	pn := New(Config{Pool: p, Upstream: up, AuthDir: t.TempDir(), APIKey: "secret"})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panel/api/overview", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/panel/api/overview", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer secret")
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with key, got %d", rec.Code)
	}
}

func TestPanelModelsEndpoint(t *testing.T) {
	p := newTestPanel(t)
	rec := doPanel(t, p, http.MethodGet, "/panel/api/models", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("models: %d", rec.Code)
	}
	var out struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Models) == 0 {
		t.Fatalf("models payload: %v", rec.Body.String())
	}
}

func TestPanelRequestLogsEndpoint(t *testing.T) {
	p := newTestPanel(t)
	rec := doPanel(t, p, http.MethodGet, "/panel/api/request_logs?limit=5", "")
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501 without RequestLog, got %d", rec.Code)
	}
}

func TestFinishLoginMergesExistingAPIKey(t *testing.T) {
	dir := t.TempDir()
	// 已有账号文件带 api_key 与上下文
	existing := `{"uid":"100001","token":"old","refreshToken":"old-rt","org_id":"200001","project_id":"300001","api_key":"scak-keep"}`
	if err := os.WriteFile(filepath.Join(dir, "100001.json"), []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	p := pool.New("")
	up := sophnet.New()
	pn := New(Config{Pool: p, Upstream: up, AuthDir: dir, APIKey: ""})
	pn.finishLogin(httptest.NewRecorder(), &sophnet.LoginResult{
		Token: "new-token", RefreshToken: "new-rt", Expires: "2030-01-01T00:00:00Z",
		UserInfo: map[string]any{"id": float64(100001), "name": "测试用户", "phoneNumber": "13800000000"},
	})
	a := pn.cfg.Pool.AuthByUID("100001")
	if a == nil {
		t.Fatal("account not in pool")
	}
	if a.APIKeyValue() != "scak-keep" {
		t.Errorf("api_key lost after re-login: %q", a.APIKeyValue())
	}
	if a.OrgID != "200001" || a.ProjectID != "300001" {
		t.Errorf("org context lost: %q %q", a.OrgID, a.ProjectID)
	}
	if a.TokenValue() != "new-token" {
		t.Errorf("token not updated: %q", a.TokenValue())
	}
}

func TestRingScrubScak(t *testing.T) {
	r := NewRing(10)
	_, _ = r.Write([]byte("key=scak-abcdef1234567890 api_key=\"scak-zzzz1234567890\"\n"))
	snap := r.Snapshot()
	for _, e := range snap {
		if strings.Contains(e.Text, "scak-abcdef1234567890") || strings.Contains(e.Text, "scak-zzzz1234567890") {
			t.Errorf("scak not scrubbed: %s", e.Text)
		}
	}
}

// 前端「余额」按钮是 POST /panel/api/accounts/{uid}/balance —— 路由必须同时注册 GET 与 POST。
func TestAccountBalanceRouteAcceptsPOST(t *testing.T) {
	p := newTestPanel(t)
	raw := `{"token":"tok","refreshToken":"rt","uid":"100001"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d", rec.Code)
	}
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/balance", "")
	// 账号无 org 上下文且上游不可达 → 502（但绝不能是 404/405 路由缺失）。
	if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
		t.Fatalf("balance route missing: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMaskKey(t *testing.T) {
	cases := map[string]string{"": "", "short": "****", "scak-1234567890abcd": "scak****abcd", "0123456789": "****"}
	for in, want := range cases {
		if got := maskKey(in); got != want {
			t.Errorf("maskKey(%q)=%q want %q", in, got, want)
		}
	}
}

func TestAccountKeySetAndClear(t *testing.T) {
	dir := t.TempDir()
	p := pool.New("")
	up := sophnet.New()
	pn := New(Config{Pool: p, Upstream: up, AuthDir: dir, APIKey: ""})
	raw := `{"token":"tok","refreshToken":"rt","uid":"100001"}`
	if rec := doPanel(t, pn, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d", rec.Code)
	}
	// 空 Key 拒收
	rec := doPanel(t, pn, http.MethodPut, "/panel/api/accounts/100001/key", `{"api_key":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty key should 400, got %d", rec.Code)
	}
	// 只填打码串（含 ****）拒收
	rec = doPanel(t, pn, http.MethodPut, "/panel/api/accounts/100001/key", `{"api_key":"scak****zRfA"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("masked key should 400, got %d %s", rec.Code, rec.Body.String())
	}
	// 清除：无 Key 也能成功返回 ok
	if rec := doPanel(t, pn, http.MethodDelete, "/panel/api/accounts/100001/key", ""); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d", rec.Code)
	}
	// 概览带 key_state / token_state，且不回显完整 key
	rec = doPanel(t, pn, http.MethodGet, "/panel/api/overview", "")
	if !strings.Contains(rec.Body.String(), `"key_state":"missing"`) || !strings.Contains(rec.Body.String(), `"token_state":"unknown"`) {
		t.Fatalf("overview missing key_state: %s", rec.Body.String())
	}
}

func TestOverviewMasksAPIKey(t *testing.T) {
	dir := t.TempDir()
	p := pool.New("")
	pn := New(Config{Pool: p, Upstream: sophnet.New(), AuthDir: dir, APIKey: ""})
	raw := `{"token":"tok","refreshToken":"rt","uid":"100001","api_key":"scak-secretvalue1234","expires":"2030-01-01T00:00:00Z"}`
	if rec := doPanel(t, pn, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d", rec.Code)
	}
	rec := doPanel(t, pn, http.MethodGet, "/panel/api/overview", "")
	body := rec.Body.String()
	if strings.Contains(body, "scak-secretvalue1234") {
		t.Fatalf("overview leaks full api key: %s", body)
	}
	if !strings.Contains(body, `"api_key_hint":"scak****1234"`) || !strings.Contains(body, `"key_state":"ready"`) {
		t.Fatalf("overview missing hint/state: %s", body)
	}
	if !strings.Contains(body, `"keys_ready":1`) {
		t.Fatalf("stats missing keys_ready: %s", body)
	}
}

func TestRequestLogsSortAndPage(t *testing.T) {
	p := newTestPanel(t)
	rec := doPanel(t, p, http.MethodGet, "/panel/api/request_logs?limit=5&page=2&sort=duration&order=desc", "")
	// 无 RequestLog 配置时仍是 501（路由存在，不 404/405）
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501, got %d", rec.Code)
	}
}

func TestRequestLogsFilterSortPage(t *testing.T) {
	rl := reqlog.New(reqlog.Config{Enabled: false})
	defer rl.Close()
	p := pool.New("")
	pn := New(Config{Pool: p, Upstream: sophnet.New(), RequestLog: rl, AuthDir: t.TempDir()})
	base := time.Now().Add(-time.Minute)
	rl.Record(reqlog.Event{Time: base, RequestID: "a", Path: "/v1/chat/completions", Account: "u1", Model: "m1", Status: 200, OK: true, Outcome: "success", DurationMs: 100, Attempts: 1})
	rl.Record(reqlog.Event{Time: base.Add(time.Second), RequestID: "b", Path: "/v1/messages", Account: "u2", Model: "m2", Status: 429, OK: false, Outcome: "rate_limited", DurationMs: 300, Attempts: 3})
	rl.Record(reqlog.Event{Time: base.Add(2 * time.Second), RequestID: "c", Path: "/v1/chat/completions", Account: "u1", Model: "m2", Status: 500, OK: false, Outcome: "upstream_error", DurationMs: 200})
	get := func(q string) map[string]any {
		rec := doPanel(t, pn, http.MethodGet, "/panel/api/request_logs?"+q, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("request_logs %s: %d %s", q, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	out := get("limit=2&page=1&sort=duration&order=desc")
	if out["total"].(float64) != 3 || len(out["entries"].([]any)) != 2 {
		t.Fatalf("page1: total=%v len=%v", out["total"], len(out["entries"].([]any)))
	}
	first := out["entries"].([]any)[0].(map[string]any)
	if first["request_id"] != "b" {
		t.Fatalf("expected duration-desc first=b, got %v", first["request_id"])
	}
	out = get("limit=2&page=2&sort=duration&order=desc")
	if ents := out["entries"].([]any); len(ents) != 1 || ents[0].(map[string]any)["request_id"] != "a" {
		t.Fatalf("page2 wrong: %v", out["entries"])
	}
	out = get("q=upstream_error")
	if out["total"].(float64) != 1 {
		t.Fatalf("raw keyword filter failed: %v", out["total"])
	}
	out = get("outcome=rate_limited")
	if out["total"].(float64) != 1 {
		t.Fatalf("outcome filter failed: %v", out["total"])
	}
	out = get("retried=yes")
	if out["total"].(float64) != 1 || out["entries"].([]any)[0].(map[string]any)["request_id"] != "b" {
		t.Fatalf("retried=yes filter failed: %v", out)
	}
	out = get("retried=no")
	if out["total"].(float64) != 2 {
		t.Fatalf("retried=no filter failed: %v", out["total"])
	}
	out = get("sort=attempts&order=desc")
	if out["entries"].([]any)[0].(map[string]any)["request_id"] != "b" {
		t.Fatalf("attempts sort failed: %v", out["entries"])
	}
}

func TestAccountKeyGetReturnsFullKey(t *testing.T) {
	dir := t.TempDir()
	p := pool.New("")
	pn := New(Config{Pool: p, Upstream: sophnet.New(), AuthDir: dir, APIKey: "secret"})
	raw := `{"token":"tok","refreshToken":"rt","uid":"100001","api_key":"scak-fullsecret5678"}`
	req := httptest.NewRequest(http.MethodPost, "/panel/api/accounts/import", strings.NewReader(raw))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer secret")
	rec := httptest.NewRecorder()
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	// 未鉴权不能拿完整 Key
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/panel/api/accounts/100001/key", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", rec.Code)
	}
	// 鉴权后可拿完整 Key
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/panel/api/accounts/100001/key", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer secret")
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"api_key":"scak-fullsecret5678"`) {
		t.Fatalf("GET key: %d %s", rec.Code, rec.Body.String())
	}
	// 未绑定 Key 的账号返回空串
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/panel/api/accounts/999/key", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer secret")
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing account should 404, got %d", rec.Code)
	}
}

func TestBalanceAlertFlagInOverview(t *testing.T) {
	dir := t.TempDir()
	p := pool.New("")
	pn := New(Config{Pool: p, Upstream: sophnet.New(), AuthDir: dir, APIKey: ""})
	raw := `{"token":"tok","refreshToken":"rt","uid":"100001","api_key":"scak-key12345678"}`
	if rec := doPanel(t, pn, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d", rec.Code)
	}
	// 可用余额 = API 可用余额（scope=ALL 的信控计入；SOPHTEAM 信控不计入）。低于阈值 10 → 预警。
	pn.NoteBalance("100001", &sophnet.Balance{CurrentBalance: 5, CreditLimit: 100, CreditLimitScope: "ALL", BalanceThreshold: 10})
	rec := doPanel(t, pn, http.MethodGet, "/panel/api/overview", "")
	if !strings.Contains(rec.Body.String(), `"balance_alert":true`) {
		t.Fatalf("expected balance_alert true: %s", rec.Body.String())
	}
	// 信控额度（scope=ALL）算入可用额度：余额 24.46（信控 100 − 欠费 75.54）≥ 阈值 10 → 不预警
	pn.NoteBalance("100001", &sophnet.Balance{CurrentBalance: 24.46, CreditLimit: 100, CreditLimitScope: "ALL", CurrentDebt: 75.54, BalanceThreshold: 10})
	rec = doPanel(t, pn, http.MethodGet, "/panel/api/overview", "")
	if strings.Contains(rec.Body.String(), `"balance_alert":true`) {
		t.Fatalf("expected no balance_alert with credit: %s", rec.Body.String())
	}
	// 正好等于阈值不算「低于」→ 不预警
	pn.NoteBalance("100001", &sophnet.Balance{CurrentBalance: 10, CreditLimit: 100, CreditLimitScope: "ALL", BalanceThreshold: 10})
	rec = doPanel(t, pn, http.MethodGet, "/panel/api/overview", "")
	if strings.Contains(rec.Body.String(), `"balance_alert":true`) {
		t.Fatalf("expected no balance_alert at threshold: %s", rec.Body.String())
	}
	// SOPHTEAM 信控（新用户额度）仅限 SophTeam Agent，API 不可用：
	// currentBalance 99.97（信控 100 − 欠费 0.03），API 可用 -0.03 < 阈值 10 → 预警
	pn.NoteBalance("100001", &sophnet.Balance{CurrentBalance: 99.97, CreditLimit: 100, CreditLimitScope: "SOPHTEAM", CurrentDebt: 0.03, BalanceThreshold: 10})
	rec = doPanel(t, pn, http.MethodGet, "/panel/api/overview", "")
	if !strings.Contains(rec.Body.String(), `"balance_alert":true`) {
		t.Fatalf("expected balance_alert for SOPHTEAM-only credit: %s", rec.Body.String())
	}
}

func TestNewEndpointsRegistered(t *testing.T) {
	dir := t.TempDir()
	p := pool.New("")
	pn := New(Config{Pool: p, Upstream: sophnet.New(), AuthDir: dir, APIKey: ""})
	raw := `{"token":"tok","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`
	if rec := doPanel(t, pn, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d", rec.Code)
	}
	// 路由存在（上游不可达会 502，但绝不能 404/405）
	for _, path := range []string{
		"/panel/api/accounts/100001/me",
		"/panel/api/accounts/100001/balance/details?page=1&size=5",
		"/panel/api/accounts/100001/billing_month",
	} {
		rec := doPanel(t, pn, http.MethodGet, path, "")
		if rec.Code == http.StatusNotFound || rec.Code == http.StatusMethodNotAllowed {
			t.Fatalf("route missing: %s → %d", path, rec.Code)
		}
	}
}

// 会话状态窗口：<5 分钟才判「即将到期」（自动续期在到期前 10 分钟触发）。
func TestTokenStateWindow(t *testing.T) {
	now := time.Now()
	cases := []struct {
		in   time.Time
		want string
	}{
		{now.Add(-1 * time.Minute), "expired"},
		{now.Add(3 * time.Minute), "expiring"},
		{now.Add(7 * time.Minute), "ok"},
		{now.Add(2 * time.Hour), "ok"},
	}
	for _, c := range cases {
		if got := tokenStateOf(c.in.UTC().Format(time.RFC3339)); got != c.want {
			t.Errorf("tokenStateOf(%s) = %s, want %s", c.in.Format(time.RFC3339), got, c.want)
		}
	}
	if got := tokenStateOf(""); got != "unknown" {
		t.Errorf("empty = %s", got)
	}
}

// doBatch 触发一个异步批量任务并轮询到完成，返回最终进度快照（测试用）。
func doBatch(t *testing.T, p *Panel, path, body string) BatchProgress {
	t.Helper()
	rec := doPanel(t, p, http.MethodPost, path, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch %s: %d %s", path, rec.Code, rec.Body.String())
	}
	var start struct {
		TaskID string `json:"task_id"`
		Busy   bool   `json:"busy"`
		Total  int    `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatalf("batch start json: %v body=%s", err, rec.Body.String())
	}
	if start.Busy {
		t.Fatalf("batch %s busy: %s", path, rec.Body.String())
	}
	if start.TaskID == "" {
		t.Fatalf("batch %s no task_id: %s", path, rec.Body.String())
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		r := doPanel(t, p, http.MethodGet, "/panel/api/batch/progress?id="+start.TaskID, "")
		var pv BatchProgress
		if err := json.Unmarshal(r.Body.Bytes(), &pv); err != nil {
			t.Fatalf("progress json: %v", err)
		}
		if pv.Finished {
			return pv
		}
		if time.Now().After(deadline) {
			t.Fatalf("batch %s timeout: %+v", path, pv)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// 概览里「最近成功」的台账兜底字段 usage_last_ok 随 usage 台账一起返回。
func TestOverviewUsageLastOK(t *testing.T) {
	p := newTestPanel(t)
	rec := usage.New("")
	later := time.Now().Add(-time.Minute).Truncate(time.Second)
	rec.Add(later, "1", "m", usage.Delta{TotalTokens: 100, HasTotal: true, LatencyMs: 1000, HasLatency: true}, true)
	p.cfg.Usage = rec

	raw := `{"token":"` + testJWT + `","refreshToken":"rt","uid":"1","org_id":"1","project_id":"2"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %s", rec.Body.String())
	}
	out := doPanel(t, p, http.MethodGet, "/panel/api/overview", "")
	if out.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", out.Code, out.Body.String())
	}
	var d struct {
		Accounts []map[string]any `json:"accounts"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if len(d.Accounts) != 1 {
		t.Fatalf("accounts: %v", d.Accounts)
	}
	got, _ := d.Accounts[0]["usage_last_ok"].(string)
	if got == "" {
		t.Fatalf("usage_last_ok missing: %v", d.Accounts[0])
	}
	ts, err := time.Parse(time.RFC3339, got)
	if err != nil || !ts.Equal(later) {
		t.Fatalf("usage_last_ok = %q, want %v (%v)", got, later, err)
	}
}
