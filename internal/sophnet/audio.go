// audio.go 音频：语音合成（TTS，直接返回音频字节）与语音识别（ASR，走多模态对话模型）。
//
// TTS（实测可用）：
//   - POST {manageBase}/projects/easyllms/voice/synthesize-audio
//     body {text:[...], synthesis_param:{model, voice, format, volume, speechRate, pitchRate}}
//     → 直接返回音频字节（Content-Type audio/mpeg 或 audio/wav 等），不是 JSON。
//     模型 cosyvoice-v2，实测唯一可用音色 longjiqi；其它音色名会 200 但返回 0 字节。
//   - 流式 .../voice/synthesize-audio-stream 返回 data:{"status":"accepting","audioFrame":"<b64>"} 帧。
//
// ASR：上游独立的 /easyllms/speechtotext/non-stream 当前 500、WebSocket 流式 1008，
// 不可用。改用多模态对话模型（Doubao-Seed-2-0-mini / qwen3-omni-flash）的 input_audio 块：
//
//	input_audio.data 必须是 raw base64（不能带 data:audio/...;base64, 前缀，否则上游 400）。
package sophnet

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// TTS 模型与可用音色（实测）。
const (
	TTSModel        = "cosyvoice-v2"
	TTSDefaultVoice = "longjiqi"
)

// 音频转写用多模态对话模型（支持 input_audio 块）。
const (
	AudioASRModelDoubao = "doubao-seed-2-0-mini-260428"
	AudioASRModelQwen   = "qwen3-omni-flash"
)

// AudioASRModels 支持音频输入的对话模型（用于 /v1/audio/transcriptions 缺省选它）。
var AudioASRModels = []string{AudioASRModelDoubao, AudioASRModelQwen}

// SpeechRequest 语音合成入站参数。
type SpeechRequest struct {
	Text       string // 文本（可多段，以 []string 传上游）
	Voice      string // 音色，缺省 longjiqi
	Format     string // 如 MP3_16000HZ_MONO_128KBPS / WAV_16000HZ_MONO_16BIT
	Volume     int    // 0-100，0 表示缺省
	SpeechRate float64
	PitchRate  float64
}

// SpeechSynthesize 调上游 TTS，返回音频字节与 Content-Type。
func (c *Client) SpeechSynthesize(ctx context.Context, acct *auth.Auth, req SpeechRequest) ([]byte, string, error) {
	if acct == nil {
		return nil, "", &Error{Kind: ErrClient, Status: 400, Msg: "账号为空"}
	}
	key := bearerFor(acct)
	if key == "" {
		return nil, "", &Error{Kind: ErrSessionDead, Status: 401, Msg: "账号没有 API Key"}
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, "", &Error{Kind: ErrClient, Status: 400, Msg: "text is required"}
	}
	sp := map[string]any{
		"model":  TTSModel,
		"voice":  orDefault(strings.TrimSpace(req.Voice), TTSDefaultVoice),
		"format": orDefault(strings.TrimSpace(req.Format), "MP3_16000HZ_MONO_128KBPS"),
	}
	if req.Volume > 0 {
		sp["volume"] = req.Volume
	}
	if req.SpeechRate > 0 {
		sp["speechRate"] = req.SpeechRate
	}
	if req.PitchRate > 0 {
		sp["pitchRate"] = req.PitchRate
	}
	body := map[string]any{"text": []string{text}, "synthesis_param": sp}
	raw, _ := json.Marshal(body)
	url := strings.TrimRight(c.manageBase, "/") + "/projects/easyllms/voice/synthesize-audio"
	reqCtx, cancel := context.WithTimeout(ctx, c.idleTimeout())
	defer cancel()
	hreq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, strings.NewReader(string(raw)))
	if err != nil {
		return nil, "", &Error{Kind: ErrServer, Status: 500, Msg: "构造语音合成请求失败"}
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "*/*")
	hreq.Header.Set("User-Agent", c.currentUA())
	hreq.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.httpClient().Do(hreq)
	if err != nil {
		return nil, "", &Error{Kind: ErrServer, Status: 502, Msg: "语音合成请求失败"}
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode >= 400 {
		kind := Classify(resp.StatusCode, string(out))
		msg := upstreamMsg(out)
		if msg == "" {
			msg = truncate(errorText(out), 300)
		}
		if msg == "" {
			msg = "语音合成上游返回错误"
		}
		return nil, "", &Error{Kind: kind, Status: resp.StatusCode, Msg: msg}
	}
	if len(out) == 0 {
		// 实测：不存在的音色会 200 但返回 0 字节。
		return nil, "", &Error{Kind: ErrClient, Status: 400, Msg: "语音合成返回空音频（音色不可用或未配置？可用音色：" + TTSDefaultVoice + "）"}
	}
	if ct == "" {
		ct = "audio/mpeg"
	}
	return out, ct, nil
}

// AudioTranscribeRequest 语音转写入站参数（已归一）。
type AudioTranscribeRequest struct {
	Model    string // 对话模型（无 realm 前缀）；空 → 缺省 Doubao 多模态
	Audio    []byte // 音频字节
	Format   string // mp3 / wav / ...
	Language string // 可选
	Prompt   string // 可选：引导词
}

// AudioTranscribe 用多模态对话模型做语音识别，返回转写文本。
func (c *Client) AudioTranscribe(ctx context.Context, acct *auth.Auth, req AudioTranscribeRequest) (string, error) {
	if acct == nil {
		return "", &Error{Kind: ErrClient, Status: 400, Msg: "账号为空"}
	}
	if len(req.Audio) == 0 {
		return "", &Error{Kind: ErrClient, Status: 400, Msg: "audio file is required"}
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = AudioASRModelDoubao
	}
	// 归一到上游模型目录名（大小写不敏感，去掉 realm 前缀）。
	if i := strings.Index(model, ":"); i >= 0 {
		model = model[i+1:]
	}
	known := ""
	for _, m := range AudioASRModels {
		if strings.EqualFold(m, model) {
			known = m
			break
		}
	}
	if known == "" {
		return "", &Error{Kind: ErrClient, Status: 400, Msg: "unsupported audio model: " + model + "（可用：" + strings.Join(AudioASRModels, ", ") + "）"}
	}
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "mp3"
	}
	// 上游 input_audio.data 必须是 raw base64（不能带 data: URI 前缀）。
	b64 := base64.StdEncoding.EncodeToString(req.Audio)
	text := "请原样转写这段语音，只输出文字，不要解释。"
	if strings.TrimSpace(req.Prompt) != "" {
		text = req.Prompt
	}
	if strings.TrimSpace(req.Language) != "" {
		text += "（语言：" + req.Language + "）"
	}
	content := []map[string]any{
		{"type": "text", "text": text},
		{"type": "input_audio", "input_audio": map[string]any{"data": b64, "format": format}},
	}
	payload := map[string]any{
		"model": known,
		"messages": []map[string]any{
			{"role": "user", "content": content},
		},
		"stream":     false,
		"max_tokens": 1024,
	}
	body, _ := json.Marshal(payload)
	rc, status, respBody, err := c.ChatStreamCtx(ctx, acct, body, "")
	if err != nil {
		return "", err
	}
	defer rc.Close()
	raw, _ := io.ReadAll(io.LimitReader(rc, 4<<20))
	if status != http.StatusOK && status != 0 {
		return "", &Error{Kind: Classify(status, string(respBody)), Status: status, Msg: truncate(string(respBody), 300)}
	}
	reply, _, ok := extractChatReply(raw)
	if !ok {
		if msg := upstreamMsg(raw); msg != "" {
			return "", &Error{Kind: ErrServer, Status: 502, Msg: msg}
		}
		return "", &Error{Kind: ErrServer, Status: 502, Msg: "转写响应解析失败"}
	}
	return strings.TrimSpace(reply), nil
}
