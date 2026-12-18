package server

import (
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

func TestNormalizeVideoModel(t *testing.T) {
	cases := map[string]string{
		"":                   sophnet.VideoModelWanT2V,
		"cn:Wan2.2-T2V-Plus": sophnet.VideoModelWanT2V,
		"wan2.2-i2v-plus":    sophnet.VideoModelWanI2V,
		"cn:Wan2.2-I2V-Plus": sophnet.VideoModelWanI2V,
		"cn:MiniMax-H3":      "", // 未部署 → 空串（调用方回 400）
		"cn:Kling-V3-T2V":    "",
		"unknown":            "",
	}
	for in, want := range cases {
		if got := normalizeVideoModel(in); got != want {
			t.Errorf("normalizeVideoModel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVideoStatusMapping(t *testing.T) {
	cases := map[string]string{
		"": "queued", "pending": "queued", "running": "in_progress",
		"succeeded": "completed", "success": "completed",
		"failed": "failed", "canceled": "failed", "FAILED": "failed",
	}
	for in, want := range cases {
		if got := videoStatus(in); got != want {
			t.Errorf("videoStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVideoTaskObject(t *testing.T) {
	done := &sophnet.VideoGenResult{TaskID: "t1", Model: "Wan2.2-T2V-Plus", Status: "succeeded",
		VideoURL: "https://x/v.mp4", Duration: 5, Size: "480*832", Resolution: "480P", Tokens: 46800}
	obj := videoTaskObject(done, "/v1/videos/")
	if obj["id"] != "t1" || obj["object"] != "video" || obj["status"] != "completed" {
		t.Errorf("obj: %v", obj)
	}
	if obj["url"] != "https://x/v.mp4" || obj["content_url"] != "/v1/videos/t1/content" {
		t.Errorf("urls: %v", obj)
	}
	if obj["seconds"] != 5 || obj["resolution"] != "480P" {
		t.Errorf("usage: %v", obj)
	}
	running := &sophnet.VideoGenResult{TaskID: "t2", Model: "Wan2.2-T2V-Plus", Status: "running"}
	obj2 := videoTaskObject(running, "/v1/videos/")
	if obj2["status"] != "in_progress" || obj2["url"] != nil {
		t.Errorf("running obj: %v", obj2)
	}
}

func TestModelAvailable(t *testing.T) {
	if ok, _ := sophnet.ModelAvailable("image", "Qwen-Image"); !ok {
		t.Error("Qwen-Image should be available")
	}
	if ok, note := sophnet.ModelAvailable("image", "Z-Image-Turbo"); ok || note == "" {
		t.Errorf("Z-Image-Turbo should be unavailable with note, got %v %q", ok, note)
	}
	if ok, _ := sophnet.ModelAvailable("video", "Wan2.2-T2V-Plus"); !ok {
		t.Error("Wan2.2-T2V-Plus should be available")
	}
	if ok, note := sophnet.ModelAvailable("video", "MiniMax-H3"); ok || note == "" {
		t.Errorf("MiniMax-H3 should be unavailable with note, got %v %q", ok, note)
	}
	if ok, _ := sophnet.ModelAvailable("chat", "DeepSeek-Flash"); !ok {
		t.Error("chat model should be available")
	}
}
