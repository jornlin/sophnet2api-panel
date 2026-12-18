// video.go 视频生成（SophNet easyllms videogenerator 端点，实测）。
//
// 异步任务：
//   - 提交：POST {manageBase}/projects/easyllms/videogenerator/generate
//     body {model, content:[{type:"text",text}|{type:"image_url",image_url:{url}}], parameters:{size|resolution|duration|watermark}}
//     → {status:0, result:{task_id}}
//   - 查询：GET  {manageBase}/projects/easyllms/videogenerator/task/{task_id}
//     → {id, model, status:"running|succeeded|failed", content:{video_url}, usage:{duration,size,resolution,completion_tokens}}
//
// 实测可用：Wan2.2-T2V-Plus（文生视频）、Wan2.2-I2V-Plus（图生视频）；
// MiniMax-H3 上游返回 20011 未部署（保留在目录里但标不可用）。
package sophnet

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// 视频模型（上游 easyllms videogenerator 端点接受的名字）。
const (
	VideoModelWanT2V = "Wan2.2-T2V-Plus"
	VideoModelWanI2V = "Wan2.2-I2V-Plus"
)

// 可用的视频模型。
var VideoModels = []string{VideoModelWanT2V, VideoModelWanI2V}

// IsVideoModel 判断是否可用的视频模型（大小写不敏感）。
func IsVideoModel(model string) bool {
	for _, m := range VideoModels {
		if strings.EqualFold(m, model) {
			return true
		}
	}
	return false
}

// VideoGenRequest 视频生成入站参数（已归一）。
type VideoGenRequest struct {
	Model     string // 上游模型名（无 realm 前缀）
	Prompt    string
	ImageURL  string // 图生视频首帧（可选）
	Size      string // 如 480*832；缺省按模型默认
	Duration  int    // 秒，缺省 5
	Watermark bool
}

// VideoGenResult 视频任务状态（提交后或查询）。
type VideoGenResult struct {
	TaskID     string
	Model      string
	Status     string // pending | running | succeeded | failed
	VideoURL   string
	Duration   int
	Size       string
	Resolution string
	Tokens     int64
	CreatedAt  int64
	Error      string
}

// VideoGenerate 提交视频生成任务，返回 task_id。
func (c *Client) VideoGenerate(ctx context.Context, a *auth.Auth, req VideoGenRequest) (*VideoGenResult, error) {
	if a == nil {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "账号为空"}
	}
	key := bearerFor(a)
	if key == "" {
		return nil, &Error{Kind: ErrSessionDead, Status: 401, Msg: "账号没有 API Key"}
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = VideoModelWanT2V
	}
	if !IsVideoModel(model) {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "不支持的视频模型：" + model + "（可用：" + strings.Join(VideoModels, ", ") + "）"}
	}
	content := make([]map[string]any, 0, 2)
	if strings.TrimSpace(req.ImageURL) != "" {
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": req.ImageURL}})
	}
	content = append(content, map[string]any{"type": "text", "text": req.Prompt})

	params := map[string]any{"watermark": req.Watermark}
	if s := strings.TrimSpace(req.Size); s != "" {
		params["size"] = normalizeVideoSize(s)
	}
	if req.Duration > 0 {
		params["duration"] = req.Duration
	}
	body := map[string]any{"model": model, "content": content, "parameters": params}
	url := strings.TrimRight(c.manageBase, "/") + "/projects/easyllms/videogenerator/generate"
	raw, err := c.videoJSON(ctx, http.MethodPost, url, key, body)
	if err != nil {
		return nil, err
	}
	var env struct {
		Status  int    `json:"status"`
		Message string `json:"message"`
		Result  struct {
			TaskID string `json:"task_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "视频任务提交响应解析失败"}
	}
	if env.Status != 0 && env.Status != 200 {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: orDefault(env.Message, "视频任务提交失败")}
	}
	if env.Result.TaskID == "" {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "视频任务提交响应缺少 task_id"}
	}
	return &VideoGenResult{TaskID: env.Result.TaskID, Model: model, Status: "pending"}, nil
}

// VideoTaskOf 查询视频任务状态。
func (c *Client) VideoTaskOf(ctx context.Context, a *auth.Auth, taskID string) (*VideoGenResult, error) {
	if a == nil {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "账号为空"}
	}
	key := bearerFor(a)
	if key == "" {
		return nil, &Error{Kind: ErrSessionDead, Status: 401, Msg: "账号没有 API Key"}
	}
	if strings.TrimSpace(taskID) == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "缺少 task_id"}
	}
	url := strings.TrimRight(c.manageBase, "/") + "/projects/easyllms/videogenerator/task/" + taskID
	raw, err := c.videoJSON(ctx, http.MethodGet, url, key, nil)
	if err != nil {
		return nil, err
	}
	// 单任务接口直接返回对象（非信封）；也兼容 {status:0,result:{...}} 信封。
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "视频任务响应解析失败"}
	}
	if res, ok := top["result"].(map[string]any); ok {
		top = res
	}
	out := &VideoGenResult{
		TaskID: text(top, "id", "task_id"),
		Model:  text(top, "model"),
		Status: strings.ToLower(text(top, "status")),
	}
	if out.TaskID == "" {
		out.TaskID = taskID
	}
	if content, ok := top["content"].(map[string]any); ok {
		out.VideoURL = text(content, "video_url")
	}
	if usage, ok := top["usage"].(map[string]any); ok {
		out.Duration = int(ftext(usage, "duration"))
		out.Size = text(usage, "size")
		out.Resolution = text(usage, "resolution")
		out.Tokens = int64(ftext(usage, "completion_tokens"))
	}
	out.CreatedAt = int64(ftext(top, "created_at"))
	if msg := text(top, "error", "message"); msg != "" && out.Status == "failed" {
		out.Error = msg
	}
	if out.Status == "success" {
		out.Status = "succeeded"
	}
	return out, nil
}

// videoJSON 发请求到 videogenerator 端点（GET/POST）。
func (c *Client) videoJSON(ctx context.Context, method, url, key string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造视频请求失败"}
		}
		rd = bytes.NewReader(raw)
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.shortTimeout())
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, url, rd)
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造视频请求失败"}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.currentUA())
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "视频请求失败"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 400 {
		kind := Classify(resp.StatusCode, string(raw))
		msg := upstreamMsg(raw)
		if msg == "" {
			msg = truncate(errorText(raw), 300)
		}
		if msg == "" {
			msg = "视频上游返回错误"
		}
		return nil, &Error{Kind: kind, Status: resp.StatusCode, Msg: msg}
	}
	return raw, nil
}

// normalizeVideoSize 归一视频 size 为 "W*H"（上游用星号）。
func normalizeVideoSize(size string) string {
	w, h, ok := parseSizeWH(size)
	if !ok {
		return size
	}
	return strconv.Itoa(w) + "*" + strconv.Itoa(h)
}

// ModelAvailable 判断目录条目的能力是否在上游可用（用于 /v1/models 与面板标注状态）。
//   - image：在 ImageModels 里 → 可用；否则不可用（保存保留 + 标状态，不删除）。
//   - video：在 VideoModels 里 → 可用；否则不可用。
//   - 其它类别（chat/asr/tts/embedding）：视为可用（不额外判断）。
func ModelAvailable(category, id string) (bool, string) {
	switch category {
	case "image":
		if IsImageModel(id) {
			return true, ""
		}
		return false, "上游未部署或暂不支持该图片生成模型"
	case "video":
		if IsVideoModel(id) {
			return true, ""
		}
		return false, "上游未部署或暂不支持该视频生成模型"
	}
	return true, ""
}
