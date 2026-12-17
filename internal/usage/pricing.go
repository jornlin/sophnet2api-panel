// pricing.go 单请求费用推算（≈ 估算，非上游回报值）。
//
// 上游 token_usage 里只有 token 数，没有费用字段；面板那列带「≈」。
// 价目来自 SophNet 模型目录（元/百万 token，已按折扣折算），由 SetPrices 注入；
// 未收录的模型不估算（返回 ok=false）——宁可不显示，也不编错价。
package usage

import (
	"strings"
	"sync"
)

// listPricesCNY 单价（元 / 百万 token）：(输入, 输出, 缓存命中)；key 为小写模型 id。
var listPricesCNY = map[string][3]float64{}
var priceMu sync.RWMutex

// SetPrices 注入价目表（模型 id 作 key，小写）：输入/输出/缓存命中（元/百万 token）。
// 整体替换；并发安全。
func SetPrices(prices map[string][3]float64) {
	next := make(map[string][3]float64, len(prices))
	for k, v := range prices {
		next[strings.ToLower(strings.TrimSpace(k))] = v
	}
	priceMu.Lock()
	listPricesCNY = next
	priceMu.Unlock()
}

// modelKey 把网关的模型标识归一成价目表的键：去空白、转小写、剥掉 cn: 域前缀。
func modelKey(model string) string {
	key := strings.ToLower(strings.TrimSpace(model))
	key = strings.TrimPrefix(key, "cn:")
	return key
}

// EffectivePrices 模型 → 单价 (输入, 输出, 缓存命中) / 百万 token；未收录返回 false。
func EffectivePrices(model string) ([3]float64, bool) {
	key := modelKey(model)
	priceMu.RLock()
	v, ok := listPricesCNY[key]
	priceMu.RUnlock()
	if !ok {
		return [3]float64{}, false
	}
	return v, true
}

// EstimateCredit 按单价推算一组 token 的费用（元，≈，4 位小数）。
// 模型未收录或 prompt<0 返回 false。cached 夹进 [0,prompt]：上游没报时传 0。
func EstimateCredit(model string, prompt, completion, cached int64) (float64, bool) {
	prices, ok := EffectivePrices(model)
	if !ok || prompt < 0 {
		return 0, false
	}
	if cached < 0 {
		cached = 0
	}
	if cached > prompt {
		cached = prompt
	}
	if completion < 0 {
		completion = 0
	}
	total := float64(prompt-cached)*prices[0] + float64(completion)*prices[1] + float64(cached)*prices[2]
	return round4(total / 1e6), true
}

// round4 保留 4 位小数。
func round4(v float64) float64 {
	return float64(int64(v*10000+0.5)) / 10000
}
