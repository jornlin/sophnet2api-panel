package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 422「API Key已被禁用」：该账号应立即被禁用（而非当普通 4xx 不罚号），并换号重试到可用账号成功。
func TestDead422DisablesAccountAndSwitches(t *testing.T) {
	var deadHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.Header.Get("Authorization"), "scak-dead") {
			deadHits++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"status":20014,"error":{"code":"APIKEY_DISABLED","message":"API Key已被禁用"}}`))
			return
		}
		okChatJSON(w)
	}))
	defer srv.Close()
	client := sophnet.New()
	client.SetHosts(srv.URL, srv.URL, srv.URL)
	p := pool.New("")
	for _, id := range []string{"dead", "good"} {
		p.Add(&auth.Auth{Data: auth.Data{
			UID: id, Nickname: id, Token: "tok-" + id, APIKey: "scak-" + id,
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
		}})
	}
	lim := p.Limits()
	lim.SelectionStrategy = pool.StrategyLRU
	lim.SkipEmptyBalance = false
	p.ApplyLimits(lim)
	h := NewHandler(Config{Pool: p, Upstream: client, MaxRotate: 3, BusyRotate: 6, RetryDelay: time.Millisecond, RetryMaxDelay: 5 * time.Millisecond})
	// 连续多次请求：dead 号只该被命中一次，之后被禁用不再选中
	for i := 0; i < 4; i++ {
		rec := post(t, h, "/v1/chat/completions", `{"model":"DeepSeek-Flash","messages":[{"role":"user","content":"hi"}]}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("req %d status=%d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	st, _ := p.Status("dead")
	if !st.Disabled {
		t.Fatalf("dead account not disabled after 422 account_dead: %+v", st)
	}
	if !strings.Contains(st.Reason, "422") {
		t.Fatalf("disabled reason = %q", st.Reason)
	}
	if deadHits == 0 {
		t.Fatal("expected dead account to be tried at least once")
	}
	if deadHits > 1 {
		t.Fatalf("dead account tried %d times; should be disabled after first 422", deadHits)
	}
}
