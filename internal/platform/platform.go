package platform

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"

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
