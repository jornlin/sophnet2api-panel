// Package pool 账号/Key 池：内存索引 + 冷却/禁用/在途状态机 + state.json 持久化。
//
// SophNet 语义：
//   - 池中每个单位是一个「凭证」（账号会话 token 或账户 API Key），等价、可多把并行；
//   - 没有「续期换号」配合积分轮转——失效（401/20012）就隔离摘除，冷却后可恢复；
//   - 额度是组织级共享（不是每单位独立积分），所以不做「快过期优先/每日优先」选号；
//   - 选择策略：healthy 且未达在途上限的凭证里按「在途少 → 闲置久 → 随机」加权抽签。
package pool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// CoolKind 冷却类型。
type CoolKind int

const (
	CoolPlan CoolKind = iota // 额度不足 → 长冷却
	CoolSoft                 // 429 限流 → 短冷却
	CoolErr                  // 连续错误 → 中冷却
)

func (k CoolKind) String() string {
	switch k {
	case CoolPlan:
		return "plan_limit"
	case CoolSoft:
		return "soft_rate"
	case CoolErr:
		return "error_threshold"
	}
	return "unknown"
}

// Status 单个账号/Key 对外暴露的状态（脱敏，不含 token）。
type Status struct {
	UID         string    `json:"uid"`
	Nickname    string    `json:"nickname,omitempty"`
	Phone       string    `json:"phone,omitempty"`
	OrgID       string    `json:"org_id,omitempty"`
	ProjectID   string    `json:"project_id,omitempty"`
	HasAPIKey   bool      `json:"has_api_key,omitempty"`
	Realm       string    `json:"realm,omitempty"`
	Cooling     bool      `json:"cooling"`
	Until       time.Time `json:"until,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	Disabled    bool      `json:"disabled"`
	ErrCount    int       `json:"err_count,omitempty"`
	Degraded    int       `json:"degrade_count,omitempty"`
	InFlight    int       `json:"in_flight,omitempty"`
	SessionDead int       `json:"session_dead_fails,omitempty"`
	LastUsedAt  string    `json:"last_used_at,omitempty"`
	LastErrorAt string    `json:"last_error_at,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
}

type entry struct {
	a            *auth.Auth
	disabled     bool
	disabledWhy  string
	until        time.Time
	reason       string
	errCount     int
	degradeCount int
	sessionDead  int
	inFlight     int
	lastUsed     time.Time
	usedSeq      uint64
	lastError    string
	lastErrorAt  time.Time
}

// Limits 池的运行期参数（面板热改，见 ApplyLimits）。
type Limits struct {
	MaxInFlight        int
	BreakerThreshold   int
	BreakerCooldown    time.Duration
	BreakerCooldownMax time.Duration
	DegradeThreshold   int
	DegradeCooldown    time.Duration
	DegradeCooldownMax time.Duration
	IdleWeightPerHour  float64
	IdleWeightMax      float64
	ExpiringSoon       time.Duration
	PlanCooldown       time.Duration
	SoftCooldown       time.Duration
	SoftCooldownMax    time.Duration
	PreferDaily        bool
	DailyTailPoints    int64
}

// DefaultLimits 未配置时的兜底。
func DefaultLimits() Limits {
	return Limits{
		MaxInFlight:        3,
		BreakerThreshold:   3,
		BreakerCooldown:    10 * time.Minute,
		BreakerCooldownMax: 2 * time.Hour,
		DegradeThreshold:   5,
		DegradeCooldown:    10 * time.Minute,
		DegradeCooldownMax: 2 * time.Hour,
		IdleWeightPerHour:  0.5,
		IdleWeightMax:      5,
		ExpiringSoon:       168 * time.Hour,
		PlanCooldown:       12 * time.Hour,
		SoftCooldown:       60 * time.Second,
		SoftCooldownMax:    2 * time.Hour,
	}
}

type stateAccount struct {
	Disabled    bool      `json:"disabled,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	Until       time.Time `json:"until,omitempty"`
	Breaker     int       `json:"breaker_streak,omitempty"`
	Soft        int       `json:"soft_streak,omitempty"`
	Degrade     int       `json:"degrade_count,omitempty"`
	SessDead    int       `json:"session_dead_fails,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
	LastErrorAt time.Time `json:"last_error_at,omitempty"`
}

type stateFile struct {
	Accounts map[string]stateAccount `json:"accounts"`
}

// Pool 账号/Key 池。
type Pool struct {
	mu      sync.RWMutex
	byUID   map[string]*entry
	stateFp string
	lim     Limits
	pickSeq uint64
}

// New 构建池；stateFp 非空时加载旧状态。
func New(stateFp string) *Pool {
	p := &Pool{byUID: map[string]*entry{}, stateFp: stateFp, lim: DefaultLimits()}
	if stateFp != "" {
		p.load()
	}
	return p
}

func (p *Pool) nonce(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return time.Now().UnixNano() % n
}

// ApplyLimits 热改池参数。
func (p *Pool) ApplyLimits(l Limits) {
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

// pickLocked 选池中可用凭证（调用方持写锁）：healthy → 未达在途上限 → 抽签。
func (p *Pool) pickLocked(tried map[string]bool) *entry {
	now := time.Now()
	var cands []*entry
	for uid, e := range p.byUID {
		if tried != nil && tried[uid] {
			continue
		}
		if !e.healthy(now) {
			continue
		}
		if p.lim.MaxInFlight > 0 && e.inFlight >= p.lim.MaxInFlight {
			continue
		}
		cands = append(cands, e)
	}
	if len(cands) == 0 {
		return nil
	}
	// 有 API Key 的凭证优先（SophNet 推理要 scak- Key：没有 Key 的账号只会 401）。
	withKey := make([]*entry, 0, len(cands))
	for _, e := range cands {
		if e.a != nil && e.a.APIKeyValue() != "" {
			withKey = append(withKey, e)
		}
	}
	if len(withKey) > 0 {
		cands = withKey
	}
	// 最小权重 (in-flight, 最近使用) 优先，同权重随机。
	best := cands[0]
	score := func(e *entry) (int, int64) { return e.inFlight, e.lastUsed.UnixNano() }
	for _, e := range cands[1:] {
		bi, bt := score(best)
		ci, ct := score(e)
		if ci < bi || (ci == bi && (ct < bt || (ct == bt && p.nonce(2) == 0))) {
			best = e
		}
	}
	p.pickSeq++
	best.usedSeq = p.pickSeq
	best.lastUsed = now
	return best
}

// PickExcluding 选一个未在 tried 里的可用账号（不占用在途名额，调用方自己 Acquire）。
func (p *Pool) PickExcluding(tried map[string]bool) *auth.Auth {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e := p.pickLocked(tried); e != nil {
		return e.a
	}
	return nil
}

// Pick 选一个可用账号。
func (p *Pool) Pick() *auth.Auth { return p.PickExcluding(nil) }

// Peek 只读探询（不占用名额）。
func (p *Pool) Peek() *auth.Auth { return p.PeekExcluding(nil) }

// PickRealmExcluding 兼容旧签名：SophNet 无地区分池，忽略 realm。
func (p *Pool) PickRealmExcluding(_ string, tried map[string]bool) *auth.Auth {
	return p.PickExcluding(tried)
}

// PeekExcluding 只读探询。
func (p *Pool) PeekExcluding(tried map[string]bool) *auth.Auth {
	return p.PickExcluding(tried)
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

// NoteLatency 记录延迟（同账号可观测性）。
func (p *Pool) NoteLatency(string, int64) {}

// NoteSuccess 成功：清连续错误计数。
func (p *Pool) NoteSuccess(uid string) {
	p.mu.Lock()
	var changed bool
	if e, ok := p.byUID[uid]; ok {
		changed = e.errCount != 0 || e.degradeCount != 0 || e.sessionDead != 0
		e.errCount, e.degradeCount, e.sessionDead = 0, 0, 0
		e.lastError = ""
		e.lastUsed = time.Now()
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
		changed = true
		if p.lim.BreakerThreshold > 0 && e.errCount >= p.lim.BreakerThreshold {
			d := p.breakerCooldownLocked(e.errCount)
			e.until = time.Now().Add(d)
			e.reason = "连续错误熔断"
			e.errCount = 0
		}
	}
	p.mu.Unlock()
	if changed {
		p.save()
	}
}

func (p *Pool) breakerCooldownLocked(streak int) time.Duration {
	d := p.lim.BreakerCooldown
	if d <= 0 {
		d = 10 * time.Minute
	}
	if streak > p.lim.BreakerThreshold {
		steps := streak - p.lim.BreakerThreshold
		if steps > 6 {
			steps = 6
		}
		d <<= steps
	}
	if p.lim.BreakerCooldownMax > 0 && d > p.lim.BreakerCooldownMax {
		d = p.lim.BreakerCooldownMax
	}
	return d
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
			e.until = time.Now().Add(p.lim.DegradeCooldown)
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

// CooldownSoft 软冷却（429/限流）。
func (p *Pool) CooldownSoft(uid, reason string, retryAfter time.Duration) {
	d := p.lim.SoftCooldown
	if d <= 0 {
		d = 60 * time.Second
	}
	if retryAfter > d {
		d = retryAfter
	}
	if p.lim.SoftCooldownMax > 0 && d > p.lim.SoftCooldownMax {
		d = p.lim.SoftCooldownMax
	}
	p.setUntil(uid, d, reason, "soft")
}

// CooldownPlan 额度不足冷却。
func (p *Pool) CooldownPlan(uid string) {
	d := p.lim.PlanCooldown
	if d <= 0 {
		d = 12 * time.Hour
	}
	p.setUntil(uid, d, "额度不足或服务不可用", "plan")
}

// Cooldown 通用冷却。
func (p *Pool) Cooldown(uid string, kind CoolKind, d time.Duration, reason string) {
	p.setUntil(uid, d, reason, kind.String())
}

func (p *Pool) setUntil(uid string, d time.Duration, reason, kind string) {
	p.mu.Lock()
	if e, ok := p.byUID[uid]; ok {
		until := time.Now().Add(d)
		if e.until.Before(until) {
			e.until = until
			e.reason = reason
		}
		e.lastErrorAt = time.Now()
		_ = kind
	}
	p.mu.Unlock()
	p.save()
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
	}
	p.mu.Unlock()
	if ok {
		p.save()
	}
	return ok
}

// ClearCooldown 清冷却。
func (p *Pool) ClearCooldown(uid string) bool {
	p.mu.Lock()
	e, ok := p.byUID[uid]
	if ok {
		e.until, e.reason = time.Time{}, ""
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
		UID:         uid,
		Nickname:    e.a.Nickname,
		Phone:       e.a.Phone,
		OrgID:       e.a.OrgID,
		ProjectID:   e.a.ProjectID,
		HasAPIKey:   e.a.APIKeyValue() != "",
		Realm:       RegionCN,
		Cooling:     !e.until.IsZero() && time.Now().Before(e.until),
		Disabled:    e.disabled,
		ErrCount:    e.errCount,
		Degraded:    e.degradeCount,
		InFlight:    e.inFlight,
		SessionDead: e.sessionDead,
		LastError:   e.lastError,
	}
	st.Until = e.until
	st.Reason = e.reason
	if st.Disabled && st.Reason == "" {
		st.Reason = e.disabledWhy
	}
	if !e.lastUsed.IsZero() {
		st.LastUsedAt = e.lastUsed.Format(time.RFC3339)
	}
	if !e.lastErrorAt.IsZero() {
		st.LastErrorAt = e.lastErrorAt.Format(time.RFC3339)
	}
	return st
}

// RegionCN 兼容符号。
const RegionCN = "cn"

// load 读 state.json 并套到已加载的账号上。
func (p *Pool) load() {
	raw, err := os.ReadFile(p.stateFp)
	if err != nil {
		return
	}
	var sf stateFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for uid, sa := range sf.Accounts {
		e, ok := p.byUID[uid]
		if !ok {
			e = &entry{}
			p.byUID[uid] = e
		}
		e.disabled, e.disabledWhy, e.until, e.reason = sa.Disabled, sa.Reason, sa.Until, sa.Reason
		e.errCount, e.degradeCount, e.sessionDead = sa.Breaker, sa.Degrade, sa.SessDead
		e.lastError, e.lastErrorAt = sa.LastError, sa.LastErrorAt
	}
}

// save 持久化池状态（尽力而为；失败不影响服务）。
func (p *Pool) save() {
	if p.stateFp == "" {
		return
	}
	p.mu.RLock()
	sf := stateFile{Accounts: map[string]stateAccount{}}
	for uid, e := range p.byUID {
		sf.Accounts[uid] = stateAccount{
			Disabled: e.disabled, Reason: reasonOf(e), Until: e.until,
			Breaker: e.errCount, Degrade: e.degradeCount, SessDead: e.sessionDead,
			LastError: e.lastError, LastErrorAt: e.lastErrorAt,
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
	_ = os.WriteFile(p.stateFp, data, 0o600)
}

func reasonOf(e *entry) string {
	if e.disabled && e.disabledWhy != "" {
		return e.disabledWhy
	}
	return e.reason
}
