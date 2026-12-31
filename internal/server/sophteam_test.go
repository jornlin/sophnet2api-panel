package server

import (
	"encoding/json"
	"fmt"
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

// fakeSophteam 模拟 Sophteam digital-employee 接口：Agent 列表 / 建群 / 发消息 / run / 消息 /
// 删群聊 / Agent 详情 / 创建 Agent / 切换模型 / 思考强度。
type fakeSophteam struct {
	mu          sync.Mutex
	reply       string // 默认 "OK"
	replyFunc   func(prompt string) string
	thinking    string
	agents      []map[string]any
	channels    map[string]*fakeChannel
	runs        map[string]*fakeRun
	prompts     []string
	created     []map[string]any // channel 创建请求体
	createdChID []string         // 创建的 channel id（按序）
	deleted     []string         // 删除的 channel
	sendBody    []map[string]any
	authTokens  []string
	seq         int

	agentModel    map[string]string // agent_id -> 当前模型
	agentEffort   map[string]string // agent_id -> 当前思考强度
	agentVer      map[string]int    // agent_id -> 共享版本号
	agentNames    map[string]string // agent_id -> name
	createdAgents []map[string]any  // CreateAgent 请求体
	deletedAgents []string

	// 行为注入：模拟上游限制 / 失败 / 慢响应。
	maxSendChars    int           // >0 时 text 超过该长度返回 422（模拟上游 8000 字符限制）
	runFail         bool          // run 终态为 failed
	waitingUser     bool          // run 停在 waiting_user（模拟上游 tool_result_unknown）
	budgetExhausted bool          // run 停在 waiting_user 且 reason_code=model_budget_exhausted（模拟额度耗尽）
	sendDelay       time.Duration // send 处理前延迟（用于并发测试制造在途重叠）
	stopped         []string      // StopAgent 调用记录

	// 群规则与消息删除（复用群聊 / system 约束走群规则）。
	rules       map[string]string // ch_id -> 当前群规则 markdown
	ruleVersion map[string]int    // ch_id -> 当前版本号
	deletedMsgs []string          // 被删除的消息 id
}

type fakeChannel struct {
	chID    string
	agentID string
	msgs    []map[string]any
}

type fakeRun struct {
	id      string
	chID    string
	msgID   string
	reply   string
	polls   int
	agentID string
}

func newFakeSophteam() *fakeSophteam {
	f := &fakeSophteam{
		reply:       "OK",
		channels:    map[string]*fakeChannel{},
		runs:        map[string]*fakeRun{},
		agentModel:  map[string]string{},
		agentEffort: map[string]string{},
		agentVer:    map[string]int{},
		agentNames:  map[string]string{},
		rules:       map[string]string{},
		ruleVersion: map[string]int{},
		agents: []map[string]any{
			{"agent_id": "agt_deepseek", "name": "DeepSeek", "model": "model-dfmodel"},
			{"agent_id": "agt_commander", "name": "指挥官", "model": "model-dfmodel"},
			{"agent_id": "agt_qwen", "name": "Qwen", "model": "model-qmodel"},
			{"agent_id": "agt_glm", "name": "GLM", "model": "model-glm-5-3"},
			{"agent_id": "agt_kimi", "name": "Kimi", "model": "model-kmodel"},
		},
	}
	for _, a := range f.agents {
		id, _ := a["agent_id"].(string)
		name, _ := a["name"].(string)
		model, _ := a["model"].(string)
		f.agentNames[id] = name
		f.agentModel[id] = model
		f.agentEffort[id] = "default"
		f.agentVer[id] = 1
	}
	return f
}

func (f *fakeSophteam) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/digital-employee/servers/srv_sophteam/agents", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.authTokens = append(f.authTokens, r.Header.Get("Authorization"))
		items := append([]map[string]any(nil), f.agents...)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "items": items})
	})
	mux.HandleFunc("POST /api/digital-employee/servers/srv_sophteam/agents", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.seq++
		id := fmt.Sprintf("agt_new_%d", f.seq)
		name, _ := in["name"].(string)
		model, _ := in["model"].(string)
		if model == "" {
			model = "model-dfmodel"
		}
		f.createdAgents = append(f.createdAgents, in)
		f.agents = append(f.agents, map[string]any{"agent_id": id, "name": name, "model": model})
		f.agentNames[id] = name
		f.agentModel[id] = model
		f.agentEffort[id] = "default"
		f.agentVer[id] = 1
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "agent_id": id, "name": name, "model": model})
	})
	mux.HandleFunc("GET /api/digital-employee/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		name, ok := f.agentNames[id]
		model := f.agentModel[id]
		ver := f.agentVer[id]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":"not_found","message":"Agent not found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "agent": map[string]any{
			"agent_id": id, "name": name, "model": model, "default_model": model,
			"config_version": ver, "status": "idle",
		}})
	})
	mux.HandleFunc("PATCH /api/digital-employee/servers/srv_sophteam/agents/{id}/profile", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var in struct {
			Model   string `json:"model"`
			Version int    `json:"version"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.agentNames[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":"not_found","message":"Agent not found"}`))
			return
		}
		if in.Version > 0 && in.Version != f.agentVer[id] {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"status":"error","error":"conflict_version","message":"The agent changed since you loaded it"}`))
			return
		}
		if in.Model != "" {
			f.agentModel[id] = in.Model
		}
		f.agentVer[id]++
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "agent_id": id, "model": f.agentModel[id], "version": f.agentVer[id]})
	})
	mux.HandleFunc("GET /api/digital-employee/agents/{id}/dm-reasoning", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		effort := f.agentEffort[id]
		ver := f.agentVer[id]
		_, ok := f.agentNames[id]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":"not_found","message":"Agent not found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "levels": []string{"default", "low", "medium", "high", "max"}, "effort": effort, "version": ver})
	})
	mux.HandleFunc("PATCH /api/digital-employee/agents/{id}/dm-reasoning", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		var in struct {
			Effort  string `json:"effort"`
			Version int    `json:"version"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, ok := f.agentNames[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":"not_found","message":"Agent not found"}`))
			return
		}
		if in.Version > 0 && in.Version != f.agentVer[id] {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"status":"error","error":"conflict_version","message":"The agent changed since you loaded it"}`))
			return
		}
		if in.Effort != "" {
			f.agentEffort[id] = in.Effort
		}
		f.agentVer[id]++
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "effort": f.agentEffort[id], "version": f.agentVer[id]})
	})
	mux.HandleFunc("POST /api/digital-employee/agents/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		f.stopped = append(f.stopped, id)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "stopped_runs": []any{}})
	})
	mux.HandleFunc("DELETE /api/sophteam/v1/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		f.deletedAgents = append(f.deletedAgents, id)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/digital-employee/servers/srv_sophteam/channels", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.seq++
		chID := fmt.Sprintf("ch_%d", f.seq)
		agentID := ""
		if ids, ok := in["agent_ids"].([]any); ok && len(ids) > 0 {
			agentID, _ = ids[0].(string)
		}
		f.channels[chID] = &fakeChannel{chID: chID, agentID: agentID}
		f.created = append(f.created, in)
		f.createdChID = append(f.createdChID, chID)
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "ch_id": chID, "kind": "channel"})
	})
	mux.HandleFunc("POST /api/digital-employee/messages/send", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		delay := f.sendDelay
		maxChars := f.maxSendChars
		f.mu.Unlock()
		if delay > 0 {
			time.Sleep(delay)
		}
		chID, _ := in["ch_id"].(string)
		text, _ := in["text"].(string)
		if maxChars > 0 && len([]rune(text)) > maxChars {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"status":"error","error":"message_too_long","message":"Messages are limited to 8000 characters"}`))
			return
		}
		msgID := "msg_user"
		f.mu.Lock()
		f.sendBody = append(f.sendBody, in)
		f.prompts = append(f.prompts, text)
		ch := f.channels[chID]
		ch.msgs = append(ch.msgs, map[string]any{"message_id": msgID, "seq": 1, "sender": map[string]any{"member_kind": "human", "member_id": "111263"}, "text": text})
		f.seq++
		runID := fmt.Sprintf("run_%d", f.seq)
		reply := f.reply
		if f.replyFunc != nil {
			reply = f.replyFunc(text)
		}
		f.runs[runID] = &fakeRun{id: runID, chID: chID, msgID: msgID, reply: reply, agentID: ch.agentID}
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok", "message_id": msgID, "ch_id": chID, "seq": 1,
			"turn": map[string]any{"id": runID, "status": "queued"},
		})
	})
	mux.HandleFunc("GET /api/sophteam/v1/runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		run := f.runs[id]
		if run == nil {
			f.mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":"error","error":"not_found","message":"Run not found"}`))
			return
		}
		run.polls++
		polls := run.polls
		ch := f.channels[run.chID]
		replyMsgID := "msg_reply_" + run.id
		status := "running"
		out := map[string]any(nil)
		thinking := f.thinking
		fail := f.runFail
		waiting := f.waitingUser
		budget := f.budgetExhausted
		display := status
		reason := ""
		if budget {
			status = "running"
			display = "waiting_user"
			reason = "model_budget_exhausted"
		} else if waiting {
			status = "running"
			display = "waiting_user"
			reason = "tool_result_unknown"
		} else if polls >= 2 {
			status = "done"
			if fail {
				status = "failed"
			}
			display = status
			ch.msgs = append(ch.msgs, map[string]any{
				"message_id": replyMsgID, "seq": 2,
				"sender": map[string]any{"member_kind": "agent", "member_id": run.agentID, "display_name": "Agent"},
				"text":   run.reply,
			})
			out = map[string]any{"message_id": replyMsgID, "files": []any{}}
		}
		f.mu.Unlock()
		steps := []any{}
		if thinking != "" {
			steps = append(steps, map[string]any{"step_no": 0, "title": "thinking", "kind": "thinking", "status": "completed", "text": thinking})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status, "run_id": id, "display_state": display, "reason_code": reason, "output": out,
			"error": nil, "failure": nil, "tool_calls": 0, "steps": 1, "steps_detail": steps,
		})
	})
	mux.HandleFunc("GET /api/digital-employee/channels/{ch}/messages", func(w http.ResponseWriter, r *http.Request) {
		chID := r.PathValue("ch")
		f.mu.Lock()
		ch := f.channels[chID]
		var items []map[string]any
		if ch != nil {
			items = append([]map[string]any(nil), ch.msgs...)
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "items": items})
	})
	mux.HandleFunc("DELETE /api/sophteam/v1/channels/{ch}", func(w http.ResponseWriter, r *http.Request) {
		chID := r.PathValue("ch")
		f.mu.Lock()
		f.deleted = append(f.deleted, chID)
		delete(f.channels, chID)
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/digital-employee/channels/{ch}/rules", func(w http.ResponseWriter, r *http.Request) {
		chID := r.PathValue("ch")
		f.mu.Lock()
		cur := f.rules[chID]
		ver := f.ruleVersion[chID]
		f.mu.Unlock()
		if cur == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "current": nil, "can_publish": true, "history": []any{}, "proposals": []any{}, "pending_count": 0})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "current": map[string]any{"version": ver, "markdown": cur}, "can_publish": true, "history": []any{}, "proposals": []any{}, "pending_count": 0})
	})
	mux.HandleFunc("PUT /api/digital-employee/channels/{ch}/rules", func(w http.ResponseWriter, r *http.Request) {
		chID := r.PathValue("ch")
		var in struct {
			BaseVersion int    `json:"base_version"`
			Markdown    string `json:"markdown"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.mu.Lock()
		f.rules[chID] = in.Markdown
		f.ruleVersion[chID]++
		ver := f.ruleVersion[chID]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "version": ver, "markdown": in.Markdown})
	})
	mux.HandleFunc("DELETE /api/sophteam/v1/channels/{ch}/messages/{id}", func(w http.ResponseWriter, r *http.Request) {
		chID := r.PathValue("ch")
		id := r.PathValue("id")
		f.mu.Lock()
		f.deletedMsgs = append(f.deletedMsgs, id)
		if ch := f.channels[chID]; ch != nil {
			for i, m := range ch.msgs {
				if m["message_id"] == id {
					ch.msgs[i] = map[string]any{"message_id": id, "deleted_at": 1, "text": ""}
					break
				}
			}
		}
		f.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func newSophteamTestHandler(t *testing.T, f *fakeSophteam, cfg SophteamConfig, setup func(p *pool.Pool)) (*Handler, *pool.Pool) {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	client := sophnet.New()
	client.SetHosts("http://127.0.0.1:1", "http://127.0.0.1:1", "http://127.0.0.1:1")
	p := pool.New("")
	p.Add(&auth.Auth{Data: auth.Data{
		UID: "111263", Nickname: "用户7352", Token: "tok-111263",
		Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
	}})
	if setup != nil {
		setup(p)
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = srv.URL
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Millisecond
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 5 * time.Second
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 1
	}
	h := NewHandler(Config{Pool: p, Upstream: client, Sophteam: cfg, RetryDelay: time.Millisecond})
	return h, p
}

func doReq(h *Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSophteamChatNonStream(t *testing.T) {
	f := newFakeSophteam()
	h, p := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -19.44, 80.56)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"system","content":"be brief"},{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["object"] != "chat.completion" || out["model"] != "sophteam/deepseek-v4.1-flash-1017" {
		t.Fatalf("resp = %s", rec.Body.String())
	}
	ch := out["choices"].([]any)[0].(map[string]any)
	msg := ch["message"].(map[string]any)
	if msg["content"] != "OK" || ch["finish_reason"] != "stop" {
		t.Fatalf("choice = %+v", ch)
	}
	usage := out["usage"].(map[string]any)
	if usage["prompt_tokens"].(float64) <= 0 || usage["completion_tokens"].(float64) <= 0 {
		t.Fatalf("usage = %+v", usage)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// 复用群聊：只建一次（首次），不删除（留给后续复用）。
	if len(f.created) != 1 || len(f.deleted) != 0 {
		t.Fatalf("created=%d deleted=%d", len(f.created), len(f.deleted))
	}
	modes := f.created[0]["agent_reply_modes"].(map[string]any)
	if modes["agt_deepseek"] != "mention_only" {
		t.Fatalf("reply modes = %+v", modes)
	}
	if len(f.sendBody) != 1 {
		t.Fatalf("send body missing")
	}
	mentions := f.sendBody[0]["mentions"].([]any)
	if len(mentions) != 1 || mentions[0].(map[string]any)["uid"] != "agt_deepseek" {
		t.Fatalf("mentions = %+v", mentions)
	}
	// 系统约束写进群规则（system prompt），消息只带对话。
	rule := f.rules[f.createdCh()]
	for _, want := range []string{"[SYSTEM]", "be brief"} {
		if !strings.Contains(rule, want) {
			t.Errorf("group rule missing %q:\n%s", want, rule)
		}
	}
	prompt := f.prompts[0]
	for _, want := range []string{"[CONVERSATION]", "user: hi"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "be brief") {
		t.Errorf("system content must not be duplicated in message prompt: %s", prompt)
	}
	if len(f.authTokens) == 0 || f.authTokens[0] != "Bearer tok-111263" {
		t.Fatalf("auth tokens = %v", f.authTokens)
	}
	if q, _ := p.SophteamQuota("111263"); q != 80.56 {
		t.Fatalf("quota = %v", q)
	}
}

// createdCh 返回最近创建的群聊 id（测试用）。
func (f *fakeSophteam) createdCh() string {
	if len(f.createdChID) == 0 {
		return ""
	}
	return f.createdChID[0]
}

func TestSophteamStream(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","stream":true,"stream_options":{"include_usage":true},"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "event-stream") {
		t.Fatalf("content-type=%q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"role":"assistant"`) || !strings.Contains(body, `"content":"OK"`) {
		t.Fatalf("stream missing content:\n%s", body)
	}
	if !strings.Contains(body, `"finish_reason":"stop"`) || !strings.Contains(body, `"usage"`) || !strings.Contains(body, "data: [DONE]") {
		t.Fatalf("stream missing finish/usage/done:\n%s", body)
	}
}

func TestSophteamTools(t *testing.T) {
	f := newFakeSophteam()
	f.replyFunc = func(prompt string) string {
		if strings.Contains(prompt, "[TOOL PROTOCOL]") && strings.Contains(prompt, "get_weather") && !strings.Contains(prompt, "tool tool_call_id=") {
			return "```json\n{\"tool_calls\":[{\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"get_weather\",\"arguments\":{\"city\":\"北京\"}}}]}\n```"
		}
		return "北京今天晴，25 度。"
	}
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	tools := `[{"type":"function","function":{"name":"get_weather","description":"查天气","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]`
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"北京天气?"}],"tools":`+tools+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	ch := out["choices"].([]any)[0].(map[string]any)
	if ch["finish_reason"] != "tool_calls" {
		t.Fatalf("finish_reason = %v body=%s", ch["finish_reason"], rec.Body.String())
	}
	msg := ch["message"].(map[string]any)
	tcs := msg["tool_calls"].([]any)
	if len(tcs) != 1 {
		t.Fatalf("tool_calls = %+v", tcs)
	}
	tc := tcs[0].(map[string]any)
	fn := tc["function"].(map[string]any)
	if tc["id"] != "call_1" || fn["name"] != "get_weather" || fn["arguments"] != `{"city":"北京"}` {
		t.Fatalf("tool call = %+v", tc)
	}

	// 第二轮：带 tool 结果，Agent 应返回正文。
	rec2 := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"北京天气?"},{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"北京\"}"}}]},{"role":"tool","tool_call_id":"call_1","content":"晴 25 度"}],"tools":`+tools+`}`)
	if rec2.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	var out2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &out2)
	ch2 := out2["choices"].([]any)[0].(map[string]any)
	msg2 := ch2["message"].(map[string]any)
	if msg2["content"] != "北京今天晴，25 度。" || ch2["finish_reason"] != "stop" {
		t.Fatalf("round2 = %s", rec2.Body.String())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(f.prompts[1], "tool tool_call_id=call_1: 晴 25 度") {
		t.Fatalf("round2 prompt missing tool result:\n%s", f.prompts[1])
	}
}

func TestSophteamToolsStream(t *testing.T) {
	f := newFakeSophteam()
	f.reply = `{"tool_calls":[{"id":"call_9","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"上海\"}"}}]}`
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	tools := `[{"type":"function","function":{"name":"get_weather","parameters":{"type":"object"}}}]`
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","stream":true,"messages":[{"role":"user","content":"天气"}],"tools":`+tools+`}`)
	body := rec.Body.String()
	if !strings.Contains(body, `"tool_calls"`) || !strings.Contains(body, `"get_weather"`) || !strings.Contains(body, `"finish_reason":"tool_calls"`) {
		t.Fatalf("tool stream body:\n%s", body)
	}
}

func TestSophteamAnthropicMessages(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/messages", `{"model":"sophteam/deepseek-v4.1-flash-1017","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["type"] != "message" || out["role"] != "assistant" {
		t.Fatalf("resp = %s", rec.Body.String())
	}
	content := out["content"].([]any)
	if len(content) == 0 || content[0].(map[string]any)["text"] != "OK" {
		t.Fatalf("content = %+v", content)
	}
}

func TestSophteamResponses(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/responses", `{"model":"sophteam/deepseek-v4.1-flash-1017","input":"hi"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "OK") {
		t.Fatalf("resp = %s", rec.Body.String())
	}
}

func TestSophteamModelListAndDisabled(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: false}, nil)
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "sophteam_disabled") {
		t.Fatalf("disabled: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodGet, "/v1/models", "")
	if strings.Contains(rec.Body.String(), "sophteam/deepseek-v4.1-flash-1017") {
		t.Fatalf("disabled model list should not include sophteam models")
	}

	h2, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, nil)
	rec = doReq(h2, http.MethodGet, "/v1/models", "")
	for _, d := range sophteamModelDefs {
		if !strings.Contains(rec.Body.String(), d.ID) {
			t.Errorf("model list missing %s", d.ID)
		}
	}
}

func TestSophteamOnlyMode(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true, OnlyMode: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "sophteam_only_mode") {
		t.Fatalf("only mode: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodPost, "/v1/images/generations", `{"prompt":"cat"}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "sophteam_only_mode") {
		t.Fatalf("only mode image: %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodGet, "/v1/models", "")
	if !strings.Contains(rec.Body.String(), "sophteam/deepseek-v4.1-flash-1017") || strings.Contains(rec.Body.String(), "DeepSeek-Flash") {
		t.Fatalf("only mode models = %s", rec.Body.String())
	}
	// auto/空模型在 only 模式落到 sophteam/deepseek
	rec = doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"auto","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("only mode auto: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSophteamAccountSelection(t *testing.T) {
	f := newFakeSophteam()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	client := sophnet.New()
	client.SetHosts("http://127.0.0.1:1", "http://127.0.0.1:1", "http://127.0.0.1:1")
	p := pool.New("")
	for _, a := range []struct{ uid, tok string }{{"a", "tok-a"}, {"b", "tok-b"}, {"c", "tok-c"}} {
		p.Add(&auth.Auth{Data: auth.Data{UID: a.uid, Token: a.tok, Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano)}})
	}
	p.SetBalanceDetail("a", 5, 100) // 有普通余额：不应优先
	p.SetBalanceDetail("b", -1, 80) // 普通余额 <=0 且有受限额度：应优先
	p.SetBalanceDetail("c", -1, 0)  // 无受限额度：不可选
	h := NewHandler(Config{Pool: p, Upstream: client, Sophteam: SophteamConfig{Enabled: true, BaseURL: srv.URL, PollInterval: 5 * time.Millisecond, Timeout: 5 * time.Second, MaxAttempts: 1}})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	got := f.authTokens
	f.mu.Unlock()
	if len(got) == 0 || got[0] != "Bearer tok-b" {
		t.Fatalf("selected token = %v, want tok-b", got)
	}

	// 白名单指定 a（即使有普通余额）也只用 a。
	h2 := NewHandler(Config{Pool: p, Upstream: client, Sophteam: SophteamConfig{Enabled: true, BaseURL: srv.URL, PollInterval: 5 * time.Millisecond, Timeout: 5 * time.Second, MaxAttempts: 1, AccountUIDs: []string{"a"}}})
	f.mu.Lock()
	f.authTokens = nil
	f.mu.Unlock()
	rec = doReq(h2, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("whitelist status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	got = f.authTokens
	f.mu.Unlock()
	if len(got) == 0 || got[0] != "Bearer tok-a" {
		t.Fatalf("whitelist selected token = %v, want tok-a", got)
	}
}

func TestSophteamNoRestrictedAccount(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, nil) // 没有余额快照
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "no_sophteam_account") {
		t.Fatalf("no account: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSophteamRequestLogChannel(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	dir := t.TempDir()
	rec := reqlog.New(reqlog.Config{Dir: dir, Enabled: false})
	defer rec.Close()
	h.cfg.RequestLog = rec
	r := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if r.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", r.Code, r.Body.String())
	}
	snap := rec.Snapshot()
	if len(snap.Recent) == 0 {
		t.Fatal("no recent events")
	}
	ev := snap.Recent[len(snap.Recent)-1]
	if ev.Channel != "sophteam" || ev.Model != "sophteam/deepseek-v4.1-flash-1017" {
		t.Fatalf("event = %+v", ev)
	}
	if flt := (reqlog.Filter{Channel: "sophteam"}); !flt.Match(ev) {
		t.Fatal("filter channel=sophteam should match")
	}
	if flt := (reqlog.Filter{Channel: "sophnet"}); flt.Match(ev) {
		t.Fatal("filter channel=sophnet should not match sophteam event")
	}
}

func TestSophteamPromptAndParse(t *testing.T) {
	req := &sophteamChatReq{
		Messages: []sophteamMessage{
			{Role: "system", Content: json.RawMessage(`"sys"`)},
			{Role: "user", Content: json.RawMessage(`[{"type":"text","text":"hello"},{"type":"image_url","image_url":{"url":"x"}}]`)},
			{Role: "assistant", ToolCalls: []sophteamToolCall{{ID: "call_1", Type: "function", Function: struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}{Name: "f", Arguments: "{}"}}}},
			{Role: "tool", ToolCallID: "call_1", Content: json.RawMessage(`"result"`)},
		},
		Tools:          []sophteamTool{{Type: "function"}},
		ToolChoice:     "required",
		ResponseFormat: map[string]any{"type": "json_object"},
	}
	sysP, msgP := buildSophteamPrompt(req)
	for _, want := range []string{"[SYSTEM]\nsys", "只输出一个合法的 JSON 对象"} {
		if !strings.Contains(sysP, want) {
			t.Errorf("system prompt missing %q:\n%s", want, sysP)
		}
	}
	for _, want := range []string{"hello[image omitted]", "assistant tool_call id=call_1 name=f arguments={}", "tool tool_call_id=call_1: result", "[TOOLS]", "本次请求必须调用至少一个工具"} {
		if !strings.Contains(msgP, want) {
			t.Errorf("message prompt missing %q:\n%s", want, msgP)
		}
	}
	// 工具定义必须排在对话之后（落在最近可见窗口内）。
	if strings.Index(msgP, "[TOOLS]") < strings.Index(msgP, "[CONVERSATION]") {
		t.Errorf("[TOOLS] must follow [CONVERSATION]:\n%s", msgP)
	}

	cases := []struct {
		in    string
		calls int
		text  string
	}{
		{`{"tool_calls":[{"id":"c1","function":{"name":"a","arguments":"{\"x\":1}"}}]}`, 1, ""},
		{"```json\n{\"tool_calls\":[{\"name\":\"b\",\"arguments\":{\"y\":2}}]}\n```", 1, ""},
		{"我来查一下。\n{\"tool_calls\":[{\"id\":\"c2\",\"function\":{\"name\":\"c\",\"arguments\":\"{}\"}}]}", 1, "我来查一下。"},
		{"普通回答", 0, "普通回答"},
	}
	for _, c := range cases {
		text, calls := parseSophteamReply(c.in, true)
		if len(calls) != c.calls || text != c.text {
			t.Errorf("parse %q => text=%q calls=%d, want text=%q calls=%d", c.in, text, len(calls), c.text, c.calls)
		}
	}
	if _, calls := parseSophteamReply(`{"tool_calls":[{"id":"c1","function":{"name":"a","arguments":"{}"}}]}`, false); calls != nil {
		t.Error("without tools, JSON must not be parsed as tool_calls")
	}
}

func TestSophteamReasoningReplyTextUnchanged(t *testing.T) {
	// 无 tools 时，即使回复是 JSON 文本也原样返回（不能误判成 tool_calls）。
	f := newFakeSophteam()
	f.reply = `{"answer":42}`
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"输出 JSON"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{\"answer\":42}`) {
		t.Fatalf("resp = %s", rec.Body.String())
	}
}

var _ = io.Discard

// Anthropic Messages + tools：tool_calls 应转换成 tool_use 内容块。
func TestSophteamAnthropicTools(t *testing.T) {
	f := newFakeSophteam()
	f.reply = `{"tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"北京\"}"}}]}`
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/messages",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","max_tokens":100,"messages":[{"role":"user","content":"北京天气?"}],"tools":[{"name":"get_weather","description":"查天气","input_schema":{"type":"object","properties":{"city":{"type":"string"}}}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["stop_reason"] != "tool_use" {
		t.Fatalf("stop_reason = %v body=%s", out["stop_reason"], rec.Body.String())
	}
	content := out["content"].([]any)
	found := false
	for _, b := range content {
		bm := b.(map[string]any)
		if bm["type"] == "tool_use" && bm["name"] == "get_weather" {
			found = true
			inp := bm["input"].(map[string]any)
			if inp["city"] != "北京" {
				t.Fatalf("tool_use input = %+v", inp)
			}
		}
	}
	if !found {
		t.Fatalf("missing tool_use block: %s", rec.Body.String())
	}
	f.mu.Lock()
	prompt := f.prompts[0]
	f.mu.Unlock()
	if !strings.Contains(prompt, "get_weather") || !strings.Contains(prompt, "[TOOL PROTOCOL]") {
		t.Fatalf("prompt missing tool def:\n%s", prompt)
	}
}

func TestSophteamAnthropicStream(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/messages",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"event: message_start", "event: content_block_delta", `"text":"OK"`, "event: message_stop"} {
		if !strings.Contains(body, want) {
			t.Errorf("anthropic stream missing %q:\n%s", want, body)
		}
	}
}

// 模型目录：13 个模型、1M 上下文、思考强度与别名解析；不带 sophteam 前缀的名字不误判。
func TestSophteamModelCatalog(t *testing.T) {
	if len(sophteamModelDefs) != 13 {
		t.Fatalf("model defs = %d, want 13", len(sophteamModelDefs))
	}
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, nil)
	rec := doReq(h, http.MethodGet, "/v1/models", "")
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, m := range out.Data {
		if id, _ := m["id"].(string); strings.HasPrefix(id, "sophteam/") {
			byID[id] = m
		}
	}
	if len(byID) != 13 {
		t.Fatalf("sophteam models in /v1/models = %d", len(byID))
	}
	for id, m := range byID {
		if m["context_length"].(float64) != 1000000 {
			t.Errorf("%s context_length = %v, want 1e6", id, m["context_length"])
		}
		if m["max_output_tokens"].(float64) != 48000 {
			t.Errorf("%s max_output_tokens = %v", id, m["max_output_tokens"])
		}
	}
	// 面板模型条目：price_known 按实际 ≈ 单价映射（4 个 tier 模型未定价）。
	for _, m := range h.Models() {
		id, _ := m["id"].(string)
		if !strings.HasPrefix(id, "sophteam/") {
			continue
		}
		want := hasSophteamPrice(id)
		if got, _ := m["price_known"].(bool); got != want {
			t.Errorf("%s price_known = %v, want %v", id, got, want)
		}
	}
	if byID["sophteam/tier-professional"]["reasoning"].(bool) {
		t.Error("tier-professional should not be reasoning")
	}
	if !byID["sophteam/deepseek-v4.1-flash-1017"]["reasoning"].(bool) {
		t.Error("deepseek-v4.1-flash-1017 should be reasoning")
	}

	// 别名解析：带前缀才认；不带前缀不认（避免和普通模型名冲突）。
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"sophteam/deepseek", "model-dfmodel", true},
		{"sophteam/model-dfmodel", "model-dfmodel", true},
		{"sophteam/deepseek-v4.1-flash-1017", "model-dfmodel", true},
		{"sophteam/GLM-5.3", "model-glm-5-3", true},
		{"sophteam/巅峰", "model-cmodel", true},
		{"sophteam/auto", "model-dfmodel", true},
		{"sophteam", "model-dfmodel", true},
		{"sophteam/tier-efficient", "tier-efficient", true},
		{"sophteam/commander", "model-dfmodel", true},
		{"sophteam:nope", "", false},
		{"DeepSeek-Flash", "", false},
		{"qwen3.8-max", "", false},
		{"deepseek", "", false},
		{"", "", false},
		{"auto", "", false},
	}
	for _, c := range cases {
		def, ok := resolveSophteamModel(c.in)
		if ok != c.ok || (ok && def.ModelID != c.want) {
			t.Errorf("resolve(%q) = %q ok=%v, want %q ok=%v", c.in, def.ModelID, ok, c.want, c.ok)
		}
	}

	// 思考强度映射：OpenAI reasoning_effort → Sophteam effort（peak 支持 low/medium/high/max）。
	peak := sophteamModelDefs[0]
	for raw, want := range map[string]string{
		"": "default", "auto": "default", "minimal": "low", "low": "low", "medium": "medium",
		"high": "high", "xhigh": "max", "max": "max", "none": "default", "bogus": "default",
	} {
		if got := normalizeSophteamEffort(peak, raw); got != want {
			t.Errorf("effort(%q) = %q, want %q", raw, got, want)
		}
	}
	// 模型不支持档位时就近收敛；无思考强度的模型固定 default。
	qwen := sophteamModelDefs[5] // qwen3.8-max: low/medium
	if got := normalizeSophteamEffort(qwen, "high"); got != "medium" {
		t.Errorf("qwen high → %q, want medium", got)
	}
	if got := normalizeSophteamEffort(sophteamModelDefs[2], "max"); got != "default" {
		t.Errorf("tier-professional max → %q, want default", got)
	}
}

// 专用 Agent：创建/复用、按请求切换模型、设置/重置思考强度。
func TestSophteamDedicatedAgentSettings(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true, DedicatedAgent: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	findBridge := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		for id, name := range f.agentNames {
			if name == "sophnet2api Bridge" {
				return id
			}
		}
		return ""
	}
	// 1) 选 glm-5.3 + xhigh → 创建专用 Agent，模型 model-glm-5-3，effort max。
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/glm-5.3","reasoning_effort":"xhigh","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	aid := findBridge()
	if aid == "" {
		t.Fatal("dedicated agent not created")
	}
	f.mu.Lock()
	if len(f.createdAgents) != 1 || f.createdAgents[0]["name"] != "sophnet2api Bridge" {
		t.Fatalf("createdAgents = %+v", f.createdAgents)
	}
	if f.agentModel[aid] != "model-glm-5-3" || f.agentEffort[aid] != "max" {
		t.Fatalf("agent state model=%s effort=%s", f.agentModel[aid], f.agentEffort[aid])
	}
	f.mu.Unlock()

	// 2) 同模型、不传 reasoning_effort → effort 回到 default；复用同一个专用 Agent。
	rec = doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/glm-5.3","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	if len(f.createdAgents) != 1 {
		t.Fatalf("agent recreated: %d", len(f.createdAgents))
	}
	if f.agentModel[aid] != "model-glm-5-3" || f.agentEffort[aid] != "default" {
		t.Fatalf("after reset model=%s effort=%s", f.agentModel[aid], f.agentEffort[aid])
	}
	f.mu.Unlock()

	// 3) 换模型 deepseek-v4.1-flash-1017 + reasoning_effort=high → 模型 model-dfmodel、effort high。
	rec = doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","reasoning_effort":"high","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	if f.agentModel[aid] != "model-dfmodel" || f.agentEffort[aid] != "high" {
		t.Fatalf("after model switch model=%s effort=%s", f.agentModel[aid], f.agentEffort[aid])
	}
	f.mu.Unlock()

	// 4) 选不支持思考强度的 tier-professional + reasoning_effort=max → effort 固定 default。
	rec = doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/tier-professional","reasoning_effort":"max","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	if f.agentModel[aid] != "tier-professional" || f.agentEffort[aid] != "default" {
		t.Fatalf("after non-reasoning model model=%s effort=%s", f.agentModel[aid], f.agentEffort[aid])
	}
	f.mu.Unlock()
}

// 思考文本（run.steps_detail）→ reasoning_content（OpenAI）/ thinking（Anthropic）。
func TestSophteamReasoningContent(t *testing.T) {
	f := newFakeSophteam()
	f.thinking = "先想一下再回答"
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	msg := out["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if msg["reasoning_content"] != "先想一下再回答" || msg["content"] != "OK" {
		t.Fatalf("msg = %+v", msg)
	}
	// 流式：reasoning_content 在 content 之前。
	rec = doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	body := rec.Body.String()
	ri, ci := strings.Index(body, "reasoning_content"), strings.Index(body, `"content":"OK"`)
	if ri < 0 || ci < 0 || ri > ci {
		t.Fatalf("stream reasoning/content order:\n%s", body)
	}
	// Anthropic：thinking 块。
	rec = doReq(h, http.MethodPost, "/v1/messages",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","max_tokens":100,"messages":[{"role":"user","content":"hi"}]}`)
	var anth map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &anth)
	foundThinking := false
	for _, b := range anth["content"].([]any) {
		bm := b.(map[string]any)
		if bm["type"] == "thinking" && bm["thinking"] == "先想一下再回答" {
			foundThinking = true
		}
	}
	if !foundThinking {
		t.Fatalf("anthropic content missing thinking: %s", rec.Body.String())
	}
}

func TestSophteamLongPromptChunked(t *testing.T) {
	f := newFakeSophteam()
	f.maxSendChars = 8000 // 模拟上游限制：超 8000 字符返回 422
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	big := strings.Repeat("中文内容", 5000) // 20000 字符
	body, _ := json.Marshal(map[string]any{
		"model":    "sophteam/deepseek-v4.1-flash-1017",
		"messages": []map[string]any{{"role": "user", "content": big + " END-MARKER"}},
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	sends := append([]map[string]any(nil), f.sendBody...)
	f.mu.Unlock()
	if len(sends) < 3 {
		t.Fatalf("expected chunked sends, got %d", len(sends))
	}
	for i, s := range sends {
		text, _ := s["text"].(string)
		if n := len([]rune(text)); n > 8000 {
			t.Fatalf("send %d too long: %d", i, n)
		}
		_, hasMention := s["mentions"]
		isLast := i == len(sends)-1
		if isLast != hasMention {
			t.Fatalf("send %d mention=%v, want %v", i, hasMention, isLast)
		}
	}
	last, _ := sends[len(sends)-1]["text"].(string)
	if !strings.Contains(last, "END-MARKER") {
		t.Fatalf("last chunk missing tail: %q", last[max(0, len(last)-80):])
	}
}

func TestSophteamFirstErrorPreserved(t *testing.T) {
	f := newFakeSophteam()
	f.runFail = true
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true, MaxAttempts: 3}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code == http.StatusOK {
		t.Fatalf("expected failure")
	}
	if strings.Contains(rec.Body.String(), "no_sophteam_account") || strings.Contains(rec.Body.String(), "sophteam_account_busy") {
		t.Fatalf("first real error was overwritten: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "sophteam_error") {
		t.Fatalf("want sophteam_error, got %s", rec.Body.String())
	}
}

func TestSophteamConcurrentWaitForAccount(t *testing.T) {
	f := newFakeSophteam()
	f.sendDelay = 60 * time.Millisecond
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true, MaxConcurrency: 3, MaxAttempts: 1}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	const n = 3
	results := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doReq(h, http.MethodPost, "/v1/chat/completions",
				`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
			results <- rec.Code
		}()
	}
	wg.Wait()
	close(results)
	for code := range results {
		if code != http.StatusOK {
			t.Fatalf("concurrent request failed with %d", code)
		}
	}
}

func TestSophteamStripPlatformArtifacts(t *testing.T) {
	if got, _ := parseSophteamReply("1006<!-- sophteam-attention: result -->", false); got != "1006" {
		t.Fatalf("strip = %q", got)
	}
	if got, _ := parseSophteamReply("a<!-- x -->b", false); got != "ab" {
		t.Fatalf("strip mid = %q", got)
	}
	if got, _ := parseSophteamReply("plain", false); got != "plain" {
		t.Fatalf("plain = %q", got)
	}
}

func TestSophteamWaitingUserFastFail(t *testing.T) {
	f := newFakeSophteam()
	f.waitingUser = true
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true, PollInterval: 5 * time.Millisecond, Timeout: 10 * time.Second}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	t0 := time.Now()
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "agent_waiting_user") {
		t.Fatalf("waiting_user: %d %s", rec.Code, rec.Body.String())
	}
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("fast-fail took %v, want <5s", d)
	}
	f.mu.Lock()
	stopped := append([]string(nil), f.stopped...)
	f.mu.Unlock()
	if len(stopped) == 0 {
		t.Fatalf("expected StopAgent called")
	}
}

// 复用群聊：连续两次请求只建一次群聊，且每轮结束清理消息。
func TestSophteamChannelReuseAndCleanup(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	body := `{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"system","content":"SYS-RULE"},{"role":"user","content":"hi"}]}`
	for i := 0; i < 3; i++ {
		if rec := doReq(h, http.MethodPost, "/v1/chat/completions", body); rec.Code != http.StatusOK {
			t.Fatalf("req %d: %d %s", i, rec.Code, rec.Body.String())
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.created) != 1 {
		t.Fatalf("channel created %d times, want 1 (reuse)", len(f.created))
	}
	if len(f.deleted) != 0 {
		t.Fatalf("channel deleted %d times, want 0 (reuse)", len(f.deleted))
	}
	// 群规则写入系统约束。
	chID := f.createdChID[0]
	if !strings.Contains(f.rules[chID], "SYS-RULE") {
		t.Fatalf("group rule missing SYS-RULE: %q", f.rules[chID])
	}
	// 每轮结束清理消息（3 轮都清理过，含回复消息）。
	if len(f.deletedMsgs) == 0 {
		t.Fatalf("expected channel message cleanup after each run")
	}
	// 每轮消息都带对话（用同一个群）。
	if len(f.prompts) != 3 {
		t.Fatalf("prompts = %d, want 3", len(f.prompts))
	}
	for _, p := range f.prompts {
		if !strings.Contains(p, "user: hi") {
			t.Fatalf("prompt missing conversation: %q", p)
		}
	}
}

// 额度耗尽（model_budget_exhausted）应返回明确的 503 sophteam_quota_exhausted（而非 502 agent_waiting_user）。
func TestSophteamBudgetExhausted(t *testing.T) {
	f := newFakeSophteam()
	f.budgetExhausted = true
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true, PollInterval: 5 * time.Millisecond, Timeout: 10 * time.Second}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions",
		`{"model":"sophteam/deepseek-v4.1-flash-1017","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "sophteam_quota_exhausted") {
		t.Fatalf("budget exhausted: %d %s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	stopped := len(f.stopped)
	f.mu.Unlock()
	if stopped == 0 {
		t.Fatal("expected StopAgent called on budget exhausted")
	}
}

// 工具定义必须落在 prompt 尾部（最后一片，最近可见窗口内）。
func TestSophteamToolsAfterConversation(t *testing.T) {
	f := newFakeSophteam()
	h, _ := newSophteamTestHandler(t, f, SophteamConfig{Enabled: true}, func(p *pool.Pool) {
		p.SetBalanceDetail("111263", -1, 50)
	})
	big := strings.Repeat("长文内容", 4000) // 16000 字符 -> 3 片
	body, _ := json.Marshal(map[string]any{
		"model":    "sophteam/deepseek-v4.1-flash-1017",
		"messages": []map[string]any{{"role": "user", "content": big}},
		"tools": []map[string]any{{"type": "function", "function": map[string]any{
			"name": "get_weather", "description": "天气", "parameters": map[string]any{"type": "object"},
		}}},
	})
	rec := doReq(h, http.MethodPost, "/v1/chat/completions", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	f.mu.Lock()
	sends := append([]map[string]any(nil), f.sendBody...)
	f.mu.Unlock()
	if len(sends) < 2 {
		t.Fatalf("expected chunked sends, got %d", len(sends))
	}
	last, _ := sends[len(sends)-1]["text"].(string)
	if !strings.Contains(last, "[TOOLS]") || !strings.Contains(last, "[TOOL PROTOCOL]") {
		t.Fatalf("tools must be in the last chunk (visible window): tail=%q", last[max(0, len(last)-200):])
	}
	for i := 0; i < len(sends)-1; i++ {
		if txt, _ := sends[i]["text"].(string); strings.Contains(txt, "[TOOLS]") {
			t.Fatalf("chunk %d should not contain [TOOLS]", i)
		}
	}
}
