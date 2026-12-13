// fetch-ffmpeg 把成片导出用的 ffmpeg 随包准备好：下载官方构建、校验
// SHA-256，只把需要的文件放进 resources/<target>/ffmpeg/。
// 用法与 fetch-engine 相同：
//
//	go run ./cmd/fetch-ffmpeg -target darwin-arm64
//	go run ./cmd/fetch-ffmpeg -target windows-amd64
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type fileSpec struct {
	// url 是官方构建的固定地址；digest/size 固化这个确切的文件。
	url    string
	digest string
	size   int64
	// out 是放进 ffmpeg 目录后的文件名；extract 为空表示整个下载物就是它。
	out     string
	extract string
}

type target struct {
	files []fileSpec
}

var targets = map[string]target{
	"darwin-arm64": {
		files: []fileSpec{
			{
				// ffmpeg-static b6.1.1 的 darwin-arm64 静态二进制（FFmpeg 6.1.1）。
				url:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/ffmpeg-darwin-arm64",
				digest: "a90e3db6a3fd35f6074b013f948b1aa45b31c6375489d39e572bea3f18336584",
				size:   45568216,
				out:    "ffmpeg",
			},
			{
				// 与 ffmpeg 同版本的探测工具；使用官方 release asset 的 SHA-256 校验。
				url:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/ffprobe-darwin-arm64",
				digest: "bb2db6f5d8cef919da12fbf592119a987202a8c060a886f3cab091f9cab90b64",
				size:   45528808,
				out:    "ffprobe",
			},
			{
				url:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/darwin-arm64.LICENSE",
				digest: "cb48bf09a11f5fb576cddb0431c8f5ed0a60157a9ec942adffc13907cbe083f2",
				size:   4376,
				out:    "LICENSE",
			},
		},
	},
	"windows-amd64": {
		files: []fileSpec{
			{
				// ffmpeg-static b6.1.1 的 win32-x64 静态二进制（FFmpeg 6.1.1，GPL）。
				url:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/ffmpeg-win32-x64",
				digest: "04e1307997530f9cf2fe35cba2ca7e8875ca91da02f89d6c7243df819c94ad00",
				size:   82797568,
				out:    "ffmpeg.exe",
			},
			{
				// 与 ffmpeg 同版本的 Windows 探测工具。
				url:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/ffprobe-win32-x64",
				digest: "3a7e2dc003dc2cd1472827e4c7c4f056ae1ae0ae7c5bbc580c99b49827351ba4",
				size:   82668032,
				out:    "ffprobe.exe",
			},
			{
				url:    "https://github.com/eugeneware/ffmpeg-static/releases/download/b6.1.1/win32-x64.LICENSE",
				digest: WIN_LICENSE_DIGEST_PLACEHOLDER,
				size:   WIN_LICENSE_SIZE_PLACEHOLDER,
				out:    "LICENSE",
			},
		},
	},
}

const (
	WIN_LICENSE_DIGEST_PLACEHOLDER = "8ceb4b9ee5adedde47b31e975c1d90c73ad27b6b165a1dcd80c7c545eb65b903"
	WIN_LICENSE_SIZE_PLACEHOLDER   = int64(35147)
)

func main() {
	targetName := flag.String("target", "", "target: darwin-arm64 or windows-amd64")
	output := flag.String("output", "", "destination directory (defaults to resources/<target>/ffmpeg)")
	source := flag.String("source", "", "use files from this local directory instead of downloading")
	flag.Parse()
	if err := run(*targetName, *output, *source); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(targetName, output, source string) error {
	selected, ok := targets[targetName]
	if !ok {
		return fmt.Errorf("unsupported target %q", targetName)
	}
	if output == "" {
		output = filepath.Join("resources", targetName, "ffmpeg")
	}
	output, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("refusing to overwrite existing directory: %s", output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(output)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".DubMan-ffmpeg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, spec := range selected.files {
		if spec.digest == "" {
			return fmt.Errorf("%s: digest not pinned yet, refusing to fetch %s", targetName, spec.url)
		}
		var path string
		cleanup := func() {}
		if source != "" {
			// 本地文件也要过同样的 SHA-256 校验。
			path = filepath.Join(source, localName(spec))
		} else {
			var err error
			path, cleanup, err = acquire(spec)
			if err != nil {
				return err
			}
		}
		if err := verify(path, spec); err != nil {
			cleanup()
			return err
		}
		if err := extract(path, spec, stage); err != nil {
			cleanup()
			return err
		}
		cleanup()
	}
	if err := os.Rename(stage, output); err != nil {
		return err
	}
	fmt.Printf("Installed verified ffmpeg files to %s\n", output)
	return nil
}

// localName 返回 source 目录里对应的文件名：darwin 的 LICENSE 资产
// 在 URL 里叫 darwin-arm64.LICENSE，本地下载时保存为 <url末段>。
func localName(spec fileSpec) string {
	name := spec.url
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	return name
}

func acquire(spec fileSpec) (string, func(), error) {
	tmp, err := os.CreateTemp("", "DubMan-ffmpeg-*.archive")
	if err != nil {
		return "", func() {}, err
	}
	path := tmp.Name()
	cleanup := func() { _ = os.Remove(path) }
	req, err := http.NewRequest(http.MethodGet, spec.url, nil)
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, err
	}
	req.Header.Set("User-Agent", "DubMan-ffmpeg-fetch/1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("download %s: HTTP %s", spec.url, resp.Status)
	}
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return path, cleanup, nil
}

func verify(path string, spec fileSpec) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	if err != nil {
		return err
	}
	if spec.size > 0 && size != spec.size {
		return fmt.Errorf("unexpected size for %s: got %d bytes, want %d", spec.url, size, spec.size)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != spec.digest {
		return fmt.Errorf("SHA-256 mismatch for %s: %s", spec.url, actual)
	}
	return nil
}

func extract(archive string, spec fileSpec, stage string) error {
	var data []byte
	if spec.extract == "" {
		content, err := os.ReadFile(archive)
		if err != nil {
			return err
		}
		data = content
	} else {
		reader, err := zip.OpenReader(archive)
		if err != nil {
			return err
		}
		defer reader.Close()
		want := strings.ToLower(filepath.ToSlash(spec.extract))
		var found bool
		for _, entry := range reader.File {
			name := strings.ToLower(filepath.ToSlash(entry.Name))
			if name != want {
				continue
			}
			f, err := entry.Open()
			if err != nil {
				return err
			}
			data, err = io.ReadAll(f)
			closeErr := f.Close()
			if err != nil {
				return err
			}
			if closeErr != nil {
				return closeErr
			}
			found = true
			break
		}
		if !found {
			return fmt.Errorf("archive is missing %s", spec.extract)
		}
	}
	mode := os.FileMode(0o644)
	if strings.HasSuffix(spec.out, ".exe") || spec.out == "ffmpeg" {
		mode = 0o755
	}
	return os.WriteFile(filepath.Join(stage, spec.out), data, mode)
}
