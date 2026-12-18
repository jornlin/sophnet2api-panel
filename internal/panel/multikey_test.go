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

// 多把本地 Key：旧 Key 不丢，可查看/切换/移除；accountKeys 标注 has_local/local_index。
func TestMultiLocalKeysAndKeysList(t *testing.T) {
	const k1 = "scak-first-key-1111111111"
	const k2 = "vj2K-second-key-2222222222"
	dir := t.TempDir()
	accts := pool.New(dir)
	up := sophnet.New()
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, APIKey: "", Version: "test"})

	// 导入带旧 api_key 的账号，再绑定新 Key（PUT）
	old := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"1","project_id":"2","api_key":"` + k1 + `"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", old); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	a := accts.AuthByUID("100001")
	if a == nil || a.APIKeyValue() != k1 {
		t.Fatalf("import key: %+v", a)
	}
	// 模拟 set key 之后旧值仍在
	a.SetAPIKey(k2)
	if a.APIKeyValue() != k2 {
		t.Fatalf("active should be k2")
	}
	keys := a.APIKeysSnapshot()
	if len(keys) != 2 {
		t.Fatalf("snapshot: %v", keys)
	}
	// 按打码值 hint 读旧 k1
	m1 := maskKey(k1)
	rec := doPanel(t, p, http.MethodGet, "/panel/api/accounts/100001/key?hint="+m1, "")
	var r struct {
		APIKey string `json:"api_key"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &r)
	if r.APIKey != k1 {
		t.Fatalf("hint %s = %q, want k1", m1, r.APIKey)
	}
	// 切换到 k1
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/key/use?hint="+m1, "{}")
	if rec.Code != http.StatusOK {
		t.Fatalf("use: %d %s", rec.Code, rec.Body.String())
	}
	if a.APIKeyValue() != k1 {
		t.Fatalf("after use active = %q", a.APIKeyValue())
	}
	// 移除 k1（active）→ active 清空，k2 仍在
	rec = doPanel(t, p, http.MethodDelete, "/panel/api/accounts/100001/key/record?hint="+m1, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("record del: %d %s", rec.Code, rec.Body.String())
	}
	if a.APIKeyValue() != "" || len(a.APIKeysSnapshot()) != 1 || a.APIKeysSnapshot()[0] != k2 {
		t.Fatalf("after remove: active=%q keys=%v", a.APIKeyValue(), a.APIKeysSnapshot())
	}
	// 持久化检查：文件里有 api_keys
}

// accountKeys 上游列表：本地明文匹配打码值 → has_local/local_index。
func TestAccountKeysMarksLocal(t *testing.T) {
	const k1 = "scak-first-key-1111111111"
	m1 := maskKey(k1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/projects/2/apikey"):
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"1","name":"a","apikey":"` + m1 + `","status":"ENABLED"},{"id":"2","name":"b","apikey":"scak****zzzz"}]}}`))
		case r.URL.Path == "/api/orgs/1":
			w.Write([]byte(`{"status":0,"result":{"id":"1"}}`))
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
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"1","project_id":"2","api_key":"` + k1 + `"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %s", rec.Body.String())
	}
	rec := doPanel(t, p, http.MethodGet, "/panel/api/accounts/100001/keys", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("keys: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"has_local":true`) || !strings.Contains(rec.Body.String(), `"in_gateway":true`) {
		t.Fatalf("keys body: %s", rec.Body.String())
	}
}

// 删除上游 API Key：DELETE /panel/api/accounts/{uid}/keys/{id}
//   - 非网关在用行：调上游 DELETE /api/projects/apikey/{id}，并清掉本地匹配明文记录
//   - 网关在用行：拒绝（400），不调上游
//   - 上游列表里不存在的 id：404
func TestAccountKeyDelete(t *testing.T) {
	const k1 = "scak-first-key-1111111111"
	const k2 = "scak-second-key-2222222222"
	m1, m2 := maskKey(k1), maskKey(k2)
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/projects/2/apikey"):
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"11","name":"a","apikey":"` + m1 + `","status":"ENABLED"},{"id":"22","name":"b","apikey":"` + m2 + `","status":"ENABLED"}]}}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/projects/apikey/"):
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/api/projects/apikey/"))
			w.Write([]byte(`{"status":0,"message":"请求成功","result":null}`))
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
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"1","project_id":"2","api_key":"` + k1 + `","api_keys":["` + k1 + `","` + k2 + `"]}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %s", rec.Body.String())
	}
	a := accts.AuthByUID("100001")
	if a == nil || a.APIKeyValue() != k1 {
		t.Fatalf("account setup failed: %+v", a)
	}
	// 1) 删网关在用的 11 → 拒绝，不上游
	rec := doPanel(t, p, http.MethodDelete, "/panel/api/accounts/100001/keys/11", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("delete active: %d %s", rec.Code, rec.Body.String())
	}
	if len(deleted) != 0 {
		t.Fatalf("active key should not hit upstream, deleted=%v", deleted)
	}
	// 2) 删非在用的 22 → 上游删除 + 本地明文 k2 清理，k1 保留
	rec = doPanel(t, p, http.MethodDelete, "/panel/api/accounts/100001/keys/22", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete 22: %d %s", rec.Code, rec.Body.String())
	}
	if len(deleted) != 1 || deleted[0] != "22" {
		t.Fatalf("upstream deleted = %v", deleted)
	}
	if a.APIKeyValue() != k1 {
		t.Fatalf("active after delete = %q", a.APIKeyValue())
	}
	for _, k := range a.APIKeysSnapshot() {
		if k == k2 {
			t.Fatalf("local record k2 should be removed, keys=%v", a.APIKeysSnapshot())
		}
	}
	// 3) 不存在的 id → 404
	rec = doPanel(t, p, http.MethodDelete, "/panel/api/accounts/100001/keys/999", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete unknown: %d %s", rec.Code, rec.Body.String())
	}
}

// 删除 Key 遇 SUDO_REQUIRED：返回 202 + sudu_required；走 with-reauth 后删除成功。
func TestAccountKeyDeleteSudoReauth(t *testing.T) {
	const k1 = "scak-first-key-1111111111"
	const k2 = "scak-second-key-2222222222"
	m1, m2 := maskKey(k1), maskKey(k2)
	var needSudo = true
	var verified = false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/projects/2/apikey"):
			w.Write([]byte(`{"status":0,"result":{"list":[{"id":"11","name":"a","apikey":"` + m1 + `","status":"ENABLED"},{"id":"22","name":"b","apikey":"` + m2 + `","status":"ENABLED"}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/sys/re-auth/verify":
			verified = true
			w.Write([]byte(`{"status":0,"message":"ok","result":{"ok":true}}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/projects/apikey/22":
			if needSudo && !verified {
				w.WriteHeader(http.StatusForbidden)
				w.Write([]byte(`{"status":46001,"message":"请重新验证身份后继续操作","result":null,"error":{"code":"SUDO_REQUIRED","message":"请重新验证身份后继续操作"}}`))
				return
			}
			needSudo = false
			w.Write([]byte(`{"status":0,"message":"请求成功","result":null}`))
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
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"1","project_id":"2","api_key":"` + k1 + `","api_keys":["` + k1 + `","` + k2 + `"]}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %s", rec.Body.String())
	}
	rec := doPanel(t, p, http.MethodDelete, "/panel/api/accounts/100001/keys/22", "")
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"sudu_required":true`) {
		t.Fatalf("sudo delete: %d %s", rec.Code, rec.Body.String())
	}
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/keys/22/with-reauth", `{"method":"PASSWORD","password":"pw"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("delete with reauth: %d %s", rec.Code, rec.Body.String())
	}
	if !verified {
		t.Fatal("re-auth verify not called")
	}
	if a := accts.AuthByUID("100001"); a == nil || a.APIKeyValue() != k1 {
		t.Fatalf("active key changed: %+v", a)
	}
}
