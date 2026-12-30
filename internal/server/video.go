// video.go OpenAI 风格的视频生成端点（异步任务）：
//
//	POST /v1/videos          提交视频生成任务（文生视频 / 图生视频）
//	GET  /v1/videos/{id}     查询任务状态（queued / in_progress / completed / failed）
//
// 入站：{model, prompt, image?, size?, seconds?/duration?, watermark?}
// 出站：{id, object:"video", model, status, created_at, ...}；完成时带 url（视频地址）。
// 上游（SophNet easyllms videogenerator）是异步任务：提交拿 task_id，轮询 task/{id}。
// 与 chat / 生图共用账号池：选号 → 出站 → 释放（单次调用，不占用轮询期间的名额）。
package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// videoCreateRequest POST /v1/videos 入站体。
type videoCreateRequest struct {
	Model     string `json:"model"`
	Prompt    string `json:"prompt"`
	Image     string `json:"image"`   // 图生视频首帧（URL 或 data URI）
	Size      string `json:"size"`    // 如 480*832 / 1280*720 / 1920*1080
	Seconds   int    `json:"seconds"` // OpenAI 命名
	Duration  int    `json:"duration"`
	Watermark bool   `json:"watermark"`
	// 兼容：content 数组（上游原始形状，可选快速透传）
	Content []map[string]any `json:"content"`
}

// videosCreate POST /v1/videos：提交视频任务，返回 OpenAI 风格任务对象。
func (h *Handler) videosCreate(w http.ResponseWriter, r *http.Request) {
	if h.rejectSophteamOnly(w) {
		return
	}
	body, err := readCappedBody(r)
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "read body: "+err.Error())
		return
	}
	var req videoCreateRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "bad json: "+err.Error())
		return
	}
	if strings.TrimSpace(req.Prompt) == "" && len(req.Content) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "prompt is required")
		return
	}
	model := normalizeVideoModel(req.Model)
	if model == "" {
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found",
			"unsupported video model: "+req.Model+"（可用："+strings.Join(sophnet.VideoModels, ", ")+"）")
		return
	}
	dur := req.Seconds
	if dur <= 0 {
		dur = req.Duration
	}
	chatReq := sophnet.VideoGenRequest{
		Model: model, Prompt: req.Prompt, ImageURL: req.Image,
		Size: req.Size, Duration: dur, Watermark: req.Watermark,
	}
	// 兼容 content 数组形：从里面取 text / image_url。
	if len(req.Content) > 0 {
		chatReq.Prompt = ""
		for _, c := range req.Content {
			typ, _ := c["type"].(string)
			switch typ {
			case "text":
				if t, _ := c["text"].(string); strings.TrimSpace(t) != "" {
					chatReq.Prompt = t
				}
			case "image_url":
				if iu, ok := c["image_url"].(map[string]any); ok {
					if u, _ := iu["url"].(string); u != "" {
						chatReq.ImageURL = u
					}
				}
			}
		}
	}
	if strings.TrimSpace(chatReq.Prompt) == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "prompt is required")
		return
	}
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key", "no account with API Key")
		return
	}
	if tr := traceFrom(r); tr != nil {
		tr.Model = model
	}
	tried := map[string]bool{}
	var lastErr error
	for attempt := 0; ; attempt++ {
		if r.Context().Err() != nil {
			return
		}
		if attempt >= h.retryBudget(lastErr) {
			break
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
		tr := traceFrom(r)
		tr.noteAttempt(acct)
		var res *sophnet.VideoGenResult
		var err error
		func() {
			defer release()
			res, err = h.cfg.Upstream.VideoGenerate(r.Context(), acct, chatReq)
		}()
		if err != nil {
			tr.finishAttempt(err)
			var ue *sophnet.Error
			if errors.As(err, &ue) && ue.Kind == sophnet.ErrSessionDead {
				h.cfg.Pool.NoteSessionDead(acct.UID)
			} else if errors.As(err, &ue) && ue.Kind != sophnet.ErrClient && ue.Kind != sophnet.ErrNone {
				h.noteFailure(acct.UID, ue.Kind, ue.RetryAfterSecs)
			} else if !errors.As(err, &ue) {
				h.noteFailure(acct.UID, sophnet.ErrServer, 0)
			}
			lastErr = err
			if !retryable(err) || attempt+1 >= h.retryBudget(err) {
				break
			}
			if !h.retryBackoff(r.Context(), attempt) {
				return
			}
			continue
		}
		tr.finishAttempt(nil)
		h.cfg.Pool.NoteSuccess(acct.UID)
		writeJSON(w, http.StatusOK, videoTaskObject(res, "/v1/videos/"))
		return
	}
	writeFinalUpstreamError(w, lastErr)
}

// videosGet GET /v1/videos/{id}：查询视频任务。
func (h *Handler) videosGet(w http.ResponseWriter, r *http.Request) {
	if h.rejectSophteamOnly(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "video id is required")
		return
	}
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key", "no account with API Key")
		return
	}
	tried := map[string]bool{}
	var lastErr error
	for attempt := 0; ; attempt++ {
		if r.Context().Err() != nil {
			return
		}
		if attempt >= h.retryBudget(lastErr) {
			break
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
		tr := traceFrom(r)
		tr.noteAttempt(acct)
		var res *sophnet.VideoGenResult
		var err error
		func() {
			defer release()
			res, err = h.cfg.Upstream.VideoTaskOf(r.Context(), acct, id)
		}()
		if err != nil {
			tr.finishAttempt(err)
			var ue *sophnet.Error
			if errors.As(err, &ue) && ue.Kind == sophnet.ErrSessionDead {
				h.cfg.Pool.NoteSessionDead(acct.UID)
			} else if errors.As(err, &ue) && ue.Kind != sophnet.ErrClient && ue.Kind != sophnet.ErrNone {
				h.noteFailure(acct.UID, ue.Kind, ue.RetryAfterSecs)
			} else if !errors.As(err, &ue) {
				h.noteFailure(acct.UID, sophnet.ErrServer, 0)
			}
			lastErr = err
			if !retryable(err) || attempt+1 >= h.retryBudget(err) {
				break
			}
			if !h.retryBackoff(r.Context(), attempt) {
				return
			}
			continue
		}
		tr.finishAttempt(nil)
		writeJSON(w, http.StatusOK, videoTaskObject(res, "/v1/videos/"))
		return
	}
	writeFinalUpstreamError(w, lastErr)
}

// normalizeVideoModel 归一入站 model：去掉 realm 前缀（cn:），大小写不敏感；
// 空 = 缺省 Wan2.2-T2V-Plus；不受支持返回空串（调用方回 400）。
func normalizeVideoModel(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return sophnet.VideoModelWanT2V
	}
	if i := strings.Index(m, ":"); i >= 0 {
		m = m[i+1:]
	}
	m = strings.TrimSpace(m)
	for _, known := range sophnet.VideoModels {
		if strings.EqualFold(known, m) {
			return known
		}
	}
	return ""
}

// videoStatus 上游状态 → OpenAI 视频任务状态。
func videoStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "pending", "queued", "submitted", "":
		return "queued"
	case "running", "in_progress", "processing":
		return "in_progress"
	case "succeeded", "success", "completed", "done":
		return "completed"
	case "failed", "error", "canceled", "cancelled":
		return "failed"
	}
	return strings.ToLower(s)
}

// videoTaskObject 输出 OpenAI 风格视频任务对象。
func videoTaskObject(res *sophnet.VideoGenResult, basePath string) map[string]any {
	out := map[string]any{
		"id":     res.TaskID,
		"object": "video",
		"model":  res.Model,
		"status": videoStatus(res.Status),
	}
	if res.CreatedAt > 0 {
		out["created_at"] = res.CreatedAt
	}
	if res.Status == "succeeded" || res.VideoURL != "" {
		if res.VideoURL != "" {
			out["url"] = res.VideoURL
			out["video_url"] = res.VideoURL
			if basePath != "" {
				out["content_url"] = basePath + res.TaskID + "/content"
			}
			out["completed_at"] = time.Now().Unix()
		}
	}
	if res.Duration > 0 {
		out["seconds"] = res.Duration
	}
	if res.Size != "" {
		out["size"] = res.Size
	}
	if res.Resolution != "" {
		out["resolution"] = res.Resolution
	}
	if res.Tokens > 0 {
		out["usage"] = map[string]any{"completion_tokens": res.Tokens}
	}
	if res.Error != "" {
		out["error"] = map[string]any{"message": res.Error}
	}
	return out
}

// videosContent GET /v1/videos/{id}/content：302 重定向到视频 URL（OpenAI 风格下载端点）。
func (h *Handler) videosContent(w http.ResponseWriter, r *http.Request) {
	if h.rejectSophteamOnly(w) {
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request", "video id is required")
		return
	}
	if !h.cfg.Pool.HasAPIKey() {
		writeOpenAIError(w, http.StatusServiceUnavailable, "no_api_key", "no account with API Key")
		return
	}
	tried := map[string]bool{}
	var lastErr error
	for attempt := 0; ; attempt++ {
		if r.Context().Err() != nil {
			return
		}
		if attempt >= h.retryBudget(lastErr) {
			break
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
		tr := traceFrom(r)
		tr.noteAttempt(acct)
		var res *sophnet.VideoGenResult
		var err error
		func() {
			defer release()
			res, err = h.cfg.Upstream.VideoTaskOf(r.Context(), acct, id)
		}()
		if err != nil {
			tr.finishAttempt(err)
			lastErr = err
			if !retryable(err) || attempt+1 >= h.retryBudget(err) {
				break
			}
			if !h.retryBackoff(r.Context(), attempt) {
				return
			}
			continue
		}
		tr.finishAttempt(nil)
		if res == nil {
			continue
		}
		if videoStatus(res.Status) != "completed" || res.VideoURL == "" {
			writeOpenAIError(w, http.StatusConflict, "video_not_ready", "video is not ready yet (status: "+res.Status+")")
			return
		}
		http.Redirect(w, r, res.VideoURL, http.StatusFound)
		return
	}
	writeFinalUpstreamError(w, lastErr)
}
