package sophnet

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// /v1/models 里有、价格目录没有的新模型（如 -highspeed 变体）要补进目录；
// 变体要能从基础模型继承能力字段，并且定价仍标为未知。
func TestMergeModelIDsAddsVariantAndInheritsCapabilities(t *testing.T) {
	base := []ModelInfo{{
		ID: "DeepSeek-V4.1-Flash-1214", Name: "DeepSeek-V4.1-Flash-1214", Realm: RegionCN,
		ContextWindow: 1_000_000, ContextHint: "1000k", MaxOutput: 65536, Reasoning: true, VL: true,
		Function: "sophnet", Category: "chat", Provider: "DeepSeek",
		InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"},
		Source: "sophnet", UpstreamKey: "DeepSeek-V4.1-Flash-1214", Visible: true, PriceKnown: true,
	}}
	merged := mergeModelIDs(base, []string{
		"DeepSeek-V4.1-Flash-1214",
		"deepseek-v4.1-flash-1214-highspeed",
		"DeepSeek-V4.1-Flash-1214-global",
		"DeepSeek-V4-Pro",
	})
	final := finalizeCatalog(merged)
	byID := map[string]ModelInfo{}
	for _, mi := range final {
		byID[mi.ID] = mi
	}
	if len(final) != 4 {
		t.Fatalf("catalog len = %d, want 4 (dedupe case-insensitively)", len(final))
	}
	hs, ok := byID["deepseek-v4.1-flash-1214-highspeed"]
	if !ok {
		t.Fatal("missing highspeed variant")
	}
	if hs.VariantOf != "DeepSeek-V4.1-Flash-1214" {
		t.Errorf("variant_of = %q", hs.VariantOf)
	}
	if hs.ContextWindow != 1_000_000 || !hs.VL || !hs.Reasoning || len(hs.InputModalities) != 2 {
		t.Errorf("capabilities not inherited: %+v", hs)
	}
	if hs.PriceKnown {
		t.Error("variant price must stay unknown")
	}
	if g := byID["DeepSeek-V4.1-Flash-1214-global"]; g.VariantOf != "DeepSeek-V4.1-Flash-1214" {
		t.Errorf("global variant_of = %q", g.VariantOf)
	}
	if pro := byID["DeepSeek-V4-Pro"]; pro.VariantOf != "" || pro.ContextWindow != 0 {
		t.Errorf("standalone model should not get variant_of: %+v", pro)
	}
}

// HighspeedVariant 大小写不敏感地找 <base>-highspeed。
func TestHighspeedVariant(t *testing.T) {
	c := New()
	c.setCatalog([]ModelInfo{
		{ID: "DeepSeek-V4.1-Flash-1214", Visible: true, Category: "chat"},
		{ID: "deepseek-v4.1-flash-1214-highspeed", Visible: true, Category: "chat"},
	})
	if v, ok := c.HighspeedVariant("DeepSeek-V4.1-Flash-1214"); !ok || v != "deepseek-v4.1-flash-1214-highspeed" {
		t.Fatalf("variant = %q ok=%v", v, ok)
	}
	if _, ok := c.HighspeedVariant("DeepSeek-V4-Pro"); ok {
		t.Fatal("no highspeed variant exists for DeepSeek-V4-Pro")
	}
}

// RefreshModels 合并 /v1/models 的补集：pricing 里没有的变体也能进入目录。
func TestRefreshModelsMergesV1Models(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/open-apis/v1/models/pricing", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"models":[
			{"modelFamily":"DeepSeek-V4.1-Flash-1214","displayName":"DeepSeek-V4.1-Flash-1214","price":{"rules":[
				{"inputCostPerThousandTokens":0.001,"outputCostPerThousandTokens":0.004,"inputCostPerThousandCachedTokens":0.00002}]}}
		],"aigcModels":[]}`))
	})
	mux.HandleFunc("/api/public/model-external-info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":0,"result":[
			{"modelFamily":"DeepSeek-V4.1-Flash-1214","title":"DeepSeek-V4.1-Flash-1214","providerBy":"DeepSeek",
			 "contextWindow":"1000k","enableThinking":true,"inputModalities":["text","image"],"outputModalities":["text"],
			 "category":"text","modelType":["文本生成","推理模型","图片理解"]}
		]}`))
	})
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer scak-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[
			{"id":"DeepSeek-V4.1-Flash-1214"},
			{"id":"deepseek-v4.1-flash-1214-highspeed"},
			{"id":"Qwen3-235B-A22B"}
		]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	c.SetHosts(srv.URL, srv.URL+"/api/open-apis", srv.URL)
	acct := &auth.Auth{Data: auth.Data{UID: "1", Token: "tok", APIKey: "scak-test"}}
	list, err := c.RefreshModels(acct, true)
	if err != nil {
		t.Fatalf("RefreshModels: %v", err)
	}
	byID := map[string]ModelInfo{}
	for _, mi := range list {
		byID[mi.ID] = mi
	}
	hs, ok := byID["deepseek-v4.1-flash-1214-highspeed"]
	if !ok {
		t.Fatalf("highspeed variant missing from catalog: %v", byID)
	}
	if hs.VariantOf != "DeepSeek-V4.1-Flash-1214" || hs.ContextWindow != 1_000_000 {
		t.Errorf("variant = %+v", hs)
	}
	if _, ok := byID["Qwen3-235B-A22B"]; !ok {
		t.Error("missing model from /v1/models not merged")
	}
	if base := byID["DeepSeek-V4.1-Flash-1214"]; !base.PriceKnown || base.InputPrice != 1 || base.OutputPrice != 4 {
		t.Errorf("base pricing lost: %+v", base)
	}
	if v, ok := c.HighspeedVariant("DeepSeek-V4.1-Flash-1214"); !ok || v != "deepseek-v4.1-flash-1214-highspeed" {
		t.Errorf("HighspeedVariant = %q %v", v, ok)
	}
}

// AccountModels 解析 /v1/models 的 data[].id；非 200 返回错误。
func TestAccountModels(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`授权信息不正确`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a"},{"id":" b "},{"id":""}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := New()
	c.SetHosts(srv.URL, srv.URL, srv.URL)
	ids, err := c.AccountModels("good")
	if err != nil || len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("ids = %v err = %v", ids, err)
	}
	if _, err := c.AccountModels("bad"); err == nil {
		t.Fatal("expected error for 401")
	}
}

// 模型不支持的报文要归类为 ErrModelUnsupported（不罚号）。
func TestClassifyModelUnsupported(t *testing.T) {
	cases := []struct {
		status int
		body   string
	}{
		{400, `{"code":400,"msg":"model DeepSeek-V4-Pro is not supported"}`},
		{400, `{"status":20004,"message":"Model qwen3.6-plus not found, no deployment node exists","error":{"code":"MODEL_NOT_SUPPORT"}}`},
		{400, `{"status":10011,"message":"The resource you are trying to access was not found","error":{"code":"ENTITY_NOT_FOUND"}}`},
	}
	for _, c := range cases {
		if got := Classify(c.status, c.body); got != ErrModelUnsupported {
			t.Errorf("Classify(%q) = %v, want ErrModelUnsupported", c.body, got)
		}
	}
	if got := classifyErrorText(`model X is not supported`); got != ErrModelUnsupported {
		t.Errorf("classifyErrorText = %v", got)
	}
	// 参数级 "is not supported" 不能被当成模型不支持（否则会误删账号的模型能力）。
	for _, body := range []string{
		`{"error":{"message":"temperature is not supported"}}`,
		`{"message":"stream_options is not supported"}`,
	} {
		if got := Classify(400, body); got == ErrModelUnsupported {
			t.Errorf("Classify(%q) = ErrModelUnsupported, want client error", body)
		}
	}
}
