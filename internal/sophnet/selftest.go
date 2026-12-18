// selftest.go 账号自检：用指定账号的 Key 直接打上游一次，验证某类能力是否可用。
//
// 与 server 的推理链路不同，这里不走账号池/轮转/台账，用单账号直连，只给面板「测试」
// 按钮用：返回耗时、上游状态码、简短回复（或图片字节数）和错误信息。
package sophnet

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// SelfTestKind 自检类型。
const (
	SelfTestText      = "text"      // 文本对话：a plain chat
	SelfTestVision    = "vision"    // 视觉理解：发一张内嵌图片问「什么颜色」
	SelfTestReasoning = "reasoning" // 推理/思考：问一个需要推理的小题
	SelfTestImage     = "image"     // 生图：文生图
)

// SelfTestRequest 一次自检请求。
type SelfTestRequest struct {
	Kind   string // text|vision|reasoning|image
	Model  string // 上游模型 family（不带 realm 前缀）
	Prompt string // 可选：自定义 prompt，空则用内置用例
}

// SelfTestResult 自检结果。
type SelfTestResult struct {
	OK        bool   `json:"ok"`
	Kind      string `json:"kind"`
	Model     string `json:"model"`
	Status    int    `json:"status"`
	LatencyMs int64  `json:"latency_ms"`
	Reply     string `json:"reply,omitempty"`     // 文本类：模型回复截断
	Reasoning string `json:"reasoning,omitempty"` // 推理类：思考片段
	Bytes     int    `json:"bytes,omitempty"`     // 生图类：返回图片字节数
	Message   string `json:"message,omitempty"`   // 错误或提示
}

// 1x1 红色 PNG（用于视觉自检）。最小合法 PNG，问「这张图是什么颜色」。
const testPNGDataURI = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg=="

// SelfTest 用账号 a 的 Key 按 kind 打上游一次。
func (c *Client) SelfTest(ctx context.Context, a *auth.Auth, req SelfTestRequest) (res SelfTestResult) {
	res = SelfTestResult{Kind: req.Kind, Model: req.Model}
	key := bearerFor(a)
	if key == "" {
		res.Message = "该账号还没有绑定 API Key"
		return res
	}
	if strings.TrimSpace(req.Model) == "" {
		res.Message = "缺少测试模型"
		return res
	}
	start := time.Now()
	defer func() { res.LatencyMs = time.Since(start).Milliseconds() }()

	switch req.Kind {
	case SelfTestImage:
		return c.selfTestImage(ctx, key, req, res)
	case SelfTestVision:
		return c.selfTestChat(ctx, key, req, res, true)
	case SelfTestReasoning:
		return c.selfTestChat(ctx, key, req, res, false)
	default:
		return c.selfTestChat(ctx, key, req, res, false)
	}
}

func (c *Client) selfTestChat(ctx context.Context, key string, req SelfTestRequest, res SelfTestResult, vision bool) SelfTestResult {
	prompt := req.Prompt
	if prompt == "" {
		if vision {
			prompt = "看这张图片，写出它是什么颜色，只回答颜色名。"
		} else if req.Kind == SelfTestReasoning {
			prompt = "一个笼子里有鸡和兔，共 10 个头、28 只脚，请问鸡有几只？只回答数字。"
		} else {
			prompt = "请回复：pong"
		}
	}
	var content any = prompt
	if vision {
		content = []map[string]any{
			{"type": "text", "text": prompt},
			{"type": "image_url", "image_url": map[string]any{"url": testPNGDataURI}},
		}
	}
	payload := map[string]any{
		"model":      req.Model,
		"messages":   []map[string]any{{"role": "user", "content": content}},
		"stream":     false,
		"max_tokens": 512,
	}
	if req.Kind == SelfTestReasoning {
		// SophNet 的思考开关走 extra_body.thinking（见 server/handler.go 注释）。
		payload["extra_body"] = map[string]any{"thinking": map[string]any{"type": "enabled"}}
		payload["max_tokens"] = 1024
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimRight(c.llmBase, "/") + ChatPath
	if strings.HasSuffix(strings.TrimRight(c.llmBase, "/"), "/v1") {
		url = strings.TrimRight(c.llmBase, "/") + "/chat/completions"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		res.Message = "构造请求失败：" + err.Error()
		return res
	}
	httpReq.Header.Set("Authorization", "Bearer "+key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", c.currentUA())
	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		res.Status = 502
		res.Message = "连接上游失败：" + err.Error()
		return res
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	res.Status = resp.StatusCode
	if resp.StatusCode >= 400 {
		res.Message = upstreamErrText(resp.StatusCode, raw)
		return res
	}
	// 上游可能返回非流式 JSON（也可能带 SSE）。两种都试。
	reply, reasoning, ok := extractChatReply(raw)
	if !ok {
		res.Message = "上游返回了无法解析的内容：" + truncate(string(raw), 200)
		return res
	}
	res.Reply = truncate(reply, 200)
	res.Reasoning = truncate(reasoning, 120)
	res.OK = true
	return res
}

func (c *Client) selfTestImage(ctx context.Context, key string, req SelfTestRequest, res SelfTestResult) SelfTestResult {
	prompt := req.Prompt
	if prompt == "" {
		prompt = "一只在草地上奔跑的橘猫，卡通风格"
	}
	payload := map[string]any{
		"model":  req.Model,
		"prompt": prompt,
		"size":   "1024x1024",
	}
	body, _ := json.Marshal(payload)
	base := strings.TrimRight(c.llmBase, "/")
	path := "/v1/images/generations"
	if strings.HasSuffix(base, "/v1") {
		path = "/images/generations"
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		res.Message = "构造生图请求失败：" + err.Error()
		return res
	}
	httpReq.Header.Set("Authorization", "Bearer "+key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", c.currentUA())
	resp, err := c.httpClient().Do(httpReq)
	if err != nil {
		res.Status = 502
		res.Message = "连接上游失败：" + err.Error()
		return res
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	res.Status = resp.StatusCode
	if resp.StatusCode >= 400 {
		res.Message = upstreamErrText(resp.StatusCode, raw)
		return res
	}
	// OpenAI 形状：{data:[{b64_json}]} 或 {data:[{url}]}。
	var out struct {
		Data []struct {
			B64 string `json:"b64_json"`
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Data) == 0 {
		res.Message = "上游返回了无法解析的生图结果：" + truncate(string(raw), 200)
		return res
	}
	n := len(out.Data[0].B64)
	if d, err := base64.StdEncoding.DecodeString(out.Data[0].B64); err == nil {
		n = len(d)
	}
	res.Bytes = n
	res.OK = true
	return res
}

// extractChatReply 从上游响应（非流式 JSON 或 SSE 帧序列）里取 reply 与 reasoning。
func extractChatReply(raw []byte) (reply, reasoning string, ok bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", "", false
	}
	// 非流式 JSON。
	if trimmed[0] == '{' {
		var obj struct {
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
				} `json:"message"`
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
				Text string `json:"text"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(trimmed, &obj); err == nil && len(obj.Choices) > 0 {
			ch := obj.Choices[0]
			reply = orDefault(ch.Message.Content, orDefault(ch.Delta.Content, ch.Text))
			reasoning = orDefault(ch.Message.ReasoningContent, ch.Message.Reasoning)
			return reply, reasoning, true
		}
	}
	// SSE：逐行 data: 拼增量。
	var rb, rbReason strings.Builder
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	saw := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
				Text string `json:"text"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		saw = true
		ch := chunk.Choices[0]
		rb.WriteString(orDefault(ch.Delta.Content, ch.Text))
		rbReason.WriteString(ch.Delta.ReasoningContent)
	}
	if saw {
		return rb.String(), rbReason.String(), true
	}
	return "", "", false
}

// upstreamErrText 从上游错误体里抽一句人话。
func upstreamErrText(status int, raw []byte) string {
	var obj map[string]any
	msg := ""
	if json.Unmarshal(raw, &obj) == nil {
		if e, ok := obj["error"].(map[string]any); ok {
			msg = text(e, "message", "msg")
		}
		if msg == "" {
			msg = text(obj, "message", "msg")
		}
	}
	if msg == "" {
		msg = strings.TrimSpace(string(raw))
	}
	if msg == "" {
		return fmt.Sprintf("上游返回 HTTP %d", status)
	}
	return fmt.Sprintf("HTTP %d：%s", status, truncate(msg, 200))
}
