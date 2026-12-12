package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDataDirFollowsProjectRoot(t *testing.T) {
	t.Setenv("DubMan_DATA_DIR", "")
	// 模拟源码树：临时目录里放 mygo.json，工作目录在它深处的构建包里。
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "mygo.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, ".mygo", "dev", "darwin-arm64", "DubMan Dev.app", "Contents", "MacOS")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(deep)
	if got := DataDir(); got != filepath.Join(root, "data") {
		t.Fatalf("DataDir = %q, want %q", got, filepath.Join(root, "data"))
	}
}

func TestDataDirOverride(t *testing.T) {
	t.Setenv("DubMan_DATA_DIR", "/portable/data")
	if got := DataDir(); got != "/portable/data" {
		t.Fatalf("DataDir = %q, want /portable/data", got)
	}
}

func TestMigrateLegacyData(t *testing.T) {
	oldRoot := t.TempDir()
	newRoot := t.TempDir()
	// 旧位置的形态：散在根下的模型 + 分类子目录 + 数据库。
	if err := os.WriteFile(filepath.Join(oldRoot, "some_model.gguf"), []byte("m"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(oldRoot, "db"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(oldRoot, "db", "DubMan.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(oldRoot, "takes", "p1"), 0o700); err != nil {
		t.Fatal(err)
	}

	migrateFrom(oldRoot, newRoot)

	if _, err := os.Stat(filepath.Join(newRoot, "models", "some_model.gguf")); err != nil {
		t.Fatalf("model not migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newRoot, "db", "DubMan.db")); err != nil {
		t.Fatalf("db not migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newRoot, "takes", "p1")); err != nil {
		t.Fatalf("takes not migrated: %v", err)
	}
	// 旧位置不应残留这些数据。
	if _, err := os.Stat(filepath.Join(oldRoot, "db", "DubMan.db")); !os.IsNotExist(err) {
		t.Fatalf("old db still present: %v", err)
	}
}

func TestMigrateSkipsExistingTargets(t *testing.T) {
	oldRoot := t.TempDir()
	newRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(oldRoot, "takes", "old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(newRoot, "takes", "current"), 0o700); err != nil {
		t.Fatal(err)
	}
	migrateFrom(oldRoot, newRoot)
	// 新位置已有 takes：不动它，也不覆盖。
	if _, err := os.Stat(filepath.Join(newRoot, "takes", "old")); !os.IsNotExist(err) {
		t.Fatalf("existing takes dir should be untouched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newRoot, "takes", "current")); err != nil {
		t.Fatalf("existing takes dir disappeared: %v", err)
	}
}
