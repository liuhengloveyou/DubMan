package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DataDir 返回绿色软件的数据根目录：
//   - 安装后的程序：<可执行文件目录>/data；
//   - 开发环境（mygo dev / go run / go test）：从可执行文件和工作目录
//     往上找 mygo.json / go.mod，定位到项目根目录，用 <项目根>/data，
//     保证重新编译、换了构建目录数据都不丢。
//
// 可用环境变量 DubMan_DATA_DIR 显式覆盖。
func DataDir() string {
	if v := os.Getenv("DubMan_DATA_DIR"); v != "" {
		return v
	}
	if root, ok := devProjectRoot(); ok {
		return filepath.Join(root, "data")
	}
	exe, err := os.Executable()
	if err != nil {
		return filepath.Join(cwd(), "data")
	}
	return filepath.Join(filepath.Dir(exe), "data")
}

// devProjectRoot 判断当前是否运行在源码树里（mygo dev / go run / go test）：
// 从可执行文件目录和工作目录往上找项目标记文件，找到就返回项目根目录。
// 安装后的独立程序（/Applications、Program Files）上方没有这些标记。
func devProjectRoot() (string, bool) {
	marker := func(dir string) (string, bool) {
		for {
			if _, err := os.Stat(filepath.Join(dir, "mygo.json")); err == nil {
				return dir, true
			}
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				return dir, true
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return "", false
			}
			dir = parent
		}
	}
	if exe, err := os.Executable(); err == nil {
		if root, ok := marker(filepath.Dir(exe)); ok {
			return root, true
		}
	}
	if root, ok := marker(cwd()); ok {
		return root, true
	}
	return "", false
}

// MigrateLegacyData 把旧位置的数据搬到新的分类目录：
//   - 开发期误放进可执行目录 data 的（mygo dev 的 .app 包里）；
//   - 旧安装放在系统用户目录（Application Support / AppData）下的模型等。
//
// 只搬目标位置还不存在的子目录；散在旧目录根下的 gguf 一并归入 models。
// 返回搬运失败清单（有失败不代表数据丢失：原文件保留在原处，可再次运行重试）。
func MigrateLegacyData(root string) []string {
	var warnings []string
	exe, err := os.Executable()
	if err == nil {
		warnings = append(warnings, migrateFrom(filepath.Join(filepath.Dir(exe), "data"), root)...)
	}
	if cfg, err := os.UserConfigDir(); err == nil {
		warnings = append(warnings, migrateFrom(filepath.Join(cfg, "DubMan"), root)...)
		warnings = append(warnings, migrateFrom(filepath.Join(cfg, "DubMan Dev"), root)...)
	}
	return warnings
}

var dataSubdirs = []string{
	"db", "models", "engine", "takes", "tts", "dubs", "tracks", "runtime", "voices", "导出",
}

func migrateFrom(oldRoot, newRoot string) (warnings []string) {
	if oldRoot == newRoot || !dirExists(oldRoot) {
		return nil
	}
	move := func(from, to string) {
		if err := os.Rename(from, to); err != nil {
			warnings = append(warnings, fmt.Sprintf("迁移 %s 失败：%v（原文件保留）", from, err))
		}
	}
	for _, sub := range dataSubdirs {
		from := filepath.Join(oldRoot, sub)
		to := filepath.Join(newRoot, sub)
		if !dirExists(from) || dirExists(to) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			continue
		}
		move(from, to)
	}
	// 旧版把模型直接放在数据根下：归入 models。
	entries, err := os.ReadDir(oldRoot)
	if err != nil {
		return warnings
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".gguf") {
			continue
		}
		if err := os.MkdirAll(filepath.Join(newRoot, "models"), 0o700); err != nil {
			return warnings
		}
		to := filepath.Join(newRoot, "models", e.Name())
		if _, err := os.Stat(to); err == nil {
			continue
		}
		move(filepath.Join(oldRoot, e.Name()), to)
	}
	// 兜底：曾经的双层嵌套 data/models/models，扁平化回 data/models。
	if nested := filepath.Join(newRoot, "models", "models"); dirExists(nested) {
		files, err := os.ReadDir(nested)
		if err == nil {
			for _, f := range files {
				to := filepath.Join(newRoot, "models", f.Name())
				if _, err := os.Stat(to); err == nil {
					continue
				}
				move(filepath.Join(nested, f.Name()), to)
			}
			// 残留文件删不掉没关系：下次启动还会再试。
			_ = os.Remove(nested)
		}
	}
	return warnings
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

func cwd() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	return dir
}
