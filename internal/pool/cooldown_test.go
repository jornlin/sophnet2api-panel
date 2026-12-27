package pool

import (
	"os"
	"testing"
	"time"
)

// 软冷却（429）按阶梯递增：15s→30s→1m→…→12h，成功后清零。
func TestCooldownSoftLadder(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	want := []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 3 * time.Minute, 5 * time.Minute}
	for i, w := range want {
		before := time.Now()
		p.CooldownSoft("a", "429 rate limit", 0)
		st, _ := p.Status("a")
		got := st.Until.Sub(before)
		if got < w-2*time.Second || got > w+2*time.Second {
			t.Fatalf("step %d: cooldown = %v, want ~%v", i, got, w)
		}
		if st.CooldownLevel != i+1 {
			t.Fatalf("step %d: level = %d, want %d", i, st.CooldownLevel, i+1)
		}
	}
	// 成功清零档位，下次冷却从 15s 重新开始
	p.NoteSuccess("a")
	if st, _ := p.Status("a"); st.CooldownLevel != 0 || st.Cooling {
		t.Fatalf("after success: %+v", st)
	}
	p.CooldownSoft("a", "429 rate limit", 0)
	if st, _ := p.Status("a"); st.Until.Sub(time.Now()) > 20*time.Second {
		t.Fatalf("ladder not reset after success: until=%v", st.Until)
	}
}

// 计划额度（402）按阶梯递增：1m→3m→5m→…→12h；超长 Retry-After 期间仍受阶梯上限约束。
func TestCooldownPlanLadder(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	want := []time.Duration{time.Minute, 3 * time.Minute, 5 * time.Minute, 10 * time.Minute}
	for i, w := range want {
		before := time.Now()
		p.CooldownPlan("a")
		st, _ := p.Status("a")
		got := st.Until.Sub(before)
		if got < w-2*time.Second || got > w+2*time.Second {
			t.Fatalf("step %d: plan cooldown = %v, want ~%v", i, got, w)
		}
	}
	// 一路加到最后 -> 封顶 12h
	for i := 0; i < 20; i++ {
		p.CooldownPlan("a")
	}
	st, _ := p.Status("a")
	if d := st.Until.Sub(time.Now()); d < 12*time.Hour-2*time.Second || d > 12*time.Hour+2*time.Second {
		t.Fatalf("plan cap = %v, want ~12h", d)
	}
}

// 软冷却阶梯也封顶 12h（SoftCooldownMax=2h 默认上限仍生效，不超配置值）。
func TestCooldownSoftRespectsRetryAfterAndMax(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.CooldownSoft("a", "429", 5*time.Second)
	st, _ := p.Status("a")
	if d := st.Until.Sub(time.Now()); d < 5*time.Second || d > 20*time.Second {
		t.Fatalf("retry-after honored: %v", d)
	}
	for i := 0; i < 30; i++ {
		p.CooldownSoft("a", "429", 0)
	}
	st, _ = p.Status("a")
	if d := st.Until.Sub(time.Now()); d > 2*time.Hour+2*time.Second {
		t.Fatalf("soft max = %v, want <= 2h", d)
	}
}

// 冷却中已过探测窗口的账号：没有健康候选时会被选中做一次半开试探；成功后 NoteSuccess 恢复。
func TestHalfOpenProbeRecoversAccount(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	// 模拟一次长冷却：15 分钟前开始、5 分钟后结束（剩余 5 分钟）
	p.mu.Lock()
	e := p.byUID["a"]
	e.until = time.Now().Add(5 * time.Minute)
	e.cdStart = time.Now().Add(-15 * time.Minute)
	e.cdKind, e.cdLevel = "plan", 2
	p.mu.Unlock()
	if _, ok := p.PickAcquireExcluding(nil); !ok {
		t.Fatal("half-open probe should select the cooling account after probe window")
	}
	p.Release("a")
	// 模拟探测成功
	p.NoteSuccess("a")
	st, _ := p.Status("a")
	if st.Cooling || st.CooldownLevel != 0 {
		t.Fatalf("after probe success: %+v", st)
	}
	// 探测试失败：冷却仍在，且档位递增
	p.mu.Lock()
	e = p.byUID["a"]
	e.until = time.Now().Add(5 * time.Minute)
	e.cdStart = time.Now().Add(-15 * time.Minute)
	e.cdKind, e.cdLevel = "plan", 2
	p.mu.Unlock()
	p.CooldownPlan("a")
	st, _ = p.Status("a")
	if st.CooldownLevel != 3 {
		t.Fatalf("probe failure should advance ladder: level=%d", st.CooldownLevel)
	}
}

// 刚进入冷却（未过探测窗口）的账号不会被半开探测放出来。
func TestHalfOpenProbeWindow(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.CooldownPlan("a") // 刚进入 1m 冷却
	if _, ok := p.PickAcquireExcluding(nil); ok {
		t.Fatal("just-cooled account must not be probed immediately")
	}
	// 把起始时间调到 40 秒前（> min(1m/2,2m)=30s）→ 进入探测窗口
	p.mu.Lock()
	e := p.byUID["a"]
	e.cdStart = time.Now().Add(-40 * time.Second)
	e.until = time.Now().Add(20 * time.Second)
	p.mu.Unlock()
	if _, ok := p.PickAcquireExcluding(nil); !ok {
		t.Fatal("account past probe window should be selectable")
	}
}

// 冷却开始时间 cdStart 落盘：重启后仍在冷却的账号保留半开探测窗口起点；
// 旧状态文件没有 cd_start 时从加载时刻起算，避免重启后永远无法半开探测。
func TestCooldownStartPersistsAndLegacyFallback(t *testing.T) {
	dir := t.TempDir()
	fp := dir + "/state.json"
	p := New(fp)
	p.Add(mk("a"))
	p.CooldownPlan("a")
	before := time.Now()
	p2 := New(fp)
	p2.mu.RLock()
	e := p2.byUID["a"]
	start := e.cdStart
	p2.mu.RUnlock()
	if e == nil || start.Before(before.Add(-2*time.Second)) || start.After(time.Now().Add(2*time.Second)) {
		t.Fatalf("cdStart should persist across reload, got %v", start)
	}

	// 旧状态文件（无 cd_start）：until 仍在未来 → 加载时补 cdStart ≈ now。
	legacy := `{"accounts":{"b":{"until":"` + time.Now().Add(time.Hour).Format(time.RFC3339Nano) + `","cd_level":1,"cd_kind":"plan"}}}`
	if err := os.WriteFile(fp, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	p3 := New(fp)
	p3.mu.RLock()
	eb := p3.byUID["b"]
	now := time.Now()
	p3.mu.RUnlock()
	if eb == nil || eb.cdStart.IsZero() || now.Sub(eb.cdStart) > 5*time.Second {
		t.Fatalf("legacy state should backfill cdStart, got %v", eb)
	}
}

// 启用账号清空禁用原因、冷却与最近错误；成功请求清空 lastErrorAt。
func TestEnableAndSuccessClearLastError(t *testing.T) {
	p := New("")
	p.Add(mk("a"))
	p.SetLastError("a", "该账号没有可用组织")
	p.Disable("a", "面板手动禁用")
	if st, _ := p.Status("a"); st.LastError == "" {
		t.Fatal("lastError should be recorded")
	}
	p.Enable("a")
	if st, _ := p.Status("a"); st.Disabled || st.LastError != "" || st.LastErrorAt != "" {
		t.Fatalf("Enable should clear disabled/lastError: %+v", st)
	}
	p.SetLastError("a", "err")
	p.NoteSuccess("a")
	if st, _ := p.Status("a"); st.LastError != "" || st.LastErrorAt != "" {
		t.Fatalf("NoteSuccess should clear lastError/lastErrorAt: %+v", st)
	}
}
