// images.go OpenAI 兼容的生图端点：POST /v1/images/generations 与 /v1/images/edits。
//
// 与 chatCompletions 共用同一套账号池（选号 / 在途名额 / 冷却 / 轮转），出站走
// sophnet.ImageGenerate：
//   - Seedream 同步：{manageBase}/projects/{pid}/easyllms/imagegenerator
//   - Qwen-Image / Qwen-Image-Edit-2509 异步任务：.../imagegenerator/task + 轮询
//
// 入站按 OpenAI 形状：{model, prompt, size, quality, response_format, n}；
// 响应恒为 OpenAI 形状：{created, data:[{url | b64_json}], model}。
// 上游返回的是临时 URL：response_format=url 时原样回 URL，b64_json 时网关下载转 base64。
package server

import (
	"encoding/base64"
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

// imageRequest 入站体（OpenAI /images/generations 形状）。
type imageRequest struct {
	Model          string   `json:"model"`
	Prompt         string   `json:"prompt"`
	Size           string   `json:"size"`
	ResponseFormat string   `json:"response_format"`
	N              int      `json:"n"`
	Image          string   `json:"image"`
	Images         []string `json:"images"`
}

const maxImageEditsBytes = 24 << 20

// imagesGenerations 文生图（OpenAI /v1/images/generations）。
func (h *Handler) imagesGenerations(w http.ResponseWriter, r *http.Request) {
	body, err := readCappedBody(r)
	if errors.Is(err, errBodyTooLarge) {
		writeOpenAIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds 8MB limit")
		return
	}
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "read body: "+err.Error())
		return
	}
	var req imageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "prompt is required")
		return
	}
	model := normalizeImageModel(req.Model)
	if model == "" {
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found",
			"unsupported image model: "+req.Model+"（可用："+strings.Join(sophnet.ImageModels, ", ")+"）")
		return
	}
	imgs := req.Images
	if strings.TrimSpace(req.Image) != "" {
		imgs = append([]string{req.Image}, imgs...)
	}
	// 生图模型若带了参考图 → 转图生图（要求编辑/参考图模型）。
	if len(imgs) > 0 && model == sophnet.ImageModelSeedream {
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found",
			"Doubao-Seedream-5.5 是文生图模型，不支持参考图；图生图请改用 Qwen-Image-Edit-2509")
		return
	}
	h.runImage(w, r, sophnet.ImageGenRequest{
		Model: model, Prompt: req.Prompt, Size: req.Size, Images: imgs,
	}, req.ResponseFormat)
}

// imagesEdits 图生图（OpenAI /v1/images/edits，multipart）：从表单取 prompt/size/model/image，
// 图片文件转 data URI 交给 Qwen-Image-Edit-2509（异步任务）。
func (h *Handler) imagesEdits(w http.ResponseWriter, r *http.Request) {
	body, err := readImageEditsBody(r)
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "content-type must be multipart/form-data")
		return
	}
	form, err := parseImageEditForm(body, params["boundary"])
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if strings.TrimSpace(form.Prompt) == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "prompt is required")
		return
	}
	model := normalizeImageModel(form.Model)
	if model == "" && strings.TrimSpace(form.Model) != "" {
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found",
			"unsupported image edit model: "+form.Model+"（可用：Qwen-Image-Edit-2509 / Qwen-Image）")
		return
	}
	if model == sophnet.ImageModelSeedream {
		model = sophnet.ImageModelQwenEdit // Seedream 是文生图同步端点，不接受参考图
	}
	if len(form.Images) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "image is required")
		return
	}
	h.runImage(w, r, sophnet.ImageGenRequest{
		Model: model, Prompt: form.Prompt, Size: form.Size, Images: form.Images,
	}, form.ResponseFormat)
}

// runImage 是两条入口共用的轮转主体：选号 → 出站 → 记账 → 写 OpenAI 响应。
func (h *Handler) runImage(w http.ResponseWriter, r *http.Request, req sophnet.ImageGenRequest, responseFormat string) {
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key",
			"no account with API Key: 请打开面板「账号与Key」页，在账号详情里创建 Key 或粘贴绑定已有的完整 Key（也会写入 accounts/<uid>.json 的 api_key）")
		return
	}
	tried := map[string]bool{}
	var lastErr error
	if tr := traceFrom(r); tr != nil {
		tr.Model = req.Model
	}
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
		started := time.Now()
		var res *sophnet.ImageGenResult
		var err error
		func() {
			defer release()
			if _, rerr := h.cfg.Upstream.RefreshTokenIfNeeded(acct, h.cfg.RefreshSkew); rerr != nil {
				err = rerr
				return
			}
			res, err = h.cfg.Upstream.ImageGenerate(r.Context(), acct, req)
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
			h.noteImageUsage(acct.UID, req.Model, started, false, nil)
			if tr := traceFrom(r); tr != nil && tr.Account == "" {
				tr.Account = accountLabel(acct.UID, acct.Nickname)
			}
			lastErr = err
			if errors.As(err, &ue) {
				// 参数/模型/提示词被拒：换号也没用，如实回给调用方。
				if ue.Kind == sophnet.ErrClient || ue.Kind == sophnet.ErrNone {
					writeOpenAIError(w, statusOfClientErr(ue), "upstream_rejected", ue.Msg)
					return
				}
			}
			continue
		}
		h.cfg.Pool.NoteSuccess(acct.UID)
		if tr := traceFrom(r); tr != nil {
			tr.Account = accountLabel(acct.UID, acct.Nickname)
			if tr.TTFBMs == 0 {
				tr.TTFBMs = time.Since(tr.Start).Milliseconds()
			}
			if tr.UpTTFBMs == 0 {
				tr.UpTTFBMs = time.Since(started).Milliseconds()
			}
		}
		out, derr := buildImageResponse(r, res, responseFormat)
		if derr != nil {
			writeOpenAIError(w, http.StatusBadGateway, "image_fetch_failed", derr.Error())
			h.noteImageUsage(acct.UID, req.Model, started, false, nil)
			return
		}
		h.noteImageUsage(acct.UID, req.Model, started, true, out)
		w.Header().Set("Content-Type", "application/json")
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

// statusOfClientErr 业务错误对应的 HTTP 状态：上游 4xx 原样（400/404/422），其余 400。
func statusOfClientErr(ue *sophnet.Error) int {
	if ue.Status >= 400 && ue.Status < 500 {
		return ue.Status
	}
	return http.StatusBadRequest
}

// buildImageResponse 把上游结果转成 OpenAI 响应体：
// response_format=b64_json → data:[{b64_json}]；其余（含缺省）→ data:[{url}]。
func buildImageResponse(r *http.Request, res *sophnet.ImageGenResult, responseFormat string) ([]byte, error) {
	wantB64 := strings.EqualFold(strings.TrimSpace(responseFormat), "b64_json")
	items := make([]map[string]any, 0, len(res.URLs))
	for _, u := range res.URLs {
		if wantB64 {
			b64, err := sophnet.B64Of(r.Context(), u)
			if err != nil {
				return nil, err
			}
			items = append(items, map[string]any{"b64_json": b64})
		} else {
			items = append(items, map[string]any{"url": u})
		}
	}
	out := map[string]any{
		"created": time.Now().Unix(),
		"data":    items,
		"model":   res.Model,
	}
	if res.RequestID != "" {
		out["request_id"] = res.RequestID
	}
	return json.Marshal(out)
}

// normalizeImageModel 归一入站 model：去掉 realm 前缀（cn:），返回上游模型名；
// 空 = 缺省 Seedream；不受支持返回空串（由调用方回 400）。
func normalizeImageModel(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return sophnet.ImageModelSeedream
	}
	if i := strings.Index(m, ":"); i >= 0 {
		m = m[i+1:]
	}
	m = strings.TrimSpace(m)
	for _, known := range sophnet.ImageModels {
		if strings.EqualFold(known, m) {
			return known
		}
	}
	return ""
}

// readImageEditsBody 读图生图请求体（独立上限，比 chat 的 8MB 宽）。
func readImageEditsBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxImageEditsBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxImageEditsBytes {
		return nil, errors.New("request body exceeds 24MB limit")
	}
	return body, nil
}

// imageEditForm 解析 /images/edits 的 multipart 表单：文本字段 + 图片（转 data URI）。
type imageEditForm struct {
	Prompt         string
	Size           string
	Model          string
	ResponseFormat string
	Images         []string
}

func parseImageEditForm(body []byte, boundary string) (*imageEditForm, error) {
	if boundary == "" {
		return nil, errors.New("missing multipart boundary")
	}
	reader := multipart.NewReader(strings.NewReader(string(body)), boundary)
	out := &imageEditForm{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if part.FileName() != "" {
			raw, _ := io.ReadAll(io.LimitReader(part, 24<<20))
			ct := part.Header.Get("Content-Type")
			if ct == "" {
				ct = "image/png"
			}
			out.Images = append(out.Images, "data:"+ct+";base64,"+base64.StdEncoding.EncodeToString(raw))
			continue
		}
		name := part.FormName()
		raw, _ := io.ReadAll(io.LimitReader(part, 256<<10))
		val := strings.TrimSpace(string(raw))
		switch name {
		case "prompt":
			out.Prompt = val
		case "size":
			out.Size = val
		case "model":
			out.Model = val
		case "response_format":
			out.ResponseFormat = val
		case "image":
			if val != "" {
				out.Images = append(out.Images, val)
			}
		}
	}
	return out, nil
}

// noteImageUsage 把一次生图尝试记进用量台账。
//
// 生图上游回 usage（total/input/output + output_tokens_details.image_tokens），
// 与 chat 同口径：优先取 total，其次 pt+ct；image_tokens 单独记在 completion 侧
// （它就是这次的实际产出计量）。
func (h *Handler) noteImageUsage(uid, model string, started time.Time, ok bool, respBody []byte) {
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs < 1 {
		latencyMs = 1
	}
	d := usage.Delta{LatencyMs: latencyMs, HasLatency: true}
	if len(respBody) > 0 {
		var resp map[string]any
		if json.Unmarshal(respBody, &resp) == nil {
			if u, isMap := resp["usage"].(map[string]any); isMap {
				if tt, has := numField(u, "total_tokens"); has {
					d.TotalTokens, d.HasTotal = tt, true
				}
				if it, has := numField(u, "input_tokens"); has {
					d.PromptTokens, d.HasPromptTokens = it, true
				}
				if ot, has := numField(u, "output_tokens"); has {
					d.CompletionTokens, d.HasCompletion = ot, true
					if ot > 0 {
						d.TokensPerSecond, d.HasTPS = float64(ot)*1000/float64(latencyMs), true
					}
				}
			}
		}
	}
	if h.cfg.Usage != nil {
		h.cfg.Usage.Add(time.Now(), uid, model, d, ok)
	}
}
