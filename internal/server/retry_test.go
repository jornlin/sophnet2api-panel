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
	"github.com/jornlin/sophnet2api-panel/internal/session"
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

// 504 网关超时同样走宽预算（MaxRotate=1 + BusyRotate=2 时最多试 3 个号）。
func TestRetry504UsesBusyBudget(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n <= 2 {
			w.WriteHeader(http.StatusGatewayTimeout)
			_, _ = w.Write([]byte(`{"message":"gateway timeout"}`))
			return
		}
		okChatJSON(w)
	}))
	defer srv.Close()
	h := retryTestHandler(t, srv.URL, 3, 1, 2, nil)
	resp := post(t, h, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.Code, resp.Body.String())
	}
	if calls != 3 {
		t.Errorf("upstream calls = %d, want 3", calls)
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

// 优先消耗：会话粘性已绑普通账号时，只要优先账号可用，也必须转到优先账号；
// 优先账号全部额度不足冷却后，才回落普通账号。
func TestPriorityOverridesStickyAndFallsBack(t *testing.T) {
	var mu sync.Mutex
	hit := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("Authorization")
		mu.Lock()
		hit[key]++
		mu.Unlock()
		if strings.HasSuffix(key, "scak-100001") {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"message":"余额不足"}`))
			return
		}
		okChatJSON(w)
	}))
	defer srv.Close()
	client := sophnet.New()
	client.SetHosts(srv.URL, srv.URL, srv.URL)
	p := pool.New("")
	for _, id := range []string{"100001", "100002"} {
		p.Add(&auth.Auth{Data: auth.Data{
			UID: id, Nickname: id, Token: "tok-" + id, APIKey: "scak-" + id,
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
		}})
	}
	sess := session.New(session.Config{Enabled: true, TTL: time.Hour})
	defer sess.Stop()
	h := NewHandler(Config{
		Pool: p, Upstream: client, Session: sess,
		MaxRotate: 3, BusyRotate: 6, RetryDelay: time.Millisecond, RetryMaxDelay: 5 * time.Millisecond,
	})
	body := `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`
	counts := func() (p1, p2 int) {
		mu.Lock()
		defer mu.Unlock()
		return hit["Bearer scak-100001"], hit["Bearer scak-100002"]
	}
	reset := func() {
		mu.Lock()
		hit = map[string]int{}
		mu.Unlock()
	}

	// 第一次：无优先号 → 任一账号成功并绑定粘性。
	if resp := post(t, h, "/v1/chat/completions", body); resp.Code != http.StatusOK {
		t.Fatalf("first status = %d, body = %s", resp.Code, resp.Body.String())
	}
	stickyKey := session.ExtractKey([]byte(body))
	if _, ok := sess.Resolve(stickyKey); !ok {
		t.Fatal("session should be bound")
	}

	// 把粘性强制绑到普通号 100002，再把 100001 设为优先。
	// 第一轮随机打到 100001 会触发 402 冷却（12h），先清掉，否则第二轮起手就没有可用优先号。
	p.ClearCooldown("100001")
	sess.Bind(stickyKey, "100002")
	p.SetPriority("100001", true)

	// 第二次：先打优先号 100001（402 → 冷却），同请求内回落 100002 成功。
	reset()
	if resp := post(t, h, "/v1/chat/completions", body); resp.Code != http.StatusOK {
		t.Fatalf("second status = %d, body = %s", resp.Code, resp.Body.String())
	}
	if p1, p2 := counts(); p1 != 1 || p2 != 1 {
		t.Fatalf("second round hits p1=%d p2=%d, want 1/1", p1, p2)
	}
	if st, _ := p.Status("100001"); !st.Cooling {
		t.Fatal("priority account should be cooling after 402")
	}

	// 第三次：优先号冷却中 → 回落粘性普通号，只打 100002。
	reset()
	if resp := post(t, h, "/v1/chat/completions", body); resp.Code != http.StatusOK {
		t.Fatalf("third status = %d, body = %s", resp.Code, resp.Body.String())
	}
	if p1, p2 := counts(); p1 != 0 || p2 != 1 {
		t.Fatalf("third round hits p1=%d p2=%d, want 0/1", p1, p2)
	}
}
