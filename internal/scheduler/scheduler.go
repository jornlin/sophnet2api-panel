// Package scheduler SophNet 后台任务：周期刷新组织余额 + 拉取消耗/账单快照。
//
// SophNet 后台只需要：
//   - 余额刷新：按账号会话查 /api/orgs/{orgId}/balance（或 open-apis 余额），
//     低于阈值在面板告警；
//   - 用量拉取：/usages/detail（行级）与 /usages/billing（聚合），落本地快照。
//
// 刷新节奏由面板配置（周期性，互斥锁保证同一条链同一时刻只跑一轮）。
package scheduler

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// Config 调度器依赖与参数。
type Config struct {
	Pool     *pool.Pool
	Upstream *sophnet.Client

	// BalanceRefreshInterval > 0 时按它周期刷余额（0 = 不启动）。
	BalanceRefreshInterval time.Duration
	// UsageRefreshInterval > 0 时按它周期拉用量快照。
	UsageRefreshInterval time.Duration
	// BalancePace 余额刷新的节奏（并发 + 账号间间隔）。
	BalancePace Pace
	// OnBalance 余额刷新后的回调（面板 / 其他观察者）。
	OnBalance func(uid string, b *sophnet.Balance)
}

// Pace 刷新节奏。
type Pace struct {
	Concurrency int
	GapMin      time.Duration
	GapMax      time.Duration
}

// Normalize 兜底成保守形状（串行、1~2s）。
func (p Pace) Normalize() Pace {
	if p.Concurrency <= 0 {
		p.Concurrency = 1
	}
	if p.Concurrency > 8 {
		p.Concurrency = 8
	}
	if p.GapMin < 0 {
		p.GapMin = 0
	}
	if p.GapMax < p.GapMin {
		p.GapMax = p.GapMin
	}
	return p
}

// Gap 返回 [GapMin,GapMax] 里的一个随机等待（两值相等时固定）。
func (p Pace) Gap() time.Duration {
	p = p.Normalize()
	if p.GapMax == p.GapMin {
		return p.GapMin
	}
	span := p.GapMax - p.GapMin
	return p.GapMin + time.Duration(time.Now().UnixNano()%int64(span))
}

var (
	// ErrRoundBusy 上一轮还没跑完。
	ErrRoundBusy = errors.New("上一轮刷新还在跑，稍等几秒再试")
	// ErrNotFound 账号不存在。
	ErrNotFound = errors.New("账号不存在")
	// ErrDisabled 已禁用。
	ErrDisabled = errors.New("已禁用")
)

// Scheduler 后台任务驱动器。
type Scheduler struct {
	cfg    Config
	mu     sync.RWMutex
	wakeMu sync.Mutex
	wakeCh chan struct{}
	// refreshLock 余额刷新单飞（周期与面板手动刷新互斥）。
	refreshLock  sync.Mutex
	balanceEpoch atomic.Uint64
	// lastBalanceAt 记录最近一次余额刷新时刻（面板展示）。
	lastBalanceAt atomic.Int64
}

// New 构建。
func New(cfg Config) *Scheduler {
	return &Scheduler{cfg: cfg, wakeCh: make(chan struct{})}
}

func (s *Scheduler) wakeup() <-chan struct{} {
	s.wakeMu.Lock()
	defer s.wakeMu.Unlock()
	return s.wakeCh
}

func (s *Scheduler) broadcast() {
	s.wakeMu.Lock()
	old := s.wakeCh
	s.wakeCh = make(chan struct{})
	close(old)
	s.wakeMu.Unlock()
}

// ApplySchedule 热替换周期（面板保存配置后调用）。
func (s *Scheduler) ApplySchedule(balanceInterval, usageInterval time.Duration, pace Pace) {
	s.mu.Lock()
	changed := s.cfg.BalanceRefreshInterval != balanceInterval
	s.cfg.BalanceRefreshInterval = balanceInterval
	s.cfg.UsageRefreshInterval = usageInterval
	s.cfg.BalancePace = pace
	s.mu.Unlock()
	if changed {
		s.balanceEpoch.Add(1)
	}
	s.broadcast()
}

// Pace 读当前节奏。
func (s *Scheduler) Pace() Pace {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.BalancePace
}

// Status 返回排程状态。
type Status struct {
	BalanceIntervalSec int    `json:"balance_interval_sec,omitempty"`
	UsageIntervalSec   int    `json:"usage_interval_sec,omitempty"`
	BalanceNext        string `json:"balance_next,omitempty"`
	LastBalanceAt      string `json:"last_balance_at,omitempty"`
}

// Status 返回当前排程快照。
func (s *Scheduler) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := Status{
		BalanceIntervalSec: int(s.cfg.BalanceRefreshInterval / time.Second),
		UsageIntervalSec:   int(s.cfg.UsageRefreshInterval / time.Second),
	}
	if s.cfg.BalanceRefreshInterval > 0 {
		st.BalanceNext = time.Now().Add(s.cfg.BalanceRefreshInterval).Format(time.RFC3339)
	}
	if v := s.lastBalanceAt.Load(); v > 0 {
		st.LastBalanceAt = time.UnixMilli(v).Format(time.RFC3339)
	}
	return st
}

// Run 阻塞直到 ctx 取消：余额刷新循环 + 用量拉取循环。
func (s *Scheduler) Run(ctx context.Context) {
	go s.runLoop(ctx, func() time.Duration {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.cfg.BalanceRefreshInterval
	}, func() { s.RunBalanceRefresh() })
	go s.runLoop(ctx, func() time.Duration {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.cfg.UsageRefreshInterval
	}, func() { s.RunUsageRefresh() })
	<-ctx.Done()
}

func (s *Scheduler) runLoop(ctx context.Context, interval func() time.Duration, run func()) {
	for {
		d := interval()
		if d <= 0 {
			// 未启用：等待配置变更。
			select {
			case <-ctx.Done():
				return
			case <-s.wakeup():
			}
			continue
		}
		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.wakeup():
			timer.Stop()
			// 配置变更：重新计算间隔。
		case <-timer.C:
			run()
		}
	}
}

// CatchUp 启动补跑（周期较长时进程刚起可先刷一轮）。
func (s *Scheduler) CatchUp() {
	s.mu.RLock()
	en := s.cfg.BalanceRefreshInterval > 0
	s.mu.RUnlock()
	if en {
		go s.RunBalanceRefresh()
	}
	s.mu.RLock()
	uen := s.cfg.UsageRefreshInterval > 0
	s.mu.RUnlock()
	if uen {
		go s.RunUsageRefresh()
	}
}

// BalanceRun 一轮余额刷新结果。
type BalanceRun struct {
	Total     int   `json:"total"`
	OK        int   `json:"ok"`
	Failed    int   `json:"failed"`
	Alerts    int   `json:"alerts"`
	ElapsedMs int64 `json:"elapsed_ms"`
}

// RunBalanceRefresh 按当前节奏跑一轮全池余额刷新（串行/有限并发）。
func (s *Scheduler) RunBalanceRefresh() BalanceRun {
	return s.RunBalanceRefreshPaced(s.Pace())
}

// RunBalanceRefreshPaced 按指定节奏刷新全池余额。
func (s *Scheduler) RunBalanceRefreshPaced(pace Pace) BalanceRun {
	start := time.Now()
	pace = pace.Normalize()
	// 若上一轮还在跑，直接返回忙。
	if !s.refreshLock.TryLock() {
		return BalanceRun{ElapsedMs: time.Since(start).Milliseconds()}
	}
	defer s.refreshLock.Unlock()

	uidList := s.accountUIDs()
	run := BalanceRun{Total: len(uidList)}
	if len(uidList) == 0 {
		return run
	}
	sem := make(chan struct{}, pace.Concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, uid := range uidList {
		if i > 0 {
			time.Sleep(pace.Gap())
		}
		acct := s.cfg.Pool.AuthByUID(uid)
		if acct == nil {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(a *auth.Auth) {
			defer wg.Done()
			defer func() { <-sem }()
			ok, alert := s.refreshBalanceOne(a)
			mu.Lock()
			if ok {
				run.OK++
			} else {
				run.Failed++
			}
			if alert {
				run.Alerts++
			}
			mu.Unlock()
		}(acct)
	}
	wg.Wait()
	s.lastBalanceAt.Store(time.Now().UnixMilli())
	run.ElapsedMs = time.Since(start).Milliseconds()
	return run
}

func (s *Scheduler) refreshBalanceOne(a *auth.Auth) (ok bool, alert bool) {
	if a == nil {
		return false, false
	}
	if err := s.cfg.Upstream.EnsureContext(a); err != nil {
		return false, false
	}
	tok := a.TokenValue()
	if tok == "" {
		return false, false
	}
	b, err := s.cfg.Upstream.BalanceOf(tok, a.OrgID)
	if err != nil || b == nil {
		return false, false
	}
	if s.cfg.OnBalance != nil {
		s.cfg.OnBalance(a.UID, b)
	}
	// 预警：扣除信控后余额 ≤ 阈值。
	thresh := b.BalanceThreshold
	if thresh <= 0 {
		thresh = 0
	}
	usable := b.CurrentBalance - b.CreditLimit
	return true, usable <= thresh
}

// billingCache 最近的账单聚合行（按周期刷新缓存在内存，面板 /panel/api/billing 读它）。
var billingMu sync.Mutex
var billingRows []sophnet.BillingRow
var billingAt time.Time
var billingErr string

// RunUsageRefresh 拉一轮用量账单（open-apis /usages/billing，需要组织管理员 API Key）。
// 没有 API Key 的账号跳过（不报错）。
func (s *Scheduler) RunUsageRefresh() {
	now := time.Now()
	begin := now.AddDate(0, 0, -7).UTC().Format("2006-01-02T15:04:05.000Z")
	end := now.UTC().Format("2006-01-02T15:04:05.000Z")
	var rows []sophnet.BillingRow
	var lastErr error
	for _, st := range s.cfg.Pool.List() {
		a := s.cfg.Pool.AuthByUID(st.UID)
		if a == nil || a.APIKeyValue() == "" {
			continue
		}
		list, _, err := s.cfg.Upstream.OpenAPIBilling(a.APIKeyValue(), "day", begin, end, 0, 100)
		if err != nil {
			lastErr = err
			continue
		}
		rows = append(rows, list...)
	}
	billingMu.Lock()
	billingRows = rows
	billingAt = now
	if lastErr != nil {
		billingErr = lastErr.Error()
	} else {
		billingErr = ""
	}
	billingMu.Unlock()
}

// BillingSnapshot 返回最近一次拉取的账单快照。
func BillingSnapshot() (rows []sophnet.BillingRow, at time.Time, errMsg string) {
	billingMu.Lock()
	defer billingMu.Unlock()
	cp := make([]sophnet.BillingRow, len(billingRows))
	copy(cp, billingRows)
	return cp, billingAt, billingErr
}

// SetOnBalance 设置余额刷新回调（面板在构建后注入，用于把余额写入概览/余额视图）。
func (s *Scheduler) SetOnBalance(fn func(uid string, b *sophnet.Balance)) {
	s.mu.Lock()
	s.cfg.OnBalance = fn
	s.mu.Unlock()
}

// RunRefreshNow 面板「立即刷新」。
func (s *Scheduler) RunRefreshNow() BalanceRun {
	return s.RunBalanceRefresh()
}

func (s *Scheduler) accountUIDs() []string {
	if s.cfg.Pool == nil {
		return nil
	}
	list := s.cfg.Pool.List()
	uids := make([]string, 0, len(list))
	for _, st := range list {
		uids = append(uids, st.UID)
	}
	return uids
}
