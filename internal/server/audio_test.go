package server

import (
	"strings"
	"testing"
)

func TestOpenAITTSFormat(t *testing.T) {
	cases := map[string]string{
		"":      "MP3_16000HZ_MONO_128KBPS",
		"mp3":   "MP3_16000HZ_MONO_128KBPS",
		"wav":   "WAV_16000HZ_MONO_16BIT",
		"pcm":   "PCM_16000HZ_MONO_16BIT",
		"opus":  "MP3_16000HZ_MONO_128KBPS",
		"flac":  "MP3_16000HZ_MONO_128KBPS",
		"MP3":   "MP3_16000HZ_MONO_128KBPS",
		"bogus": "MP3_16000HZ_MONO_128KBPS",
	}
	for in, want := range cases {
		if got := openAITTSFormat(in); got != want {
			t.Errorf("openAITTSFormat(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAudioFormatFromName(t *testing.T) {
	cases := map[string]string{
		"a.mp3": "mp3", "a.WAV": "wav", "b.m4a": "m4a", "c.webm": "webm",
		"d.ogg": "opus", "e.flac": "flac", "f.aac": "aac", "g.pcm": "pcm", "h.bin": "mp3",
	}
	for in, want := range cases {
		if got := audioFormatFromName(in); got != want {
			t.Errorf("audioFormatFromName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseAudioTranscriptionForm(t *testing.T) {
	boundary := "----audio"
	body := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"model\"\r\n\r\ndoubao-seed-2-0-mini-260428\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"language\"\r\n\r\nzh\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"a.mp3\"\r\n" +
		"Content-Type: audio/mpeg\r\n\r\nMP3DATA\r\n" +
		"--" + boundary + "--\r\n"
	form, err := parseAudioTranscriptionForm(strings.NewReader(body), boundary)
	if err != nil {
		t.Fatal(err)
	}
	if string(form.File) != "MP3DATA" || form.Model != "doubao-seed-2-0-mini-260428" ||
		form.Language != "zh" || form.Format != "mp3" || form.Filename != "a.mp3" {
		t.Errorf("form: %+v", form)
	}
}
