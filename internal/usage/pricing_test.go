package usage

import "testing"

// SetPrices 注入后 EstimateCredit 应按 元/百万 token 正确估算。
func TestSetPricesAndEstimate(t *testing.T) {
	SetPrices(map[string][3]float64{"DeepSeek-Flash": {1, 4, 0.5}})
	c, ok := EstimateCredit("DeepSeek-Flash", 1000, 500, 0)
	if !ok {
		t.Fatal("should estimate")
	}
	// (1000*1 + 500*4)/1e6 = 0.003
	if c != 0.003 {
		t.Errorf("credit = %v, want 0.003", c)
	}
	// 带缓存命中
	c2, ok := EstimateCredit("cn:deepseek-flash", 1000, 0, 1000)
	if !ok || c2 != 0.0005 {
		t.Errorf("cached credit = %v, want 0.0005", c2)
	}
	// 未收录模型不估算
	if _, ok := EstimateCredit("NoSuchModel", 1, 1, 0); ok {
		t.Error("unknown model should not estimate")
	}
}
