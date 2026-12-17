// Package panel SophNet 同进程管理面板：账号（会话）与 API Key 管理、余额、模型、配置、日志。
package panel

import (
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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/httpauth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/reqlog"
	"github.com/jornlin/sophnet2api-panel/internal/scheduler"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
	"github.com/jornlin/sophnet2api-panel/internal/usage"
)

// Config 面板依赖。
type Config struct {
	Pool       *pool.Pool
	Upstream   *sophnet.Client
	Scheduler  *scheduler.Scheduler
	AuthDir    string
	APIKey     string
	Version    string
	BindAll    bool
	Logs       *Ring
	Models     func() []map[string]any
	Usage      *usage.Recorder
	RequestLog *reqlog.Recorder
	ConfigPath string
	LoadConfig func() (any, error)
	SaveConfig func(raw []byte) ([]string, error)
}

// Panel 挂在 /panel/ 下。
type Panel struct {
	cfg     Config
	mux     *http.ServeMux
	started time.Time
	logs    *Ring

	keyMu  sync.RWMutex
	apiKey string

	smsMu       sync.Mutex
	smsAttempts map[string][]time.Time

	balanceMu   sync.Mutex
	lastBalance map[string]*sophnet.Balance
	balanceAt   map[string]time.Time
}

// New 构建面板。
func New(cfg Config) *Panel {
	if cfg.Logs == nil {
		cfg.Logs = NewRing(400)
	}
	p := &Panel{
		cfg: cfg, mux: http.NewServeMux(), started: time.Now(), logs: cfg.Logs,
		apiKey: cfg.APIKey, smsAttempts: map[string][]time.Time{},
		lastBalance: map[string]*sophnet.Balance{}, balanceAt: map[string]time.Time{},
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
	p.mux.HandleFunc("POST /panel/api/login/code", p.withAuth(p.loginCode))
	p.mux.HandleFunc("POST /panel/api/login/password", p.withAuth(p.loginPassword))
	p.mux.HandleFunc("POST /panel/api/login/device/start", p.withAuth(p.deviceStart))
	p.mux.HandleFunc("POST /panel/api/login/device/poll", p.withAuth(p.devicePoll))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/json", p.withAuth(p.accountCredential))
	p.mux.HandleFunc("POST /panel/api/accounts/import", p.withAuth(p.accountImport))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/refresh", p.withAuth(p.accountRefresh))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/disable", p.withAuth(p.accountDisable))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/enable", p.withAuth(p.accountEnable))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/remove", p.withAuth(p.accountRemove))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/clear-cooldown", p.withAuth(p.accountClear))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/balance", p.withAuth(p.accountBalance))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/balance", p.withAuth(p.accountBalance))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/key", p.withAuth(p.accountCreateKey))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/reauth/options", p.withAuth(p.accountReauthOptions))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/reauth/verify", p.withAuth(p.accountReauthVerify))

	// 余额 / 用量 / 模型
	p.mux.HandleFunc("POST /panel/api/balance", p.withAuth(p.balanceAll))
	p.mux.HandleFunc("GET /panel/api/balance", p.withAuth(p.balanceGet))
	p.mux.HandleFunc("GET /panel/api/dashboard", p.withAuth(p.dashboard))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/threshold", p.withAuth(p.accountThreshold))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/deactivate", p.withAuth(p.accountDeactivate))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/restore", p.withAuth(p.accountRestore))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/keys", p.withAuth(p.accountKeys))
	p.mux.HandleFunc("POST /panel/api/accounts/{uid}/key/test", p.withAuth(p.accountKeyTest))
	p.mux.HandleFunc("GET /panel/api/services", p.withAuth(p.servicesView))
	p.mux.HandleFunc("GET /panel/api/accounts/{uid}/billing", p.withAuth(p.accountBilling))
	p.mux.HandleFunc("GET /panel/api/usage", p.withAuth(p.usageView))
	p.mux.HandleFunc("GET /panel/api/billing", p.withAuth(p.billingView))
	p.mux.HandleFunc("GET /panel/api/models", p.withAuth(p.models))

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
	Usage      *usage.Agg       `json:"usage,omitempty"`
	Balance    *sophnet.Balance `json:"balance,omitempty"`
	BalancedAt string           `json:"balanced_at,omitempty"`
}

func (p *Panel) overview(w http.ResponseWriter, r *http.Request) { p.writeOverview(w) }

func (p *Panel) writeOverview(w http.ResponseWriter) {
	now := time.Now()
	var accounts []accountRow
	for _, st := range p.cfg.Pool.List() {
		row := accountRow{Status: st}
		p.balanceMu.Lock()
		row.Balance = p.lastBalance[st.UID]
		if t, ok := p.balanceAt[st.UID]; ok {
			row.BalancedAt = t.Format(time.RFC3339)
		}
		p.balanceMu.Unlock()
		accounts = append(accounts, row)
	}
	_ = accounts
	health := "ok"
	disabled, cooling, inflight := 0, 0, 0
	for _, a := range accounts {
		if a.Disabled {
			disabled++
		}
		if a.Cooling {
			cooling++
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
			"in_flight": inflight,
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

func (p *Panel) requestLogs(w http.ResponseWriter, r *http.Request) {
	if p.cfg.RequestLog == nil {
		writeErr(w, http.StatusNotImplemented, "request logger not available")
		return
	}
	limit := 200
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	q := r.URL.Query()
	flt := reqlog.Filter{
		Outcome:   q.Get("outcome"),
		Account:   q.Get("account"),
		Model:     q.Get("model"),
		ClientIP:  q.Get("client_ip"),
		UserAgent: q.Get("user_agent"),
		From:      parseTimeParam(q.Get("from")),
		To:        parseTimeParam(q.Get("to")),
	}
	snap := p.cfg.RequestLog.Snapshot()
	entries, err := p.cfg.RequestLog.ReadArchive(limit, flt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	archived := snap.Archive.Enabled
	if !archived {
		entries = entries[:0]
		for _, e := range snap.Recent {
			if flt.Match(e) {
				entries = append(entries, e)
			}
		}
		if len(entries) > limit {
			entries = entries[:limit]
		}
	}
	if entries == nil {
		entries = []reqlog.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"metrics": snap, "entries": entries, "limit": limit, "archived": archived,
	})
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

func (p *Panel) logsHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"logs": p.logs.Snapshot()})
}

// ---------------------------------------------------------------------------
// 账号 —— 短信验证码登录

// loginCode 完成短信验证码登录（POST /panel/api/login/code）。
// body: {phoneNumber, code, business?, client?}. 发码需人工在官方页面/客户端完成。
func (p *Panel) loginCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PhoneNumber string `json:"phoneNumber"`
		Code        string `json:"code"`
		Business    string `json:"business"`
		Client      string `json:"client"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	in.PhoneNumber = strings.TrimSpace(in.PhoneNumber)
	in.Code = strings.TrimSpace(in.Code)
	if in.PhoneNumber == "" || in.Code == "" {
		writeErr(w, http.StatusBadRequest, "phoneNumber 与 code 必填")
		return
	}
	// 本地限流：按手机号限制尝试频率。
	if !p.allowSms(in.PhoneNumber) {
		writeErr(w, http.StatusTooManyRequests, "尝试过于频繁，请稍后重试")
		return
	}
	lr, err := p.cfg.Upstream.LoginWithCode(in.PhoneNumber, in.Code, in.Business, in.Client)
	if err != nil {
		p.noteSms(in.PhoneNumber)
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	p.finishLogin(w, lr)
}

func (p *Panel) loginPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Account  string `json:"account"`
		Password string `json:"password"`
		Business string `json:"business"`
		Client   string `json:"client"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(in.Account) == "" || in.Password == "" {
		writeErr(w, http.StatusBadRequest, "account 与 password 必填")
		return
	}
	lr, err := p.cfg.Upstream.LoginWithPassword(in.Account, in.Password, in.Business, in.Client)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	p.finishLogin(w, lr)
}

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
		if acct.CreatedAt == "" {
			acct.CreatedAt = ex.CreatedAt
		}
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	if a.ProjectID == "" {
		writeErr(w, http.StatusBadRequest, "账号没有项目上下文")
		return
	}
	key, err := p.cfg.Upstream.CreateAccountKey(a.TokenValue(), a.ProjectID)
	if err != nil {
		var be *sophnet.BusinessError
		if errors.As(err, &be) && be.Code == 460 {
			writeJSON(w, http.StatusAccepted, map[string]any{
				"sudu_required": true,
				"message":       "需要二次验证：先到官方控制台「验证身份」，或完成 re-auth 验证后再创建 Key",
			})
			return
		}
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	a.SetAPIKey(key)
	_ = a.SaveAtomic()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "api_key": key})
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

func (p *Panel) accountReauthVerify(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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

// accountKeys 列账号项目下的 API Key（含最后使用时间/状态）。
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
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	list, err := p.cfg.Upstream.KeyList(a.TokenValue(), a.ProjectID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, publicErr(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": list})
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
	key := a.APIKeyValue()
	if key == "" {
		writeErr(w, http.StatusBadRequest, "该账号没有 API Key")
		return
	}
	status, errMsg := p.cfg.Upstream.TestAPIKey(key)
	writeJSON(w, http.StatusOK, map[string]any{"ok": status == http.StatusOK, "status": status, "message": errMsg})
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
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "begin": begin, "end": end, "billing": b})
}

// servicesView 返回项目已启用服务（账户侧 /orgs/{org}/projects/{pid}/services）。
func (p *Panel) servicesView(w http.ResponseWriter, r *http.Request) {
	var out []map[string]any
	for _, st := range p.cfg.Pool.List() {
		a := p.cfg.Pool.AuthByUID(st.UID)
		if a == nil {
			continue
		}
		if err := p.cfg.Upstream.EnsureContext(a); err != nil {
			continue
		}
		list, err := p.cfg.Upstream.ProjectsServices(a.TokenValue(), a.OrgID, a.ProjectID)
		row := map[string]any{"uid": st.UID, "org_id": a.OrgID, "project_id": a.ProjectID, "count": len(list)}
		if err != nil {
			row["error"] = publicErr(err)
		} else {
			row["services"] = list
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": out})
}

// ---------------------------------------------------------------------------
// 余额 / 用量 / 模型

func (p *Panel) refreshBalance(a *auth.Auth) (*sophnet.Balance, error) {
	if err := p.cfg.Upstream.EnsureContext(a); err != nil {
		return nil, err
	}
	b, err := p.cfg.Upstream.BalanceOf(a.TokenValue(), a.OrgID)
	if err != nil {
		return nil, err
	}
	p.NoteBalance(a.UID, b)
	return b, nil
}

func (p *Panel) balanceAll(w http.ResponseWriter, r *http.Request) {
	if p.cfg.Scheduler != nil {
		run := p.cfg.Scheduler.RunRefreshNow()
		writeJSON(w, http.StatusOK, run)
		return
	}
	var out []map[string]any
	for _, st := range p.cfg.Pool.List() {
		a := p.cfg.Pool.AuthByUID(st.UID)
		if a == nil {
			continue
		}
		b, err := p.refreshBalance(a)
		item := map[string]any{"uid": st.UID}
		if err != nil {
			item["error"] = err.Error()
		} else {
			item["balance"] = b
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": out})
}

// dashboard 汇总各账号的资源看板（账户侧 billing_board）。
func (p *Panel) dashboard(w http.ResponseWriter, r *http.Request) {
	var rows []map[string]any
	for _, st := range p.cfg.Pool.List() {
		a := p.cfg.Pool.AuthByUID(st.UID)
		if a == nil {
			continue
		}
		if err := p.cfg.Upstream.EnsureContext(a); err != nil {
			rows = append(rows, map[string]any{"uid": st.UID, "error": publicErr(err)})
			continue
		}
		d, err := p.cfg.Upstream.DashBoardOf(a.TokenValue(), a.OrgID)
		row := map[string]any{"uid": st.UID}
		if err != nil {
			row["error"] = publicErr(err)
		} else {
			row["dashboard"] = d
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": rows})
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

// billingView 返回最近一次 open-apis 账单快照（有 API Key 才拉得到）。
// ?refresh=1 触发一次即时拉取。
func (p *Panel) billingView(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("refresh") == "1" && p.cfg.Scheduler != nil {
		p.cfg.Scheduler.RunUsageRefresh()
	}
	rows, at, errMsg := scheduler.BillingSnapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"rows": rows, "updated_at": at, "error": errMsg,
	})
}

func (p *Panel) usageView(w http.ResponseWriter, r *http.Request) {
	if p.cfg.Usage == nil {
		writeErr(w, http.StatusNotImplemented, "usage not available")
		return
	}
	hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
	snap := p.cfg.Usage.Snapshot(hours, nil)
	writeJSON(w, http.StatusOK, snap)
}

func (p *Panel) models(w http.ResponseWriter, r *http.Request) {
	// 尽力刷新一次模型目录（10 分钟 TTL；失败不影响返回）。
	if a := p.cfg.Pool.Peek(); a != nil {
		_, _ = p.cfg.Upstream.RefreshModels(a, false)
	}
	if p.cfg.Models != nil {
		writeJSON(w, http.StatusOK, map[string]any{"models": p.cfg.Models()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": []any{}})
}

// NoteBalance 写入某账号的最新余额快照（调度器刷新回调 / 面板刷新共用）。
func (p *Panel) NoteBalance(uid string, b *sophnet.Balance) {
	if uid == "" || b == nil {
		return
	}
	p.balanceMu.Lock()
	p.lastBalance[uid] = b
	p.balanceAt[uid] = time.Now()
	p.balanceMu.Unlock()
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

func (p *Panel) allowSms(phone string) bool {
	p.smsMu.Lock()
	defer p.smsMu.Unlock()
	now := time.Now()
	window := now.Add(-10 * time.Minute)
	list := p.smsAttempts[phone]
	keep := list[:0]
	for _, t := range list {
		if t.After(window) {
			keep = append(keep, t)
		}
	}
	p.smsAttempts[phone] = keep
	return len(keep) < 10
}

func (p *Panel) noteSms(phone string) {
	p.smsMu.Lock()
	p.smsAttempts[phone] = append(p.smsAttempts[phone], time.Now())
	p.smsMu.Unlock()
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
