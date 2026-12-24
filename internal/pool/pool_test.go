package pool

import (
	"strings"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

func mk(uid string) *auth.Auth {
	return &auth.Auth{Data: auth.Data{UID: uid, Nickname: uid, Token: "tok-" + uid}}
}

func TestPickAndAcquire(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.Add(mk("b"))
	if p.Peek() == nil {
		t.Fatal("pick nil with healthy accounts")
	}
	if !p.Acquire("a") {
		t.Fatal("acquire a")
	}
	if !p.Acquire("a") {
		t.Fatal("acquire a second in-flight slot")
	}
	if !p.Acquire("a") {
		t.Fatal("acquire a third in-flight slot")
	}
	if p.Acquire("a") {
		t.Fatal("must respect MaxInFlight=3")
	}
	p.Release("a")
	if !p.Acquire("a") {
		t.Fatal("acquire after release")
	}
}

func TestSessionDeadDisablesAfterThreshold(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	for i := 0; i < SessionDeadThreshold()-1; i++ {
		if p.NoteSessionDead("a") {
			t.Fatalf("disabled too early at %d", i+1)
		}
	}
	if !p.NoteSessionDead("a") {
		t.Fatal("should disable at threshold")
	}
	st, ok := p.Status("a")
	if !ok || !st.Disabled {
		t.Fatalf("status = %+v", st)
	}
	if p.HasHealthy("") {
		t.Fatal("disabled account must not be healthy")
	}
	p.Enable("a")
	if !p.HasHealthy("") {
		t.Fatal("enable should restore health")
	}
}

func TestCooldowns(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.CooldownSoft("a", "429", 0)
	st, _ := p.Status("a")
	if !st.Cooling {
		t.Fatal("soft cooldown should mark cooling")
	}
	if p.Acquire("a") {
		t.Fatal("cooling account must not be acquirable")
	}
	p.ClearCooldown("a")
	if st, _ := p.Status("a"); st.Cooling {
		t.Fatal("clear cooldown failed")
	}
}

func TestAuthByUIDAndRemove(t *testing.T) {
	p := New("")
	a := mk("a")
	p.Add(a)
	if p.AuthByUID("a") != a {
		t.Fatal("AuthByUID mismatch")
	}
	if got, ok := p.Remove("a"); !ok || got != a {
		t.Fatal("remove failed")
	}
	if p.AuthByUID("a") != nil {
		t.Fatal("removed account still present")
	}
}

// PickAcquireExcluding 必须原子占用在途名额：达到 MaxInFlight 后不能再选出该账号。
func TestPickAcquireExcludingRespectsMaxInFlight(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	lim := p.Limits()
	lim.MaxInFlight = 1
	p.ApplyLimits(lim)
	a, ok := p.PickAcquireExcluding(nil)
	if !ok || a == nil || a.UID != "a" {
		t.Fatalf("first pick should succeed: %v %v", a, ok)
	}
	if a, ok := p.PickAcquireExcluding(nil); ok || a != nil {
		t.Fatalf("second pick should be blocked by MaxInFlight: %v", a)
	}
	p.Release("a")
	if _, ok := p.PickAcquireExcluding(nil); !ok {
		t.Fatal("pick after release should succeed")
	}
}

// 禁用/冷却账号不能进入选号池。
func TestPickSkipsDisabledAndCooling(t *testing.T) {
	p := New("")
	p.Add(mk("disabled"))
	p.Add(mk("cooling"))
	p.Add(mk("ok"))
	p.Disable("disabled", "manual")
	p.CooldownSoft("cooling", "429", time.Minute)
	for i := 0; i < 20; i++ {
		a, ok := p.PickAcquireExcluding(nil)
		if !ok || a == nil || a.UID != "ok" {
			t.Fatalf("picked %v ok=%v, want only ok", a, ok)
		}
		p.Release("ok")
	}
}

func TestStatePersistence(t *testing.T) {
	dir := t.TempDir()
	fp := dir + "/state.json"
	p := New(fp)
	p.Add(mk("a"))
	p.Disable("a", "manual")
	p2 := New(fp)
	p2.Add(mk("a"))
	st, ok := p2.Status("a")
	if !ok || !st.Disabled {
		t.Fatalf("state not persisted: %+v", st)
	}
	_ = time.Now()
}

// 优先消耗：只要优先账号可用就只选它；全部冷却/满在途后回落到普通账号；取消优先后恢复轮转。
func TestPriorityConsumedFirst(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.Add(mk("b"))
	if !p.SetPriority("b", true) {
		t.Fatal("set priority")
	}
	for i := 0; i < p.Limits().MaxInFlight; i++ {
		if a, ok := p.PickAcquireExcluding(nil); !ok || a.UID != "b" {
			t.Fatalf("pick %d: want b got %v", i, a)
		}
	}
	if a, ok := p.PickAcquireExcluding(nil); !ok || a.UID != "a" {
		t.Fatalf("priority full: want fallback a, got %v", a)
	}
	p.CooldownPlan("b")
	if st, _ := p.Status("b"); !st.Cooling {
		t.Fatal("b should be cooling")
	}
	if a, ok := p.PickAcquireExcluding(map[string]bool{"a": true}); ok {
		t.Fatalf("priority cooling + a tried: want none, got %v", a.UID)
	}
	p.Enable("b")
	if !p.SetPriority("b", false) {
		t.Fatal("unset priority")
	}
	if st, _ := p.Status("b"); st.Priority {
		t.Fatal("priority should be off")
	}
}

// 累计成功/失败与最近成功：只增不减，成功后连续错误清零但不影响累计；落盘后可恢复。
func TestLifetimeCounters(t *testing.T) {
	dir := t.TempDir()
	fp := dir + "/state.json"
	p := New(fp)
	p.Add(mk("u1"))
	p.NoteSuccess("u1")
	p.NoteError("u1")
	p.NoteSuccess("u1")
	st, _ := p.Status("u1")
	if st.SuccessTotal != 2 || st.FailTotal != 1 || st.LastSuccessAt == nil {
		t.Fatalf("counters = %+v", st)
	}
	p2 := New(fp)
	p2.Add(mk("u1"))
	p2.Add(mk("u2"))
	st2, _ := p2.Status("u1")
	if st2.SuccessTotal != 2 || st2.FailTotal != 1 || st2.LastSuccessAt == nil {
		t.Fatalf("reload counters = %+v", st2)
	}
	stU2, _ := p2.Status("u2")
	if stU2.SuccessTotal != 0 || stU2.FailTotal != 0 {
		t.Fatalf("u2 counters = %+v", stU2)
	}
}

// 禁用原因：Status.Reason 优先取 disabledWhy（而非冷却残留的 reason），且落盘后重启仍保留。
func TestDisableReasonAndPersistence(t *testing.T) {
	fp := t.TempDir() + "/state.json"
	p := New(fp)
	p.Add(mk("a"))
	p.CooldownSoft("a", "429 rate limit", time.Minute)
	p.Disable("a", "验活失败：HTTP 422：当前组织已被停用")
	st, _ := p.Status("a")
	if !st.Disabled || !strings.Contains(st.Reason, "当前组织已被停用") {
		t.Fatalf("status = %+v", st)
	}
	if st.Reason == "429 rate limit" {
		t.Fatalf("disabled reason shadowed by cooldown reason: %q", st.Reason)
	}
	p2 := New(fp)
	p2.Add(mk("a"))
	st2, _ := p2.Status("a")
	if !st2.Disabled || !strings.Contains(st2.Reason, "当前组织已被停用") {
		t.Fatalf("after reload status = %+v", st2)
	}
	p2.Enable("a")
	if st3, _ := p2.Status("a"); st3.Disabled || st3.Reason != "" {
		t.Fatalf("after enable status = %+v", st3)
	}
}
