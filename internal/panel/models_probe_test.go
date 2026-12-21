package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/pool"
	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 账号模型探测：单账号刷新 + 全量探测都把 /v1/models 写入能力缓存，并把并集并入模型目录。
func TestModelsProbeAndRefresh(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(404)
			return
		}
		if r.Header.Get("Authorization") != "Bearer scak-1" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`授权信息不正确`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"DeepSeek-V4.1-Flash-1214"},{"id":"deepseek-v4.1-flash-1214-highspeed"},{"id":"Qwen3-235B-A22B"}]}`))
	}))
	defer srv.Close()

	accts := pool.New("")
	up := sophnet.New()
	up.SetHosts(srv.URL, srv.URL+"/api/open-apis", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: t.TempDir(), APIKey: "", Version: "test"})

	raw := `{"token":"tok-1","uid":"1","api_key":"scak-1","org_id":"1","project_id":"2"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}

	rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/1/models/refresh", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK    bool     `json:"ok"`
		Count int      `json:"count"`
		Model []string `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.Count != 3 {
		t.Fatalf("refresh out = %+v", out)
	}
	st, _ := accts.Status("1")
	if st.ModelsCount != 3 || st.ModelsAt == "" {
		t.Fatalf("status models = %d %q", st.ModelsCount, st.ModelsAt)
	}
	if !accts.AccountCanServe("1", []string{"deepseek-v4.1-flash-1214-highspeed"}) {
		t.Fatal("account should be able to serve variant")
	}
	if _, ok := up.ResolveModel("deepseek-v4.1-flash-1214-highspeed", ""); !ok {
		t.Fatal("probed model should be merged into catalog")
	}
	if _, ok := up.ResolveModel("Qwen3-235B-A22B", ""); !ok {
		t.Fatal("union model should be merged into catalog")
	}
	// 探测出的变体应能识别出基础模型（variant_of）。
	mi, ok := up.ResolveModel("deepseek-v4.1-flash-1214-highspeed", "")
	if !ok || mi.VariantOf != "DeepSeek-V4.1-Flash-1214" {
		t.Fatalf("variant_of = %+v", mi)
	}

	// 全量同步探测
	p.probeAllModels()
	if accts.ModelsProbed() != 1 {
		t.Fatalf("probed = %d", accts.ModelsProbed())
	}
	cnts := accts.ModelSupportCounts()
	if cnts["deepseek-v4.1-flash-1214-highspeed"] != 1 {
		t.Fatalf("counts = %v", cnts)
	}
}

// 批量探测接口返回 task_id，并最终把 task 标记 finished。
func TestModelsProbeBatchEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"DeepSeek-Flash"}]}`))
	}))
	defer srv.Close()
	accts := pool.New("")
	up := sophnet.New()
	up.SetHosts(srv.URL, srv.URL+"/api/open-apis", srv.URL)
	p := New(Config{Pool: accts, Upstream: up, AuthDir: t.TempDir(), APIKey: "", Version: "test"})
	raw := `{"token":"tok-1","uid":"1","api_key":"scak-1","org_id":"1","project_id":"2"}`
	if rec := doPanel(t, p, http.MethodPost, "/panel/api/accounts/import", raw); rec.Code != http.StatusOK {
		t.Fatalf("import: %d %s", rec.Code, rec.Body.String())
	}
	rec := doPanel(t, p, http.MethodPost, "/panel/api/models/probe", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("probe: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK     bool   `json:"ok"`
		TaskID string `json:"task_id"`
		Total  int    `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.TaskID == "" || out.Total != 1 {
		t.Fatalf("probe out = %+v", out)
	}
	deadline := 0
	for {
		deadline++
		tk := p.batch.get(out.TaskID)
		if tk != nil && tk.Snapshot().Finished {
			break
		}
		if deadline > 200 {
			t.Fatal("probe task did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if accts.ModelsProbed() != 1 {
		t.Fatal("account models not stored after batch probe")
	}
}
