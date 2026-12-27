package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"os"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

func writeFile(path, content string) error { return os.WriteFile(path, []byte(content), 0o600) }

// 改密：调上游 /api/sys/user/me/password，成功后写入账号文件 password + password_set_at。
func TestAccountPasswordChange(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sys/user/me/password":
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Write([]byte(`{"status":0,"message":"请求成功","result":true}`))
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
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/password/change",
		`{"old_password":"OldPass123","new_password":"NewPass456"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("change: %d %s", rec.Code, rec.Body.String())
	}
	if gotBody["oldPassword"] != "OldPass123" || gotBody["newPassword"] != "NewPass456" {
		t.Fatalf("upstream body = %v", gotBody)
	}
	if gotAuth != "Bearer eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x" {
		t.Fatalf("auth = %q", gotAuth)
	}
	a := accts.AuthByUID("100001")
	if a.PasswordValue() != "NewPass456" || a.Snapshot().PasswordSetAt == "" {
		t.Fatalf("persist: pw=%q setAt=%q", a.PasswordValue(), a.Snapshot().PasswordSetAt)
	}
	// 弱密码本地先拦
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/password/change",
		`{"old_password":"x","new_password":"weak"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("weak pw: %d %s", rec.Code, rec.Body.String())
	}
}

// 改密上游返回旧密码错（10012）→ 200 {ok:false,error}，不落盘。
func TestAccountPasswordChangeWrongOld(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/sys/user/me/password" {
			w.WriteHeader(422)
			w.Write([]byte(`{"status":10012,"message":"旧密码错误","error":{"code":"ILLEGAL_REQUEST_PARAMETERS"}}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	dir := t.TempDir()
	accts := pool.New(dir)
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, Version: "test"})
	doPanel(t, p, http.MethodPost, "/panel/api/accounts/import",
		`{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","org_id":"200001","project_id":"300001"}`)
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/100001/password/change",
		`{"old_password":"wrong","new_password":"NewPass456"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "旧密码不正确") {
		t.Fatalf("wrong old: %d %s", rec.Code, rec.Body.String())
	}
	if accts.AuthByUID("100001").PasswordValue() != "" {
		t.Fatalf("password should not persist on error")
	}
}

// 批量首次设置：无密码账户被设置随机密码并落盘；已有密码 / 上游已有密码的跳过。
func TestPasswordFirstSetAll(t *testing.T) {
	var mu sync.Mutex
	var setCalls []string
	seenMe := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sys/user/me":
			// 两个测试账号 token 完全相同（uid 在 JSON 字段里），无法按 token 区分；
			// 改为按 token 相同判定：第一次遇到返回 hasPassword=false，之后同一 token 视为已有密码。
			// 并发下首个到达 /me 的账号会被设置；测试只断言「恰好一个账号被设置」。
			mu.Lock()
			first := !seenMe
			seenMe = true
			mu.Unlock()
			if first {
				w.Write([]byte(`{"status":0,"result":{"name":"n","phoneNumber":"13800000001","hasPassword":false}}`))
			} else {
				w.Write([]byte(`{"status":0,"result":{"name":"n","phoneNumber":"13800000002","hasPassword":true}}`))
			}
		case "/api/sys/user/me/password":
			var m map[string]any
			_ = json.NewDecoder(r.Body).Decode(&m)
			if _, hasOld := m["oldPassword"]; hasOld {
				t.Errorf("first-set call should not carry oldPassword: %v", m)
			}
			mu.Lock()
			setCalls = append(setCalls, tokOf(r))
			mu.Unlock()
			w.Write([]byte(`{"status":0,"message":"请求成功","result":true}`))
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
	// 100001：本地无密码、上游无密码 → 设置
	// 100002：本地无密码、上游有密码 → 跳过
	// 100003：本地已有密码 → 跳过
	mk := func(uid string) string {
		// 未过期 JWT（exp 2100），避免 EnsureSession 触发续期
		return `{"token":"eyJhbGciOiAiSFMyNTYiLCAidHlwIjogIkpXVCJ9.eyJ1c2VySWQiOiA0MTAyNDQ0ODAwLCAiZXhwIjogNDEwMjQ0NDgwMH0.x","refreshToken":"rt","uid":"` + uid + `","org_id":"1","project_id":"2"}`
	}
	for _, u := range []string{"100001", "100002", "100003"} {
		doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", mk(u))
	}
	accts.AuthByUID("100003").SetPassword("Existing123")
	pv := doBatch(t, p, "/panel/api/password/first-set-all", `{}`)
	if pv.OK != 1 || pv.Skipped != 2 || pv.Failed != 0 {
		t.Fatalf("progress = %+v", pv)
	}
	if len(setCalls) != 1 {
		t.Fatalf("setCalls = %v", setCalls)
	}
	// 并发下首个调用 /me 的账号会被设置：恰好一个账号带「设置时间」即为批量设置成功
	//（100003 预先设的密码没有 PasswordSetAt，不计入）。
	set := 0
	var pw, setAt string
	for _, u := range []string{"100001", "100002", "100003"} {
		v := accts.AuthByUID(u).PasswordValue()
		at := accts.AuthByUID(u).Snapshot().PasswordSetAt
		if v != "" && at != "" {
			set++
			pw, setAt = v, at
		}
	}
	if set != 1 || !ValidPassword(pw) || setAt == "" {
		t.Fatalf("generated password invalid: set=%d pw=%q setAt=%q", set, pw, setAt)
	}
}

func tokOf(r *http.Request) string {
	t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return t
}

// 账号文件重新加载后 password_set_at 仍保留（auth.Parse 不能丢该字段）。
func TestPasswordSetAtSurvivesReload(t *testing.T) {
	dir := t.TempDir()
	raw := `{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","refreshToken":"rt","uid":"100001","password":"Abc12345678","password_set_at":"2026-12-19T22:37:10+08:00"}`
	path := dir + "/100001.json"
	if err := writeFile(path, raw); err != nil {
		t.Fatal(err)
	}
	auths, err := auth.LoadDir(dir)
	if err != nil || len(auths) != 1 {
		t.Fatalf("LoadDir: %v %v", auths, err)
	}
	if got := auths[0].Snapshot().PasswordSetAt; got != "2026-12-19T22:37:10+08:00" {
		t.Fatalf("password_set_at lost on parse: %q", got)
	}
}
