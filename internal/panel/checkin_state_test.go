package panel

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 当天签到/提现/兑换进度的持久化与跨天清空。
func TestCheckinDailyPersistAndRollover(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "state.json")
	c := newCheckinDaily(fp)
	c.MarkCheckedIn("1")
	c.MarkWithdrawn("2")
	c.MarkExchanged("3")

	// 重新加载：当天状态保留
	c2 := newCheckinDaily(fp)
	if !c2.IsCheckedIn("1") {
		t.Fatal("checkedIn 1 should persist")
	}
	if !c2.IsWithdrawn("2") {
		t.Fatal("withdrawn 2 should persist")
	}
	if !c2.IsExchanged("3") {
		t.Fatal("exchanged 3 should persist")
	}

	// Observe：新 Token 入账清除 withdrawn；tokenEmpty 标记 withdrawn；签到清除 withdrawn
	// 有新奖励金清除 exchanged；无可兑换奖励金标记 exchanged。
	c2.Observe([]string{"4"}, []string{"2"}, []string{"5"}, []string{"3"}, []string{"6"})
	if !c2.IsCheckedIn("4") || !c2.IsCheckedIn("1") {
		t.Fatal("observe checkedIn failed")
	}
	if c2.IsWithdrawn("2") {
		t.Fatal("tokenPositive should clear withdrawn")
	}
	if !c2.IsWithdrawn("5") {
		t.Fatal("tokenEmpty should mark withdrawn")
	}
	if c2.IsExchanged("3") {
		t.Fatal("rewardPositive should clear exchanged")
	}
	if !c2.IsExchanged("6") {
		t.Fatal("rewardEmpty should mark exchanged")
	}
	c2.MarkCheckedIn("5")
	if c2.IsWithdrawn("5") {
		t.Fatal("MarkCheckedIn should clear withdrawn")
	}

	// 跨天清空
	c2.mu.Lock()
	c2.day = "2000-01-01"
	c2.mu.Unlock()
	if c2.IsCheckedIn("1") || c2.IsWithdrawn("2") || c2.IsExchanged("3") || c2.IsWithdrawn("5") {
		t.Fatal("state should reset on a new day")
	}
}

// 批量签到/提现：当天已签到、已提现（无新 Token）的账号直接跳过，不再打上游 welfare。
func TestBatchCheckinWithdrawSkipKnown(t *testing.T) {
	var mu sync.Mutex
	welfareCalls := map[string]int{}
	doCalls := map[string]int{}
	withdrawCalls := map[string]int{}

	const taskOne = `{"taskKey":"interact_3min","taskName":"交互3分钟","threshold":180,"currentProgress":180,"completed":true,"rewarded":false,"rewardTokens":30000}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		uid := "1"
		if strings.Contains(tok, "two") {
			uid = "2"
		}
		switch r.URL.Path {
		case "/api/sys/checkin/welfare":
			mu.Lock()
			welfareCalls[uid]++
			mu.Unlock()
			if uid == "1" {
				w.Write([]byte(welfareFor("1", false, 200000, taskOne)))
			} else {
				w.Write([]byte(welfareFor("2", true, 0, "")))
			}
		case "/api/sys/checkin/do":
			mu.Lock()
			doCalls[uid]++
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{"totalReward":100000}}`))
		case "/api/sys/checkin/token/withdraw":
			mu.Lock()
			withdrawCalls[uid]++
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{"ok":true}}`))
		case "/api/sys/user/invite/code":
			w.Write([]byte(`{"status":0,"result":{"inviteCode":"C` + uid + `","inviteUrl":"u"}}`))
		case "/api/sys/user/invite/statistics/info":
			w.Write([]byte(`{"status":0,"result":{"totalInviteCount":0}}`))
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
	accts := pool.New(filepath.Join(dir, "state.json"))
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, StateFile: filepath.Join(dir, "state.json"), Version: "test"})
	importAcct := func(uid, tok string) {
		raw := `{"token":"` + tok + `","refreshToken":"rt","uid":"` + uid + `","org_id":"200001","project_id":"300001"}`
		if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
			t.Fatalf("import %s: %d %s", uid, rec.Code, rec.Body.String())
		}
	}
	importAcct("1", testJWT+"-one")
	importAcct("2", testJWT+"-two")

	// 拉一次邀请汇总：2 已签到 + 0 Token；1 未签到 + 有 Token。
	if rec := doPanel(t, p, http.MethodGet, "/panel/api/invite", ""); rec.Code != http.StatusOK {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}
	snapshot := func() (w, d, wd map[string]int) {
		mu.Lock()
		defer mu.Unlock()
		cp := func(m map[string]int) map[string]int {
			o := map[string]int{}
			for k, v := range m {
				o[k] = v
			}
			return o
		}
		return cp(welfareCalls), cp(doCalls), cp(withdrawCalls)
	}
	reset := func() {
		mu.Lock()
		welfareCalls, doCalls, withdrawCalls = map[string]int{}, map[string]int{}, map[string]int{}
		mu.Unlock()
	}

	// 第一次批量签到：账号 2 已知签到 → 直接跳过，不打 welfare；只处理账号 1。
	reset()
	pv := doBatch(t, p, "/panel/api/checkin/do-all", "{}")
	if pv.Total != 2 || pv.Done != 2 || pv.Skipped != 1 {
		t.Fatalf("do-all first: %+v", pv)
	}
	w, d, _ := snapshot()
	if w["1"] != 1 || w["2"] != 0 || d["1"] != 1 || d["2"] != 0 {
		t.Errorf("do-all first calls: welfare=%v do=%v", w, d)
	}

	// 第二次批量签到：两个账号都已签到 → 全部跳过，0 次上游调用。
	reset()
	pv = doBatch(t, p, "/panel/api/checkin/do-all", "{}")
	if pv.Skipped != 2 || pv.OK != 0 || pv.Failed != 0 {
		t.Fatalf("do-all second: %+v", pv)
	}
	w, d, _ = snapshot()
	if w["1"] != 0 || w["2"] != 0 || d["1"] != 0 || d["2"] != 0 {
		t.Errorf("do-all second should skip all: welfare=%v do=%v", w, d)
	}

	// 批量提现：账号 2 已知无 Token → 跳过不打 welfare；只处理账号 1。
	reset()
	pv = doBatch(t, p, "/panel/api/checkin/withdraw-all", "{}")
	if pv.Skipped != 1 || pv.OK != 1 || pv.Failed != 0 {
		t.Fatalf("withdraw first: %+v", pv)
	}
	w, _, wd := snapshot()
	if w["1"] != 1 || w["2"] != 0 || wd["1"] != 1 || wd["2"] != 0 {
		t.Errorf("withdraw first calls: welfare=%v withdraw=%v", w, wd)
	}

	// 再次批量提现：已提现/无 Token → 全部跳过，0 次上游调用。
	reset()
	pv = doBatch(t, p, "/panel/api/checkin/withdraw-all", "{}")
	if pv.Skipped != 2 || pv.OK != 0 || pv.Failed != 0 {
		t.Fatalf("withdraw second: %+v", pv)
	}
	w, _, wd = snapshot()
	if w["1"] != 0 || w["2"] != 0 || wd["1"] != 0 || wd["2"] != 0 {
		t.Errorf("withdraw second should skip all: welfare=%v withdraw=%v", w, wd)
	}

	// 批量兑换：两个账号邀请汇总都无奖励金（观测时已标记）→ 全部跳过，0 次上游调用。
	reset()
	pv = doBatch(t, p, "/panel/api/reward/exchange-all", `{"type":"balance"}`)
	if pv.Skipped != 2 || pv.OK != 0 || pv.Failed != 0 {
		t.Fatalf("exchange should skip all: %+v", pv)
	}
	w, _, _ = snapshot()
	if w["1"] != 0 || w["2"] != 0 {
		t.Errorf("exchange should skip all without welfare: welfare=%v", w)
	}
}

// 批量奖励金兑换：有可兑换奖励金的账号正常兑换，今日已兑换后重复执行直接跳过（不打上游统计接口）。
func TestBatchRewardExchangeSkip(t *testing.T) {
	var mu sync.Mutex
	statsCalls := 0
	exchangeCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/sys/user/invite/statistics/info":
			mu.Lock()
			statsCalls++
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{"totalInviteCount":0,"currentInviteRewardAmount":12.5}}`))
		case "/api/sys/user/exchange":
			mu.Lock()
			exchangeCalls++
			mu.Unlock()
			w.Write([]byte(`{"status":0,"result":{}}`))
		case "/api/sys/checkin/welfare":
			w.Write([]byte(welfareFor("1", true, 0, "")))
		case "/api/sys/user/invite/code":
			w.Write([]byte(`{"status":0,"result":{"inviteCode":"C1","inviteUrl":"u"}}`))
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
	accts := pool.New(filepath.Join(dir, "state.json"))
	up := sophnet.New()
	up.SetHosts("", "", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: dir, StateFile: filepath.Join(dir, "state.json"), Version: "test"})
	raw := `{"token":"` + testJWT + `","refreshToken":"rt","uid":"1","org_id":"200001","project_id":"300001"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}

	// 汇总观察到有奖励金 → 不标记 exchanged（不跳过）。
	if rec := doPanel(t, p, http.MethodGet, "/panel/api/invite", ""); rec.Code != http.StatusOK {
		t.Fatalf("invite: %d %s", rec.Code, rec.Body.String())
	}

	// 第一次兑换：执行一次兑换，结果记录。
	resetCalls := func() {
		mu.Lock()
		statsCalls, exchangeCalls = 0, 0
		mu.Unlock()
	}
	resetCalls()
	pv := doBatch(t, p, "/panel/api/reward/exchange-all", `{"type":"balance"}`)
	if pv.Skipped != 0 || pv.OK != 1 || pv.Failed != 0 {
		t.Fatalf("exchange first: %+v", pv)
	}
	mu.Lock()
	gotStats, gotExchange := statsCalls, exchangeCalls
	mu.Unlock()
	if gotStats != 1 || gotExchange != 1 {
		t.Errorf("exchange first calls: stats=%d exchange=%d, want 1/1", gotStats, gotExchange)
	}

	// 第二次兑换：已兑换 → 直接跳过，不调统计 / 兑换接口。
	resetCalls()
	pv = doBatch(t, p, "/panel/api/reward/exchange-all", `{"type":"balance"}`)
	if pv.Skipped != 1 || pv.OK != 0 || pv.Failed != 0 {
		t.Fatalf("exchange second: %+v", pv)
	}
	mu.Lock()
	gotStats, gotExchange = statsCalls, exchangeCalls
	mu.Unlock()
	if gotStats != 0 || gotExchange != 0 {
		t.Errorf("exchange second should skip all: stats=%d exchange=%d, want 0/0", gotStats, gotExchange)
	}
}
