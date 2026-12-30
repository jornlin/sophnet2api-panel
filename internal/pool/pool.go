// Package pool 账号/Key 池：内存索引 + 冷却/禁用/在途状态机 + state.json 持久化。
//
// SophNet 语义：
//   - 池中每个单位是一个「凭证」（账号会话 token 或账户 API Key），等价、可多把并行；
//   - 没有「续期换号」配合积分轮转——失效（401/20012）就隔离摘除，冷却后可恢复；
//   - 额度是组织级共享（不是每单位独立积分），所以不做「快过期优先/每日优先」选号；
//   - 选择策略：可用的凭证里（允许 realm 与 tried 过滤）按「优先消耗 → 有 API Key → 在途少 → 最近少用 → 随机」选择。
package pool

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/safefile"
)

// Status 单个账号/Key 对外暴露的状态（脱敏，不含 token）。
type Status struct {
	UID         string    `json:"uid"`
	Nickname    string    `json:"nickname,omitempty"`
	Phone       string    `json:"phone,omitempty"`
	Email       string    `json:"email,omitempty"`
	OrgID       string    `json:"org_id,omitempty"`
	ProjectID   string    `json:"project_id,omitempty"`
	HasAPIKey   bool      `json:"has_api_key,omitempty"`
	Realm       string    `json:"realm,omitempty"`
	Cooling     bool      `json:"cooling"`
	Until       time.Time `json:"until,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	Disabled    bool      `json:"disabled"`
	Priority    bool      `json:"priority,omitempty"`
	ErrCount    int       `json:"err_count,omitempty"`
	Degraded    int       `json:"degrade_count,omitempty"`
	InFlight    int       `json:"in_flight,omitempty"`
	SessionDead int       `json:"session_dead_fails,omitempty"`
	LastUsedAt  string    `json:"last_used_at,omitempty"`
	LastErrorAt string    `json:"last_error_at,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	// SuccessTotal / FailTotal 累计成功 / 失败尝试次数（自记录起，落盘保留）。
	// 与 ErrCount（连续错误熔断计数）不同：那是有状态、成功后清零的；这两个是只增不减的观测值。
	SuccessTotal  int64      `json:"success_count"`
	FailTotal     int64      `json:"fail_total"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	// ModelsCount / ModelsAt：账号可用模型数（来自上游 /v1/models 能力探测）与探测时间。
	ModelsCount int    `json:"models_count,omitempty"`
	ModelsAt    string `json:"models_at,omitempty"`
	// CooldownLevel 连续冷却阶梯档位（1 = 15s，逐级递增）；成功后清零。
	CooldownLevel int `json:"cooldown_level,omitempty"`
}

type entry struct {
	a            *auth.Auth
	disabled     bool
	disabledWhy  string
	priority     bool
	successTotal int64
	failTotal    int64
	lastSuccess  time.Time
	until        time.Time
	reason       string
	errCount     int
	degradeCount int
	sessionDead  int
	inFlight     int
	lastUsed     time.Time
	lastError    string
	lastErrorAt  time.Time
	// cdLevel 连续冷却阶梯档位（0 = 未处于冷却阶梯）；cdKind 冷却类型（plan/soft/breaker/degrade）；
	// 同一类冷却连续触发时按阶梯逐级退避（15s→30s→1m→…→12h），成功请求后清零。
	cdLevel int
	cdKind  string
	// cdStart 本次冷却开始时间（用于半开探测窗口判定）。
	cdStart time.Time
}

// 选号策略（pool.selection_strategy）。
const (
	// StrategyLRU 最久未使用（默认）：在途最少 → 最久未用 → 随机，均衡轮转。
	StrategyLRU = "lru"
	// StrategyBalanceHigh 余额最多优先：在途最少 → 已知可用余额最多 → 最久未用 → 随机。
	StrategyBalanceHigh = "balance_high"
	// StrategyBalanceLow 余额最少优先（清尾款）：在途最少 → 已知可用余额最少（>0）→ 最久未用 → 随机。
	StrategyBalanceLow = "balance_low"
)

// Limits 池的运行期参数（面板热改，见 ApplyLimits）。
type Limits struct {
	MaxInFlight      int
	BreakerThreshold int
	// BreakerCooldown 熔断的基数冷却（首次熔断至少冷却这么久，阶梯取更大者）。
	BreakerCooldown  time.Duration
	DegradeThreshold int
	DegradeCooldown  time.Duration
	// SoftCooldownMax 软冷却（429）单次封顶（阶梯按 15s→…→12h 递增，超过封顶按封顶算）。
	SoftCooldownMax time.Duration
	// SelectionStrategy 选号策略：lru / balance_high / balance_low。
	SelectionStrategy string
	// SkipEmptyBalance 余额保护：跳过已知（且未过期）API 可用余额 <= 0 的账号。
	SkipEmptyBalance bool
	// BalanceTTL 余额快照有效期，超过视为未知（不参与保护与余额排序）。
	BalanceTTL time.Duration
}

// DefaultLimits 未配置时的兜底。
func DefaultLimits() Limits {
	return Limits{
		MaxInFlight:       3,
		BreakerThreshold:  3,
		BreakerCooldown:   10 * time.Minute,
		DegradeThreshold:  5,
		DegradeCooldown:   10 * time.Minute,
		SoftCooldownMax:   2 * time.Hour,
		SelectionStrategy: StrategyLRU,
		SkipEmptyBalance:  true,
		BalanceTTL:        30 * time.Minute,
	}
}

type stateAccount struct {
	Disabled     bool      `json:"disabled,omitempty"`
	Priority     bool      `json:"priority,omitempty"`
	Reason       string    `json:"reason,omitempty"`
	Until        time.Time `json:"until,omitempty"`
	Breaker      int       `json:"breaker_streak,omitempty"`
	Degrade      int       `json:"degrade_count,omitempty"`
	SessDead     int       `json:"session_dead_fails,omitempty"`
	CDLevel      int       `json:"cd_level,omitempty"`
	CDKind       string    `json:"cd_kind,omitempty"`
	CDStart      time.Time `json:"cd_start,omitempty"`
	LastError    string    `json:"last_error,omitempty"`
	LastErrorAt  time.Time `json:"last_error_at,omitempty"`
	SuccessTotal int64     `json:"success_count,omitempty"`
	FailTotal    int64     `json:"fail_total,omitempty"`
	LastSuccess  time.Time `json:"last_success_at,omitempty"`
}

type stateFile struct {
	Accounts map[string]stateAccount `json:"accounts"`
}

// modelCap 某账号的模型能力缓存：小写 model id 集合 + 探测时间。
type modelCap struct {
	set map[string]struct{}
	at  time.Time
}

type modelsFile struct {
	Accounts map[string]struct {
		Models []string  `json:"models"`
		At     time.Time `json:"at"`
	} `json:"accounts"`
}

// balanceSnap 某账号最近一次余额快照（API 可用余额 + 仅 SophTeam 可用的受限额度 + 时间）。
type balanceSnap struct {
	usable     float64
	restricted float64
	at         time.Time
}

type balancesFile struct {
	Accounts map[string]struct {
		Usable     float64   `json:"usable"`
		Restricted float64   `json:"restricted,omitempty"`
		At         time.Time `json:"at"`
	} `json:"accounts"`
}

// Pool 账号/Key 池。
type Pool struct {
	mu      sync.RWMutex
	byUID   map[string]*entry
	stateFp string
	lim     Limits
	// modelsFp 账号模型能力缓存文件（与 state.json 同目录的 account_models.json）。
	// 单独存盘：state.json 每次成功请求都会重写，塞进 90+ 个模型 id 会让每次请求都多写几百 KB。
	modelsFp  string
	modelCaps map[string]*modelCap
	// modelsMu 串行化能力缓存的落盘。
	modelsMu sync.Mutex
	// balanceFp 余额快照文件（同目录 balances.json，选号策略用）；balances 受 p.mu 保护。
	balanceFp string
	balances  map[string]balanceSnap
	// balSaveMu 串行化余额快照落盘。
	balSaveMu sync.Mutex
	// saveMu 串行化 save：并发请求同时改状态时，旧快照不能覆盖新快照（否则丢优先标记/禁用态）。
	saveMu sync.Mutex
}

// New 构建池；stateFp 非空时加载旧状态。
func New(stateFp string) *Pool {
	p := &Pool{byUID: map[string]*entry{}, stateFp: stateFp, lim: DefaultLimits(), modelCaps: map[string]*modelCap{}, balances: map[string]balanceSnap{}}
	if stateFp != "" {
		p.modelsFp = siblingPath(stateFp, "account_models.json")
		p.balanceFp = siblingPath(stateFp, "balances.json")
		p.load()
		p.loadModels()
		p.loadBalances()
	}
	return p
}

func siblingPath(base, name string) string {
	dir := filepath.Dir(base)
	if dir == "" || dir == "." {
		return name
	}
	return filepath.Join(dir, name)
}

func (p *Pool) nonce(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return time.Now().UnixNano() % n
}

// ApplyLimits 热改池参数。
func (p *Pool) ApplyLimits(l Limits) {
	switch strings.ToLower(strings.TrimSpace(l.SelectionStrategy)) {
	case StrategyBalanceHigh, StrategyBalanceLow:
		l.SelectionStrategy = strings.ToLower(strings.TrimSpace(l.SelectionStrategy))
	default:
		l.SelectionStrategy = StrategyLRU
	}
	if l.BalanceTTL <= 0 {
		l.BalanceTTL = 30 * time.Minute
	}
	p.mu.Lock()
	p.lim = l
	p.mu.Unlock()
}

// Limits 读当前池参数。
func (p *Pool) Limits() Limits {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.lim
}

// Add 加入账号（已存在则替换凭证、保留状态）。
func (p *Pool) Add(a *auth.Auth) {
	if a == nil || a.UID == "" {
		return
	}
	p.mu.Lock()
	if e, ok := p.byUID[a.UID]; ok {
		e.a = a
	} else {
		p.byUID[a.UID] = &entry{a: a}
	}
	p.mu.Unlock()
	p.save()
}

// SyncToDir 对齐：剔除 state 中已不存在的账号（保留磁盘上存在的）。
func (p *Pool) SyncToDir(auths []*auth.Auth) {
	keep := map[string]bool{}
	for _, a := range auths {
		if a != nil && a.UID != "" {
			keep[a.UID] = true
			p.Add(a)
		}
	}
	p.mu.Lock()
	for uid := range p.byUID {
		if !keep[uid] {
			delete(p.byUID, uid)
			delete(p.modelCaps, uid)
			delete(p.balances, uid)
		}
	}
	p.mu.Unlock()
	p.save()
}

// Remove 移除账号。
func (p *Pool) Remove(uid string) (*auth.Auth, bool) {
	p.mu.Lock()
	e, ok := p.byUID[uid]
	if !ok {
		p.mu.Unlock()
		return nil, false
	}
	delete(p.byUID, uid)
	delete(p.modelCaps, uid)
	delete(p.balances, uid)
	p.mu.Unlock()
	p.save()
	return e.a, true
}

// AuthByUID 取账号凭证（读锁）。
func (p *Pool) AuthByUID(uid string) *auth.Auth {
	p.mu.RLock()
	e := p.byUID[uid]
	p.mu.RUnlock()
	if e == nil {
		return nil
	}
	return e.a
}

func (e *entry) healthy(now time.Time) bool {
	if e.disabled {
		return false
	}
	if !e.until.IsZero() && now.Before(e.until) {
		return false
	}
	return true
}

// probeReady 冷却中账号是否已到半开探测窗口（未禁用、仍在冷却、距冷却开始已过半开判定窗口）。
// 窗口 = min(本次冷却时长/2, 2 分钟)，最少 5 秒；用于「冷却太久其实已恢复」的主动摘除。
func (e *entry) probeReady(now time.Time) bool {
	if e.disabled || e.until.IsZero() || !now.Before(e.until) {
		return false
	}
	start := e.cdStart
	if start.IsZero() {
		return false
	}
	full := e.until.Sub(start)
	after := full / 2
	if after > 2*time.Minute {
		after = 2 * time.Minute
	}
	if after < 5*time.Second {
		after = 5 * time.Second
	}
	return now.Sub(start) >= after
}

// pickLockedRealm 选池中可用凭证（调用方持写锁）：healthy → 未达在途上限 → 抽签。
func (p *Pool) pickLockedRealm(tried map[string]bool, realm string) *entry {
	e, _ := p.pickLockedRealmForModels(tried, realm, nil)
	return e
}

// pickLockedRealmForModels 同 pickLockedRealm，另外按 prefer 模型顺序偏好支持该模型的账号。
func (p *Pool) pickLockedRealmForModels(tried map[string]bool, realm string, prefer []string) (*entry, string) {
	e, model := p.pickLockedReadForModels(tried, realm, prefer)
	if e != nil && p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
		return nil, ""
	}
	if e != nil {
		e.lastUsed = time.Now()
	}
	return e, model
}

type pickCand struct {
	e   *entry
	uid string
}

// pickLockedRead 只读选出一个候选（不看模型能力；兼容旧调用方）。
func (p *Pool) pickLockedRead(tried map[string]bool, realm string) *entry {
	e, _ := p.pickLockedReadForModels(tried, realm, nil)
	return e
}

// pickLockedReadForModels 只读选出候选（不修改 lastUsed，调用方持锁）：
// healthy → 在途名额 → 模型能力 → 优先消耗 → 有 Key 优先 → 最小权重抽签。
// prefer 非空时：先挑「支持 prefer 中越靠前模型」的账号（能力未知的账号用最后一项即基础模型）；
// 已知一个都不支持的账号先排除；若全部候选都被排除，则回退为不看模型（让上游给准确错误）。
func (p *Pool) pickLockedReadForModels(tried map[string]bool, realm string, prefer []string) (*entry, string) {
	now := time.Now()
	cands := make([]pickCand, 0, len(p.byUID))
	for uid, e := range p.byUID {
		if tried != nil && tried[uid] {
			continue
		}
		if !e.healthy(now) {
			continue
		}
		if realm != "" && e.a != nil && e.a.Realm() != realm {
			continue
		}
		if p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
			continue
		}
		cands = append(cands, pickCand{e: e, uid: uid})
	}
	// 半开探测：没有健康候选时，把「冷却中但已过探测窗口」的账号放出来试一次。
	// 只挑一个（最近失败最久/档位最低优先），成功则 NoteSuccess 清零恢复，失败则阶梯继续递增。
	if len(cands) == 0 {
		for uid, e := range p.byUID {
			if tried != nil && tried[uid] {
				continue
			}
			if realm != "" && e.a != nil && e.a.Realm() != realm {
				continue
			}
			if !e.probeReady(now) {
				continue
			}
			if p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
				continue
			}
			cands = append(cands, pickCand{e: e, uid: uid})
		}
		if len(cands) == 0 {
			return nil, ""
		}
	}
	// 余额保护：已知（且未过期）API 可用余额 <= 0 的账号不参与选号（避免必 402 + 12h 冷却）。
	// 若过滤后一个候选都不剩（全部已知为空 / 快照都过期），回退不过滤，交给上游裁决。
	if p.lim.SkipEmptyBalance {
		kept := make([]pickCand, 0, len(cands))
		for _, c := range cands {
			if p.balanceAllowedLocked(c.uid, now) {
				kept = append(kept, c)
			}
		}
		if len(kept) > 0 {
			cands = kept
		}
	}
	chosenModel := ""
	if len(prefer) > 0 {
		matched := make([]pickCand, 0, len(cands))
		tiers := make(map[string]int, len(cands))
		minTier := len(prefer) + 1
		for _, c := range cands {
			tier, _ := p.matchModelLocked(c.uid, prefer)
			if tier < 0 {
				continue
			}
			tiers[c.uid] = tier
			if tier < minTier {
				minTier = tier
			}
			matched = append(matched, c)
		}
		if len(matched) > 0 {
			kept := matched[:0]
			for _, c := range matched {
				if tiers[c.uid] == minTier {
					kept = append(kept, c)
				}
			}
			cands = kept
			if minTier >= len(prefer) {
				minTier = len(prefer) - 1
			}
			chosenModel = prefer[minTier]
		} else {
			// 全部已知不支持 → 回退不按模型过滤（可能能力缓存过期，交给上游裁决）
			chosenModel = prefer[len(prefer)-1]
		}
	}
	// 有 API Key 的凭证优先（SophNet 推理要 scak- Key：没有 Key 的账号只会 401）。
	filter := func(list []pickCand, keep func(*entry) bool) []pickCand {
		out := make([]pickCand, 0, len(list))
		for _, c := range list {
			if keep(c.e) {
				out = append(out, c)
			}
		}
		return out
	}
	hasKey := func(e *entry) bool { return e.a != nil && e.a.APIKeyValue() != "" }
	// 优先消耗账号优先：只要还有可用的优先账号，就只在它们之间轮转，直至全部冷却/禁用/满在途。
	// 优先账号里再优先带 API Key 的（SophNet 推理要 scak- Key：没有 Key 的账号只会 401）。
	if prio := filter(cands, func(e *entry) bool { return e.priority }); len(prio) > 0 {
		cands = prio
	}
	if withKey := filter(cands, hasKey); len(withKey) > 0 {
		cands = withKey
	}
	// 策略排序：在途最少固定为第一键（保证并发均衡），第二键由 pool.selection_strategy 决定：
	//   lru          → 最久未使用（原行为）
	//   balance_high → 已知余额最多优先
	//   balance_low  → 已知余额最少优先（清尾款）
	// 余额未知/快照过期排在已知余额之后；同分比 lastUsed，再相同随机。
	best := cands[0]
	st := p.lim.SelectionStrategy
	better := func(a, b pickCand) bool {
		if a.e.inFlight != b.e.inFlight {
			return a.e.inFlight < b.e.inFlight
		}
		if st == StrategyBalanceHigh || st == StrategyBalanceLow {
			ba, oka := p.balanceUsableLocked(a.uid, now)
			bb, okb := p.balanceUsableLocked(b.uid, now)
			if oka != okb {
				return oka
			}
			if oka && okb && ba != bb {
				if st == StrategyBalanceHigh {
					return ba > bb
				}
				return ba < bb
			}
		}
		ta, tb := a.e.lastUsed.UnixNano(), b.e.lastUsed.UnixNano()
		if ta != tb {
			return ta < tb
		}
		return p.nonce(2) == 0
	}
	for _, c := range cands[1:] {
		if better(c, best) {
			best = c
		}
	}
	return best.e, chosenModel
}

// PickAcquireExcluding 选一个未在 tried 里的可用账号并原子占用一个在途名额。
// 调用方必须用 Release(uid) 归还名额；池满（所有候选都达 MaxInFlight）返回 false。
func (p *Pool) PickAcquireExcluding(tried map[string]bool) (*auth.Auth, bool) {
	return p.PickAcquireExcludingRealm(tried, "")
}

// PickAcquireExcludingRealm 同 PickAcquireExcluding，但只在符合 realm 的账号里选（空 = 不限）。
func (p *Pool) PickAcquireExcludingRealm(tried map[string]bool, realm string) (*auth.Auth, bool) {
	a, _, ok := p.PickAcquireExcludingRealmForModels(tried, realm, nil)
	return a, ok
}

// PickAcquireExcludingRealmForModels 同 PickAcquireExcludingRealm，但按 prefer 模型顺序偏好
// 支持该模型的账号，并返回该账号应使用的模型名（prefer 空时模型名为 ""）。
func (p *Pool) PickAcquireExcludingRealmForModels(tried map[string]bool, realm string, prefer []string) (*auth.Auth, string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, model := p.pickLockedRealmForModels(tried, realm, prefer)
	if e == nil {
		return nil, "", false
	}
	e.inFlight++
	return e.a, model, true
}

// Peek 只读探询一个可用账号（不占用名额），用于模型目录刷新等轻量调用。
func (p *Pool) Peek() *auth.Auth {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if e := p.pickLockedRead(nil, ""); e != nil {
		return e.a
	}
	return nil
}

// Acquire 占用一个在途名额（uid 存在且可用）。
func (p *Pool) Acquire(uid string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.byUID[uid]
	if !ok || !e.healthy(time.Now()) {
		return false
	}
	if p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
		return false
	}
	e.inFlight++
	return true
}

// HasAPIKey 报告池中是否有任何账号带 API Key（scak-）。推理需要 Key，没 Key 不可能成功。
func (p *Pool) HasAPIKey() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, e := range p.byUID {
		if e.a != nil && e.a.APIKeyValue() != "" {
			return true
		}
	}
	return false
}

// HasHealthy 是否存在可用的话账号（不考虑在途/已尝试）。
func (p *Pool) HasHealthy(_ string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	now := time.Now()
	for _, e := range p.byUID {
		if e.healthy(now) {
			return true
		}
	}
	return false
}

// AcquireIfHealthy 指定账号可用时占用在途名额并返回凭证。
func (p *Pool) AcquireIfHealthy(uid string) (*auth.Auth, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.byUID[uid]
	if !ok || !e.healthy(time.Now()) {
		return nil, false
	}
	if p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
		return nil, false
	}
	e.inFlight++
	return e.a, true
}

// Release 归还在途名额。
func (p *Pool) Release(uid string) {
	p.mu.Lock()
	if e, ok := p.byUID[uid]; ok && e.inFlight > 0 {
		e.inFlight--
	}
	p.mu.Unlock()
}

// NoteSuccess 成功：清连续错误计数。
func (p *Pool) NoteSuccess(uid string) {
	p.mu.Lock()
	var changed bool
	if e, ok := p.byUID[uid]; ok {
		changed = e.errCount != 0 || e.degradeCount != 0 || e.sessionDead != 0
		e.errCount, e.degradeCount, e.sessionDead = 0, 0, 0
		// 成功请求 → 冷却阶梯清零（下次再失败从 15s 重新开始），冷却解除
		e.cdLevel, e.cdKind = 0, ""
		e.until, e.reason = time.Time{}, ""
		e.cdStart = time.Time{}
		e.lastError, e.lastErrorAt = "", time.Time{}
		now := time.Now()
		e.lastUsed = now
		e.successTotal++
		e.lastSuccess = now
		changed = true
	}
	p.mu.Unlock()
	if changed {
		p.save()
	}
}

// NoteError 记一次账号级错误（熔断计数）。
func (p *Pool) NoteError(uid string) {
	p.mu.Lock()
	var changed bool
	if e, ok := p.byUID[uid]; ok {
		e.errCount++
		e.lastErrorAt = time.Now()
		e.failTotal++
		changed = true
		if p.lim.BreakerThreshold > 0 && e.errCount >= p.lim.BreakerThreshold {
			if e.cdKind != "breaker" {
				e.cdKind, e.cdLevel = "breaker", 0
			}
			d := nextLadder(e.cdLevel)
			// 保留旧的“连续熔断更久”语义：熔断自带基数（默认 10m），但不超过阶梯上限
			if base := p.breakerBaseLocked(); d < base {
				d = base
			}
			e.cdLevel++
			e.until = time.Now().Add(d)
			e.cdStart = time.Now()
			e.reason = "连续错误熔断"
			e.errCount = 0
		}
	}
	p.mu.Unlock()
	if changed {
		p.save()
	}
}

// breakerBaseLocked 熔断的基数冷却（配置 breaker_cooldown，默认 10m）。
func (p *Pool) breakerBaseLocked() time.Duration {
	if d := p.lim.BreakerCooldown; d > 0 {
		return d
	}
	return 10 * time.Minute
}

// NoteDegrade 记一次不罚号错误（降权计数）。
func (p *Pool) NoteDegrade(uid string) {
	p.mu.Lock()
	var changed bool
	if e, ok := p.byUID[uid]; ok {
		e.degradeCount++
		e.lastErrorAt = time.Now()
		changed = true
		if p.lim.DegradeThreshold > 0 && e.degradeCount >= p.lim.DegradeThreshold {
			if e.cdKind != "degrade" {
				e.cdKind, e.cdLevel = "degrade", 0
			}
			d := nextLadder(e.cdLevel)
			if base := p.lim.DegradeCooldown; base > d {
				d = base
			}
			e.cdLevel++
			e.until = time.Now().Add(d)
			e.cdStart = time.Now()
			e.reason = "连续失败降权"
			e.degradeCount = 0
		}
	}
	p.mu.Unlock()
	if changed {
		p.save()
	}
}

// NoteSessionDead 记一次登录态/Key 失效：达到阈值即禁用该账号。
func (p *Pool) NoteSessionDead(uid string) bool {
	p.mu.Lock()
	disabled := false
	if e, ok := p.byUID[uid]; ok {
		e.sessionDead++
		e.lastErrorAt = time.Now()
		if e.sessionDead >= sessionDeadThreshold {
			e.disabled = true
			e.disabledWhy = "登录态/Key 连续失效"
			disabled = true
		}
	}
	p.mu.Unlock()
	p.save()
	return disabled
}

// ClearSessionDead 清失效计数。
func (p *Pool) ClearSessionDead(uid string) {
	p.mu.Lock()
	if e, ok := p.byUID[uid]; ok {
		e.sessionDead = 0
	}
	p.mu.Unlock()
	p.save()
}

const sessionDeadThreshold = 3

// SessionDeadThreshold 返回失效阈值。
func SessionDeadThreshold() int { return sessionDeadThreshold }

// cooldownLadder 连续冷却退避阶梯：15s→30s→1m→3m→5m→10m→15m→30m→1h→3h→6h→12h。
// 同一账号同类冷却连续触发时逐级取下一档；成功请求（NoteSuccess）清零档位。
// 超过阶梯长度后维持最后一档（12h）。
var cooldownLadder = []time.Duration{
	15 * time.Second, 30 * time.Second, time.Minute, 3 * time.Minute, 5 * time.Minute,
	10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 3 * time.Hour,
	6 * time.Hour, 12 * time.Hour,
}

// CooldownLadder 返回连续冷却退避阶梯（面板展示/测试用）。
func CooldownLadder() []time.Duration { return append([]time.Duration(nil), cooldownLadder...) }

// nextLadder 取阶梯下一档（s=当前档位，0 表示首次冷却 → 返回 15s）。超出上限固定为最后一档。
func nextLadder(s int) time.Duration {
	if s < 0 {
		s = 0
	}
	if s >= len(cooldownLadder) {
		s = len(cooldownLadder) - 1
	}
	return cooldownLadder[s]
}

// planLadder 计划额度（402）的阶梯：从 1m 起（额度不足不会 15 秒就好），上限 12h。
var planLadder = []time.Duration{
	time.Minute, 3 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute,
	30 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour,
}

func nextPlanLadder(s int) time.Duration {
	if s < 0 {
		s = 0
	}
	if s >= len(planLadder) {
		s = len(planLadder) - 1
	}
	return planLadder[s]
}

// CooldownSoft 软冷却（429/限流）：按阶梯递增（15s→30s→1m→…），尊重上游 Retry-After 下限，
// 成功请求后由 NoteSuccess 清零档位。
func (p *Pool) CooldownSoft(uid, reason string, retryAfter time.Duration) {
	p.mu.Lock()
	var d time.Duration
	if e, ok := p.byUID[uid]; ok {
		if e.cdKind != "soft" {
			e.cdKind = "soft"
			e.cdLevel = 0
		}
		d = nextLadder(e.cdLevel)
		e.cdLevel++
		// 上游明确给了更长的 Retry-After：至少尊重它
		if retryAfter > d {
			d = retryAfter
		}
		if p.lim.SoftCooldownMax > 0 && d > p.lim.SoftCooldownMax {
			d = p.lim.SoftCooldownMax
		}
		until := time.Now().Add(d)
		if e.until.Before(until) {
			e.until = until
			e.reason = reason
		}
		e.cdStart = time.Now()
		e.lastErrorAt = time.Now()
	}
	p.mu.Unlock()
	p.save()
}

// CooldownPlan 额度不足（402）冷却：按计划阶梯递增（1m→3m→…→12h），成功请求清零。
func (p *Pool) CooldownPlan(uid string) {
	p.mu.Lock()
	var d time.Duration
	if e, ok := p.byUID[uid]; ok {
		if e.cdKind != "plan" {
			e.cdKind = "plan"
			e.cdLevel = 0
		}
		d = nextPlanLadder(e.cdLevel)
		e.cdLevel++
		until := time.Now().Add(d)
		if e.until.Before(until) {
			e.until = until
			e.reason = "额度不足或服务不可用"
		}
		e.cdStart = time.Now()
		e.lastErrorAt = time.Now()
	}
	p.mu.Unlock()
	p.save()
}

func (p *Pool) setUntil(uid string, d time.Duration, reason string) {
	p.mu.Lock()
	if e, ok := p.byUID[uid]; ok {
		until := time.Now().Add(d)
		if e.until.Before(until) {
			e.until = until
			e.reason = reason
		}
		e.lastErrorAt = time.Now()
	}
	p.mu.Unlock()
	p.save()
}

// CooldownCandidates 返回当前处于冷却且已到期（until 已过 → 由选号自动回池）之外的
// 「冷却中且到期时间较长/或到期待探测」的账号快照，供半开探测使用。
// 这里只返回仍在冷却中的账号（disabled 的不算；它们要人工/验活处理）。
func (p *Pool) CoolingList() []Status {
	p.mu.RLock()
	defer p.mu.RUnlock()
	now := time.Now()
	out := make([]Status, 0)
	for uid, e := range p.byUID {
		if e.disabled || e.until.IsZero() || !now.Before(e.until) {
			continue
		}
		out = append(out, p.statusOf(uid, e))
	}
	return out
}

// Disable 禁用账号。
func (p *Pool) Disable(uid, reason string) {
	p.mu.Lock()
	if e, ok := p.byUID[uid]; ok {
		e.disabled = true
		e.disabledWhy = reason
	}
	p.mu.Unlock()
	p.save()
}

// Enable 启用账号。
func (p *Pool) Enable(uid string) bool {
	p.mu.Lock()
	e, ok := p.byUID[uid]
	if ok {
		e.disabled, e.disabledWhy, e.until, e.reason = false, "", time.Time{}, ""
		e.cdLevel, e.cdKind, e.cdStart = 0, "", time.Time{}
		e.lastError, e.lastErrorAt = "", time.Time{}
	}
	p.mu.Unlock()
	if ok {
		p.save()
	}
	return ok
}

// IsPriority 报告账号是否设置了优先消耗。
func (p *Pool) IsPriority(uid string) bool {
	p.mu.RLock()
	e := p.byUID[uid]
	p.mu.RUnlock()
	return e != nil && e.priority
}

// HasAvailablePriority 是否存在「此刻真能选」的优先账号：有 Key、未试过、healthy、在途未满、地区相符。
// 优先账号只在真的可被选时才压过会话粘性——否则（全部在途满/冷却）普通账号的粘性照常生效。
func (p *Pool) HasAvailablePriority(tried map[string]bool, realm string) bool {
	return p.HasAvailablePriorityFor(tried, realm, nil)
}

// HasAvailablePriorityFor 同 HasAvailablePriority，但只看「能服务 prefer 模型」的优先账号：
// 已知不支持 prefer 全部模型的优先账号不算可用（避免它压住普通账号的会话粘性却选不中）。
func (p *Pool) HasAvailablePriorityFor(tried map[string]bool, realm string, prefer []string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	now := time.Now()
	for uid, e := range p.byUID {
		if !e.priority || (tried != nil && tried[uid]) || !e.healthy(now) {
			continue
		}
		if e.a == nil || e.a.APIKeyValue() == "" {
			continue
		}
		if !p.balanceAllowedLocked(uid, now) {
			continue
		}
		if realm != "" && e.a.Realm() != realm {
			continue
		}
		if p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
			continue
		}
		if len(prefer) > 0 {
			if tier, _ := p.matchModelLocked(uid, prefer); tier < 0 {
				continue
			}
		}
		return true
	}
	return false
}

// SetPriority 设置是否「优先消耗」。
func (p *Pool) SetPriority(uid string, on bool) bool {
	p.mu.Lock()
	e, ok := p.byUID[uid]
	if ok {
		e.priority = on
	}
	p.mu.Unlock()
	if ok {
		p.save()
	}
	return ok
}

// SetLastError 记录账号最近一次账户侧错误信息（例如「该账号没有可用组织」），
// 供页面状态列展示；空串表示清除。只记录，不改变健康/禁用状态。
func (p *Pool) SetLastError(uid, msg string) {
	msg = strings.TrimSpace(msg)
	if uid == "" {
		return
	}
	p.mu.Lock()
	e, ok := p.byUID[uid]
	changed := false
	if ok && e.lastError != msg {
		e.lastError = msg
		if msg != "" {
			e.lastErrorAt = time.Now()
		}
		changed = true
	}
	p.mu.Unlock()
	if changed {
		p.save()
	}
}

// ClearCooldown 清冷却。
func (p *Pool) ClearCooldown(uid string) bool {
	p.mu.Lock()
	e, ok := p.byUID[uid]
	if ok {
		e.until, e.reason = time.Time{}, ""
		e.cdLevel, e.cdKind = 0, ""
	}
	p.mu.Unlock()
	if ok {
		p.save()
	}
	return ok
}

// Status 返回单账号状态。
func (p *Pool) Status(uid string) (Status, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	e, ok := p.byUID[uid]
	if !ok {
		return Status{}, false
	}
	return p.statusOf(uid, e), true
}

// List 返回全部账号状态。
func (p *Pool) List() []Status {
	p.mu.RLock()
	defer p.mu.RUnlock()
	uids := make([]string, 0, len(p.byUID))
	for uid := range p.byUID {
		uids = append(uids, uid)
	}
	sort.Strings(uids)
	out := make([]Status, 0, len(uids))
	for _, uid := range uids {
		out = append(out, p.statusOf(uid, p.byUID[uid]))
	}
	return out
}

func (p *Pool) statusOf(uid string, e *entry) Status {
	st := Status{
		UID:          uid,
		Nickname:     e.a.Nickname,
		Phone:        e.a.Phone,
		Email:        e.a.Email,
		OrgID:        e.a.OrgID,
		ProjectID:    e.a.ProjectID,
		HasAPIKey:    e.a.APIKeyValue() != "",
		Realm:        regionCN,
		Cooling:      !e.until.IsZero() && time.Now().Before(e.until),
		Disabled:     e.disabled,
		Priority:     e.priority,
		ErrCount:     e.errCount,
		Degraded:     e.degradeCount,
		InFlight:     e.inFlight,
		SessionDead:  e.sessionDead,
		LastError:    e.lastError,
		SuccessTotal: e.successTotal,
		FailTotal:    e.failTotal,
	}
	if !e.lastSuccess.IsZero() {
		t := e.lastSuccess
		st.LastSuccessAt = &t
	}
	st.Until = e.until
	st.Reason = reasonOf(e)
	if !e.lastUsed.IsZero() {
		st.LastUsedAt = e.lastUsed.Format(time.RFC3339)
	}
	if !e.lastErrorAt.IsZero() {
		st.LastErrorAt = e.lastErrorAt.Format(time.RFC3339)
	}
	st.CooldownLevel = e.cdLevel
	st.ModelsCount, st.ModelsAt = p.modelCapInfo(uid)
	return st
}

// regionCN SophNet 单地区标识。
const regionCN = "cn"

// load 读 state.json 并套到已加载的账号上。
func (p *Pool) load() {
	raw, err := safefile.Read(p.stateFp, nil)
	if err != nil {
		return
	}
	var sf stateFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for uid, sa := range sf.Accounts {
		e, ok := p.byUID[uid]
		if !ok {
			e = &entry{}
			p.byUID[uid] = e
		}
		e.disabled, e.disabledWhy, e.until, e.reason = sa.Disabled, sa.Reason, sa.Until, sa.Reason
		e.priority = sa.Priority
		e.errCount, e.degradeCount, e.sessionDead = sa.Breaker, sa.Degrade, sa.SessDead
		e.cdLevel, e.cdKind, e.cdStart = sa.CDLevel, sa.CDKind, sa.CDStart
		// 旧状态文件没有 cd_start：仍在冷却中的账号从加载时刻起算半开探测窗口，
		// 避免重启后 probeReady 永远为 false（半开探测失效）。
		if e.cdStart.IsZero() && e.until.After(now) {
			e.cdStart = now
		}
		e.lastError, e.lastErrorAt = sa.LastError, sa.LastErrorAt
		e.successTotal, e.failTotal, e.lastSuccess = sa.SuccessTotal, sa.FailTotal, sa.LastSuccess
	}
}

// SetBalance 记录某账号最新 API 可用余额快照（内存）。批量刷新结束后调用 SaveBalances 落盘。
func (p *Pool) SetBalance(uid string, usable float64) {
	p.SetBalanceDetail(uid, usable, 0)
}

// SetBalanceDetail 记录某账号最新余额快照：API 可用余额 + 仅 SophTeam 可用的受限额度
// （SOPHTEAM/SOPHTEAM_CODE 信控剩余 + sophteamOnlyBalance，供 Sophteam Team 桥选号）。
func (p *Pool) SetBalanceDetail(uid string, usable, restricted float64) {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return
	}
	p.mu.Lock()
	p.balances[uid] = balanceSnap{usable: usable, restricted: restricted, at: time.Now()}
	p.mu.Unlock()
}

// BalanceUsable 返回某账号已知且未过期的 API 可用余额（供面板/测试查询）。
func (p *Pool) BalanceUsable(uid string) (float64, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.balanceUsableLocked(uid, time.Now())
}

// SophteamQuota 返回某账号已知且未过期的仅 SophTeam 可用额度（SOPHTEAM 信控剩余 +
// sophteamOnlyBalance），供 Sophteam Team 桥选号。未刷新/过期返回 ok=false。
func (p *Pool) SophteamQuota(uid string) (float64, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snap, ok := p.balances[uid]
	if !ok {
		return 0, false
	}
	if ttl := p.lim.BalanceTTL; ttl > 0 && time.Now().Sub(snap.at) > ttl {
		return 0, false
	}
	return snap.restricted, true
}

// balanceUsableLocked 调用方持 p.mu：余额快照存在且未超过 BalanceTTL 才返回 ok。
func (p *Pool) balanceUsableLocked(uid string, now time.Time) (float64, bool) {
	snap, ok := p.balances[uid]
	if !ok {
		return 0, false
	}
	if ttl := p.lim.BalanceTTL; ttl > 0 && now.Sub(snap.at) > ttl {
		return 0, false
	}
	return snap.usable, true
}

// balanceAllowedLocked 调用方持 p.mu：余额保护判定（未启用 / 余额未知 / 快照过期 → 放行；
// 已知且 <=0 → 排除）。
func (p *Pool) balanceAllowedLocked(uid string, now time.Time) bool {
	if !p.lim.SkipEmptyBalance {
		return true
	}
	v, ok := p.balanceUsableLocked(uid, now)
	if !ok {
		return true
	}
	return v > 0
}

// AccountSelectable 账号是否通过余额保护（供 handler 的会话粘性/等待空位判断）。
func (p *Pool) AccountSelectable(uid string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.balanceAllowedLocked(uid, time.Now())
}

// loadBalances 读取余额快照（balances.json）；不存在/损坏则从空开始。
func (p *Pool) loadBalances() {
	if p.balanceFp == "" {
		return
	}
	raw, err := safefile.Read(p.balanceFp, nil)
	if err != nil {
		return
	}
	var bf balancesFile
	if err := json.Unmarshal(raw, &bf); err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for uid, e := range bf.Accounts {
		if uid = strings.TrimSpace(uid); uid != "" {
			p.balances[uid] = balanceSnap{usable: e.Usable, restricted: e.Restricted, at: e.At}
		}
	}
}

// SaveBalances 把余额快照写盘（balances.json，原子替换；失败仅记日志）。
func (p *Pool) SaveBalances() error {
	if p.balanceFp == "" {
		return nil
	}
	p.balSaveMu.Lock()
	defer p.balSaveMu.Unlock()
	p.mu.RLock()
	bf := balancesFile{Accounts: make(map[string]struct {
		Usable     float64   `json:"usable"`
		Restricted float64   `json:"restricted,omitempty"`
		At         time.Time `json:"at"`
	}, len(p.balances))}
	for uid, snap := range p.balances {
		bf.Accounts[uid] = struct {
			Usable     float64   `json:"usable"`
			Restricted float64   `json:"restricted,omitempty"`
			At         time.Time `json:"at"`
		}{Usable: snap.usable, Restricted: snap.restricted, At: snap.at}
	}
	p.mu.RUnlock()
	data, err := json.MarshalIndent(bf, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(p.balanceFp)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	if err := safefile.WriteKeep(p.balanceFp, data, 0o600); err != nil {
		log.Printf("WARN: 保存余额快照失败 %s: %v", p.balanceFp, err)
		return err
	}
	return nil
}

// loadModels 读取账号模型能力缓存（account_models.json）；不存在/损坏则从空开始。
func (p *Pool) loadModels() {
	if p.modelsFp == "" {
		return
	}
	raw, err := safefile.Read(p.modelsFp, nil)
	if err != nil {
		return
	}
	var mf modelsFile
	if err := json.Unmarshal(raw, &mf); err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for uid, mc := range mf.Accounts {
		set := make(map[string]struct{}, len(mc.Models))
		for _, id := range mc.Models {
			if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
				set[id] = struct{}{}
			}
		}
		p.modelCaps[uid] = &modelCap{set: set, at: mc.At}
	}
}

// SaveModels 把账号模型能力缓存写盘（account_models.json）。
func (p *Pool) SaveModels() error {
	if p.modelsFp == "" {
		return nil
	}
	p.modelsMu.Lock()
	defer p.modelsMu.Unlock()
	p.mu.RLock()
	mf := modelsFile{Accounts: make(map[string]struct {
		Models []string  `json:"models"`
		At     time.Time `json:"at"`
	}, len(p.modelCaps))}
	for uid, mc := range p.modelCaps {
		ids := make([]string, 0, len(mc.set))
		for id := range mc.set {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		mf.Accounts[uid] = struct {
			Models []string  `json:"models"`
			At     time.Time `json:"at"`
		}{Models: ids, At: mc.at}
	}
	p.mu.RUnlock()
	data, err := json.MarshalIndent(mf, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(p.modelsFp)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	return safefile.Write(p.modelsFp, data, 0o600)
}

// SetAccountModels 写入某账号的可用模型集合（id 小写去重）。
func (p *Pool) SetAccountModels(uid string, ids []string) {
	uid = strings.TrimSpace(uid)
	if uid == "" {
		return
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id = strings.ToLower(strings.TrimSpace(id)); id != "" {
			set[id] = struct{}{}
		}
	}
	p.mu.Lock()
	p.modelCaps[uid] = &modelCap{set: set, at: time.Now()}
	p.mu.Unlock()
}

// NoteModelUnsupported 运行时负反馈：该账号刚返回「模型不支持」，从能力集合里移除，
// 后续选号不再优先/尝试它（下次探测会重新校准）。返回是否有变化。
func (p *Pool) NoteModelUnsupported(uid, model string) bool {
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	mc := p.modelCaps[uid]
	if mc == nil {
		return false
	}
	if _, ok := mc.set[key]; !ok {
		return false
	}
	delete(mc.set, key)
	return true
}

// NoteModelSupported 运行时正反馈：成功调用即认为该账号支持此模型（仅对已有能力集合的账号追加）。
func (p *Pool) NoteModelSupported(uid, model string) bool {
	key := strings.ToLower(strings.TrimSpace(model))
	if key == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	mc := p.modelCaps[uid]
	if mc == nil {
		return false
	}
	if _, ok := mc.set[key]; ok {
		return false
	}
	mc.set[key] = struct{}{}
	return true
}

// ModelSupportCounts 每模型（小写 id）→ 已知支持它的账号数（只统计探测过的账号）。
func (p *Pool) ModelSupportCounts() map[string]int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := map[string]int{}
	for _, mc := range p.modelCaps {
		for id := range mc.set {
			out[id]++
		}
	}
	return out
}

// ModelsProbed 已探测过的账号数。
func (p *Pool) ModelsProbed() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.modelCaps)
}

// AccountCanServe 账号是否可能服务 prefer 中的某个模型：能力未知 → true；
// 已知支持任一 prefer → true；已知且都不支持 → false。
func (p *Pool) AccountCanServe(uid string, prefer []string) bool {
	if len(prefer) == 0 {
		return true
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	tier, _ := p.matchModelLocked(uid, prefer)
	return tier >= 0
}

// PreferredModel 给定候选模型顺序，返回该账号应使用的模型名；prefer 为空返回 ""。
func (p *Pool) PreferredModel(uid string, prefer []string) string {
	if len(prefer) == 0 {
		return ""
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, model := p.matchModelLocked(uid, prefer)
	return model
}

// matchModelLocked 账号在 prefer 列表中的匹配结果：返回 (层级, 应使用模型)。
// 层级 = prefer 下标（越小越优先）；能力未知的账号排在最后（用 prefer 最后一项，即基础模型）；
// 已知且一个都不支持 → (-1, "")。
func (p *Pool) matchModelLocked(uid string, prefer []string) (int, string) {
	if len(prefer) == 0 {
		return 0, ""
	}
	mc := p.modelCaps[uid]
	if mc == nil {
		return len(prefer), prefer[len(prefer)-1]
	}
	for i, m := range prefer {
		if _, ok := mc.set[strings.ToLower(strings.TrimSpace(m))]; ok {
			return i, m
		}
	}
	return -1, ""
}

// modelCapInfo 账号能力摘要（数量/时间）。
func (p *Pool) modelCapInfo(uid string) (int, string) {
	mc := p.modelCaps[uid]
	if mc == nil {
		return 0, ""
	}
	return len(mc.set), mc.at.Format(time.RFC3339)
}

// save 持久化池状态（尽力而为；失败不影响服务）。
func (p *Pool) save() {
	if p.stateFp == "" {
		return
	}
	// 在 saveMu 内取快照并写盘：后到的调用拿到的一定是最新状态。
	p.saveMu.Lock()
	defer p.saveMu.Unlock()
	p.mu.RLock()
	sf := stateFile{Accounts: map[string]stateAccount{}}
	for uid, e := range p.byUID {
		sf.Accounts[uid] = stateAccount{
			Disabled: e.disabled, Priority: e.priority, Reason: reasonOf(e), Until: e.until,
			Breaker: e.errCount, Degrade: e.degradeCount, SessDead: e.sessionDead,
			LastError: e.lastError, LastErrorAt: e.lastErrorAt,
			CDLevel: e.cdLevel, CDKind: e.cdKind, CDStart: e.cdStart,
			SuccessTotal: e.successTotal, FailTotal: e.failTotal, LastSuccess: e.lastSuccess,
		}
	}
	p.mu.RUnlock()
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return
	}
	dir := filepath.Dir(p.stateFp)
	if dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o700)
	}
	// 原子替换 + 保留 .bak：直接 WriteFile 在掉电时可能留下空/半截 state.json，重启后池状态（含优先消耗标记）全丢。
	if err := safefile.WriteKeep(p.stateFp, data, 0o600); err != nil {
		log.Printf("WARN: 保存池状态失败 %s: %v", p.stateFp, err)
	}
}

func reasonOf(e *entry) string {
	if e.disabled && e.disabledWhy != "" {
		return e.disabledWhy
	}
	return e.reason
}
