// Package panel SophNet 同进程管理面板：账号（会话）与 API Key 管理、余额、模型、配置、日志。
package panel

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/httpauth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/reqlog"
	"github.com/jornlin/sophnet2api-panel/internal/scheduler"
	"github.com/jornlin/sophnet2api-panel/internal/session"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
	"github.com/jornlin/sophnet2api-panel/internal/usage"
)

// Config 面板依赖。
type Config struct {
	Pool      *pool.Pool
	Upstream  *sophnet.Client
	Scheduler *scheduler.Scheduler
	AuthDir   string
	StateFile string // 池状态文件路径（data/state.json）；签到状态存同目录 checkin_state.json
	APIKey    string
	Version   string
	Logs      *Ring
	Models    func() []map[string]any
	// SophteamStatus 可选：Sophteam Team 桥状态（启用/受限账号/受限额度/模型）。
	SophteamStatus func() map[string]any
	Usage          *usage.Recorder
	RequestLog     *reqlog.Recorder
	ConfigPath     string
	LoadConfig     func() (any, error)
	SaveConfig     func(raw []byte) ([]string, error)
	Session        *session.Router
}

// Panel 挂在 /panel/ 下。
type Panel struct {
	cfg     Config
	mux     *http.ServeMux
	started time.Time
	logs    *Ring

	keyMu  sync.RWMutex
	apiKey string

	balanceMu   sync.Mutex
	lastBalance map[string]*sophnet.Balance
	balanceAt   map[string]time.Time
	// balanceAlert 记录哪些账号最近一次刷新触发了「可用余额 < 阈值」预警。
	balanceAlert map[string]bool

	// profileMu/profileAt 限流后台的「用户中心资料」回填（每账号最多 N 分钟一次）。
	profileMu sync.Mutex
	profileAt map[string]time.Time

	// 全账号聚合接口的内存缓存（TTL + single-flight），避免每次切页都全量拉上游。
	// inviteCache：邀请/签到汇总（签到/领取/提现/兑换后失效）；
	// dashCache：各账号 billing_board 看板（余额刷新后失效）；
	// billingCache：全账号区间账单（按 begin|end 分键；TTL 内命中，?refresh=1 强制刷新）。
	inviteCache  panelResourceCache
	dashCache    panelResourceCache
	billingCache panelResourceCache

	batch *BatchManager
	// checkin 当天签到/提现进度：批量签到、批量提现直接跳过已处理账号。
	checkin *checkinDaily
	// probeMu 串行化账号模型能力探测（手动批量 / 定时循环互斥）。
	probeMu sync.Mutex
}

// New 构建面板。
func New(cfg Config) *Panel {
	if cfg.Logs == nil {
		cfg.Logs = NewRing(400)
	}
	p := &Panel{
		cfg: cfg, mux: http.NewServeMux(), started: time.Now(), logs: cfg.Logs,
		apiKey:      cfg.APIKey,
		lastBalance: map[string]*sophnet.Balance{}, balanceAt: map[string]time.Time{},
		balanceAlert: map[string]bool{},
		profileAt:    map[string]time.Time{},
		batch:        newBatchManager(),
		checkin:      newCheckinDaily(cfg.StateFile),
	}
	p.mux.HandleFunc("GET /panel/{$}", p.index)
	p.mux.HandleFunc("GET /panel/app.js", p.appScript)
	p.mux.HandleFunc("GET /panel/theme.js", p.themeScript)

	// 概览 / 配置 / 日志
	p.mux.HandleFunc("GET /panel/api/overview", p.withAuth(p.overview))
	p.mux.HandleFunc("GET /panel/api/config", p.withAuth(p.getConfig))
	p.mux.HandleFunc("POST /panel/api/config", p.withAuth(p.saveConfig))
	p.mux.HandleFunc("GET /panel/api/logs", p.withAuth(p.logsHandler))
	p.mux.HandleFunc("GET /panel/api/request_logs", p.withAuth(p.requestLogs))

	// 账号（会话）生命周期
	p.mux.HandleFunc("POST /panel/api/login/device/start", p.withAuth(p.deviceStart))
	p.mux.HandleFunc("POST /panel/api/login/device/poll", p.withAuth(p.devicePoll))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/json", p.withAuth(p.accountCredential))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/key", p.withAuth(p.accountKeyGet))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/password", p.withAuth(p.accountPasswordGet))
	p.mux.HandleFunc("PUT /panel/api/accounts/{uid}/password", p.withAuth(p.accountPasswordSet))
	p.mux.HandleFunc("DELETE /panel/api/accounts/{uid}/password", p.withAuth(p.accountPasswordClear))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/password/change", p.withAuth(p.accountPasswordChange))
	p.mux.HandleFunc("POST /panel/api/password/first-set-all", p.withAuth(p.passwordFirstSetAll))
	p.mux.HandleFunc("POST /panel/api/accounts/import", p.withAuth(p.accountImport))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/refresh", p.withAuth(p.accountRefresh))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/disable", p.withAuth(p.accountDisable))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/enable", p.withAuth(p.accountEnable))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/priority", p.withAuth(p.accountPriority))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/remove", p.withAuth(p.accountRemove))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/clear-cooldown", p.withAuth(p.accountClear))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/balance", p.withAuth(p.accountBalance))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/balance", p.withAuth(p.accountBalance))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/key", p.withAuth(p.accountCreateKey))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/key/with-reauth", p.withAuth(p.accountCreateKeyWithReauth))
	p.mux.HandleFunc("PUT /panel/api/accounts/{uid}/key", p.withAuth(p.accountSetKey))
	p.mux.HandleFunc("DELETE /panel/api/accounts/{uid}/key", p.withAuth(p.accountClearKey))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/key/use", p.withAuth(p.accountKeyUse))
	p.mux.HandleFunc("DELETE /panel/api/accounts/{uid}/key/record", p.withAuth(p.accountKeyRecordDelete))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/reauth/options", p.withAuth(p.accountReauthOptions))

	// 余额 / 用量 / 模型
	p.mux.HandleFunc("POST /panel/api/balance", p.withAuth(p.balanceAll))
	p.mux.HandleFunc("GET /panel/api/batch/progress", p.withAuth(p.batchProgress))
	p.mux.HandleFunc("GET /panel/api/balance", p.withAuth(p.balanceGet))
	p.mux.HandleFunc("GET /panel/api/dashboard", p.withAuth(p.dashboard))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/threshold", p.withAuth(p.accountThreshold))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/deactivate", p.withAuth(p.accountDeactivate))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/restore", p.withAuth(p.accountRestore))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/keys", p.withAuth(p.accountKeys))
	p.mux.HandleFunc("DELETE /panel/api/accounts/{uid}/keys/{id}", p.withAuth(p.accountKeyDelete))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/keys/{id}/with-reauth", p.withAuth(p.accountKeyDeleteWithReauth))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/me", p.withAuth(p.accountMe))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/balance/details", p.withAuth(p.accountBalanceDetails))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/billing_month", p.withAuth(p.accountBillingMonth))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/key/test", p.withAuth(p.accountKeyTest))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/selftest", p.withAuth(p.accountSelfTest))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/verify", p.withAuth(p.accountVerify))
	p.mux.HandleFunc("POST /panel/api/accounts/verify-all", p.withAuth(p.accountsVerifyAll))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/invite", p.withAuth(p.accountInvite))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/checkin", p.withAuth(p.accountCheckin))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/checkin/do", p.withAuth(p.accountCheckinDo))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/checkin/task/claim", p.withAuth(p.accountCheckinClaim))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/checkin/withdraw", p.withAuth(p.accountCheckinWithdraw))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/checkin/transactions", p.withAuth(p.accountCheckinTxns))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/reward/exchange", p.withAuth(p.accountRewardExchange))
	p.mux.HandleFunc("GET /panel/api/invite", p.withAuth(p.inviteAll))
	p.mux.HandleFunc("POST /panel/api/checkin/do-all", p.withAuth(p.checkinDoAll))
	p.mux.HandleFunc("POST /panel/api/checkin/task/claim-all", p.withAuth(p.checkinClaimAll))
	p.mux.HandleFunc("POST /panel/api/checkin/withdraw-all", p.withAuth(p.checkinWithdrawAll))
	p.mux.HandleFunc("POST /panel/api/reward/exchange-all", p.withAuth(p.rewardExchangeAll))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/billing", p.withAuth(p.accountBilling))
	p.mux.HandleFunc("GET /panel/api/billing", p.withAuth(p.billingAll))
	p.mux.HandleFunc("GET /panel/api/usage", p.withAuth(p.usageView))
	p.mux.HandleFunc("GET /panel/api/models", p.withAuth(p.models))
	p.mux.HandleFunc("GET /panel/api/sophteam", p.withAuth(p.sophteamStatus))
	p.mux.HandleFunc("POST /panel/api/models/probe", p.withAuth(p.modelsProbe))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/models/refresh", p.withAuth(p.accountModelsRefresh))

	return p
}

func (p *Panel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setSecurityHeaders(w)
	p.mux.ServeHTTP(w, r)
}

func (p *Panel) authorized(r *http.Request) bool {
	want := p.key()
	if want == "" {
		if !isLoopback(r) {
			return false
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			return true
		}
		return sameOrigin(r)
	}
	return httpauth.VerifyBearer(r, want)
}

func (p *Panel) key() string {
	p.keyMu.RLock()
	defer p.keyMu.RUnlock()
	return p.apiKey
}

// ApplyAPIKey 换面板密钥（面板保存配置改了 api_key 时调用）。
func (p *Panel) ApplyAPIKey(k string) {
	p.keyMu.Lock()
	p.apiKey = k
	p.keyMu.Unlock()
}

func sameOrigin(r *http.Request) bool {
	ref := r.Header.Get("Origin")
	if ref == "" {
		ref = r.Header.Get("Referer")
	}
	if ref == "" {
		return true
	}
	u, err := url.Parse(ref)
	if err != nil {
		return false
	}
	h := u.Hostname()
	if hh, _, err := net.SplitHostPort(r.Host); err == nil {
		return strings.EqualFold(h, hh)
	}
	return strings.EqualFold(h, r.Host)
}

func isLoopback(r *http.Request) bool {
	if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-Ip") != "" || r.Header.Get("Forwarded") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (p *Panel) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !p.authorized(r) {
			writeErr(w, http.StatusUnauthorized, "missing or invalid API key")
			return
		}
		next(w, r)
	}
}

// ---------------------------------------------------------------------------
// 概览

type accountRow struct {
	pool.Status
	Usage *usage.Agg `json:"usage,omitempty"`
	// UsageLast* 最近一次成功样本（来自 usage 台账）：耗时 / 吐字速率，
	// 与 Usage 累计值同屏显示（账号池「799次 184.8M tok 3.38s 64.9/s」的后两项）。
	UsageLastLatMs int64   `json:"usage_last_latency_ms,omitempty"`
	UsageLastTPS   float64 `json:"usage_last_tokens_per_second,omitempty"`
	// UsageLastOK 台账记录的最后一次成功时间（RFC3339）；pool 的 last_success_at 丢失时兜底。
	UsageLastOK string           `json:"usage_last_ok,omitempty"`
	Balance     *sophnet.Balance `json:"balance,omitempty"`
	BalancedAt  string           `json:"balanced_at,omitempty"`
	// APIKeyHint 网关在用 Key 的打码形态（前 4 尾 4），永远不回显完整 Key。
	APIKeyHint string `json:"api_key_hint,omitempty"`
	// TokenState 会话态：ok / expiring（5 分钟内到期）/ expired（已过期）/ unknown。
	TokenState     string `json:"token_state,omitempty"`
	Expires        string `json:"expires,omitempty"`
	RefreshExpires string `json:"refresh_expires,omitempty"`
	CreatedAt      string `json:"created_at,omitempty"`
	Note           string `json:"note,omitempty"`
	// KeyState 闭环状态：ready（网关有可用 Key）/ missing（清楚了但没有 Key）。
	KeyState string `json:"key_state,omitempty"`
	// BalanceAlert 最近一次刷新时 API 可用余额（不含限 SophTeam 的信控）低于阈值。
	BalanceAlert bool `json:"balance_alert,omitempty"`
	// HasPassword 是否在本地保存了账号登录密码（不返回明文）。
	HasPassword bool `json:"has_password,omitempty"`
	// PasswordSetAt 最近一次通过面板设置/修改密码的时间（RFC3339）。
	PasswordSetAt string `json:"password_set_at,omitempty"`
}

// maskKey 把 Key 打码成「前 4 + **** + 后 4」；太短整串打码，绝不回显完整值。
func maskKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return ""
	}
	if len(k) <= 10 {
		return "****"
	}
	return k[:4] + "****" + k[len(k)-4:]
}

// tokenStateOf 按 expires 给出会话状态。
// SophNet 会话 token 有效期约 2 小时，自动续期在到期前 10 分钟触发（sessionRefreshSkew），
// 所以正常情况下不会进入 expiring；只有临近到期（<5 分钟）仍未被续期时才提示「即将到期」。
func tokenStateOf(expires string) string {
	if expires == "" {
		return "unknown"
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		t, err := time.Parse(layout, expires)
		if err != nil {
			continue
		}
		now := time.Now()
		switch {
		case t.Before(now):
			return "expired"
		case t.Before(now.Add(5 * time.Minute)):
			return "expiring"
		default:
			return "ok"
		}
	}
	return "unknown"
}

func (p *Panel) overview(w http.ResponseWriter, r *http.Request) { p.writeOverview(w) }

func (p *Panel) writeOverview(w http.ResponseWriter) {
	now := time.Now()
	nicks := map[string]string{}
	for _, st := range p.cfg.Pool.List() {
		if a := p.cfg.Pool.AuthByUID(st.UID); a != nil {
			if d := a.Snapshot(); d.Nickname != "" {
				nicks[d.UID] = d.Nickname
			}
		}
	}
	var usageLife map[string]*usage.Agg
	var usageKeyed map[string]*usage.KeyedAgg
	if p.cfg.Usage != nil {
		snap := p.cfg.Usage.Snapshot(0, nicks)
		usageLife = map[string]*usage.Agg{}
		usageKeyed = map[string]*usage.KeyedAgg{}
		for i := range snap.ByAccount {
			if snap.ByAccount[i].Life != nil {
				usageLife[snap.ByAccount[i].Key] = snap.ByAccount[i].Life
			}
			kp := snap.ByAccount[i]
			usageKeyed[kp.Key] = &kp
		}
	}
	var accounts []accountRow
	for _, st := range p.cfg.Pool.List() {
		row := accountRow{Status: st, KeyState: "missing"}
		if a := p.cfg.Pool.AuthByUID(st.UID); a != nil {
			d := a.Snapshot()
			row.APIKeyHint = maskKey(d.APIKey)
			row.TokenState = tokenStateOf(d.Expires)
			row.Expires = d.Expires
			row.RefreshExpires = d.RefreshExpires
			row.CreatedAt = d.CreatedAt
			row.Note = d.Note
			row.HasPassword = strings.TrimSpace(d.Password) != ""
			row.PasswordSetAt = d.PasswordSetAt
			if d.APIKey != "" {
				row.KeyState = "ready"
			}
			p.syncProfile(a)
		}
		p.balanceMu.Lock()
		row.Balance = p.lastBalance[st.UID]
		if t, ok := p.balanceAt[st.UID]; ok {
			row.BalancedAt = t.Format(time.RFC3339)
		}
		row.BalanceAlert = p.balanceAlert[st.UID]
		p.balanceMu.Unlock()
		if life, ok := usageLife[st.UID]; ok && life != nil {
			row.Usage = life
		}
		if ka, ok := usageKeyed[st.UID]; ok && ka != nil {
			row.UsageLastLatMs = ka.LastLatMs
			row.UsageLastTPS = ka.LastTPS
			if !ka.LastOK.IsZero() {
				row.UsageLastOK = ka.LastOK.Format(time.RFC3339)
			}
		}
		accounts = append(accounts, row)
	}
	health := "ok"
	disabled, cooling, inflight, ready := 0, 0, 0, 0
	for _, a := range accounts {
		if a.Disabled {
			disabled++
		}
		if a.Cooling {
			cooling++
		}
		if a.KeyState == "ready" {
			ready++
		}
		inflight += a.InFlight
	}
	if len(accounts) == 0 {
		health = "empty"
	}
	schedStatus := scheduler.Status{}
	if p.cfg.Scheduler != nil {
		schedStatus = p.cfg.Scheduler.Status()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    p.cfg.Version,
		"uptime_sec": int64(now.Sub(p.started).Seconds()),
		"health":     health,
		"accounts":   accounts,
		"stats": map[string]any{
			"accounts": len(accounts), "disabled": disabled, "cooling": cooling,
			"in_flight": inflight, "keys_ready": ready,
		},
		"scheduler":   schedStatus,
		"api_key_set": p.key() != "",
	})
}

// ---------------------------------------------------------------------------
// 配置

func (p *Panel) getConfig(w http.ResponseWriter, r *http.Request) {
	if p.cfg.LoadConfig == nil {
		writeErr(w, http.StatusNotImplemented, "config not available")
		return
	}
	cfg, err := p.cfg.LoadConfig()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (p *Panel) saveConfig(w http.ResponseWriter, r *http.Request) {
	if p.cfg.SaveConfig == nil {
		writeErr(w, http.StatusNotImplemented, "config save not available")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body: "+err.Error())
		return
	}
	restart, err := p.cfg.SaveConfig(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restart_fields": restart})
}

// requestLogs 请求记录：支持筛选 + 排序 + 分页。
// 老调用方（无 page/sort 参数）行为不变：按时间倒序返回最近 limit 条。
func (p *Panel) requestLogs(w http.ResponseWriter, r *http.Request) {
	if p.cfg.RequestLog == nil {
		writeErr(w, http.StatusNotImplemented, "request logger not available")
		return
	}
	q := r.URL.Query()
	limit := 200
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	page := 1
	if v, err := strconv.Atoi(q.Get("page")); err == nil && v > 0 {
		page = v
	}
	sortKey := q.Get("sort")
	if sortKey == "" {
		sortKey = "time"
	}
	order := strings.ToLower(q.Get("order"))
	flt := reqlog.Filter{
		Channel:   q.Get("channel"),
		Outcome:   q.Get("outcome"),
		Account:   q.Get("account"),
		Model:     q.Get("model"),
		ClientIP:  q.Get("client_ip"),
		UserAgent: q.Get("user_agent"),
		Retried:   q.Get("retried"),
		From:      parseTimeParam(q.Get("from")),
		To:        parseTimeParam(q.Get("to")),
	}
	if kw := strings.TrimSpace(q.Get("q")); kw != "" {
		flt.Raw = kw
	}
	snap := p.cfg.RequestLog.Snapshot()
	// 统一多读到上限再在内存里排序、切页，避免排序/筛选后分页缺行。
	readLimit := 1000
	entries, err := p.cfg.RequestLog.ReadArchive(readLimit, flt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 归档关闭、或归档刚启用但分片还没落盘（异步写）时，回落到进程内最近事件，
	// 否则「请求记录」页会出现「进程内完成 3 条但列表为 0」的空窗。
	archived := snap.Archive.Enabled
	if archived && len(entries) == 0 && len(snap.Recent) > 0 {
		entries = make([]reqlog.Event, 0, len(snap.Recent))
		for _, e := range snap.Recent {
			if flt.Match(e) {
				entries = append(entries, e)
			}
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Time.After(entries[j].Time) })
		if len(entries) > readLimit && readLimit > 0 {
			entries = entries[:readLimit]
		}
		archived = false
	} else if !archived {
		entries = entries[:0]
		for _, e := range snap.Recent {
			if flt.Match(e) {
				entries = append(entries, e)
			}
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].Time.After(entries[j].Time) })
		if len(entries) > readLimit && readLimit > 0 {
			entries = entries[:readLimit]
		}
	}
	total := len(entries)
	sortEvents(entries, sortKey, order != "" && order != "asc")
	start := (page - 1) * limit
	if start > len(entries) {
		start = len(entries)
	}
	end := start + limit
	if end > len(entries) {
		end = len(entries)
	}
	paged := entries[start:end]
	if paged == nil {
		paged = []reqlog.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"metrics": snap, "entries": paged, "limit": limit, "total": total,
		"page": page, "pages": pageCount(total, limit), "archived": archived,
	})
}

// sortEvents 按字段排序；desc=true 降序。零值排在同序末位。
func sortEvents(es []reqlog.Event, key string, desc bool) {
	less := func(i, j int) bool { return es[i].Time.Before(es[j].Time) }
	switch key {
	case "status":
		less = func(i, j int) bool { return es[i].Status < es[j].Status }
	case "duration":
		less = func(i, j int) bool { return es[i].DurationMs < es[j].DurationMs }
	case "ttfb":
		less = func(i, j int) bool { return es[i].TTFBMs < es[j].TTFBMs }
	case "total_tokens", "tokens":
		less = func(i, j int) bool { return es[i].TotalTokens < es[j].TotalTokens }
	case "attempts":
		less = func(i, j int) bool { return es[i].Attempts < es[j].Attempts }
	case "model":
		less = func(i, j int) bool { return strings.ToLower(es[i].Model) < strings.ToLower(es[j].Model) }
	case "account":
		less = func(i, j int) bool { return es[i].Account < es[j].Account }
	case "path":
		less = func(i, j int) bool { return es[i].Path < es[j].Path }
	case "channel":
		less = func(i, j int) bool { return es[i].Channel < es[j].Channel }
	}
	sort.SliceStable(es, func(i, j int) bool {
		if desc {
			return less(j, i)
		}
		return less(i, j)
	})
}

func pageCount(total, size int) int {
	if size <= 0 || total <= 0 {
		return 0
	}
	return (total + size - 1) / size
}

// parseTimeParam 解析时间区间参数：unix 秒/毫秒 / RFC3339 / 本地 "2006-01-02T15:04"。
func parseTimeParam(v string) time.Time {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		if n <= 0 {
			return time.Time{}
		}
		if n < 1e12 {
			n *= 1000
		}
		return time.UnixMilli(n)
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

// sophteamStatus Sophteam Team 桥状态（面板「系统设置」状态条用）。
func (p *Panel) sophteamStatus(w http.ResponseWriter, r *http.Request) {
	if p.cfg.SophteamStatus == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "models": []string{}})
		return
	}
	writeJSON(w, http.StatusOK, p.cfg.SophteamStatus())
}

func (p *Panel) logsHandler(w http.ResponseWriter, r *http.Request) {
	logs := p.logs.Snapshot()
	if logs == nil {
		logs = []LogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

// ---------------------------------------------------------------------------
// 账号 —— 设备授权登录（短信/密码登录上游强制人机验证，已移除）

func (p *Panel) deviceStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Client string `json:"client"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	da, err := p.cfg.Upstream.DeviceAuthStart(in.Client)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, da)
}

func (p *Panel) devicePoll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceCode string `json:"deviceCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.DeviceCode == "" {
		writeErr(w, http.StatusBadRequest, "deviceCode 必填")
		return
	}
	lr, err := p.cfg.Upstream.DeviceAuthPoll(in.DeviceCode)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	p.finishLogin(w, lr)
}

// existingAccount 取同 uid 的已有账号（内存池优先，其次磁盘文件）。
func (p *Panel) existingAccount(uid string) *auth.Auth {
	if uid == "" {
		return nil
	}
	if a := p.cfg.Pool.AuthByUID(uid); a != nil {
		return a
	}
	if p.cfg.AuthDir != "" {
		raw, err := os.ReadFile(filepath.Join(p.cfg.AuthDir, auth.FileNameFor(uid)))
		if err == nil {
			if a, err := auth.Parse(raw); err == nil {
				return a
			}
		}
	}
	return nil
}

// finishLogin 把登录结果落成账号文件并入池。
func (p *Panel) finishLogin(w http.ResponseWriter, lr *sophnet.LoginResult) {
	if lr == nil || lr.Token == "" {
		writeErr(w, http.StatusBadGateway, "登录响应缺少 token")
		return
	}
	uid := ""
	if lr.UserInfo != nil {
		if v, ok := lr.UserInfo["id"]; ok {
			uid = fmt.Sprintf("%v", v)
		}
	}
	if uid == "" {
		uid = auth.JWTUserID(lr.Token)
	}
	if uid == "" {
		uid = auth.NewFileKey()
	}
	// 同 uid 已有账号时合并：保留原 api_key / org / project / created_at，只更新会话与资料。
	// （否则重新登录会把上次建的 scak- API Key 覆盖没了。）
	var acct *auth.Auth
	if ex := p.existingAccount(uid); ex != nil {
		acct = ex
		acct.SetSession(lr.Token, lr.RefreshToken, lr.Expires, lr.RefreshExpires)
		acct.Lock()
		acct.UserInfo = lr.UserInfo
		acct.LastRefresh = time.Now().Format(time.RFC3339)
		if acct.CreatedAt == "" {
			acct.CreatedAt = time.Now().Format(time.RFC3339)
		}
		acct.Unlock()
	} else {
		acct = &auth.Auth{Data: auth.Data{
			UID: uid, Token: lr.Token, RefreshToken: lr.RefreshToken,
			Expires: lr.Expires, RefreshExpires: lr.RefreshExpires,
			UserInfo: lr.UserInfo, CreatedAt: time.Now().Format(time.RFC3339),
			LastRefresh: time.Now().Format(time.RFC3339),
		}}
	}
	if n := userInfoName(lr.UserInfo); n != "" {
		acct.Nickname = n
	}
	if ph := userInfoStr(lr.UserInfo, "phoneNumber"); ph != "" {
		acct.Phone = ph
	}
	acct.FilePath = filepath.Join(p.cfg.AuthDir, auth.FileNameFor(uid))
	if err := acct.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "落盘账号失败: "+err.Error())
		return
	}
	// 补全 org/project 上下文（失败不阻塞登录）。
	if err := p.cfg.Upstream.EnsureContext(acct); err == nil {
		_ = acct.SaveAtomic()
	}
	p.cfg.Pool.Add(acct)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "uid": uid, "nickname": acct.Nickname,
		"org_id": acct.OrgID, "project_id": acct.ProjectID,
	})
}

func (p *Panel) accountCredential(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	snap := a.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "json": snap})
}

func (p *Panel) accountImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body: "+err.Error())
		return
	}
	// body 允许是 {json:"..."} 或原始账号 JSON。
	raw := body
	var wrap struct {
		JSON string `json:"json"`
	}
	if json.Unmarshal(body, &wrap) == nil && strings.TrimSpace(wrap.JSON) != "" {
		raw = []byte(wrap.JSON)
	}
	acct, err := auth.Parse(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "解析账号 JSON 失败: "+err.Error())
		return
	}
	// 只带 refreshToken 的格式（如浏览器存储的裸对象）：用 refreshToken 换一次 access token。
	if acct.TokenValue() == "" && acct.CanRefresh() {
		if err := p.cfg.Upstream.RefreshToken(acct); err != nil {
			writeErr(w, http.StatusBadGateway, "用 refreshToken 换取会话失败: "+publicErr(err))
			return
		}
	}
	// 合并：导入没带的 api_key/上下文，保留已有账号里的值（避免「只导入 token」把 Key 冲掉）。
	if ex := p.existingAccount(acct.UID); ex != nil {
		if acct.APIKeyValue() == "" {
			if k := ex.APIKeyValue(); k != "" {
				acct.SetAPIKey(k)
			}
		}
		if acct.OrgID == "" || acct.ProjectID == "" {
			if ex.OrgID != "" && acct.OrgID == "" {
				acct.OrgID, acct.OrgUUID = ex.OrgID, ex.OrgUUID
			}
			if ex.ProjectID != "" && acct.ProjectID == "" {
				acct.ProjectID, acct.ProjectUUID = ex.ProjectID, ex.ProjectUUID
			}
		}
		if ex.CreatedAt != "" {
			acct.CreatedAt = ex.CreatedAt
		}
	}
	if strings.TrimSpace(acct.CreatedAt) == "" {
		acct.CreatedAt = time.Now().Format(time.RFC3339)
	}
	acct.FilePath = filepath.Join(p.cfg.AuthDir, auth.FileNameFor(acct.UID))
	if err := acct.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	p.cfg.Pool.Add(acct)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uid": acct.UID, "nickname": acct.Nickname})
}

func (p *Panel) accountRefresh(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if !a.CanRefresh() {
		writeErr(w, http.StatusBadRequest, "该账号没有 refreshToken，无法续期")
		return
	}
	if err := p.cfg.Upstream.RefreshToken(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "expires": a.Expires, "refresh_expires": a.RefreshExpires})
}

func (p *Panel) accountClear(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	if !p.cfg.Pool.ClearCooldown(uid) {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) accountDisable(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	p.cfg.Pool.Disable(uid, "面板手动禁用")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) accountEnable(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	p.cfg.Pool.Enable(uid)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// accountPriority 设置/取消「优先消耗」：优先级账号可用时只会从它们里选，直至全部冷却/禁用/满在途。
func (p *Panel) accountPriority(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.On == nil {
		writeErr(w, http.StatusBadRequest, "缺少 on 字段")
		return
	}
	on := *body.On
	was := p.cfg.Pool.IsPriority(uid)
	if !p.cfg.Pool.SetPriority(uid, on) {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if was != on && p.cfg.Session != nil {
		// 优先集合变了：清掉旧的会话粘性，新请求按新优先级重新选号。
		p.cfg.Session.UnbindAll()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "priority": on})
}

func (p *Panel) accountRemove(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	if a := p.cfg.Pool.AuthByUID(uid); a != nil && a.FilePath != "" {
		_ = os.Remove(a.FilePath)
	}
	p.cfg.Pool.Remove(uid)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) accountBalance(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	b, err := p.refreshBalance(a)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "balance": b})
}

// accountCreateKey 为账号重建 API Key：先删掉项目下全部旧 Key，稍等后再创建新 Key 并绑定。
// 上游列表接口只回打码串、拿不到明文，新建前先清空可避免项目里越堆越多失效 Key；
// 每次删/建之间留一点延迟，避免触发上游风控。新明文只回这一次，立即落盘 accounts/<uid>.json。
// 上游返回 SUDO_REQUIRED（删 Key 为 46001，建 Key 为 460）时回 202 + sudu_required，前端引导走二次验证。
func (p *Panel) accountCreateKey(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	key, deleted, failed, reused, err := p.rebuildAccountKey(a)
	if err != nil {
		writeKeyRebuildErr(w, err, "需要二次验证：先到官方控制台「验证身份」，或完成 re-auth 验证后再创建 Key")
		return
	}
	msg := "已删除旧 Key " + strconv.Itoa(deleted) + " 把，新 Key 已创建并写入账号文件"
	if reused {
		msg = "新 Key 创建失败，已复用本地旧 Key（仍可用）；已删除旧 Key " + strconv.Itoa(deleted) + " 把"
	} else if failed > 0 {
		msg = "旧 Key 删除失败 " + strconv.Itoa(failed) + " 把（已保留），新 Key 已创建并写入账号文件"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted, "delete_failed": failed, "reused": reused, "api_key": key, "message": msg})
}

// writeKeyRebuildErr 统一输出重建 Key 的错误：SUDO 转 202 引导重验证，带状态码错误按码输出，其余 502。
func writeKeyRebuildErr(w http.ResponseWriter, err error, sudoMsg string) {
	if errors.Is(err, errKeyRebuildSudo) {
		writeJSON(w, http.StatusAccepted, map[string]any{"sudu_required": true, "message": sudoMsg})
		return
	}
	var ke *keyRebuildError
	if errors.As(err, &ke) {
		writeErr(w, ke.status, ke.msg)
		return
	}
	writeErr(w, http.StatusBadGateway, publicErr(err))
}

// 删/建 Key 之间的延迟，避免连续写操作触发上游风控；测试里可调小。
var (
	keyDeleteDelay = 800 * time.Millisecond
	keyCreateDelay = 1500 * time.Millisecond
)

var errKeyRebuildSudo = errors.New("SUDO_REQUIRED")

// keyRebuildError 携带 HTTP 状态码（如 400/500），由 writeErr 输出。
type keyRebuildError struct {
	status int
	msg    string
}

func (e *keyRebuildError) Error() string { return e.msg }

// rebuildAccountKey 清空项目下全部旧 Key 后新建一把并落盘。
// 删除不是强依赖：某把旧 Key 删不掉（如上游 HTTP 400 / 正被占用 / 二次验证）时，
// 不中断主流程——记录失败、保留本地已有明文（复用旧 Key 保底），再尝试创建新 Key；
// 最终必须拿到一把可用 Key（新创建优先，创建失败则回退到旧本地 Key）。
// 返回：最终绑定的 Key、删除成功的旧 Key 数、删除失败的旧 Key 数、
// reused（true = 新 Key 创建失败，回退了本地旧 Key）、error。
func (p *Panel) rebuildAccountKey(a *auth.Auth) (string, int, int, bool, error) {
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		return "", 0, 0, false, err
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		return "", 0, 0, false, err
	}
	if a.ProjectID == "" {
		return "", 0, 0, false, &keyRebuildError{status: http.StatusBadRequest, msg: "账号没有项目上下文"}
	}
	list, err := p.cfg.Upstream.KeyList(a.TokenValue(), a.ProjectID)
	if err != nil {
		return "", 0, 0, false, err
	}
	deleted, failed := 0, 0
	sudoRequired := false
	// deletedIDs 记录真正删掉的 Key 打码值/ID，用于只清理对应的本地明文（没删掉的旧 Key 保留本地明文）。
	deletedIDs := map[string]bool{}
	for i := range list {
		if i > 0 {
			time.Sleep(keyDeleteDelay)
		}
		if err := p.cfg.Upstream.DeleteAccountKey(a.TokenValue(), list[i].ID); err != nil {
			var be *sophnet.BusinessError
			if errors.As(err, &be) && be.Code == 46001 {
				sudoRequired = true
			}
			failed++
			continue // 删不掉不中断，继续尝试后面的 Key
		}
		deletedIDs[list[i].ID] = true
		deleted++
	}
	oldLocal := a.APIKeyValue()
	if deleted > 0 {
		// 只移除「上游已确认删除」的本地明文；没删掉的旧 Key 仍保留（供查看/复用）。
		for i := range list {
			if !deletedIDs[list[i].ID] || list[i].Key == "" {
				continue
			}
			for _, k := range a.APIKeysSnapshot() {
				if k != "" && maskKey(k) == list[i].Key {
					a.RemoveAPIKey(k)
				}
			}
			if a.APIKeyValue() != "" && maskKey(a.APIKeyValue()) == list[i].Key {
				a.SetAPIKey("")
			}
		}
		if err := a.SaveAtomic(); err != nil {
			return "", deleted, failed, false, &keyRebuildError{status: http.StatusInternalServerError, msg: "旧 Key 已删除但本地解绑保存失败: " + err.Error()}
		}
		time.Sleep(keyCreateDelay)
	}

	key, err := p.cfg.Upstream.CreateAccountKey(a.TokenValue(), a.ProjectID)
	if err != nil {
		var be *sophnet.BusinessError
		if errors.As(err, &be) && be.Code == 460 {
			sudoRequired = true
		}
		// 创建失败：若本地还有可用的旧 Key（明文本地保存、上游未删成功），回退复用它保证流程不中断。
		if oldLocal != "" && a.APIKeyValue() == oldLocal {
			return oldLocal, deleted, failed, true, nil
		}
		if sudoRequired {
			return "", deleted, failed, false, errKeyRebuildSudo
		}
		return "", deleted, failed, false, err
	}
	a.SetAPIKey(key)
	if err := a.SaveAtomic(); err != nil {
		return "", deleted, failed, false, &keyRebuildError{status: http.StatusInternalServerError, msg: "Key 已创建但落盘失败（未保存，请重试）: " + err.Error()}
	}
	return key, deleted, failed, false, nil
}

// accountCreateKeyWithReauth 二次验证 + 创建/绑定 API Key 一步完成。
// 创建 Key 遇 SUDO_REQUIRED 时用：先提交 ReAuthVerify，成功后立刻调用建 Key 接口并落盘。
// body: {method:OTP|PASSWORD, channel, code, password}。
func (p *Panel) accountCreateKeyWithReauth(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	var in struct {
		Method   string `json:"method"`
		Channel  string `json:"channel"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if in.Method == "" {
		in.Method = "OTP"
	}
	if err := p.cfg.Upstream.ReAuthVerify(a.TokenValue(), "API_KEY", in.Method, in.Channel, in.Code, in.Password); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	key, deleted, failed, reused, err := p.rebuildAccountKey(a)
	if err != nil {
		// 极少数情况：verify 已通过但删/建 Key 仍要重验证，提示用户重试。
		writeKeyRebuildErr(w, err, "验证已提交，但仍需重新验证，请再试一次或换一种验证方式")
		return
	}
	msg := "验证通过，已删除旧 Key " + strconv.Itoa(deleted) + " 把并创建新 Key"
	if reused {
		msg = "验证通过，新 Key 创建失败，已复用本地旧 Key（仍可用）"
	} else if failed > 0 {
		msg = "验证通过，旧 Key 删除失败 " + strconv.Itoa(failed) + " 把（已保留），新 Key 已创建并绑定"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": deleted, "delete_failed": failed, "reused": reused, "api_key": key, "message": msg})
}

// accountSetKey 粘贴录入已有的完整 Key（官方控制台创建的 Key 明文只在创建时展示一次）。
// 先调 /v1/models 验证 Key 能用，再落盘。body: {api_key}.
func (p *Panel) accountSetKey(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	var in struct {
		APIKey string `json:"api_key"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	key := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(in.APIKey), "Bearer "))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "api_key 必填")
		return
	}
	if len(key) < 12 || len(key) > 512 || strings.ContainsAny(key, " \t\r\n") || strings.Contains(key, "****") {
		writeErr(w, http.StatusBadRequest, "api_key 格式不对（应为完整 Key，不能只填打码串）")
		return
	}
	if status, msg := p.cfg.Upstream.TestAPIKey(key); status != http.StatusOK {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "saved": false, "status": status, "message": msg,
			"error": "Key 验证未通过（上游返回 " + strconv.Itoa(status) + "），未保存：" + msg,
		})
		return
	}
	a.SetAPIKey(key)
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "saved": true, "api_key_hint": maskKey(key), "message": "Key 验证通过并已写入账号文件"})
}

// accountClearKey 清除账号文件里保存的 Key（只解除网关绑定，不删上游 Key）。
func (p *Panel) accountClearKey(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	a.SetAPIKey("")
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) accountReauthOptions(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	opt, err := p.cfg.Upstream.ReAuthOptions(a.TokenValue(), "API_KEY")
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, opt)
}

// accountDeactivate 注销账号（30 天内可恢复）。危险操作：body 需 {confirm:true}。
func (p *Panel) accountDeactivate(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	var in struct {
		Confirm bool `json:"confirm"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	if !in.Confirm {
		writeErr(w, http.StatusBadRequest, "需 {confirm:true} 才执行注销")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if err := p.cfg.Upstream.DeactivateAccount(a.TokenValue()); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": "30 天内重新登录可恢复"})
}

func (p *Panel) accountRestore(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if err := p.cfg.Upstream.RestoreAccount(a.TokenValue()); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// localKeyByHint 按打码值（hint）在本地保存的 Key 里找明文；hint 为空 = 当前在用 Key。
func localKeyByHint(a *auth.Auth, hint string) string {
	keys := a.APIKeysSnapshot()
	if hint == "" {
		if len(keys) > 0 {
			return a.APIKeyValue()
		}
		return ""
	}
	for _, k := range keys {
		if maskKey(k) == hint {
			return k
		}
	}
	return ""
}

// accountPasswordGet 返回本地保存的账号登录密码（面板已鉴权，按需查看/复制）。
func (p *Panel) accountPasswordGet(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "password": a.PasswordValue()})
}

// accountPasswordSet 保存/更新账号登录密码（body: {password}）。
func (p *Panel) accountPasswordSet(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(in.Password) == "" {
		writeErr(w, http.StatusBadRequest, "password 不能为空（清空请用 DELETE）")
		return
	}
	a.SetPassword(in.Password)
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// accountPasswordClear 清除本地保存的账号登录密码。
func (p *Panel) accountPasswordClear(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	a.SetPassword("")
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// accountPasswordChange 通过上游改密码 / 首次设置登录密码（POST /api/sys/user/me/password）。
// body: {old_password, new_password}；old_password 为空 = 首次设置（账号尚无密码时）。
// 成功即把新密码写入 accounts/<uid>.json 的 password（面板明文保存，便于共用账号）。
// 上游业务码：10012/10026/10027/10208=旧密码错误，10028=新密码格式不对，10025=未登录/会话失效。
func (p *Panel) accountPasswordChange(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	var in struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	in.NewPassword = strings.TrimSpace(in.NewPassword)
	if in.NewPassword == "" {
		writeErr(w, http.StatusBadRequest, "new_password 必填")
		return
	}
	if !ValidPassword(in.NewPassword) {
		writeErr(w, http.StatusBadRequest, "新密码需为 8–20 位，且同时包含字母和数字")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if err := p.cfg.Upstream.ChangePassword(a.TokenValue(), in.OldPassword, in.NewPassword); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"ok": false, "error": passwordErrText(err),
		})
		return
	}
	a.SetPassword(in.NewPassword)
	a.SetPasswordSetAt(time.Now().Format(time.RFC3339))
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "密码已修改但本地保存失败（未保存，请重试）: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "has_password": true, "message": "密码已修改并保存到账号文件"})
}

// ValidPassword 校验新密码格式：8–20 位且同时包含字母和数字（与上游/前端一致）。
func ValidPassword(pw string) bool {
	if len(pw) < 8 || len(pw) > 20 {
		return false
	}
	hasLetter, hasDigit := false, false
	for _, c := range pw {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			hasLetter = true
		case c >= '0' && c <= '9':
			hasDigit = true
		}
	}
	return hasLetter && hasDigit
}

// GeneratePassword 生成一个符合上游规则的随机密码（8-20 位，字母+数字）。
// 返回 12 位，保证至少一个字母 + 一个数字（crypto/rand 加密随机）。
func GeneratePassword() string {
	const letters = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ"
	const digits = "23456789"
	const all = letters + digits
	b := make([]byte, 12)
	b[0] = letters[randInt(len(letters))]
	b[1] = digits[randInt(len(digits))]
	for i := 2; i < len(b); i++ {
		b[i] = all[randInt(len(all))]
	}
	// 打乱：把 b[0] 和随机位置交换（含随机位本身，不改变字符集合）
	j := 2 + randInt(len(b)-2)
	b[0], b[j] = b[j], b[0]
	return string(b)
}

// randInt 返回 [0, n) 的加密随机整数。
func randInt(n int) int {
	if n <= 1 {
		return 0
	}
	var buf [4]byte
	if _, err := cryptorand.Read(buf[:]); err != nil {
		return int(time.Now().UnixNano() % int64(n))
	}
	return int(uint32(buf[0])<<24|uint32(buf[1])<<16|uint32(buf[2])<<8|uint32(buf[3])) % n
}

// passwordErrText 把上游改密错误转成中文提示。
func passwordErrText(err error) string {
	var be *sophnet.BusinessError
	if errors.As(err, &be) {
		switch be.Code {
		case 10012, 10026, 10027, 10208:
			return "旧密码不正确（未设置过密码请留空旧密码重新设置）"
		case 10028:
			return "新密码格式不对：需 8–20 位，且同时包含字母和数字"
		case 10025:
			return "登录已过期，请先续期会话后再试"
		}
		if be.Message != "" {
			return be.Message
		}
	}
	return publicErr(err)
}

// passwordFirstSetAll 为池中尚未设置密码的账号批量执行「首次设置密码」：
// 对每个账号调 POST /api/sys/user/me/password（不带 oldPassword，新密码随机生成），
// 成功后写入 accounts/<uid>.json 的 password + password_set_at。
// body 可选：{uids:[...]} 限定账号；缺省 = 全部「本地无 password 且上游 hasPassword=false」的账号。
// 返回逐账号结果 {uid, ok, password?, error?}。并发执行（本地已有密码 / 上游已有密码的直接跳过）。
func (p *Panel) passwordFirstSetAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UIDs []string `json:"uids"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	want := map[string]bool{}
	for _, u := range in.UIDs {
		want[strings.TrimSpace(u)] = true
	}
	var toRun []pool.Status
	for _, st := range p.cfg.Pool.List() {
		if len(want) == 0 || want[st.UID] {
			toRun = append(toRun, st)
		}
	}
	p.runBatchAsync(w, "pwd-first-set", "批量首次设置密码", toRun, false, func(a *auth.Auth, st pool.Status) batchResult {
		if strings.TrimSpace(a.PasswordValue()) != "" {
			return batchResult{OK: true, Skipped: true, Message: "本地已有密码"}
		}
		if err := p.cfg.Upstream.EnsureSession(a); err != nil {
			return batchResult{OK: false, Message: "续期失败: " + publicErr(err)}
		}
		if me, err := p.cfg.Upstream.UserMeOf(a.TokenValue()); err == nil && me != nil && me.HasPassword {
			return batchResult{OK: true, Skipped: true, Message: "上游账号已有密码，未覆盖"}
		}
		pw := GeneratePassword()
		if err := p.cfg.Upstream.ChangePassword(a.TokenValue(), "", pw); err != nil {
			return batchResult{OK: false, Message: passwordErrText(err)}
		}
		a.SetPassword(pw)
		a.SetPasswordSetAt(time.Now().Format(time.RFC3339))
		if err := a.SaveAtomic(); err != nil {
			return batchResult{OK: false, Message: "上游已设置但本地保存失败: " + err.Error()}
		}
		return batchResult{OK: true, Message: "已设置随机密码：" + pw}
	})
}

// accountKeyGet 按需返回本地保存的完整 API Key（面板已鉴权），供「查看 / 复制」。
// ?hint=打码值 指定某把本地 Key；缺省返回网关当前在用的那把。
func (p *Panel) accountKeyGet(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	key := localKeyByHint(a, r.URL.Query().Get("hint"))
	writeJSON(w, http.StatusOK, map[string]any{
		"uid": uid, "api_key": key, "api_key_hint": maskKey(key),
	})
}

// accountKeyUse 切换网关使用的本地保存 Key（?hint=打码值）。
func (p *Panel) accountKeyUse(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	key := localKeyByHint(a, r.URL.Query().Get("hint"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "该打码值没有对应的本地明文")
		return
	}
	if !a.UseAPIKey(key) {
		writeErr(w, http.StatusBadRequest, "该 Key 不在本地保存列表里")
		return
	}
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "api_key_hint": maskKey(key)})
}

// accountKeyRecordDelete 删除本地保存的一把 Key（不删上游 Key）。?hint=。
func (p *Panel) accountKeyRecordDelete(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	key := localKeyByHint(a, r.URL.Query().Get("hint"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "该打码值没有对应的本地明文")
		return
	}
	if !a.RemoveAPIKey(key) {
		writeErr(w, http.StatusBadRequest, "该 Key 不在本地保存列表里")
		return
	}
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// accountKeys 列账号项目下的 API Key（含最后使用时间/状态）。
// 上游 apikey 字段是打码串（scak****zRfA），拿不到明文；这里标注网关当前绑定的 Key
// 是否在上游列表里（in_gateway），让「本地 Key ↔ 上游列表项」对得上。
func (p *Panel) accountKeys(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	list, err := p.cfg.Upstream.KeyList(a.TokenValue(), a.ProjectID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	localKey := a.APIKeyValue()
	localKeys := a.APIKeysSnapshot()
	if list == nil {
		list = []sophnet.APIKey{}
	}
	// 每行上游条目对照本地明文（按打码值匹配）：标出网关在用 & 本地有明文的行。
	// 用打码值 hint 标识本地 Key（index 会随切换漂移，不可用）。
	// 上游列表按 id 删除；网关在用的那把行内高亮（删前前端二次确认）。
	type keyRow struct {
		sophnet.APIKey
		HasLocal bool `json:"has_local,omitempty"`
	}
	rows := make([]keyRow, 0, len(list))
	for i := range list {
		row := keyRow{APIKey: list[i]}
		if localKey != "" && row.Key == maskKey(localKey) {
			row.InGateway = true
		}
		for _, lk := range localKeys {
			if lk != "" && row.Key == maskKey(lk) {
				row.HasLocal = true
				break
			}
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"keys": rows, "project_id": a.ProjectID,
		"gateway_key_hint": maskKey(localKey), "gateway_key_set": localKey != "",
		"local_keys": len(localKeys),
	})
}

// accountKeyDelete 删除账号项目下的一把上游 API Key（DELETE /api/projects/apikey/{id}）。
// 同时清理本地保存的明文记录（api_key / api_keys 里打码值匹配的那把），避免本地残留失效 Key。
// 安全约束：不允许删除网关当前在用的 Key，需先切换或解绑，避免推理链路被意外打断。
// 上游首次删除会要求二次验证（SUDO_REQUIRED 46001），此时返回 202 + sudu_required，前端走重验证弹窗。
func (p *Panel) accountKeyDelete(w http.ResponseWriter, r *http.Request) {
	result, err := p.deleteAccountKeyCore(r)
	if err != nil {
		writeKeyDeleteErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// accountKeyDeleteWithReauth 二次验证 + 删除 API Key 一步完成。
// body: {method:OTP|PASSWORD, channel, code, password}。
func (p *Panel) accountKeyDeleteWithReauth(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	var in struct {
		Method   string `json:"method"`
		Channel  string `json:"channel"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if in.Method == "" {
		in.Method = "OTP"
	}
	if err := p.cfg.Upstream.ReAuthVerify(a.TokenValue(), "API_KEY", in.Method, in.Channel, in.Code, in.Password); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	result, err := p.deleteAccountKeyCore(r)
	if err != nil {
		writeKeyDeleteErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// keyDeleteError 携带 HTTP 状态码，统一由 writeKeyDeleteErr 输出。
type keyDeleteError struct {
	status int
	msg    string
}

func (e *keyDeleteError) Error() string { return e.msg }

func writeKeyDeleteErr(w http.ResponseWriter, err error) {
	if errors.Is(err, errKeyDeleteSudo) {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"sudu_required": true,
			"message":       "需要二次验证：先完成身份验证（短信/邮箱验证码或登录密码）后再删除 Key",
		})
		return
	}
	var ke *keyDeleteError
	if errors.As(err, &ke) {
		writeErr(w, ke.status, ke.msg)
		return
	}
	writeErr(w, http.StatusBadGateway, publicErr(err))
}

// deleteAccountKeyCore 执行删除的公共主体（校验 + 调上游 + 清本地记录）。
// SUDO_REQUIRED 时返回 errSudoRequired 哨兵，由调用方转成 202 让前端走重验证。
var errKeyDeleteSudo = &keyDeleteError{status: http.StatusAccepted, msg: "sudu_required"}

func (p *Panel) deleteAccountKeyCore(r *http.Request) (map[string]any, error) {
	uid := r.PathValue("uid")
	if !validUID(uid) {
		return nil, &keyDeleteError{status: http.StatusBadRequest, msg: "bad uid"}
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		return nil, &keyDeleteError{status: http.StatusNotFound, msg: "账号不存在"}
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" || strings.ContainsAny(id, "/?#% ") {
		return nil, &keyDeleteError{status: http.StatusBadRequest, msg: "缺少上游 Key id"}
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		return nil, err
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		return nil, err
	}
	list, err := p.cfg.Upstream.KeyList(a.TokenValue(), a.ProjectID)
	if err != nil {
		return nil, err
	}
	// 先在上游列表里定位这行：拿到打码值用于清理本地记录，并拦住「删除网关在用 Key」。
	var target *sophnet.APIKey
	for i := range list {
		if list[i].ID == id {
			target = &list[i]
			break
		}
	}
	if target == nil {
		return nil, &keyDeleteError{status: http.StatusNotFound, msg: "上游列表里没有这把 Key（可能已被删除）"}
	}
	cur := a.APIKeyValue()
	if cur != "" && target.Key != "" && target.Key == maskKey(cur) {
		return nil, &keyDeleteError{status: http.StatusBadRequest, msg: "这把 Key 正在被网关使用，请先「设为在用」切换到其它 Key 或解绑后再删除"}
	}
	if err := p.cfg.Upstream.DeleteAccountKey(a.TokenValue(), id); err != nil {
		var be *sophnet.BusinessError
		if errors.As(err, &be) && be.Code == 46001 {
			return nil, errKeyDeleteSudo
		}
		return nil, err
	}
	// 清理本地记录：打码值匹配的那把明文。
	removedLocal := false
	if target.Key != "" {
		for _, k := range a.APIKeysSnapshot() {
			if k != "" && maskKey(k) == target.Key {
				if a.RemoveAPIKey(k) {
					removedLocal = true
				}
			}
		}
	}
	if removedLocal {
		if err := a.SaveAtomic(); err != nil {
			return nil, &keyDeleteError{status: http.StatusInternalServerError, msg: "上游已删除但本地记录保存失败: " + err.Error()}
		}
	}
	return map[string]any{"ok": true, "removed_local": removedLocal}, nil
}

// accountKeyTest 测试账号 API Key 连通性（用 API Key 调 /v1/models）。
func (p *Panel) accountKeyTest(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	key := localKeyByHint(a, r.URL.Query().Get("hint"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, "该账号没有 API Key")
		return
	}
	status, errMsg := p.cfg.Upstream.TestAPIKey(key)
	writeJSON(w, http.StatusOK, map[string]any{"ok": status == http.StatusOK, "status": status, "message": errMsg})
}

// accountSelfTest 账号自检：用该账号的 Key 按类型（text/vision/reasoning/image）打上游一次。
// body: {kind, model, prompt?}。返回耗时、状态码、回复摘要与错误。
func (p *Panel) accountSelfTest(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	var in sophnet.SelfTestRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	in.Kind = strings.ToLower(strings.TrimSpace(in.Kind))
	if in.Kind == "" {
		in.Kind = sophnet.SelfTestText
	}
	in.Model = strings.TrimSpace(in.Model)
	if in.Model == "" {
		writeErr(w, http.StatusBadRequest, "缺少测试模型")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	res := p.cfg.Upstream.SelfTest(ctx, a, in)
	writeJSON(w, http.StatusOK, res)
}

// accountInvite 拉账号的邀请与福利（邀请码 / 统计 / 邀请记录 / 充值卡）。
// ?page=&size= 分页（默认 20）。
func (p *Panel) accountInvite(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	info, err := p.cfg.Upstream.InviteInfoOf(a.TokenValue(), page, size)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	p.observeReward(uid, info)
	writeJSON(w, http.StatusOK, info)
}

// accountCheckin 拉签到福利数据（签到状态/日历/任务/Token 汇总）。
func (p *Panel) accountCheckin(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	d, err := p.cfg.Upstream.CheckinWelfareOf(a.TokenValue())
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	p.observeCheckin(uid, d)
	writeJSON(w, http.StatusOK, d)
}

func (p *Panel) accountForCheckin(w http.ResponseWriter, r *http.Request) *auth.Auth {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return nil
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return nil
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return nil
	}
	return a
}

// accountCheckinDo 今日签到。
func (p *Panel) accountCheckinDo(w http.ResponseWriter, r *http.Request) {
	a := p.accountForCheckin(w, r)
	if a == nil {
		return
	}
	res, err := p.cfg.Upstream.CheckinDo(a.TokenValue())
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if p.checkin != nil {
		p.checkin.MarkCheckedIn(a.UID)
	}
	p.invalidateInviteCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// accountCheckinClaim 领取任务奖励（?taskKey=）。
func (p *Panel) accountCheckinClaim(w http.ResponseWriter, r *http.Request) {
	a := p.accountForCheckin(w, r)
	if a == nil {
		return
	}
	taskKey := strings.TrimSpace(r.URL.Query().Get("taskKey"))
	res, err := p.cfg.Upstream.CheckinTaskClaim(a.TokenValue(), taskKey)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if p.checkin != nil {
		p.checkin.ClearWithdrawn(a.UID)
	}
	p.invalidateInviteCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// accountCheckinWithdraw Token 提现到余额。
func (p *Panel) accountCheckinWithdraw(w http.ResponseWriter, r *http.Request) {
	a := p.accountForCheckin(w, r)
	if a == nil {
		return
	}
	res, err := p.cfg.Upstream.CheckinWithdraw(a.TokenValue())
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if p.checkin != nil {
		p.checkin.MarkWithdrawn(a.UID)
	}
	p.invalidateInviteCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// accountCheckinTxns Token 流水（?page=&size=，page 从 0 开始）。
func (p *Panel) accountCheckinTxns(w http.ResponseWriter, r *http.Request) {
	a := p.accountForCheckin(w, r)
	if a == nil {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	pg, err := p.cfg.Upstream.CheckinTransactionsOf(a.TokenValue(), page, size)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, pg)
}

// accountRewardExchange 奖励金兑换（body: {amount, type}；type=balance|prepaid-card）。
func (p *Panel) accountRewardExchange(w http.ResponseWriter, r *http.Request) {
	a := p.accountForCheckin(w, r)
	if a == nil {
		return
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	var in struct {
		Amount float64 `json:"amount"`
		Type   string  `json:"type"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	typ := "exchange-to-balance"
	if in.Type == "prepaid-card" {
		typ = "exchange-to-prepaid-card"
	}
	res, err := p.cfg.Upstream.RewardExchange(a.TokenValue(), a.OrgID, in.Amount, typ)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if p.checkin != nil {
		p.checkin.MarkExchanged(a.UID)
	}
	p.invalidateInviteCache()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// inviteAllRow 全局邀请奖励页的每账号行：签到 + 邀请汇总（不含明细列表）。
type inviteAllRow struct {
	UID              string  `json:"uid"`
	Nickname         string  `json:"nickname,omitempty"`
	InviteCode       string  `json:"invite_code,omitempty"`
	TotalInviteCount int     `json:"total_invite_count"`
	MonthInviteCount int     `json:"month_invite_count"`
	RechargeCount    int     `json:"recharge_count"`
	TotalReward      float64 `json:"total_reward_amount"`
	CurrentReward    float64 `json:"current_reward_amount"`
	TokenBalance     int64   `json:"token_balance"`
	TotalEarned      int64   `json:"total_earned"`
	TotalWithdrawn   int64   `json:"total_withdrawn"`
	TodayCheckedIn   bool    `json:"today_checked_in"`
	ContinuousDays   int     `json:"continuous_days"`
	TotalCheckInDays int     `json:"total_checkin_days"`
	ClaimableTasks   int     `json:"claimable_tasks"`
	ClaimableReward  int64   `json:"claimable_reward"`
	Error            string  `json:"error,omitempty"`
}

// inviteCacheTTL 全局邀请/签到汇总缓存有效期。
const inviteCacheTTL = 5 * time.Minute

// inviteAllConcurrency / dashboardConcurrency 全账号聚合并发上限（账户侧单次~0.2-0.5s；
// 222 账号：并发 4 时 invite≈13s / dashboard≈26s，提到 16 后约 3~7s）。
const inviteAllConcurrency = 16
const dashboardConcurrency = 16

// invitePoolSig 账号列表签名：账号增删/昵称变化时缓存失效。
func (p *Panel) invitePoolSig() string {
	var b strings.Builder
	for _, st := range p.cfg.Pool.List() {
		b.WriteString(st.UID)
		b.WriteByte('|')
		b.WriteString(st.Nickname)
		b.WriteByte(';')
	}
	return b.String()
}

// invalidateInviteCache 清掉全局邀请/签到汇总缓存（签到/领取/提现/兑换/批量操作后调用）。
func (p *Panel) invalidateInviteCache() {
	p.inviteCache.invalidate()
}

// fetchInviteAll 拉全账号邀请/签到汇总（每账号并发 3 个轻量上游请求）。
func (p *Panel) fetchInviteAll() map[string]any {
	type acctRef struct {
		uid      string
		nickname string
		a        *auth.Auth
	}
	refs := make([]acctRef, 0)
	for _, st := range p.cfg.Pool.List() {
		a := p.cfg.Pool.AuthByUID(st.UID)
		if a == nil {
			continue
		}
		refs = append(refs, acctRef{uid: st.UID, nickname: st.Nickname, a: a})
	}
	rows := make([]inviteAllRow, len(refs))
	checkinOK := make([]bool, len(refs))
	invOK := make([]bool, len(refs))
	// 有限并发：同一账号的 invite 汇总与签到福利并行拉；账号之间最多 inviteAllConcurrency 个并发。
	sem := make(chan struct{}, inviteAllConcurrency)
	var wg sync.WaitGroup
	for i, ref := range refs {
		i, ref := i, ref
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			row := inviteAllRow{UID: ref.uid, Nickname: ref.nickname}
			if err := p.cfg.Upstream.EnsureSession(ref.a); err != nil {
				row.Error = publicErr(err)
				p.noteAccountErr(ref.uid, err)
				rows[i] = row
				return
			}
			tok := ref.a.TokenValue()
			var inv *sophnet.InviteInfo
			var invErr error
			var chk *sophnet.CheckinWelfare
			var chkErr error
			var w2 sync.WaitGroup
			w2.Add(2)
			go func() { defer w2.Done(); inv, invErr = p.cfg.Upstream.InviteSummaryOf(tok) }()
			go func() { defer w2.Done(); chk, chkErr = p.cfg.Upstream.CheckinWelfareOf(tok) }()
			w2.Wait()
			if invErr != nil && chkErr != nil {
				row.Error = publicErr(invErr)
				rows[i] = row
				return
			}
			if invErr == nil && inv != nil {
				invOK[i] = true
				row.InviteCode = inv.InviteCode
				row.TotalInviteCount = inv.TotalInviteCount
				row.MonthInviteCount = inv.MonthInviteCount
				row.RechargeCount = inv.RechargeCount
				row.TotalReward = inv.TotalRewardAmount
				row.CurrentReward = inv.CurrentRewardAmt
			} else {
				row.Error = publicErr(invErr)
			}
			if chkErr == nil && chk != nil {
				checkinOK[i] = true
				ci := chk.CheckIn
				row.TokenBalance = ci.TokenBalance
				row.TotalEarned = ci.TotalEarned
				row.TotalWithdrawn = ci.TotalWithdrawn
				row.TodayCheckedIn = ci.TodayCheckedIn
				row.ContinuousDays = ci.CurrentContinuousDays
				row.TotalCheckInDays = ci.TotalCheckInDays
				for _, t := range chk.DailyTasks.Tasks {
					if t.Completed && !t.Rewarded {
						row.ClaimableTasks++
						row.ClaimableReward += t.RewardTokens
					}
				}
			} else if row.Error == "" {
				row.Error = publicErr(chkErr)
			}
			rows[i] = row
		}()
	}
	wg.Wait()
	var sumTotReward, sumCurReward float64
	var sumToken, sumEarned, sumWithdrawn, sumClaimReward int64
	var sumTotalInvite, sumMonthInvite, sumRecharge, sumClaimTasks, sumCheckinAcc, sumTodayChecked, sumCurRewardAcc, sumTokenAcc int
	var obsChecked, obsTokPos, obsTokEmpty, obsRewPos, obsRewEmpty []string
	for ri, row := range rows {
		if checkinOK[ri] {
			if row.TodayCheckedIn {
				obsChecked = append(obsChecked, row.UID)
			}
			if row.TokenBalance > 0 {
				obsTokPos = append(obsTokPos, row.UID)
			} else {
				obsTokEmpty = append(obsTokEmpty, row.UID)
			}
		}
		if invOK[ri] && row.CurrentReward > 0 {
			obsRewPos = append(obsRewPos, row.UID)
		} else if invOK[ri] {
			obsRewEmpty = append(obsRewEmpty, row.UID)
		}
		sumTotalInvite += row.TotalInviteCount
		sumMonthInvite += row.MonthInviteCount
		sumRecharge += row.RechargeCount
		sumTotReward += row.TotalReward
		sumCurReward += row.CurrentReward
		if row.CurrentReward > 0 {
			sumCurRewardAcc++
		}
		if checkinOK[ri] {
			sumCheckinAcc++
		}
		if row.TodayCheckedIn {
			sumTodayChecked++
		}
		if row.TokenBalance > 0 {
			sumTokenAcc++
		}
		sumToken += row.TokenBalance
		sumEarned += row.TotalEarned
		sumWithdrawn += row.TotalWithdrawn
		sumClaimTasks += row.ClaimableTasks
		sumClaimReward += row.ClaimableReward
	}
	if p.checkin != nil {
		p.checkin.Observe(obsChecked, obsTokPos, obsTokEmpty, obsRewPos, obsRewEmpty)
	}
	return map[string]any{
		"accounts": rows,
		"summary": map[string]any{
			"accounts":            len(rows),
			"total_invite_count":  sumTotalInvite,
			"month_invite_count":  sumMonthInvite,
			"recharge_count":      sumRecharge,
			"total_reward":        sumTotReward,
			"current_reward":      sumCurReward,
			"token_balance":       sumToken,
			"total_earned":        sumEarned,
			"total_withdrawn":     sumWithdrawn,
			"claimable_tasks":     sumClaimTasks,
			"claimable_reward":    sumClaimReward,
			"checkin_accounts":    sumCheckinAcc,
			"today_checked":       sumTodayChecked,
			"cur_reward_accounts": sumCurRewardAcc,
			"token_accounts":      sumTokenAcc,
		},
	}
}

// panelResourceCache 全账号聚合接口的通用内存缓存（TTL + single-flight）。
// sig 变化（账号增删/昵称变化）或 force=true 时重新拉取；并发请求只拉一次。
// stale-while-revalidate：数据已过期但 sig 未变时，先返回旧数据，同时后台刷新一次，
// 避免 TTL 到期那一刻的请求被全账号聚合拖住几秒；force=true（前端「刷新」按钮）仍同步等待。
type panelResourceCache struct {
	mu      sync.Mutex
	data    map[string]any
	at      time.Time
	sig     string
	wait    chan struct{}
	refresh chan struct{} // 后台刷新中（防重入）
}

// getStale 取缓存；过期时若 sig 未变则返回旧数据并触发后台刷新（后台返回后 watcher 收到通知）。
// watcher 非 nil 表示后台刷新进行中，调用方可等它结束再取一次最新数据（force 刷新用不到）。
func (c *panelResourceCache) getStale(sig string, ttl time.Duration, fetch func() map[string]any) (d map[string]any, at time.Time, ok bool, watcher chan struct{}) {
	c.mu.Lock()
	if c.data == nil || c.sig != sig {
		c.mu.Unlock()
		return nil, time.Time{}, false, nil
	}
	d, at = c.data, c.at
	if time.Since(at) < ttl {
		c.mu.Unlock()
		return d, at, true, nil
	}
	// 过期但同一账号集合：返回旧数据 + 后台刷新
	var w chan struct{}
	if c.refresh != nil {
		w = c.refresh
	} else {
		w = make(chan struct{})
		c.refresh = w
		go func() {
			result := fetch()
			c.mu.Lock()
			c.data, c.at = result, time.Now()
			c.refresh = nil
			c.mu.Unlock()
			close(w)
		}()
	}
	c.mu.Unlock()
	return d, at, true, w
}

// get 返回缓存数据（命中缓存时 ok=true）。force 强制刷新；sig 是当前账号签名。
func (c *panelResourceCache) get(sig string, force bool, ttl time.Duration, fetch func() map[string]any) (map[string]any, time.Time, bool) {
	for {
		c.mu.Lock()
		if !force && c.data != nil && c.sig == sig && time.Since(c.at) < ttl {
			d, at := c.data, c.at
			c.mu.Unlock()
			return d, at, true
		}
		if !force && c.wait != nil {
			w := c.wait
			c.mu.Unlock()
			<-w
			continue
		}
		w := make(chan struct{})
		c.wait = w
		c.mu.Unlock()

		result := fetch()

		c.mu.Lock()
		c.data = result
		c.at = time.Now()
		c.sig = sig
		c.wait = nil
		at := c.at
		c.mu.Unlock()
		close(w)
		return result, at, false
	}
}

// invalidate 清空缓存。
func (c *panelResourceCache) invalidate() {
	c.mu.Lock()
	c.data = nil
	c.at = time.Time{}
	c.mu.Unlock()
}

// writeCachedJSON 输出带 cached / cached_at 标记的响应。
func writeCachedJSON(w http.ResponseWriter, data map[string]any, at time.Time, cached bool) {
	out := cloneMap(data)
	out["cached"] = cached
	out["cached_at"] = at.Format(time.RFC3339)
	writeJSON(w, http.StatusOK, out)
}

// inviteAll 全账号邀请/签到汇总（列表页用）。
// 带内存缓存（TTL 60s）+ single-flight：命中缓存直接返回；?refresh=1 强制刷新。
// 写操作（签到/领取/提现/兑换）后调用 invalidateInviteCache 让缓存失效。
func (p *Panel) inviteAll(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("refresh") == "1"
	sig := p.invitePoolSig()
	if !force {
		if d, at, ok, watcher := p.inviteCache.getStale(sig, inviteCacheTTL, p.fetchInviteAll); ok {
			_ = watcher
			writeCachedJSON(w, d, at, true)
			return
		}
	}
	data, at, cached := p.inviteCache.get(sig, force, inviteCacheTTL, p.fetchInviteAll)
	writeCachedJSON(w, data, at, cached)
}

// cloneMap 浅拷贝响应 map，附加 cached 标记时不影响缓存本体。
func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+2)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// batchResult 批量操作的一行结果。
type batchResult struct {
	UID      string  `json:"uid"`
	Nickname string  `json:"nickname,omitempty"`
	OK       bool    `json:"ok"`
	Skipped  bool    `json:"skipped,omitempty"`
	Message  string  `json:"message,omitempty"`
	Amount   int64   `json:"amount,omitempty"`
	Count    int     `json:"count,omitempty"`
	Reward   float64 `json:"reward,omitempty"`
}

// observeCheckin 用一次 welfare 结果更新当天签到/提现进度（单账号接口用）：
// 只做正向确认（已签到 / 有新 Token），不在单次查看时把账号标记为「已提现」。
func (p *Panel) observeCheckin(uid string, d *sophnet.CheckinWelfare) {
	if p.checkin == nil || d == nil || uid == "" {
		return
	}
	if d.CheckIn.TodayCheckedIn {
		p.checkin.MarkCheckedIn(uid)
	}
	if d.CheckIn.TokenBalance > 0 {
		p.checkin.ClearWithdrawn(uid)
	}
}

// checkinDoAll 全部账号今日签到（今日已签到的直接跳过，不打上游）——异步 + 进度轮询。
func (p *Panel) checkinDoAll(w http.ResponseWriter, r *http.Request) {
	p.runBatchAsync(w, "checkin-do", "全部账号今日签到", p.cfg.Pool.List(), true, func(a *auth.Auth, st pool.Status) batchResult {
		if p.checkin != nil && p.checkin.IsCheckedIn(st.UID) {
			return batchResult{OK: true, Skipped: true, Message: "今日已签到，跳过"}
		}
		if err := p.cfg.Upstream.EnsureSession(a); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		w0, err := p.cfg.Upstream.CheckinWelfareOf(a.TokenValue())
		if err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if w0.CheckIn.TodayCheckedIn {
			if p.checkin != nil {
				p.checkin.MarkCheckedIn(st.UID)
			}
			return batchResult{OK: true, Skipped: true, Message: "今日已签到，跳过"}
		}
		res, err := p.cfg.Upstream.CheckinDo(a.TokenValue())
		if err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if p.checkin != nil {
			p.checkin.MarkCheckedIn(st.UID) // 同时清除「已提现」标记（签到带来新 Token）
		}
		r := batchResult{OK: true, Message: "签到成功", Amount: pickReward(res, w0.CheckIn.TodayPotentialReward.TotalReward)}
		return r
	})
}

// pickReward 从签到响应里提取实际发放的 Token（拿不到则回退到预估）。
func pickReward(res map[string]any, fallback int64) int64 {
	if res != nil {
		for _, k := range []string{"totalReward", "rewardTokens", "reward", "tokenAmount", "tokens"} {
			if v, ok := asFloatAny(res[k]); ok && v > 0 {
				return int64(v)
			}
		}
		if ci, ok := res["checkIn"].(map[string]any); ok {
			if v, ok := asFloatAny(ci["totalReward"]); ok && v > 0 {
				return int64(v)
			}
		}
	}
	return fallback
}

// asFloatAny 把 JSON 数字/字符串转 float64。
func asFloatAny(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		if x == "" {
			return 0, false
		}
		var f float64
		if err := json.Unmarshal([]byte(x), &f); err == nil {
			return f, true
		}
	}
	return 0, false
}

// checkinClaimAll 全部账号领取可领取的每日任务奖励——异步 + 进度轮询。
func (p *Panel) checkinClaimAll(w http.ResponseWriter, r *http.Request) {
	p.runBatchAsync(w, "checkin-claim", "全部账号领取可领任务", p.cfg.Pool.List(), true, func(a *auth.Auth, st pool.Status) batchResult {
		if err := p.cfg.Upstream.EnsureSession(a); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		w0, err := p.cfg.Upstream.CheckinWelfareOf(a.TokenValue())
		if err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		claimed, amount := 0, int64(0)
		for _, t := range w0.DailyTasks.Tasks {
			if !t.Completed || t.Rewarded {
				continue
			}
			if _, err := p.cfg.Upstream.CheckinTaskClaim(a.TokenValue(), t.TaskKey); err != nil {
				continue
			}
			claimed++
			amount += t.RewardTokens
		}
		if claimed == 0 {
			return batchResult{OK: true, Message: "暂无可领取任务", Count: 0}
		}
		if p.checkin != nil {
			p.checkin.ClearWithdrawn(st.UID) // 任务奖励带来新 Token
		}
		return batchResult{OK: true, Message: "已领取 " + strconv.Itoa(claimed) + " 个任务", Count: claimed, Amount: amount}
	})
}

// checkinWithdrawAll 全部账号 Token 提现到余额（已提现 / 无可提现的直接跳过，不打上游）——异步 + 进度轮询。
func (p *Panel) checkinWithdrawAll(w http.ResponseWriter, r *http.Request) {
	p.runBatchAsync(w, "checkin-withdraw", "全部账号 Token 提现", p.cfg.Pool.List(), true, func(a *auth.Auth, st pool.Status) batchResult {
		if p.checkin != nil && p.checkin.IsWithdrawn(st.UID) {
			return batchResult{OK: true, Skipped: true, Message: "已提现或无新 Token，跳过"}
		}
		if err := p.cfg.Upstream.EnsureSession(a); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		w0, err := p.cfg.Upstream.CheckinWelfareOf(a.TokenValue())
		if err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if w0.CheckIn.TokenBalance <= 0 {
			if p.checkin != nil {
				p.checkin.MarkWithdrawn(st.UID)
			}
			return batchResult{OK: true, Skipped: true, Message: "无可提现 Token，跳过"}
		}
		bal := w0.CheckIn.TokenBalance
		if _, err := p.cfg.Upstream.CheckinWithdraw(a.TokenValue()); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if p.checkin != nil {
			p.checkin.MarkWithdrawn(st.UID)
		}
		return batchResult{OK: true, Message: "已提现", Amount: bal}
	})
}

// observeReward 用一次邀请汇总结果更新当天奖励金兑换进度：
// 有可兑换奖励金则清除「已兑换」标记；无可兑换则标记（避免批量兑换重复打上游）。
func (p *Panel) observeReward(uid string, inv *sophnet.InviteInfo) {
	if p.checkin == nil || inv == nil || uid == "" {
		return
	}
	if inv.CurrentRewardAmt > 0 {
		p.checkin.ClearExchanged(uid)
	} else {
		p.checkin.MarkExchanged(uid)
	}
}

// rewardExchangeAll 全部账号把可兑换奖励金兑换到余额或充值卡（body: {type}；今日已兑换/无可兑换的直接跳过）。
func (p *Panel) rewardExchangeAll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type string `json:"type"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in)
	typ := "exchange-to-balance"
	if in.Type == "prepaid-card" {
		typ = "exchange-to-prepaid-card"
	}
	p.runBatchAsync(w, "reward-exchange", "全部账号奖励金兑换", p.cfg.Pool.List(), true, func(a *auth.Auth, st pool.Status) batchResult {
		if p.checkin != nil && p.checkin.IsExchanged(st.UID) {
			return batchResult{OK: true, Skipped: true, Message: "已兑换或无可兑换奖励金，跳过"}
		}
		if err := p.cfg.Upstream.EnsureSession(a); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		inv, err := p.cfg.Upstream.InviteInfoOf(a.TokenValue(), 1, 1)
		if err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if inv.CurrentRewardAmt <= 0 {
			if p.checkin != nil {
				p.checkin.MarkExchanged(st.UID)
			}
			return batchResult{OK: true, Skipped: true, Message: "无可兑换奖励金，跳过"}
		}
		if err := p.cfg.Upstream.EnsureContext(a); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if _, err := p.cfg.Upstream.RewardExchange(a.TokenValue(), a.OrgID, inv.CurrentRewardAmt, typ); err != nil {
			return batchResult{OK: false, Message: publicErr(err)}
		}
		if p.checkin != nil {
			p.checkin.MarkExchanged(st.UID)
		}
		return batchResult{OK: true, Message: "已兑换 ¥" + strconv.FormatFloat(inv.CurrentRewardAmt, 'f', 2, 64), Reward: inv.CurrentRewardAmt}
	})
}

// accountBilling 拉账号的月度账单（日费用/日 token 趋势）。?begin=&end= 必填（yyyy-MM-dd）。
func (p *Panel) accountBilling(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	begin := r.URL.Query().Get("begin")
	end := r.URL.Query().Get("end")
	if begin == "" || end == "" {
		now := time.Now()
		end = now.Format("2006-01-02")
		begin = now.AddDate(0, -1, 0).Format("2006-01-02")
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	b, err := p.cfg.Upstream.BillingOf(a.TokenValue(), a.OrgID, begin, end)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"uid": uid, "begin": begin, "end": end, "billing": b,
		"projects": billingProjects(b),
	})
}

// billingCacheTTL 全账号区间账单缓存有效期（账单按天变化，10 分钟足够；手动刷新随时可绕过）。
// 命中即秒开；?refresh=1 强制刷新（前端「刷新」按钮）。
const billingCacheTTL = 10 * time.Minute

// billingConcurrency 全账号账单聚合并发数（账户侧单次约 0.15s，222 账号约 4s）。
const billingConcurrency = 16

// billingAll 全账号区间账单汇总：?begin=&end=（缺省上月同日~今天）。
// 每个账号一条（cost/estimate/tokens/projects，不含日序列——列表页用不到，
// 日序列在单账号 /accounts/{uid}/billing 里按需拉），顶层合计给页面顶部汇总卡。
// 带内存缓存（TTL 5 分钟，按 begin|end 分键替换）+ 账号并发（billingConcurrency）；
// ?refresh=1 强制刷新。前端另有 localStorage 缓存优先渲染，本接口刷新时仍会等上游。
func (p *Panel) billingAll(w http.ResponseWriter, r *http.Request) {
	begin := r.URL.Query().Get("begin")
	end := r.URL.Query().Get("end")
	if begin == "" || end == "" {
		now := time.Now()
		end = now.Format("2006-01-02")
		begin = now.AddDate(0, -1, 0).Format("2006-01-02")
	}
	force := r.URL.Query().Get("refresh") == "1"
	sig := p.invitePoolSig() + "|" + begin + "|" + end
	fetch := func() map[string]any { return p.fetchBillingAll(begin, end) }
	if !force {
		if d, at, ok, watcher := p.billingCache.getStale(sig, billingCacheTTL, fetch); ok {
			_ = watcher
			writeCachedJSON(w, d, at, true)
			return
		}
	}
	data, at, cached := p.billingCache.get(sig, force, billingCacheTTL, fetch)
	writeCachedJSON(w, data, at, cached)
}

// fetchBillingAll 并发拉全账号区间账单（sem=4，与 dashboard 同一并发度）。
func (p *Panel) fetchBillingAll(begin, end string) map[string]any {
	type ref struct {
		uid      string
		nickname string
		a        *auth.Auth
	}
	refs := make([]ref, 0)
	for _, st := range p.cfg.Pool.List() {
		if a := p.cfg.Pool.AuthByUID(st.UID); a != nil {
			refs = append(refs, ref{uid: st.UID, nickname: st.Nickname, a: a})
		}
	}
	type res struct {
		row map[string]any
		b   *sophnet.Billing
	}
	out := make([]res, len(refs))
	sem := make(chan struct{}, billingConcurrency)
	var wg sync.WaitGroup
	for i, rf := range refs {
		i, rf := i, rf
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			row := map[string]any{"uid": rf.uid, "nickname": rf.nickname, "cost": 0.0, "estimate": 0.0, "tokens": 0, "projects": 0}
			if err := p.cfg.Upstream.EnsureContext(rf.a); err != nil {
				row["error"] = publicErr(err)
				p.noteAccountErr(rf.uid, err)
				out[i] = res{row: row}
				return
			}
			b, err := p.cfg.Upstream.BillingOf(rf.a.TokenValue(), rf.a.OrgID, begin, end)
			if err != nil {
				row["error"] = publicErr(err)
				out[i] = res{row: row}
				return
			}
			if b == nil {
				out[i] = res{row: row}
				return
			}
			row["cost"], row["estimate"], row["projects"] = b.CurrentMonthFee, b.EstimateMonthFee, len(b.Projects)
			var tk int64
			for _, t := range b.TotalToken {
				tk += t
			}
			row["tokens"] = tk
			out[i] = res{row: row, b: b}
		}()
	}
	wg.Wait()

	rows := make([]map[string]any, 0, len(refs))
	var totalCost, totalEst float64
	var totalTokens int64
	totalProjects := 0
	var dates []string
	for _, o := range out {
		rows = append(rows, o.row)
		if o.b == nil {
			continue
		}
		if dates == nil {
			dates = o.b.Dates
		}
		totalCost += o.b.CurrentMonthFee
		totalEst += o.b.EstimateMonthFee
		totalProjects += len(o.b.Projects)
		if tk, ok := o.row["tokens"].(int64); ok {
			totalTokens += tk
		}
	}
	return map[string]any{
		"begin": begin, "end": end,
		"dates":    dates,
		"accounts": rows,
		"summary": map[string]any{
			"accounts": len(rows), "cost": totalCost, "estimate": totalEst,
			"tokens": totalTokens, "projects": totalProjects,
		},
	}
}

// billingProjects 把月度账单按项目拆成行，每行带日费用/日 token 序列（供前端图表与表格）。
func billingProjects(b *sophnet.Billing) []map[string]any {
	if b == nil {
		return nil
	}
	out := make([]map[string]any, 0, len(b.Projects))
	for _, pr := range b.Projects {
		pid := fmt.Sprintf("%v", pr["projectId"])
		name, _ := pr["projectName"].(string)
		if name == "" {
			name = pid
		}
		cost := b.ProjectCostLists[pid]
		tok := b.ProjectTokenLists[pid]
		var sumCost float64
		var sumTok int64
		for _, v := range cost {
			sumCost += v
		}
		for _, v := range tok {
			sumTok += v
		}
		out = append(out, map[string]any{
			"project_id": pid, "name": name, "cost": cost, "tokens": tok,
			"total_cost": sumCost, "total_tokens": sumTok,
		})
	}
	return out
}

// accountMe 查账号的用户中心资料（绑定情况 / 实名 / 创建时间）。
func (p *Panel) accountMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureSession(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	me, err := p.cfg.Upstream.UserMeOf(a.TokenValue())
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	// 用户中心资料是账号昵称/手机/邮箱的权威来源：拉到就回填到账号文件，
	// 列表与概览与「用户中心资料」保持同一份数据。
	if me != nil && a.SetProfile(me.Name, me.PhoneNumber, me.Email) {
		_ = a.SaveAtomic()
	}
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "me": me})
}

// syncProfile 异步用 /me 回填账号的昵称/手机/邮箱（列表页数据统一来源）。
// 每账号 10 分钟内最多一次；只在账号缺失昵称（等于 uid）、昵称是乱码或手机号时触发。
func (p *Panel) syncProfile(a *auth.Auth) {
	if a == nil {
		return
	}
	d := a.Snapshot()
	if d.Nickname != "" && d.Nickname != d.UID && d.Phone != "" && auth.Mojibake(d.Nickname) == "" {
		return
	}
	p.profileMu.Lock()
	if t, ok := p.profileAt[d.UID]; ok && time.Since(t) < 10*time.Minute {
		p.profileMu.Unlock()
		return
	}
	p.profileAt[d.UID] = time.Now()
	p.profileMu.Unlock()
	go func() {
		if err := p.cfg.Upstream.EnsureSession(a); err != nil {
			return
		}
		me, err := p.cfg.Upstream.UserMeOf(a.TokenValue())
		if err != nil || me == nil {
			return
		}
		if a.SetProfile(me.Name, me.PhoneNumber, me.Email) {
			_ = a.SaveAtomic()
		}
	}()
}

// accountBalanceDetails 查账号组织余额流水（分页）。
func (p *Panel) accountBalanceDetails(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("size"))
	d, err := p.cfg.Upstream.BalanceDetailsOf(a.TokenValue(), a.OrgID, page, size)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// accountBillingMonth 查账号组织月度费用趋势（近 N 个月，默认 12）。
func (p *Panel) accountBillingMonth(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	now := time.Now()
	begin := now.AddDate(0, -11, 0).Format("2006-01-02")
	end := now.Format("2006-01-02")
	if v := r.URL.Query().Get("begin"); v != "" {
		begin = v
	}
	if v := r.URL.Query().Get("end"); v != "" {
		end = v
	}
	bm, err := p.cfg.Upstream.BillingMonthOf(a.TokenValue(), a.OrgID, begin, end)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "begin": begin, "end": end, "months": bm.Months, "total_cost": bm.TotalCost})
}

// ---------------------------------------------------------------------------
// 余额 / 用量 / 模型

func (p *Panel) refreshBalance(a *auth.Auth) (*sophnet.Balance, error) {
	return p.refreshBalanceWith(a, true)
}

// refreshBalanceBulk 批量刷新用：逐账号写快照但不逐条失效看板缓存（整批结束再失效）。
func (p *Panel) refreshBalanceBulk(a *auth.Auth) (*sophnet.Balance, error) {
	return p.refreshBalanceWith(a, false)
}

func (p *Panel) refreshBalanceWith(a *auth.Auth, invalidate bool) (*sophnet.Balance, error) {
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		p.noteAccountErr(a.UID, err)
		return nil, err
	}
	b, err := p.cfg.Upstream.BalanceOf(a.TokenValue(), a.OrgID)
	if err != nil {
		p.noteAccountErr(a.UID, err)
		return nil, err
	}
	p.cfg.Pool.SetLastError(a.UID, "")
	if invalidate {
		p.NoteBalance(a.UID, b)
	} else {
		p.NoteBalanceBulk(a.UID, b)
	}
	return b, nil
}

// noteAccountErr 把账户侧调用失败原因记到池账号（页面状态列展示「最近错误」）。
func (p *Panel) noteAccountErr(uid string, err error) {
	if p.cfg.Pool != nil && err != nil {
		p.cfg.Pool.SetLastError(uid, publicErr(err))
	}
}

// balanceAll 批量刷新余额：异步任务 + 进度轮询（POST 立即返回 task_id，前端轮询 /panel/api/batch/progress）。
func (p *Panel) balanceAll(w http.ResponseWriter, r *http.Request) {
	p.balanceAllAsync(w, r)
}

// dashboard 汇总各账号的资源看板（账户侧 billing_board）。
// dashCacheTTL 各账号 billing_board 看板缓存有效期（与余额刷新节奏对齐，余额刷新后失效）。
const dashCacheTTL = 5 * time.Minute

// fetchDashboard 并发拉全账号资源看板（账户侧 billing_board）。
func (p *Panel) fetchDashboard() map[string]any {
	type ref struct {
		uid string
		a   *auth.Auth
	}
	refs := make([]ref, 0)
	for _, st := range p.cfg.Pool.List() {
		if a := p.cfg.Pool.AuthByUID(st.UID); a != nil {
			refs = append(refs, ref{uid: st.UID, a: a})
		}
	}
	rows := make([]map[string]any, len(refs))
	sem := make(chan struct{}, dashboardConcurrency)
	var wg sync.WaitGroup
	for i, rf := range refs {
		i, rf := i, rf
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if err := p.cfg.Upstream.EnsureContext(rf.a); err != nil {
				rows[i] = map[string]any{"uid": rf.uid, "error": publicErr(err)}
				p.noteAccountErr(rf.uid, err)
				return
			}
			d, err := p.cfg.Upstream.DashBoardOf(rf.a.TokenValue(), rf.a.OrgID)
			row := map[string]any{"uid": rf.uid}
			if err != nil {
				row["error"] = publicErr(err)
			} else {
				row["dashboard"] = d
			}
			rows[i] = row
		}()
	}
	wg.Wait()
	return map[string]any{"accounts": rows}
}

// dashboard 汇总各账号的资源看板（账户侧 billing_board）。
// 带内存缓存（TTL 60s）+ single-flight；?refresh=1 强制刷新；余额刷新后缓存失效。
func (p *Panel) dashboard(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("refresh") == "1"
	sig := p.invitePoolSig()
	if !force {
		if d, at, ok, watcher := p.dashCache.getStale(sig, dashCacheTTL, p.fetchDashboard); ok {
			_ = watcher
			writeCachedJSON(w, d, at, true)
			return
		}
	}
	data, at, cached := p.dashCache.get(sig, force, dashCacheTTL, p.fetchDashboard)
	writeCachedJSON(w, data, at, cached)
}

func (p *Panel) accountThreshold(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	var in struct {
		Threshold float64 `json:"threshold"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if err := p.cfg.Upstream.BalanceThresholdSet(a.TokenValue(), a.OrgID, in.Threshold); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) balanceGet(w http.ResponseWriter, r *http.Request) {
	type row struct {
		UID     string           `json:"uid"`
		Balance *sophnet.Balance `json:"balance,omitempty"`
	}
	var rows []row
	p.balanceMu.Lock()
	for _, st := range p.cfg.Pool.List() {
		rows = append(rows, row{UID: st.UID, Balance: p.lastBalance[st.UID]})
	}
	p.balanceMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"accounts": rows})
}

func (p *Panel) usageView(w http.ResponseWriter, r *http.Request) {
	if p.cfg.Usage == nil {
		writeErr(w, http.StatusNotImplemented, "usage not available")
		return
	}
	q := r.URL.Query()
	hours, _ := strconv.Atoi(q.Get("hours"))
	nicks := map[string]string{}
	for _, st := range p.cfg.Pool.List() {
		if a := p.cfg.Pool.AuthByUID(st.UID); a != nil {
			if d := a.Snapshot(); d.Nickname != "" {
				nicks[d.UID] = d.Nickname
			}
		}
	}
	snap := p.cfg.Usage.Snapshot(hours, nicks)
	// 关键词筛选：只影响返回的 by_account / by_model 列表，totals/totals 系列保持全量。
	if kw := strings.ToLower(strings.TrimSpace(q.Get("q"))); kw != "" {
		snap.ByAccount = filterKeyed(snap.ByAccount, kw)
		snap.ByModel = filterKeyed(snap.ByModel, kw)
	}
	writeJSON(w, http.StatusOK, snap)
}

func filterKeyed(list []usage.KeyedAgg, kw string) []usage.KeyedAgg {
	out := make([]usage.KeyedAgg, 0, len(list))
	for _, x := range list {
		if strings.Contains(strings.ToLower(x.Key), kw) || strings.Contains(strings.ToLower(x.Extra), kw) {
			out = append(out, x)
		}
	}
	return out
}

func (p *Panel) models(w http.ResponseWriter, r *http.Request) {
	// 目录刷新（10 分钟 TTL）：已有目录时改为后台异步刷新，立即返回当前目录——
	// 避免 TTL 到期的那次访问被上游定价/能力/v1 models 等多个串行请求拖住（慢网可到数秒~30s）。
	// 首次（目录还是静态兜底 1 条）才同步拉一次，保证首次打开就有完整目录。
	if a := p.cfg.Pool.Peek(); a != nil {
		if len(p.cfg.Upstream.Catalog()) <= 1 {
			_, _ = p.cfg.Upstream.RefreshModels(a, false)
		} else {
			go func() { _, _ = p.cfg.Upstream.RefreshModels(a, false) }()
		}
	}
	if p.cfg.Models != nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": p.cfg.Models()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": []any{}})
}

// NoteBalance 写入某账号的最新余额快照并失效看板缓存（单账号刷新 / 测试）。
func (p *Panel) NoteBalance(uid string, b *sophnet.Balance) {
	p.noteBalance(uid, b)
	p.dashCache.invalidate()
	if p.cfg.Pool != nil {
		_ = p.cfg.Pool.SaveBalances()
	}
}

// NoteBalanceBulk 批量/定时刷新时写入余额快照：不逐条失效看板缓存，整轮结束由调用方调用 InvalidateDashCache。
func (p *Panel) NoteBalanceBulk(uid string, b *sophnet.Balance) {
	p.noteBalance(uid, b)
}

// InvalidateDashCache 清空余额看板缓存（一轮全池余额刷新结束后调用）。
func (p *Panel) InvalidateDashCache() {
	p.dashCache.invalidate()
}

func (p *Panel) noteBalance(uid string, b *sophnet.Balance) {
	if uid == "" || b == nil {
		return
	}
	p.balanceMu.Lock()
	p.lastBalance[uid] = b
	p.balanceAt[uid] = time.Now()
	// 预警口径与 scheduler 一致：API 可用余额 = 上游 currentBalance − 不可用于 API 的信控额度
	// （creditLimitScope 非 ALL 或已锁定的信控仅限 SophTeam，普通 API Key 调用会 402）；
	// 阈值未设置（<=0）时按默认阈值 1 元（与前端着色口径一致）。
	usable := b.APIUsableBalance()
	// 仅 SophTeam 可用的受限额度（SOPHTEAM/SOPHTEAM_CODE 信控剩余 + sophteamOnlyBalance），
	// 供 Sophteam Team 桥选号：只在有受限额度的账号上跑，才能真正花掉这部分额度。
	restricted := b.SophteamQuota()
	p.balanceAlert[uid] = b.BalanceAlert()
	p.balanceMu.Unlock()
	// 同时写入池的余额快照，供选号策略（余额最多/最少）与余额保护使用。
	if p.cfg.Pool != nil {
		p.cfg.Pool.SetBalanceDetail(uid, usable, restricted)
	}
}

// ---------------------------------------------------------------------------
// 辅助

func (p *Panel) uidFrom(w http.ResponseWriter, r *http.Request) (string, bool) {
	uid := r.PathValue("uid")
	if !validUID(uid) {
		writeErr(w, http.StatusBadRequest, "bad uid")
		return "", false
	}
	return uid, true
}

var uidRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func validUID(s string) bool { return uidRE.MatchString(s) }

func publicErr(err error) string {
	if err == nil {
		return ""
	}
	var ue *sophnet.Error
	if errors.As(err, &ue) {
		msg := fmt.Sprintf("upstream %s http %d", ue.Kind, ue.Status)
		if ue.Msg != "" {
			msg += "：" + ue.Msg
		}
		return msg
	}
	return err.Error()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "encode failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

func userInfoName(ui map[string]any) string {
	if ui == nil {
		return ""
	}
	if v, ok := ui["name"].(string); ok {
		return v
	}
	if v, ok := ui["username"].(string); ok {
		return v
	}
	return ""
}

func userInfoStr(ui map[string]any, key string) string {
	if ui == nil {
		return ""
	}
	if v, ok := ui[key].(string); ok {
		return v
	}
	return ""
}
