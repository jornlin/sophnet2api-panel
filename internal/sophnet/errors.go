// errors.go SophNet 错误分类与归类：pool 据此决定冷却时长。
package sophnet

import (
	"errors"
	"fmt"
	"strings"
)

// ErrKind 错误分类，pool 据此决定冷却时长。
type ErrKind int

const (
	ErrNone             ErrKind = iota // 与账号无关（模型/参数/业务码）
	ErrPlanLimit                       // 额度不足 → 计划硬冷却
	ErrSoftRate                        // 限流 → 软冷却
	ErrSessionDead                     // 登录态/Key 失效 → 连续达阈值才禁用
	ErrNotFound                        // 404 → 短冷却
	ErrServer                          // 5xx → 熔断计数
	ErrClient                          // 其余 4xx → 换号重试、不罚号（基础预算）
	ErrBusy                            // 上游排队 → 同号等待重发 + 换号不罚号
	ErrReasoningLoop                   // 思考链复读（模型侧问题）→ 中断且不罚号
	ErrGateway                         // 502/504 网关超时 → 不罚号（基础预算换号）
	ErrModelUnsupported                // 该账号不支持所请求的模型 → 换号/回落，不罚号
	ErrAccountDead                     // 账号级失效（422 API Key已被禁用 / 当前组织已被停用 等）→ 立即禁用该账号 + 换号
)

// String 供日志与面板展示。
func (k ErrKind) String() string {
	switch k {
	case ErrPlanLimit:
		return "plan_limit"
	case ErrSoftRate:
		return "soft_rate"
	case ErrSessionDead:
		return "session_dead"
	case ErrNotFound:
		return "not_found"
	case ErrServer:
		return "server"
	case ErrClient:
		return "client"
	case ErrBusy:
		return "busy"
	case ErrReasoningLoop:
		return "reasoning_loop"
	case ErrGateway:
		return "gateway"
	case ErrModelUnsupported:
		return "model_unsupported"
	case ErrAccountDead:
		return "account_dead"
	default:
		return "none"
	}
}

// Error 带分类的上游错误。
type Error struct {
	Kind           ErrKind
	Status         int
	Msg            string
	Busy           bool
	RetryAfterSecs int64
	// ServiceUnavailable = 排队体里 serviceAvailable:false：等也没用，立刻回错。
	ServiceUnavailable bool
	// Throttled = 网关频率/风控拒绝（不是模型排队）。
	Throttled bool
}

func (e *Error) Error() string {
	if e.Status == 0 {
		return e.Msg
	}
	return fmt.Sprintf("upstream %s (http %d): %s", e.Kind, e.Status, e.Msg)
}

// BusinessError 是 HTTP 成功但上游业务拒绝（status != 0）。
type BusinessError struct {
	Code    int
	Message string
}

func (e *BusinessError) Error() string { return e.Message }

// ErrEmptyStream 上游一个字都没吐（可换号重试，但不罚号）。
var ErrEmptyStream = errors.New("上游返回空流")

// quotaSignal 文案里是否确实在说额度/余额不足。
func quotaSignal(lower string) bool {
	if strings.Contains(lower, "14018") || strings.Contains(lower, "credits exhausted") {
		return true
	}
	if strings.Contains(lower, "insufficient") {
		for _, w := range []string{"point", "credit", "balance", "quota", "余额", "积分", "额度"} {
			if strings.Contains(lower, w) {
				return true
			}
		}
	}
	for _, pair := range [][2]string{
		{"积分", "不足"}, {"积分", "耗尽"}, {"额度", "不足"}, {"额度", "耗尽"},
		{"余额", "不足"}, {"余额", "耗尽"}, {"quota", "exceeded"}, {"quota", "exhausted"},
		{"余额", "不足"}, {"欠费", "不足"},
	} {
		if strings.Contains(lower, pair[0]) && strings.Contains(lower, pair[1]) {
			return true
		}
	}
	return false
}

// sessionDeadSignal 文案里是否确实在说登录态/Key 失效。
func sessionDeadSignal(lower string) bool {
	for _, s := range []string{
		"unauthorized", "invalid token", "token expired", "token is expired",
		"token_expired", "authorization_verify_error", "invalid_grant",
		"登录态已失效", "凭证已失效", "请重新登录",
		"授权信息不正确", "api key", "apikey", "无效的apikey", "apikey_error",
		"20012", "该apikey",
	} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// modelUnsupportedSignal 文案里是否在说「当前账号不支持该模型」（模型级错误，不是账号故障）。
// 实测形态：
//
//	400 {"code":400,"msg":"model DeepSeek-V4-Pro is not supported"}
//	400 {"status":20004,"message":"Model x not found, no deployment node exists","error":{"code":"MODEL_NOT_SUPPORT"...}}
//	400 {"status":10011,"message":"The resource you are trying to access was not found","error":{"code":"ENTITY_NOT_FOUND"...}}
//
// 注意 "is not supported" 单独出现可能是参数不支持（如 "temperature is not supported"），
// 必须同时提到 model 才算模型级不支持，避免误把账号的模型能力标成不支持。
func modelUnsupportedSignal(raw string) bool {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "model_not_support") || strings.Contains(lower, "no deployment node exists") ||
		strings.Contains(lower, "entity_not_found") {
		return true
	}
	return strings.Contains(lower, "model") && strings.Contains(lower, "is not supported")
}

// busySignal 文案里是否在说排队/暂不可服务。
func busySignal(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "queued") || strings.Contains(lower, "queue") ||
		strings.Contains(lower, "busy") || strings.Contains(raw, "服务繁忙") ||
		strings.Contains(raw, "排队")
}

// throttleSignal 是否明确限流。
func throttleSignal(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "too many") || strings.Contains(lower, "rate limit") ||
		strings.Contains(raw, "请求过于频繁")
}

// queueUnavailable 纯排队体里 serviceAvailable:false。
func queueUnavailable(raw string) bool {
	flat := strings.ReplaceAll(raw, `\`, "")
	return strings.Contains(flat, `"serviceAvailable":false`)
}

// envelope403 判断报文里信封状态码是否为 403（忽略空白与转义差异）。
func envelope403(raw string) bool {
	flat := strings.ReplaceAll(raw, `\`, "")
	flat = strings.ReplaceAll(flat, " ", "")
	for _, key := range []string{`"statusCodeValue":403`, `"statusCode":403`, `"status_code":403`} {
		if strings.Contains(flat, key) {
			return true
		}
	}
	return false
}

// accountDeadSignal 正文是否说明该账号/Key 已被上游停用（无法恢复）：
// 422 {"error":{"code":"APIKEY_DISABLED","message":"API Key已被禁用"}}、
// 422 「当前组织已被停用，请联系管理员」等。与 panel.verify 的判定口径一致。
func accountDeadSignal(body string) bool {
	lower := strings.ToLower(body)
	if strings.Contains(lower, "apikey_disabled") || strings.Contains(lower, "apikey_error") ||
		strings.Contains(lower, "api key已被禁用") || strings.Contains(lower, "api key 已被禁用") {
		return true
	}
	for _, s := range []string{"当前组织已被停用", "组织已被停用", "组织已停用", "账号已被停用", "账号已停用"} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// Classify 按 HTTP 状态与正文判定错误类别。
func Classify(status int, body string) ErrKind {
	lower := strings.ToLower(body)
	if status == 401 {
		return ErrSessionDead
	}
	// 管理面 / open-apis 会把 Key 无效放在 HTTP 200 + status:20012 / APIKEY_ERROR。
	if strings.Contains(body, `"status":20012`) || strings.Contains(body, "APIKEY_ERROR") {
		return ErrSessionDead
	}
	if quotaSignal(lower) || status == 402 {
		return ErrPlanLimit
	}
	// 账号级失效（422 API Key 被禁用 / 组织被停用）：必须先于通用 4xx 判，否则会被当 ErrClient
	// 不罚号不禁用，死号会被反复选中（线上每天反复 422 消耗重试预算）。
	if status == 422 && accountDeadSignal(body) {
		return ErrAccountDead
	}
	if modelUnsupportedSignal(body) {
		return ErrModelUnsupported
	}
	switch {
	case status == 403:
		if busySignal(body) || throttleSignal(body) {
			return ErrBusy
		}
		return ErrClient
	case status == 429:
		if queueUnavailable(body) {
			return ErrBusy
		}
		return ErrSoftRate
	case status == 504:
		return ErrGateway
	case status == 408 || status == 499:
		return ErrClient
	case status == 502:
		return ErrGateway
	case status >= 500:
		return ErrServer
	case status == 404:
		return ErrNotFound
	}
	if queueUnavailable(body) {
		return ErrBusy
	}
	if status >= 400 {
		return ErrClient
	}
	return ErrNone
}

// classifyErrorText 分类流内错误（与 HTTP Classify 共用同一张判据表）。
func classifyErrorText(raw string) ErrKind {
	lower := strings.ToLower(raw)
	if quotaSignal(lower) {
		return ErrPlanLimit
	}
	if accountDeadSignal(raw) {
		return ErrAccountDead
	}
	if modelUnsupportedSignal(raw) {
		return ErrModelUnsupported
	}
	if queueUnavailable(raw) {
		return ErrBusy
	}
	if sessionDeadSignal(lower) || strings.Contains(raw, "401") {
		return ErrSessionDead
	}
	if envelope403(raw) {
		return ErrBusy
	}
	if strings.Contains(lower, "rate limit") || strings.Contains(lower, "too many") || strings.Contains(raw, "429") {
		return ErrSoftRate
	}
	if strings.Contains(lower, "server") || strings.Contains(raw, "500") || strings.Contains(raw, "502") {
		return ErrServer
	}
	return ErrNone
}

func messageOf(kind ErrKind) string {
	switch kind {
	case ErrPlanLimit:
		return "当前组织额度不足或服务不可用"
	case ErrSoftRate:
		return "请求过于频繁，请稍后重试"
	case ErrSessionDead:
		return "登录态/API Key 已失效，请重新登录或更换 Key"
	case ErrBusy:
		return "上游模型排队中（模型暂不可服务）"
	case ErrServer:
		return "上游服务异常"
	case ErrModelUnsupported:
		return "当前账号不支持该模型"
	case ErrAccountDead:
		return "账号/API Key 已被上游停用"
	}
	return "上游拒绝了本次请求"
}
