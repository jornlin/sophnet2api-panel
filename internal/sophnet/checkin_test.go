package sophnet

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

const welfareSample = `{"status":0,"result":{
 "checkIn":{"tokenBalance":200000,"totalEarned":200000,"totalWithdrawn":0,"todayCheckedIn":true,
   "currentContinuousDays":2,"totalCheckInDays":2,"lastCheckInDate":"2026-12-18",
   "todayPotentialReward":{"dailyReward":0,"milestoneReward":0,"totalReward":0,"milestoneDesc":"今日已签到"},
   "nextMilestone":{"days":3,"reward":100000,"remainingDays":1},
   "monthlyCalendar":[{"date":"2026-12-17","checkedIn":true,"reward":100000},{"date":"2026-12-18","checkedIn":true,"reward":null}]},
 "dailyTasks":{"tasks":[{"taskKey":"interact_3min","taskName":"使用bot交互3分钟","taskType":"INTERACT","threshold":180,"currentProgress":0,"completed":false,"rewarded":false,"rewardTokens":30000}]},
 "tokenSummary":{"balance":200000,"totalEarned":200000,"totalWithdrawn":0}
}}`

func TestCheckinWelfareOfParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(welfareSample))
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	w, err := c.CheckinWelfareOf("tok")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !w.CheckIn.TodayCheckedIn || w.CheckIn.CurrentContinuousDays != 2 || w.CheckIn.TokenBalance != 200000 {
		t.Errorf("checkIn: %+v", w.CheckIn)
	}
	if w.CheckIn.NextMilestone == nil || w.CheckIn.NextMilestone.Days != 3 || w.CheckIn.NextMilestone.Reward != 100000 {
		t.Errorf("milestone: %+v", w.CheckIn.NextMilestone)
	}
	if len(w.CheckIn.MonthlyCalendar) != 2 || w.CheckIn.MonthlyCalendar[0].Reward == nil || *w.CheckIn.MonthlyCalendar[0].Reward != 100000 || w.CheckIn.MonthlyCalendar[1].Reward != nil {
		t.Errorf("calendar: %+v", w.CheckIn.MonthlyCalendar)
	}
	if len(w.DailyTasks.Tasks) != 1 || w.DailyTasks.Tasks[0].TaskKey != "interact_3min" || w.DailyTasks.Tasks[0].RewardTokens != 30000 {
		t.Errorf("tasks: %+v", w.DailyTasks.Tasks)
	}
	if w.TokenSummary.Balance != 200000 {
		t.Errorf("summary: %+v", w.TokenSummary)
	}
}

func TestCheckinActionsHitRightPaths(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := ""
		if r.URL.RawQuery != "" {
			q = "?" + r.URL.RawQuery
		}
		got = append(got, r.Method+" "+r.URL.Path+q)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sys/checkin/token/transactions":
			w.Write([]byte(`{"status":0,"result":{"totalElements":2,"totalPages":1,"pageable":{"pageNumber":0,"pageSize":20},"content":[{"amount":100000,"balanceAfter":200000,"type":"CHECK_IN","sourceKey":"daily_base","description":"每日签到奖励","createdAt":"2026-12-17T19:54:36.830+00:00"}]}}`))
		case "/api/sys/user/exchange":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["exchangeType"] != "exchange-to-balance" || in["orgId"] != "55" || in["exchangeAmount"] != float64(12.5) {
				t.Errorf("exchange body = %v", in)
			}
			w.Write([]byte(`{"status":0,"result":{}}`))
		default:
			w.Write([]byte(`{"status":0,"result":{"ok":1}}`))
		}
	}))
	defer srv.Close()
	c := New()
	c.SetHosts("", "", srv.URL)
	if _, err := c.CheckinDo("tok"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CheckinTaskClaim("tok", "interact_3min"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CheckinWithdraw("tok"); err != nil {
		t.Fatal(err)
	}
	pg, err := c.CheckinTransactionsOf("tok", 0, 20)
	if err != nil {
		t.Fatal(err)
	}
	if pg.TotalElements != 2 || len(pg.Content) != 1 || pg.Content[0].Amount != 100000 || pg.Content[0].Type != "CHECK_IN" {
		t.Errorf("txns: %+v", pg)
	}
	if _, err := c.RewardExchange("tok", "55", 12.5, "exchange-to-balance"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RewardExchange("tok", "55", 1, "bogus"); err == nil {
		t.Error("expected error for bogus exchange type")
	}
	want := []string{
		"POST /api/sys/checkin/do",
		"POST /api/sys/checkin/task/claim?taskKey=interact_3min",
		"POST /api/sys/checkin/token/withdraw",
		"GET /api/sys/checkin/token/transactions?page=0&size=20",
		"POST /api/sys/user/exchange",
	}
	if len(got) != len(want) {
		t.Fatalf("calls = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
