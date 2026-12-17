package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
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
