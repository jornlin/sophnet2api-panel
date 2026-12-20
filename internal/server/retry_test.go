package server

import (
	"encoding/json"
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

func okChatJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "cmpl-1", "object": "chat.completion", "created": 1, "model": "upstream-internal",
		"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "你好"}, "finish_reason": "stop"}},
		"usage":   map[string]any{"prompt_tokens": 5, "completion_tokens": 7, "total_tokens": 12},
	})
}

func retryTestHandler(t *testing.T, upURL string, nAccounts, maxRotate, busyRotate int, rec *reqlog.Recorder) *Handler {
	t.Helper()
	client := sophnet.New()
	client.SetHosts(upURL, upURL, upURL)
	p := pool.New("")
	for i := 0; i < nAccounts; i++ {
		id := "10000" + string(rune('1'+i))
		p.Add(&auth.Auth{Data: auth.Data{
			UID: id, Nickname: "号" + id, Token: "tok-" + id, APIKey: "scak-" + id,
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
		}})
	}
	return NewHandler(Config{
		Pool: p, Upstream: client, MaxRotate: maxRotate, BusyRotate: busyRotate,
		RetryDelay: time.Millisecond, RetryMaxDelay: 5 * time.Millisecond,
		RequestLog: rec,
	})
}

// 上游 400 不再 fail-fast：换下一个号重试，并记录逐次尝试轨迹。
func TestRetry400SwitchesAccountAndRecordsTrail(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":11101,"message":"请求有误，请重试"}`))
			return
		}
		okChatJSON(w)
	}))
	defer srv.Close()
	rec := reqlog.New(reqlog.Config{})
	h := retryTestHandler(t, srv.URL, 2, 2, 0, rec)
	resp := post(t, h, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
	}
	snap := rec.Snapshot()
	if len(snap.Recent) != 1 {
		t.Fatalf("recent = %d, want 1", len(snap.Recent))
	}
	ev := snap.Recent[0]
	if ev.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", ev.Attempts)
	}
	if len(ev.Trail) != 2 {
		t.Fatalf("trail len = %d, want 2", len(ev.Trail))
	}
	if ev.Trail[0].Status != http.StatusBadRequest || ev.Trail[0].Kind != "client" {
		t.Errorf("trail[0] = %+v, want 400/client", ev.Trail[0])
	}
	if ev.Trail[1].Status != http.StatusOK {
		t.Errorf("trail[1] = %+v, want 200", ev.Trail[1])
	}
}

// 重试预算耗尽后保留上游状态码与原文（而不是一律 503）。
func TestRetryExhaustedReturnsUpstreamStatus(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"status":422,"message":"参数不合法-测试标记"}`))
	}))
	defer srv.Close()
	rec := reqlog.New(reqlog.Config{})
	h := retryTestHandler(t, srv.URL, 3, 2, 0, rec)
	resp := post(t, h, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if resp.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "参数不合法-测试标记") {
		t.Errorf("body missing upstream message: %s", resp.Body.String())
	}
	if calls != 2 {
		t.Errorf("upstream calls = %d, want 2 (MaxRotate=2)", calls)
	}
	ev := rec.Snapshot().Recent[0]
	if ev.Attempts != 2 || len(ev.Trail) != 2 || ev.Trail[1].Status != http.StatusUnprocessableEntity {
		t.Errorf("event attempts/trail = %+v", ev)
	}
}

// 429 使用宽预算（MaxRotate + BusyRotate）：MaxRotate=1 + BusyRotate=2 时最多试 3 个号。
func TestRetry429UsesBusyBudget(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n <= 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"status":4008,"message":"rate limit"}`))
			return
		}
		okChatJSON(w)
	}))
	defer srv.Close()
	rec := reqlog.New(reqlog.Config{})
	h := retryTestHandler(t, srv.URL, 3, 1, 2, rec)
	resp := post(t, h, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
	}
	if calls != 3 {
		t.Errorf("upstream calls = %d, want 3", calls)
	}
	ev := rec.Snapshot().Recent[0]
	if ev.Attempts != 3 {
		t.Errorf("attempts = %d, want 3", ev.Attempts)
	}
	if len(ev.Trail) != 3 || ev.Trail[0].Status != http.StatusTooManyRequests || ev.Trail[1].Kind != "soft_rate" {
		t.Errorf("trail = %+v", ev.Trail)
	}
}

// 请求记录按是否发生过换号重试筛选，Attempts 参与 Raw 关键词与排序。
func TestRetryFilterAndTrailSearch(t *testing.T) {
	rec := reqlog.New(reqlog.Config{})
	base := time.Now().Add(-time.Minute)
	rec.Record(reqlog.Event{Time: base, RequestID: "one", Model: "m", Status: 200, OK: true, Outcome: reqlog.OutcomeSuccess, Attempts: 1})
	rec.Record(reqlog.Event{
		Time: base.Add(time.Second), RequestID: "two", Model: "m", Status: 200, OK: true, Outcome: reqlog.OutcomeSuccess, Attempts: 2,
		Trail: []reqlog.Attempt{
			{Account: "号A(100001)", Status: 400, Kind: "client", Msg: "请求有误"},
			{Account: "号B(100002)", Status: 200},
		},
	})
	var yes, no, miss reqlog.Filter
	yes.Retried = "yes"
	no.Retried = "no"
	miss.Raw = "400"
	var yn, nn, mn int
	for _, e := range rec.Snapshot().Recent {
		if yes.Match(e) {
			yn++
		}
		if no.Match(e) {
			nn++
		}
		if miss.Match(e) {
			mn++
		}
	}
	if yn != 1 || nn != 1 || mn != 1 {
		t.Fatalf("retried yes=%d no=%d raw400=%d, want 1/1/1", yn, nn, mn)
	}
}
