package pool

import (
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

func setStrategy(t *testing.T, p *Pool, strategy string, guard bool, ttl time.Duration) {
	t.Helper()
	lim := p.Limits()
	lim.SelectionStrategy = strategy
	lim.SkipEmptyBalance = guard
	lim.BalanceTTL = ttl
	p.ApplyLimits(lim)
}

// 余额最少优先：空闲账号里选可用余额最小的正数账号；余额最多优先反之。
func TestSelectionBalanceStrategies(t *testing.T) {
	p := New("")
	for _, uid := range []string{"low", "mid", "high", "unknown"} {
		p.Add(mk(uid))
	}
	p.SetBalance("low", 0.5)
	p.SetBalance("mid", 10)
	p.SetBalance("high", 999)

	setStrategy(t, p, StrategyBalanceLow, true, time.Minute)
	for i := 0; i < 3; i++ {
		a, ok := p.PickAcquireExcluding(nil)
		if !ok || a.UID != "low" {
			t.Fatalf("balance_low pick = %v ok=%v, want low", a, ok)
		}
		p.Release("low")
	}

	setStrategy(t, p, StrategyBalanceHigh, true, time.Minute)
	for i := 0; i < 3; i++ {
		a, ok := p.PickAcquireExcluding(nil)
		if !ok || a.UID != "high" {
			t.Fatalf("balance_high pick = %v ok=%v, want high", a, ok)
		}
		p.Release("high")
	}

	// 未知余额排在已知余额之后（排除已知的之后才轮到 unknown）。
	setStrategy(t, p, StrategyBalanceLow, true, time.Minute)
	tried := map[string]bool{"low": true, "mid": true, "high": true}
	a, ok := p.PickAcquireExcluding(tried)
	if !ok || a.UID != "unknown" {
		t.Fatalf("unknown fallback pick = %v ok=%v", a, ok)
	}
}

// 余额保护：已知 <=0 的账号不参与选号；全部被过滤时回退不过滤（交给上游裁决）。
func TestSelectionBalanceGuard(t *testing.T) {
	p := New("")
	for _, uid := range []string{"empty", "zero", "ok"} {
		p.Add(mk(uid))
	}
	p.SetBalance("empty", -3)
	p.SetBalance("zero", 0)
	p.SetBalance("ok", 2)

	setStrategy(t, p, StrategyLRU, true, time.Minute)
	for i := 0; i < 3; i++ {
		a, ok := p.PickAcquireExcluding(nil)
		if !ok || a.UID != "ok" {
			t.Fatalf("guard pick = %v ok=%v, want ok", a, ok)
		}
		p.Release("ok")
	}

	// 关闭保护 → 负余额账号也能被选到（受 tried 控制可区分）。
	setStrategy(t, p, StrategyLRU, false, time.Minute)
	tried := map[string]bool{"ok": true}
	a, ok := p.PickAcquireExcluding(tried)
	if !ok || a.UID == "ok" {
		t.Fatalf("unguarded pick = %v ok=%v", a, ok)
	}

	// 全部已知为空 → 回退不过滤，至少能选出账号。
	p2 := New("")
	p2.Add(mk("a"))
	p2.SetBalance("a", -1)
	setStrategy(t, p2, StrategyLRU, true, time.Minute)
	a2, ok := p2.PickAcquireExcluding(nil)
	if !ok || a2 == nil || a2.UID != "a" {
		t.Fatalf("fallback pick = %v ok=%v", a2, ok)
	}
}

// 快照超过 TTL 视为未知：不参与保护、不参与余额排序。
func TestSelectionBalanceTTL(t *testing.T) {
	p := New("")
	p.Add(mk("stale"))
	p.Add(mk("fresh"))
	p.SetBalance("stale", -5)
	p.SetBalance("fresh", 10)
	setStrategy(t, p, StrategyBalanceLow, true, 20*time.Millisecond)
	time.Sleep(30 * time.Millisecond)
	// stale 过期 → 不再被保护排除；fresh 也过期 → 都视为未知，只靠 LRU 选。重新写 fresh 让其新鲜。
	p.SetBalance("fresh", 10)
	// 现在 fresh 已知(10)，stale 未知：balance_low 已知优先 → 选 fresh。
	a, ok := p.PickAcquireExcluding(nil)
	if !ok || a.UID != "fresh" {
		t.Fatalf("ttl pick = %v ok=%v, want fresh", a, ok)
	}
	if _, known := p.BalanceUsable("stale"); known {
		t.Fatal("stale balance should be expired")
	}
}

// 优先账号已知余额 <=0 时不算「可用优先账号」，不会抢占普通账号的会话粘性。
func TestAvailablePriorityRespectsBalanceGuard(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{Data: auth.Data{UID: "prio", Token: "tok-prio", APIKey: "scak-prio"}})
	p.Add(mk("normal"))
	p.SetPriority("prio", true)
	p.SetBalance("prio", -1)
	setStrategy(t, p, StrategyLRU, true, time.Minute)
	if p.HasAvailablePriorityFor(nil, "", nil) {
		t.Fatal("zero-balance priority account must not count as available")
	}
	p.SetBalance("prio", 5)
	if !p.HasAvailablePriorityFor(nil, "", nil) {
		t.Fatal("positive-balance priority account should count as available")
	}
}

// 余额快照持久化：SaveBalances 落盘，新池加载后仍可读取。
func TestBalancesPersistence(t *testing.T) {
	fp := t.TempDir() + "/state.json"
	p := New(fp)
	p.SetBalance("a", 12.5)
	p.SetBalance("b", -0.03)
	if err := p.SaveBalances(); err != nil {
		t.Fatalf("save: %v", err)
	}
	p2 := New(fp)
	if v, ok := p2.BalanceUsable("a"); !ok || v != 12.5 {
		t.Fatalf("a = %v %v", v, ok)
	}
	if v, ok := p2.BalanceUsable("b"); !ok || v != -0.03 {
		t.Fatalf("b = %v %v", v, ok)
	}
}
