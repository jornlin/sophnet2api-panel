package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jornlin/sophnet2api-panel/internal/sophnet"
)

// 入站 model 归一：去掉 realm 前缀、大小写不敏感；空 = 缺省 Seedream；未知 = 空串。
func TestNormalizeImageModel(t *testing.T) {
	cases := map[string]string{
		"":                        sophnet.ImageModelSeedream,
		"cn:Doubao-Seedream-5.5":  sophnet.ImageModelSeedream,
		"doubao-seedream-5.5":     sophnet.ImageModelSeedream,
		"cn:Qwen-Image":           sophnet.ImageModelQwen,
		"qwen-image":              sophnet.ImageModelQwen,
		"cn:Qwen-Image-Edit-2509": sophnet.ImageModelQwenEdit,
		"cn:Qwen-Image-3.0-Pro":   "",
		"cn:Z-Image-Turbo":        "",
		"some-other-model":        "",
	}
	for in, want := range cases {
		if got := normalizeImageModel(in); got != want {
			t.Errorf("normalizeImageModel(%q) = %q, want %q", in, got, want)
		}
	}
}

// multipart 表单解析：文本字段 + 图片文件 → data URI。
func TestParseImageEditForm(t *testing.T) {
	boundary := "----gen123"
	png := []byte("PNGDATA")
	body := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"prompt\"\r\n\r\nadd a circle\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"size\"\r\n\r\n1024x1024\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"model\"\r\n\r\nQwen-Image-Edit-2509\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"image\"; filename=\"a.png\"\r\n" +
		"Content-Type: image/png\r\n\r\n" + string(png) + "\r\n" +
		"--" + boundary + "--\r\n"
	form, err := parseImageEditForm([]byte(body), boundary)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if form.Prompt != "add a circle" || form.Size != "1024x1024" || form.Model != "Qwen-Image-Edit-2509" {
		t.Errorf("form: %+v", form)
	}
	if len(form.Images) != 1 || !strings.HasPrefix(form.Images[0], "data:image/png;base64,") {
		t.Fatalf("images: %v", form.Images)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(form.Images[0], "data:image/png;base64,"))
	if string(raw) != string(png) {
		t.Errorf("decoded = %q", raw)
	}
}

// OpenAI 响应形状：缺省 url；response_format=b64_json 时下载转 base64。
func TestBuildImageResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("IMG"))
	}))
	defer srv.Close()
	res := &sophnet.ImageGenResult{URLs: []string{srv.URL + "/a.png"}, Model: sophnet.ImageModelQwen, RequestID: "req-1"}

	// url
	req := httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	out, err := buildImageResponse(req, res, "url")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["model"] != sophnet.ImageModelQwen || m["request_id"] != "req-1" {
		t.Errorf("resp: %v", m)
	}
	data := m["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["url"] != srv.URL+"/a.png" {
		t.Errorf("data: %v", data)
	}

	// b64_json
	out, err = buildImageResponse(req, res, "b64_json")
	if err != nil {
		t.Fatal(err)
	}
	m = map[string]any{}
	_ = json.Unmarshal(out, &m)
	b64 := m["data"].([]any)[0].(map[string]any)["b64_json"].(string)
	raw, _ := base64.StdEncoding.DecodeString(b64)
	if string(raw) != "IMG" {
		t.Errorf("b64 decodes to %q", raw)
	}
}
