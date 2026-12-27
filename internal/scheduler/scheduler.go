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
	// BalancePace 余额刷新的节奏（并发 + 账号间间隔）。
	BalancePace Pace
	// OnBalance 余额刷新后的回调（面板 / 其他观察者）。
	OnBalance func(uid string, b *sophnet.Balance)
	// OnBalanceDone 一轮全池余额刷新结束后的回调（面板用它在轮次结束后统一失效缓存）。
	OnBalanceDone func()
}

// Pace 刷新节奏。
type Pace struct {
	Concurrency int
	GapMin      time.Duration
	GapMax      time.Duration
}

// Normalize 兜底成保守形状（串行、无停顿；默认节奏由配置给出 1 并发、1~2s 间隔）。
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

// Scheduler 后台任务驱动器。
type Scheduler struct {
	cfg    Config
	mu     sync.RWMutex
	wakeMu sync.Mutex
	wakeCh chan struct{}
	// refreshLock 余额刷新单飞（周期与面板手动刷新互斥）。
	refreshLock sync.Mutex
	// lastBalanceAt 记录最近一次余额刷新时刻（面板展示）。
	lastBalanceAt atomic.Int64
	// nextBalanceAt 下一次周期刷新时刻（毫秒；0 = 未排程/正在刷新）。
	nextBalanceAt atomic.Int64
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
func (s *Scheduler) ApplySchedule(balanceInterval time.Duration, pace Pace) {
	s.mu.Lock()
	s.cfg.BalanceRefreshInterval = balanceInterval
	s.cfg.BalancePace = pace
	s.mu.Unlock()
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
	BalanceNext        string `json:"balance_next,omitempty"`
	LastBalanceAt      string `json:"last_balance_at,omitempty"`
}

// Status 返回当前排程快照。
func (s *Scheduler) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := Status{
		BalanceIntervalSec: int(s.cfg.BalanceRefreshInterval / time.Second),
	}
	if v := s.nextBalanceAt.Load(); v > 0 {
		st.BalanceNext = time.UnixMilli(v).Format(time.RFC3339)
	}
	if v := s.lastBalanceAt.Load(); v > 0 {
		st.LastBalanceAt = time.UnixMilli(v).Format(time.RFC3339)
	}
	return st
}

// Run 阻塞直到 ctx 取消：余额刷新循环。
func (s *Scheduler) Run(ctx context.Context) {
	go s.runLoop(ctx, func() time.Duration {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.cfg.BalanceRefreshInterval
	}, func() { s.RunBalanceRefresh() })
	<-ctx.Done()
}

func (s *Scheduler) runLoop(ctx context.Context, interval func() time.Duration, run func()) {
	for {
		d := interval()
		if d <= 0 {
			// 未启用：等待配置变更。
			s.nextBalanceAt.Store(0)
			select {
			case <-ctx.Done():
				return
			case <-s.wakeup():
			}
			continue
		}
		timer := time.NewTimer(d)
		s.nextBalanceAt.Store(time.Now().Add(d).UnixMilli())
		select {
		case <-ctx.Done():
			timer.Stop()
			s.nextBalanceAt.Store(0)
			return
		case <-s.wakeup():
			timer.Stop()
			// 配置变更：重新计算间隔。
		case <-timer.C:
			// 开始新一轮刷新；下一轮时间等本轮结束后重新排程。
			s.nextBalanceAt.Store(0)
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
// 节奏语义：concurrency 个 worker 并发，每个 worker 在每次请求前等待 [GapMin,GapMax]；
// 因此全局请求间隔≈gap/concurrency。此前的实现把 sleep 放在获取信号量之前，
// 导致无论并发数设多少都退化成串行，一轮总耗时被 98×1~2s 的全局停顿钉死。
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
	for _, uid := range uidList {
		acct := s.cfg.Pool.AuthByUID(uid)
		if acct == nil {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(a *auth.Auth) {
			defer wg.Done()
			defer func() { <-sem }()
			if d := pace.Gap(); d > 0 {
				time.Sleep(d)
			}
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
	if s.cfg.Pool != nil {
		_ = s.cfg.Pool.SaveBalances()
	}
	s.lastBalanceAt.Store(time.Now().UnixMilli())
	s.balanceDone()
	run.ElapsedMs = time.Since(start).Milliseconds()
	return run
}

// balanceDone 一轮全池余额刷新结束后通知观察者（面板统一失效缓存）。
func (s *Scheduler) balanceDone() {
	s.mu.RLock()
	fn := s.cfg.OnBalanceDone
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (s *Scheduler) refreshBalanceOne(a *auth.Auth) (ok bool, alert bool) {
	if a == nil {
		return false, false
	}
	if err := s.cfg.Upstream.EnsureContext(a); err != nil {
		if s.cfg.Pool != nil {
			s.cfg.Pool.SetLastError(a.UID, err.Error())
		}
		return false, false
	}
	tok := a.TokenValue()
	if tok == "" {
		return false, false
	}
	b, err := s.cfg.Upstream.BalanceOf(tok, a.OrgID)
	if err != nil || b == nil {
		if s.cfg.Pool != nil {
			if err != nil {
				s.cfg.Pool.SetLastError(a.UID, err.Error())
			} else {
				s.cfg.Pool.SetLastError(a.UID, "拉取余额失败")
			}
		}
		return false, false
	}
	if s.cfg.Pool != nil {
		s.cfg.Pool.SetLastError(a.UID, "")
	}
	if s.cfg.OnBalance != nil {
		s.cfg.OnBalance(a.UID, b)
	}
	// 预警：API 可用余额（上游 currentBalance 扣除不可用于 API 的信控额度）低于阈值。
	// 上游 currentBalance = 充值 + 赠送 + 信控额度 − 欠费；但只有 creditLimitScope=ALL
	// 且未锁定的信控才能用于普通 API Key，SOPHTEAM/SOPHTEAM_CODE 仅限 SophTeam（会 402）。
	thresh := b.BalanceThreshold
	if thresh <= 0 {
		thresh = 0
	}
	usable := b.APIUsableBalance()
	return true, usable < thresh
}

// SetOnBalance 设置余额刷新回调（面板在构建后注入，用于把余额写入概览/余额视图）。
func (s *Scheduler) SetOnBalance(fn func(uid string, b *sophnet.Balance)) {
	s.mu.Lock()
	s.cfg.OnBalance = fn
	s.mu.Unlock()
}

// SetOnBalanceDone 设置一轮全池余额刷新结束后的回调。
func (s *Scheduler) SetOnBalanceDone(fn func()) {
	s.mu.Lock()
	s.cfg.OnBalanceDone = fn
	s.mu.Unlock()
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
