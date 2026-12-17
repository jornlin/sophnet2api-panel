// models.go 模型目录：SophNet 公开 /v1/models 只返回 2 个模型，完整目录必须走管理面
// （/api/open-apis/v1/models/pricing 含折扣）或账户侧 /api/models_config。
//
// 这里实现：Catalog()/ResolveModel()/RefreshModels()，形状对齐 server 的消费方式。
package sophnet

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// ModelInfo 是归一化后的目录条目。
type ModelInfo struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Realm         string   `json:"realm"`
	ContextWindow int64    `json:"context_length"`
	MaxOutput     int64    `json:"max_output_tokens"`
	Reasoning     bool     `json:"reasoning"`
	Efforts       []string `json:"efforts,omitempty"`
	VL            bool     `json:"vision"`
	Credits       string   `json:"credits,omitempty"`
	BillingStatus string   `json:"billing_status,omitempty"`
	FreeNote      string   `json:"free_note,omitempty"`
	BaseCredits   string   `json:"base_credits,omitempty"`
	Source        string   `json:"function,omitempty"`
	UpstreamKey   string   `json:"upstream_key,omitempty"`
	Visible       bool     `json:"visible"`
	// 以下为 SophNet 特有：价格与折扣（元/百万 token，已按折扣折算为实付价）。
	InputPrice       float64 `json:"input_price,omitempty"`
	OutputPrice      float64 `json:"output_price,omitempty"`
	InputCachedPrice float64 `json:"input_cached_price,omitempty"`
	Discount         float64 `json:"discount,omitempty"`
}

// staticModels 目录拉不到时的兜底（避免面板空表）。
func staticModels() []ModelInfo {
	return []ModelInfo{
		{ID: DefaultConfigName, Name: "DeepSeek-Flash", Realm: RegionCN,
			ContextWindow: 1_000_000, MaxOutput: 384_000, Reasoning: true, VL: true,
			Credits: "x1", Source: "sophnet", UpstreamKey: DefaultConfigName, Visible: true},
	}
}

// Catalog 返回目录缓存（进程启动即为兜底表）。
func (c *Client) Catalog() []ModelInfo {
	c.catMu.RLock()
	defer c.catMu.RUnlock()
	if len(c.catalog) == 0 {
		return staticModels()
	}
	out := make([]ModelInfo, len(c.catalog))
	copy(out, c.catalog)
	return out
}

// ResolveModel 按 id 查目录（大小写不敏感）。
func (c *Client) ResolveModel(model, _ string) (ModelInfo, bool) {
	model = strings.TrimSpace(model)
	for _, mi := range c.Catalog() {
		if strings.EqualFold(mi.ID, model) {
			return mi, true
		}
	}
	return ModelInfo{}, false
}

// RefreshModels 拉一次模型目录。
//   - 优先管理面 /v1/models/pricing（含折扣）；需要组织管理员 API Key。
//   - 兜底账户侧 /api/models_config（需会话）。
//   - force=false 时 10 分钟内复用缓存。
func (c *Client) RefreshModels(a *auth.Auth, force bool) ([]ModelInfo, error) {
	c.catMu.RLock()
	fresh := len(c.catalog) > 0 && time.Since(c.catAt) < 10*time.Minute
	c.catMu.RUnlock()
	if fresh && !force {
		return c.Catalog(), nil
	}
	model := ModelInfo{}
	_ = model

	pricing, err := c.fetchPricing(a)
	if err == nil && len(pricing) > 0 {
		c.setCatalog(pricing)
		return c.Catalog(), nil
	}
	// 兜底：账户侧模型配置
	if a != nil && a.TokenValue() != "" {
		if list, e2 := c.fetchAccountModels(a.TokenValue(), a.OrgID); e2 == nil && len(list) > 0 {
			c.setCatalog(list)
			return c.Catalog(), nil
		}
	}
	if err != nil {
		return c.Catalog(), err
	}
	return c.Catalog(), nil
}

func (c *Client) setCatalog(list []ModelInfo) {
	c.catMu.Lock()
	c.catalog = list
	c.catAt = time.Now()
	fn := c.OnCatalog
	c.catMu.Unlock()
	if fn != nil {
		fn(list)
	}
}

// fetchPricing 调管理面 /v1/models/pricing，用账号 API Key 或会话 token 鉴权。
func (c *Client) fetchPricing(a *auth.Auth) ([]ModelInfo, error) {
	tok := bearerFor(a)
	if tok == "" {
		return nil, &Error{Kind: ErrSessionDead, Status: 401, Msg: "缺少凭证"}
	}
	url := strings.TrimRight(c.manageBase, "/") + "/v1/models/pricing"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "连接管理面失败"}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, &Error{Kind: Classify(resp.StatusCode, ""), Status: resp.StatusCode, Msg: "拉取定价失败"}
	}
	var top struct {
		Models []struct {
			ModelFamily string `json:"modelFamily"`
			DisplayName string `json:"displayName"`
			Discount    any    `json:"discount"`
			Price       struct {
				Rules []struct {
					MaxInputTokens  int64   `json:"maxInputTokens"`
					MaxOutputTokens int64   `json:"maxOutputTokens"`
					InputCost       float64 `json:"inputCostPerThousandTokens"`
					OutputCost      float64 `json:"outputCostPerThousandTokens"`
					InputCachedCost float64 `json:"inputCostPerThousandCachedTokens"`
				} `json:"rules"`
			} `json:"price"`
		} `json:"models"`
		AigcModels []struct {
			ModelFamily string `json:"modelFamily"`
			DisplayName string `json:"displayName"`
			Category    string `json:"category"`
		} `json:"aigcModels"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&top); err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(top.Models)+len(top.AigcModels))
	for _, m := range top.Models {
		if strings.TrimSpace(m.ModelFamily) == "" {
			continue
		}
		mi := ModelInfo{ID: m.ModelFamily, Name: orDefault(m.DisplayName, m.ModelFamily),
			Realm: RegionCN, Visible: true, Source: "sophnet", UpstreamKey: m.ModelFamily,
			ContextWindow: 128000, MaxOutput: 16000}
		disc := 0.0
		if d, ok := asFloat(m.Discount); ok && d > 0 {
			mi.Discount = d
			disc = d
		}
		if len(m.Price.Rules) > 0 {
			r := m.Price.Rules[0]
			applyPrice(&mi, r.InputCost, r.OutputCost, r.InputCachedCost, disc)
			if r.MaxInputTokens > 0 {
				mi.ContextWindow = r.MaxInputTokens
			}
			if r.MaxOutputTokens > 0 {
				mi.MaxOutput = r.MaxOutputTokens
			}
		}
		mi.Credits = "x1"
		out = append(out, mi)
	}
	for _, m := range top.AigcModels {
		if strings.TrimSpace(m.ModelFamily) == "" {
			continue
		}
		out = append(out, ModelInfo{ID: m.ModelFamily, Name: orDefault(m.DisplayName, m.ModelFamily),
			Realm: RegionCN, Visible: true, Source: "aigc:" + m.Category, UpstreamKey: m.ModelFamily})
	}
	return out, nil
}

// parseModelsPayload 解析 {models:[...], aigcModels:[...]} 形状（pricing 与账户侧 /orgs/{id}/models 同形）。
func parseModelsPayload(raw []byte) ([]ModelInfo, error) {
	var top struct {
		Models []struct {
			ModelFamily string `json:"modelFamily"`
			DisplayName string `json:"displayName"`
			Discount    any    `json:"discount"`
			Price       struct {
				Rules []struct {
					MaxInputTokens  int64   `json:"maxInputTokens"`
					MaxOutputTokens int64   `json:"maxOutputTokens"`
					InputCost       float64 `json:"inputCostPerThousandTokens"`
					OutputCost      float64 `json:"outputCostPerThousandTokens"`
					InputCachedCost float64 `json:"inputCostPerThousandCachedTokens"`
				} `json:"rules"`
			} `json:"price"`
		} `json:"models"`
		AigcModels []struct {
			ModelFamily string `json:"modelFamily"`
			DisplayName string `json:"displayName"`
			Category    string `json:"category"`
		} `json:"aigcModels"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(top.Models)+len(top.AigcModels))
	for _, m := range top.Models {
		if strings.TrimSpace(m.ModelFamily) == "" {
			continue
		}
		mi := ModelInfo{ID: m.ModelFamily, Name: orDefault(m.DisplayName, m.ModelFamily),
			Realm: RegionCN, Visible: true, Source: "sophnet", UpstreamKey: m.ModelFamily,
			ContextWindow: 128000, MaxOutput: 16000}
		disc := 0.0
		if d, ok := asFloat(m.Discount); ok && d > 0 {
			mi.Discount = d
			disc = d
		}
		if len(m.Price.Rules) > 0 {
			r := m.Price.Rules[0]
			applyPrice(&mi, r.InputCost, r.OutputCost, r.InputCachedCost, disc)
			if r.MaxInputTokens > 0 {
				mi.ContextWindow = r.MaxInputTokens
			}
			if r.MaxOutputTokens > 0 {
				mi.MaxOutput = r.MaxOutputTokens
			}
		}
		mi.Credits = "x1"
		out = append(out, mi)
	}
	for _, m := range top.AigcModels {
		if strings.TrimSpace(m.ModelFamily) == "" {
			continue
		}
		out = append(out, ModelInfo{ID: m.ModelFamily, Name: orDefault(m.DisplayName, m.ModelFamily),
			Realm: RegionCN, Visible: true, Source: "aigc:" + m.Category, UpstreamKey: m.ModelFamily})
	}
	return out, nil
}

// applyPrice 把上游的「每千 token 单价」折算成「元/百万 token 实付价」：
//
//	price(元/百万) = costPer1k × 1000 × discount（discount <= 0 视为 1）。
func applyPrice(mi *ModelInfo, inCost, outCost, cachedCost, discount float64) {
	f := 1000.0
	if discount > 0 && discount < 1 {
		f *= discount
	}
	mi.InputPrice = round6(inCost * f)
	mi.OutputPrice = round6(outCost * f)
	if cachedCost > 0 {
		mi.InputCachedPrice = round6(cachedCost * f)
	}
}

func round6(v float64) float64 { return float64(int64(v*1e6+0.5)) / 1e6 }

// fetchAccountModels 用账户会话 token 调 /api/orgs/{orgId}/models（实测可用：58 模型+13 AIGC）。
func (c *Client) fetchAccountModels(token, orgID string) ([]ModelInfo, error) {
	if orgID == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少组织上下文"}
	}
	url := strings.TrimRight(c.accountBase, "/") + "/api/orgs/" + orgID + "/models"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.currentUA())
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "连接账户侧失败"}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, &Error{Kind: Classify(resp.StatusCode, ""), Status: resp.StatusCode, Msg: "拉取模型目录失败"}
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	var env struct {
		Status int             `json:"status"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, err
	}
	if env.Status != 0 && env.Status != 200 {
		return nil, &BusinessError{Code: env.Status, Message: "拉取模型目录失败"}
	}
	return parseModelsPayload(env.Result)
}

func asFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}
