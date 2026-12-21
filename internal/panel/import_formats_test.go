package panel

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 浏览器 localStorage 的嵌套格式 {u, uid, p:{accessToken,...}} 可直接导入。
func TestImportBrowserWrappedFormat(t *testing.T) {
	p := newTestPanel(t)
	raw := `{"u":"测试用户","uid":100001,"p":{"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwibmFtZSI6Iua1i-ivleeUqOaItyIsImV4cCI6MTc5NzU5NjcxNX0.sig","expires":1797596715521,"refreshToken":"IUXU-rt","refreshExpires":1798799115519,"username":"测试用户","userId":100001},"t":1797589516331}`
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	a := p.cfg.Pool.AuthByUID("100001")
	if a == nil {
		t.Fatalf("account not added; body=%s", rec.Body.String())
	}
	if a.TokenValue() == "" || a.RefreshTokenValue() != "IUXU-rt" || a.Nickname != "测试用户" {
		t.Fatalf("parsed: %+v", a.Data)
	}
	if a.ExpiresValue() == 0 {
		t.Fatalf("expires not parsed: %q", a.Expires)
	}
}

// 只有 refreshToken 的裸格式：导入时调上游续期换 access token。
func TestImportRefreshOnlyFormatRefreshes(t *testing.T) {
	var refreshCalled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/api/sys/login/refresh") {
			refreshCalled = true
			w.Write([]byte(`{"status":0,"result":{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.new","refreshToken":"IUXU-rt2","expires":"2099-01-01T00:00:00+08:00","refreshExpires":"2099-02-01T00:00:00+08:00"}}`))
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

	raw := `{"refreshToken":"IUXU-rt","expires":1797596715521,"refreshExpires":1798799115519,"username":"测试用户","nickname":"测试用户","userId":100001}`
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	if !refreshCalled {
		t.Fatal("expected refresh call for refresh-only format")
	}
	a := accts.AuthByUID("100001")
	if a == nil || a.TokenValue() == "" {
		t.Fatalf("token not filled: %+v", a)
	}
}

// 导入数据里 nickname 是 UTF-8 被按 Latin-1 解码的乱码时，用 JWT 的 name 声明兜底。
func TestImportMojibakeNicknameRepaired(t *testing.T) {
	p := newTestPanel(t)
	// JWT payload: {"userId":180005,"name":"用户6629","exp":1797845439}
	tok := "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjE4MDAwNSwibmFtZSI6IueUqOaItzY2MjkiLCJleHAiOjE3OTc4NDU0Mzl9.x"
	bad := "\u00e7\u0094\u00a8\u00e6\u0088\u00b76629"
	raw := `{"token":"` + tok + `","uid":"180005","nickname":"` + bad + `"}`
	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	a := p.cfg.Pool.AuthByUID("180005")
	if a == nil {
		t.Fatalf("account not added")
	}
	if a.Nickname != "用户6629" {
		t.Fatalf("nickname not repaired: %q", a.Nickname)
	}
}
