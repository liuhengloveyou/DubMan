package download

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadResumesAndValidatesGGUF(t *testing.T) {
	dir := t.TempDir()
	data := []byte("GGUFdata")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Range"); got != "bytes=4-" {
			t.Errorf("Range header = %q", got)
		}
		w.Header().Set("Content-Range", "bytes 4-7/8")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[4:])
	}))
	defer server.Close()

	d := New(dir)
	d.sources["modelscope"] = server.URL + "/"
	model := Model{ID: "cosyvoice3_q8_0", Repo: "audio-cpp/audio.cpp-gguf", File: "model.gguf", Bytes: int64(len(data))}
	partial := filepath.Join(dir, "models", model.ID+".gguf.partial")
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial, data[:4], 0o600); err != nil {
		t.Fatal(err)
	}
	var last Progress
	if err := d.downloadFrom(context.Background(), model, "modelscope", func(p Progress) { last = p }); err != nil {
		t.Fatal(err)
	}
	final := filepath.Join(dir, "models", model.ID+".gguf")
	got, err := os.ReadFile(final)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("downloaded %q, want %q", got, data)
	}
	if last.Total != int64(len(data)) || last.Downloaded != int64(len(data)) {
		t.Fatalf("progress = %#v", last)
	}
}

func TestDownloadRejectsBadRange(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 3-7/8"))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("GGUFx"))
	}))
	defer server.Close()
	d := New(dir)
	d.sources["modelscope"] = server.URL + "/"
	model := Model{ID: "cosyvoice3_q8_0", Repo: "audio-cpp/audio.cpp-gguf", File: "model.gguf", Bytes: 8}
	partial := filepath.Join(dir, "models", model.ID+".gguf.partial")
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(partial, []byte("GGUF"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := d.downloadFrom(context.Background(), model, "modelscope", nil); err == nil {
		t.Fatal("bad Content-Range accepted")
	}
	if _, err := os.Stat(partial); err != nil {
		t.Fatalf("partial file not preserved: %v", err)
	}
}
