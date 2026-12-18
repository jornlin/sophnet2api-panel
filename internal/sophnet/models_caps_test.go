package sophnet

import (
	"testing"
)

// 上游目录（/api/orgs/{id}/models）只给价格规则，能力字段（上下文、模态、最大输出）来自
// 公开接口 /api/public/model-external-info，按 modelFamily 归并后才是完整条目。
func TestParseModelsPayloadReadsCapabilities(t *testing.T) {
	dirRaw := []byte(`{"models":[
		{"modelFamily":"DeepSeek-V4-Pro","displayName":"DeepSeek V4 Pro","price":{"rules":[
			{"maxInputTokens":null,"maxOutputTokens":null,"inputCostPerThousandTokens":0.004,"outputCostPerThousandTokens":0.0135,"inputCostPerThousandCachedTokens":0.00015}]}},
		{"modelFamily":"bge-m3","displayName":"bge-m3","price":{"rules":[
			{"maxInputTokens":200000,"maxOutputTokens":null,"inputCostPerThousandTokens":0.0005,"outputCostPerThousandTokens":0}]}}
	],"aigcModels":[
		{"modelFamily":"Qwen-Image","displayName":"Qwen Image","category":"IMAGE_GENERATOR","billingType":"PER_IMAGE"},
		{"modelFamily":"Fun-ASR","displayName":"Fun ASR","category":"AUDIO_ASR"}
	]}`)
	extRaw := []byte(`{"status":0,"result":[
		{"modelFamily":"DeepSeek-V4-Pro","title":"DeepSeek V4 Pro","providerBy":"DeepSeek",
			"descriptionSimple":"推理模型","contextWindow":"1000k","enableThinking":true,
			"inputModalities":["text","image"],"outputModalities":["text"],
			"category":"text","modelType":["文本生成","图片理解","推理模型"],
			"maxInputLength":null,"maxOutputLength":null},
		{"modelFamily":"bge-m3","contextWindow":"","enableThinking":false,
			"inputModalities":["text"],"outputModalities":[],"category":"enbedding","modelType":["向量模型"]},
		{"modelFamily":"Qwen-Image","contextWindow":"","enableThinking":false,
			"inputModalities":["text"],"outputModalities":["image"],"category":"vision","modelType":["图像生成"]}
	]}`)

	dir, err := parseModelsPayload(dirRaw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	list := mergeCatalog(dir, parseExternalInfo(extRaw))
	byID := map[string]*ModelInfo{}
	for i := range list {
		byID[list[i].ID] = &list[i]
	}

	p := byID["DeepSeek-V4-Pro"]
	if p == nil {
		t.Fatal("missing DeepSeek-V4-Pro")
	}
	if p.ContextWindow != 1_000_000 {
		t.Errorf("context = %d, want 1000000", p.ContextWindow)
	}
	if p.MaxOutput != 0 {
		t.Errorf("max output = %d, want 0 (unknown)", p.MaxOutput)
	}
	if !p.VL || !p.Reasoning {
		t.Errorf("vision=%v reasoning=%v, want true/true", p.VL, p.Reasoning)
	}
	if p.Function != "sophnet" || p.Category != "chat" || p.Provider != "DeepSeek" {
		t.Errorf("function=%q category=%q provider=%q", p.Function, p.Category, p.Provider)
	}
	if p.InputModalities[0] != "text" || p.OutputModalities[0] != "text" {
		t.Errorf("modalities = %v -> %v", p.InputModalities, p.OutputModalities)
	}
	if p.ContextHint != "1000k" {
		t.Errorf("context hint = %q, want 1000k", p.ContextHint)
	}

	b := byID["bge-m3"]
	if b == nil {
		t.Fatal("missing bge-m3")
	}
	// 定价规则里的 maxInputTokens 只是阶梯上限，不是上下文窗口；未取到公开信息的省略号不应冒充。
	if b.ContextWindow != 0 {
		t.Errorf("embedding context = %d, want 0 when public info lacks contextWindow", b.ContextWindow)
	}
	if b.Category != "embedding" || b.Reasoning {
		t.Errorf("category=%q reasoning=%v", b.Category, b.Reasoning)
	}
	if b.InputPrice != 0.5 || b.OutputPrice != 0 {
		t.Errorf("price = %v/%v, want 0.5/0", b.InputPrice, b.OutputPrice)
	}

	// aigcModels 的类别来自目录，公开接口匹配不到（ASR 未进公开列表）也要保留。
	asr := byID["Fun-ASR"]
	if asr == nil {
		t.Fatal("missing Fun-ASR")
	}
	if asr.Category != "asr" {
		t.Errorf("asr category = %q, want asr", asr.Category)
	}
	img := byID["Qwen-Image"]
	if img == nil || img.Category != "image" || len(img.OutputModalities) != 1 || img.OutputModalities[0] != "image" {
		t.Errorf("image model = %+v", img)
	}
}

func TestParseContextWindow(t *testing.T) {
	cases := map[string]int64{
		"1000k": 1_000_000, "256K": 256_000, "1M": 1_000_000, "254k": 254_000,
		"200k": 200_000, "128k": 128_000, "64k": 64_000, "": 0, "-": 0, "unknown": 0,
		"262144": 262_144, "131072 tokens": 131_072,
	}
	for in, want := range cases {
		if got := parseContextWindow(in); got != want {
			t.Errorf("parseContextWindow(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestMaxOutputFromChatParameters(t *testing.T) {
	raw := []byte(`{"status":0,"result":[{"modelFamily":"m","chatParameters":[
		{"name":"temperature","type":"number","range":[0,2]},
		{"name":"max_tokens","type":"integer","range":[1,32768],"defaultValue":8192}]}]}`)
	list := parseExternalInfo(raw)
	if len(list) != 1 || list[0].MaxOutput != 32768 {
		t.Fatalf("max output = %+v", list)
	}
}
