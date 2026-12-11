package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"DubMan/internal/download"

	"github.com/egoist/mygo/ui"
)

// makeSparseGGUF 建一个带 GGUF 魔数、指定大小的稀疏文件，冒充已下载的模型。
func makeSparseGGUF(t *testing.T, path string, size int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("GGUF"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if size > 4 {
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
	}
}

// TestVCModelDownloadIsNotSkippedByInstalledTTSModel 回归：
// Seed-VC 没下载、而某个 TTS 模型已下载时，点 Seed-VC 行的「选择并下载」
// 必须真的下载 Seed-VC，而不是立刻提示「已下载」。
func TestVCModelDownloadIsNotSkippedByInstalledTTSModel(t *testing.T) {
	a := newApp()
	defer a.Close()
	dir := t.TempDir()
	a.downloader = download.New(dir)
	a.userData = dir
	a.media = nil
	// 全部 TTS 模型与 MeanVC2 都已存在（稀疏假文件），只有 Seed-VC 缺失。
	for _, model := range download.Models {
		if model.ID == "seed_vc_mlx_q8_0" {
			continue
		}
		makeSparseGGUF(t, a.downloader.Path(model.ID), model.Bytes)
	}
	installed := make([]string, 0, len(download.Models))
	for _, model := range download.Models {
		if model.ID != "seed_vc_mlx_q8_0" {
			installed = append(installed, model.ID)
		}
	}
	a.modelAvailableIDs.Set(installed)

	tt := ui.NewTester(a.view, 1240, 2600) // 高窗口：让 Seed-VC 行完整可见
	a.page.Set(2)                          // 设置页：模型列表常驻
	tt.Frame()
	if err := tt.Click("改音色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("选择并下载"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.downloadModelID.Peek(); got != "seed_vc_mlx_q8_0" {
		t.Fatalf("download target = %q, want seed_vc_mlx_q8_0", got)
	}
	if a.modelProgress.Peek() == "" {
		t.Fatalf("download should have started, progress=%q err=%q", a.modelProgress.Peek(), a.modelError.Peek())
	}
	if a.dubModelID.Peek() != "seed_vc_mlx_q8_0" {
		t.Fatalf("dub model should switch to seed_vc, got %q", a.dubModelID.Peek())
	}
	// 取消下载，避免测试真的联网。
	a.cancelModelDownload()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if a.modelProgress.Peek() == "" {
			break
		}
	}
	if _, err := os.Stat(a.downloader.Path("seed_vc_mlx_q8_0")); !os.IsNotExist(err) {
		t.Errorf("canceled download must not leave the model file")
	}
}
