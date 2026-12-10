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
