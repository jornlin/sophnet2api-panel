// audio.go OpenAI 兼容音频端点：
//
//	POST /v1/audio/speech          语音合成（TTS）→ 直接返回音频字节
//	POST /v1/audio/transcriptions  语音转写（ASR，multipart 上传 file）→ {text} / verbose_json
//
// TTS 出站走 sophnet.SpeechSynthesize（easyllms voice/synthesize-audio，返回音频字节）；
// ASR 出站走对话模型（多模态 input_audio，默认 doubao-seed-2-0-mini-260428）。
// 与 chat 共用账号池：选号 → 出站 → 释放。
package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
	"github.com/jornlin/sophnet2api-panel/internal/usage"
)

// speechRequest POST /v1/audio/speech 入站体（OpenAI 形状）。
type speechRequest struct {
	Model          string  `json:"model"`
	Input          string  `json:"input"`
	Voice          string  `json:"voice"`
	ResponseFormat string  `json:"response_format"` // mp3 | wav | pcm | opus | aac | flac
	Speed          float64 `json:"speed"`           // 0.25–4.0
}

// audioSpeeches POST /v1/audio/speech：语合成。
func (h *Handler) audioSpeeches(w http.ResponseWriter, r *http.Request) {
	body, err := readCappedBody(r)
	if errors.Is(err, errBodyTooLarge) {
		writeOpenAIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds 8MB limit")
		return
	}
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "read body: "+err.Error())
		return
	}
	var req speechRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Input) == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "input is required")
		return
	}
	// OpenAI 的 response_format → 上游 format 串（上游要求 编码_采样率_声道_码率 的形式）。
	upFmt := openAITTSFormat(req.ResponseFormat)
	sp := sophnet.SpeechRequest{
		Text:       req.Input,
		Voice:      req.Voice,
		Format:     upFmt,
		SpeechRate: req.Speed,
	}
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key", "no account with API Key")
		return
	}
	if tr := traceFrom(r); tr != nil {
		tr.Model = "tts:" + sophnet.TTSModel
	}
	tried := map[string]bool{}
	var lastErr error
	for i := 0; i < h.cfg.MaxRotate; i++ {
		if r.Context().Err() != nil {
			return
		}
		acct, release := h.acquireAccount(r.Context(), tried, "", "")
		if acct == nil {
			break
		}
		tried[acct.UID] = true
		if acct.APIKeyValue() == "" {
			release()
			continue
		}
		if tr := traceFrom(r); tr != nil {
			tr.noteAttempt(acct)
		}
		started := time.Now()
		var out []byte
		var ctype string
		var err error
		func() {
			defer release()
			out, ctype, err = h.cfg.Upstream.SpeechSynthesize(r.Context(), acct, sp)
		}()
		if err != nil {
			var ue *sophnet.Error
			if errors.As(err, &ue) && ue.Kind == sophnet.ErrSessionDead {
				h.cfg.Pool.NoteSessionDead(acct.UID)
			} else if errors.As(err, &ue) && ue.Kind != sophnet.ErrClient && ue.Kind != sophnet.ErrNone {
				h.noteFailure(acct.UID, ue.Kind, ue.RetryAfterSecs)
			} else if !errors.As(err, &ue) {
				h.noteFailure(acct.UID, sophnet.ErrServer, 0)
			}
			lastErr = err
			if errors.As(err, &ue) && (ue.Kind == sophnet.ErrClient || ue.Kind == sophnet.ErrNone) {
				writeOpenAIError(w, statusOfClientErr(ue), "upstream_rejected", ue.Msg)
				return
			}
			continue
		}
		h.cfg.Pool.NoteSuccess(acct.UID)
		h.noteAudioUsage(acct.UID, "tts:"+sophnet.TTSModel, started, true, 0)
		if tr := traceFrom(r); tr != nil {
			if tr.TTFBMs == 0 {
				tr.TTFBMs = time.Since(tr.Start).Milliseconds()
			}
			if tr.UpTTFBMs == 0 {
				tr.UpTTFBMs = time.Since(started).Milliseconds()
			}
		}
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Length", itoa(len(out)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
		return
	}
	msg := "all accounts unavailable (cooling/disabled)"
	if lastErr != nil {
		msg += ": " + lastErr.Error()
	}
	writeOpenAIError(w, http.StatusServiceUnavailable, "no_healthy_account", msg)
}

// audioTranscriptions POST /v1/audio/transcriptions（multipart 上传 file）：
// 转写音频为文字。response_format=text 时返回纯文本，其余返回 {text}（缺省 json）。
func (h *Handler) audioTranscriptions(w http.ResponseWriter, r *http.Request) {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "content-type must be multipart/form-data")
		return
	}
	form, err := parseAudioTranscriptionForm(r.Body, params["boundary"])
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if len(form.File) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "file is required")
		return
	}
	model := strings.TrimSpace(form.Model)
	if model == "" {
		model = sophnet.AudioASRModelDoubao
	}
	if tr := traceFrom(r); tr != nil {
		tr.Model = "asr:" + model
	}
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key", "no account with API Key")
		return
	}
	tried := map[string]bool{}
	var lastErr error
	for i := 0; i < h.cfg.MaxRotate; i++ {
		if r.Context().Err() != nil {
			return
		}
		acct, release := h.acquireAccount(r.Context(), tried, "", "")
		if acct == nil {
			break
		}
		tried[acct.UID] = true
		if acct.APIKeyValue() == "" {
			release()
			continue
		}
		if tr := traceFrom(r); tr != nil {
			tr.noteAttempt(acct)
		}
		started := time.Now()
		var text string
		var err error
		func() {
			defer release()
			text, err = h.cfg.Upstream.AudioTranscribe(r.Context(), acct, sophnet.AudioTranscribeRequest{
				Model: model, Audio: form.File, Format: form.Format, Language: form.Language, Prompt: form.Prompt,
			})
		}()
		if err != nil {
			var ue *sophnet.Error
			if errors.As(err, &ue) && ue.Kind == sophnet.ErrSessionDead {
				h.cfg.Pool.NoteSessionDead(acct.UID)
			} else if errors.As(err, &ue) && ue.Kind != sophnet.ErrClient && ue.Kind != sophnet.ErrNone {
				h.noteFailure(acct.UID, ue.Kind, ue.RetryAfterSecs)
			} else if !errors.As(err, &ue) {
				h.noteFailure(acct.UID, sophnet.ErrServer, 0)
			}
			lastErr = err
			if errors.As(err, &ue) && (ue.Kind == sophnet.ErrClient || ue.Kind == sophnet.ErrNone) {
				writeOpenAIError(w, statusOfClientErr(ue), "upstream_rejected", ue.Msg)
				return
			}
			continue
		}
		h.cfg.Pool.NoteSuccess(acct.UID)
		h.noteAudioUsage(acct.UID, "asr:"+model, started, true, 0)
		if tr := traceFrom(r); tr != nil {
			if tr.TTFBMs == 0 {
				tr.TTFBMs = time.Since(tr.Start).Milliseconds()
			}
			if tr.UpTTFBMs == 0 {
				tr.UpTTFBMs = time.Since(started).Milliseconds()
			}
		}
		if strings.EqualFold(form.ResponseFormat, "text") {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(text))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"text": text})
		return
	}
	msg := "all accounts unavailable (cooling/disabled)"
	if lastErr != nil {
		msg += ": " + lastErr.Error()
	}
	writeOpenAIError(w, http.StatusServiceUnavailable, "no_healthy_account", msg)
}

// audioTranscriptionForm 解析 /v1/audio/transcriptions 的 multipart 表单。
type audioTranscriptionForm struct {
	File           []byte
	Model          string
	Language       string
	Prompt         string
	ResponseFormat string
	Format         string
	Filename       string
}

func parseAudioTranscriptionForm(body io.Reader, boundary string) (*audioTranscriptionForm, error) {
	if boundary == "" {
		return nil, errors.New("missing multipart boundary")
	}
	reader := multipart.NewReader(body, boundary)
	out := &audioTranscriptionForm{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := part.FormName()
		if name == "file" || part.FileName() != "" {
			raw, _ := io.ReadAll(io.LimitReader(part, 64<<20))
			out.File = raw
			out.Filename = part.FileName()
			if out.Format == "" {
				out.Format = audioFormatFromName(part.FileName())
			}
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(part, 64<<10))
		val := strings.TrimSpace(string(raw))
		switch name {
		case "model":
			out.Model = val
		case "language":
			out.Language = val
		case "prompt":
			out.Prompt = val
		case "response_format":
			out.ResponseFormat = val
		}
	}
	if out.Format == "" {
		out.Format = "mp3"
	}
	return out, nil
}

// audioFormatFromName 由文件名扩展名推断音频格式（mp3/wav/webm/m4a/ogg/flac）。
func audioFormatFromName(name string) string {
	name = strings.ToLower(name)
	switch {
	case strings.HasSuffix(name, ".mp3"):
		return "mp3"
	case strings.HasSuffix(name, ".wav"):
		return "wav"
	case strings.HasSuffix(name, ".m4a"), strings.HasSuffix(name, ".mp4"):
		return "m4a"
	case strings.HasSuffix(name, ".webm"):
		return "webm"
	case strings.HasSuffix(name, ".ogg"), strings.HasSuffix(name, ".opus"):
		return "opus"
	case strings.HasSuffix(name, ".flac"):
		return "flac"
	case strings.HasSuffix(name, ".aac"):
		return "aac"
	case strings.HasSuffix(name, ".pcm"):
		return "pcm"
	}
	return "mp3"
}

// openAITTSFormat 把 OpenAI 的 response_format 映射到上游 TTS 的 format 串。
func openAITTSFormat(f string) string {
	switch strings.ToLower(strings.TrimSpace(f)) {
	case "wav":
		return "WAV_16000HZ_MONO_16BIT"
	case "pcm":
		return "PCM_16000HZ_MONO_16BIT"
	case "opus", "flac", "aac":
		// 上游主要支持 mp3/wav/pcm；不支持的回落 mp3
		return "MP3_16000HZ_MONO_128KBPS"
	default:
		return "MP3_16000HZ_MONO_128KBPS"
	}
}

// itoa 轻量整数转字符串。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// noteAudioUsage 把一次音频请求记进用量台账。
func (h *Handler) noteAudioUsage(uid, model string, started time.Time, ok bool, tokens int64) {
	if h.cfg.Usage == nil {
		return
	}
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs < 1 {
		latencyMs = 1
	}
	d := usage.Delta{LatencyMs: latencyMs, HasLatency: true}
	if tokens > 0 {
		d.TotalTokens, d.HasTotal = tokens, true
	}
	h.cfg.Usage.Add(time.Now(), uid, model, d, ok)
}
