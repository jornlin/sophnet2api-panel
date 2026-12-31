// Package server 暴露 OpenAI 兼容 HTTP 接口，内部驱动 pool 挑号 + upstream 转发。
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/httpauth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/prompt"
	"github.com/jornlin/sophnet2api-panel/internal/reqlog"
	"github.com/jornlin/sophnet2api-panel/internal/session"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
	"github.com/jornlin/sophnet2api-panel/internal/usage"
)

// Config handler 依赖。
type Config struct {
	Pool     *pool.Pool
	Upstream *sophnet.Client
	APIKey   string // 空 = 不鉴权
	// MaxRotate 普通错误（400/422/业务错误）最多尝试账号次数（含首次），默认 8。
	MaxRotate int
	// BusyRotate 上游繁忙/限流/5xx/额度/凭证失效时额外允许的换号次数，默认 6。
	BusyRotate int
	// RetryDelay 换号退避基数（默认 250ms），单次退避上限 RetryMaxDelay（默认 2s）。
	RetryDelay    time.Duration
	RetryMaxDelay time.Duration
	RefreshSkew   time.Duration   // token 预刷新窗口，默认 10m
	DefaultModel  string          // 默认 Auto
	PromptMode    string          // passthrough / custom / append
	PromptText    string          // custom/append 用的提示词文本
	Session       *session.Router // 可选，会话粘性（同一会话粘同一账号）
	Panel         http.Handler    // 可选，/panel/
	Usage         *usage.Recorder // 可选，逐请求用量台账（按 账号×模型×时间片 分桶）
	// RequestLog 可选，请求级指标/归档（nil = 不记录）。RequestClientInfo 决定事件里
	// 是否填调用来源（IP/UA）——比 token 计数敏感，运营可自行决定是否落盘。
	RequestLog        *reqlog.Recorder
	RequestClientInfo bool
	// PreferHighspeed 请求基础模型时优先使用 `<base>-highspeed` 变体（若目录里有且账号支持）。
	// HighspeedModels 是白名单（大小写不敏感；空 = 不启用任何模型；"*" = 所有存在变体的模型）。
	PreferHighspeed bool
	HighspeedModels []string
	// Sophteam 是 Sophteam Team 桥配置（默认关闭；只影响 sophteam/* 模型请求）。
	Sophteam SophteamConfig
	// 冷却/熔断/在途等池参数不在这里：它们在 pool.Limits（pool.ApplyLimits 热改），
	// 由 pool 自己持有，避免"参数在 handler、执行在 pool"的两处漂移。
}

// maxBodyBytes 请求体大小上限（8MB），超过返回 413。
const maxBodyBytes = 8 << 20

// errBodyTooLarge 请求体超过 maxBodyBytes。
var errBodyTooLarge = errors.New("request body too large")

// readCappedBody 读请求体并限长：三套入站协议共用同一口限（超限返回 errBodyTooLarge）。
// 用 LimitReader 在**读取前**就截断——早期 /v1/responses、/v1/messages 直接 io.ReadAll，
// 原始超大体先整个进内存才轮到检查，是持 key 即可触发的内存 DoS。
func readCappedBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBodyBytes {
		return nil, errBodyTooLarge
	}
	return body, nil
}

// Handler 主路由。
type Handler struct {
	cfg  Config
	mux  *http.ServeMux
	rtMu sync.RWMutex

	// Sophteam Team 桥运行态（见 sophteam.go）。
	sophMu         sync.Mutex
	sophBusy       map[string]bool
	sophLastUsed   map[string]time.Time
	sophAgents     map[string]sophAgentCacheEntry
	sophAgentState map[string]sophAgentState
	sophSem        chan struct{}
	// sophChannels 复用群聊池：每个账号一个长期群聊（避免每请求重建群聊的 Agent 初始化开销，
	// 实测约 2.5× 提速）。用后清理消息，避免上下文累积占满可见窗口。
	sophChannels map[string]sophChannelEntry
}

// sophChannelEntry 一个账号的复用群聊状态。
type sophChannelEntry struct {
	chID     string
	lastUsed time.Time
}

// NewHandler 构建 handler。
func NewHandler(cfg Config) *Handler {
	if cfg.MaxRotate <= 0 {
		cfg.MaxRotate = defaultMaxRotate
	}
	if cfg.BusyRotate == 0 {
		cfg.BusyRotate = defaultBusyRotate
	}
	if cfg.BusyRotate < 0 {
		cfg.BusyRotate = 0
	}
	if cfg.RetryDelay <= 0 {
		cfg.RetryDelay = defaultRetryDelay
	}
	if cfg.RetryMaxDelay <= 0 {
		cfg.RetryMaxDelay = defaultRetryMaxGap
	}
	if cfg.RefreshSkew <= 0 {
		// SophNet 会话 access token 是 JWT：提前 10 分钟续期即可。
		// （把窗口设成 token 全寿命会让每个请求都触发一次续期。）
		cfg.RefreshSkew = 10 * time.Minute
	}
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = sophnet.DefaultConfigName
	}
	cfg.Sophteam = cfg.Sophteam.normalized()
	h := &Handler{cfg: cfg, mux: http.NewServeMux(), sophBusy: map[string]bool{}, sophLastUsed: map[string]time.Time{}, sophAgents: map[string]sophAgentCacheEntry{}, sophAgentState: map[string]sophAgentState{}, sophChannels: map[string]sophChannelEntry{}}
	h.mux.HandleFunc("POST /v1/chat/completions", h.withAuth(h.chatCompletions))
	h.mux.HandleFunc("POST /v1/responses", h.withAuth(h.responses))
	h.mux.HandleFunc("POST /v1/messages", h.withAnthropicAuth(h.messages))
	h.mux.HandleFunc("POST /messages", h.withAnthropicAuth(h.messages))
	// Claude Code 会先问上下文占多少 token 再决定要不要压缩；上游没有计数接口，本地估算。
	h.mux.HandleFunc("POST /v1/messages/count_tokens", h.withAnthropicAuth(h.countTokens))
	h.mux.HandleFunc("POST /messages/count_tokens", h.withAnthropicAuth(h.countTokens))
	// 生图：与 chat 共用账号池，但出站走 sophnet.ImageGen（独立 300s 超时）。
	h.mux.HandleFunc("POST /v1/images/generations", h.withAuth(h.imagesGenerations))
	h.mux.HandleFunc("POST /v1/images/edits", h.withAuth(h.imagesEdits))
	h.mux.HandleFunc("POST /v1/audio/speech", h.withAuth(h.audioSpeeches))
	h.mux.HandleFunc("POST /v1/audio/transcriptions", h.withAuth(h.audioTranscriptions))
	h.mux.HandleFunc("POST /v1/videos", h.withAuth(h.videosCreate))
	h.mux.HandleFunc("GET /v1/videos/{id}", h.withAuth(h.videosGet))
	h.mux.HandleFunc("GET /v1/videos/{id}/content", h.withAuth(h.videosContent))
	h.mux.HandleFunc("GET /v1/models", h.withAuth(h.models))
	h.mux.HandleFunc("GET /status", h.withAuth(h.status))
	h.mux.HandleFunc("GET /healthz", h.healthz)
	if cfg.Panel != nil {
		mountPanel(h.mux, cfg.Panel)
	}
	return h
}

func mountPanel(mux *http.ServeMux, p http.Handler) {
	mux.Handle("/panel/", p)
	// 环回授权回调在 /auth/callback（不在 /panel/ 下）：官方授权页只认
	// http://127.0.0.1:<port>/auth/callback 这个确切路径，所以必须挂在站点根上。
	mux.Handle("/auth/callback", p)
	mux.HandleFunc("/panel", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/panel/", http.StatusPermanentRedirect)
	})
}

// MountPanel 在 NewHandler 之后挂上面板。
func (h *Handler) MountPanel(p http.Handler) {
	if h != nil && p != nil {
		mountPanel(h.mux, p)
	}
}

// Runtime handler 侧可热改的设置（池参数在 pool 里，见 Config 注释）。
type Runtime struct {
	DefaultModel string
	PromptMode   string
	PromptText   string
	// APIKey 空 = 不鉴权。整份 Runtime 一起套用，所以"面板里把密钥清空"也能立即生效。
	APIKey string
	// 重试策略（换号重试预算与退避）。0 值表示保持原值不变。
	MaxRotate     int
	BusyRotate    int
	RetryDelay    time.Duration
	RetryMaxDelay time.Duration
	// 模型路由：-highspeed 变体优先（整份覆盖，可热改）。
	PreferHighspeed bool
	HighspeedModels []string
	// Sophteam Team 桥配置（整份覆盖，可热改）。
	Sophteam SophteamConfig
}

// ApplyRuntime 立即改默认模型、出站提示词改写、API 密钥与重试策略（面板保存配置时调用）。
func (h *Handler) ApplyRuntime(rt Runtime) {
	h.rtMu.Lock()
	defer h.rtMu.Unlock()
	if rt.DefaultModel != "" {
		h.cfg.DefaultModel = rt.DefaultModel
	}
	h.cfg.PromptMode, h.cfg.PromptText = rt.PromptMode, rt.PromptText
	h.cfg.APIKey = rt.APIKey
	if rt.MaxRotate > 0 {
		h.cfg.MaxRotate = rt.MaxRotate
	}
	if rt.BusyRotate >= 0 {
		h.cfg.BusyRotate = rt.BusyRotate
	}
	if rt.RetryDelay > 0 {
		h.cfg.RetryDelay = rt.RetryDelay
	}
	if rt.RetryMaxDelay > 0 {
		h.cfg.RetryMaxDelay = rt.RetryMaxDelay
	}
	h.cfg.PreferHighspeed = rt.PreferHighspeed
	h.cfg.HighspeedModels = append([]string(nil), rt.HighspeedModels...)
	h.cfg.Sophteam = rt.Sophteam.normalized()
}

func (h *Handler) runtime() Runtime {
	h.rtMu.RLock()
	defer h.rtMu.RUnlock()
	return Runtime{
		DefaultModel:    h.cfg.DefaultModel,
		PromptMode:      h.cfg.PromptMode,
		PromptText:      h.cfg.PromptText,
		APIKey:          h.cfg.APIKey,
		MaxRotate:       h.cfg.MaxRotate,
		BusyRotate:      h.cfg.BusyRotate,
		RetryDelay:      h.cfg.RetryDelay,
		RetryMaxDelay:   h.cfg.RetryMaxDelay,
		PreferHighspeed: h.cfg.PreferHighspeed,
		HighspeedModels: append([]string(nil), h.cfg.HighspeedModels...),
		Sophteam:        h.cfg.Sophteam,
	}
}

// preferModels 返回本次请求的候选模型顺序：[highspeed 变体, 基础模型]（未开启或不存在变体时只有基础模型）。
// -highspeed 是上游独立的计费模型，只有显式开启并命中白名单才自动升级；
// 白名单为空 = 不启用；"*" = 所有存在 -highspeed 变体的模型。
func (h *Handler) preferModels(base string) []string {
	rt := h.runtime()
	if !rt.PreferHighspeed || len(rt.HighspeedModels) == 0 {
		return []string{base}
	}
	allowed := false
	for _, m := range rt.HighspeedModels {
		m = strings.TrimSpace(m)
		if m == "*" || strings.EqualFold(m, base) {
			allowed = true
			break
		}
	}
	if !allowed {
		return []string{base}
	}
	if v, ok := h.cfg.Upstream.HighspeedVariant(base); ok && !strings.EqualFold(v, base) {
		return []string{v, base}
	}
	return []string{base}
}

// modelUnsupported 是否是「当前账号不支持该模型」错误（模型级，不是账号故障）。
func modelUnsupported(err error) bool {
	var ue *sophnet.Error
	if errors.As(err, &ue) && ue.Kind == sophnet.ErrModelUnsupported {
		return true
	}
	var se *sophnet.StreamError
	return errors.As(err, &se) && se.Kind() == sophnet.ErrModelUnsupported
}

// applyPrompt 出站前按模式改写系统提示词；passthrough（默认）原样返回。
func (h *Handler) applyPrompt(body []byte) []byte {
	rt := h.runtime()
	switch rt.PromptMode {
	case "custom":
		return prompt.Rewrite(body, rt.PromptText)
	case "append":
		return prompt.Append(body, rt.PromptText)
	}
	return body
}

// authOK 校验 Bearer 密钥；未设密钥（want 空）= 放行（仅本机）。
// 各入站协议的 withAuth 包装只负责把失败写成自己协议形状的错误体，比较逻辑只此一份。
func (h *Handler) authOK(r *http.Request) bool {
	// 密钥随配置热改（面板改了立刻用新的），所以每次都从 runtime 读，不缓存到局部闭包。
	want := h.runtime().APIKey
	if want == "" {
		return true
	}
	return httpauth.VerifyBearer(r, want)
}

func (h *Handler) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.authOK(r) {
			writeOpenAIError(w, http.StatusUnauthorized, "invalid_api_key", "missing or invalid API key")
			return
		}
		next(w, r)
	}
}

func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": h.cfg.Pool.List(),
	})
}

// ---------------------------------------------------------------------------
// 模型映射
// ---------------------------------------------------------------------------

// mapModel 把客户端传入的 model 映射成上游目录里的规范 id：
//
//	"Qwen3.8-Max" / "qwen3.8-max" / "qmodel_38max" → "Qwen3.8-Max"
//	"" / "auto"                                    → 默认模型
//	其他未知                                        → 400
func (h *Handler) mapModel(model, realm string) (string, error) {
	model = strings.TrimSpace(model)
	if model == "" || strings.EqualFold(model, "auto") {
		model = h.runtime().DefaultModel
	}
	mi, ok := h.cfg.Upstream.ResolveModel(model, realm)
	if !ok {
		// 目录未加载（进程刚起、还没人刷过）时补拉一次再重试：否则配置里的默认模型
		// 只存在于上游目录，冷启动第一条请求会被静态兜底表误判 unknown model。
		// RefreshModels 自带 10 分钟 TTL，拉过就只是一次内存判断。
		if a := h.cfg.Pool.Peek(); a != nil {
			if _, err := h.cfg.Upstream.RefreshModels(a, false); err == nil {
				mi, ok = h.cfg.Upstream.ResolveModel(model, realm)
			}
		}
	}
	if !ok {
		// 目录查不到再走别名表（Claude Code / Cursor 写死的 gpt-4o、claude-* 等）。
		// 别名目标统一指向 sophnet.DefaultConfigName（目录里实测存在的模型）。
		if alias, ok2 := aliasModel(realm, model); ok2 {
			return alias, nil
		}
		return "", fmt.Errorf("unknown model %q", model)
	}
	return mi.ID, nil
}

// modelRealm 返回模型归属地区（目录里没有就返回空）。
func (h *Handler) modelRealm(model string) string {
	if mi, ok := h.cfg.Upstream.ResolveModel(model, auth.RealmGlobal); ok {
		return mi.Realm
	}
	return ""
}

// modelList 是 /v1/models 的内容：官方目录两区各自成条，id 带 `realm:` 前缀。
// 同名模型两区下发的 id 字符串一模一样，不前缀就只能留一条；前缀即 resolve_model.go
// 里的路由协议，客户端挑哪个地区就发哪个前缀，裸名仍按账号地区兜底。
func (h *Handler) modelList() []map[string]any {
	scfg := h.sophteamCfg()
	if scfg.OnlyMode {
		return h.sophteamModelEntries()
	}
	out := make([]map[string]any, 0, 32)
	for _, mi := range h.cfg.Upstream.Catalog() {
		entry := map[string]any{
			"id":                mi.Realm + ":" + mi.ID,
			"object":            "model",
			"created":           1753600000,
			"owned_by":          "sophnet-" + mi.Realm,
			"context_length":    mi.ContextWindow,
			"max_output_tokens": mi.MaxOutput,
			"reasoning":         mi.Reasoning,
			"efforts":           mi.Efforts,
			"vision":            mi.VL,
			"category":          mi.Category,
			"input_modalities":  mi.InputModalities,
			"output_modalities": mi.OutputModalities,
			"credits":           mi.Credits,
			"input_price":       mi.InputPrice,
			"output_price":      mi.OutputPrice,
			"price_known":       mi.PriceKnown,
		}
		if mi.VariantOf != "" {
			entry["variant_of"] = mi.VariantOf
		}
		// 生图/视频等能力类模型：不在「可用清单」里的仍保留条目（标 available:false，
		// 便于后续恢复；不删条目），下单会被网关拒绝并提示。
		avail, note := sophnet.ModelAvailable(mi.Category, mi.ID)
		entry["available"] = avail
		if avail {
			entry["status"] = "available"
		} else {
			entry["status"] = "unavailable"
			entry["status_note"] = note
		}
		switch mi.Category {
		case "image":
			entry["capability"] = "image_generation"
		case "video":
			entry["capability"] = "video_generation"
		}
		out = append(out, entry)
	}
	// 生图模型：客户端要能在 /v1/models 里发现它才能选。目录已含同名 AIGC 条目时不再
	// 重复追加；capability 标 image_generation，与 chat 模型区分开。
	hasSeedream := false
	for _, mi := range h.cfg.Upstream.Catalog() {
		if strings.EqualFold(mi.ID, sophnet.ImageModelSeedream) {
			hasSeedream = true
			break
		}
	}
	if !hasSeedream {
		out = append(out, map[string]any{
			"id":         sophnet.ImageModelSeedream,
			"object":     "model",
			"created":    1753600000,
			"owned_by":   "sophnet-cn",
			"capability": "image_generation",
			"available":  true,
			"status":     "available",
			"vision":     false,
			"reasoning":  false,
		})
	}
	if scfg.effectiveEnabled() {
		out = append(out, h.sophteamModelEntries()...)
	}
	return out
}

// Models 是面板模型页的载荷：每条带 realm 前缀与页面需要的展示字段（能力胶囊、
// 思考档位、倍率、上下文）。与 /v1/models 分开，避免把面板字段混进 OpenAI 契约。
func (h *Handler) Models() []map[string]any {
	scfg := h.sophteamCfg()
	if scfg.OnlyMode {
		return h.sophteamPanelModelEntries()
	}
	catalog := h.cfg.Upstream.Catalog()
	support := h.cfg.Pool.ModelSupportCounts()
	probed := h.cfg.Pool.ModelsProbed()
	out := make([]map[string]any, 0, len(catalog))
	for _, mi := range catalog {
		entry := map[string]any{
			"id":                      mi.Realm + ":" + mi.ID,
			"name":                    mi.Name,
			"object":                  "model",
			"context_length":          mi.ContextWindow,
			"context_hint":            mi.ContextHint,
			"max_output_tokens":       mi.MaxOutput,
			"function":                mi.Source,
			"category":                mi.Category,
			"input_modalities":        mi.InputModalities,
			"output_modalities":       mi.OutputModalities,
			"provider":                mi.Provider,
			"description":             mi.Description,
			"supports_image":          mi.VL,
			"reasoning_effort_config": strings.Join(mi.Efforts, "/"),
			"upstream_key":            mi.UpstreamKey,
			"credits":                 mi.Credits,
			"thinking":                map[bool]string{true: "enabled", false: "disabled"}[mi.Reasoning],
			"input_price":             mi.InputPrice,
			"output_price":            mi.OutputPrice,
			"input_cached_price":      mi.InputCachedPrice,
			"price_known":             mi.PriceKnown,
		}
		if mi.VariantOf != "" {
			entry["variant_of"] = mi.VariantOf
		}
		if probed > 0 {
			entry["account_support"] = support[strings.ToLower(mi.ID)]
		}
		// 限免：让面板能直接标出来（credit_rate 已经是 0，这里补文案/原倍率）。
		if mi.BillingStatus != "" {
			entry["billing_status"] = mi.BillingStatus
			entry["free_note"] = mi.FreeNote
			entry["base_credits"] = mi.BaseCredits
		}
		if mi.Reasoning {
			entry["capability"] = "reasoning_model"
		}
		avail, note := sophnet.ModelAvailable(mi.Category, mi.ID)
		entry["available"] = avail
		if avail {
			entry["status"] = "available"
		} else {
			entry["status"] = "unavailable"
			entry["status_note"] = note
		}
		if mi.Category == "image" {
			entry["capability"] = "image_generation"
		}
		if mi.Category == "video" {
			entry["capability"] = "video_generation"
		}
		var factor float64
		if _, err := fmt.Sscanf(mi.Credits, "x%g", &factor); err == nil {
			entry["credit_rate"] = factor
		}
		out = append(out, entry)
	}
	// 生图模型同样要出现在面板「模型」页：目录没有同名 AIGC 条目时才补一条。
	hasImage := false
	for _, mi := range catalog {
		if strings.EqualFold(mi.ID, sophnet.ImageModelSeedream) {
			hasImage = true
			break
		}
	}
	if !hasImage {
		out = append(out, map[string]any{
			"id":             sophnet.ImageModelSeedream,
			"name":           "生图（SophNet Image）",
			"object":         "model",
			"function":       "sophnet",
			"category":       "image",
			"capability":     "image_generation",
			"available":      true,
			"status":         "available",
			"supports_image": false,
			"credits":        "x1.0",
		})
	}
	if scfg.effectiveEnabled() {
		out = append(out, h.sophteamPanelModelEntries()...)
	}
	return out
}

func (h *Handler) models(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"object": "list",
		"data":   h.modelList(),
	})
}

// setModelInBody 把出站 model 定成规范 id（其余字段原样保留）。
func setModelInBody(body []byte, modelID string) []byte {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return body
	}
	obj["model"] = modelID
	raw, err := json.Marshal(obj)
	if err != nil {
		return body
	}
	return raw
}

// minOutputTokens 是出站 max_tokens 的下限：reasoning token 也算在 max_tokens 里，
// 客户端给 32/64 这种小额度时思考会把预算吃光、正文回空且 finish_reason=length
// （2026-10-21 实测 20 个模型里 10 个这样），看着像「模型坏了」。
// 只能统一抬，不能按目录的 reasoning 标记分档——sensenova / glm-5-3-flash 标 false 照样烧。
// shortcut: 非思考模型也会被多给额度，要按模型分档再收紧。
const minOutputTokens = 512

// liftMaxTokens 把过小的输出额度抬到 minOutputTokens（三种协议的字段名都认）。
func liftMaxTokens(body []byte) []byte {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return body
	}
	if !liftMaxTokensMap(obj) {
		return body
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return body
	}
	return raw
}

// liftMaxTokensMap 是 liftMaxTokens 的「已解析」版本，返回是否改动。
func liftMaxTokensMap(obj map[string]any) bool {
	changed := false
	for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		if v, ok := obj[k].(float64); ok && v > 0 && v < minOutputTokens {
			obj[k] = minOutputTokens
			changed = true
		}
	}
	return changed
}

// prepareChatBody 一次解析完成 model / extra_body.thinking / max_tokens 三处改写。
//
// 此前 setModelInBody + applyThinking + liftMaxTokens 各自 parse+marshal 一遍；
// 100k+ token 的请求体 3MB 左右，实测单次 unmarshal ~17ms、marshal ~22ms，
// 合并后省掉约 40~60ms 的网关侧首字开销。
func prepareChatBody(body []byte, modelID string) []byte {
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil {
		return setModelInBody(body, modelID)
	}
	obj["model"] = modelID
	// 思考开关不做改写：SophNet 原生支持 reasoning_effort / enable_thinking / thinking，
	// 客户端写了什么就原样透传（不做 extra_body.thinking 之类的注入改写）。
	liftMaxTokensMap(obj)
	// 流式请求若没指定 stream_options.include_usage，补上 true：让上游在最后一帧带
	// usage（SophNet 是 OpenAI 兼容，按标准口径）。否则流式请求的 token 用量记 0。
	if st, _ := obj["stream"].(bool); st {
		if so, ok := obj["stream_options"].(map[string]any); ok {
			if _, has := so["include_usage"]; !has {
				so["include_usage"] = true
			}
		} else if obj["stream_options"] == nil {
			obj["stream_options"] = map[string]any{"include_usage": true}
		}
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return body
	}
	return raw
}

// chatRequest 是入站体的窥探结构（只取路由需要的字段，其余由上游客户端自己解析）。
type chatRequest struct {
	Stream bool   `json:"stream"`
	Model  string `json:"model"`
	// Tools 只为数一下声明了几把工具（观测面），内容不解析、不进日志。
	Tools []json.RawMessage `json:"tools"`
}

func (h *Handler) chatCompletions(w http.ResponseWriter, r *http.Request) {
	body, err := readCappedBody(r)
	if errors.Is(err, errBodyTooLarge) {
		writeOpenAIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds 8MB limit")
		return
	}
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "read body: "+err.Error())
		return
	}
	var peek chatRequest
	_ = json.Unmarshal(body, &peek)
	// 声明数在开轮转之前定下来：换号重试沿用同一份入站 body，声明数不会变。
	if tr := traceFrom(r); tr != nil {
		tr.ToolsDeclared = len(peek.Tools)
	}

	// Sophteam Team 桥路由：只影响 sophteam/* 模型；普通模型路径完全不变。
	// （model 为空/auto 时先落默认模型；仅 Team 模式下空/auto 且默认不是 Team 模型时落默认 Team 模型。）
	rawModel := strings.TrimSpace(peek.Model)
	effModel := rawModel
	if rawModel == "" || strings.EqualFold(rawModel, "auto") {
		effModel = h.runtime().DefaultModel
		if h.sophteamOnlyMode() && !isSophteamModel(effModel) {
			effModel = defaultSophteamModel().ID
		}
	}
	if isSophteamModel(effModel) {
		if !h.sophteamEnabled() {
			if tr := traceFrom(r); tr != nil {
				tr.Model = effModel
			}
			writeOpenAIError(w, http.StatusBadRequest, "sophteam_disabled",
				"Sophteam Team 桥未启用：请在面板「系统设置 → Sophteam Team 桥」开启 sophteam.enabled")
			return
		}
		if def, ok := resolveSophteamModel(effModel); ok {
			h.sophteamChat(w, r, body, peek, def)
			return
		}
	}
	if h.sophteamOnlyMode() {
		if tr := traceFrom(r); tr != nil {
			tr.Model = effModel
		}
		writeOpenAIError(w, http.StatusServiceUnavailable, "sophteam_only_mode",
			"当前为仅 Team 桥模式（sophteam.only_mode=true），只接受 sophteam/* 模型；普通模型已停用")
		return
	}

	// 地区前缀（[realm:]model）在这里剥掉：后面 mapModel / 出站 body / 台账都用裸名。
	realm, bareModel := resolveModel(peek.Model)
	// 请求记录 = 最终地区 + 客户端要的名字（-max 后缀下面会被剥掉，先留一份）。realm 要等
	// 两次兜底才定死，所以闭包复写：mapModel 报 400 提前返回时也要带上名字。
	shownModel := bareModel
	setTraceModel := func() {
		if tr := traceFrom(r); tr != nil {
			tr.Model = realm + ":" + shownModel
		}
	}
	prefixed := bareModel != peek.Model
	if !prefixed {
		// 裸名：按模型表里该名字的归属地区兜底（表里没有 = 国内版，老客户端零回归）。
		if r := h.modelRealm(strings.TrimSpace(bareModel)); r != "" {
			realm = r
		}
	}

	// 会话键必须在改写提示词之前取：改写会动 messages，之后取会让键漂移。
	sessKey := session.ExtractKey(body)

	bareModel = strings.TrimSpace(bareModel)

	configName, err := h.mapModel(bareModel, realm)
	if err != nil {
		setTraceModel()
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	// 裸名经别名落到别的地区（如 Gemini-3.1-Pro-Preview → gemini-3.1-pro）：地区以模型为准，
	// 否则会拿国内号去接国际模型。带前缀的请求_prefix 权威，不动。
	if !prefixed {
		if r := h.modelRealm(configName); r != "" {
			realm = r
		}
	}

	// 台账用**解析后的**上游模型名（config_name）：客户端可能发 cn:glm-5.2 或别名，
	// 按入站原样分桶会把同一个模型在面板上拆成多行，别名还查不到单价（费用显示 —）。
	// 请求记录（tr.Model）记 realm + 客户端裸名 —— 面板上直接看得出这次走的是国内还是国际，
	// 两边口径不同是故意的。
	setTraceModel()
	peek.Model = configName
	// 候选模型顺序：开启 -highspeed 优先时 [变体, 基础模型]，否则只有基础模型。
	// 选号时按账号能力挑（支持变体的账号用变体，其余用基础模型）。
	preferModels := h.preferModels(configName)

	// 池里没有任何带 API Key 的账号 → 推理必然失败（SophNet 推理只认 scak- Key），
	// 直接给清楚的 503，避免逐个账号打上游 401 再把它们记成失效。
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key",
			"no account with API Key: 请打开面板「账号与Key」页，在账号详情里创建 Key 或粘贴绑定已有的完整 Key（也会写入 accounts/<uid>.json 的 api_key）")
		return
	}

	body = h.applyPrompt(body)
	// 一次解析完成 model / 思考开关 / max_tokens 下限：
	// `reasoning_effort` 在上游是空转参数（实测对 reasoning_tokens 无影响），
	// 真正生效的是 extra_body.thinking；思考 token 也算在 max_tokens 里，
	// 小额度会让正文回空。三条协议（chat/messages/responses）最后都汇到这里。
	// 每个候选模型预生成一份出站 body（最多 2 份），按所选账号的模型直接取用。
	bodies := make(map[string][]byte, len(preferModels))
	for _, m := range preferModels {
		bodies[m] = prepareChatBody(body, m)
	}

	tried := map[string]bool{}
	var lastErr error
	variantFails := 0
	for attempt := 0; ; attempt++ {
		if r.Context().Err() != nil {
			return
		}
		// 预算由上一次失败类型决定：首次用基础预算；上游繁忙类失败后放宽（MaxRotate+BusyRotate）。
		// 但「账号级灾难」（额度不足 → 硬冷却 / 凭证失效）后，只要池里还有别的可用号就继续轮转：
		// 优先消耗账号要逐个耗到冷却为止，不能被固定预算截断。
		if attempt >= h.retryBudget(lastErr) && !(lastErr != nil && perAccountCatastrophic(lastErr) && hasUntriedHealthy(h.cfg.Pool, tried, realm)) {
			break
		}
		// 按地区 + 模型能力选号：国际版模型只有国际号能做；有 highspeed 变体时优先能服务变体的账号。
		acct, chosenModel, release := h.acquireAccountForModels(r.Context(), tried, sessKey, realm, preferModels)
		if acct == nil {
			break
		}
		tried[acct.UID] = true
		if chosenModel == "" {
			chosenModel = configName
		}
		attemptBody := bodies[chosenModel]
		if attemptBody == nil {
			attemptBody = bodies[configName]
			chosenModel = configName
		}
		peek.Model = chosenModel
		// defer 而不是顺序调用：attempt 内任何 panic（上游客户端、续写器）都会跳过顺序
		// 调用，把这一号的在途名额永久漏掉；闭包让每个号各 defer 一次。
		var done bool
		var err error
		// 排队（10605 / isQueued）不是失败，也不该换号：它是模型侧的窗口。按上游建议的
		// 时长等一会儿，对**同一账号**重发同一请求（最多 2 次）；客户端断开就不再白打。
		for retry := 0; ; retry++ {
			// 上一次 attempt 结束时已经 release（见下方 defer）；重试前必须重新占到
			// 同一个号的在途名额，否则「acquire 一次、release 多次」会让并发上限失效。
			// 抢不到（别的请求占了/账号被冷却）就交给外层换号。
			if retry > 0 {
				if _, ok := h.cfg.Pool.AcquireIfHealthy(acct.UID); !ok {
					break
				}
			}
			if r.Context().Err() != nil {
				release() // 名额已占，客户端已断开：必须还回去
				return
			}
			func() {
				defer release()
				attemptPeek := peek
				attemptPeek.Model = chosenModel
				done, err = h.attempt(r.Context(), w, acct, attemptBody, attemptPeek, sessKey, traceFrom(r))
			}()
			if done || err == nil || !isQueueError(err) || queueHopeless(err) || retry >= 2 {
				break
			}
			delay := queueDelay(err)
			log.Printf("排队 %s：模型 %s 暂不可服务，%s 后重发（第 %d/2 次）", acct.UID, chosenModel, delay, retry+1)
			select {
			case <-r.Context().Done():
				return
			case <-time.After(delay):
			}
		}
		if done {
			return
		}
		if err != nil {
			// 模型级错误：该账号不支持所请求的模型 → 记能力负反馈（下次不再选它），
			// 若是 highspeed 变体连续失败则回落基础模型；都不是账号故障，不罚号。
			if modelUnsupported(err) {
				if h.cfg.Pool.NoteModelUnsupported(acct.UID, chosenModel) {
					_ = h.cfg.Pool.SaveModels()
				}
				if chosenModel != configName {
					variantFails++
					if variantFails >= 2 {
						preferModels = []string{configName}
					}
				}
			}
			// 不再对 4xx/业务错误 fail-fast：一律换号重试（预算由错误类型决定）。
			// 换号前短退避，避免并发请求同步撞上游；客户端断开则立即停止。
			lastErr = err
			if !retryable(err) {
				break
			}
			if attempt+1 >= h.retryBudget(err) {
				break
			}
			if !h.retryBackoff(r.Context(), attempt) {
				return
			}
		}
	}
	// 排队耗尽保留专用文案；其余情况把最后一次上游错误如实回给调用方
	// （保留上游状态码与原文，不再一律伪装成 503「所有账号不可用」）。
	if lastErr != nil && isQueueError(lastErr) {
		msg := "上游模型排队中（" + peek.Model + "）：已按上游建议重试 2 次仍排不上，请稍后再发"
		if queueHopeless(lastErr) {
			msg = "上游当前对该模型不可服务（" + peek.Model + "，serviceAvailable=false）：这是上游容量/套餐侧状态，与账号无关，请稍后再发或换模型"
		}
		writeOpenAIError(w, http.StatusServiceUnavailable, "sophnet_model_busy", msg)
		return
	}
	writeFinalUpstreamError(w, lastErr)
}

// isQueueError 判断是不是「上游排队」：这既不罚号，也不该立刻回错。
func isQueueError(err error) bool {
	// 排队有两种落点：HTTP 403 直接拒（*Error），或 200 信封里 statusCodeValue=403（*StreamError）。
	var ue *sophnet.Error
	if errors.As(err, &ue) && ue.Kind == sophnet.ErrBusy {
		return true
	}
	var se *sophnet.StreamError
	return errors.As(err, &se) && se.Kind() == sophnet.ErrBusy
}

// queueHopeless 上游明说 serviceAvailable:false 时不再等：等满建议时长也排不上。
func queueHopeless(err error) bool {
	var ue *sophnet.Error
	if errors.As(err, &ue) && ue.ServiceUnavailable {
		return true
	}
	var se *sophnet.StreamError
	return errors.As(err, &se) && se.ServiceUnavailable
}

// queueDelay 跟随上游建议的重试间隔（retryAfterSeconds / waitTime），缺省 15 秒，
// 上限 30 秒——等得比上游建议更久只会把首字等待拖长。
func queueDelay(err error) time.Duration {
	secs := int64(15)
	var ue *sophnet.Error
	if errors.As(err, &ue) {
		if ue.Throttled {
			// 网关限流：等多久由全局闸门决定（1~10s 指数），这里只留 1s
			// 让出 CPU；按模型排队的 15s 等会把批量限流拖成分钟级。
			secs = 1
		} else if ue.RetryAfterSecs > 0 {
			secs = ue.RetryAfterSecs
		}
	}
	var se *sophnet.StreamError
	if errors.As(err, &se) && se.RetryAfterSecs > 0 {
		secs = se.RetryAfterSecs
	}
	if secs > 30 {
		secs = 30
	}
	return time.Duration(secs) * time.Second
}

// acquireMu 保证「粘性命中 → 选号」对池状态视图一致；只包住选号临界区，不覆盖等待空位的循环。
var acquireMu sync.Mutex

// acquireAccount 挑一个账号并占用在途名额（不看模型能力；非对话接口沿用）。
func (h *Handler) acquireAccount(ctx context.Context, tried map[string]bool, sessKey, realm string) (*auth.Auth, func()) {
	acct, _, release := h.acquireAccountForModels(ctx, tried, sessKey, realm, nil)
	return acct, release
}

// acquireAccountForModels 挑一个账号并占用在途名额：会话粘性命中优先，否则按权重挑。
//
// 返回的 release 必须在这次尝试结束（无论成败）后调用一次——在途名额泄漏会把账号
// 慢慢挤出池（达到 max_in_flight 后不再可选）。
// prefer 非空时按模型能力选号，并返回该账号应使用的模型名。
func (h *Handler) acquireAccountForModels(ctx context.Context, tried map[string]bool, sessKey, realm string, prefer []string) (*auth.Auth, string, func()) {
	// 池子只是被占满（还有可等的号）时短暂等空位，而不是立刻 503；
	// 池子真空了（全部冷却/禁用）或本轮已试过账号，则立即返回。
	deadline := time.Now().Add(poolCapacityWait)
	for {
		if a, model, done := h.tryAcquire(tried, sessKey, realm, prefer); done {
			uid := a.UID
			return a, model, func() { h.cfg.Pool.Release(uid) }
		}
		if len(tried) > 0 || !h.hasWaitableHealthy(tried, realm, prefer) || !time.Now().Before(deadline) {
			return nil, "", func() {}
		}
		select {
		case <-ctx.Done():
			return nil, "", func() {}
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// hasWaitableHealthy 池里是否还有没试过、此刻 healthy 的账号（可能只是暂时在途满，值得等一个空位）。
// 只看 healthy，不看在途：调用方正是要等空位。按 tried（和 realm/模型能力）过滤，避免等一个这一轮不能用的号。
func (h *Handler) hasWaitableHealthy(tried map[string]bool, realm string, prefer []string) bool {
	return hasUntriedHealthyFor(h.cfg.Pool, tried, realm, prefer)
}

// hasUntriedHealthy 池里是否还有没试过、此刻可用（未冷却/禁用）的账号；realm 非空时只看该地区。
func hasUntriedHealthy(p *pool.Pool, tried map[string]bool, realm string) bool {
	return hasUntriedHealthyFor(p, tried, realm, nil)
}

// hasUntriedHealthyFor 同 hasUntriedHealthy，另按模型能力过滤（已知不支持 prefer 全部模型的不算）。
func hasUntriedHealthyFor(p *pool.Pool, tried map[string]bool, realm string, prefer []string) bool {
	for _, st := range p.List() {
		if tried[st.UID] || st.Disabled || st.Cooling {
			continue
		}
		if !p.AccountSelectable(st.UID) {
			continue
		}
		if realm != "" {
			if a := p.AuthByUID(st.UID); a == nil || a.Realm() != realm {
				continue
			}
		}
		if len(prefer) > 0 && !p.AccountCanServe(st.UID, prefer) {
			continue
		}
		return true
	}
	return false
}

// tryAcquire 单次选号尝试：会话粘性命中优先，否则按池子权重挑（原子占用在途名额）。
// 优先消耗账号可用时，粘性到普通账号的旧绑定作废，保证优先账号先把额度用完。
func (h *Handler) tryAcquire(tried map[string]bool, sessKey, realm string, prefer []string) (*auth.Auth, string, bool) {
	acquireMu.Lock()
	defer acquireMu.Unlock()
	prior := h.cfg.Pool.HasAvailablePriorityFor(tried, realm, prefer)
	if sessKey != "" && h.cfg.Session != nil {
		if uid, ok := h.cfg.Session.Resolve(sessKey); ok && !tried[uid] && !(prior && !h.cfg.Pool.IsPriority(uid)) {
			// 余额保护：粘住的号已知余额 <=0 时不能照用（会必吃 402）→ 落到下面的解绑重选。
			if h.cfg.Pool.AccountSelectable(uid) && h.cfg.Pool.AccountCanServe(uid, prefer) {
				if a, ok := h.cfg.Pool.AcquireIfHealthy(uid); ok {
					if realm == "" || a.Realm() == realm {
						return a, h.cfg.Pool.PreferredModel(uid, prefer), true
					}
					// 粘住的号地区不符（换模型/换地区了）→ 还回在途名额再解绑，别白占着。
					h.cfg.Pool.Release(uid)
				}
			}
			// 粘住的号不可用（冷却/禁用/在途满/地区不符/不支持该模型/已知余额<=0）或优先账号可用但粘的是普通号 → 解绑，重新分配。
			h.cfg.Session.Unbind(sessKey)
		}
	}
	a, model, ok := h.cfg.Pool.PickAcquireExcludingRealmForModels(tried, realm, prefer)
	return a, model, ok
}

// poolCapacityWait 是「号池被占满」时等待空位的最长时间。真没号（全冷却/禁用）
// 不会等，直接 503；这里的等待只吸收瞬时并发尖峰。
const poolCapacityWait = 5 * time.Second

// attempt 对一个账号跑一次完整尝试：预刷新 token → 出站 → 分类记账 → 写响应。
//
// done=true 表示响应已写给客户端，调用方必须停止轮转；err 非 nil 表示这次尝试失败、
// 可以换下一个号（错误只用于最终 503 的说明文案）。
func (h *Handler) attempt(ctx context.Context, w http.ResponseWriter, acct *auth.Auth, body []byte, peek chatRequest, sessKey string, tr *reqTrace) (done bool, err error) {
	// 请求记录归属：按最后一次尝试的账号记（成功时即实际服务号），并累加尝试次数；
	// 不能只在首个账号上记一次——轮转成功后记录会一直挂着已失败/已冷却的号。
	tr.noteAttempt(acct)
	defer func() {
		tr.finishAttempt(err)
	}()
	refreshed, err := h.cfg.Upstream.RefreshTokenIfNeeded(acct, h.cfg.RefreshSkew)
	if err != nil {
		var ue *sophnet.Error
		if errors.As(err, &ue) && ue.Kind == sophnet.ErrSessionDead {
			// 一次 401 不杀号：连续 NoteSessionDead 达阈值才禁用（阈值见 pool）。
			h.cfg.Pool.NoteSessionDead(acct.UID)
		} else {
			// token 刷新失败不是一次对话调用，不计用量；但账号本身有问题，按罚号记一次。
			h.cfg.Pool.NoteError(acct.UID)
		}
		return false, err
	}
	if refreshed {
		if err := acct.SaveAtomic(); err != nil {
			// refreshToken 每次换票都**轮换**：新值只有落盘成功才算真到手。写失败就只留在
			// 内存里，重启后拿旧 token 去换 → 上游判失效 → 账号被自动禁用，日志里查不到原因。
			log.Printf("token 落盘失败 uid=%s（重启后需重新登录该账号）: %v", acct.UID, err)
		}
		// 刷新成功 = 号还活着，清连续失效计数（没有真刷新就不清，否则每请求清零，
		// 连续计数永远到不了禁用阈值）。
		h.cfg.Pool.ClearSessionDead(acct.UID)
	}

	// SophNet 推理要账号 API Key（scak-）：没配 Key 就别打上游（只会 401 并把号记成失效）。
	if acct.APIKeyValue() == "" {
		// 选号已优先选带 Key 的账号；走到这里说明所有候选都没 Key（或只在 held-key 账号间轮转）。
		return false, &sophnet.Error{Kind: sophnet.ErrNone, Status: 503,
			Msg: "该账号没有 API Key（scak-）：请在面板「账号与Key」页账号详情里创建 Key（可能需二次验证）或粘贴绑定已有完整 Key"}
	}
	attemptStart := time.Now()
	// 标题带本请求的 rid：上游把它写进扣费流水（「任务消耗 · req-xxxx」），
	// 面板据此把真实扣分对回这一行（sophnet.RecentBills → panel.reconcileCredits）。
	turnTitle := ""
	if tr != nil {
		turnTitle = tr.ID
	}
	rc, status, respBody, terr := h.cfg.Upstream.ChatStreamCtx(ctx, acct, body, turnTitle)
	if terr != nil {
		// 出站失败也要分类：排队/额度不是账号故障，无脑 NoteError 会把好号推进熔断
		// （实测：上游一整天 p3 排队，账号被自己的排队记成 breaker）。
		h.noteUsage(acct.UID, peek.Model, attemptStart, false, nil, tr)
		kind := sophnet.ErrServer
		var retryAfter int64
		var ue *sophnet.Error
		if errors.As(terr, &ue) {
			kind, retryAfter = ue.Kind, ue.RetryAfterSecs
		}
		h.noteFailure(acct.UID, kind, retryAfter)
		return false, terr
	}
	if status >= 400 {
		kind := sophnet.Classify(status, string(respBody))
		h.noteUsage(acct.UID, peek.Model, attemptStart, false, nil, tr)
		h.noteFailure(acct.UID, kind, 0)
		return false, &sophnet.Error{Kind: kind, Status: status, Msg: string(respBody)}
	}
	// ChatStream 返回时首帧已经可用（SSE 会先 peek 一帧判错）：
	//   TTFBMs   从入站开始，含选号/排队/闸门/重试（客户端感知）；
	//   UpTTFBMs 只算本次上游连接→首帧（网关开销 = 两者差值）。
	// 同时把上游延迟喂给池子的账号 EWMA，供新会话选号避开持续慢的账号。
	upTTFB := time.Since(attemptStart).Milliseconds()
	if tr != nil {
		if tr.TTFBMs == 0 {
			tr.TTFBMs = time.Since(tr.Start).Milliseconds()
		}
		if tr.UpTTFBMs == 0 {
			tr.UpTTFBMs = upTTFB
		}
	}
	if peek.Stream {
		h.cfg.Pool.NoteSuccess(acct.UID)
		// 流内业务错误（额度/限流/会话失效/排队）→ 记进账号状态，错误信息注入 SSE。
		streamErr := false
		stat := &sophnet.StreamStat{}
		usg, serr := sophnet.StreamWithError(w, rc, func(se *sophnet.StreamError) {
			streamErr = true
			h.handleStreamError(acct.UID, se)
		}, peek.Model, stat)
		rc.Close()
		if tr != nil {
			tr.ToolCalls = stat.ToolCalls
		}
		// serr 非 nil 只可能是「一个字节都没写给客户端」的失败（空流 / 首帧就是错误信封）：
		// 此时响应还没提交，必须交回调用方换号或如实回错误体——早先这里只处理空流，
		// 首帧错误的流会 return true 变成空 200（客户端收到的是一段没有内容的回复）。
		if serr != nil {
			h.noteUsage(acct.UID, peek.Model, attemptStart, false, nil, tr)
			return false, serr
		}
		// 流内 error 事件走 onErr 回调后 serr 仍是 nil，所以成败要看**两处**：返回的 err
		// 与回调有没有触发过。不看回调会把 1005 记成成功；反过来拿「有没有 token_usage」
		// 当判据又会把「正文完整但没给 usage」的回复记成失败并解绑会话粘性。
		ok := serr == nil && !streamErr
		h.noteUsage(acct.UID, peek.Model, attemptStart, ok, usg, tr)
		if ok {
			if h.cfg.Pool.NoteModelSupported(acct.UID, peek.Model) {
				_ = h.cfg.Pool.SaveModels()
			}
			h.bindSession(sessKey, acct.UID)
		} else if sessKey != "" && h.cfg.Session != nil {
			h.cfg.Session.Unbind(sessKey)
		}
		return true, nil
	}

	resp, err := sophnet.Aggregate(rc, peek.Model)
	rc.Close() // 已完全消费，立即释放上游连接（防轮转 continue 泄漏 body）
	if err != nil {
		var se *sophnet.StreamError
		if errors.As(err, &se) {
			// 流内错误与 HTTP 级错误走同一张分类表（noteFailure），避免两处口径漂移。
			h.noteUsage(acct.UID, peek.Model, attemptStart, false, nil, tr)
			h.noteFailure(acct.UID, se.Kind(), se.RetryAfterSecs)
			return false, err
		}
		if errors.Is(err, sophnet.ErrEmptyStream) {
			// 同上：空转可换号重试，但不算账号故障（不 NoteError）。
			h.noteUsage(acct.UID, peek.Model, attemptStart, false, nil, tr)
			return false, err
		}
		h.noteUsage(acct.UID, peek.Model, attemptStart, false, nil, tr)
		writeOpenAIError(w, http.StatusBadGateway, "upstream_parse", err.Error())
		return true, err
	}
	h.cfg.Pool.NoteSuccess(acct.UID)
	if h.cfg.Pool.NoteModelSupported(acct.UID, peek.Model) {
		_ = h.cfg.Pool.SaveModels()
	}
	if tr != nil {
		tr.ToolCalls = toolCallCount(resp)
	}
	h.noteUsage(acct.UID, peek.Model, attemptStart, true, usageOf(resp), tr)
	h.bindSession(sessKey, acct.UID)
	writeJSON(w, http.StatusOK, resp)
	return true, nil
}

// noteFailure 按错误类型记账（HTTP 级与流内错误共用这一张表）：
//   - 额度不足 → 计划硬冷却（阶梯递增，1m 起）；
//   - 429 限流 → 软冷却；
//   - 401 session 失效 → 连续达阈值才禁用；
//   - 5xx / 网关超时 / 排队 / 模型/参数问题 → 不罚号（换号重试由主循环负责）；
//   - 其余 4xx → 不罚号；未归类错误 → 降权计数。
func (h *Handler) noteFailure(uid string, kind sophnet.ErrKind, retryAfterSecs int64) {
	switch kind {
	case sophnet.ErrNone:
		// no-op
	case sophnet.ErrClient:
		// 调用方 4xx（参数/未识别的业务码，11101 这类）与账号无关：只换号重试、不罚号，
		// 预算耗尽后把上游状态码如实回给调用方。
		// no-op
	case sophnet.ErrPlanLimit:
		h.cfg.Pool.CooldownPlan(uid)
	case sophnet.ErrSoftRate:
		h.cfg.Pool.CooldownSoft(uid, "429 rate limit", time.Duration(retryAfterSecs)*time.Second)
	case sophnet.ErrSessionDead:
		h.cfg.Pool.NoteSessionDead(uid)
	case sophnet.ErrAccountDead:
		// 账号级失效（422 API Key 已被禁用 / 当前组织已被停用）：该号已彻底不可用，
		// 直接禁用并写明原因，避免之后每次请求还选中它（原行为当 ErrClient 不罚号，
		// 死号被反复选中，每次吃 422 再消耗重试预算）。
		h.cfg.Pool.Disable(uid, "上游 422：API Key/组织已被停用")
	case sophnet.ErrServer:
		// 上游 5xx 是服务端/模型侧故障（实测 503 毫秒级返回、同一账号随后照常成功），
		// 与账号健康无关。罚号只会把整池推向熔断——上游抖一轮，面板所有号一起「冷却」，
		// 而真正的恢复手段（换号重试）本来就在主循环里。只记日志，不记账。
		_ = uid
	case sophnet.ErrBusy:
		// 排队/资源受限是模型侧的窗口，与账号健康无关：罚号只会把好号推向熔断。
		// no-op
	case sophnet.ErrGateway:
		// 网关超时/首字节超时：与账号健康无关，不罚号，仍按基础预算换号。
		// no-op
	case sophnet.ErrReasoningLoop:
		// 思考链复读是模型侧问题，换号也未必更好；不罚号，客户端自己决定要不要重试。
		// no-op
	case sophnet.ErrModelUnsupported:
		// 该账号不支持所请求的模型：模型级/账号授权问题，不是账号故障。不罚号；
		// 能力负反馈在 chatCompletions 主循环里记（换号或回落基础模型）。
		// no-op
	default:
		h.cfg.Pool.NoteDegrade(uid)
	}
}

// bindSession 会话粘性绑定：只有真的产出回复才绑，失败继续留在池里轮换。
func (h *Handler) bindSession(sessKey, uid string) {
	if sessKey != "" && h.cfg.Session != nil {
		h.cfg.Session.Bind(sessKey, uid)
	}
}

// handleStreamError 流式响应中的上游业务错误 → pool 状态机。
//
// 与 HTTP 级错误同一张分类表：Kind() 现在能区分「模型/参数问题」（ErrNone，不记账）
// 与「限流/会话失效/服务端」，所以不再需要"一律按罚号计数"的粗口径。
func (h *Handler) handleStreamError(uid string, se *sophnet.StreamError) {
	h.noteFailure(uid, se.Kind(), se.RetryAfterSecs)
}

// noteUsage 把一次出站尝试记进用量台账。
//
// 失败尝试也要记（请求数与失败数）——重试放大正是靠这一列才在面板里看得见；
// 但「刷新 token 失败」不记：那不是一次对话调用，记进去只会让用量虚高。
// ok 以「上游是否给了 usage」为准：流内 error 事件（如 1005）响应体正常写完、
// 函数返回 nil，只有 token_usage 才证明这次真的产出了回复。
func (h *Handler) noteUsage(uid, model string, started time.Time, ok bool, upstreamUsage map[string]any, tr *reqTrace) {
	// 延迟下界 1ms：本地极快响应算 TPS 时不能除以 0。
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs < 1 {
		latencyMs = 1
	}
	d := usage.Delta{LatencyMs: latencyMs, HasLatency: true}
	if pt, has := numField(upstreamUsage, "prompt_tokens"); has {
		d.PromptTokens, d.HasPromptTokens = pt, true
	}
	if ct, has := numField(upstreamUsage, "completion_tokens"); has {
		d.CompletionTokens, d.HasCompletion = ct, true
		if ct > 0 {
			d.TokensPerSecond, d.HasTPS = float64(ct)*1000/float64(latencyMs), true
		}
	}
	if tt, has := numField(upstreamUsage, "total_tokens"); has {
		d.TotalTokens, d.HasTotal = tt, true
	}
	// 缓存命中：上游（OpenAI 方言）把命中量放在
	// usage.prompt_tokens_details.cached_tokens；SOLO 的 token_usage 用
	// cache_read_input_tokens。两种都认，先看嵌套字段。
	// 上游没报就是没有缓存信息（不是 0% 命中），HasCacheHit 保持 false。
	if details, ok := upstreamUsage["prompt_tokens_details"].(map[string]any); ok {
		if ch, has := numField(details, "cached_tokens"); has {
			d.CacheHitTokens, d.HasCacheHit = ch, true
		}
	}
	if !d.HasCacheHit {
		if ch, has := numField(upstreamUsage, "cache_read_input_tokens"); has {
			d.CacheHitTokens, d.HasCacheHit = ch, true
		}
	}
	// 请求记录（面板「请求记录」页）与用量台账吃同一个 Delta：token/费用/缓存命中
	// 在这里一次性带上，避免两处各算一遍再对不上。失败尝试同样带 token（上游有时在错误
	// 响应里也回了 usage），费用由单价估算——和台账的「≈」是同一套口径。
	//
	// 先喂请求记录、再写台账：台账 recorder 为 nil（未接用量）时请求记录仍要有 token，
	// 否则这两件事被隐式绑在一起——「没用量台账」会顺带让运行日志的请求行也变成 tok=-。
	tr.addUsage(model, d)
	if h.cfg.Usage == nil {
		return
	}
	h.cfg.Usage.Add(time.Now(), uid, model, d, ok)
}

// usageOf 取聚合响应里的 usage（上游没给时为 nil，不伪造）。
func usageOf(resp map[string]any) map[string]any {
	m, _ := resp["usage"].(map[string]any)
	return m
}

// toolCallCount 数聚合响应里的工具调用个数（观测面）。只计数，不解析名字与参数。
// Aggregate 组包用 []map[string]any、直解上游 JSON 是 []any —— 两种都得认，只认一种会恒记 0。
func toolCallCount(resp map[string]any) int {
	choices, _ := resp["choices"].([]any)
	if len(choices) == 0 {
		return 0
	}
	ch, _ := choices[0].(map[string]any)
	msg, _ := ch["message"].(map[string]any)
	if tcs, ok := msg["tool_calls"].([]map[string]any); ok {
		return len(tcs)
	}
	tcs, _ := msg["tool_calls"].([]any)
	return len(tcs)
}

// numField 读 usage 里的整数字段：JSON 解出来是 float64，探针/测试里可能是 int。
func numField(m map[string]any, key string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v), true
	case int:
		return int64(v), true
	case int64:
		return v, true
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n, true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeOpenAIError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    "api_error",
			"code":    code,
		},
	})
}
