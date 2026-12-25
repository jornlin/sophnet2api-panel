// client.go SophNet 上游客户端：推理网关 + 管理面（open-apis）。
//
// 两套基址：
//   - 推理：https://api.sophnet.com/v1（OpenAI 兼容）/ https://api.sophnet.com（Anthropic）
//   - 管理（open-apis）：https://www.sophnet.com/api/open-apis（余额/定价/用量/账单，
//     用 API Key 鉴权，须组织管理员 Key）
//   - 账户侧：https://sophnet.com（账号会话 JWT；登录/续期/组织/项目/建Key/账单）
//
// 凭证：推理与管理面用 API Key（Bearer <session|apikey>），账户侧用会话 token。
// 额度按组织共享，Key 失效即隔离（不换号重续期）。
package sophnet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// 默认基址（测试/面板可覆盖）。
const (
	LLMBase     = "https://api.sophnet.com"
	ManageBase  = "https://www.sophnet.com/api/open-apis"
	AccountBase = "https://sophnet.com"

	// ChatPath 推理路径（加在 LLMBase 后）。
	ChatPath = "/v1/chat/completions"

	// DefaultConfigName 默认模型（目录兜底/别名目标）。
	DefaultConfigName = "DeepSeek-Flash"
	// DefaultConfigNameIntl 国际版默认（SophNet 无国际版，保留符号同口径）。
	DefaultConfigNameIntl = DefaultConfigName
)

var (
	retryAfterRE = regexp.MustCompile(`"retryAfterSeconds"\s*:\s*(\d+)`)
	waitTimeRE   = regexp.MustCompile(`"waitTime"\s*:\s*(\d+)`)
)

// Client 访问 SophNet 上游。
type Client struct {
	llmBase     string
	manageBase  string
	accountBase string

	timeoutMu sync.RWMutex
	short     time.Duration
	header    time.Duration
	idle      time.Duration

	uaMu      sync.RWMutex
	userAgent string

	// HTTP / StreamHTTP 可注入（测试用）。
	HTTP       *http.Client
	StreamHTTP *http.Client

	catMu     sync.RWMutex
	catalog   []ModelInfo
	catAt     time.Time
	refreshMu sync.Mutex // 目录刷新单飞：并发刷新只跑一个，其余直接用当前目录
	// OnCatalog 目录刷新后的回调（main 用来把价格灌进 usage 估算）。
	OnCatalog func([]ModelInfo)
}

// New 按默认基址构造客户端。
func New() *Client {
	return &Client{
		llmBase:     LLMBase,
		manageBase:  ManageBase,
		accountBase: AccountBase,
		short:       30 * time.Second,
		header:      120 * time.Second,
		idle:        300 * time.Second,
		userAgent:   "sophnet2api-panel",
	}
}

// SetTimeouts 设置出站超时。
func (c *Client) SetTimeouts(short, header, idle time.Duration) {
	c.timeoutMu.Lock()
	defer c.timeoutMu.Unlock()
	if short > 0 {
		c.short = short
	}
	if header > 0 {
		c.header = header
	}
	if idle > 0 {
		c.idle = idle
	}
}

// SetIdentity 设置 UA。
func (c *Client) SetIdentity(userAgent string) {
	c.uaMu.Lock()
	defer c.uaMu.Unlock()
	if strings.TrimSpace(userAgent) != "" {
		c.userAgent = userAgent
	}
}

// SetHosts 设置三段基址（空串回落默认）。
func (c *Client) SetHosts(llm, manage, account string) {
	c.llmBase = orDefault(strings.TrimRight(llm, "/"), LLMBase)
	c.manageBase = orDefault(strings.TrimRight(manage, "/"), ManageBase)
	c.accountBase = orDefault(strings.TrimRight(account, "/"), AccountBase)
}

// LLMBase 返回推理基址。
func (c *Client) LLMBase() string { return c.llmBase }

// ManageBase 返回管理面基址。
func (c *Client) ManageBase() string { return c.manageBase }

// AccountBase 返回账户侧基址。
func (c *Client) AccountBase() string { return c.accountBase }

// UserAgent 返回当前请求身份头（验活等直连请求与网关请求保持一致）。
func (c *Client) UserAgent() string { return c.currentUA() }

func (c *Client) currentUA() string {
	c.uaMu.RLock()
	defer c.uaMu.RUnlock()
	if c.userAgent != "" {
		return c.userAgent
	}
	return "sophnet2api-panel"
}

// httpClient 返回共享的 http.Client（复用连接池）。短请求的超时用 shortClient/ctx 控制，
// 不在这里改 Timeout（共享 client 改字段会有竞态）。
func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return sharedHTTP
}

// sharedHTTP 进程级共享 client（连接池复用）；超时由 ctx/调用方控制。
var sharedHTTP = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	MaxIdleConns:          100,
	MaxIdleConnsPerHost:   32,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
}}

// shortCtx 返回带短超时的 context（管理/账户侧短 RPC 用）。
func (c *Client) shortCtx(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, c.shortTimeout())
}

func (c *Client) streamClient() *http.Client {
	if c.StreamHTTP != nil {
		return c.StreamHTTP
	}
	return c.httpClient()
}

func (c *Client) shortTimeout() time.Duration {
	c.timeoutMu.RLock()
	defer c.timeoutMu.RUnlock()
	return c.short
}

// idleTimeout 长请求（生图/流内空闲）的上限。
func (c *Client) headerTimeout() time.Duration {
	c.timeoutMu.RLock()
	defer c.timeoutMu.RUnlock()
	if c.header > 0 {
		return c.header
	}
	return 120 * time.Second
}

func (c *Client) idleTimeout() time.Duration {
	c.timeoutMu.RLock()
	defer c.timeoutMu.RUnlock()
	return c.idle
}

// ---------------------------------------------------------------------------
// 推理：ChatStream（标准 OpenAI SSE，model 改写回请求名由 server 拿 peek 结果处理）

// ChatStreamCtx 发起一次 chat/completions 请求（绑定 ctx：客户端断开时取消上游请求）。
//   - Bearer 优先用账户 API Key（scak- 前缀，推理域只认这个），无 Key 才回落会话 token。
//   - body 原样发出；返回 (流, HTTP 状态码, 错误原文, 分类错误)。流是标准 OpenAI SSE 帧。
func (c *Client) ChatStreamCtx(ctx context.Context, acct *auth.Auth, body []byte, _ string) (io.ReadCloser, int, []byte, error) {
	base := c.llmBase
	url := strings.TrimRight(base, "/") + ChatPath
	if strings.HasSuffix(base, "/v1") {
		url = strings.TrimRight(base, "/") + "/chat/completions"
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// 首字节（响应头）超时：header 时长内没拿到响应头就取消；拿到后停表、不再取消。
	// ctx 的生命周期绑定返回的流：Close 时 cancel（调用方在流消费完毕/出错时 Close）。
	ctx, cancel := context.WithCancel(ctx)
	timer := time.AfterFunc(c.headerTimeout(), cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, 500, nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造上游请求失败"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", c.currentUA())
	if tok := bearerFor(acct); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	parentCtx := ctx
	resp, err := c.streamClient().Do(req)
	stopped := timer.Stop()
	if err != nil {
		// parentCtx 是否已被上层取消（客户端断开 / 请求超时）。
		callerCanceled := parentCtx.Err() != nil
		cancel()
		if callerCanceled {
			return nil, 499, nil, &Error{Kind: ErrClient, Status: 499, Msg: "请求已取消"}
		}
		if !stopped {
			return nil, 504, nil, &Error{Kind: ErrGateway, Status: 504, Msg: "上游首字节超时"}
		}
		return nil, 502, nil, &Error{Kind: ErrServer, Status: 502, Msg: "无法连接 SophNet，请检查网络或代理设置"}
	}
	if !stopped {
		// 响应头在计时器触发瞬间到达：视作超时（流已不可用）。
		_ = resp.Body.Close()
		cancel()
		return nil, 504, nil, &Error{Kind: ErrGateway, Status: 504, Msg: "上游首字节超时"}
	}
	// 正常拿到响应头：流必须 Close 才能释放 ctx（见下方 cancelOnClose）。

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		cancel()
		kind := Classify(resp.StatusCode, string(raw))
		msg := truncate(errorText(raw), 300)
		if msg == "" {
			msg = fmt.Sprintf("上游返回 HTTP %d", resp.StatusCode)
		}
		return nil, resp.StatusCode, raw, &Error{Kind: kind, Status: resp.StatusCode, Msg: msg,
			RetryAfterSecs: retryAfterOf(string(raw)), ServiceUnavailable: queueUnavailable(string(raw))}
	}
	// 流式/非流式统一：上游若回普通 JSON（stream:false），摊成一帧 SSE 交同一管道。
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "event-stream") {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			return nil, 502, nil, &Error{Kind: ErrServer, Status: 502, Msg: "读取上游响应失败"}
		}
		if event := parseSSELine(string(raw)); event.Kind == sseError {
			return nil, event.Status, raw, &Error{Kind: event.Class, Status: event.Status,
				Msg: orDefault(event.Message, event.Raw), RetryAfterSecs: event.RetryAfterSecs,
				ServiceUnavailable: event.ServiceUnavailable}
		}
		frame := deltaFrameOf(raw)
		stream := "data: " + string(frame) + "\n\ndata: [DONE]\n\n"
		return io.NopCloser(strings.NewReader(stream)), resp.StatusCode, nil, nil
	}
	// 200 也可能首帧就是错误对象：先窥一帧。
	br := newPeekReader(resp.Body)
	first, err := br.peekFrame()
	if err != nil {
		_ = resp.Body.Close()
		cancel()
		return nil, 502, nil, &Error{Kind: ErrServer, Status: 502, Msg: "读取上游首帧失败"}
	}
	if first.Kind == sseError {
		_ = resp.Body.Close()
		cancel()
		return nil, first.Status, []byte(first.Raw), &Error{Kind: first.Class, Status: first.Status,
			Msg: orDefault(first.Message, first.Raw), RetryAfterSecs: first.RetryAfterSecs,
			ServiceUnavailable: first.ServiceUnavailable}
	}
	return cancelOnClose(br.stream(), cancel), resp.StatusCode, nil, nil
}

// bearerFor 取账号可用凭据：推理/管理面用账户 API Key（scak- 前缀，实测会话 token
// 不被 api.sophnet.com 接受：「授权信息不正确」）；没有 API Key 时才回退会话 token。
func bearerFor(acct *auth.Auth) string {
	if acct == nil {
		return ""
	}
	if k := acct.APIKeyValue(); k != "" {
		return k
	}
	return acct.TokenValue()
}

// ---------------------------------------------------------------------------
// 续期：/api/sys/login/refresh（账户侧会话）

// RefreshToken 强制用 refreshToken 换票并写回账号。
func (c *Client) RefreshToken(a *auth.Auth) error {
	if a == nil {
		return &Error{Kind: ErrClient, Status: 400, Msg: "账号为空"}
	}
	rt := a.RefreshTokenValue()
	if rt == "" {
		return &Error{Kind: ErrClient, Status: 400, Msg: "该账号没有 refreshToken，无法续期，请重新登录"}
	}
	body, _ := json.Marshal(map[string]any{"refreshToken": rt})
	resp, status, raw, err := c.accountJSON(http.MethodPost, "/api/sys/login/refresh", body, "")
	if err != nil {
		return err
	}
	if status >= 400 || resp == nil {
		kind := Classify(status, string(raw))
		if status == 401 || kind == ErrSessionDead {
			return &Error{Kind: ErrSessionDead, Status: 401, Msg: "refreshToken 已失效，请重新登录"}
		}
		return &Error{Kind: ErrServer, Status: 502, Msg: "续期失败"}
	}
	token := text(resp, "token")
	refresh := text(resp, "refreshToken")
	expires := text(resp, "expires")
	refreshExpires := text(resp, "refreshExpires")
	if token == "" {
		return &Error{Kind: ErrServer, Status: 502, Msg: "续期响应缺少 token"}
	}
	a.SetSession(token, refresh, expires, refreshExpires)
	a.Lock()
	a.LastRefresh = time.Now().Format(time.RFC3339)
	a.Unlock()
	if err := a.SaveAtomic(); err != nil {
		return fmt.Errorf("落盘新凭证失败: %w", err)
	}
	return nil
}

// RefreshTokenIfNeeded 在 token 快过期时续期。
//
// **仅当账号没有可用 API Key 时**才在这次请求上去续期：推理走 API Key（scak-，不依赖
// 会话），会话 token 过期不该拦住推理请求。账户侧调用（余额/账单/组织）在 panel/scheduler
// 里各自按需调用会触发 EnsureSession（下方）。
func (c *Client) RefreshTokenIfNeeded(a *auth.Auth, skew time.Duration) (bool, error) {
	if a == nil || !a.CanRefresh() {
		return false, nil
	}
	if a.APIKeyValue() != "" {
		// 推理用 API Key；会话 token 过期不影响推理，也不在这一步顺手续期。
		return false, nil
	}
	if !a.NeedsRefresh(skew) {
		return false, nil
	}
	if err := c.RefreshToken(a); err != nil {
		return false, err
	}
	return true, nil
}

// sessionRefreshSkew 会话自动续期的提前量：access token 只有 ~2 小时有效期，调度器
// 余额刷新间隔默认 5 分钟；提前量太小会频繁错过，导致会话先过期再被动续期。
// 留 10 分钟让周期性刷新能稳定命中。
const sessionRefreshSkew = 10 * time.Minute

// EnsureSession 保证账户侧会话有效（过期时尝试续期）；仅在没有 refreshToken 或续期失败时
// 返回 false（调用方按失败处理）。账户侧调用（余额/看板/建 Key/组织）前调用。
func (c *Client) EnsureSession(a *auth.Auth) error {
	if a == nil {
		return nil
	}
	if a.TokenValue() == "" {
		return &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少会话 token"}
	}
	if !a.CanRefresh() || !a.NeedsRefresh(sessionRefreshSkew) {
		return nil
	}
	return c.RefreshToken(a)
}

// ---------------------------------------------------------------------------
// 账户侧 JSON 请求（会话 token 或 API Key）

// accountJSON 调账户侧接口（sophnet.com/api/...）。authToken 为空则不带鉴权头。
// 返回解析后的 result 对象（若响应是 {status:0,result:{...}} 形态）。
func (c *Client) accountJSON(method, path string, body []byte, authToken string) (map[string]any, int, []byte, error) {
	url := strings.TrimRight(c.accountBase, "/") + path
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, 500, nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造请求失败"}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.currentUA())
	if authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, 502, nil, &Error{Kind: ErrServer, Status: 502, Msg: "无法连接 SophNet 账户侧"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return nil, resp.StatusCode, raw, nil
	}
	obj, err := parseEnvelope(raw)
	if err != nil {
		return nil, resp.StatusCode, raw, nil
	}
	return obj, resp.StatusCode, raw, nil
}

// parseEnvelope 解析 {status, message, result} 外壳；若顶层就是对象且带 status!=0 则视为业务错误。
func parseEnvelope(raw []byte) (map[string]any, error) {
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	if st, ok := intOf(top["status"]); ok && st != 0 && st != 200 {
		msg := text(top, "message", "msg")
		if eo, ok := top["error"].(map[string]any); ok {
			if m := text(eo, "message"); m != "" {
				msg = m
			}
		}
		return nil, &BusinessError{Code: st, Message: orDefault(msg, "上游业务拒绝")}
	}
	if res, ok := top["result"].(map[string]any); ok {
		return res, nil
	}
	return top, nil
}

// ---------------------------------------------------------------------------
// 通用 helper

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func retryAfterOf(raw string) int64 {
	flat := strings.ReplaceAll(raw, `\`, "")
	for _, re := range []*regexp.Regexp{retryAfterRE, waitTimeRE} {
		if m := re.FindStringSubmatch(flat); len(m) == 2 {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

func errorText(body []byte) string {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err == nil {
		if eo, ok := obj["error"].(map[string]any); ok {
			if m := text(eo, "message"); m != "" {
				return m
			}
		}
		if m := text(obj, "message", "msg", "error"); m != "" {
			return m
		}
	}
	return strings.TrimSpace(string(body))
}

func truncate(value string, n int) string {
	runes := []rune(value)
	if len(runes) <= n {
		return value
	}
	return string(runes[:n])
}

func text(payload map[string]any, keys ...string) string {
	for _, key := range keys {
		switch value := payload[key].(type) {
		case string:
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		case json.Number:
			return value.String()
		case float64:
			return strconv.FormatFloat(value, 'f', -1, 64)
		}
	}
	return ""
}

func intOf(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case json.Number:
		if n, err := typed.Int64(); err == nil {
			return int(n), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
			return n, true
		}
	}
	return 0, false
}

// deltaFrameOf 把非流式 chat.completion 摊成同形状的一帧 chunk（message → delta）。
func deltaFrameOf(raw []byte) []byte {
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil {
		return raw
	}
	choices, _ := frame["choices"].([]any)
	if len(choices) == 0 {
		return raw
	}
	choice, _ := choices[0].(map[string]any)
	if choice == nil {
		return raw
	}
	if msg, ok := choice["message"].(map[string]any); ok {
		if _, hasDelta := choice["delta"]; !hasDelta {
			choice["delta"] = msg
		}
	}
	out, err := json.Marshal(frame)
	if err != nil {
		return raw
	}
	return out
}

// RegionCN SophNet 单地区。
const RegionCN = "cn"

// EnsureContext 保证账号已带 org/project 上下文（登录后可能未补全，需调组织接口补）。
func (c *Client) EnsureContext(a *auth.Auth) error {
	if a == nil {
		return nil
	}
	// 先保证会话有效（过期时续期）：账户侧调用都靠会话 token。
	if err := c.EnsureSession(a); err != nil {
		return err
	}
	if a.OrgID != "" && a.ProjectID != "" {
		return nil
	}
	tok := a.TokenValue()
	if tok == "" {
		return &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少会话 token"}
	}
	// 拉 joined-org → 取首个组织 → 拉 projects → 取首个项目
	orgs, err := c.OrgList(tok)
	if err != nil {
		return err
	}
	if len(orgs) == 0 {
		return &BusinessError{Code: 0, Message: "该账号没有可用组织"}
	}
	org := orgs[0]
	orgID := org.ID
	orgUUID := org.UUID
	projs, err := c.ProjectList(tok, orgID)
	if err != nil {
		return err
	}
	var prjID, prjUUID string
	if len(projs) > 0 {
		prjID = projs[0].ID
		prjUUID = projs[0].UUID
	}
	a.SetContext(orgID, orgUUID, prjID, prjUUID)
	return a.SaveAtomic()
}

// cancelOnClose 包装流：Close 时释放 ctx（否则 ctx 会泄漏到请求结束）。
func cancelOnClose(rc io.ReadCloser, cancel context.CancelFunc) io.ReadCloser {
	return &cancelReader{rc: rc, cancel: cancel}
}

type cancelReader struct {
	rc     io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelReader) Read(p []byte) (int, error) { return c.rc.Read(p) }
func (c *cancelReader) Close() error {
	err := c.rc.Close()
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	return err
}
