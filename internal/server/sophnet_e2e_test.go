package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/reqlog"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// fakeSophnet 是一个最小的 SophNet 上游桩：标准 OpenAI SSE 帧 + 非流式。
type fakeSophnet struct {
	mu       sync.Mutex
	lastBody map[string]any
	lastAuth string
	sse      bool
}

func (f *fakeSophnet) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var obj map[string]any
		_ = json.Unmarshal(body, &obj)
		f.mu.Lock()
		f.lastBody = obj
		f.lastAuth = r.Header.Get("Authorization")
		sse, _ := obj["stream"].(bool)
		f.sse = sse
		f.mu.Unlock()
		if sse {
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			chunks := []string{
				`{"id":"cmpl-1","object":"chat.completion.chunk","created":1,"model":"upstream-internal","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"思考"}}]}`,
				`{"id":"cmpl-1","object":"chat.completion.chunk","created":1,"model":"upstream-internal","choices":[{"index":0,"delta":{"content":"你好"}}]}`,
				`{"id":"cmpl-1","object":"chat.completion.chunk","created":1,"model":"upstream-internal","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"北京\"}"}}]}}]}`,
				`{"id":"cmpl-1","object":"chat.completion.chunk","created":1,"model":"upstream-internal","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":7,"total_tokens":12}}`,
			}
			for _, c := range chunks {
				_, _ = io.WriteString(w, "data: "+c+"\n\n")
				if flusher != nil {
					flusher.Flush()
				}
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "cmpl-1", "object": "chat.completion", "created": 1,
			"model": "upstream-internal",
			"choices": []any{map[string]any{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": "你好"},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 7, "total_tokens": 12},
		})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	return mux
}

func newFakeHandler(t *testing.T) (*Handler, *fakeSophnet) {
	t.Helper()
	fake := &fakeSophnet{}
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	return newTestHandler(t, srv.URL), fake
}

func newTestHandler(t *testing.T, upURL string) *Handler {
	t.Helper()
	client := sophnet.New()
	client.SetHosts(upURL, upURL, upURL)
	p := pool.New("")
	p.Add(&auth.Auth{Data: auth.Data{
		UID: "100001", Nickname: "测试号", Token: "access-1", RefreshToken: "refresh-1",
		APIKey: "scak-test", Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
	}})
	return NewHandler(Config{
		Pool: p, Upstream: client, APIKey: "", MaxRotate: 1,
		RefreshSkew: 5 * time.Minute, DefaultModel: sophnet.DefaultConfigName,
		RequestLog: reqlog.New(reqlog.Config{}),
	})
}

func post(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

// 非流式 chat：model 名改回客户端名，usage 透传，鉴权用账号 token。
func TestChatNonStream(t *testing.T) {
	h, fake := newFakeHandler(t)
	rec := post(t, h, "/v1/chat/completions",
		`{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["model"] != "DeepSeek-Flash" {
		t.Errorf("model 没被改回客户端名: %v", out["model"])
	}
	if fake.lastAuth != "Bearer scak-test" {
		t.Errorf("出站鉴权头 = %q（应为账户 API Key）", fake.lastAuth)
	}
	if fake.lastBody["model"] != "DeepSeek-Flash" {
		t.Errorf("出站 model = %v", fake.lastBody["model"])
	}
}

// 流式 chat：客户端看到标准 OpenAI chunk（含 reasoning_content 与 tool_calls）。
func TestChatStream(t *testing.T) {
	h, _ := newFakeHandler(t)
	rec := post(t, h, "/v1/chat/completions",
		`{"model":"DeepSeek-Flash","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"reasoning_content", "tool_calls", "[DONE]", "DeepSeek-Flash"} {
		if !strings.Contains(body, want) {
			t.Errorf("流里缺少 %q", want)
		}
	}
	if strings.Contains(body, "upstream-internal") {
		t.Errorf("上游内部模型名泄漏到客户端: %s", body)
	}
}

// Anthropic 入口：/v1/messages 翻成 chat 再把 SSE 翻回 Anthropic 事件。
func TestMessagesStream(t *testing.T) {
	h, _ := newFakeHandler(t)
	rec := post(t, h, "/v1/messages", `{"model":"DeepSeek-Flash","max_tokens":64,"stream":true,
		"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"message_start", "content_block_delta", "message_stop"} {
		if !strings.Contains(body, want) {
			t.Errorf("Anthropic 事件流缺少 %q: %s", want, body)
		}
	}
}

// 未知模型 400，不打上游。
func TestUnknownModel(t *testing.T) {
	h, _ := newFakeHandler(t)
	rec := post(t, h, "/v1/chat/completions",
		`{"model":"not-a-real-model","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("未知模型应 400，got %d: %s", rec.Code, rec.Body.String())
	}
}

// 推理凭据必须是账户 API Key（实测会话 token 在 api.sophnet.com 被拒 401）。
func TestChatUsesAPIKeyWhenPresent(t *testing.T) {
	h, fake := newFakeHandler(t)
	h.cfg.Pool.AuthByUID("100001").SetAPIKey("scak-test-key")
	rec := post(t, h, "/v1/chat/completions",
		`{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fake.lastAuth != "Bearer scak-test-key" {
		t.Errorf("出站鉴权头 = %q（应为账户 API Key）", fake.lastAuth)
	}
}

// alias：gpt-4o 映射到默认模型。
func TestModelAlias(t *testing.T) {
	h, fake := newFakeHandler(t)
	rec := post(t, h, "/v1/chat/completions",
		`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if fake.lastBody["model"] != sophnet.DefaultConfigName {
		t.Errorf("别名目标 = %v", fake.lastBody["model"])
	}
}

// acquireAccount 必须占用在途名额（非粘性选号也不能漏计），release 归还。
func TestAcquireAccountOccupiesInFlight(t *testing.T) {
	h := newTestHandler(t, "http://127.0.0.1:1")
	lim := h.cfg.Pool.Limits()
	lim.MaxInFlight = 1
	h.cfg.Pool.ApplyLimits(lim)
	acct, release := h.acquireAccount(context.Background(), map[string]bool{}, "", "")
	if acct == nil {
		t.Fatal("acquireAccount returned nil")
	}
	if st, _ := h.cfg.Pool.Status(acct.UID); st.InFlight != 1 {
		t.Fatalf("in-flight = %d, want 1", st.InFlight)
	}
	if h.cfg.Pool.Acquire(acct.UID) {
		t.Fatal("in-flight limit not enforced")
	}
	release()
	if st, _ := h.cfg.Pool.Status(acct.UID); st.InFlight != 0 {
		t.Fatalf("after release in-flight = %d, want 0", st.InFlight)
	}
}

// 轮转后请求记录的账号应为最终服务账号，attempts 记录实际尝试次数。
func TestRequestLogAccountFollowsRotation(t *testing.T) {
	var mu sync.Mutex
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		n := len(auths)
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"status":20109,"error":{"code":"INSUFFICIENT_BALANCE","message":"余额不足"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "cmpl-1", "object": "chat.completion", "created": 1, "model": "upstream-internal",
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "你好"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 5, "completion_tokens": 7, "total_tokens": 12},
		})
	}))
	defer srv.Close()
	client := sophnet.New()
	client.SetHosts(srv.URL, srv.URL, srv.URL)
	p := pool.New("")
	for _, id := range []string{"100001", "100002"} {
		p.Add(&auth.Auth{Data: auth.Data{
			UID: id, Nickname: "号" + id, Token: "tok-" + id, APIKey: "scak-" + id,
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
		}})
	}
	rec := reqlog.New(reqlog.Config{})
	h := NewHandler(Config{Pool: p, Upstream: client, APIKey: "", MaxRotate: 2, RequestLog: rec})
	response := post(t, h, "/v1/chat/completions",
		`{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	snap := rec.Snapshot()
	if len(snap.Recent) != 1 {
		t.Fatalf("recent = %d, want 1", len(snap.Recent))
	}
	ev := snap.Recent[0]
	if ev.Attempts != 2 {
		t.Errorf("attempts = %d, want 2", ev.Attempts)
	}
	mu.Lock()
	second := auths[1]
	mu.Unlock()
	wantLabel := ""
	for _, id := range []string{"100001", "100002"} {
		if second == "Bearer scak-"+id {
			wantLabel = "号" + id + "(" + id + ")"
		}
	}
	if ev.Account != wantLabel {
		t.Errorf("account = %q, want serving account %q", ev.Account, wantLabel)
	}
}

// 流式请求应补 stream_options.include_usage（否则上游不回报 usage）。
func TestPrepareChatBodyAddsStreamOptions(t *testing.T) {
	out := prepareChatBody([]byte(`{"model":"DeepSeek-Flash","stream":true,"messages":[]}`), "DeepSeek-Flash")
	var obj map[string]any
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatal(err)
	}
	so, _ := obj["stream_options"].(map[string]any)
	if so == nil || so["include_usage"] != true {
		t.Errorf("stream_options not added: %s", out)
	}
	// 非流式不加
	out2 := prepareChatBody([]byte(`{"model":"DeepSeek-Flash","messages":[]}`), "DeepSeek-Flash")
	if strings.Contains(string(out2), "stream_options") {
		t.Errorf("non-stream should not add stream_options: %s", out2)
	}
	// 客户端已设 include_usage=false 时不覆盖
	out3 := prepareChatBody([]byte(`{"model":"DeepSeek-Flash","stream":true,"stream_options":{"include_usage":false},"messages":[]}`), "DeepSeek-Flash")
	var o3 map[string]any
	_ = json.Unmarshal(out3, &o3)
	if so3, ok := o3["stream_options"].(map[string]any); ok && so3["include_usage"] != false {
		t.Errorf("explicit include_usage overwritten: %s", out3)
	}
}
