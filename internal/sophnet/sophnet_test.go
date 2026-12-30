package sophnet

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   ErrKind
	}{
		{"401", 401, `授权信息不正确`, ErrSessionDead},
		{"20012 key invalid", 200, `{"status":20012,"message":"请设置有效的ApiKey","error":{"code":"APIKEY_ERROR"}}`, ErrSessionDead},
		{"quota", 402, `{"message":"insufficient credit balance"}`, ErrPlanLimit},
		{"quota 403", 403, `{"message":"积分不足，服务繁忙"}`, ErrPlanLimit},
		{"403 busy", 403, `{"message":"model is queued","serviceAvailable":false}`, ErrBusy},
		{"403 client", 403, `{"message":"insufficient permissions to access this resource"}`, ErrClient},
		{"429 queue", 429, `{"message":"busy","serviceAvailable":false}`, ErrBusy},
		{"429 rate", 429, `slow down`, ErrSoftRate},
		{"404", 404, `not found`, ErrNotFound},
		{"502", 502, `bad gateway`, ErrGateway},
		{"500", 500, `internal error`, ErrServer},
		{"400", 400, `{"error":{"message":"bad param"}}`, ErrClient},
		{"200", 200, `{}`, ErrNone},
		{"422 apikey disabled", 422, `{"status":20014,"error":{"code":"APIKEY_DISABLED","message":"API Key已被禁用"}}`, ErrAccountDead},
		{"422 org disabled", 422, `{"message":"当前组织已被停用，请联系管理员"}`, ErrAccountDead},
		{"422 param", 422, `{"message":"参数不合法"}`, ErrClient},
	}
	for _, c := range cases {
		if got := Classify(c.status, c.body); got != c.want {
			t.Errorf("%s: Classify(%d) = %v, want %v", c.name, c.status, got, c.want)
		}
	}
}

func TestParseEnvelopeStatusZero(t *testing.T) {
	obj, err := parseEnvelope([]byte(`{"status":0,"message":"请求成功","result":{"id":"100001"}}`))
	if err != nil {
		t.Fatalf("parseEnvelope: %v", err)
	}
	if obj["id"] != "100001" {
		t.Errorf("result not unwrapped: %v", obj)
	}
}

func TestParseEnvelopeBusinessError(t *testing.T) {
	_, err := parseEnvelope([]byte(`{"status":20012,"message":"请设置有效的ApiKey","error":{"code":"APIKEY_ERROR"}}`))
	if err == nil {
		t.Fatal("expected business error")
	}
	be, ok := err.(*BusinessError)
	if !ok || be.Code != 20012 {
		t.Fatalf("err = %#v", err)
	}
}

func TestIsSudoRequired(t *testing.T) {
	if !isSudoRequired(403, []byte(`{"status":46001,"message":"请重新验证身份后继续操作","error":{"code":"SUDO_REQUIRED"}}`)) {
		t.Fatal("SUDO_REQUIRED not detected")
	}
	if isSudoRequired(403, []byte(`{"message":"other"}`)) {
		t.Fatal("false positive")
	}
}

func TestLoginEnvelope(t *testing.T) {
	lr := loginEnvelope(map[string]any{
		"token": "tok", "expires": "2026-12-17T16:35:50+08:00",
		"refreshToken": "rt", "refreshExpires": "2026-12-31T06:35:50+00:00",
		"isFirstLogin": false,
		"userInfo":     map[string]any{"id": float64(100001), "name": "测试用户"},
	})
	if lr == nil || lr.Token != "tok" || lr.RefreshToken != "rt" || lr.UserInfo["name"] != "测试用户" {
		t.Fatalf("loginEnvelope = %+v", lr)
	}
}

func TestDeltaFrameOf(t *testing.T) {
	raw := []byte(`{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`)
	out := deltaFrameOf(raw)
	if len(out) == 0 {
		t.Fatal("empty")
	}
	ev := parseSSELine(string(out))
	if ev.Kind != sseChunk {
		t.Fatalf("not chunk: %+v", ev)
	}
	choices, _ := ev.Chunk["choices"].([]any)
	ch := choices[0].(map[string]any)
	if _, ok := ch["delta"]; !ok {
		t.Fatalf("delta missing: %v", ch)
	}
}

// 有 API Key 时不再在请求链路上续期会话（推理用 API Key）。
func TestRefreshTokenIfNeededSkipsWithAPIKey(t *testing.T) {
	c := New()
	a := &auth.Auth{Data: auth.Data{UID: "u", Token: "tok", RefreshToken: "rt", APIKey: "scak-x",
		Expires: "2020-01-01T00:00:00Z"}}
	refreshed, err := c.RefreshTokenIfNeeded(a, time.Minute)
	if err != nil || refreshed {
		t.Fatalf("should skip refresh when API key present: refreshed=%v err=%v", refreshed, err)
	}
}

func TestEnsureSessionReturnsNilWithoutRefreshToken(t *testing.T) {
	c := New()
	a := &auth.Auth{Data: auth.Data{UID: "u", Token: "tok", Expires: "2099-01-01T00:00:00Z"}}
	if err := c.EnsureSession(a); err != nil {
		t.Fatalf("EnsureSession = %v", err)
	}
}

// KeyList 应解析上游 Key 的配额字段（quotaType/quotaLimit/usedAmount/usagePercent/权限）。
func TestKeyListParsesQuotaFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":0,"result":{"list":[{"id":1,"name":"k","apikey":"scak****abcd","status":"ENABLED",
			"quotaType":"MONTH","quotaLimit":500,"usedAmount":125.5,"usagePercent":25.1,"quotaEffectiveFrom":"2026-12-01T00:00:00+08:00",
			"permissionMode":"ALL","sourceUnrestricted":true}]}}`))
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	ks, err := c.KeyList("tok", "42")
	if err != nil || len(ks) != 1 {
		t.Fatalf("KeyList: %v %v", ks, err)
	}
	k := ks[0]
	if k.QuotaType != "MONTH" || k.QuotaLimit != 500 || k.UsedAmount != 125.5 || k.UsagePercent != 25.1 || k.PermissionMode != "ALL" || !k.SourceUnrestricted || k.QuotaEffectiveFrom == "" {
		t.Errorf("quota fields: %+v", k)
	}
}

// BalanceOf 应解析 creditLimitLocked。
func TestBalanceOfCreditLocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":0,"result":{"currentBalance":10,"creditLimit":100,"creditLimitLocked":true,"creditLimitScope":"SOPHTEAM"}}`))
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	b, err := c.BalanceOf("tok", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !b.CreditLimitLocked || b.CreditLimitScope != "SOPHTEAM" || b.CreditLimit != 100 {
		t.Errorf("balance: %+v", b)
	}
}

// BalanceOf 应解析 sophteamOnlyBalance（上游 2026-12-29 新增，字符串形式）；
// 它是 SophTeam 专用、上游 currentBalance 已不含它，不参与 APIUsableBalance 扣减。
func TestBalanceOfSophteamOnlyBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":0,"result":{"currentBalance":395.07,"sophteamOnlyBalance":"460.00000000","currentBalanceWithoutGift":0,"currentGiftBalance":395.07,"creditLimitScope":"ALL","creditLimitLocked":false}}`))
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	b, err := c.BalanceOf("tok", "1")
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(b.SophteamOnlyBalance-460) > 1e-9 {
		t.Errorf("SophteamOnlyBalance = %v, want 460", b.SophteamOnlyBalance)
	}
	// currentBalance 不含 SophTeam 专用，API 可用余额就是 currentBalance，不能再扣 460
	if math.Abs(b.APIUsableBalance()-395.07) > 1e-9 {
		t.Errorf("APIUsableBalance = %v, want 395.07", b.APIUsableBalance())
	}
	// 数字形式也要能解析
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":0,"result":{"currentBalance":1,"sophteamOnlyBalance":70}}`))
	}))
	defer srv2.Close()
	c2 := New()
	c2.SetHosts("", "", srv2.URL)
	b2, err := c2.BalanceOf("tok", "1")
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(b2.SophteamOnlyBalance-70) > 1e-9 {
		t.Errorf("numeric SophteamOnlyBalance = %v, want 70", b2.SophteamOnlyBalance)
	}
}

// BalanceDetailsOf 应解析流水的 sophteamOnlyBalance（重分类行）。
func TestBalanceDetailsSophteamOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":0,"result":{"pageNum":1,"pageSize":20,"size":1,"pages":1,"total":1,"list":[{"changeType":"system-adjust","changeAmount":0,"sophteamOnlyChange":0,"sophteamOnlyBalance":460.0,"currentBalance":401.4314,"currentBalanceWithoutGift":0,"transNo":"ST-RECLASS2-250130","des":"邀请赠金转为 SophTeam 专用（第二批）","createdAt":"2026-12-29T22:39:18.780+00:00"}]}}`))
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	d, err := c.BalanceDetailsOf("tok", "1", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.List) != 1 || math.Abs(d.List[0].SophteamOnlyBalance-460) > 1e-9 {
		t.Errorf("details: %+v", d.List)
	}
}

// APIUsableBalance：仅 scope=ALL 且未锁定的信控计入 API 可用余额；
// SOPHTEAM / SOPHTEAM_CODE 信控（新用户额度）与已锁定信控要扣除。
func TestAPIUsableBalance(t *testing.T) {
	cases := []struct {
		name         string
		b            Balance
		want         float64
		creditUsable bool
	}{
		{"no credit", Balance{CurrentBalance: 6.63, CurrentBalanceWithoutGift: -9.9, CurrentGiftBalance: 16.53, CreditLimitScope: "ALL"}, 6.63, false},
		{"credit ALL usable", Balance{CurrentBalance: 27.53, CreditLimit: 100, CreditLimitScope: "ALL", CurrentDebt: 72.47}, 27.53, true},
		{"credit SOPHTEAM restricted", Balance{CurrentBalance: 99.97, CreditLimit: 100, CreditLimitScope: "SOPHTEAM", CurrentDebt: 0.03}, -0.03, false},
		{"credit SOPHTEAM_CODE restricted", Balance{CurrentBalance: 462.17, CreditLimit: 100, CreditLimitScope: "SOPHTEAM_CODE", CurrentGiftBalance: 362.17}, 362.17, false},
		{"credit locked", Balance{CurrentBalance: 50, CreditLimit: 100, CreditLimitScope: "ALL", CreditLimitLocked: true}, -50, false},
		{"empty scope conservative", Balance{CurrentBalance: 20, CreditLimit: 100}, -80, false},
		{"sophteamOnly excluded from currentBalance", Balance{CurrentBalance: 395.07, SophteamOnlyBalance: 460, CreditLimitScope: "ALL"}, 395.07, false},
	}
	for _, c := range cases {
		if got := c.b.APIUsableBalance(); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: APIUsableBalance = %v, want %v", c.name, got, c.want)
		}
		if got := c.b.CreditUsableForAPI(); got != c.creditUsable {
			t.Errorf("%s: CreditUsableForAPI = %v, want %v", c.name, got, c.creditUsable)
		}
	}
	var nilB *Balance
	if nilB.APIUsableBalance() != 0 || nilB.CreditUsableForAPI() {
		t.Errorf("nil Balance should be 0/false")
	}
}

// 余额预警阈值：上游未设置（<=0）时默认 1 元，与前端着色口径一致。
func TestBalanceAlertDefaultThreshold(t *testing.T) {
	b := &Balance{CurrentBalance: 0.5}
	if b.AlertThreshold() != 1 || !b.BalanceAlert() {
		t.Errorf("default threshold: got %.2f alert=%v", b.AlertThreshold(), b.BalanceAlert())
	}
	b2 := &Balance{CurrentBalance: 1}
	if b2.BalanceAlert() {
		t.Error("balance == threshold should not alert")
	}
	b3 := &Balance{CurrentBalance: 5, BalanceThreshold: 10}
	if b3.AlertThreshold() != 10 || !b3.BalanceAlert() {
		t.Error("explicit threshold should apply")
	}
	// SOPHTEAM 信控不计入：currentBalance 99.97 - credit 100 = -0.03 < 默认 1 → 预警
	b4 := &Balance{CurrentBalance: 99.97, CreditLimit: 100, CreditLimitScope: "SOPHTEAM", CurrentDebt: 0.03}
	if !b4.BalanceAlert() {
		t.Error("SOPHTEAM-only credit should alert with default threshold")
	}
	var nilB *Balance
	if nilB.AlertThreshold() != 1 || nilB.BalanceAlert() {
		t.Error("nil balance should use default threshold and not alert")
	}
}

// SophteamQuota：仅 SophTeam 产品可用的额度 = 受限信控剩余 + sophteamOnlyBalance。
func TestSophteamQuota(t *testing.T) {
	cases := []struct {
		name string
		b    Balance
		want float64
	}{
		{"SOPHTEAM credit remaining", Balance{CreditLimit: 100, CreditLimitScope: "SOPHTEAM", CurrentDebt: 19.44}, 80.56},
		{"SOPHTEAM_CODE credit remaining", Balance{CreditLimit: 100, CreditLimitScope: "SOPHTEAM_CODE"}, 100},
		{"ALL credit is API usable, not quota", Balance{CreditLimit: 100, CreditLimitScope: "ALL", CurrentDebt: 10}, 0},
		{"locked credit excluded", Balance{CreditLimit: 100, CreditLimitScope: "ALL", CreditLimitLocked: true}, 0},
		{"sophteamOnly balance", Balance{SophteamOnlyBalance: 460}, 460},
		{"both", Balance{CreditLimit: 100, CreditLimitScope: "SOPHTEAM", CurrentDebt: 10, SophteamOnlyBalance: 40}, 130},
		{"over-debt clamped", Balance{CreditLimit: 100, CreditLimitScope: "SOPHTEAM", CurrentDebt: 150}, 0},
	}
	for _, c := range cases {
		if got := c.b.SophteamQuota(); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%s: SophteamQuota = %v, want %v", c.name, got, c.want)
		}
	}
	var nilB *Balance
	if nilB.SophteamQuota() != 0 {
		t.Error("nil Balance quota should be 0")
	}
}
