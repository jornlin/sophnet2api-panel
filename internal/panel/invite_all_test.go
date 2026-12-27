package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 派生 token：sub 决定是哪个账号（payload 解码后用 userID），与上游无关。
const testJWT = "eyJhbGciOiJIUzI1NiJ9.eyJ1c2VySWQiOjEwMDAwMSwiZXhwIjo0MTAyNDQ0ODAwfQ.x"

// fakeWelfare 每个账号一套签到状态；账号 2 已签到，其余未签到。
func welfareFor(uid string, checkedIn bool, tokenBal int64, tasksJSON string) string {
	ci := `"todayCheckedIn":false`
	if checkedIn {
		ci = `"todayCheckedIn":true`
	}
	return `{"status":0,"result":{
	 "checkIn":{"tokenBalance":` + itoa(tokenBal) + `,"totalEarned":` + itoa(tokenBal) + `,"totalWithdrawn":0,` + ci + `,
	   "currentContinuousDays":1,"totalCheckInDays":1,"lastCheckInDate":"2026-12-18",
	   "todayPotentialReward":{"dailyReward":100000,"milestoneReward":0,"totalReward":100000},
	   "monthlyCalendar":[{"date":"2026-12-18","checkedIn":false,"reward":null}]},
	 "dailyTasks":{"tasks":[` + tasksJSON + `]},
	 "tokenSummary":{"balance":` + itoa(tokenBal) + `,"totalEarned":` + itoa(tokenBal) + `,"totalWithdrawn":0}
	}}`
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// 全账号汇总 + 批量签到/领取/提现/兑换。
func TestInviteOverviewAndBatchOps(t *testing.T) {
	var mu sync.Mutex
	var doCalls []string
	var claimKeys []string
	var withdrawCalls []string
	var exchangeCalls int
	var exchangeTypes []string
	var exchangeAmounts []float64

	const taskOne = `{"taskKey":"interact_3min","taskName":"交互3分钟","threshold":180,"currentProgress":180,"completed":true,"rewarded":false,"rewardTokens":30000}`
	const taskDone = `{"taskKey":"recharge_100","taskName":"充值","threshold":10000,"currentProgress":10000,"completed":true,"rewarded":true,"rewardTokens":10000}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// 用 token 区分账号
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		uid := "1"
		if strings.Contains(tok, "two") {
			uid = "2"
		}
		switch r.URL.Path {
		case "/api/sys/checkin/welfare":
			if uid == "1" {
				w.Write([]byte(welfareFor("1", false, 200000, taskOne)))
			} else {
				w.Write([]byte(welfareFor("2", true, 0, taskDone)))
			}
		case "/api/sys/checkin/do":
			mu.Lock()
			doCalls = append(doCalls, uid)
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{"totalReward":100000}}`))
		case "/api/sys/checkin/task/claim":
			mu.Lock()
			claimKeys = append(claimKeys, uid+":"+r.URL.Query().Get("taskKey"))
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{"ok":true}}`))
		case "/api/sys/checkin/token/withdraw":
			mu.Lock()
			withdrawCalls = append(withdrawCalls, uid)
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{"ok":true}}`))
		case "/api/sys/user/exchange":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			exchangeCalls++
			if s, ok := in["exchangeType"].(string); ok {
				exchangeTypes = append(exchangeTypes, s)
			}
			if f, ok := in["exchangeAmount"].(float64); ok {
				exchangeAmounts = append(exchangeAmounts, f)
			}
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{}}`))
		case "/api/sys/user/invite/code":
			w.Write([]byte(`{"status":0,"result":{"inviteCode":"CODE` + uid + `","inviteUrl":"https://www.sophnet.com?code=CODE` + uid + `"}}`))
		case "/api/sys/user/invite/statistics/info":
			if uid == "1" {
				w.Write([]byte(`{"status":0,"result":{"totalInviteCount":5,"monthInviteCount":2,"rechargeCount":3,"currentInviteRewardAmount":12.5,"totalInviteRewardAmount":40}}`))
			} else {
				w.Write([]byte(`{"status":0,"result":{"totalInviteCount":0,"monthInviteCount":0,"rechargeCount":0,"currentInviteRewardAmount":0,"totalInviteRewardAmount":0}}`))
			}
		case "/api/sys/user/invite/list", "/api/sys/user/prepaid-card/list":
			w.Write([]byte(`{"status":0,"result":{"total":0,"list":[]}}`))
		case "/api/orgs/joined-org":
			w.Write([]byte(`{"status":0,"result":[{"id":"200001","uuid":"u1","name":"org"}]}`))
		case "/api/orgs/200001/projects":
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

	// 两个账号：token 里带标记用于区分（上游 mock 用 token 判断账号）
	importAcct := func(uid, tok string) {
		raw := `{"token":"` + tok + `","refreshToken":"rt","uid":"` + uid + `","org_id":"200001","project_id":"300001"}`
		if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
			t.Fatalf("import %s: %d %s", uid, rec.Code, rec.Body.String())
		}
	}
	importAcct("1", testJWT+"-one")
	importAcct("2", testJWT+"-two")

	// 1) 汇总
	rec := doPanel(t, p, http.MethodGet, "/panel/api/invite", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}
	var ov struct {
		Accounts []struct {
			UID            string  `json:"uid"`
			InviteCode     string  `json:"invite_code"`
			TotalInvite    int     `json:"total_invite_count"`
			CurrentReward  float64 `json:"current_reward_amount"`
			TokenBalance   int64   `json:"token_balance"`
			TodayCheckedIn bool    `json:"today_checked_in"`
			ClaimableTasks int     `json:"claimable_tasks"`
		} `json:"accounts"`
		Summary map[string]any `json:"summary"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatalf("json: %v", err)
	}
	if len(ov.Accounts) != 2 {
		t.Fatalf("accounts: %+v", ov.Accounts)
	}
	a1, a2 := ov.Accounts[0], ov.Accounts[1]
	if a1.UID != "1" || a1.TotalInvite != 5 || a1.CurrentReward != 12.5 || a1.TokenBalance != 200000 || a1.TodayCheckedIn || a1.ClaimableTasks != 1 {
		t.Errorf("acct1: %+v", a1)
	}
	if a2.UID != "2" || !a2.TodayCheckedIn || a2.ClaimableTasks != 0 || a2.TokenBalance != 0 {
		t.Errorf("acct2: %+v", a2)
	}
	if s := ov.Summary; s["total_invite_count"].(float64) != 5 || s["current_reward"].(float64) != 12.5 || s["today_checked"].(float64) != 1 {
		t.Errorf("summary: %+v", s)
	}

	// 2) 批量签到：只对未签到账号 1 调 do（异步任务 + 进度轮询）
	pv := doBatch(t, p, "/panel/api/checkin/do-all", "{}")
	if pv.Total != 2 || pv.Done != 2 || !pv.Finished {
		t.Fatalf("do-all progress: %+v", pv)
	}
	if len(doCalls) != 1 || doCalls[0] != "1" {
		t.Errorf("do calls = %v", doCalls)
	}

	// 3) 批量领取任务：只对账号 1 的 interact_3min
	pv = doBatch(t, p, "/panel/api/checkin/task/claim-all", "{}")
	if pv.Total != 2 || pv.Done != 2 {
		t.Fatalf("claim-all progress: %+v", pv)
	}
	if len(claimKeys) != 1 || claimKeys[0] != "1:interact_3min" {
		t.Errorf("claim keys = %v", claimKeys)
	}

	// 4) 批量提现：只对账号 1（有 token）
	pv = doBatch(t, p, "/panel/api/checkin/withdraw-all", "{}")
	if pv.Total != 2 || pv.Done != 2 {
		t.Fatalf("withdraw-all progress: %+v", pv)
	}
	if len(withdrawCalls) != 1 || withdrawCalls[0] != "1" {
		t.Errorf("withdraw calls = %v", withdrawCalls)
	}

	// 5) 批量兑换：只对账号 1（可兑换 12.5）
	pv = doBatch(t, p, "/panel/api/reward/exchange-all", `{"type":"balance"}`)
	if pv.Total != 2 || pv.Done != 2 {
		t.Fatalf("exchange-all progress: %+v", pv)
	}
	if exchangeCalls != 1 || len(exchangeTypes) != 1 || exchangeTypes[0] != "exchange-to-balance" || exchangeAmounts[0] != 12.5 {
		t.Errorf("exchange calls=%d types=%v amounts=%v", exchangeCalls, exchangeTypes, exchangeAmounts)
	}
}

// 全局邀请汇总缓存：第二次请求命中缓存不打上游；?refresh=1 强制刷新；写操作后缓存失效。
func TestInviteAllCache(t *testing.T) {
	var welfareCalls, codeCalls, statCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sys/checkin/welfare":
			welfareCalls++
			w.Write([]byte(welfareFor("1", false, 100000, "")))
		case "/api/sys/user/invite/code":
			codeCalls++
			w.Write([]byte(`{"status":0,"result":{"inviteCode":"C1","inviteUrl":"u"}}`))
		case "/api/sys/user/invite/statistics/info":
			statCalls++
			w.Write([]byte(`{"status":0,"result":{"totalInviteCount":1}}`))
		case "/api/sys/checkin/do":
			w.Write([]byte(`{"status":0,"result":{"totalReward":100000}}`))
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
	raw := `{"token":"` + testJWT + `","refreshToken":"rt","uid":"1","org_id":"1","project_id":"2"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %s", rec.Body.String())
	}

	var out struct {
		Cached bool `json:"cached"`
	}
	// 1) 首次：拉上游
	rec := doPanel(t, p, http.MethodGet, "/panel/api/invite", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Cached || welfareCalls != 1 || codeCalls != 1 || statCalls != 1 {
		t.Fatalf("first: cached=%v calls=%d/%d/%d", out.Cached, welfareCalls, codeCalls, statCalls)
	}
	// 2) 第二次：命中缓存，不再打上游
	rec = doPanel(t, p, http.MethodGet, "/panel/api/invite", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.Cached || welfareCalls != 1 || codeCalls != 1 || statCalls != 1 {
		t.Fatalf("second: cached=%v calls=%d/%d/%d", out.Cached, welfareCalls, codeCalls, statCalls)
	}
	// 3) refresh=1：强制刷新
	rec = doPanel(t, p, http.MethodGet, "/panel/api/invite?refresh=1", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Cached || welfareCalls != 2 || codeCalls != 2 || statCalls != 2 {
		t.Fatalf("refresh: cached=%v calls=%d/%d/%d", out.Cached, welfareCalls, codeCalls, statCalls)
	}
	// 4) 写操作（签到）后缓存失效：下次 GET 重新拉上游
	rec = doPanel(t, p, http.MethodPost, "/panel/api/accounts/1/checkin/do", "{}")
	if rec.Code != http.StatusOK {
		t.Fatalf("checkin do: %d %s", rec.Code, rec.Body.String())
	}
	rec = doPanel(t, p, http.MethodGet, "/panel/api/invite", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Cached || welfareCalls != 3 {
		t.Fatalf("after write: cached=%v welfare=%d", out.Cached, welfareCalls)
	}
}

// 余额看板 dashboard 缓存：第二次命中缓存不打上游；?refresh=1 强制；余额刷新（NoteBalance）后失效。
func TestDashboardCache(t *testing.T) {
	var boardCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/orgs/1/billing_board":
			boardCalls++
			w.Write([]byte(`{"status":0,"result":{"curMonthFee":12.5,"todayFee":1,"liveApiKeys":2}}`))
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
	raw := `{"token":"` + testJWT + `","refreshToken":"rt","uid":"1","org_id":"1","project_id":"2"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %s", rec.Body.String())
	}
	var out struct {
		Cached   bool             `json:"cached"`
		Accounts []map[string]any `json:"accounts"`
	}
	rec := doPanel(t, p, http.MethodGet, "/panel/api/dashboard", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Cached || boardCalls != 1 || len(out.Accounts) != 1 {
		t.Fatalf("first: cached=%v calls=%d accounts=%v", out.Cached, boardCalls, out.Accounts)
	}
	rec = doPanel(t, p, http.MethodGet, "/panel/api/dashboard", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if !out.Cached || boardCalls != 1 {
		t.Fatalf("second: cached=%v calls=%d", out.Cached, boardCalls)
	}
	rec = doPanel(t, p, http.MethodGet, "/panel/api/dashboard?refresh=1", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Cached || boardCalls != 2 {
		t.Fatalf("refresh: cached=%v calls=%d", out.Cached, boardCalls)
	}
	// 余额刷新（NoteBalance）后缓存失效
	p.NoteBalance("1", &sophnet.Balance{CurrentBalance: 10, BalanceThreshold: 10})
	rec = doPanel(t, p, http.MethodGet, "/panel/api/dashboard", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Cached || boardCalls != 3 {
		t.Fatalf("after balance: cached=%v calls=%d", out.Cached, boardCalls)
	}
}
