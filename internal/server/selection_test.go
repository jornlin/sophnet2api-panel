package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/session"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 会话粘住的账号余额已知 <=0 时，选号必须解绑并改选余额正常的账号。
func TestStickyUnbindsOnZeroBalance(t *testing.T) {
	var mu sync.Mutex
	var hit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hit = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Unlock()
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
	p.SetBalance("100002", 0) // 粘住的号余额已知为 0
	p.SetBalance("100001", 5)
	sess := session.New(session.Config{Enabled: true, TTL: time.Hour})
	defer sess.Stop()
	h := NewHandler(Config{
		Pool: p, Upstream: client, Session: sess,
		MaxRotate: 3, BusyRotate: 6, RetryDelay: time.Millisecond, RetryMaxDelay: 5 * time.Millisecond,
	})
	body := `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"balanced sticky test"}]}`
	key := session.ExtractKey([]byte(body))
	sess.Bind(key, "100002")

	rec := post(t, h, "/v1/chat/completions", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	got := hit
	mu.Unlock()
	if got != "scak-100001" {
		t.Fatalf("hit %q, want scak-100001 (sticky zero-balance account must be skipped)", got)
	}
	if uid, ok := sess.Resolve(key); !ok || uid != "100001" {
		t.Fatalf("session rebind = %q %v, want 100001", uid, ok)
	}
}

// 余额最少优先策略端到端：两个可用账号，请求应落到余额更低的那个。
func TestBalanceLowPicksLowerBalance(t *testing.T) {
	var mu sync.Mutex
	var hit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hit = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Unlock()
		okChatJSON(w)
	}))
	defer srv.Close()
	client := sophnet.New()
	client.SetHosts(srv.URL, srv.URL, srv.URL)
	p := pool.New("")
	for _, id := range []string{"low", "high"} {
		p.Add(&auth.Auth{Data: auth.Data{
			UID: id, Nickname: id, Token: "tok-" + id, APIKey: "scak-" + id,
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
		}})
	}
	lim := p.Limits()
	lim.SelectionStrategy = pool.StrategyBalanceLow
	lim.SkipEmptyBalance = true
	lim.BalanceTTL = time.Minute
	p.ApplyLimits(lim)
	p.SetBalance("low", 0.5)
	p.SetBalance("high", 100)
	h := NewHandler(Config{Pool: p, Upstream: client, MaxRotate: 1, RetryDelay: time.Millisecond})
	rec := post(t, h, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	mu.Lock()
	got := hit
	mu.Unlock()
	if got != "scak-low" {
		t.Fatalf("hit %q, want scak-low", got)
	}
}
