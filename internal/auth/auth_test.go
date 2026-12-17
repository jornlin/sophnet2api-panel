package auth

import (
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
