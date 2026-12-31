// Package sophteam 封装 Sophteam 的 digital-employee（Team Agent）内部接口。
//
// 仅用于「Sophteam Team 桥」：把仅 SophTeam 可用额度（SOPHTEAM/SOPHTEAM_CODE 信控 +
// sophteamOnlyBalance）通过官方客户端的 Agent 接口包装成标准 API。
// 接口形态来自 Sophteam 客户端 1.1.12 的 team-module（已实测）：
//
//	GET    /api/digital-employee/servers/{org}/agents                  Agent 列表
//	POST   /api/digital-employee/servers/{org}/agents                  创建桥专用 Agent
//	GET    /api/digital-employee/agents/{id}                           Agent 详情（模型/版本/状态）
//	PATCH  /api/digital-employee/servers/{org}/agents/{id}/profile     切换模型（带 version）
//	GET    /api/digital-employee/agents/{id}/dm-reasoning              读思考强度
//	PATCH  /api/digital-employee/agents/{id}/dm-reasoning              设思考强度（带 version）
//	DELETE /api/sophteam/v1/agents/{id}                                删除 Agent（需 confirm_name）
//	POST   /api/digital-employee/servers/{org}/channels               建临时群聊（隔离上下文）
//	POST   /api/digital-employee/messages/send                        发消息（顶层 mentions 触发 Agent；单条 ≤8000 字符）
//	GET    /api/sophteam/v1/runs/{run_id}                             轮询运行状态（终态 + output.message_id）
//	POST   /api/digital-employee/agents/{id}/stop                     停止卡在 waiting_user 的 run
//	GET    /api/digital-employee/channels/{ch_id}/messages            取回复消息
//	DELETE /api/sophteam/v1/channels/{ch_id}                          删临时群聊
//
// 鉴权用 SophNet 账号会话 JWT（与面板 accounts/<uid>.json 的 token 相同）。
package sophteam

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL / DefaultOrgID 是 Sophteam 生产环境的默认值（实测）。
const (
	DefaultBaseURL = "https://sophteam.sophnet.com"
	DefaultOrgID   = "srv_sophteam"
)

// APIError 是 Sophteam 接口返回的错误（含 HTTP 状态码与业务码）。
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	msg := e.Message
	if msg == "" {
		msg = e.Code
	}
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	return fmt.Sprintf("sophteam http %d: %s", e.Status, msg)
}

// IsUnauthorized 判断是否鉴权失效（401 / unauthenticated）。
func IsUnauthorized(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Status == http.StatusUnauthorized || strings.EqualFold(ae.Code, "unauthenticated"))
}

// Client Sophteam digital-employee 客户端（无状态，可并发复用）。
type Client struct {
	base string
	ua   string
	http *http.Client
}

// New 创建客户端；baseURL 为空时用 DefaultBaseURL。
func New(baseURL string) *Client {
	base := strings.TrimSpace(baseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{
		base: strings.TrimRight(base, "/"),
		ua:   "sophnet2api-panel",
		http: &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		}},
	}
}

// SetIdentity 设置出站 User-Agent。
func (c *Client) SetIdentity(ua string) {
	if ua = strings.TrimSpace(ua); ua != "" {
		c.ua = ua
	}
}

// SetHTTP 替换底层 http.Client（测试用）。
func (c *Client) SetHTTP(hc *http.Client) {
	if hc != nil {
		c.http = hc
	}
}

// Agent 是 Sophteam 账号下的一个云 Agent（每个账号默认 5 个：DeepSeek/Qwen/GLM/Kimi/指挥官）。
type Agent struct {
	AgentID string `json:"agent_id"`
	Name    string `json:"name"`
	Model   string `json:"model"`
	Status  string `json:"status"`
}

// Agents 列账号在 Sophteam 的 Agent（GET /api/digital-employee/servers/{org}/agents）。
func (c *Client) Agents(ctx context.Context, token, orgID string) ([]Agent, error) {
	if orgID == "" {
		orgID = DefaultOrgID
	}
	var out struct {
		Items []Agent `json:"items"`
	}
	path := "/api/digital-employee/servers/" + url.PathEscape(orgID) + "/agents"
	if err := c.doJSON(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// CreateChannel 建一个临时群聊并只拉目标 Agent（隔离上下文，不污染账号的 Agent 私聊）。
// 返回 ch_id。
func (c *Client) CreateChannel(ctx context.Context, token, orgID, name, agentID string) (string, error) {
	if orgID == "" {
		orgID = DefaultOrgID
	}
	body := map[string]any{
		"name":              name,
		"topic":             nil,
		"member_ids":        []string{},
		"agent_ids":         []string{agentID},
		"agent_reply_modes": map[string]string{agentID: "mention_only"},
		"agent_introduce":   map[string]bool{agentID: false},
	}
	var out struct {
		ChID string `json:"ch_id"`
	}
	path := "/api/digital-employee/servers/" + url.PathEscape(orgID) + "/channels"
	if err := c.doJSON(ctx, http.MethodPost, path, token, body, &out); err != nil {
		return "", err
	}
	if out.ChID == "" {
		return "", &APIError{Status: 502, Code: "invalid_response", Message: "创建临时会话响应缺少 ch_id"}
	}
	return out.ChID, nil
}

// DeleteChannel 删除临时群聊（DELETE /api/sophteam/v1/channels/{ch_id}）。
func (c *Client) DeleteChannel(ctx context.Context, token, chID string) error {
	if chID == "" {
		return nil
	}
	return c.doJSON(ctx, http.MethodDelete, "/api/sophteam/v1/channels/"+url.PathEscape(chID), token, nil, nil)
}

// GroupRules 是群规则内容（GET/PUT /api/digital-employee/channels/{ch_id}/rules）。
type GroupRules struct {
	Current       *RuleVersion  `json:"current"`
	CanPublish    bool          `json:"can_publish"`
	History       []RuleVersion `json:"history"`
	Proposals     []any         `json:"proposals"`
	HistoryBefore any           `json:"history_before"`
	PendingCount  int           `json:"pending_count"`
}

// RuleVersion 是群规则的一个版本（version 为发布版本号，首次为 0）。
type RuleVersion struct {
	Version    int    `json:"version"`
	Markdown   string `json:"markdown"`
	AuthorID   string `json:"author_id,omitempty"`
	AuthorName string `json:"author_name,omitempty"`
}

// GetGroupRules 读取群规则（GET /api/digital-employee/channels/{ch_id}/rules）。
func (c *Client) GetGroupRules(ctx context.Context, token, chID string) (*GroupRules, error) {
	var out GroupRules
	path := "/api/digital-employee/channels/" + url.PathEscape(chID) + "/rules"
	if err := c.doJSON(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SetGroupRules 发布群规则（PUT /api/digital-employee/channels/{ch_id}/rules）。
// baseVersion 为当前版本号（首次传 0）。markdown 上限 8KB。
func (c *Client) SetGroupRules(ctx context.Context, token, chID, markdown string, baseVersion int) (int, error) {
	body := map[string]any{"base_version": baseVersion, "markdown": markdown}
	var out struct {
		Version int `json:"version"`
	}
	path := "/api/digital-employee/channels/" + url.PathEscape(chID) + "/rules"
	if err := c.doJSON(ctx, http.MethodPut, path, token, body, &out); err != nil {
		return 0, err
	}
	return out.Version, nil
}

// DeleteChannelMessage 删除单条消息（DELETE /api/sophteam/v1/channels/{ch_id}/messages/{id}）。
// 用于复用群聊时清理上一轮的上下文，避免累积占满可见窗口。
func (c *Client) DeleteChannelMessage(ctx context.Context, token, chID, messageID string) error {
	path := "/api/sophteam/v1/channels/" + url.PathEscape(chID) + "/messages/" + url.PathEscape(messageID)
	return c.doJSON(ctx, http.MethodDelete, path, token, nil, nil)
}

// Mention 是消息里 @ 的成员（Agent 需要顶层 mentions 才会被触发）。
type Mention struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// SendResult 是发消息的结果（turn.id 即 run_id）。
type SendResult struct {
	MessageID  string
	Seq        int64
	RunID      string
	TurnStatus string
	TurnReason string
}

// MaxMessageChars 是 Sophteam messages/send 单条消息的字符上限（实测 422
// "Messages are limited to 8000 characters"）。长 prompt 由 SendChunkedMessages 分片发送。
const MaxMessageChars = 8000

// SendMessage 发一条消息并 @ 指定 Agent（POST /api/digital-employee/messages/send）。
// mention.Kind 为空时不带 mentions（仅正文分片前置消息用）。
func (c *Client) SendMessage(ctx context.Context, token, orgID, chID, text string, mention Mention) (*SendResult, error) {
	if orgID == "" {
		orgID = DefaultOrgID
	}
	if mention.Kind == "" {
		mention.Kind = "agent"
	}
	body := map[string]any{
		"ch_id":     chID,
		"server_id": orgID,
		"text":      text,
		"muid":      newUUID(),
		"kind":      "text",
	}
	if mention.UID != "" || mention.Name != "" {
		body["mentions"] = []Mention{mention}
	}
	var out struct {
		MessageID string `json:"message_id"`
		Seq       int64  `json:"seq"`
		Turn      struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Reason string `json:"reason"`
		} `json:"turn"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/digital-employee/messages/send", token, body, &out); err != nil {
		return nil, err
	}
	if out.MessageID == "" {
		return nil, &APIError{Status: 502, Code: "invalid_response", Message: "发送消息响应缺少 message_id"}
	}
	return &SendResult{
		MessageID:  out.MessageID,
		Seq:        out.Seq,
		RunID:      out.Turn.ID,
		TurnStatus: out.Turn.Status,
		TurnReason: out.Turn.Reason,
	}, nil
}

// SplitMessage 把长文本按 rune 切成不超过 MaxMessageChars 的片（尽量在换行/空格处断开，
// 避免把 UTF-8 字符切开或把单词拆散）。每片非空。
func SplitMessage(text string, maxChars int) []string {
	if maxChars <= 0 {
		maxChars = MaxMessageChars
	}
	if text == "" {
		return nil
	}
	rs := []rune(text)
	if len(rs) <= maxChars {
		return []string{text}
	}
	var out []string
	for len(rs) > 0 {
		if len(rs) <= maxChars {
			out = append(out, string(rs))
			break
		}
		cut := maxChars
		// 在最后 1/4 窗口内找换行（优先）或空格
		lo := maxChars * 3 / 4
		for i := maxChars - 1; i >= lo; i-- {
			if rs[i] == '\n' {
				cut = i + 1
				break
			}
		}
		if cut == maxChars && !strings.ContainsRune(string(rs[lo:maxChars]), '\n') {
			for i := maxChars - 1; i >= lo; i-- {
				if rs[i] == ' ' || rs[i] == '\t' {
					cut = i + 1
					break
				}
			}
		}
		out = append(out, string(rs[:cut]))
		rs = rs[cut:]
	}
	return out
}

// SendChunkedMessages 发送可能超过单条上限的 prompt：前面的分片作为普通消息（不 @），
// 最后一片带 mentions 触发 Agent。返回最后一次 SendMessage 的结果（含 run_id）。
// 每片都附带 [1/N] 标记，便于 Agent 按顺序理解这是同一段待处理文本。
func (c *Client) SendChunkedMessages(ctx context.Context, token, orgID, chID, prompt string, mention Mention) (*SendResult, error) {
	chunks := SplitMessage(prompt, MaxMessageChars-32) // 预留 [i/N] 标记空间
	if len(chunks) == 0 {
		return c.SendMessage(ctx, token, orgID, chID, prompt, mention)
	}
	if len(chunks) == 1 {
		return c.SendMessage(ctx, token, orgID, chID, chunks[0], mention)
	}
	for i, ch := range chunks {
		text := fmt.Sprintf("[部分 %d/%d]\n%s", i+1, len(chunks), ch)
		isLast := i == len(chunks)-1
		m := Mention{}
		if isLast {
			m = mention
		}
		res, err := c.SendMessage(ctx, token, orgID, chID, text, m)
		if err != nil {
			return nil, err
		}
		if isLast {
			return res, nil
		}
	}
	return nil, &APIError{Status: 502, Code: "chunk_send_failed", Message: "消息分片发送异常结束"}
}

// RunStep 是 run.steps_detail 里的一步（如 thinking / 工具调用）。
type RunStep struct {
	StepNo int    `json:"step_no"`
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Text   string `json:"text"`
	Status string `json:"status"`
	Tool   any    `json:"tool"`
}

// Run 是一次 Agent 运行的状态（GET /api/sophteam/v1/runs/{run_id}）。
// 注意：该接口顶层 status 是运行状态（queued/running/done/failed/cancelled），不是 ok/error 信封。
type Run struct {
	RunID           string          `json:"run_id"`
	Status          string          `json:"status"`
	DisplayState    string          `json:"display_state"`
	ReasonCode      string          `json:"reason_code"`
	Output          json.RawMessage `json:"output"`
	Error           json.RawMessage `json:"error"`
	Failure         json.RawMessage `json:"failure"`
	ToolCalls       int             `json:"tool_calls"`
	Steps           int             `json:"steps"`
	StepsDetail     []RunStep       `json:"steps_detail"`
	OutputMessageID string          `json:"-"`
}

// Thinking 汇总 run.steps_detail 里的 thinking 文本（作为 reasoning_content 透出）。
func (r *Run) Thinking() string {
	if r == nil {
		return ""
	}
	var parts []string
	for _, s := range r.StepsDetail {
		if strings.EqualFold(s.Kind, "thinking") || strings.EqualFold(s.Title, "thinking") {
			if t := strings.TrimSpace(s.Text); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// Run 查询一次运行状态。
func (c *Client) Run(ctx context.Context, token, runID string) (*Run, error) {
	var out Run
	if err := c.doJSON(ctx, http.MethodGet, "/api/sophteam/v1/runs/"+url.PathEscape(runID), token, nil, &out); err != nil {
		return nil, err
	}
	out.OutputMessageID = extractOutputMessageID(out.Output)
	return &out, nil
}

// StopAgent 停止 Agent 当前进行中的 run（POST /api/digital-employee/agents/{agent_id}/stop）。
// 用于上游把 run 挂到 waiting_user（如 tool_result_unknown）时清理，避免 Agent 长期 running。
func (c *Client) StopAgent(ctx context.Context, token, agentID string) error {
	body := map[string]any{"mode": "graceful", "reason": "sophnet2api bridge: run stuck in waiting_user"}
	return c.doJSON(ctx, http.MethodPost, "/api/digital-employee/agents/"+url.PathEscape(agentID)+"/stop", token, body, nil)
}

// WaitingUser 报告 run 是否卡在「等待用户回复」状态（API 桥无人可回复，永远等不到终态）。
func (r *Run) WaitingUser() bool {
	if r == nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(r.DisplayState), "waiting_user")
}

// Terminal 报告运行是否已到终态（done/failed/cancelled/...）。
func (r *Run) Terminal() bool {
	if r == nil {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(r.Status)) {
	case "", "queued", "running", "pending", "starting":
		return false
	}
	return true
}

// Succeeded 报告运行是否成功完成。
func (r *Run) Succeeded() bool {
	if r == nil {
		return false
	}
	s := strings.ToLower(strings.TrimSpace(r.Status))
	return s == "done" || s == "completed" || s == "succeeded"
}

// ErrMessage 取运行失败原因（error / failure 字段可能是字符串或对象）。
func (r *Run) ErrMessage() string {
	if r == nil {
		return ""
	}
	for _, raw := range []json.RawMessage{r.Error, r.Failure} {
		if msg := rawMessageText(raw); msg != "" {
			return msg
		}
	}
	if r.DisplayState != "" {
		return r.DisplayState
	}
	return r.Status
}

func extractOutputMessageID(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj struct {
		MessageID string `json:"message_id"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.MessageID != "" {
		return obj.MessageID
	}
	// 兼容 output 直接是 message_id 字符串的情况。
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func rawMessageText(raw json.RawMessage) string {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"message", "msg", "reason", "detail", "code", "error"} {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return strings.TrimSpace(string(raw))
}

// Message 是会话里的一条消息（GET /api/digital-employee/channels/{ch_id}/messages）。
type Message struct {
	MessageID string `json:"message_id"`
	Seq       int64  `json:"seq"`
	Sender    struct {
		MemberKind  string `json:"member_kind"`
		MemberID    string `json:"member_id"`
		DisplayName string `json:"display_name"`
	} `json:"sender"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Metadata struct {
		DigitalEmployee struct {
			Run struct {
				RunID            string `json:"run_id"`
				TriggerMessageID string `json:"trigger_message_id"`
			} `json:"run"`
		} `json:"digital_employee"`
	} `json:"metadata"`
}

// Messages 拉会话消息（默认最近 50 条）。
func (c *Client) Messages(ctx context.Context, token, chID string, limit int) ([]Message, error) {
	if limit <= 0 {
		limit = 50
	}
	var out struct {
		Items []Message `json:"items"`
	}
	q := url.Values{}
	q.Set("limit", fmt.Sprintf("%d", limit))
	path := "/api/digital-employee/channels/" + url.PathEscape(chID) + "/messages?" + q.Encode()
	if err := c.doJSON(ctx, http.MethodGet, path, token, nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// CurrentOrg 返回账号在 Sophteam 的当前组织 id（srv_sophteam）。
func (c *Client) CurrentOrg(ctx context.Context, token string) (string, error) {
	var out struct {
		CurrentOrgID string `json:"current_org_id"`
		DefaultOrgID string `json:"default_org_id"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/digital-employee/me/orgs", token, nil, &out); err != nil {
		return "", err
	}
	if out.CurrentOrgID != "" {
		return out.CurrentOrgID, nil
	}
	return out.DefaultOrgID, nil
}

// AgentDetail 是 GET /api/digital-employee/agents/{id} 的关键字段。
type AgentDetail struct {
	AgentID       string `json:"agent_id"`
	Name          string `json:"name"`
	Model         string `json:"model"`
	DefaultModel  string `json:"default_model"`
	ConfigVersion int    `json:"config_version"`
	Status        string `json:"status"`
}

// Agent 查 Agent 详情（含当前模型与 config_version）。
func (c *Client) Agent(ctx context.Context, token, agentID string) (*AgentDetail, error) {
	var out struct {
		Agent AgentDetail `json:"agent"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/api/digital-employee/agents/"+url.PathEscape(agentID), token, nil, &out); err != nil {
		return nil, err
	}
	if out.Agent.Model == "" {
		out.Agent.Model = out.Agent.DefaultModel
	}
	if out.Agent.AgentID == "" {
		out.Agent.AgentID = agentID
	}
	return &out.Agent, nil
}

// CreateAgent 创建一个专用 Agent（Team 桥隔离用；不影响账号的内置 Agent）。
func (c *Client) CreateAgent(ctx context.Context, token, orgID, name, desc, directive, model string) (string, error) {
	if orgID == "" {
		orgID = DefaultOrgID
	}
	if model == "" {
		model = "model-dfmodel"
	}
	body := map[string]any{
		"name":            name,
		"description":     desc,
		"persona":         map[string]any{"directive": directive},
		"model":           model,
		"payer_confirmed": true,
	}
	var out struct {
		AgentID string `json:"agent_id"`
	}
	path := "/api/digital-employee/servers/" + url.PathEscape(orgID) + "/agents"
	if err := c.doJSON(ctx, http.MethodPost, path, token, body, &out); err != nil {
		return "", err
	}
	if out.AgentID == "" {
		return "", &APIError{Status: 502, Code: "invalid_response", Message: "创建 Agent 响应缺少 agent_id"}
	}
	return out.AgentID, nil
}

// UpdateAgentModel 切换 Agent 的模型（PATCH profile；适用于该 Agent 的所有会话）。
// version 传当前 config_version；返回新的版本号（失败时返回 0）。
func (c *Client) UpdateAgentModel(ctx context.Context, token, orgID, agentID, model string, version int) (int, error) {
	if orgID == "" {
		orgID = DefaultOrgID
	}
	body := map[string]any{"model": model}
	if version > 0 {
		body["version"] = version
	}
	var out struct {
		Version int `json:"version"`
	}
	path := "/api/digital-employee/servers/" + url.PathEscape(orgID) + "/agents/" + url.PathEscape(agentID) + "/profile"
	if err := c.doJSON(ctx, http.MethodPatch, path, token, body, &out); err != nil {
		return 0, err
	}
	return out.Version, nil
}

// GetDMReasoning 读 Agent 的思考强度（GET dm-reasoning）：effort + version。
func (c *Client) GetDMReasoning(ctx context.Context, token, agentID string) (effort string, version int, levels []string, err error) {
	var out struct {
		Effort  string   `json:"effort"`
		Version int      `json:"version"`
		Levels  []string `json:"levels"`
	}
	if err = c.doJSON(ctx, http.MethodGet, "/api/digital-employee/agents/"+url.PathEscape(agentID)+"/dm-reasoning", token, nil, &out); err != nil {
		return "", 0, nil, err
	}
	return out.Effort, out.Version, out.Levels, nil
}

// SetDMReasoning 设置 Agent 的思考强度（PATCH dm-reasoning）：effort + version；返回新版本号。
func (c *Client) SetDMReasoning(ctx context.Context, token, agentID, effort string, version int) (int, error) {
	body := map[string]any{"effort": effort}
	if version > 0 {
		body["version"] = version
	}
	var out struct {
		Version int `json:"version"`
	}
	if err := c.doJSON(ctx, http.MethodPatch, "/api/digital-employee/agents/"+url.PathEscape(agentID)+"/dm-reasoning", token, body, &out); err != nil {
		return 0, err
	}
	return out.Version, nil
}

// DeleteAgent 删除 Agent（DELETE /api/sophteam/v1/agents/{agent_id}）。
// 上游要求 JSON body {"confirm":true,"confirm_name":"<Agent 名称>"}，否则 422。
func (c *Client) DeleteAgent(ctx context.Context, token, agentID, confirmName string) error {
	body := map[string]any{"confirm": true, "confirm_name": confirmName}
	return c.doJSON(ctx, http.MethodDelete, "/api/sophteam/v1/agents/"+url.PathEscape(agentID), token, body, nil)
}

// IsConflictVersion 判断是否版本冲突（409 / conflict_version）。
func IsConflictVersion(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Status == http.StatusConflict || strings.EqualFold(ae.Code, "conflict_version"))
}

// doJSON 发起请求并解析 JSON；out 为 nil 时只校验状态码。
func (c *Client) doJSON(ctx context.Context, method, path, token string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.ua)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return &APIError{Status: 0, Code: "network", Message: "无法连接 Sophteam：" + err.Error()}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode == http.StatusNoContent || len(bytes.TrimSpace(raw)) == 0 {
		if resp.StatusCode >= 400 {
			return &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		}
		return nil
	}
	var env map[string]any
	_ = json.Unmarshal(raw, &env)
	if resp.StatusCode >= 400 {
		ae := &APIError{Status: resp.StatusCode}
		if env != nil {
			ae.Code = textOf(env["error"])
			if ae.Code == "" {
				ae.Code = textOf(env["code"])
			}
			ae.Message = textOf(env["message"])
			if ae.Message == "" {
				ae.Message = textOf(env["error_description"])
			}
		}
		if ae.Message == "" {
			ae.Message = strings.TrimSpace(string(raw))
		}
		return ae
	}
	// 业务错误信封（{"status":"error", ...}）。runs 接口的 status 是运行状态，不会等于 "error"。
	if env != nil && strings.EqualFold(textOf(env["status"]), "error") {
		return &APIError{
			Status:  resp.StatusCode,
			Code:    textOf(env["error"]),
			Message: textOf(env["message"]),
		}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &APIError{Status: 502, Code: "invalid_response", Message: "解析 Sophteam 响应失败: " + err.Error()}
	}
	return nil
}

func textOf(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return fmt.Sprintf("%.0f", t)
	default:
		return ""
	}
}

// newUUID 生成 v4 UUID（消息幂等键 muid）。
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		now := time.Now().UnixNano()
		for i := 0; i < 8; i++ {
			b[i] = byte(now >> (8 * i))
			b[i+8] = byte(now >> (8 * i))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
