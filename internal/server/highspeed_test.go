package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

const (
	hsBase    = "DeepSeek-V4.1-Flash-1214"
	hsVariant = "deepseek-v4.1-flash-1214-highspeed"
)

// highspeedMockServer 模拟上游：pricing/external-info/v1/models/chat。
// variantUnsupported=true 时，chat 对 highspeed 变体回 400 not supported。
type highspeedMock struct {
	mu                  sync.Mutex
	models              []string
	variantUnsupported  bool
	failVariantAttempts int // 前 N 次变体请求返回 not supported
	captured            []string
}

func (m *highspeedMock) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/open-apis/v1/models/pricing", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"models":[{"modelFamily":"DeepSeek-V4.1-Flash-1214","displayName":"DeepSeek-V4.1-Flash-1214","price":{"rules":[
			{"inputCostPerThousandTokens":0.001,"outputCostPerThousandTokens":0.004,"inputCostPerThousandCachedTokens":0.00002}]}}],"aigcModels":[]}`))
	})
	mux.HandleFunc("/api/public/model-external-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":0,"result":[{"modelFamily":"DeepSeek-V4.1-Flash-1214","title":"DeepSeek-V4.1-Flash-1214",
			"contextWindow":"1000k","enableThinking":true,"inputModalities":["text","image"],"outputModalities":["text"],
			"category":"text","modelType":["文本生成","推理模型"]}]}`))
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		ids := append([]string(nil), m.models...)
		m.mu.Unlock()
		data := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			data = append(data, map[string]any{"id": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		m.mu.Lock()
		m.captured = append(m.captured, in.Model)
		reject := in.Model == hsVariant && (m.variantUnsupported || m.failVariantAttempts > 0)
		if in.Model == hsVariant && m.failVariantAttempts > 0 {
			m.failVariantAttempts--
		}
		m.mu.Unlock()
		if reject {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":400,"msg":"model ` + in.Model + ` is not supported"}`))
			return
		}
		okChatJSON(w)
	})
	return mux
}

func highspeedHandler(t *testing.T, m *highspeedMock, uids []string, prefer bool, list []string, caps map[string][]string) (*Handler, *pool.Pool) {
	t.Helper()
	srv := httptest.NewServer(m.handler())
	t.Cleanup(srv.Close)
	client := sophnet.New()
	client.SetHosts(srv.URL, srv.URL+"/api/open-apis", srv.URL)
	p := pool.New("")
	for _, id := range uids {
		p.Add(&auth.Auth{Data: auth.Data{
			UID: id, Nickname: id, Token: "tok-" + id, APIKey: "scak-" + id,
			Expires: time.Now().Add(48 * time.Hour).Format(time.RFC3339Nano),
		}})
	}
	if _, err := client.RefreshModels(p.Peek(), true); err != nil {
		t.Fatalf("RefreshModels: %v", err)
	}
	for uid, ids := range caps {
		p.SetAccountModels(uid, ids)
	}
	h := NewHandler(Config{
		Pool: p, Upstream: client,
		MaxRotate: 3, BusyRotate: 6,
		RetryDelay: time.Millisecond, RetryMaxDelay: 5 * time.Millisecond,
		PreferHighspeed: prefer, HighspeedModels: list,
	})
	return h, p
}

// 开启 highspeed 优先后：请求基础模型会被改写成 -highspeed 变体（账号支持时）；
// 关闭开关 / 白名单不含该模型时保持基础模型。
func TestPreferHighspeedRoutesToVariant(t *testing.T) {
	body := `{"model":"` + hsBase + `","messages":[{"role":"user","content":"hi"}]}`

	m := &highspeedMock{models: []string{hsBase, hsVariant}}
	h, _ := highspeedHandler(t, m, []string{"a", "b"}, true, []string{hsBase}, map[string][]string{
		"a": {hsBase}, "b": {hsBase, hsVariant},
	})
	resp := post(t, h, "/v1/chat/completions", body)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.Code, resp.Body.String())
	}
	if len(m.captured) != 1 || m.captured[0] != hsVariant {
		t.Fatalf("upstream model = %v, want %s", m.captured, hsVariant)
	}

	// 关闭开关 → 基础模型
	m2 := &highspeedMock{models: []string{hsBase, hsVariant}}
	h2, _ := highspeedHandler(t, m2, []string{"a", "b"}, false, []string{hsBase}, map[string][]string{
		"b": {hsBase, hsVariant},
	})
	resp = post(t, h2, "/v1/chat/completions", body)
	if resp.Code != http.StatusOK || len(m2.captured) != 1 || m2.captured[0] != hsBase {
		t.Fatalf("off: status=%d model=%v", resp.Code, m2.captured)
	}

	// 白名单不包含该模型 → 基础模型
	m3 := &highspeedMock{models: []string{hsBase, hsVariant}}
	h3, _ := highspeedHandler(t, m3, []string{"b"}, true, []string{"Some-Other-Model"}, map[string][]string{
		"b": {hsBase, hsVariant},
	})
	resp = post(t, h3, "/v1/chat/completions", body)
	if resp.Code != http.StatusOK || len(m3.captured) != 1 || m3.captured[0] != hsBase {
		t.Fatalf("whitelist miss: status=%d model=%v", resp.Code, m3.captured)
	}
}

// 账号不支持变体时回落基础模型；变体连续返回 not supported 时也回落基础模型，并记能力负反馈。
func TestHighspeedFallsBackToBase(t *testing.T) {
	body := `{"model":"` + hsBase + `","messages":[{"role":"user","content":"hi"}]}`

	// 账号只支持基础模型（能力已知）→ 直接用基础模型，不尝试变体。
	m := &highspeedMock{models: []string{hsBase, hsVariant}}
	h, _ := highspeedHandler(t, m, []string{"a"}, true, []string{"*"}, map[string][]string{
		"a": {hsBase},
	})
	resp := post(t, h, "/v1/chat/completions", body)
	if resp.Code != http.StatusOK || len(m.captured) != 1 || m.captured[0] != hsBase {
		t.Fatalf("base-only account: status=%d model=%v", resp.Code, m.captured)
	}

	// 能力缓存误报（两个账号都标称支持变体，但上游对变体回 not supported）→ 两次失败后回落基础模型，
	// 负反馈把 b/c 的变体从能力集合里移除，第三个账号 d 用基础模型成功。
	m2 := &highspeedMock{models: []string{hsBase, hsVariant}, variantUnsupported: true}
	h2, p2 := highspeedHandler(t, m2, []string{"b", "c", "d"}, true, []string{"*"}, map[string][]string{
		"b": {hsBase, hsVariant},
		"c": {hsBase, hsVariant},
		"d": {hsBase},
	})
	resp = post(t, h2, "/v1/chat/completions", body)
	if resp.Code != http.StatusOK {
		t.Fatalf("fallback status = %d body = %s", resp.Code, resp.Body.String())
	}
	if got := m2.captured[len(m2.captured)-1]; got != hsBase {
		t.Fatalf("last upstream model = %q, want base; captured=%v", got, m2.captured)
	}
	if p2.AccountCanServe("b", []string{hsVariant}) {
		t.Error("b should lose highspeed capability after not-supported feedback")
	}
	if p2.AccountCanServe("c", []string{hsVariant}) {
		t.Error("c should lose highspeed capability after not-supported feedback")
	}
}

// 请求变体模型本身（直接请求 deepseek-v4.1-flash-1214-highspeed）也能解析并路由。
func TestDirectVariantRequest(t *testing.T) {
	m := &highspeedMock{models: []string{hsBase, hsVariant}}
	h, _ := highspeedHandler(t, m, []string{"b"}, false, nil, map[string][]string{
		"b": {hsBase, hsVariant},
	})
	resp := post(t, h, "/v1/chat/completions", `{"model":"`+hsVariant+`","messages":[{"role":"user","content":"hi"}]}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", resp.Code, resp.Body.String())
	}
	if len(m.captured) != 1 || m.captured[0] != hsVariant {
		t.Fatalf("upstream model = %v", m.captured)
	}
}

// 面板模型载荷带 variant_of / price_known / account_support；/v1/models 带 variant_of。
func TestModelsPayloadExposesVariantAndSupport(t *testing.T) {
	m := &highspeedMock{models: []string{hsBase, hsVariant}}
	h, _ := highspeedHandler(t, m, []string{"a", "b"}, true, nil, map[string][]string{
		"a": {hsBase, hsVariant},
		"b": {hsBase},
	})
	panelModels := h.Models()
	found := false
	for _, entry := range panelModels {
		if entry["id"] == "cn:"+hsVariant {
			found = true
			if entry["variant_of"] != hsBase {
				t.Errorf("variant_of = %v", entry["variant_of"])
			}
			if entry["price_known"] != false {
				t.Errorf("price_known = %v, want false", entry["price_known"])
			}
			if entry["account_support"] != 1 {
				t.Errorf("account_support = %v, want 1", entry["account_support"])
			}
		}
	}
	if !found {
		t.Fatal("variant missing from panel Models()")
	}
	v1 := h.modelList()
	found = false
	for _, entry := range v1 {
		if entry["id"] == "cn:"+hsVariant {
			found = true
			if entry["variant_of"] != hsBase {
				t.Errorf("v1 variant_of = %v", entry["variant_of"])
			}
		}
	}
	if !found {
		t.Fatal("variant missing from /v1/models modelList()")
	}
}
