// sophteam.go Sophteam Team 桥：把「仅 SophTeam 可用」的额度（SOPHTEAM/SOPHTEAM_CODE 信控 +
// sophteamOnlyBalance）通过 Sophteam digital-employee Agent 接口包装成标准 OpenAI / Anthropic API。
//
// 设计文档见 SOPHTEAM-BRIDGE.md。核心约定：
//   - 只影响 model 为 sophteam/* 的请求；普通模型路径完全不变；
//   - 默认关闭（sophteam.enabled=false），面板可热改；only_mode 只跑 Team 桥（隔离测试用）；
//   - 每个请求建一个临时群聊（上下文干净）→ 发消息 @Agent → 轮询 run → 取回复 → 删群聊；
//   - 选号只用有受限额度的账号（普通余额 ≤ 0 优先），保证真正消耗受限额度；
//   - 工具调用用 prompt 协议模拟（要求 Agent 输出标准 tool_calls JSON），解析回 OpenAI 格式。
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/sophteam"
)

// SophteamConfig 是 Team 桥的运行配置（面板可热改）。
type SophteamConfig struct {
	Enabled        bool
	OnlyMode       bool
	BaseURL        string
	OrgID          string
	Timeout        time.Duration
	PollInterval   time.Duration
	MaxConcurrency int
	MaxAttempts    int
	AccountUIDs    []string
	// DedicatedAgent 为每个账号创建一个 Team 桥专用 Agent（与账号内置 Agent 隔离，模型/思考强度
	// 只改这个专用 Agent，不影响用户自己的 Sophteam 对话）；创建失败时回退到内置 Agent。
	DedicatedAgent bool
	// AgentName 专用 Agent 的名称（按名字复用）。
	AgentName string
}

func (c SophteamConfig) normalized() SophteamConfig {
	if strings.TrimSpace(c.BaseURL) == "" {
		c.BaseURL = sophteam.DefaultBaseURL
	}
	if strings.TrimSpace(c.OrgID) == "" {
		c.OrgID = sophteam.DefaultOrgID
	}
	if c.Timeout <= 0 {
		c.Timeout = 120 * time.Second
	}
	if c.PollInterval <= 0 {
		c.PollInterval = time.Second
	}
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = 2
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 3
	}
	if strings.TrimSpace(c.AgentName) == "" {
		c.AgentName = "sophnet2api Bridge"
	}
	return c
}

// effectiveEnabled 报告 Team 桥是否可用：only_mode 隐含启用。
func (c SophteamConfig) effectiveEnabled() bool { return c.Enabled || c.OnlyMode }

// sophteamModelDef 一个对外暴露的 Team 桥模型（对应 Sophteam 的模型，而不再是 Agent）。
type sophteamModelDef struct {
	ID            string   // 对外模型 id：sophteam/<slug>
	Slug          string   // 短名
	ModelID       string   // Sophteam 模型 id（PATCH Agent profile 的 model）
	Display       string   // 显示名（巅峰 / 卓越 / DeepSeek-V4.1-Flash-1017 …）
	PriceFactor   float64  // 价格倍率（Sophteam 控制台显示）
	Efforts       []string // 支持的思考强度（空 = 不支持思考强度）
	Aliases       []string // 额外接受的别名（小写，不含 sophteam 前缀）
	FallbackAgent string   // 专用 Agent 创建失败时退回的内置 Agent 名
}

const (
	sophteamContext   = 1000000 // 底层模型上下文窗口 1M（100 万 token）
	sophteamMaxOutput = 48000
)

// sophteamModelDefs 与 Sophteam 控制台的模型列表对齐（2026-12-30 实测 /api/models_config）。
var sophteamModelDefs = []sophteamModelDef{
	{ID: "sophteam/peak", Slug: "peak", ModelID: "model-cmodel", Display: "巅峰", PriceFactor: 8,
		Efforts: []string{"low", "medium", "high", "max"},
		Aliases: []string{"model-cmodel", "cmodel", "模型-cmodel"}, FallbackAgent: "指挥官"},
	{ID: "sophteam/tier-peak", Slug: "tier-peak", ModelID: "tier-peak", Display: "卓越", PriceFactor: 4,
		Efforts: []string{"low", "medium", "high", "max"}, Aliases: []string{"卓越"}, FallbackAgent: "指挥官"},
	{ID: "sophteam/tier-professional", Slug: "tier-professional", ModelID: "tier-professional", Display: "专业", PriceFactor: 2.2,
		Aliases: []string{"专业"}, FallbackAgent: "指挥官"},
	{ID: "sophteam/tier-efficient", Slug: "tier-efficient", ModelID: "tier-efficient", Display: "高效", PriceFactor: 0.6,
		Efforts: []string{"low", "medium", "high", "max"}, Aliases: []string{"高效"}, FallbackAgent: "指挥官"},
	{ID: "sophteam/glm-5.3", Slug: "glm-5.3", ModelID: "model-glm-5-3", Display: "GLM-5.3", PriceFactor: 1.6,
		Efforts: []string{"low", "high", "max"},
		Aliases: []string{"glm", "glm-5-3", "model-glm-5-3", "glm5.3"}, FallbackAgent: "GLM"},
	{ID: "sophteam/qwen3.8-max", Slug: "qwen3.8-max", ModelID: "model-qwen-3-8-max", Display: "Qwen3.8-Max", PriceFactor: 1,
		Efforts: []string{"low", "medium"},
		Aliases: []string{"qwen3.8-max", "qwen-3-8-max", "model-qwen-3-8-max"}, FallbackAgent: "Qwen"},
	{ID: "sophteam/deepseek-v4-pro", Slug: "deepseek-v4-pro", ModelID: "model-deepseek-v4-pro", Display: "DeepSeek-V4-Pro", PriceFactor: 1,
		Efforts: []string{"high", "max"},
		Aliases: []string{"deepseek-v4-pro", "model-deepseek-v4-pro", "ds-v4-pro"}, FallbackAgent: "DeepSeek"},
	{ID: "sophteam/qwen4-max-preview", Slug: "qwen4-max-preview", ModelID: "model-qmodel-latest-63c08e9a", Display: "Qwen4-Max-Preview", PriceFactor: 1,
		Efforts: []string{"low", "high"},
		Aliases: []string{"qwen", "qwen4-max", "qwen4-max-preview", "model-qmodel-latest-63c08e9a", "model-qmodel-latest"}, FallbackAgent: "Qwen"},
	{ID: "sophteam/qwen3.8-flash", Slug: "qwen3.8-flash", ModelID: "model-qfmodel", Display: "Qwen3.8-Flash", PriceFactor: 0.2,
		Efforts: []string{"low", "medium"},
		Aliases: []string{"qwen3.8-flash", "qwen-3-8-flash", "qfmodel", "model-qfmodel"}, FallbackAgent: "Qwen"},
	{ID: "sophteam/kimi-k3.1-pro", Slug: "kimi-k3.1-pro", ModelID: "model-kmodel-latest-1bf1c1b6", Display: "Kimi-K3.1-Pro", PriceFactor: 2,
		Efforts: []string{"low", "high", "max"},
		Aliases: []string{"kimi", "kimi-k3.1-pro", "model-kmodel-latest-1bf1c1b6", "model-kmodel-latest"}, FallbackAgent: "Kimi"},
	{ID: "sophteam/glm-5.3-flash", Slug: "glm-5.3-flash", ModelID: "model-gfmodel", Display: "GLM-5.3-Flash", PriceFactor: 0.2,
		Efforts: []string{"high", "max"},
		Aliases: []string{"glm-5.3-flash", "gfmodel", "model-gfmodel"}, FallbackAgent: "GLM"},
	{ID: "sophteam/deepseek-v4.1-flash-1017", Slug: "deepseek-v4.1-flash-1017", ModelID: "model-dfmodel", Display: "DeepSeek-V4.1-Flash-1017", PriceFactor: 0.2,
		Efforts: []string{"low", "high", "max"},
		Aliases: []string{"deepseek", "dfmodel", "model-dfmodel"}, FallbackAgent: "DeepSeek"},
	{ID: "sophteam/minimax-m3.1-flash", Slug: "minimax-m3.1-flash", ModelID: "model-mmodel", Display: "MiniMax-M3.1-Flash", PriceFactor: 0.2,
		Efforts: []string{"low", "medium", "high", "max"},
		Aliases: []string{"minimax-m3.1-flash", "mmodel", "model-mmodel", "minimax"}, FallbackAgent: "指挥官"},
}

// defaultSophteamModel 默认模型 = DeepSeek-V4.1-Flash-1017（最便宜 0.2x）。
func defaultSophteamModel() sophteamModelDef {
	for _, d := range sophteamModelDefs {
		if d.ModelID == "model-dfmodel" {
			return d
		}
	}
	return sophteamModelDefs[0]
}

// resolveSophteamModel 解析带 sophteam 前缀的模型名（sophteam/<slug|别名|raw model id|中文名|auto>）。
// 不带前缀的名字一律不认：避免与普通 SophNet 模型名（如 DeepSeek-Flash / qwen3.8-max）冲突。
func resolveSophteamModel(raw string) (sophteamModelDef, bool) {
	orig := strings.ToLower(strings.TrimSpace(raw))
	if orig == "sophteam" {
		return defaultSophteamModel(), true
	}
	s := orig
	hadPrefix := false
	for _, p := range []string{"sophteam/", "sophteam-", "sophteam:"} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimPrefix(s, p)
			hadPrefix = true
			break
		}
	}
	if !hadPrefix {
		return sophteamModelDef{}, false
	}
	if s == "" || s == "auto" {
		return defaultSophteamModel(), true
	}
	s = strings.ReplaceAll(s, "_", "-")
	if s == "commander" || s == "指挥官" || s == "指挥" {
		return defaultSophteamModel(), true
	}
	for _, d := range sophteamModelDefs {
		if s == d.Slug || s == strings.ToLower(d.ModelID) || s == strings.ToLower(d.Display) {
			return d, true
		}
		for _, a := range d.Aliases {
			if s == strings.ToLower(a) {
				return d, true
			}
		}
	}
	return sophteamModelDef{}, false
}

// isSophteamModel 判断请求的 model 是否是 Team 桥模型（不要求 enabled）。
func isSophteamModel(raw string) bool {
	_, ok := resolveSophteamModel(raw)
	return ok
}

func (h *Handler) sophteamCfg() SophteamConfig {
	h.rtMu.RLock()
	defer h.rtMu.RUnlock()
	c := h.cfg.Sophteam
	c.AccountUIDs = append([]string(nil), c.AccountUIDs...)
	return c.normalized()
}

func (h *Handler) sophteamEnabled() bool { return h.sophteamCfg().effectiveEnabled() }

func (h *Handler) sophteamOnlyMode() bool { return h.sophteamCfg().OnlyMode }

// rejectSophteamOnly 在 only_mode 下拒绝非 Team 接口（图片/音频/视频）。
func (h *Handler) rejectSophteamOnly(w http.ResponseWriter) bool {
	if !h.sophteamOnlyMode() {
		return false
	}
	writeOpenAIError(w, http.StatusServiceUnavailable, "sophteam_only_mode",
		"当前为仅 Team 桥模式（sophteam.only_mode=true），该接口已停用；只接受 sophteam/* 模型")
	return true
}

// sophteamModelEntries /v1/models 里的 Team 桥模型条目。
func (h *Handler) sophteamModelEntries() []map[string]any {
	out := make([]map[string]any, 0, len(sophteamModelDefs))
	for _, d := range sophteamModelDefs {
		entry := map[string]any{
			"id":                d.ID,
			"object":            "model",
			"created":           1753600000,
			"owned_by":          "sophteam-agent",
			"context_length":    sophteamContext,
			"max_output_tokens": sophteamMaxOutput,
			"reasoning":         len(d.Efforts) > 0,
			"vision":            false,
			"category":          "sophteam",
			"available":         true,
			"status":            "available",
			"channel":           "sophteam",
			"model_id":          d.ModelID,
			"display_name":      d.Display,
			"price_factor":      d.PriceFactor,
			"description":       "Sophteam · " + d.Display + "（×" + fmt.Sprintf("%g", d.PriceFactor) + "）· 消耗仅 SophTeam 可用额度",
		}
		if len(d.Efforts) > 0 {
			entry["efforts"] = d.Efforts
		}
		out = append(out, entry)
	}
	return out
}

// hasSophteamPrice 模型是否有 ≈ 单价（用于面板 price_known 标记，避免标了已定价却算不出费用）。
func hasSophteamPrice(id string) bool {
	_, ok := sophteam.ModelPriceCNY[id]
	return ok
}

// sophteamPanelModelEntries 面板模型页条目。
func (h *Handler) sophteamPanelModelEntries() []map[string]any {
	out := make([]map[string]any, 0, len(sophteamModelDefs))
	for _, d := range sophteamModelDefs {
		entry := map[string]any{
			"id":                d.ID,
			"name":              "Sophteam · " + d.Display,
			"object":            "model",
			"function":          "sophteam",
			"provider":          "sophteam",
			"category":          "sophteam",
			"channel":           "sophteam",
			"model_id":          d.ModelID,
			"display_name":      d.Display,
			"price_factor":      d.PriceFactor,
			"description":       "Sophteam · " + d.Display + "（×" + fmt.Sprintf("%g", d.PriceFactor) + "）· 消耗仅 SophTeam 可用额度",
			"available":         true,
			"status":            "available",
			"supports_image":    false,
			"credits":           "x" + fmt.Sprintf("%g", d.PriceFactor),
			"price_known":       hasSophteamPrice(d.ID),
			"context_length":    sophteamContext,
			"max_output_tokens": sophteamMaxOutput,
			"reasoning":         len(d.Efforts) > 0,
			"efforts":           d.Efforts,
			"input_modalities":  []string{"text"},
			"output_modalities": []string{"text"},
		}
		out = append(out, entry)
	}
	return out
}

// SophteamStatus 面板「系统设置」顶部状态条用（enabled / 受限账号数 / 受限额度合计 / 模型）。
func (h *Handler) SophteamStatus() map[string]any {
	cfg := h.sophteamCfg()
	allow := make(map[string]bool, len(cfg.AccountUIDs))
	for _, u := range cfg.AccountUIDs {
		if u = strings.TrimSpace(u); u != "" {
			allow[u] = true
		}
	}
	eligible := 0
	var total float64
	low := 0
	for _, st := range h.cfg.Pool.List() {
		if st.Disabled || st.Cooling {
			continue
		}
		if len(allow) > 0 && !allow[st.UID] {
			continue
		}
		q, ok := h.cfg.Pool.SophteamQuota(st.UID)
		if !ok || q <= 0 {
			continue
		}
		eligible++
		total += q
		if u, ok := h.cfg.Pool.BalanceUsable(st.UID); !ok || u <= 0 {
			low++
		}
	}
	ids := make([]string, 0, len(sophteamModelDefs))
	for _, d := range sophteamModelDefs {
		ids = append(ids, d.ID)
	}
	return map[string]any{
		"enabled":              cfg.effectiveEnabled(),
		"only_mode":            cfg.OnlyMode,
		"base_url":             cfg.BaseURL,
		"org_id":               cfg.OrgID,
		"max_concurrency":      cfg.MaxConcurrency,
		"timeout_seconds":      int(cfg.Timeout / time.Second),
		"account_uids":         cfg.AccountUIDs,
		"dedicated_agent":      cfg.DedicatedAgent,
		"agent_name":           cfg.AgentName,
		"eligible_accounts":    eligible,
		"restricted_total":     float64(int64(total*100+0.5)) / 100,
		"low_balance_accounts": low,
		"models":               ids,
	}
}

// ---------------------------------------------------------------------------
// 请求结构 / prompt 构建 / 回复解析

type sophteamChatReq struct {
	Model           string            `json:"model"`
	Stream          bool              `json:"stream"`
	ReasoningEffort string            `json:"reasoning_effort"`
	Messages        []sophteamMessage `json:"messages"`
	Tools           []sophteamTool    `json:"tools"`
	ToolChoice      any               `json:"tool_choice"`
	ParallelTools   *bool             `json:"parallel_tool_calls"`
	ResponseFormat  map[string]any    `json:"response_format"`
	StreamOptions   *struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options"`
}

type sophteamMessage struct {
	Role       string             `json:"role"`
	Content    json.RawMessage    `json:"content"`
	ToolCalls  []sophteamToolCall `json:"tool_calls"`
	ToolCallID string             `json:"tool_call_id"`
	Name       string             `json:"name"`
}

type sophteamToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type sophteamTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []map[string]any
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			switch strings.ToLower(asString(p["type"])) {
			case "text", "input_text", "output_text":
				b.WriteString(asString(p["text"]))
			case "image_url", "image", "input_image":
				b.WriteString("[image omitted]")
			default:
				if t := asString(p["text"]); t != "" {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	}
	return string(raw)
}

func toolChoiceNone(v any) bool {
	if s, ok := v.(string); ok {
		return strings.EqualFold(strings.TrimSpace(s), "none")
	}
	return false
}

func toolChoiceRequired(v any) bool {
	if s, ok := v.(string); ok {
		s = strings.ToLower(strings.TrimSpace(s))
		return s == "required" || s == "any"
	}
	return false
}

func toolChoiceFunction(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	if fn, ok := m["function"].(map[string]any); ok {
		if n := asString(fn["name"]); n != "" {
			return n
		}
	}
	return asString(m["name"])
}

func isJSONResponseFormat(v map[string]any) bool {
	if v == nil {
		return false
	}
	t := strings.ToLower(asString(v["type"]))
	return t == "json_object" || t == "json_schema"
}

// buildSophteamPrompt 把 OpenAI 请求拆成两份：
//   - systemPrompt：系统级约束（角色、SYSTEM 内容、输出格式），写入**群规则**（每轮必然可见，
//     不受消息窗口影响；实测规则能压制 Agent 的内置人设提示，并承载 JSON 输出约束）。
//   - messagePrompt：每轮消息内容（对话 + 工具协议）。工具定义与协议**置于对话之后**，
//     确保落在可见的最近约 8 条消息窗口内（实测工具协议放最后一片可正常触发 tool_calls，
//     放第一片则在超过 8 片时被丢弃）。
func buildSophteamPrompt(req *sophteamChatReq) (systemPrompt, messagePrompt string) {
	// ---- systemPrompt：进入群规则 ----
	var sb strings.Builder
	sb.WriteString("[角色] 你是标准 API 网关背后的纯文本模型。不要使用你自己的任何工具（浏览器、文件、技能、搜索、MCP 等），不要自我介绍，不要提及任何群组或平台设定，只根据对话内容直接作答。\n")
	sb.WriteString("[会话] 本会话每轮只注入最近若干条消息；需要引用更早内容时如实说明不可见，不要编造。\n")

	var systems []string
	for _, m := range req.Messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role == "system" || role == "developer" {
			if t := strings.TrimSpace(contentText(m.Content)); t != "" {
				systems = append(systems, t)
			}
		}
	}
	if len(systems) > 0 {
		sb.WriteString("\n[SYSTEM]\n")
		sb.WriteString(strings.Join(systems, "\n"))
		sb.WriteString("\n")
	}
	if isJSONResponseFormat(req.ResponseFormat) {
		sb.WriteString("\n[OUTPUT FORMAT]\n只输出一个合法的 JSON 对象，不要输出任何其他文字。\n")
		if strings.EqualFold(asString(req.ResponseFormat["type"]), "json_schema") {
			if raw, err := json.Marshal(req.ResponseFormat["json_schema"]); err == nil && len(raw) > 2 {
				sb.WriteString("输出必须符合以下 JSON Schema：\n")
				sb.Write(raw)
				sb.WriteString("\n")
			}
		}
	}
	systemPrompt = strings.TrimSpace(sb.String())

	// ---- messagePrompt：对话 + 工具（工具放末尾）----
	var mb strings.Builder
	var conv []sophteamMessage
	for _, m := range req.Messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role == "system" || role == "developer" {
			continue
		}
		conv = append(conv, m)
	}
	mb.WriteString("[CONVERSATION]\n")
	for _, m := range conv {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		switch role {
		case "assistant":
			text := contentText(m.Content)
			if strings.TrimSpace(text) != "" {
				mb.WriteString("assistant: " + text + "\n")
			}
			for _, tc := range m.ToolCalls {
				id := tc.ID
				if id == "" {
					id = "call"
				}
				mb.WriteString(fmt.Sprintf("assistant tool_call id=%s name=%s arguments=%s\n", id, tc.Function.Name, tc.Function.Arguments))
			}
			if strings.TrimSpace(text) == "" && len(m.ToolCalls) == 0 {
				mb.WriteString("assistant: \n")
			}
		case "tool":
			mb.WriteString("tool")
			if m.ToolCallID != "" {
				mb.WriteString(" tool_call_id=" + m.ToolCallID)
			}
			mb.WriteString(": " + contentText(m.Content) + "\n")
		case "user":
			mb.WriteString("user: " + contentText(m.Content) + "\n")
		default:
			mb.WriteString(role + ": " + contentText(m.Content) + "\n")
		}
	}

	// 工具定义与协议放在对话之后，保证落在最近可见窗口内。
	if len(req.Tools) > 0 && !toolChoiceNone(req.ToolChoice) {
		rawTools, _ := json.Marshal(req.Tools)
		mb.WriteString("\n[TOOLS]\n")
		mb.Write(rawTools)
		mb.WriteString("\n\n[TOOL PROTOCOL]\n")
		mb.WriteString("如果你需要调用上面 TOOLS 里的工具，只输出一个 JSON 对象（不要 markdown 代码块，不要任何解释文字）：\n")
		mb.WriteString("{\"tool_calls\":[{\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"工具名\",\"arguments\":\"参数 JSON 字符串\"}}]}\n")
		mb.WriteString("可以一次返回多个 tool_calls。不需要调用工具时，直接输出最终回答文本。\n")
		mb.WriteString("如果对话里已经有 tool 结果，请基于结果继续作答；只有确实需要时才再次调用工具。\n")
		if name := toolChoiceFunction(req.ToolChoice); name != "" {
			mb.WriteString("本次请求必须调用工具 \"" + name + "\"。\n")
		} else if toolChoiceRequired(req.ToolChoice) {
			mb.WriteString("本次请求必须调用至少一个工具。\n")
		}
		if req.ParallelTools != nil && !*req.ParallelTools {
			mb.WriteString("本次最多只能调用一个工具。\n")
		}
	}
	messagePrompt = strings.TrimSpace(mb.String())
	return
}

// parseSophteamReply 解析 Agent 回复：仅在允许工具时尝试提取 tool_calls JSON。
// stripSophteamArtifacts 去掉 Sophteam 平台注入的 HTML 注释/占位标记
// （实测部分模型会把 `<!-- sophteam-attention: result -->` 之类原样吐进回复）。
func stripSophteamArtifacts(s string) string {
	for {
		i := strings.Index(s, "<!--")
		if i < 0 {
			return s
		}
		j := strings.Index(s[i:], "-->")
		if j < 0 {
			return s
		}
		s = s[:i] + s[i+j+3:]
	}
}

func parseSophteamReply(reply string, allowTools bool) (string, []sophteamToolCall) {
	reply = stripSophteamArtifacts(reply)
	trimmed := strings.TrimSpace(reply)
	if !allowTools || trimmed == "" {
		return trimmed, nil
	}
	if calls, text := extractToolCalls(trimmed); len(calls) > 0 {
		return text, calls
	}
	return trimmed, nil
}

func extractToolCalls(s string) ([]sophteamToolCall, string) {
	var cands []string
	add := func(x string) {
		x = strings.TrimSpace(x)
		if x == "" {
			return
		}
		for _, c := range cands {
			if c == x {
				return
			}
		}
		cands = append(cands, x)
	}
	add(s)
	add(stripCodeFence(s))
	if i := strings.IndexByte(s, '{'); i >= 0 {
		if j := strings.LastIndexByte(s, '}'); j > i {
			add(s[i : j+1])
		}
	}
	if i := strings.IndexByte(s, '['); i >= 0 {
		if j := strings.LastIndexByte(s, ']'); j > i {
			add(s[i : j+1])
		}
	}
	for _, cand := range cands {
		if calls := tryParseToolCalls(cand); len(calls) > 0 {
			return calls, toolCallPrefix(s)
		}
	}
	return nil, ""
}

// toolCallPrefix 取回复里 JSON 之前的前言文本（剥掉 ```json 这类代码块标记）。
func toolCallPrefix(s string) string {
	idx := -1
	for _, ch := range []byte{'{', '['} {
		if i := strings.IndexByte(s, ch); i >= 0 && (idx < 0 || i < idx) {
			idx = i
		}
	}
	if idx <= 0 {
		return ""
	}
	prefix := strings.TrimSpace(s[:idx])
	if strings.HasPrefix(prefix, "```") {
		prefix = strings.TrimSpace(strings.TrimPrefix(prefix, "```"))
		if strings.EqualFold(prefix, "json") {
			prefix = ""
		}
	}
	return strings.TrimSpace(prefix)
}

func stripCodeFence(s string) string {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "```") {
		return s
	}
	// 去掉第一行（``` 或 ```json）与结尾 ```
	if i := strings.IndexByte(t, '\n'); i >= 0 {
		t = t[i+1:]
	} else {
		t = strings.TrimPrefix(t, "```")
	}
	t = strings.TrimSpace(t)
	t = strings.TrimSuffix(t, "```")
	return strings.TrimSpace(t)
}

type rawSophteamToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func tryParseToolCalls(cand string) []sophteamToolCall {
	var wrapper struct {
		ToolCalls []rawSophteamToolCall `json:"tool_calls"`
	}
	var rawCalls []rawSophteamToolCall
	if json.Unmarshal([]byte(cand), &wrapper) == nil && len(wrapper.ToolCalls) > 0 {
		rawCalls = wrapper.ToolCalls
	} else if json.Unmarshal([]byte(cand), &rawCalls) != nil || len(rawCalls) == 0 {
		return nil
	}
	out := make([]sophteamToolCall, 0, len(rawCalls))
	for i, rc := range rawCalls {
		name := strings.TrimSpace(rc.Function.Name)
		args := rc.Function.Arguments
		if name == "" {
			name = strings.TrimSpace(rc.Name)
			args = rc.Arguments
		}
		if name == "" {
			continue
		}
		id := strings.TrimSpace(rc.ID)
		if id == "" {
			id = fmt.Sprintf("call_%d", i+1)
		}
		typ := strings.TrimSpace(rc.Type)
		if typ == "" {
			typ = "function"
		}
		var tc sophteamToolCall
		tc.ID = id
		tc.Type = typ
		tc.Function.Name = name
		tc.Function.Arguments = argumentsString(args)
		out = append(out, tc)
	}
	return out
}

func argumentsString(raw json.RawMessage) string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || string(t) == "null" {
		return "{}"
	}
	var s string
	if json.Unmarshal(t, &s) == nil {
		if strings.TrimSpace(s) == "" {
			return "{}"
		}
		return s
	}
	return string(t)
}

// ---------------------------------------------------------------------------
// 选号 / 并发 / Agent 调用

var errNoSophteamAccount = errors.New("没有可用的受限额度账号")
var errSophteamAccountBusy = errors.New("受限额度账号都在忙")

func (h *Handler) sophClaim(uid string) bool {
	h.sophMu.Lock()
	defer h.sophMu.Unlock()
	if h.sophBusy == nil {
		h.sophBusy = map[string]bool{}
	}
	if h.sophBusy[uid] {
		return false
	}
	h.sophBusy[uid] = true
	if h.sophLastUsed == nil {
		h.sophLastUsed = map[string]time.Time{}
	}
	h.sophLastUsed[uid] = time.Now()
	return true
}

func (h *Handler) sophUnclaim(uid string) {
	h.sophMu.Lock()
	if h.sophBusy != nil {
		delete(h.sophBusy, uid)
	}
	h.sophMu.Unlock()
}

func (h *Handler) sophIsBusy(uid string) bool {
	h.sophMu.Lock()
	defer h.sophMu.Unlock()
	return h.sophBusy[uid]
}

func (h *Handler) sophLastUsedOf(uid string) time.Time {
	h.sophMu.Lock()
	defer h.sophMu.Unlock()
	if h.sophLastUsed == nil {
		return time.Time{}
	}
	return h.sophLastUsed[uid]
}

// pickSophteamAccount 从池里选一个「有受限额度」的账号并占位（池在途 + 桥级每号互斥）。
// 排序：普通 API 可用余额 ≤ 0 的优先（确保扣的是受限额度）→ 受限额度高 → 最久未使用。
func (h *Handler) pickSophteamAccount(tried map[string]bool, cfg SophteamConfig) (*auth.Auth, func(), error) {
	allow := make(map[string]bool, len(cfg.AccountUIDs))
	for _, u := range cfg.AccountUIDs {
		if u = strings.TrimSpace(u); u != "" {
			allow[u] = true
		}
	}
	type cand struct {
		acct     *auth.Auth
		usable   float64
		usableOK bool
		quota    float64
		lastUsed time.Time
	}
	var cands []cand
	busyCount := 0
	for _, st := range h.cfg.Pool.List() {
		if tried[st.UID] || st.Disabled || st.Cooling {
			continue
		}
		if len(allow) > 0 && !allow[st.UID] {
			continue
		}
		q, ok := h.cfg.Pool.SophteamQuota(st.UID)
		if !ok || q <= 0 {
			continue
		}
		a := h.cfg.Pool.AuthByUID(st.UID)
		if a == nil {
			continue
		}
		u, uok := h.cfg.Pool.BalanceUsable(st.UID)
		lu := h.sophLastUsedOf(st.UID)
		if lu.IsZero() && st.LastUsedAt != "" {
			if t, err := time.Parse(time.RFC3339, st.LastUsedAt); err == nil {
				lu = t
			}
		}
		if h.sophIsBusy(st.UID) {
			busyCount++
		}
		cands = append(cands, cand{acct: a, usable: u, usableOK: uok, quota: q, lastUsed: lu})
	}
	if len(cands) == 0 {
		if busyCount > 0 {
			return nil, nil, errSophteamAccountBusy
		}
		return nil, nil, errNoSophteamAccount
	}
	sort.SliceStable(cands, func(i, j int) bool {
		iLow := cands[i].usableOK && cands[i].usable <= 0
		jLow := cands[j].usableOK && cands[j].usable <= 0
		if iLow != jLow {
			return iLow
		}
		if cands[i].quota != cands[j].quota {
			return cands[i].quota > cands[j].quota
		}
		return cands[i].lastUsed.Before(cands[j].lastUsed)
	})
	for _, c := range cands {
		if !h.sophClaim(c.acct.UID) {
			continue
		}
		a, ok := h.cfg.Pool.AcquireIfHealthy(c.acct.UID)
		if !ok {
			h.sophUnclaim(c.acct.UID)
			continue
		}
		uid := c.acct.UID
		release := func() {
			h.cfg.Pool.Release(uid)
			h.sophUnclaim(uid)
		}
		return a, release, nil
	}
	return nil, nil, errSophteamAccountBusy
}

// acquireSophteamSem 全局并发信号量（按当前 max_concurrency 动态调整容量）。
func (h *Handler) acquireSophteamSem(ctx context.Context, max int) (func(), bool) {
	if max <= 0 {
		max = 2
	}
	h.sophMu.Lock()
	if h.sophSem == nil || cap(h.sophSem) != max {
		h.sophSem = make(chan struct{}, max)
	}
	sem := h.sophSem
	h.sophMu.Unlock()
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, true
	case <-ctx.Done():
		return nil, false
	}
}

type sophAgentCacheEntry struct {
	agents map[string]sophteam.Agent
	at     time.Time
}

type sophAgentState struct {
	model   string
	effort  string
	version int
	at      time.Time
}

func (h *Handler) cacheAgents(key string, m map[string]sophteam.Agent) {
	h.sophMu.Lock()
	if h.sophAgents == nil {
		h.sophAgents = map[string]sophAgentCacheEntry{}
	}
	h.sophAgents[key] = sophAgentCacheEntry{agents: m, at: time.Now()}
	h.sophMu.Unlock()
}

func (h *Handler) cachedAgents(key string) (map[string]sophteam.Agent, bool) {
	h.sophMu.Lock()
	defer h.sophMu.Unlock()
	ce, ok := h.sophAgents[key]
	if !ok || time.Since(ce.at) >= 30*time.Minute {
		return nil, false
	}
	return ce.agents, true
}

// sophteamBridgeAgent 取/建本账号的 Team 桥专用 Agent（与账号内置 Agent 隔离：
// 模型 / 思考强度只改这个专用 Agent，不影响用户自己的 Sophteam 对话）。
// 专用 Agent 创建失败（如组织策略）时退回内置 Agent。
func (h *Handler) sophteamBridgeAgent(ctx context.Context, c *sophteam.Client, cfg SophteamConfig, uid, token, org string, def sophteamModelDef) (sophteam.Agent, error) {
	key := uid + "|" + org
	agentName := strings.TrimSpace(cfg.AgentName)
	if agentName == "" {
		agentName = "sophnet2api Bridge"
	}
	lowerName := strings.ToLower(agentName)
	lookup := func(m map[string]sophteam.Agent) (sophteam.Agent, bool) {
		a, ok := m[lowerName]
		return a, ok
	}
	if m, ok := h.cachedAgents(key); ok {
		if a, found := lookup(m); found {
			return a, nil
		}
	}
	list, err := c.Agents(ctx, token, org)
	if err != nil {
		return sophteam.Agent{}, err
	}
	m := make(map[string]sophteam.Agent, len(list)+1)
	for _, a := range list {
		m[strings.ToLower(strings.TrimSpace(a.Name))] = a
	}
	if cfg.DedicatedAgent {
		if a, found := lookup(m); found {
			h.cacheAgents(key, m)
			return a, nil
		}
		id, cerr := c.CreateAgent(ctx, token, org, agentName,
			"sophnet2api Team 桥专用（请勿删除）",
			"你是 API 网关的纯文本助手。不要使用任何工具（浏览器、文件、技能、搜索、MCP 等），只根据对话内容直接回答。",
			"model-dfmodel")
		if cerr == nil {
			a := sophteam.Agent{AgentID: id, Name: agentName, Model: "model-dfmodel"}
			// 创建后 Agent 会短暂 running，等就绪再发消息。
			for i := 0; i < 30; i++ {
				if d, derr := c.Agent(ctx, token, id); derr == nil {
					a = sophteam.Agent{AgentID: d.AgentID, Name: d.Name, Model: d.Model}
					if !strings.EqualFold(d.Status, "running") && !strings.EqualFold(d.Status, "starting") && !strings.EqualFold(d.Status, "queued") {
						break
					}
				}
				select {
				case <-ctx.Done():
					return sophteam.Agent{}, ctx.Err()
				case <-time.After(500 * time.Millisecond):
				}
			}
			m[lowerName] = a
			h.cacheAgents(key, m)
			return a, nil
		}
		// 创建失败：退回内置 Agent（模型仍会按请求切换）。
	}
	names := []string{def.FallbackAgent, "DeepSeek"}
	if def.FallbackAgent == "指挥官" {
		names = []string{"指挥官", "commander", "DeepSeek"}
	}
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if a, found := m[n]; found {
			h.cacheAgents(key, m)
			return a, nil
		}
	}
	return sophteam.Agent{}, &sophteam.APIError{Status: 404, Code: "agent_not_found",
		Message: "该账号在 Sophteam 没有可用的 Agent（专用 Agent 创建失败且找不到内置 Agent）"}
}

// normalizeSophteamEffort 把 OpenAI 的 reasoning_effort 映射成 Sophteam 的思考强度：
// minimal/low → low、medium → medium、high → high、xhigh/max → max、其余/空 → default；
// 模型不支持的档位就近收敛，无思考强度的模型固定 default。
func normalizeSophteamEffort(def sophteamModelDef, raw string) string {
	req := strings.ToLower(strings.TrimSpace(raw))
	if req == "" || req == "auto" || req == "default" {
		return "default"
	}
	mapped := ""
	switch req {
	case "minimal", "low":
		mapped = "low"
	case "medium":
		mapped = "medium"
	case "high":
		mapped = "high"
	case "xhigh", "max":
		mapped = "max"
	default:
		return "default"
	}
	if len(def.Efforts) == 0 {
		return "default"
	}
	for _, e := range def.Efforts {
		if e == mapped {
			return mapped
		}
	}
	order := map[string]int{"low": 0, "medium": 1, "high": 2, "max": 3}
	target := order[mapped]
	best, bestDist := "", 99
	for _, e := range def.Efforts {
		d := order[e] - target
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist, best = d, e
		}
	}
	if best == "" {
		return "default"
	}
	return best
}

// ensureSophteamAgentSettings 把（专用）Agent 的模型与思考强度调整为本次请求所需。
// 每次请求都会收敛到确定状态（未指定 reasoning_effort 时重置为 default），避免上一请求的
// 设置残留影响下一请求。按账号串行（pickSophteamAccount 已保证同账号单在途）。
func (h *Handler) ensureSophteamAgentSettings(ctx context.Context, c *sophteam.Client, token, org, agentID string, def sophteamModelDef, wantEffort string) error {
	target := normalizeSophteamEffort(def, wantEffort)
	h.sophMu.Lock()
	st, ok := h.sophAgentState[agentID]
	h.sophMu.Unlock()
	if ok && st.model == def.ModelID && st.effort == target && time.Since(st.at) < 10*time.Minute {
		return nil
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		ad, err := c.Agent(ctx, token, agentID)
		if err != nil {
			return err
		}
		curModel := ad.Model
		if curModel == "" {
			curModel = ad.DefaultModel
		}
		curEffort, rv, _, err := c.GetDMReasoning(ctx, token, agentID)
		if err != nil {
			return err
		}
		version := ad.ConfigVersion
		if version <= 0 {
			version = rv
		}
		modelPatched := false
		if curModel != def.ModelID {
			nv, err := c.UpdateAgentModel(ctx, token, org, agentID, def.ModelID, version)
			if err != nil {
				lastErr = err
				if sophteam.IsConflictVersion(err) {
					continue
				}
				return err
			}
			if nv > 0 {
				version = nv
			}
			modelPatched = true
		}
		if curEffort != target {
			rvEffort := rv
			if modelPatched {
				rvEffort = version
			}
			nv, err := c.SetDMReasoning(ctx, token, agentID, target, rvEffort)
			if err != nil {
				lastErr = err
				if sophteam.IsConflictVersion(err) {
					continue
				}
				return err
			}
			if nv > 0 {
				version = nv
			}
		}
		h.sophMu.Lock()
		if h.sophAgentState == nil {
			h.sophAgentState = map[string]sophAgentState{}
		}
		h.sophAgentState[agentID] = sophAgentState{model: def.ModelID, effort: target, version: version, at: time.Now()}
		h.sophMu.Unlock()
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("adjust agent settings failed")
	}
	return lastErr
}

// acquireReuseChannel 获取该账号的复用群聊（有则复用，无则新建并登记）。
// 复用群聊可省掉每请求新建群聊的 Agent 初始化开销（实测约 2.5× 提速）。
func (h *Handler) acquireReuseChannel(ctx context.Context, client *sophteam.Client, cfg SophteamConfig, uid, token, agentID string) (string, func(), error) {
	h.sophMu.Lock()
	if h.sophChannels == nil {
		h.sophChannels = map[string]sophChannelEntry{}
	}
	if e, ok := h.sophChannels[uid]; ok && e.chID != "" {
		h.sophChannels[uid] = sophChannelEntry{chID: e.chID, lastUsed: time.Now()}
		h.sophMu.Unlock()
		return e.chID, func() {}, nil
	}
	h.sophMu.Unlock()

	chID, err := client.CreateChannel(ctx, token, cfg.OrgID, "api-"+shortID(8), agentID)
	if err != nil {
		return "", nil, err
	}
	h.sophMu.Lock()
	if h.sophChannels == nil {
		h.sophChannels = map[string]sophChannelEntry{}
	}
	h.sophChannels[uid] = sophChannelEntry{chID: chID, lastUsed: time.Now()}
	h.sophMu.Unlock()
	return chID, func() {}, nil
}

// dropReuseChannel 丢弃该账号的复用群聊（出错时回退重建）。
func (h *Handler) dropReuseChannel(uid string) {
	h.sophMu.Lock()
	if h.sophChannels != nil {
		delete(h.sophChannels, uid)
	}
	h.sophMu.Unlock()
}

// cleanChannelMessages 删除群聊内的历史消息（复用群聊每轮清理，避免上下文累积占满可见窗口）。
// 用独立 context，清理失败不影响本次结果。
func cleanChannelMessages(ctx context.Context, client *sophteam.Client, token, chID string) {
	if chID == "" {
		return
	}
	cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	msgs, err := client.Messages(cctx, token, chID, 100)
	if err != nil {
		return
	}
	for _, m := range msgs {
		if m.MessageID == "" {
			continue
		}
		_ = client.DeleteChannelMessage(cctx, token, chID, m.MessageID)
	}
}

// runSophteamAgent 执行一次完整调用：确保（专用）Agent 模型/思考强度 → 复用群聊 + 写群规则
// → 发消息 @Agent → 轮询 run → 取回复/思考 → 清理群聊消息。
func (h *Handler) runSophteamAgent(ctx context.Context, acct *auth.Auth, cfg SophteamConfig, def sophteamModelDef, effort, systemPrompt, prompt string) (reply, thinking string, run *sophteam.Run, err error) {
	// 会话 token 与账户侧接口共用：过期前自动续期（RefreshToken 内部落盘）。
	if err := h.cfg.Upstream.EnsureSession(acct); err != nil {
		return "", "", nil, err
	}
	token := acct.TokenValue()
	if token == "" {
		return "", "", nil, &sophteam.APIError{Status: 401, Code: "unauthenticated", Message: "账号缺少会话 token"}
	}
	client := sophteam.New(cfg.BaseURL)
	// 超时按 prompt 大小放宽：上游 Agent 处理长上下文/多分片消息需要更长时间
	// （实测 600k 字符约 95s、700k 曾超 190s；每 1000 字符补 200ms，封顶 15 分钟）。
	effTimeout := cfg.Timeout
	if extra := time.Duration(len([]rune(prompt))/1000) * 200 * time.Millisecond; extra > 0 {
		effTimeout += extra
	}
	if effTimeout > 15*time.Minute {
		effTimeout = 15 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, effTimeout)
	defer cancel()

	agent, err := h.sophteamBridgeAgent(runCtx, client, cfg, acct.UID, token, cfg.OrgID, def)
	if err != nil {
		return "", "", nil, err
	}
	if err := h.ensureSophteamAgentSettings(runCtx, client, token, cfg.OrgID, agent.AgentID, def, effort); err != nil {
		return "", "", nil, err
	}
	chID, _, err := h.acquireReuseChannel(runCtx, client, cfg, acct.UID, token, agent.AgentID)
	if err != nil {
		return "", "", nil, err
	}
	// 复用群聊出错（如被上游删除）时回退重建。
	defer func() {
		if err != nil {
			h.dropReuseChannel(acct.UID)
		}
	}()

	// 写群规则：系统级约束每轮必然可见（不受 8 条消息窗口影响），实测能压制 Agent 内置人设提示。
	if systemPrompt != "" {
		rules, gerr := client.GetGroupRules(runCtx, token, chID)
		baseVersion := 0
		if gerr == nil && rules != nil && rules.Current != nil {
			baseVersion = rules.Current.Version
		}
		if _, serr := client.SetGroupRules(runCtx, token, chID, systemPrompt, baseVersion); serr != nil {
			// 群规则写失败不阻断本轮：消息里仍带工具协议，只是少了系统约束。
			log.Printf("sophteam set group rules failed uid=%s err=%v", acct.UID, serr)
		}
	}

	// 长 prompt 分片发送（上游单条消息上限 8000 字符）；最后一片 @Agent 触发 run。
	send, err := client.SendChunkedMessages(runCtx, token, cfg.OrgID, chID, prompt,
		sophteam.Mention{UID: agent.AgentID, Name: agent.Name, Kind: "agent"})
	if err != nil {
		return "", "", nil, err
	}
	if send.RunID == "" || strings.EqualFold(send.TurnStatus, "skipped") {
		reason := send.TurnReason
		if reason == "" {
			reason = send.TurnStatus
		}
		return "", "", nil, &sophteam.APIError{Status: 502, Code: "agent_not_triggered",
			Message: "Sophteam Agent 未触发（" + reason + "）"}
	}

	// 轮询 run 直到终态。
	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()
	waitingPolls := 0
	for {
		run, err = client.Run(runCtx, token, send.RunID)
		if err != nil {
			return "", "", nil, err
		}
		if run.Terminal() {
			break
		}
		// 上游把 run 挂到 waiting_user（等待用户回复）时，API 桥没有人可以回复，永远等不到终态；
		// 连续 5 次轮询仍 waiting_user 就主动 stopAgent 清理并快速失败，避免空等整个超时。
		if run.WaitingUser() {
			waitingPolls++
			if waitingPolls >= 5 {
				reason := strings.TrimSpace(run.ReasonCode)
				// 区分额度耗尽（model_budget_exhausted）与上游故障：额度耗尽是账号状态问题，
				// 不应打 502 让调用方重试同账号，而是明确 503 提示换账号。
				if reason == "model_budget_exhausted" {
					sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
					_ = client.StopAgent(sctx, token, agent.AgentID)
					scancel()
					return "", run.Thinking(), run, &sophteam.APIError{Status: 503, Code: "sophteam_quota_exhausted",
						Message: "Sophteam 账号额度已耗尽（model_budget_exhausted），请切换有受限额度的账号或充值"}
				}
				sctx, scancel := context.WithTimeout(context.Background(), 10*time.Second)
				_ = client.StopAgent(sctx, token, agent.AgentID)
				scancel()
				if reason == "" {
					reason = "waiting_user"
				}
				return "", run.Thinking(), run, &sophteam.APIError{Status: 502, Code: "agent_waiting_user",
					Message: "Sophteam Agent 停在等待用户回复（" + reason + "），API 桥无法继续，已停止该 run"}
			}
		} else {
			waitingPolls = 0
		}
		select {
		case <-runCtx.Done():
			return "", "", run, runCtx.Err()
		case <-ticker.C:
		}
	}
	if !run.Succeeded() {
		return "", "", run, &sophteam.APIError{Status: 502, Code: "agent_failed",
			Message: "Sophteam Agent 运行失败：" + run.ErrMessage()}
	}

	msgs, err := client.Messages(runCtx, token, chID, 50)
	if err != nil {
		return "", "", run, err
	}
	reply = ""
	if run.OutputMessageID != "" {
		for _, m := range msgs {
			if m.MessageID == run.OutputMessageID {
				reply = m.Text
				break
			}
		}
	}
	if strings.TrimSpace(reply) == "" {
		for i := len(msgs) - 1; i >= 0; i-- {
			m := msgs[i]
			if m.Sender.MemberKind == "agent" && (m.Sender.MemberID == agent.AgentID || m.Sender.MemberID == "") && m.Text != "" {
				reply = m.Text
				break
			}
		}
	}
	if strings.TrimSpace(reply) == "" {
		return "", run.Thinking(), run, &sophteam.APIError{Status: 502, Code: "empty_reply", Message: "Sophteam Agent 没有返回文本"}
	}
	// 复用群聊：每轮结束清理消息，避免上下文累积占满可见窗口。
	cleanChannelMessages(context.Background(), client, token, chID)
	return reply, run.Thinking(), run, nil
}

// ---------------------------------------------------------------------------
// 入站处理（由 chatCompletions 在识别到 sophteam/* 模型时调用）

// sophteamChat 处理一次 Team 桥请求（非流式/流式均支持；messages/responses 协议经统一转换后也走这里）。
func (h *Handler) sophteamChat(w http.ResponseWriter, r *http.Request, body []byte, peek chatRequest, def sophteamModelDef) {
	tr := traceFrom(r)
	if tr != nil {
		tr.Model = def.ID
		tr.Channel = "sophteam"
	}
	var req sophteamChatReq
	if err := json.Unmarshal(body, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Model) == "" || strings.EqualFold(strings.TrimSpace(req.Model), "auto") {
		req.Model = def.ID
	}
	if len(req.Messages) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "messages is required")
		return
	}
	cfg := h.sophteamCfg()
	releaseSem, ok := h.acquireSophteamSem(r.Context(), cfg.MaxConcurrency)
	if !ok {
		return
	}
	defer releaseSem()

	systemPrompt, prompt := buildSophteamPrompt(&req)
	pt := int64(tokenEstimate([]rune(prompt)) + tokenEstimate([]rune(systemPrompt)))
	allowTools := len(req.Tools) > 0 && !toolChoiceNone(req.ToolChoice)

	tried := map[string]bool{}
	busyWaits := 0
	var lastErr error
	attempts := cfg.MaxAttempts
	for i := 0; i < attempts; i++ {
		if r.Context().Err() != nil {
			return
		}
		acct, release, err := h.pickSophteamAccount(tried, cfg)
		if errors.Is(err, errSophteamAccountBusy) {
			// 所有可用受限账号都在途（例如白名单只开 1 个号、或并发数 > 号数）：
			// 在全局并发信号量内短暂等待账号释放再试，避免并发请求直接 503。
			wait := cfg.PollInterval
			if wait <= 0 || wait > 300*time.Millisecond {
				wait = 300 * time.Millisecond
			}
			busyWaits++
			if err2 := r.Context().Err(); err2 != nil {
				return
			}
			// 等待上限随在途数放宽（每个并发槽 240 次 × 300ms ≈ 72s；默认 2 槽 ≈ 144s），
			// 避免单账号串行排队时把靠后的请求误判成 busy。
			maxWaits := 240 * cfg.MaxConcurrency
			if maxWaits < 240 {
				maxWaits = 240
			}
			deadline, hasDeadline := r.Context().Deadline()
			if (hasDeadline && time.Until(deadline) < wait*2) || busyWaits >= maxWaits {
				// 仍无空余账号：返回明确的 busy 错误
				lastErr = err
				break
			}
			select {
			case <-time.After(wait):
			case <-r.Context().Done():
				return
			}
			i-- // 忙等待不消耗账号重试次数
			continue
		}
		if err != nil {
			if lastErr == nil {
				lastErr = err
			}
			break
		}
		tried[acct.UID] = true
		if tr != nil {
			tr.noteAttempt(acct)
		}
		attemptStart := time.Now()
		reply, thinking, _, err := h.runSophteamAgent(r.Context(), acct, cfg, def, req.ReasoningEffort, systemPrompt, prompt)
		if tr != nil {
			tr.finishAttempt(err)
		}
		if err != nil {
			h.noteUsage(acct.UID, def.ID, attemptStart, false, nil, tr)
			h.noteSophteamFailure(acct.UID, err)
			release()
			// 保留第一次真实错误：后续「没有其他账号可换」不能覆盖它。
			if lastErr == nil {
				lastErr = err
			}
			if r.Context().Err() != nil {
				return
			}
			continue
		}
		h.cfg.Pool.NoteSuccess(acct.UID)
		text, calls := parseSophteamReply(reply, allowTools)
		ct := int64(tokenEstimate([]rune(reply))) + int64(tokenEstimate([]rune(thinking)))
		usageObj := map[string]any{
			"prompt_tokens":     pt,
			"completion_tokens": ct,
			"total_tokens":      pt + ct,
		}
		h.noteUsage(acct.UID, def.ID, attemptStart, true, usageObj, tr)
		if tr != nil {
			tr.ToolCalls = len(calls)
			if tr.TTFBMs == 0 {
				tr.TTFBMs = time.Since(tr.Start).Milliseconds()
			}
			if tr.UpTTFBMs == 0 {
				tr.UpTTFBMs = time.Since(attemptStart).Milliseconds()
			}
		}
		release()
		includeUsage := req.Stream && req.StreamOptions != nil && req.StreamOptions.IncludeUsage
		writeSophteamResult(w, newSophteamID(), def.ID, text, thinking, calls, usageObj, req.Stream, includeUsage)
		return
	}

	// 全部尝试失败。
	if lastErr == nil {
		lastErr = errors.New("no attempt")
	}
	if errors.Is(lastErr, errSophteamAccountBusy) {
		writeOpenAIError(w, http.StatusServiceUnavailable, "sophteam_account_busy",
			"Sophteam Team 桥的受限额度账号都在处理中，请稍后重试（可调大 max_concurrency / 放开更多账号 / 等待在途请求完成）")
		return
	}
	if errors.Is(lastErr, errNoSophteamAccount) {
		msg := "Sophteam Team 桥没有可用账号：需要账号有 SOPHTEAM/SOPHTEAM_CODE 信控剩余或 sophteamOnlyBalance，且未禁用/冷却（请先在面板刷新余额；或用 sophteam.account_uids 指定账号）"
		if len(cfg.AccountUIDs) > 0 {
			msg = "Sophteam Team 桥没有可用账号：白名单 " + strings.Join(cfg.AccountUIDs, ",") + " 内没有带受限额度且可用的账号（请刷新余额/检查禁用与冷却）"
		}
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_sophteam_account", msg)
		return
	}
	if errors.Is(lastErr, context.Canceled) || errors.Is(lastErr, context.DeadlineExceeded) {
		writeOpenAIError(w, http.StatusGatewayTimeout, "sophteam_timeout", "Sophteam Agent 调用超时："+lastErr.Error())
		return
	}
	var ae *sophteam.APIError
	if errors.As(lastErr, &ae) && ae.Status == http.StatusUnauthorized {
		writeOpenAIError(w, http.StatusBadGateway, "sophteam_auth", "Sophteam 会话鉴权失败："+ae.Error())
		return
	}
	if errors.As(lastErr, &ae) && ae.Code == "agent_waiting_user" {
		writeOpenAIError(w, http.StatusBadGateway, "agent_waiting_user", ae.Message)
		return
	}
	if errors.As(lastErr, &ae) && ae.Code == "sophteam_quota_exhausted" {
		writeOpenAIError(w, http.StatusServiceUnavailable, "sophteam_quota_exhausted", ae.Message)
		return
	}
	writeOpenAIError(w, http.StatusBadGateway, "sophteam_error", lastErr.Error())
}

// noteSophteamFailure 记录一次 Team 桥失败：只有 401 记会话失效；Agent 运行失败 / 超时 /
// 网络抖动都只换号不罚号（换号由主循环处理，避免把好号打进熔断）。
func (h *Handler) noteSophteamFailure(uid string, err error) {
	if sophteam.IsUnauthorized(err) {
		h.cfg.Pool.NoteSessionDead(uid)
	}
}

// ---------------------------------------------------------------------------
// 响应输出（OpenAI chat.completion / chat.completion.chunk）

func newSophteamID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "chatcmpl-" + hex.EncodeToString(b[:])
}

func shortID(n int) string {
	if n <= 0 {
		n = 8
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	s := hex.EncodeToString(b[:])
	if n > len(s) {
		n = len(s)
	}
	return s[:n]
}

func writeSophteamResult(w http.ResponseWriter, id, model, content, reasoning string, calls []sophteamToolCall, usageObj map[string]any, stream, includeUsage bool) {
	finish := "stop"
	if len(calls) > 0 {
		finish = "tool_calls"
	}
	created := time.Now().Unix()
	if !stream {
		msg := map[string]any{"role": "assistant", "content": content}
		if strings.TrimSpace(reasoning) != "" {
			msg["reasoning_content"] = reasoning
		}
		if len(calls) > 0 {
			msg["tool_calls"] = calls
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":      id,
			"object":  "chat.completion",
			"created": created,
			"model":   model,
			"choices": []any{map[string]any{
				"index":         0,
				"message":       msg,
				"finish_reason": finish,
			}},
			"usage": usageObj,
		})
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	writeChunk := func(obj map[string]any) {
		raw, _ := json.Marshal(obj)
		_, _ = io.WriteString(w, "data: "+string(raw)+"\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}
	chunk := func(delta map[string]any, finishReason any) map[string]any {
		return map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finishReason}},
		}
	}
	writeChunk(chunk(map[string]any{"role": "assistant", "content": ""}, nil))
	if strings.TrimSpace(reasoning) != "" {
		rr := []rune(reasoning)
		for i := 0; i < len(rr); i += 256 {
			j := i + 256
			if j > len(rr) {
				j = len(rr)
			}
			writeChunk(chunk(map[string]any{"reasoning_content": string(rr[i:j])}, nil))
		}
	}
	if content != "" {
		runes := []rune(content)
		for i := 0; i < len(runes); i += 256 {
			j := i + 256
			if j > len(runes) {
				j = len(runes)
			}
			writeChunk(chunk(map[string]any{"content": string(runes[i:j])}, nil))
		}
	}
	for i, tc := range calls {
		writeChunk(chunk(map[string]any{"tool_calls": []any{map[string]any{
			"index": i,
			"id":    tc.ID,
			"type":  "function",
			"function": map[string]any{
				"name":      tc.Function.Name,
				"arguments": tc.Function.Arguments,
			},
		}}}, nil))
	}
	writeChunk(chunk(map[string]any{}, finish))
	if includeUsage {
		writeChunk(map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   model,
			"choices": []any{},
			"usage":   usageObj,
		})
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
