// account.go SophNet 账户侧接口（sophnet.com/api/...）：登录、组织、项目、余额、
// 用量、账单、API Key 创建/列表。这些接口实测确认（2026-12-17 现场短信登录 + 控制台）。
package sophnet

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Org 组织条目。
type Org struct {
	ID   string `json:"id"`
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// Project 项目条目。
type Project struct {
	ID   string `json:"id"`
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// Balance 组织余额（实测：/api/orgs/{id}/balance 的 result）。
type Balance struct {
	CurrentBalance            float64 `json:"currentBalance"`
	CurrentBalanceWithoutGift float64 `json:"currentBalanceWithoutGift"`
	CurrentGiftBalance        float64 `json:"currentGiftBalance"`
	BalanceThreshold          float64 `json:"balanceThreshold"`
	CreditLimit               float64 `json:"creditLimit"`
	CreditLimitScope          string  `json:"creditLimitScope"` // ALL / SOPHTEAM / SOPHTEAM_CODE
	CreditLimitLocked         bool    `json:"creditLimitLocked,omitempty"`
	CurrentDebt               float64 `json:"currentDebt"`
	SecurityDeposit           float64 `json:"securityDeposit"`
	// SophteamOnlyBalance SophTeam 专用余额（¥）。上游 2026-12-29 新增，字符串形式（如
	// "460.00000000"）：邀请赠金重分类等只进不出公共池的部分，仅 SophTeam 渠道可用，
	// 不计入 currentBalance，普通 API Key 不可用。
	SophteamOnlyBalance float64 `json:"sophteamOnlyBalance,omitempty"`
}

// CreditUsableForAPI 信控额度是否可用于普通 API Key 调用。
// 实测（2026-12-20）：creditLimitScope=ALL 的信控可直接用于 /v1/* 调用；
// SOPHTEAM / SOPHTEAM_CODE 的信控（新用户额度）仅限 SophTeam Agent/Code 使用，
// 普通 API Key 调用会返回 HTTP 402「余额不足；另有 100 元新用户额度仅限 SophTeam Agent 使用」。
// creditLimitLocked=true 表示信控已锁定，同样不可用。无信控时返回 false。
func (b *Balance) CreditUsableForAPI() bool {
	if b == nil || b.CreditLimit <= 0 || b.CreditLimitLocked {
		return false
	}
	return strings.EqualFold(b.CreditLimitScope, "ALL")
}

// APIUsableBalance 返回普通 API Key 实际可用的余额（元）：
//   - 信控可用于 API（scope=ALL 且未锁定）：currentBalance（= 充值 + 赠送 + 信控 − 欠费）；
//   - 否则：currentBalance − creditLimit（= 充值 + 赠送 − 欠费），不含仅限 SophTeam 的信控/新用户额度。
//
// 注意：上游 currentBalance 本身就不含 SophteamOnlyBalance（2026-12-29 起邀请赠金重分类
// 转入该字段，仅 SophTeam 渠道可用），所以这里不需要再扣减它。
func (b *Balance) APIUsableBalance() float64 {
	if b == nil {
		return 0
	}
	if b.CreditLimit <= 0 || b.CreditUsableForAPI() {
		return b.CurrentBalance
	}
	return b.CurrentBalance - b.CreditLimit
}

// SophteamQuota 返回「仅 SophTeam 产品可用」的额度（元）：
//   - 普通 API 不可用的信控额度剩余部分（creditLimitScope 非 ALL 或已锁定）：creditLimit − currentDebt；
//   - sophteamOnlyBalance（2026-12-29 邀请赠金重分类）。
//
// 这两部分普通 API（api.sophnet.com / open-apis）都不能用，只能通过 Sophteam Agent 消耗；
// 面板用它做「Sophteam Team 桥」的选号依据。
func (b *Balance) SophteamQuota() float64 {
	if b == nil {
		return 0
	}
	var q float64
	if b.CreditLimit > 0 && !b.CreditLimitLocked && !b.CreditUsableForAPI() {
		if rem := b.CreditLimit - b.CurrentDebt; rem > 0 {
			q += rem
		}
	}
	if b.SophteamOnlyBalance > 0 {
		q += b.SophteamOnlyBalance
	}
	return q
}

// DefaultBalanceThreshold 上游未设置余额预警阈值（<=0）时使用的默认阈值（元）。
const DefaultBalanceThreshold = 1

// AlertThreshold 返回生效的余额预警阈值：上游设置了正数阈值则用上游值，否则用默认值 1。
func (b *Balance) AlertThreshold() float64 {
	if b != nil && b.BalanceThreshold > 0 {
		return b.BalanceThreshold
	}
	return DefaultBalanceThreshold
}

// BalanceAlert 报告 API 可用余额是否低于生效的预警阈值（严格小于）。
func (b *Balance) BalanceAlert() bool {
	if b == nil {
		return false
	}
	return b.APIUsableBalance() < b.AlertThreshold()
}

// APIKey 项目下的 API Key 条目。
// 注意：上游列表里的 apikey 是打码串（如 scak****zRfA），拿不到完整明文。
type APIKey struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Key        string `json:"apikey,omitempty"`
	Status     string `json:"status,omitempty"`
	Creator    string `json:"creator,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	// Key 配额（上游项目 API Key 列表返回；UNLIMITED 时限额字段为空）。
	QuotaType          string  `json:"quotaType,omitempty"`          // UNLIMITED / MONTH / WEEK / DAY / ONCE
	QuotaLimit         float64 `json:"quotaLimit,omitempty"`         // 限额（元/额度）
	UsedAmount         float64 `json:"usedAmount,omitempty"`         // 已用
	UsagePercent       float64 `json:"usagePercent,omitempty"`       // 已用百分比（0-100）
	QuotaEffectiveFrom string  `json:"quotaEffectiveFrom,omitempty"` // 配额生效时间
	PermissionMode     string  `json:"permissionMode,omitempty"`     // ALL / RESTRICTED ...
	SourceUnrestricted bool    `json:"sourceUnrestricted,omitempty"`
	// InGateway 由面板按本地 api_key 拨款后标注：这行是否就是网关正在用的 Key。
	InGateway bool `json:"in_gateway,omitempty"`
}

// OrgList 拉账号加入的组织列表（GET /api/orgs/joined-org）。
func (c *Client) OrgList(token string) ([]Org, error) {
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/joined-org?pageNum=1&pageSize=50", nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取组织失败"}
	}
	list := listOf(obj)
	out := make([]Org, 0, len(list))
	for _, m := range list {
		o := Org{
			ID:   text(m, "id", "orgId"),
			UUID: text(m, "uuid", "orgUuid"),
			Name: text(m, "name"),
		}
		if o.ID != "" {
			out = append(out, o)
		}
	}
	return out, nil
}

// ProjectList 拉组织下的项目列表（GET /api/orgs/{orgId}/projects）。
func (c *Client) ProjectList(token, orgID string) ([]Project, error) {
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/"+url.PathEscape(orgID)+"/projects?pageNum=1&pageSize=50", nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取项目失败"}
	}
	list := listOf(obj)
	out := make([]Project, 0, len(list))
	for _, m := range list {
		pr := Project{ID: text(m, "id"), UUID: text(m, "uuid"), Name: text(m, "name")}
		if pr.ID != "" {
			out = append(out, pr)
		}
	}
	return out, nil
}

// BalanceOf 查组织余额（GET /api/orgs/{orgId}/balance）。
func (c *Client) BalanceOf(token, orgID string) (*Balance, error) {
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/"+url.PathEscape(orgID)+"/balance", nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取余额失败"}
	}
	return &Balance{
		CurrentBalance:            ftext(obj, "currentBalance"),
		CurrentBalanceWithoutGift: ftext(obj, "currentBalanceWithoutGift"),
		CurrentGiftBalance:        ftext(obj, "currentGiftBalance"),
		BalanceThreshold:          ftext(obj, "balanceThreshold"),
		CreditLimit:               ftext(obj, "creditLimit"),
		CreditLimitScope:          text(obj, "creditLimitScope"),
		CreditLimitLocked:         boolOf(obj, "creditLimitLocked"),
		CurrentDebt:               ftext(obj, "currentDebt"),
		SecurityDeposit:           ftext(obj, "securityDeposit"),
		SophteamOnlyBalance:       ftext(obj, "sophteamOnlyBalance"),
	}, nil
}

// KeyList 列项目 API Key（GET /api/projects/{pid}/apikey?pageNum&pageSize）。
func (c *Client) KeyList(token, projectID string) ([]APIKey, error) {
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/projects/"+url.PathEscape(projectID)+"/apikey?pageNum=1&pageSize=200", nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取 API Key 列表失败"}
	}
	list := listOf(obj)
	out := make([]APIKey, 0, len(list))
	for _, m := range list {
		k := APIKey{
			ID:                 text(m, "id"),
			Name:               text(m, "name"),
			Key:                text(m, "apikey", "apiKey"),
			Status:             text(m, "status"),
			Creator:            text(m, "creator", "creatorName", "createUser", "createBy"),
			CreatedAt:          text(m, "createdAt", "createTime"),
			LastUsedAt:         text(m, "lastUsedTime", "lastUsedAt"),
			QuotaType:          text(m, "quotaType"),
			QuotaLimit:         ftext(m, "quotaLimit"),
			UsedAmount:         ftext(m, "usedAmount"),
			UsagePercent:       ftext(m, "usagePercent"),
			QuotaEffectiveFrom: text(m, "quotaEffectiveFrom"),
			PermissionMode:     text(m, "permissionMode"),
			SourceUnrestricted: boolOf(m, "sourceUnrestricted"),
		}
		out = append(out, k)
	}
	return out, nil
}

// CreateAccountKey 创建账户 API Key（POST /api/projects/{pid}/sophcode-apikey）。
// 客户端的 APIKeyManager 走的就是这个端点；返回的 value 可能只有一次可读。
func (c *Client) CreateAccountKey(token, projectID string) (string, error) {
	obj, status, raw, err := c.accountJSON(http.MethodPost, "/api/projects/"+url.PathEscape(projectID)+"/sophcode-apikey", []byte("{}"), token)
	if err != nil {
		return "", err
	}
	if isSudoRequired(status, raw) {
		return "", &BusinessError{Code: 460, Message: "需要先在官方控制台验证身份（SUDO_REQUIRED）"}
	}
	if status >= 400 || obj == nil {
		kind := Classify(status, string(raw))
		if kind == ErrSessionDead {
			return "", &Error{Kind: ErrSessionDead, Status: 401, Msg: "登录态失效，请重新登录"}
		}
		return "", &Error{Kind: kind, Status: status, Msg: "创建 API Key 失败"}
	}
	key := text(obj, "apikey", "apiKey", "key", "value")
	if key == "" {
		return "", &BusinessError{Code: 0, Message: "创建成功但响应未带 key"}
	}
	return key, nil
}

// DeleteAccountKey 删除项目下的 API Key（DELETE /api/projects/apikey/{id}）。
// 实测（官网前端同款路径）：成功返回 {status:0,result:null}；若 Key 正被 Sophclaw 服务使用会返回业务错误。
// 注意：必须传上游列表里的数字 id，不能用打码值。
func (c *Client) DeleteAccountKey(token, id string) error {
	obj, status, raw, err := c.accountJSON(http.MethodDelete, "/api/projects/apikey/"+url.PathEscape(id), nil, token)
	if err != nil {
		return err
	}
	if status >= 400 {
		// 删除和其它写操作一样可能要求二次验证（sudo required）：
		// HTTP 403 + {status:46001, error:{code:"SUDO_REQUIRED"}}；转成 BusinessError 让上层引导重验证。
		if isSudoRequired(status, raw) {
			return &BusinessError{Code: 46001, Message: "请重新验证身份后继续操作"}
		}
		kind := Classify(status, string(raw))
		if kind == ErrSessionDead {
			return &Error{Kind: ErrSessionDead, Status: 401, Msg: "登录态失效，请重新登录"}
		}
		return &Error{Kind: kind, Status: status, Msg: "删除 API Key 失败"}
	}
	// result 为 null，obj 为 nil 也算成功；但业务外壳 status!=0 会被 accountJSON 转成 BusinessError。
	_ = obj
	return nil
}

// listOf 从 result 对象里取列表（result 可能是数组或 {list:[...]} 或 {items}）。
func listOf(obj map[string]any) []map[string]any {
	if obj == nil {
		return nil
	}
	var raw []any
	for _, k := range []string{"list", "items", "records", "data", "content"} {
		if v, ok := obj[k].([]any); ok {
			raw = v
			break
		}
	}
	if raw == nil {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, v := range raw {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// ftext 读 JSON 数值字段（float64 / 字符串）。
func ftext(m map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if f, ok := asFloat(v); ok {
				return f
			}
		}
	}
	return 0
}

// --- 登录（设备授权） ---

// LoginResult 是登录响应 result 的结构。
type LoginResult struct {
	Token          string         `json:"token"`
	Expires        string         `json:"expires"`
	RefreshToken   string         `json:"refreshToken"`
	RefreshExpires string         `json:"refreshExpires"`
	SecureMode     bool           `json:"secureMode"`
	UserInfo       map[string]any `json:"userInfo"`
	IsFirstLogin   bool           `json:"isFirstLogin"`
}

// loginEnvelope 解析登录响应 (status:0 + result)。
func loginEnvelope(obj map[string]any) *LoginResult {
	if obj == nil {
		return nil
	}
	lr := &LoginResult{
		Token:          text(obj, "token"),
		Expires:        text(obj, "expires"),
		RefreshToken:   text(obj, "refreshToken"),
		RefreshExpires: text(obj, "refreshExpires"),
		SecureMode:     boolVal(obj["secureMode"]),
		IsFirstLogin:   boolVal(obj["isFirstLogin"]),
	}
	if ui, ok := obj["userInfo"].(map[string]any); ok {
		lr.UserInfo = ui
	}
	return lr
}

func boolVal(v any) bool {
	b, _ := v.(bool)
	return b
}

// DeviceAuthStart 设备授权第一步（POST /auth/device）。
type DeviceAuth struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	Interval                int    `json:"interval"`
	ExpiresIn               int    `json:"expires_in"`
}

// DeviceAuthStart 申请 device_code/user_code。
func (c *Client) DeviceAuthStart(clientName string) (*DeviceAuth, error) {
	if clientName == "" {
		clientName = "sophcode-desktop"
	}
	body, _ := json.Marshal(map[string]any{"client": clientName})
	url := strings.TrimRight(c.accountBase, "/") + "/api/open-apis/sophcode-cli/auth/device"
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "设备授权请求失败"}
	}
	defer resp.Body.Close()
	var da DeviceAuth
	if err := json.NewDecoder(resp.Body).Decode(&da); err != nil {
		return nil, err
	}
	if da.DeviceCode == "" {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "设备授权响应缺少 device_code"}
	}
	return &da, nil
}

// DeviceAuthPoll 轮询设备授权结果（POST /auth/device/token）。
func (c *Client) DeviceAuthPoll(deviceCode string) (*LoginResult, error) {
	body, _ := json.Marshal(map[string]any{"deviceCode": deviceCode})
	url := strings.TrimRight(c.accountBase, "/") + "/api/open-apis/sophcode-cli/auth/device/token"
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "设备授权轮询失败"}
	}
	defer resp.Body.Close()
	var top map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&top); err != nil {
		return nil, err
	}
	// 直接返回 token 字段形态或 {status:0,result:{...}} 封装。
	if r, ok := top["result"].(map[string]any); ok {
		top = r
	}
	lr := loginEnvelope(top)
	if lr.Token == "" {
		return nil, &BusinessError{Code: 0, Message: "授权未完成或已过期"}
	}
	return lr, nil
}

// isSudoRequired 判断响应是否是「需要二次验证」（SUDO_REQUIRED）：
// 实测该场景是 HTTP 403 + body {status:46001, error:{code:"SUDO_REQUIRED"}}。
func isSudoRequired(status int, raw []byte) bool {
	s := string(raw)
	return strings.Contains(s, "SUDO_REQUIRED") || strings.Contains(s, `"status":46001`) || strings.Contains(s, `"status": 46001`)
}

// --- 二次验证（re-auth，SUDO_REQUIRED 时用）---

// ReAuthOptions 查询二次验证可用方式（GET /api/sys/re-auth/options?scope=API_KEY）。
func (c *Client) ReAuthOptions(token, scope string) (map[string]any, error) {
	if scope == "" {
		scope = "API_KEY"
	}
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/sys/re-auth/options?scope="+url.QueryEscape(scope), nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "查询二次验证方式失败"}
	}
	return obj, nil
}

// ReAuthVerify 提交二次验证（POST /api/sys/re-auth/verify）。
// 支持 method=OTP（channel+code）或 method=PASSWORD（password）。
func (c *Client) ReAuthVerify(token, scope, method, channel, code, password string) error {
	if scope == "" {
		scope = "API_KEY"
	}
	m := map[string]any{"scope": scope, "method": method}
	if method == "PASSWORD" {
		m["password"] = password
	} else {
		m["channel"] = channel
		m["code"] = code
	}
	body, _ := json.Marshal(m)
	_, status, raw, err := c.accountJSON(http.MethodPost, "/api/sys/re-auth/verify", body, token)
	if err != nil {
		return err
	}
	if status >= 400 {
		return &Error{Kind: Classify(status, string(raw)), Status: status, Msg: errorText(raw)}
	}
	return nil
}

// DashBoard 是账户侧 /api/orgs/{orgId}/billing_board 的关键数据看板（实测可用）。
type DashBoard struct {
	CurMonthTokens   int64   `json:"curMonthTokens"`
	LastMonthTokens  int64   `json:"lastMonthTokens"`
	CurMonthFee      float64 `json:"curMonthFee"`
	LastMonthFee     float64 `json:"lastMonthFee"`
	TodayFee         float64 `json:"todayFee"`
	YesterdayFee     float64 `json:"yesterdayFee"`
	EstimateMonthFee float64 `json:"estimateMonthFee"`
	LiveAPIKeys      int     `json:"liveApiKeys"`
}

// DashBoardOf 查询组织数据看板（GET /api/orgs/{orgId}/billing_board，会话 token）。
func (c *Client) DashBoardOf(token, orgID string) (*DashBoard, error) {
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/"+url.PathEscape(orgID)+"/billing_board", nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取看板失败"}
	}
	return &DashBoard{
		CurMonthTokens:   int64(ftext(obj, "curMonthTokens")),
		LastMonthTokens:  int64(ftext(obj, "lastMonthTokens")),
		CurMonthFee:      ftext(obj, "curMonthFee"),
		LastMonthFee:     ftext(obj, "lastMonthFee"),
		TodayFee:         ftext(obj, "todayFee"),
		YesterdayFee:     ftext(obj, "yesterdayFee"),
		EstimateMonthFee: ftext(obj, "estimateMonthFee"),
		LiveAPIKeys:      int(ftext(obj, "liveApiKeys")),
	}, nil
}

// BalanceThresholdSet 设置余额提醒阈值（POST /api/orgs/{orgId}/balance/threshold）。
func (c *Client) BalanceThresholdSet(token, orgID string, threshold float64) error {
	body, _ := json.Marshal(map[string]any{"balanceThreshold": threshold})
	_, status, raw, err := c.accountJSON(http.MethodPost, "/api/orgs/"+url.PathEscape(orgID)+"/balance/threshold", body, token)
	if err != nil {
		return err
	}
	if status >= 400 {
		return &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "设置阈值失败"}
	}
	return nil
}

// DeactivateAccount 注销账号（POST /api/account/deactivate，会话 token）。
// 实测：30 天内重登可恢复；需要 confirm=true 才会执行（防误触）。
func (c *Client) DeactivateAccount(token string) error {
	if token == "" {
		return &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少会话 token"}
	}
	body, _ := json.Marshal(map[string]any{})
	_, status, raw, err := c.accountJSON(http.MethodPost, "/api/account/deactivate", body, token)
	if err != nil {
		return err
	}
	if status >= 400 {
		return &Error{Kind: Classify(status, string(raw)), Status: status, Msg: errorText(raw)}
	}
	return nil
}

// RestoreAccount 恢复已注销账号（POST /api/account/restore）。
func (c *Client) RestoreAccount(token string) error {
	if token == "" {
		return &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少会话 token"}
	}
	body, _ := json.Marshal(map[string]any{})
	_, status, raw, err := c.accountJSON(http.MethodPost, "/api/account/restore", body, token)
	if err != nil {
		return err
	}
	if status >= 400 {
		return &Error{Kind: Classify(status, string(raw)), Status: status, Msg: errorText(raw)}
	}
	return nil
}

// TestAPIKey 用 API Key 调推理域的 /v1/models 测连通性（200 = 有效）。
func (c *Client) TestAPIKey(apiKey string) (int, string) {
	if apiKey == "" {
		return 401, "缺少 API Key"
	}
	base := strings.TrimRight(c.llmBase, "/")
	u := base + "/v1/models"
	if strings.HasSuffix(base, "/v1") {
		u = base + "/models"
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return 500, err.Error()
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return 502, "无法连接 SophNet 推理域"
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return resp.StatusCode, truncate(errorText(body), 200)
	}
	return resp.StatusCode, ""
}

// AccountModels 用账号 API Key 拉该账号在推理域可见的模型 id 列表（GET {llm}/v1/models）。
// 这是按账号授权不同的"可调用模型清单"（实测 86~92 个，含 -highspeed/-global 等变体）；
// 与价格目录 /v1/models/pricing 不同——后者可能滞后，不含刚上线的新模型。
func (c *Client) AccountModels(apiKey string) ([]string, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少 API Key"}
	}
	base := strings.TrimRight(c.llmBase, "/")
	u := base + "/v1/models"
	if strings.HasSuffix(base, "/v1") {
		u = base + "/models"
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造请求失败"}
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.currentUA())
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "无法连接 SophNet 推理域"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		return nil, &Error{Kind: Classify(resp.StatusCode, string(raw)), Status: resp.StatusCode, Msg: errorText(raw)}
	}
	var env struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(env.Data))
	for _, m := range env.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}

// Billing 是账户侧 /api/orgs/{org}/billing?beginTime=&endTime= 的月度账单响应（实测）。
type Billing struct {
	Locale                any                  `json:"locale"`
	CurrentMonthFee       float64              `json:"currentMonthFee"`
	CurrentMonthDaysRange string               `json:"currentMonthDaysRange"`
	EstimateMonthFee      float64              `json:"estimateMonthFee"`
	Projects              []map[string]any     `json:"projects"`
	Dates                 []string             `json:"dates"`
	ProjectCostLists      map[string][]float64 `json:"projectCostLists"`
	ProjectTokenLists     map[string][]int64   `json:"projectTokenLists"`
	TotalCost             []float64            `json:"totalCost"`
	TotalToken            []int64              `json:"totalToken"`
}

// BillingOf 拉账户侧月度账单（GET /api/orgs/{org}/billing?beginTime=&endTime=，yyyy-MM-dd）。
// 必须带 beginTime/endTime，否则接口回「服务器繁忙」。
func (c *Client) BillingOf(token, orgID, beginTime, endTime string) (*Billing, error) {
	if token == "" || orgID == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少参数"}
	}
	if beginTime == "" || endTime == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少 beginTime/endTime"}
	}
	q := url.Values{}
	q.Set("beginTime", beginTime)
	q.Set("endTime", endTime)
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/"+url.PathEscape(orgID)+"/billing?"+q.Encode(), nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取账单失败"}
	}
	raw2, _ := json.Marshal(obj)
	var b Billing
	if err := json.Unmarshal(raw2, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// UserMe 是 /api/sys/user/me 的 result（用户中心资料：绑定、认证、创建时间）。
type UserMe struct {
	Name              string `json:"name"`
	Email             string `json:"email"`
	PhoneNumber       string `json:"phoneNumber"`
	HasPassword       bool   `json:"hasPassword"`
	WechatBindFlag    string `json:"wechatBindFlag"`
	WechatNickname    string `json:"wechatNickname"`
	AlipayBindFlag    string `json:"alipayBindFlag"`
	AlipayNickname    string `json:"alipayNickname"`
	CertificationUUID string `json:"certificationUuid"`
	DualPassword      bool   `json:"dualPasswordEnabled"`
	CreatedAt         string `json:"createdAt"`
}

// UserMeOf 查用户中心资料（GET /api/sys/user/me，会话 token）。
func (c *Client) UserMeOf(token string) (*UserMe, error) {
	if token == "" {
		return nil, &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少会话 token"}
	}
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/sys/user/me", nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取用户资料失败"}
	}
	return &UserMe{
		Name:              text(obj, "name"),
		Email:             text(obj, "email"),
		PhoneNumber:       text(obj, "phoneNumber"),
		HasPassword:       boolVal(obj["hasPassword"]),
		WechatBindFlag:    text(obj, "wechatBindFlag"),
		WechatNickname:    text(obj, "wechatNickname"),
		AlipayBindFlag:    text(obj, "alipayBindFlag"),
		AlipayNickname:    text(obj, "alipayNickname"),
		CertificationUUID: text(obj, "certificationUuid"),
		DualPassword:      boolVal(obj["dualPasswordEnabled"]),
		CreatedAt:         text(obj, "createdAt"),
	}, nil
}

// ChangePassword 修改/首次设置登录密码（POST /api/sys/user/me/password，会话 token）。
// oldPassword 为空 = 首次设置密码（账号尚未设置过密码时用）；newPassword 需 8-20 位且含字母+数字。
// 上游业务码：10012/10026/10027/10208 = 旧密码错误（10208=未设置密码），10028 = 新密码格式不对，
// 10025 = 未登录/会话失效。
func (c *Client) ChangePassword(token, oldPassword, newPassword string) error {
	if token == "" {
		return &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少会话 token"}
	}
	m := map[string]any{"newPassword": newPassword}
	if oldPassword != "" {
		m["oldPassword"] = oldPassword
	}
	body, _ := json.Marshal(m)
	_, status, raw, err := c.accountJSON(http.MethodPost, "/api/sys/user/me/password", body, token)
	if err != nil {
		return err
	}
	if status >= 400 {
		return &BusinessError{Code: intOfOrZero(raw), Message: errorText(raw)}
	}
	return nil
}

// ResetPassword 忘记密码用短信验证码重置（POST /api/sys/change-password，无需 token）。
// body: {phoneNumber, code, newPassword}。
func (c *Client) ResetPassword(phone, code, newPassword string) error {
	body, _ := json.Marshal(map[string]any{"phoneNumber": phone, "code": code, "newPassword": newPassword})
	_, status, raw, err := c.accountJSON(http.MethodPost, "/api/sys/change-password", body, "")
	if err != nil {
		return err
	}
	if status >= 400 {
		return &BusinessError{Code: intOfOrZero(raw), Message: errorText(raw)}
	}
	return nil
}

// intOfOrZero 从 {"status":10012,...} 取业务码，取不到返回 0。
func intOfOrZero(raw []byte) int {
	var top map[string]any
	if json.Unmarshal(raw, &top) != nil {
		return 0
	}
	if n, ok := top["status"]; ok {
		switch v := n.(type) {
		case float64:
			return int(v)
		case string:
			i, _ := strconv.Atoi(v)
			return i
		}
	}
	return 0
}

// BalanceChange 是余额流水一行（/api/orgs/{org}/balance/details）。
// changeType: user-recharge / deduction / system-gift / system-adjust / prepaid-card-recharge 等。
type BalanceChange struct {
	TransNo        string  `json:"transNo"`
	ChangeType     string  `json:"changeType"`
	ChangeAmount   float64 `json:"changeAmount"`
	CurrentBalance float64 `json:"currentBalance"`
	CurrentWithout float64 `json:"currentBalanceWithoutGift"`
	PaymentMethod  string  `json:"paymentMethod,omitempty"`
	Des            string  `json:"des,omitempty"`
	CreatedAt      string  `json:"createdAt,omitempty"`
	// SophteamOnlyBalance 该笔流水后的 SophTeam 专用余额（上游 2026-12-29 新增，重分类等行才有值）。
	SophteamOnlyBalance float64 `json:"sophteamOnlyBalance,omitempty"`
}

// BalanceDetailsPage 余额流水分页结果。
type BalanceDetailsPage struct {
	Total int             `json:"total"`
	Pages int             `json:"pages"`
	Page  int             `json:"page"`
	Size  int             `json:"size"`
	List  []BalanceChange `json:"list"`
}

// BalanceDetailsOf 查组织余额流水（GET /api/orgs/{org}/balance/details?pageNum&pageSize）。
func (c *Client) BalanceDetailsOf(token, orgID string, pageNum, pageSize int) (*BalanceDetailsPage, error) {
	if token == "" || orgID == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少参数"}
	}
	if pageNum <= 0 {
		pageNum = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := url.Values{}
	q.Set("pageNum", strconv.Itoa(pageNum))
	q.Set("pageSize", strconv.Itoa(pageSize))
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/"+url.PathEscape(orgID)+"/balance/details?"+q.Encode(), nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取余额流水失败"}
	}
	out := &BalanceDetailsPage{
		Total: int(ftext(obj, "total")),
		Pages: int(ftext(obj, "pages")),
		Page:  int(ftext(obj, "pageNum")),
		Size:  int(ftext(obj, "pageSize")),
	}
	for _, m := range listOf(obj) {
		out.List = append(out.List, BalanceChange{
			TransNo:             text(m, "transNo"),
			ChangeType:          text(m, "changeType"),
			ChangeAmount:        ftext(m, "changeAmount"),
			CurrentBalance:      ftext(m, "currentBalance"),
			CurrentWithout:      ftext(m, "currentBalanceWithoutGift"),
			PaymentMethod:       text(m, "paymentMethod"),
			Des:                 text(m, "des"),
			CreatedAt:           text(m, "createdAt"),
			SophteamOnlyBalance: ftext(m, "sophteamOnlyBalance"),
		})
	}
	if out.List == nil {
		out.List = []BalanceChange{}
	}
	return out, nil
}

// BillingMonth 是 /api/orgs/{org}/billing_month 的月度费用趋势（近 N 个月）。
type BillingMonth struct {
	Months    []string  `json:"months"`
	TotalCost []float64 `json:"totalCost"`
}

// BillingMonthOf 查月度费用趋势（GET /api/orgs/{org}/billing_month?beginTime&endTime，月初日期）。
func (c *Client) BillingMonthOf(token, orgID, beginTime, endTime string) (*BillingMonth, error) {
	if token == "" || orgID == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少参数"}
	}
	q := url.Values{}
	if beginTime != "" {
		q.Set("beginTime", beginTime)
	}
	if endTime != "" {
		q.Set("endTime", endTime)
	}
	obj, status, raw, err := c.accountJSON(http.MethodGet, "/api/orgs/"+url.PathEscape(orgID)+"/billing_month?"+q.Encode(), nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 || obj == nil {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取月度趋势失败"}
	}
	raw2, _ := json.Marshal(obj)
	var bm BillingMonth
	if err := json.Unmarshal(raw2, &bm); err != nil {
		return nil, err
	}
	return &bm, nil
}
