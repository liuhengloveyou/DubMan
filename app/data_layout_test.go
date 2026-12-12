package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDataLayoutCategorized 验证绿色软件的数据目录是分类的：
// 数据根下只有子目录，没有散落的文件。
func TestDataLayoutCategorized(t *testing.T) {
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	// 数据库在 db/ 子目录。
	if _, err := os.Stat(filepath.Join(a.userData, "db", "DubMan.db")); err != nil {
		t.Fatalf("database should live in db/: %v", err)
	}
	// 引擎工作文件（配置、日志、声音样本）在 engine/ 下。
	if !filepath.IsAbs(a.userData) {
		t.Fatal("userData should be absolute")
	}

	// 数据根下只允许出现分类目录，不允许散落文件。
	entries, err := os.ReadDir(a.userData)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			t.Fatalf("data root should only contain directories, found file: %s", e.Name())
		}
	}
}

// TestTempDirStaysInDataRoot 验证临时文件也留在数据目录内。
func TestTempDirStaysInDataRoot(t *testing.T) {
	a := newApp()
	a.userData = t.TempDir()
	dir, err := a.tempDir("asr")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(filepath.Dir(dir)) != a.userData {
		t.Fatalf("temp dir %q should live under %q", dir, filepath.Join(a.userData, "runtime"))
	}
}
