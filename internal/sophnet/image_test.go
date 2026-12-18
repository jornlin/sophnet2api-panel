package sophnet

import (
	"testing"
)

func TestIsImageModel(t *testing.T) {
	yes := []string{"Doubao-Seedream-5.5", "qwen-image", "Qwen-Image-Edit-2509"}
	no := []string{"Z-Image-Turbo", "Qwen-Image-3.0-Pro", "DeepSeek-Flash", ""}
	for _, m := range yes {
		if !IsImageModel(m) {
			t.Errorf("IsImageModel(%q) = false, want true", m)
		}
	}
	for _, m := range no {
		if IsImageModel(m) {
			t.Errorf("IsImageModel(%q) = true, want false", m)
		}
	}
}

func TestImageSizeSeedream(t *testing.T) {
	cases := map[string]string{
		"": "1K", "1k": "1K", "2K": "2K", "garbage": "1K", "1024x1024": "1024x1024", "1536x1024": "1536x1024",
	}
	for in, want := range cases {
		if got := imageSizeSeedream(in); got != want {
			t.Errorf("imageSizeSeedream(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImageSizeQwen(t *testing.T) {
	// 上游只接受 1328*1328，其它值（含 1024x1024）一律回 20011；统一归一。
	for _, in := range []string{"", "1024x1024", "1024*1024", "1536*1536", "512x512"} {
		if got := imageSizeQwen(in); got != "1328*1328" {
			t.Errorf("imageSizeQwen(%q) = %q, want 1328*1328", in, got)
		}
	}
}

func TestParseSizeWH(t *testing.T) {
	cases := []struct {
		in   string
		w, h int
		ok   bool
	}{
		{"1024x1024", 1024, 1024, true},
		{"1328*1328", 1328, 1328, true},
		{"1536X1024", 1536, 1024, true},
		{"", 0, 0, false},
		{"abc", 0, 0, false},
		{"0x0", 0, 0, false},
	}
	for _, c := range cases {
		w, h, ok := parseSizeWH(c.in)
		if w != c.w || h != c.h || ok != c.ok {
			t.Errorf("parseSizeWH(%q) = %d,%d,%v want %d,%d,%v", c.in, w, h, ok, c.w, c.h, c.ok)
		}
	}
}

func TestIsSyncImageModel(t *testing.T) {
	if !isSyncImageModel("Doubao-Seedream-5.5") {
		t.Error("seedream should be sync")
	}
	if isSyncImageModel("Qwen-Image") || isSyncImageModel("Qwen-Image-Edit-2509") {
		t.Error("qwen models must be task-based")
	}
}
