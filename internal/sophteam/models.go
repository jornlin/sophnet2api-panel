package sophteam

// ModelPriceCNY 是 Team 桥对外模型的 ≈ 单价（元 / 百万 token：输入、输出、缓存命中），
// 按对应底层 SophNet 模型目录价折算，仅用于面板「≈费用」估算。
// 注：Sophteam 实际扣费（观测到极短一轮约 ¥0.12~0.24，可能有最低消费）可能不同；
// 4 个 tier 模型（peak/tier-peak/tier-professional/tier-efficient）未收录，面板显示「未定价」。
var ModelPriceCNY = map[string][3]float64{
	"sophteam/deepseek-v4.1-flash-1017": {1, 4, 0},
	"sophteam/deepseek-v4-pro":          {4.5, 13.5, 0},
	"sophteam/qwen4-max-preview":        {10, 30, 0},
	"sophteam/qwen3.8-max":              {12, 36, 0},
	"sophteam/qwen3.8-flash":            {0.8, 2.7, 0},
	"sophteam/glm-5.3":                  {8, 28, 0},
	"sophteam/glm-5.3-flash":            {0.8, 2.8, 0},
	"sophteam/kimi-k3.1-pro":            {13, 68, 0},
	"sophteam/minimax-m3.1-flash":       {1, 4, 0},
}
