// verify.go 账号验活：用账号自己的 API Key 打一次真实推理请求（最小 chat/completions），
// 确认账号当前能正常响应请求；遇到账号已死类错误（401、API Key 被禁用、组织已停用等）
// 自动禁用该账号并写入原因，方便面板统一管理账号存活状态。
//
// 判定口径（与网关请求路径无关，仅用于验活）：
//   - 2xx 且能解析出 choices → 存活；
//     注：探测模型取目录第一个 chat 模型（兜底 DeepSeek-Flash），若某账号不支持该模型会返回「模型不支持」，
//     此时计入失败但不自动禁用，避免误杀。
//   - 401、或正文命中 APIKEY_DISABLED / APIKEY_ERROR / API Key 被禁用 / 组织已停用 /
//     授权信息不正确 / status:20012 / status:20014 等账号级失效信号 → 自动禁用（10012 是改密旧密码错，与验活无关）；
//   - 余额/额度不足（402、积分不足等）→ 不自动禁用，只标失败（充值后还能用）；
//   - 模型不支持、限流、排队、5xx、网络错误 → 不自动禁用，只标失败（账号本身没问题）。
package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// verifyConcurrency 全账号验活并发数。
const verifyConcurrency = 4

// verifyModel 验活使用的模型：优先目录里第一个 chat 模型，兜底 DeepSeek-Flash。
func (p *Panel) verifyModel() string {
	for _, mi := range p.cfg.Upstream.Catalog() {
		if strings.EqualFold(mi.Category, "chat") && strings.TrimSpace(mi.ID) != "" {
			return mi.ID
		}
	}
	return sophnet.DefaultConfigName
}

// accountDeadSignal 正文是否明确表明账号/Key 已被停用、无法恢复。
// 与 sophnet.Classify 的 ErrSessionDead 不同：这里只认账号级失效，不把普通 401 文案以外的东西算进来。
func accountDeadSignal(status int, body string) bool {
	// 401 在推理域基本只表示 Key 无效/已失效（账号封禁类错误多为 422 + 业务码），据此自动禁用。
	if status == http.StatusUnauthorized {
		return true
	}
	lower := strings.ToLower(body)
	for _, s := range []string{
		"apikey_disabled", "apikey_error", "api key已被禁用", "api key 已被禁用",
		"当前组织已被停用", "组织已被停用", "组织已停用", "账号已被停用", "账号已停用",
		"授权信息不正确", `"status":20012`, `"status":20014`,
		"invalid token", "token expired", "token is expired",
		"登录态已失效", "凭证已失效", "该apikey",
	} {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

// verifyAccount 对单个账号发一次最小 chat/completions 请求。
// 返回 (ok, message, dead)：dead=true 表示命中账号级失效信号，应自动禁用。
func (p *Panel) verifyAccount(ctx context.Context, a *auth.Auth, model string) (ok bool, msg string, dead bool) {
	if a == nil {
		return false, "账号不存在", false
	}
	key := a.APIKeyValue()
	if strings.TrimSpace(key) == "" {
		return false, "该账号没有 API Key", false
	}
	payload, _ := json.Marshal(map[string]any{
		"model":      model,
		"messages":   []map[string]any{{"role": "user", "content": "ping"}},
		"stream":     false,
		"max_tokens": 1,
	})
	base := strings.TrimRight(p.cfg.Upstream.LLMBase(), "/")
	url := base + sophnet.ChatPath
	if strings.HasSuffix(base, "/v1") {
		url = base + "/chat/completions"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(string(payload)))
	if err != nil {
		return false, "构造请求失败：" + err.Error(), false
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if ua := p.cfg.Upstream.UserAgent(); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	client := p.cfg.Upstream.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, "连接上游失败：" + err.Error(), false
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		msg := "HTTP " + fmt.Sprint(resp.StatusCode) + "：" + shortErrBody(raw)
		return false, msg, accountDeadSignal(resp.StatusCode, string(raw))
	}
	var env struct {
		Choices []json.RawMessage `json:"choices"`
	}
	if json.Unmarshal(raw, &env) == nil && len(env.Choices) > 0 {
		return true, "正常响应", false
	}
	// 200 但业务体拒绝（如管理面 style 的错误）
	if accountDeadSignal(resp.StatusCode, string(raw)) {
		return false, "HTTP " + fmt.Sprint(resp.StatusCode) + "：" + shortErrBody(raw), true
	}
	return false, "上游返回了无法解析的内容：" + shortErrCut(string(raw), 120), false
}

// shortErrBody 从错误体里抽一句人话（与 sophnet.upstreamErrText 同思路，这里本地实现避免导出）。
func shortErrBody(raw []byte) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		if e, ok := obj["error"].(map[string]any); ok {
			for _, k := range []string{"message", "msg"} {
				if s, ok := e[k].(string); ok && strings.TrimSpace(s) != "" {
					return shortErrCut(s, 200)
				}
			}
		}
		for _, k := range []string{"message", "msg"} {
			if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
				return shortErrCut(s, 200)
			}
		}
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return "空响应"
	}
	return shortErrCut(s, 200)
}

// accountVerify 单账号验活（POST /panel/api/accounts/{uid}/verify）。
// 命中账号级失效信号时自动禁用并写入原因；?disable=0 可关闭自动禁用。
func (p *Panel) accountVerify(w http.ResponseWriter, r *http.Request) {
	uid, ok := p.uidFrom(w, r)
	if !ok {
		return
	}
	a := p.cfg.Pool.AuthByUID(uid)
	if a == nil {
		writeErr(w, http.StatusNotFound, "账号不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	okV, msg, dead := p.verifyAccount(ctx, a, p.verifyModel())
	disabled := false
	if dead && r.URL.Query().Get("disable") != "0" {
		p.cfg.Pool.Disable(uid, "验活失败："+msg)
		disabled = true
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": okV, "uid": uid, "message": msg, "dead": dead, "disabled": disabled})
}

// accountsVerifyAll 批量账号验活（POST /panel/api/accounts/verify-all）。
// 逐账号（并发受限）发一次最小推理请求；命中账号级失效信号的自动禁用并写原因。
// 进度走 /panel/api/batch/progress?id=<task_id>。
func (p *Panel) accountsVerifyAll(w http.ResponseWriter, r *http.Request) {
	uidList := p.cfg.Pool.List()
	model := p.verifyModel()
	id, err := p.startBatch("verify", "批量账号验活", len(uidList), func(t *batchTask) {
		sem := make(chan struct{}, verifyConcurrency)
		var wg sync.WaitGroup
		for _, st := range uidList {
			a := p.cfg.Pool.AuthByUID(st.UID)
			if a == nil {
				t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: false, Message: "账号不存在"})
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(a *auth.Auth, st pool.Status) {
				defer wg.Done()
				defer func() { <-sem }()
				if a.APIKeyValue() == "" {
					t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: true, Skipped: true, Message: "无 API Key，跳过"})
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				okV, msg, dead := p.verifyAccount(ctx, a, model)
				if dead {
					p.cfg.Pool.Disable(st.UID, "验活失败："+msg)
					t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: false, Message: msg + "（已自动禁用）"})
					return
				}
				if okV {
					t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: true, Message: "正常响应"})
					return
				}
				t.Inc(batchResult{UID: st.UID, Nickname: st.Nickname, OK: false, Message: msg})
			}(a, st)
		}
		wg.Wait()
	})
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"busy": true, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "task_id": id, "total": len(uidList), "kind": "verify"})
}

// shortErrCut 按字符（rune）截断，避免把中文截成乱码。
func shortErrCut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
