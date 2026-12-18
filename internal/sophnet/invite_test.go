package sophnet

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInviteInfoOfParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sys/user/invite/code":
			w.Write([]byte(`{"status":0,"result":{"inviteCode":"ABC123","inviteUrl":"https://www.sophnet.com?code=ABC123"}}`))
		case "/api/sys/user/invite/statistics/info":
			w.Write([]byte(`{"status":0,"result":{"totalInviteCount":5,"monthInviteCount":2,"rechargeCount":3,"currentInviteRewardAmount":12.5,"totalInviteRewardAmount":40}}`))
		case "/api/sys/user/invite/list":
			if r.URL.Query().Get("pageNum") != "2" || r.URL.Query().Get("pageSize") != "10" {
				t.Errorf("invite list query = %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"status":0,"result":{"total":21,"list":[{"createdAt":"2026-12-01 10:00:00","rechargeStatus":"已充值","phoneNumber":"13800000000","rechargeAmount":100,"inviteRewardAmount":5},{"createdAt":"2026-12-02 11:00:00","rechargeStatus":"未充值","email":"a@b.c","rechargeAmount":0,"inviteRewardAmount":0}]}}`))
		case "/api/sys/user/prepaid-card/list":
			w.Write([]byte(`{"status":0,"result":{"total":1,"list":[{"createdAt":"2026-11-20 09:00:00","consumeStatus":"未使用","denomination":50,"cardKey":"AB***YZ"}]}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	info, err := c.InviteInfoOf("tok", 2, 10)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if info.InviteCode != "ABC123" || !strings.Contains(info.InviteURL, "code=ABC123") {
		t.Errorf("invite code/url: %+v", info)
	}
	if info.TotalInviteCount != 5 || info.MonthInviteCount != 2 || info.RechargeCount != 3 ||
		info.CurrentRewardAmt != 12.5 || info.TotalRewardAmount != 40 {
		t.Errorf("stats: %+v", info)
	}
	if info.RecordTotal != 21 || len(info.Records) != 2 {
		t.Errorf("records: total=%d len=%d", info.RecordTotal, len(info.Records))
	}
	if r := info.Records[0]; r.PhoneNumber != "13800000000" || r.RechargeAmount != 100 || r.InviteRewardAmount != 5 || r.RechargeStatus != "已充值" {
		t.Errorf("record[0]: %+v", r)
	}
	if info.Records[1].Email != "a@b.c" {
		t.Errorf("record[1]: %+v", info.Records[1])
	}
	if info.CardTotal != 1 || len(info.Cards) != 1 || info.Cards[0].Denomination != 50 || info.Cards[0].CardKey != "AB***YZ" {
		t.Errorf("cards: %+v", info)
	}
}
