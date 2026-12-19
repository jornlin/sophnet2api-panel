package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 模拟账户侧上游：/api/sys/re-auth/verify 通过，/api/projects/{id}/sophcode-apikey 返回 key。
func TestAccountCreateKeyWithReauth(t *testing.T) {
	var verifyCalls, keyCalls, listCalls int
	var deleted []string
	var verifyBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/sys/re-auth/verify":
			verifyCalls++
			_ = json.NewDecoder(r.Body).Decode(&verifyBody)
			w.Write([]byte(`{"status":0,"result":true}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/projects/apikey/"):
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/api/projects/apikey/"))
			w.Write([]byte(`{"status":0,"result":null}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/projects/") && strings.HasSuffix(r.URL.Path, "/apikey"):
			listCalls++
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"11","name":"old","apikey":"scak****old1","status":"ENABLED"}]}}`))
		case strings.HasPrefix(r.URL.Path, "/api/projects/") && strings.HasSuffix(r.URL.Path, "/sophcode-apikey"):
			keyCalls++
			w.Write([]byte(`{"status":0,"result":{"apikey":"scak-test-key-1234567890"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/orgs/"):
			w.Write([]byte(`{"status":0,"result":{"id":"200001","uuid":"u1","name":"org"}}`))
		case strings.HasSuffix(r.URL.Path, "/projects"):
			w.Write([]byte(`{"status":0,"result":[{"id":"300001","uuid":"p1","name":"proj"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	accts := pool.New(dir)
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, APIKey: "", Version: "test"})

	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}

	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/key/with-reauth",
		`{"method":"OTP","channel":"PHONE","code":"123456"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("with-reauth status=%d body=%s", rec.Code, rec.Body.String())
	}
	if verifyCalls != 1 || keyCalls != 1 || listCalls != 1 {
		t.Fatalf("calls: verify=%d key=%d", verifyCalls, keyCalls)
	}
	if len(deleted) != 1 || deleted[0] != "11" {
		t.Errorf("deleted=%v want [11]", deleted)
	}
	if verifyBody["method"] != "OTP" || verifyBody["channel"] != "PHONE" || verifyBody["code"] != "123456" {
		t.Errorf("verify body = %v", verifyBody)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["api_key"] != "scak-test-key-1234567890" {
		t.Errorf("api_key = %v", out["api_key"])
	}
	a := accts.AuthByUID("100001")
	if a == nil || a.APIKeyValue() != "scak-test-key-1234567890" {
		t.Errorf("key not persisted: %+v", a)
	}
}

// 验证失败：verify 返回 401，应回 502 且不建 Key。
func TestAccountCreateKeyWithReauthVerifyFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/sys/re-auth/verify" {
			w.WriteHeader(401)
			w.Write([]byte(`{"status":1,"message":"验证码错误"}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	dir := t.TempDir()
	accts := pool.New(dir)
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, APIKey: "", Version: "test"})
	doPanel(t, p, http.MethodPost, "/panel/api/accounts/import",
		`{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`)

	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/key/with-reauth",
		`{"method":"OTP","channel":"PHONE","code":"bad"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("want 502, got %d body=%s", rec.Code, rec.Body.String())
	}
}

// 重建 Key：先删光旧 Key，再建新 Key；顺序正确、本地旧明文被清理、只绑定新 Key。
func TestAccountCreateKeyDeletesOldFirst(t *testing.T) {
	old := keyDeleteDelay
	keyDeleteDelay, keyCreateDelay = 0, 0
	defer func() { keyDeleteDelay = old; keyCreateDelay = old }()

	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/apikey"):
			order = append(order, "list")
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"11","apikey":"scak****1111"},{"id":"22","apikey":"scak****2222"}]}}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/projects/apikey/"):
			order = append(order, "del:"+strings.TrimPrefix(r.URL.Path, "/api/projects/apikey/"))
			w.Write([]byte(`{"status":0,"result":null}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sophcode-apikey"):
			order = append(order, "create")
			w.Write([]byte(`{"status":0,"result":{"apikey":"scak-new-key-9999999999"}}`))
		case strings.HasPrefix(r.URL.Path, "/api/orgs/"):
			w.Write([]byte(`{"status":0,"result":{"id":"200001"}}`))
		case strings.HasSuffix(r.URL.Path, "/projects"):
			w.Write([]byte(`{"status":0,"result":[{"id":"300001"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	accts := pool.New(dir)
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, Version: "test"})
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001","api_key":"scak-old-key-0000000000"}`
	doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw)
	// 先让 EnsureSession 不发 refresh（token 未过期）
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/key", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	want := []string{"list", "del:11", "del:22", "create"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order=%v want=%v", order, want)
	}
	a := accts.AuthByUID("100001")
	if a.APIKeyValue() != "scak-new-key-9999999999" || len(a.APIKeysSnapshot()) != 1 {
		t.Fatalf("local keys=%v active=%q", a.APIKeysSnapshot(), a.APIKeyValue())
	}
}
