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
	ID               string  `json:"id"`
	UUID             string  `json:"uuid"`
	Name             string  `json:"name"`
	CurrentBalance   float64 `json:"currentBalance,omitempty"`
	CreditLimit      float64 `json:"creditLimit,omitempty"`
	BalanceThreshold float64 `json:"balanceThreshold,omitempty"`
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
	CreditLimitScope          string  `json:"creditLimitScope"`
	CurrentDebt               float64 `json:"currentDebt"`
	SecurityDeposit           float64 `json:"securityDeposit"`
}

// Service 服务条目（/api/... 服务列表，chat_*/aigc_*）。
type Service struct {
	ID         string `json:"id"`
	Model      string `json:"model"`
	RPM        string `json:"rpm"`
	TPM        string `json:"tpm"`
	PriceInput string `json:"price_input"`
	PriceOut   string `json:"price_output"`
	Type       string `json:"type"`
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
			ID:               text(m, "id", "orgId"),
			UUID:             text(m, "uuid", "orgUuid"),
			Name:             text(m, "name"),
			CurrentBalance:   ftext(m, "currentBalance"),
			CreditLimit:      ftext(m, "creditLimit"),
			BalanceThreshold: ftext(m, "balanceThreshold"),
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
		CurrentDebt:               ftext(obj, "currentDebt"),
		SecurityDeposit:           ftext(obj, "securityDeposit"),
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
			ID:         text(m, "id"),
			Name:       text(m, "name"),
			Key:        text(m, "apikey", "apiKey"),
			Status:     text(m, "status"),
			Creator:    text(m, "creator", "creatorName", "createUser", "createBy"),
			CreatedAt:  text(m, "createdAt", "createTime"),
			LastUsedAt: text(m, "lastUsedTime", "lastUsedAt"),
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

// --- 登录 / 短信 / 密码 ---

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

// LoginWithCode 短信验证码登录（POST /api/sys/login/code）。
// body: {phoneNumber, code, business:"0", client:"1"}（实测：无需图形验证码）。
func (c *Client) LoginWithCode(phoneNumber, code, business, clientID string) (*LoginResult, error) {
	if business == "" {
		business = "0"
	}
	if clientID == "" {
		clientID = "1"
	}
	body, _ := json.Marshal(map[string]any{
		"phoneNumber": phoneNumber, "code": code, "business": business, "client": clientID,
	})
	obj, status, raw, err := c.accountJSON(http.MethodPost, "/api/sys/login/code", body, "")
	return handleLoginResp(obj, status, raw, err, "/api/sys/login/code")
}

// LoginWithPassword 密码登录（POST /api/sys/login/password）。
func (c *Client) LoginWithPassword(account, password, business, clientID string) (*LoginResult, error) {
	if clientID == "" {
		clientID = "1"
	}
	m := map[string]any{"password": password, "client": clientID}
	if strings.Contains(account, "@") {
		m["email"] = account
		if business == "" {
			business = "2"
		}
		m["business"] = business
	} else {
		m["phoneNumber"] = account
		if business == "" {
			business = "0"
		}
		m["business"] = business
	}
	body, _ := json.Marshal(m)
	obj, status, raw, err := c.accountJSON(http.MethodPost, "/api/sys/login/password", body, "")
	return handleLoginResp(obj, status, raw, err, "/api/sys/login/password")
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

// handleLoginResp 把 accountJSON 的结果转成 LoginResult 或错误。
func handleLoginResp(obj map[string]any, status int, raw []byte, err error, path string) (*LoginResult, error) {
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		kind := Classify(status, string(raw))
		msg := errorText(raw)
		if msg == "" {
			msg = "登录失败"
		}
		return nil, &Error{Kind: kind, Status: status, Msg: msg}
	}
	if obj == nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "登录响应为空"}
	}
	lr := loginEnvelope(obj)
	if lr == nil || lr.Token == "" {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "登录响应缺少 token"}
	}
	return lr, nil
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

// BillingRow 是 open-apis /usages/billing 的聚合行（period=hour/day/month）。
type BillingRow struct {
	ProjectID         *string `json:"projectId"`
	ResourceUUID      *string `json:"resourceUuid"`
	PeriodStartTime   string  `json:"periodStartTime"`
	RequestCount      int64   `json:"requestCount"`
	TokenTotal        int64   `json:"tokenTotal"`
	InputTokens       int64   `json:"inputTokens"`
	OutputTokens      int64   `json:"outputTokens"`
	InputCachedTokens int64   `json:"inputCachedTokens"`
	Cost              float64 `json:"cost"`
	EstimateCost      float64 `json:"estimateCost"`
}

// OpenAPIBilling 用 API Key 调 open-apis /usages/billing（聚合账单，period 缺省 day）。
// 需要组织管理员 API Key；失败返回错误（无 Key 或非管理员）。
func (c *Client) OpenAPIBilling(apiKey, period, beginTime, endTime string, page, size int) ([]BillingRow, int, error) {
	if apiKey == "" {
		return nil, 0, &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少 API Key"}
	}
	if period == "" {
		period = "day"
	}
	if page < 0 {
		page = 0
	}
	if size <= 0 || size > 100 {
		size = 100
	}
	q := url.Values{}
	q.Set("period", period)
	if beginTime != "" {
		q.Set("beginTime", beginTime)
	}
	if endTime != "" {
		q.Set("endTime", endTime)
	}
	q.Set("page", strconv.Itoa(page))
	q.Set("size", strconv.Itoa(size))
	u := strings.TrimRight(c.manageBase, "/") + "/usages/billing?" + q.Encode()
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, 0, &Error{Kind: ErrServer, Status: 502, Msg: "连接管理面失败"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return nil, 0, &Error{Kind: Classify(resp.StatusCode, string(raw)), Status: resp.StatusCode, Msg: "拉取账单失败"}
	}
	var top struct {
		Status int `json:"status"`
		Result struct {
			Content       []BillingRow `json:"content"`
			TotalElements int          `json:"totalElements"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, 0, err
	}
	if top.Status != 0 && top.Status != 200 {
		return nil, 0, &BusinessError{Code: top.Status, Message: "拉取账单失败"}
	}
	return top.Result.Content, top.Result.TotalElements, nil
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

// ProjectsServices 拉项目下已启用的服务（GET /api/orgs/{org}/projects/{pid}/services）。
// 响应是 [{logicResourceUUID, ...}] 列表（实测 71 条）。
func (c *Client) ProjectsServices(token, orgID, projectID string) ([]map[string]any, error) {
	if token == "" || orgID == "" || projectID == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少参数"}
	}
	u := "/api/orgs/" + url.PathEscape(orgID) + "/projects/" + url.PathEscape(projectID) + "/services"
	obj, status, raw, err := c.accountJSON(http.MethodGet, u, nil, token)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, &Error{Kind: Classify(status, string(raw)), Status: status, Msg: "拉取服务列表失败"}
	}
	// result 是数组（未包装成 map）：accountJSON 此时返回的是整个信封。
	if res, ok := obj["result"].([]any); ok {
		out := make([]map[string]any, 0, len(res))
		for _, v := range res {
			if m, ok := v.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out, nil
	}
	// 兼容 result 已被解成 map 的情况（如 {list:[...]}）。
	if list := listOf(obj); len(list) > 0 {
		return list, nil
	}
	if res, ok := obj["result"].(map[string]any); ok {
		if list := listOf(res); len(list) > 0 {
			return list, nil
		}
	}
	return nil, nil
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
			TransNo:        text(m, "transNo"),
			ChangeType:     text(m, "changeType"),
			ChangeAmount:   ftext(m, "changeAmount"),
			CurrentBalance: ftext(m, "currentBalance"),
			CurrentWithout: ftext(m, "currentBalanceWithoutGift"),
			PaymentMethod:  text(m, "paymentMethod"),
			Des:            text(m, "des"),
			CreatedAt:      text(m, "createdAt"),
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
