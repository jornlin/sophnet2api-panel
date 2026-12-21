package auth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestParseAccount(t *testing.T) {
	raw := []byte(`{
		"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwibmFtZSI6InUxIiwiZXhwIjoxNzk3NDk2NTUwfQ.x",
		"refreshToken":"rt-1","expires":"2026-12-17T16:35:50+08:00","refreshExpires":"2026-12-31T06:35:50+00:00",
		"org_id":"200001","org_uuid":"ou","project_id":"300001","project_uuid":"pu",
		"userInfo":{"id":100001,"name":"测试用户","phoneNumber":"13800000000"},
		"api_key":"scak-abc"
	}`)
	a, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if a.UID != "100001" || a.Nickname != "测试用户" || a.Phone != "13800000000" {
		t.Fatalf("profile fields: %+v", a.Data)
	}
	if a.TokenValue() == "" || a.RefreshTokenValue() != "rt-1" || a.APIKeyValue() != "scak-abc" {
		t.Fatalf("credentials: %+v", a.Data)
	}
	if a.OrgID != "200001" || a.ProjectID != "300001" {
		t.Fatalf("context: %+v", a.Data)
	}
	if !a.CanRefresh() {
		t.Fatal("should be refreshable")
	}
	if a.ExpiresValue() == 0 {
		t.Fatal("expires should parse")
	}
}

func TestParseAcceptsSnakeCases(t *testing.T) {
	raw := []byte(`{"access_token":"tok","refresh_token":"rt","expires_at":1797490000000,"uid":"u1"}`)
	a, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if a.TokenValue() != "tok" || a.RefreshTokenValue() != "rt" || a.UID != "u1" {
		t.Fatalf("snake case: %+v", a.Data)
	}
	if a.ExpiresValue() == 0 {
		t.Fatal("expires_at millis should parse")
	}
}

func TestSaveAndLoadDir(t *testing.T) {
	dir := t.TempDir()
	a, err := Parse([]byte(`{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMX0.x","refreshToken":"rt","uid":"100001"}`))
	if err != nil {
		t.Fatal(err)
	}
	a.FilePath = filepath.Join(dir, FileNameFor(a.UID))
	a.SetAPIKey("scak-x")
	if err := a.SaveAtomic(); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(a.FilePath)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("perm = %o", st.Mode().Perm())
	}
	list, err := LoadDir(dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("LoadDir: %v %d", err, len(list))
	}
	if list[0].APIKeyValue() != "scak-x" {
		t.Errorf("api key lost")
	}
}

func TestNeedsRefresh(t *testing.T) {
	raw := []byte(`{"token":"x","uid":"u","expires":"2026-01-01T00:00:00Z"}`)
	a, _ := Parse(raw)
	if !a.NeedsRefresh(0) {
		t.Fatal("expired token should need refresh")
	}
	_ = raw
}

// 浏览器 localStorage 两种格式：{u, uid, p:{accessToken,...}, t} 与裸 {refreshToken, username, userId}。
func TestParseBrowserStorageFormat(t *testing.T) {
	wrapped := []byte(`{"u":"测试用户","uid":100001,"p":{"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwibmFtZSI6Iua1i-ivleeUqOaItyIsImV4cCI6MTc5NzU5NjcxNX0.sig","expires":1797596715521,"refreshToken":"IUXU-fake-refresh-token-000000000000000000000000000000000000000","authRevision":"11111111-2222-3333-4444-555555555555","authSessionId":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","secureMode":false,"username":"测试用户","userId":100001,"refreshExpires":1798799115519},"t":1797589516331}`)
	a, err := Parse(wrapped)
	if err != nil {
		t.Fatalf("Parse wrapped: %v", err)
	}
	if a.UID != "100001" || a.Nickname != "测试用户" {
		t.Fatalf("wrapped profile: %+v", a.Data)
	}
	if a.TokenValue() == "" || a.RefreshTokenValue() == "" {
		t.Fatalf("wrapped creds: %+v", a.Data)
	}
	if a.ExpiresValue() == 0 || a.RefreshExpires == "" {
		t.Fatalf("wrapped expires: expires=%q refreshExpires=%q", a.Expires, a.RefreshExpires)
	}

	bare := []byte(`{"refreshToken":"IUXU-fake-refresh-token-000000000000000000000000000000000000000","expires":1797596715521,"refreshExpires":1798799115519,"avatar":"","username":"测试用户","nickname":"测试用户","roles":[],"authRevision":"11111111-2222-3333-4444-555555555555","authSessionId":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","secureMode":false,"userId":100001}`)
	a2, err := Parse(bare)
	if err != nil {
		t.Fatalf("Parse bare: %v (no accessToken should still import via refreshToken)", err)
	}
	if a2.UID != "100001" || a2.Nickname != "测试用户" || a2.RefreshTokenValue() == "" {
		t.Fatalf("bare: %+v", a2.Data)
	}
	if a2.CanRefresh() != true {
		t.Fatal("bare should be refreshable")
	}
}

func TestMultiAPIKeyKeepAndSwitch(t *testing.T) {
	a := &Auth{}
	a.SetAPIKey("scak-first")
	a.SetAPIKey("scak-second") // 旧值不能丢
	keys := a.APIKeysSnapshot()
	if len(keys) != 2 || keys[0] != "scak-second" || keys[1] != "scak-first" {
		t.Fatalf("snapshot: %v", keys)
	}
	if !a.UseAPIKey("scak-first") {
		t.Fatal("switch failed")
	}
	if a.APIKeyValue() != "scak-first" {
		t.Fatalf("active = %q", a.APIKeyValue())
	}
	if len(a.APIKeysSnapshot()) != 2 {
		t.Fatalf("after switch: %v", a.APIKeysSnapshot())
	}
	// 解绑当前在用：只清 active，明文仍可找回
	a.SetAPIKey("")
	if a.APIKeyValue() != "" {
		t.Fatal("should be cleared")
	}
	if len(a.APIKeysSnapshot()) != 2 {
		t.Fatalf("after clear: %v", a.APIKeysSnapshot())
	}
	if !a.UseAPIKey("scak-second") || a.APIKeyValue() != "scak-second" {
		t.Fatal("re-use failed")
	}
	if !a.RemoveAPIKey("scak-first") || a.RemoveAPIKey("scak-first") {
		t.Fatal("remove semantics wrong")
	}
	if a.APIKeyValue() != "scak-second" {
		t.Fatal("removing non-active should not change active")
	}
}

func TestPasswordSaveAndParse(t *testing.T) {
	a := &Auth{}
	if a.PasswordValue() != "" {
		t.Fatal("init password should be empty")
	}
	a.SetPassword(" s3cret ")
	if a.PasswordValue() != "s3cret" {
		t.Fatalf("password = %q", a.PasswordValue())
	}
	a.SetPassword("")
	if a.PasswordValue() != "" {
		t.Fatal("clear failed")
	}
	p, err := Parse([]byte(`{"token":"eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x","uid":"100001","password":"pw-123"}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.PasswordValue() != "pw-123" {
		t.Fatalf("parse password = %q", p.PasswordValue())
	}
}

func TestSetProfile(t *testing.T) {
	a := &Auth{Data: Data{UID: "100", Nickname: "100"}}
	if a.SetProfile("", "", "") {
		t.Fatal("empty profile should not change")
	}
	if !a.SetProfile("用户A", "13800000000", "a@b.c") {
		t.Fatal("should change")
	}
	if a.Nickname != "用户A" || a.Phone != "13800000000" || a.Email != "a@b.c" {
		t.Fatalf("profile: %+v", a.Data)
	}
	if a.SetProfile("用户A", "", "") {
		t.Fatal("same values should not change")
	}
}

func TestMojibakeReversesLatin1UTF8(t *testing.T) {
	// 「用户6629」的 UTF-8 字节（e7 94 a8 e6 88 b7）被按 Latin-1 解码后的乱码。
	bad := "\u00e7\u0094\u00a8\u00e6\u0088\u00b76629"
	if got := Mojibake(bad); got != "用户6629" {
		t.Fatalf("Mojibake(%q) = %q", bad, got)
	}
	// 正常昵称、空串、含不可逆字符的串都不能被误改。
	for _, s := range []string{"", "用户6629", "User6629", "日本語", "ç中"} {
		if got := Mojibake(s); got != "" {
			t.Fatalf("Mojibake(%q) should be empty, got %q", s, got)
		}
	}
}

func TestJWTName(t *testing.T) {
	tok := "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjE4MDAwNSwibmFtZSI6IueUqOaItzY2MjkiLCJleHAiOjE3OTc4NDU0Mzl9.x"
	if got := JWTName(tok); got != "用户6629" {
		t.Fatalf("JWTName = %q", got)
	}
	if JWTName("not-a-jwt") != "" {
		t.Fatal("bad token should yield empty name")
	}
}

func TestParseMojibakeNicknameFallsBackToJWTName(t *testing.T) {
	tok := "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjE4MDAwNSwibmFtZSI6IueUqOaItzY2MjkiLCJleHAiOjE3OTc4NDU0Mzl9.x"
	badJSON := "\u00e7\u0094\u00a8\u00e6\u0088\u00b76629"
	a, err := Parse([]byte(`{"token":"` + tok + `","uid":"180005","nickname":"` + badJSON + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	if a.Nickname != "用户6629" {
		t.Fatalf("nickname = %q", a.Nickname)
	}
	// 没有 JWT name 时退回 Latin-1 反转还原。
	a, err = Parse([]byte(`{"token":"tok","uid":"180005","nickname":"` + badJSON + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	if a.Nickname != "用户6629" {
		t.Fatalf("nickname = %q", a.Nickname)
	}
}

func TestLoadDirRepairsMojibakeNickname(t *testing.T) {
	dir := t.TempDir()
	// 磁盘上的历史坏数据：昵称是 UTF-8 字节被按 Latin-1 解码后的字符（U+00E7 U+0094 …）。
	bad := "\u00e7\u0094\u00a8\u00e6\u0088\u00b76629"
	src, _ := json.Marshal(map[string]any{
		"token": "tok", "uid": "180005", "nickname": bad, "created_at": "2026-12-21T15:30:40+08:00",
	})
	path := filepath.Join(dir, FileNameFor("180005"))
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := LoadDir(dir)
	if err != nil || len(list) != 1 {
		t.Fatalf("LoadDir: %v %d", err, len(list))
	}
	if list[0].Nickname != "用户6629" {
		t.Fatalf("nickname = %q", list[0].Nickname)
	}
	// 已自动写回磁盘（json 里 \u00e7 形态的解码后即「用户6629」）。
	raw, _ := os.ReadFile(path)
	var back struct {
		Nickname string `json:"nickname"`
	}
	if err := json.Unmarshal(raw, &back); err != nil || back.Nickname != "用户6629" {
		t.Fatalf("disk not repaired: %s", raw)
	}
}
