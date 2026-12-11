package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

var ErrUnsupported = errors.New("当前系统暂不支持本地语音引擎")

func Supported() bool {
	return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" ||
		runtime.GOOS == "windows" && runtime.GOARCH == "amd64"
}

func ResolveEngineDir() string {
	candidates := []string{os.Getenv("DubMan_AUDIOCPP_DIR")}
	resourceRoot, _ := mygo.App.Path(mygo.PathResources)
	candidates = append(candidates,
		filepath.Join(resourceRoot, "audiocpp"),
		filepath.Join(resourceRoot, runtime.GOOS+"-"+runtime.GOARCH, "audiocpp"),
	)
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		name := "audiocpp_server"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && !st.IsDir() {
			return dir
		}
	}
	return ""
}

// ResolveSharedDir 把 userData 归一化为开发版与发布版共用的数据目录。
// 开发版的目录名（如 DubMan Dev）比发布版（DubMan）多一个「 Dev」后缀，
// 而本地引擎的工作文件（voices、logs）和下载的模型动辄数 GB，按各自的
// 应用名落盘会在两个版本间重复占用磁盘，所以这里去掉后缀，让两边共用
// 同一份数据。数据库、项目导出等其余数据仍用原始的 userData，互不影响。
func ResolveSharedDir(userData string) string {
	base := filepath.Base(userData)
	if shared, ok := strings.CutSuffix(base, " Dev"); ok {
		return filepath.Join(filepath.Dir(userData), shared)
	}
	return userData
}

func ServerName() string {
	if runtime.GOOS == "windows" {
		return "audiocpp_server.exe"
	}
	return "audiocpp_server"
}

// ResolveFFmpegDir 按「环境变量 → 打包资源 → 平台子目录」找随包内置的 ffmpeg。
// 与引擎同模式：开发时可用 DubMan_FFMPEG_DIR 指向本地解压目录。
func ResolveFFmpegDir() string {
	candidates := []string{os.Getenv("DubMan_FFMPEG_DIR")}
	resourceRoot, _ := mygo.App.Path(mygo.PathResources)
	candidates = append(candidates,
		filepath.Join(resourceRoot, "ffmpeg"),
		filepath.Join(resourceRoot, runtime.GOOS+"-"+runtime.GOARCH, "ffmpeg"),
	)
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, FFmpegName())); err == nil && !st.IsDir() {
			return dir
		}
	}
	return ""
}

func FFmpegName() string {
	if runtime.GOOS == "windows" {
		return "ffmpeg.exe"
	}
	return "ffmpeg"
}

func DefaultBackends() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"metal", "cpu"}
	case "windows":
		return []string{"vulkan", "cpu"}
	default:
		return []string{"cpu"}
	}
}
