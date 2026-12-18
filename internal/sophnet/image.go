// image.go 生图（SophNet easyllms 端点）。
//
// 两个可用端点（实测）：
//   - 同步：POST {manageBase}/projects/{pid}/easyllms/imagegenerator
//     body {model,prompt,size,watermark} → {data:[{url}]}（Doubao-Seedream-5.5 走这里）
//   - 异步任务：POST {manageBase}/projects/{pid}/easyllms/imagegenerator/task
//     body {model,input:{prompt,images?},parameters:{size}} → {output:{taskId}}
//     GET  {manageBase}/projects/{pid}/easyllms/imagegenerator/task/{taskId}
//     → {output:{taskStatus:SUCCEEDED,results:[{url}]}}（Qwen-Image / Qwen-Image-Edit-2509）
//
// 鉴权用账号 API Key（scak-）。模型不支持时上游回 400/20030，网关按业务错误透出。
package sophnet

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// 生图模型（上游 easyllms 端点接受的名字）。
const (
	ImageModelSeedream = "Doubao-Seedream-5.5"
	ImageModelQwen     = "Qwen-Image"
	ImageModelQwenEdit = "Qwen-Image-Edit-2509"
)

// 支持的生图模型集合（用于路由/校验）。
var ImageModels = []string{ImageModelSeedream, ImageModelQwen, ImageModelQwenEdit}

// ImageGenRequest 生图/图生图入站参数（已归一）。
type ImageGenRequest struct {
	Model   string // 上游模型名（无 realm 前缀）
	Prompt  string
	Size    string // WxH，如 1024x1024
	Quality string
	Images  []string // 图生图参考图：URL 或 data URI
}

// ImageGenResult 生图结果。
type ImageGenResult struct {
	URLs      []string
	Model     string
	RequestID string
}

// IsImageModel 判断是否受支持的 生图模型（大小写不敏感）。
func IsImageModel(model string) bool {
	for _, m := range ImageModels {
		if strings.EqualFold(m, model) {
			return true
		}
	}
	return false
}

// imageURL 生图端点地址（管理面基址 + 项目 easyllms）。
func (c *Client) imageURL(projectID, suffix string) string {
	return strings.TrimRight(c.manageBase, "/") + "/projects/" + projectID + "/easyllms/imagegenerator" + suffix
}

// ImageGenerate 生文图/图生图：按模型路由到同步或异步端点，返回图片 URL 列表。
func (c *Client) ImageGenerate(ctx context.Context, acct *auth.Auth, req ImageGenRequest) (*ImageGenResult, error) {
	if acct == nil {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "账号为空"}
	}
	if acct.ProjectID == "" {
		return nil, &Error{Kind: ErrClient, Status: 400, Msg: "账号没有项目上下文"}
	}
	model := req.Model
	if model == "" {
		model = ImageModelSeedream
	}
	key := bearerFor(acct)
	if key == "" {
		return nil, &Error{Kind: ErrSessionDead, Status: 401, Msg: "账号没有 API Key"}
	}
	if isSyncImageModel(model) {
		return c.imageSyncGenerate(ctx, key, acct.ProjectID, model, req)
	}
	return c.imageTaskGenerate(ctx, key, acct.ProjectID, model, req)
}

// isSyncImageModel 同步端点只支持 Seedream（其它模型同步端点回 20031 不支持）。
func isSyncImageModel(model string) bool {
	return strings.EqualFold(model, ImageModelSeedream)
}

// imageSyncGenerate 同步生图（Seedream）：POST .../imagegenerator。
// size 用 "1K"/"2K" 或 WxH 均可（上游接受）；为空时缺省 1K。
func (c *Client) imageSyncGenerate(ctx context.Context, key, projectID, model string, req ImageGenRequest) (*ImageGenResult, error) {
	body := map[string]any{
		"model":     model,
		"prompt":    req.Prompt,
		"size":      imageSizeSeedream(req.Size),
		"watermark": false,
	}
	raw, err := c.imageJSON(ctx, http.MethodPost, c.imageURL(projectID, ""), key, body)
	if err != nil {
		return nil, err
	}
	var out struct {
		Model string `json:"model"`
		Data  []struct {
			URL string `json:"url"`
			B64 string `json:"b64_json"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图响应解析失败"}
	}
	res := &ImageGenResult{Model: orDefault(out.Model, model), RequestID: out.RequestID}
	for _, d := range out.Data {
		if d.URL != "" {
			res.URLs = append(res.URLs, d.URL)
		}
	}
	if len(res.URLs) == 0 {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图响应没有图片"}
	}
	return res, nil
}

// imageSizeSeedream 归一 Seedream 的 size：空/不可用 → "1K"；WxH 保留。
func imageSizeSeedream(size string) string {
	s := strings.TrimSpace(size)
	if s == "" {
		return "1K"
	}
	// 上游接受 "1K"/"2K"/"4K" 与 WxH；小写 k 归一为大写。
	up := strings.ToUpper(s)
	if up == "1K" || up == "2K" || up == "4K" {
		return up
	}
	if _, _, ok := parseSizeWH(s); ok {
		return s
	}
	return "1K"
}

// imageTaskGenerate 异步任务生图（Qwen-Image / Qwen-Image-Edit-2509）：
// 提交 → 轮询 → 取 URL。
func (c *Client) imageTaskGenerate(ctx context.Context, key, projectID, model string, req ImageGenRequest) (*ImageGenResult, error) {
	input := map[string]any{"prompt": req.Prompt}
	if len(req.Images) > 0 {
		input["images"] = req.Images
	}
	body := map[string]any{"model": model, "input": input}
	// 实测 Qwen-Image-Edit-2509 带 parameters 会 500「图片生成任务创建失败」，
	// 只有 Qwen-Image 需要（且只接受 1328*1328）。
	if !strings.EqualFold(model, ImageModelQwenEdit) {
		body["parameters"] = map[string]any{"size": imageSizeQwen(req.Size)}
	}
	raw, err := c.imageJSON(ctx, http.MethodPost, c.imageURL(projectID, "/task"), key, body)
	if err != nil {
		return nil, err
	}
	var sub struct {
		Output struct {
			TaskID     string `json:"taskId"`
			TaskStatus string `json:"taskStatus"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &sub); err != nil || sub.Output.TaskID == "" {
		// 业务错误（如模型不支持）：上游有时 200 但 status!=0。
		if msg := upstreamMsg(raw); msg != "" {
			return nil, &Error{Kind: ErrClient, Status: 400, Msg: msg}
		}
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图任务提交失败（响应无 taskId）"}
	}
	return c.imageTaskPoll(ctx, key, projectID, model, sub.Output.TaskID, sub.Output.TaskStatus)
}

// imageSizeQwen 归一 Qwen 生图的 size：实测上游只接受 "1328*1328"（官方模板值）；
// 其它尺寸（1024*1024、1024x1024、1536*1536 等）一律回 20011「模型未部署或不支持该接口」。
// 所以固定用 1328*1328，忽略入站 size。
func imageSizeQwen(_ string) string { return "1328*1328" }

// imageTaskPoll 轮询任务直到 SUCCEEDED/FAILED/超时。
func (c *Client) imageTaskPoll(ctx context.Context, key, projectID, model, taskID, status string) (*ImageGenResult, error) {
	deadline := time.Now().Add(c.idleTimeout())
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	for {
		if status == "SUCCEEDED" || status == "FAILED" || status == "CANCELED" {
			break
		}
		if time.Now().After(deadline) {
			return nil, &Error{Kind: ErrGateway, Status: 504, Msg: "生图任务轮询超时"}
		}
		select {
		case <-ctx.Done():
			return nil, &Error{Kind: ErrClient, Status: 499, Msg: "请求已取消"}
		case <-time.After(2 * time.Second):
		}
		raw, err := c.imageJSON(ctx, http.MethodGet, c.imageURL(projectID, "/task/"+taskID), key, nil)
		if err != nil {
			return nil, err
		}
		var st struct {
			Output struct {
				TaskStatus string `json:"taskStatus"`
				Results    []struct {
					URL string `json:"url"`
				} `json:"results"`
			} `json:"output"`
		}
		if err := json.Unmarshal(raw, &st); err == nil {
			status = st.Output.TaskStatus
			if status == "SUCCEEDED" {
				res := &ImageGenResult{Model: model}
				for _, r := range st.Output.Results {
					if r.URL != "" {
						res.URLs = append(res.URLs, r.URL)
					}
				}
				if len(res.URLs) == 0 {
					return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图任务成功但没有结果 URL"}
				}
				return res, nil
			}
		}
	}
	if status == "FAILED" || status == "CANCELED" {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图任务失败（" + status + "）"}
	}
	return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图任务状态未知"}
}

// imageJSON 发 JSON 请求到 easyllms 端点（body 为 nil 时用 GET），返回响应体。
func (c *Client) imageJSON(ctx context.Context, method, url, key string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造生图请求失败"}
		}
		rd = bytes.NewReader(raw)
	}
	reqCtx, cancel := context.WithTimeout(ctx, c.idleTimeout())
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, url, rd)
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造生图请求失败"}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.currentUA())
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图请求失败"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		kind := Classify(resp.StatusCode, string(raw))
		msg := upstreamMsg(raw)
		if msg == "" {
			msg = truncate(errorText(raw), 300)
		}
		if msg == "" {
			msg = "生图上游返回错误"
		}
		return nil, &Error{Kind: kind, Status: resp.StatusCode, Msg: msg}
	}
	return raw, nil
}

// upstreamMsg 从响应 JSON 里取 message（{message} 或 {error:{message}}）。
func upstreamMsg(raw []byte) string {
	var top map[string]any
	if json.Unmarshal(raw, &top) != nil {
		return ""
	}
	if m := text(top, "message", "msg"); m != "" {
		return m
	}
	if e, ok := top["error"].(map[string]any); ok {
		if m := text(e, "message", "msg"); m != "" {
			return m
		}
	}
	return ""
}

// parseSizeWH 解析 "WxH" 或 "W*H"。
func parseSizeWH(size string) (int, int, bool) {
	s := strings.ToLower(strings.TrimSpace(size))
	s = strings.ReplaceAll(s, "*", "x")
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	h, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// FetchImageBytes 下载生图结果的 URL → 字节（用于转 b64_json）。
func FetchImageBytes(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := sharedHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("下载图片失败：HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

// B64Of 把 URL 内容或 data URI 转 base64 字符串（用于 OpenAI b64_json 响应）。
func B64Of(ctx context.Context, url string) (string, error) {
	if strings.HasPrefix(url, "data:") {
		if i := strings.Index(url, ","); i > 0 {
			return url[i+1:], nil
		}
	}
	raw, err := FetchImageBytes(ctx, url)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}
