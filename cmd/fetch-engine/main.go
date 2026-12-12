package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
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

type asset struct {
	name   string
	digest string
	size   int64
	format string
	server string
}

var assets = map[string]asset{
	"darwin-arm64": {
		name:   "audio-v0.9.8-bin-macos-arm64-metal.tar.gz",
		digest: "1382a6e0f0127e252b6fd2a9ceb1c7456d631b302b2c99ce7e1ef4183bb4b371",
		size:   44993254,
		format: "tar.gz",
		server: "audiocpp_server",
	},
	"windows-amd64": {
		name:   "audio-v0.9.8-bin-windows-x64-vulkan-portable.zip",
		digest: "555af5f016e8bd7a00ec1f5d804f641fe48b52e757e9273b7eecebf3a43c35d4",
		size:   57820788,
		format: "zip",
		server: "audiocpp_server.exe",
	},
}

func main() {
	target := flag.String("target", "", "engine target: darwin-arm64 or windows-amd64")
	output := flag.String("output", "", "destination directory (defaults to resources/<target>/audiocpp)")
	archivePath := flag.String("archive", "", "use a local release archive instead of downloading")
	checkOnly := flag.Bool("check", false, "verify and inspect the archive without installing it")
	flag.Parse()
	if err := run(*target, *output, *archivePath, *checkOnly); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(target, output, archivePath string, checkOnly bool) error {
	selected, ok := assets[target]
	if !ok {
		return fmt.Errorf("unsupported target %q", target)
	}
	archive, cleanup, err := acquire(selected, archivePath)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := verify(archive, selected); err != nil {
		return err
	}
	if checkOnly {
		files, err := inspectArchive(archive, selected)
		if err != nil {
			return err
		}
		fmt.Printf("Verified %s (%d runtime files)\n", selected.name, len(files))
		return nil
	}
	if output == "" {
		output = filepath.Join("resources", target, "audiocpp")
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("refusing to overwrite existing directory: %s", output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	files, err := inspectArchive(archive, selected)
	if err != nil {
		return err
	}
	parent := filepath.Dir(output)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".DubMan-engine-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name, content := range files {
		mode := os.FileMode(0o644)
		if target == "darwin-arm64" && name == selected.server {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(stage, name), content, mode); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, output); err != nil {
		return err
	}
	fmt.Printf("Installed %d verified engine files to %s\n", len(files), output)
	return nil
}

func acquire(selected asset, localPath string) (string, func(), error) {
	tmp, err := os.CreateTemp("", "DubMan-engine-*.archive")
	if err != nil {
		return "", func() {}, err
	}
	path := tmp.Name()
	cleanup := func() { _ = os.Remove(path) }
	var source io.ReadCloser
	if localPath != "" {
		source, err = os.Open(localPath)
	} else {
		url := "https://github.com/0xShug0/audio.cpp/releases/download/v0.9.8/" + selected.name
		req, reqErr := http.NewRequest(http.MethodGet, url, nil)
		if reqErr != nil {
			_ = tmp.Close()
			cleanup()
			return "", func() {}, reqErr
		}
		req.Header.Set("User-Agent", "DubMan-engine-fetch/1")
		resp, reqErr := http.DefaultClient.Do(req)
		if reqErr != nil {
			_ = tmp.Close()
			cleanup()
			return "", func() {}, reqErr
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			_ = tmp.Close()
			cleanup()
			return "", func() {}, fmt.Errorf("download %s: HTTP %s", selected.name, resp.Status)
		}
		source = resp.Body
	}
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return "", func() {}, err
	}
	_, copyErr := io.Copy(tmp, source)
	closeSourceErr := source.Close()
	closeFileErr := tmp.Close()
	if copyErr != nil {
		cleanup()
		return "", func() {}, copyErr
	}
	if closeSourceErr != nil {
		cleanup()
		return "", func() {}, closeSourceErr
	}
	if closeFileErr != nil {
		cleanup()
		return "", func() {}, closeFileErr
	}
	return path, cleanup, nil
}

func verify(path string, selected asset) error {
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
	if size != selected.size {
		return fmt.Errorf("unexpected archive size: got %d bytes, want %d", size, selected.size)
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if actual != selected.digest {
		return fmt.Errorf("SHA-256 mismatch for %s: %s", selected.name, actual)
	}
	return nil
}

func inspectArchive(path string, selected asset) (map[string][]byte, error) {
	switch selected.format {
	case "tar.gz":
		return inspectTar(path, selected.server)
	case "zip":
		return inspectZip(path, selected.server)
	default:
		return nil, fmt.Errorf("unsupported archive format %q", selected.format)
	}
}

func inspectTar(path, server string) (map[string][]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	compressed, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer compressed.Close()
	files := make(map[string][]byte)
	reader := tar.NewReader(compressed)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA {
			continue
		}
		name, err := safeBaseName(header.Name)
		if err != nil {
			return nil, err
		}
		if name == server || name == "LICENSE" {
			content, err := io.ReadAll(reader)
			if err != nil {
				return nil, err
			}
			files[name] = content
		}
	}
	if _, ok := files[server]; !ok {
		return nil, fmt.Errorf("archive is missing %s", server)
	}
	if _, ok := files["LICENSE"]; !ok {
		return nil, errors.New("archive is missing LICENSE")
	}
	return files, nil
}

func inspectZip(path, server string) (map[string][]byte, error) {
	reader, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	files := make(map[string][]byte)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name, err := safeBaseName(entry.Name)
		if err != nil {
			return nil, err
		}
		if !requiredWindowsFile(name) {
			continue
		}
		f, err := entry.Open()
		if err != nil {
			return nil, err
		}
		content, readErr := io.ReadAll(f)
		closeErr := f.Close()
		if readErr != nil {
			return nil, readErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		files[name] = content
	}
	required := []string{server, "LICENSE", "ggml.dll", "ggml-base.dll", "ggml-vulkan.dll", "msvcp140.dll", "vcruntime140.dll", "vcomp140.dll"}
	for _, name := range required {
		if _, ok := files[name]; !ok {
			return nil, fmt.Errorf("archive is missing required file %s", name)
		}
	}
	for name := range files {
		if strings.HasPrefix(name, "ggml-cpu-") && strings.HasSuffix(name, ".dll") {
			return files, nil
		}
	}
	return nil, errors.New("archive is missing all ggml CPU dispatch libraries")
}

func requiredWindowsFile(name string) bool {
	lower := strings.ToLower(name)
	return lower == "license" ||
		lower == "audiocpp_server.exe" ||
		strings.HasPrefix(lower, "ggml") && strings.HasSuffix(lower, ".dll") ||
		strings.HasPrefix(lower, "msvcp140") && strings.HasSuffix(lower, ".dll") ||
		strings.HasPrefix(lower, "vcruntime140") && strings.HasSuffix(lower, ".dll") ||
		lower == "vcomp140.dll"
}

func safeBaseName(name string) (string, error) {
	clean := filepath.ToSlash(filepath.Clean(name))
	if filepath.IsAbs(name) || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("unsafe archive path %q", name)
	}
	base := filepath.Base(clean)
	if base == "." || base == string(filepath.Separator) {
		return "", fmt.Errorf("invalid archive path %q", name)
	}
	return base, nil
}
