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

	"github.com/jornlin/sophnet2api-panel/internal/auth"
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
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"11","apikey":"scak****0000"},{"id":"22","apikey":"scak****2222"}]}}`))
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

// 入库时间：导入写入 created_at、重新导入不覆盖；LoadDir 对缺失 created_at 用文件 mtime 补齐。
func TestAccountCreatedAt(t *testing.T) {
	dir := t.TempDir()
	accts := pool.New(dir)
	up := sophnet.New()
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, Version: "test"})
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	a := accts.AuthByUID("100001")
	if a == nil || a.Snapshot().CreatedAt == "" {
		t.Fatalf("created_at not set: %+v", a)
	}
	first := a.Snapshot().CreatedAt
	// 重新导入：不覆盖首次入库时间。
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("reimport: %d %s", rec.Code, rec.Body.String())
	}
	if got := accts.AuthByUID("100001").Snapshot().CreatedAt; got != first {
		t.Fatalf("created_at overwritten: %q -> %q", first, got)
	}
	// 老文件没有 created_at：LoadDir 用 mtime 补齐并回写。
	oldDir := t.TempDir()
	path := filepath.Join(oldDir, "200002.json")
	old := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjIwMDAwMiwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"200002"}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := time.Date(2026, 12, 18, 10, 0, 0, 0, time.Local)
	_ = os.Chtimes(path, mt, mt)
	auths, err := auth.LoadDir(oldDir)
	if err != nil || len(auths) != 1 {
		t.Fatalf("LoadDir: %v %v", auths, err)
	}
	if !strings.HasPrefix(auths[0].CreatedAt, "2026-12-18T10:00:00") {
		t.Fatalf("created_at from mtime = %q", auths[0].CreatedAt)
	}
	raw2, _ := os.ReadFile(path)
	if !strings.Contains(string(raw2), `"created_at"`) {
		t.Fatalf("created_at not persisted: %s", raw2)
	}
}

// 删除旧 Key 失败（HTTP 400）不中断：保留本地旧明文，继续创建新 Key 并绑定。
func TestAccountCreateKeyDeleteFailsStillCreates(t *testing.T) {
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
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"status":400,"message":"该 Key 正在被使用，无法删除"}`))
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
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/key", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	want := []string{"list", "del:11", "del:22", "create"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order=%v want=%v", order, want)
	}
	a := accts.AuthByUID("100001")
	if a.APIKeyValue() != "scak-new-key-9999999999" {
		t.Fatalf("active=%q", a.APIKeyValue())
	}
	if !strings.Contains(rec.Body.String(), `"delete_failed":2`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

// 删除失败且创建也失败：流程仍不中断，回退复用本地旧 Key（上游未删成功，旧 Key 仍可用）。
func TestAccountCreateKeyDeleteAndCreateFailFallsBack(t *testing.T) {
	old := keyDeleteDelay
	keyDeleteDelay, keyCreateDelay = 0, 0
	defer func() { keyDeleteDelay = old; keyCreateDelay = old }()

	var deleteTried, createTried int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/apikey"):
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"11","apikey":"scak****0000"}]}}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/projects/apikey/"):
			deleteTried++
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"status":400,"message":"无法删除"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sophcode-apikey"):
			createTried++
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"status":1,"message":"创建失败"}`))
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
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/key", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if deleteTried != 1 || createTried != 1 {
		t.Fatalf("tried delete=%d create=%d", deleteTried, createTried)
	}
	if !strings.Contains(rec.Body.String(), `"reused":true`) {
		t.Fatalf("fallback should mark reused: %s", rec.Body.String())
	}
	a := accts.AuthByUID("100001")
	if a.APIKeyValue() != "scak-old-key-0000000000" {
		t.Fatalf("fallback key = %q", a.APIKeyValue())
	}
}
