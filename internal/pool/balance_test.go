package pool

import (
	"testing"
	"time"
)

// SetBalanceDetail 的受限额度快照：内存读取 + 落盘（balances.json）后重新加载都保留。
func TestBalanceRestrictedPersistence(t *testing.T) {
	dir := t.TempDir()
	p := New(dir + "/state.json")
	p.SetBalanceDetail("u1", -19.44, 80.56)
	if q, ok := p.SophteamQuota("u1"); !ok || q != 80.56 {
		t.Fatalf("quota = %v ok=%v", q, ok)
	}
	if u, ok := p.BalanceUsable("u1"); !ok || u != -19.44 {
		t.Fatalf("usable = %v ok=%v", u, ok)
	}
	if err := p.SaveBalances(); err != nil {
		t.Fatalf("SaveBalances: %v", err)
	}
	p2 := New(dir + "/state.json")
	if q, ok := p2.SophteamQuota("u1"); !ok || q != 80.56 {
		t.Fatalf("reloaded quota = %v ok=%v", q, ok)
	}
	// 过期后视为未知
	lim := p2.Limits()
	lim.BalanceTTL = time.Millisecond
	p2.ApplyLimits(lim)
	time.Sleep(5 * time.Millisecond)
	if _, ok := p2.SophteamQuota("u1"); ok {
		t.Fatal("expired snapshot should not be known")
	}
}

// SetBalance（旧接口）仍可用，受限额度归零。
func TestSetBalanceCompat(t *testing.T) {
	p := New("")
	p.SetBalance("u1", 5)
	if u, ok := p.BalanceUsable("u1"); !ok || u != 5 {
		t.Fatalf("usable = %v ok=%v", u, ok)
	}
	if q, ok := p.SophteamQuota("u1"); !ok || q != 0 {
		t.Fatalf("quota = %v ok=%v", q, ok)
	}
}
