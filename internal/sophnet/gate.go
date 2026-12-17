// gate.go 出站闸门 + 生图（SophNet 兼容符号）。
package sophnet

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jornlin/sophnet2api-panel/internal/auth"
)

// WaitGateUntil 兼容旧签名：SophNet 无全局排队闸门，直接返回。
func (c *Client) WaitGateUntil(ctx context.Context, deadline time.Time) { _ = ctx; _ = deadline }

// WaitSendSlot 兼容旧签名：最小出站间隔（空实现）。
func (c *Client) WaitSendSlot(ctx context.Context) { _ = ctx }

func asAuth(acct interface{}) *auth.Auth {
	if a, ok := acct.(*auth.Auth); ok {
		return a
	}
	return nil
}

// ImageGen 文生图：POST {llmBase}/v1/images/generations。
func (c *Client) ImageGen(ctx context.Context, acct interface{}, payload []byte) ([]byte, error) {
	return c.imageCall(ctx, acct, payload, "")
}

// ImageEdit 图生图：POST {llmBase}/v1/images/edits（multipart 直通）。
func (c *Client) ImageEdit(ctx context.Context, acct interface{}, contentType string, payload []byte) ([]byte, error) {
	return c.imageCall(ctx, acct, payload, contentType)
}

func (c *Client) imageCall(ctx context.Context, acct interface{}, payload []byte, contentType string) ([]byte, error) {
	base := strings.TrimRight(c.llmBase, "/")
	path := "/v1/images/generations"
	if contentType != "" {
		path = "/v1/images/edits"
	}
	if strings.HasSuffix(base, "/v1") {
		path = strings.TrimPrefix(path, "/v1")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(payload))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 500, Msg: "构造生图请求失败"}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", c.currentUA())
	if tok := bearerFor(asAuth(acct)); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	// 生图可能 300s：用 idle（或父 ctx）超时。
	reqCtx, cancel := context.WithTimeout(ctx, c.idleTimeout())
	defer cancel()
	resp, err := c.httpClient().Do(req.WithContext(reqCtx))
	if err != nil {
		return nil, &Error{Kind: ErrServer, Status: 502, Msg: "生图请求失败"}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 400 {
		kind := Classify(resp.StatusCode, string(body))
		msg := truncate(errorText(body), 300)
		if msg == "" {
			msg = "生图上游返回错误"
		}
		return nil, &Error{Kind: kind, Status: resp.StatusCode, Msg: msg}
	}
	return body, nil
}
