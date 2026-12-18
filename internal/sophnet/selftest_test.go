package sophnet

import (
	"strings"
	"testing"
)

func TestSelfTestExtractChatReplyJSON(t *testing.T) {
	raw := []byte(`{"choices":[{"message":{"content":"pong","reasoning_content":"想想"}}]}`)
	reply, reason, ok := extractChatReply(raw)
	if !ok || reply != "pong" || reason != "想想" {
		t.Fatalf("got %q %q %v", reply, reason, ok)
	}
}

func TestSelfTestExtractChatReplySSE(t *testing.T) {
	raw := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"po\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"ng\",\"reasoning_content\":\"r\"}}]}\n\n" +
		"data: [DONE]\n\n")
	reply, reason, ok := extractChatReply(raw)
	if !ok || reply != "pong" || reason != "r" {
		t.Fatalf("got %q %q %v", reply, reason, ok)
	}
}

func TestSelfTestExtractChatReplyGarbage(t *testing.T) {
	if _, _, ok := extractChatReply([]byte("not json")); ok {
		t.Fatal("expected not ok")
	}
	if _, _, ok := extractChatReply([]byte(`{"choices":[]}`)); ok {
		t.Fatal("expected not ok for empty choices")
	}
}

func TestUpstreamErrText(t *testing.T) {
	got := upstreamErrText(401, []byte(`{"message":"授权信息不正确"}`))
	if !strings.Contains(got, "HTTP 401") || !strings.Contains(got, "授权信息不正确") {
		t.Fatalf("got %q", got)
	}
	if got := upstreamErrText(500, nil); got != "上游返回 HTTP 500" {
		t.Fatalf("got %q", got)
	}
}

func TestSelfTestNoKey(t *testing.T) {
	c := New()
	res := c.SelfTest(t.Context(), nil, SelfTestRequest{Kind: SelfTestText, Model: "x"})
	if res.OK || !strings.Contains(res.Message, "API Key") {
		t.Fatalf("got %+v", res)
	}
}

func TestSelfTestNoModel(t *testing.T) {
	c := New()
	res := c.SelfTest(t.Context(), nil, SelfTestRequest{Kind: SelfTestText})
	if res.OK || res.Message == "" {
		t.Fatalf("got %+v", res)
	}
}
