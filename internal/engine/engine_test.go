package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"DubMan/internal/platform"
)

func TestChooseDevicePrefersAvailableAccelerator(t *testing.T) {
	priorities := platform.DefaultBackends()
	if len(priorities) == 0 {
		t.Fatal("no platform backend priority")
	}
	devices := []Device{
		{Backend: "cpu", Type: "cpu", Name: "CPU"},
		{Backend: priorities[0], Type: "gpu", Name: "GPU"},
	}
	if got := chooseDevice(devices); got != priorities[0] {
		t.Fatalf("selected backend = %q, want %q", got, priorities[0])
	}
	if got := chooseDevice([]Device{{Backend: "cpu", Type: "cpu"}}); got != "cpu" {
		t.Fatalf("CPU fallback = %q", got)
	}
}

func TestParseDeviceList(t *testing.T) {
	data := []byte(`{"schema_version":1,"devices":[{"backend":"metal","registry":"MTL","index":0,"name":"MTL0","description":"Apple GPU","type":"gpu","memory":{"free_bytes":100,"total_bytes":200}},{"backend":null,"registry":"BLAS","name":"BLAS","description":"Accelerate","type":"accel"}]}`)
	got, err := parseDevices(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []Device{
		{Backend: "metal", Registry: "MTL", Index: 0, Name: "MTL0", Description: "Apple GPU", Type: "gpu"},
		{Registry: "BLAS", Name: "BLAS", Description: "Accelerate", Type: "accel"},
	}
	want[0].Memory.FreeBytes, want[0].Memory.TotalBytes = 100, 200
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("devices = %#v, want %#v", got, want)
	}
	if _, err := parseDevices([]byte(`{"devices":`)); err == nil {
		t.Fatal("malformed device json accepted")
	}
}

func TestSpeechLanguageByFamily(t *testing.T) {
	cases := []struct{ family, language, want string }{
		{"index_tts2", "zh", "zh"},
		{"index_tts2", "yue", "auto"},
		{"fireredtts3", "zh", "Chinese"},
		{"fireredtts3", "yue", "Cantonese"},
		{"fireredtts3", "en", "English"},
		{"fish_audio", "zh", ""},
		{"voxcpm2", "en", ""},
		{"cosyvoice3", "zh", "zh"},
	}
	for _, tc := range cases {
		if got := speechLanguage(tc.family, tc.language); got != tc.want {
			t.Errorf("speechLanguage(%q, %q) = %q, want %q", tc.family, tc.language, got, tc.want)
		}
	}
}

func TestSpeechOptionsByFamily(t *testing.T) {
	if got := speechOptions("cosyvoice3")["template_name"]; got != "zero_shot" {
		t.Errorf("cosyvoice3 template = %v", got)
	}
	if got := speechOptions("qwen3_tts")["x_vector_only_mode"]; got != true {
		t.Errorf("qwen3_tts x_vector_only_mode = %v", got)
	}
	for _, family := range []string{"index_tts2", "fish_audio", "fireredtts3", "voxcpm2"} {
		if opts := speechOptions(family); len(opts) != 0 {
			t.Errorf("%s options = %#v, want empty", family, opts)
		}
	}
}

func TestBuildConfigOnlyRegistersExistingModels(t *testing.T) {
	dir := t.TempDir()
	tts := filepath.Join(dir, "tts.gguf")
	vc := filepath.Join(dir, "vc.gguf")
	if err := os.WriteFile(tts, []byte("GGUF"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := New(dir, "")
	m.SetModel(tts, "cosyvoice3", "DubMan")
	m.SetConversionModel(vc, "seed_vc", "DubMan") // 文件不存在，不注册
	cfg := m.buildConfig()
	if cfg == nil || len(cfg.Models) != 1 {
		t.Fatalf("config = %+v, want 1 tts entry", cfg)
	}
	if cfg.Models[0].ID != ttsEntryID || cfg.Models[0].Task != "clon" {
		t.Fatalf("entry = %+v", cfg.Models[0])
	}
	if !cfg.LazyLoad || cfg.MaxLoadedModels != 1 {
		t.Fatalf("memory settings wrong: %+v", cfg)
	}
	if err := os.WriteFile(vc, []byte("GGUF"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg = m.buildConfig()
	if cfg == nil || len(cfg.Models) != 2 || cfg.Models[1].ID != vcEntryID || cfg.Models[1].Task != "vc" {
		t.Fatalf("config = %+v, want 2 entries", cfg)
	}
}

func TestStartWithoutModelsFails(t *testing.T) {
	m := New(t.TempDir(), "")
	if err := m.Start(context.Background()); !errors.Is(err, ErrModelMissing) {
		t.Fatalf("err = %v, want ErrModelMissing", err)
	}
}

func TestConvertWithoutVCModelFails(t *testing.T) {
	m := New(t.TempDir(), "")
	_ = m.Start // 无模型时 Start 返回 ErrModelMissing，Convert 同样兜底
	_, err := m.Convert(context.Background(), Conversion{AudioPath: "a.wav", ReferencePath: "b.wav"})
	if !errors.Is(err, ErrModelMissing) {
		t.Fatalf("err = %v, want ErrModelMissing", err)
	}
}

func TestBuildConfigRegistersTranscribeModel(t *testing.T) {
	dir := t.TempDir()
	asr := filepath.Join(dir, "asr.gguf")
	if err := os.WriteFile(asr, []byte("GGUF"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := New(dir, "")
	m.SetTranscribeModel(asr, "moss_transcribe_diarize")
	cfg := m.buildConfig()
	if cfg == nil || len(cfg.Models) != 1 {
		t.Fatalf("config = %+v, want 1 asr entry", cfg)
	}
	if got := cfg.Models[0]; got.ID != asrEntryID || got.Task != "asr" || got.Family != "moss_transcribe_diarize" {
		t.Fatalf("entry = %+v", got)
	}
}

func TestParseTranscriptDetails(t *testing.T) {
	data := []byte(`{
		"text": "你好。再见。",
		"language": "zh",
		"sample_rate": 16000,
		"segments": [
			{"start_sample": 0, "end_sample": 16000, "confidence": 0.9, "text": "你好。"},
			{"start_sample": 16000, "end_sample": 32000, "confidence": 0.8, "text": "再见。"}
		],
		"speaker_turns": [
			{"start_sample": 0, "end_sample": 16000, "speaker_id": "speaker_0", "confidence": 1, "text": "你好。"},
			{"start_sample": 16000, "end_sample": 32000, "speaker_id": "speaker_1", "confidence": 1, "text": "再见。"}
		]
	}`)
	got, err := parseTranscriptDetails(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "你好。再见。" || got.Language != "zh" {
		t.Fatalf("text/language = %q/%q", got.Text, got.Language)
	}
	if len(got.Segments) != 2 || got.Segments[1].Start != 1 || got.Segments[1].End != 2 {
		t.Fatalf("segments = %#v", got.Segments)
	}
	if len(got.Turns) != 2 || got.Turns[1].SpeakerID != "speaker_1" || got.Turns[1].Text != "再见。" {
		t.Fatalf("turns = %#v", got.Turns)
	}
}

func TestParseTranscriptDetailsDefaultsSampleRate(t *testing.T) {
	got, err := parseTranscriptDetails([]byte(`{"segments":[{"start_sample":0,"end_sample":16000,"confidence":1,"text":"a"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Segments) != 1 || got.Segments[0].End != 1 {
		t.Fatalf("segments = %#v, want 16 kHz default", got.Segments)
	}
}

func TestTranscribeWithoutASRModelFails(t *testing.T) {
	m := New(t.TempDir(), "")
	_, err := m.Transcribe(context.Background(), Transcription{AudioPath: "a.wav"})
	if !errors.Is(err, ErrModelMissing) {
		t.Fatalf("err = %v, want ErrModelMissing", err)
	}
}

func TestDecodeBase64WAV(t *testing.T) {
	raw := []byte("RIFFxxxxWAVE")
	encoded := base64.StdEncoding.EncodeToString(raw)
	for _, in := range []string{encoded, "data:audio/wav;base64," + encoded} {
		got, err := decodeBase64WAV(in)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("decodeBase64WAV(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := decodeBase64WAV(""); err == nil {
		t.Fatal("empty payload accepted")
	}
}
