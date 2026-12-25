// models.go 模型目录：完整目录走管理面 /api/open-apis/v1/models/pricing（含折扣）或
// 账户侧 /api/orgs/{id}/models；这两套目录只给价格，上下文窗口/模态/思考能力在公开接口
// /api/public/model-external-info（免鉴权，按 modelFamily 归并）。
//
// 价格目录会滞后于新模型上线（如 -highspeed 变体）：推理域 GET /v1/models（API Key 鉴权）
// 返回账号可见的全部模型 id，RefreshModels 会把其中缺的补进目录（价格未知，能力从基础模型继承）。
//
// 这里实现：Catalog()/ResolveModel()/RefreshModels()/AccountModels()/HighspeedVariant()，
// 形状对齐 server 的消费方式。
package sophnet

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// ModelInfo 是归一化后的目录条目。
type ModelInfo struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Realm         string   `json:"realm"`
	ContextWindow int64    `json:"context_length"`
	ContextHint   string   `json:"context_hint,omitempty"` // 上游原文，如 "1000k"；ContextWindow 解析不出时兜底展示
	MaxOutput     int64    `json:"max_output_tokens"`
	Reasoning     bool     `json:"reasoning"`
	Efforts       []string `json:"efforts,omitempty"`
	VL            bool     `json:"vision"`
	// 能力分类：chat / image / video / asr / tts / embedding。Function 是面板筛选项
	// （sophnet 或 aigc:<CATEGORY>），Category 是统一口径，前端按它渲染胶囊。
	Function         string   `json:"function,omitempty"`
	Category         string   `json:"category,omitempty"`
	InputModalities  []string `json:"input_modalities,omitempty"`
	OutputModalities []string `json:"output_modalities,omitempty"`
	Provider         string   `json:"provider,omitempty"`
	Description      string   `json:"description,omitempty"`
	Credits          string   `json:"credits,omitempty"`
	BillingStatus    string   `json:"billing_status,omitempty"`
	FreeNote         string   `json:"free_note,omitempty"`
	BaseCredits      string   `json:"base_credits,omitempty"`
	Source           string   `json:"function_source,omitempty"`
	UpstreamKey      string   `json:"upstream_key,omitempty"`
	Visible          bool     `json:"visible"`
	// 以下为 SophNet 特有：价格与折扣（元/百万 token，已按折扣折算为实付价）。
	InputPrice       float64 `json:"input_price,omitempty"`
	OutputPrice      float64 `json:"output_price,omitempty"`
	InputCachedPrice float64 `json:"input_cached_price,omitempty"`
	Discount         float64 `json:"discount,omitempty"`
	// VariantOf 变体模型的基础模型 id（如 deepseek-v4.1-flash-1214-highspeed → DeepSeek-V4.1-Flash-1214）；
	// 仅由目录推断（去掉 -highspeed/-global/-ac01 等后缀后能对上目录里的基础模型）。
	VariantOf string `json:"variant_of,omitempty"`
	// PriceKnown 该模型在价格目录里有条目（false = 只出现在 /v1/models 列表里的新模型，价格未知）。
	PriceKnown bool `json:"price_known,omitempty"`
}

// staticModels 目录拉不到时的兜底（避免面板空表）。
func staticModels() []ModelInfo {
	return []ModelInfo{
		{ID: DefaultConfigName, Name: "DeepSeek-Flash", Realm: RegionCN,
			ContextWindow: 1_000_000, ContextHint: "1000k", MaxOutput: 384_000, Reasoning: true, VL: true,
			Function: "sophnet", Category: "chat",
			InputModalities: []string{"text", "image"}, OutputModalities: []string{"text"},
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
//   - 兜底账户侧 /api/orgs/{id}/models（需会话）。
//   - 公开能力接口 /api/public/model-external-info 按 modelFamily 归并上下文/模态/思考。
//   - 推理域 /v1/models（API Key）补缺：pricing 往往滞后于新模型上线（如 -highspeed 变体），
//     这里把列表里有、pricing 没有的 id 补进目录（价格未知，能力从基础模型继承）。
//   - force=false 时 10 分钟内复用缓存。
func (c *Client) RefreshModels(a *auth.Auth, force bool) ([]ModelInfo, error) {
	c.catMu.RLock()
	fresh := len(c.catalog) > 0 && time.Since(c.catAt) < 10*time.Minute
	c.catMu.RUnlock()
	if fresh && !force {
		return c.Catalog(), nil
	}
	// 刷新单飞：已有刷新在跑时直接返回当前目录（可能稍旧），避免并发重复拉上游。
	if !c.refreshMu.TryLock() {
		return c.Catalog(), nil
	}
	defer c.refreshMu.Unlock()

	var dir []ModelInfo
	var err error
	dir, err = c.fetchPricing(a)
	if err != nil || len(dir) == 0 {
		// 兜底：账户侧模型目录
		if a != nil && a.TokenValue() != "" {
			if list, e2 := c.fetchAccountModels(a.TokenValue(), a.OrgID); e2 == nil && len(list) > 0 {
				dir, err = list, nil
			}
		}
	}
	if len(dir) == 0 {
		if err != nil {
			return c.Catalog(), err
		}
		return c.Catalog(), nil
	}
	ext, e2 := c.fetchExternalInfo()
	if e2 == nil && len(ext) > 0 {
		dir = mergeCatalog(dir, ext)
	}
	if a != nil && a.APIKeyValue() != "" {
		if ids, e3 := c.fetchV1ModelIDs(a.APIKeyValue()); e3 == nil && len(ids) > 0 {
			dir = mergeModelIDs(dir, ids)
		}
	}
	dir = finalizeCatalog(dir)
	c.setCatalog(dir)
	return c.Catalog(), nil
}

// fetchV1ModelIDs 推理域 GET /v1/models（API Key 鉴权）：返回该账号可见的全部模型 id。
// 与价格目录不同，它是账号真正能调用的模型清单（含 -highspeed/-global 等变体与刚上线的新模型）。
func (c *Client) fetchV1ModelIDs(apiKey string) ([]string, error) {
	return c.AccountModels(apiKey)
}

// mergeModelIDs 把 /v1/models 的 id 列表并入目录：只补缺失条目（价格未知，能力随后由
// finalizeCatalog 从基础模型继承）。已有条目保持 pricing 完整字段。
func mergeModelIDs(dir []ModelInfo, ids []string) []ModelInfo {
	have := make(map[string]bool, len(dir))
	for i := range dir {
		have[strings.ToLower(strings.TrimSpace(dir[i].ID))] = true
	}
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || have[strings.ToLower(id)] {
			continue
		}
		have[strings.ToLower(id)] = true
		dir = append(dir, ModelInfo{ID: id, Name: id, Realm: RegionCN, Visible: true,
			Function: "sophnet", Category: "chat", Source: "sophnet", UpstreamKey: id, PriceKnown: false})
	}
	return dir
}

// variantSuffixes 目录里变体模型的后缀（去掉后能对上基础模型即记为 VariantOf）。
var variantSuffixes = []string{"-highspeed", "-global", "-ac01", "-ac03", "-cd01", "-dq01", "-ba01", "-cx01", "-bb01", "-ce01", "-qc"}

// finalizeCatalog 推断变体关系（VariantOf）并从基础模型继承缺失的能力字段；
// pricing 里已有完整能力信息的条目不受影响（ContextWindow>0 时跳过继承）。
func finalizeCatalog(list []ModelInfo) []ModelInfo {
	byLower := make(map[string]int, len(list))
	for i := range list {
		byLower[strings.ToLower(strings.TrimSpace(list[i].ID))] = i
	}
	for i := range list {
		lower := strings.ToLower(list[i].ID)
		for _, suf := range variantSuffixes {
			if !strings.HasSuffix(lower, suf) {
				continue
			}
			if idx, ok := byLower[strings.TrimSuffix(lower, suf)]; ok && idx != i {
				list[i].VariantOf = list[idx].ID
				break
			}
		}
	}
	for i := range list {
		if list[i].VariantOf == "" || list[i].ContextWindow > 0 {
			continue
		}
		idx, ok := byLower[strings.ToLower(list[i].VariantOf)]
		if !ok {
			continue
		}
		base := list[idx]
		list[i].ContextWindow = base.ContextWindow
		list[i].ContextHint = base.ContextHint
		if list[i].MaxOutput == 0 {
			list[i].MaxOutput = base.MaxOutput
		}
		list[i].Reasoning = base.Reasoning
		list[i].VL = base.VL
		if len(list[i].InputModalities) == 0 {
			list[i].InputModalities = append([]string(nil), base.InputModalities...)
		}
		if len(list[i].OutputModalities) == 0 {
			list[i].OutputModalities = append([]string(nil), base.OutputModalities...)
		}
		if list[i].Provider == "" {
			list[i].Provider = base.Provider
		}
	}
	return list
}

// MergeModelIDs 把一批模型 id 并入当前目录缓存（用于账号能力矩阵探测出的并集，补齐
// 单账号 /v1/models 看不到的稀有模型）。只补缺失项，不删除已有条目。
func (c *Client) MergeModelIDs(ids []string) {
	c.catMu.RLock()
	base := c.catalog
	if len(base) == 0 {
		base = staticModels()
	}
	list := make([]ModelInfo, len(base))
	copy(list, base)
	c.catMu.RUnlock()
	before := len(list)
	list = mergeModelIDs(list, ids)
	if len(list) == before {
		return
	}
	list = finalizeCatalog(list)
	c.setCatalog(list)
}

// HighspeedVariant 查找基础模型对应的 -highspeed 变体（大小写不敏感），返回目录里的规范 id。
func (c *Client) HighspeedVariant(base string) (string, bool) {
	base = strings.TrimSpace(base)
	if base == "" {
		return "", false
	}
	want := base + "-highspeed"
	for _, mi := range c.Catalog() {
		if strings.EqualFold(mi.ID, want) {
			return mi.ID, true
		}
	}
	return "", false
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
	raw, err := c.getJSON(strings.TrimRight(c.manageBase, "/")+"/v1/models/pricing", tok, 8<<20)
	if err != nil {
		return nil, err
	}
	return parseModelsPayload(raw)
}

// fetchExternalInfo 拉公开模型能力接口（免鉴权）。
// 返回体 {status:0,result:[...]}，来源 host 取管理面的 origin（www.sophnet.com/api/...）。
func (c *Client) fetchExternalInfo() ([]ModelInfo, error) {
	base := c.publicBase()
	raw, err := c.getJSON(strings.TrimRight(base, "/")+"/api/public/model-external-info", "", 8<<20)
	if err != nil {
		return nil, err
	}
	return parseExternalInfo(raw), nil
}

// publicBase 公开接口的 origin：管理面是 https://www.sophnet.com/api/open-apis 时取
// https://www.sophnet.com；测试里管理面指向 httptest 时直接用它。
func (c *Client) publicBase() string {
	m := strings.TrimRight(c.manageBase, "/")
	if i := strings.Index(m, "/api/"); i > 0 {
		return m[:i]
	}
	return m
}

// getJSON 发起 GET 并读回响应体（auth 为空则不带鉴权头）。
func (c *Client) getJSON(url, authToken string, limit int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if authToken != "" {
		req.Header.Set("Authorization", "Bearer "+authToken)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.currentUA())
	ctx, cancel := c.shortCtx(nil)
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(ctx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "连接上游失败"}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, &Error{Kind: Classify(resp.StatusCode, ""), Status: resp.StatusCode, Msg: "拉取模型目录失败"}
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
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
			Discount    any    `json:"discount"`
			Price       struct {
				Rules []struct {
					Price      float64 `json:"price"`
					PriceUnit  string  `json:"priceUnit"`
					InputPrice float64 `json:"inputPrice"`
				} `json:"rules"`
			} `json:"price"`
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
			Realm: RegionCN, Visible: true, Function: "sophnet", Category: "chat",
			Source: "sophnet", UpstreamKey: m.ModelFamily, PriceKnown: true}
		disc := 0.0
		if d, ok := asFloat(m.Discount); ok && d > 0 {
			mi.Discount = d
			disc = d
		}
		// 定价规则里的 maxInputTokens 是价格阶梯分档上限（且常为 null），不是上下文窗口，
		// 不能拿来当 ContextWindow。上下文等能力由公开接口归并。
		if len(m.Price.Rules) > 0 {
			r := m.Price.Rules[0]
			applyPrice(&mi, r.InputCost, r.OutputCost, r.InputCachedCost, disc)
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
		cat := aigcCategory(m.Category)
		mi := ModelInfo{ID: m.ModelFamily, Name: orDefault(m.DisplayName, m.ModelFamily),
			Realm: RegionCN, Visible: true, Function: "aigc:" + m.Category, Category: cat,
			Source: "aigc:" + m.Category, UpstreamKey: m.ModelFamily, PriceKnown: true}
		if d, ok := asFloat(m.Discount); ok && d > 0 {
			mi.Discount = d
		}
		if len(m.Price.Rules) > 0 {
			r := m.Price.Rules[0]
			if r.Price > 0 {
				mi.OutputPrice = r.Price
			}
			if r.InputPrice > 0 {
				mi.InputPrice = r.InputPrice
			}
		}
		out = append(out, mi)
	}
	return out, nil
}

// parseExternalInfo 解析公开能力接口的 result 数组。
func parseExternalInfo(raw []byte) []ModelInfo {
	var env struct {
		Result []struct {
			ModelFamily     string   `json:"modelFamily"`
			Title           string   `json:"title"`
			ProviderBy      string   `json:"providerBy"`
			Description     string   `json:"descriptionSimple"`
			ContextWindow   string   `json:"contextWindow"`
			EnableThinking  bool     `json:"enableThinking"`
			InputModalities []string `json:"inputModalities"`
			OutputModals    []string `json:"outputModalities"`
			Category        string   `json:"category"`
			ModelType       []string `json:"modelType"`
			ChatParameters  []struct {
				Name  string `json:"name"`
				Type  string `json:"type"`
				Range []any  `json:"range"`
			} `json:"chatParameters"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil
	}
	// 兼容直接给数组的响应。
	if len(env.Result) == 0 {
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
			wrapped, _ := json.Marshal(map[string]any{"result": arr})
			return parseExternalInfo(wrapped)
		}
		return nil
	}
	out := make([]ModelInfo, 0, len(env.Result))
	for _, e := range env.Result {
		if strings.TrimSpace(e.ModelFamily) == "" {
			continue
		}
		mi := ModelInfo{
			ID:               e.ModelFamily,
			Name:             orDefault(e.Title, e.ModelFamily),
			Provider:         e.ProviderBy,
			Description:      e.Description,
			ContextHint:      strings.TrimSpace(e.ContextWindow),
			ContextWindow:    parseContextWindow(e.ContextWindow),
			Reasoning:        e.EnableThinking,
			InputModalities:  cleanModalities(e.InputModalities),
			OutputModalities: cleanModalities(e.OutputModals),
			Category:         externalCategory(e.Category, e.ModelType, e.OutputModals),
		}
		// 图片/视频输入等价于 vision。
		for _, m := range mi.InputModalities {
			if m == "image" || m == "video" {
				mi.VL = true
			}
		}
		if mi.VL {
			mi.InputModalities = ensureText(mi.InputModalities)
		}
		// max_tokens 上限即最大输出。
		for _, p := range e.ChatParameters {
			if p.Name == "max_tokens" || p.Name == "max_completion_tokens" || p.Name == "max_output_tokens" {
				if len(p.Range) == 2 {
					if v, ok := asFloat(p.Range[1]); ok && v > 0 {
						mi.MaxOutput = int64(v)
					}
				}
			}
		}
		out = append(out, mi)
	}
	return out
}

// mergeCatalog 把公开能力按 modelFamily 归并到目录条目上（大小写不敏感）。
// 只补能力字段，价格/倍率以目录为准。
func mergeCatalog(dir, ext []ModelInfo) []ModelInfo {
	byKey := make(map[string]*ModelInfo, len(ext))
	for i := range ext {
		byKey[strings.ToLower(ext[i].ID)] = &ext[i]
	}
	for i := range dir {
		e := byKey[strings.ToLower(dir[i].ID)]
		if e == nil {
			continue
		}
		d := &dir[i]
		if d.Name == "" || strings.EqualFold(d.Name, d.ID) {
			d.Name = e.Name
		}
		if d.Provider == "" {
			d.Provider = e.Provider
		}
		if d.Description == "" {
			d.Description = e.Description
		}
		d.ContextWindow = e.ContextWindow
		d.ContextHint = e.ContextHint
		if e.MaxOutput > d.MaxOutput {
			d.MaxOutput = e.MaxOutput
		}
		d.Reasoning = e.Reasoning
		d.VL = e.VL
		if len(e.InputModalities) > 0 {
			d.InputModalities = e.InputModalities
		}
		if len(e.OutputModalities) > 0 {
			d.OutputModalities = e.OutputModalities
		}
		// 目录里已归类到 aigc 的保留其 category（生图/视频/语音），公开接口把生图写成
		// vision、向量写成 enbedding，口径不一致；chat 类才用公开接口覆盖。
		if d.Category == "chat" && e.Category != "" {
			d.Category = e.Category
		}
	}
	return dir
}

// parseContextWindow 把上游 "1000k" / "1M" / "262144" 这类文本解析成 token 数；解析不了返回 0。
func parseContextWindow(s string) int64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0
	}
	// 取开头的数字（允许小数点），然后看后缀单位。
	i := 0
	for i < len(s) && (unicode.IsDigit(rune(s[i])) || s[i] == '.') {
		i++
	}
	if i == 0 {
		return 0
	}
	numStr := s[:i]
	unit := strings.TrimSpace(s[i:])
	v, err := strconv.ParseFloat(numStr, 64)
	if err != nil || v <= 0 {
		return 0
	}
	switch {
	case strings.HasPrefix(unit, "m"):
		return int64(v * 1_000_000)
	case strings.HasPrefix(unit, "k"):
		return int64(v * 1000)
	case strings.HasPrefix(unit, "w"): // 万
		return int64(v * 10_000)
	case strings.HasPrefix(unit, "b"): // 亿
		return int64(v * 100_000_000)
	case unit == "" || strings.HasPrefix(unit, "token"):
		return int64(v)
	}
	return 0
}

// aigcCategory 目录 category → 面板统一口径。
func aigcCategory(c string) string {
	switch strings.ToUpper(strings.TrimSpace(c)) {
	case "IMAGE_GENERATOR", "IMAGE":
		return "image"
	case "VIDEO_GENERATOR", "VIDEO":
		return "video"
	case "AUDIO_ASR", "ASR", "SPEECH_TO_TEXT":
		return "asr"
	case "AUDIO_TTS", "TTS", "TEXT_TO_SPEECH":
		return "tts"
	case "EMBEDDING", "EMBEDDINGS":
		return "embedding"
	}
	return strings.ToLower(strings.TrimSpace(c))
}

// externalCategory 公开接口的 category/modelType → 统一口径。
func externalCategory(category string, modelType, output []string) string {
	for _, t := range modelType {
		switch t {
		case "图像生成":
			return "image"
		case "视频生成":
			return "video"
		case "语音识别", "语音转文字":
			return "asr"
		case "语音合成", "文本转语音":
			return "tts"
		case "向量模型":
			return "embedding"
		}
	}
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "enbedding", "embedding", "embeddings":
		return "embedding"
	case "vision":
		for _, m := range output {
			if m == "image" {
				return "image"
			}
			if m == "video" {
				return "video"
			}
		}
		return "chat"
	case "audio":
		return "asr"
	}
	return "chat"
}

func cleanModalities(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, m := range in {
		m = strings.ToLower(strings.TrimSpace(m))
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

func ensureText(in []string) []string {
	for _, m := range in {
		if m == "text" {
			return in
		}
	}
	return append([]string{"text"}, in...)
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
	raw, err := c.getJSON(strings.TrimRight(c.accountBase, "/")+"/api/orgs/"+orgID+"/models", token, 8<<20)
	if err != nil {
		return nil, err
	}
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
	case int:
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
