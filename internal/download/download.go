package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type Model struct {
	ID          string
	Name        string
	Description string
	Memory      string
	Family      string
	Repo        string
	File        string
	Bytes       int64
	Size        string
	// Task 是模型的用途："tts" 文本转语音，"vc" 视频改音色。
	Task string
}

var Models = []Model{
	{ID: "cosyvoice3_q8_0", Name: "CosyVoice3", Description: "成熟中文合成对照，适合中文、粤语声音克隆", Memory: "4 GB", Family: "cosyvoice3", Repo: "audio-cpp/audio.cpp-gguf", File: "CosyVoice3-GGUF/cosyvoice3-q8_0.gguf", Bytes: 2257658336, Size: "2.26 GB", Task: "tts"},
	{ID: "qwen3_tts_1_7b_base_q8_0", Name: "Qwen3-TTS 1.7B Base", Description: "中文声音克隆基准，可不填写样本文本", Memory: "5 GB", Family: "qwen3_tts", Repo: "audio-cpp/audio.cpp-gguf", File: "Qwen3-TTS-12Hz-1.7B-Base-GGUF/qwen3-tts-12hz-1.7b-base-q8_0_v2.gguf", Bytes: 2695186240, Size: "2.70 GB", Task: "tts"},
	{ID: "index_tts2_5_q8_0", Name: "IndexTTS2.5", Description: "中文音色还原与情绪表达", Memory: "8 GB", Family: "index_tts2", Repo: "audio-cpp/audio.cpp-gguf", File: "IndexTTS2.5-GGUF/index-tts2_5-q8_0.gguf", Bytes: 3502960096, Size: "3.50 GB", Task: "tts"},
	{ID: "fish_audio_s2_pro_q8_0", Name: "Fish Audio S2 Pro", Description: "自然度与表现力", Memory: "10 GB", Family: "fish_audio", Repo: "audio-cpp/audio.cpp-gguf", File: "Fish-Audio-S2-Pro-GGUF/fish-audio-s2-pro-q8_0.gguf", Bytes: 6317915552, Size: "6.32 GB", Task: "tts"},
	{ID: "fireredtts3_base_q8_0", Name: "FireRedTTS3 Base", Description: "中文及方言表现", Memory: "8 GB", Family: "fireredtts3", Repo: "audio-cpp/audio.cpp-gguf", File: "FireRedTTS3-Base-GGUF/fireredtts3-base-q8_0.gguf", Bytes: 4180336192, Size: "4.18 GB", Task: "tts"},
	{ID: "voxcpm2_q8_0", Name: "VoxCPM2", Description: "多语言声音克隆", Memory: "6 GB", Family: "voxcpm2", Repo: "audio-cpp/audio.cpp-gguf", File: "VoxCPM2-GGUF/voxcpm2-q8_0.gguf", Bytes: 2955007488, Size: "2.96 GB", Task: "tts"},
	{ID: "ming_3_0_tts_0_5b_q8_0", Name: "Ming 3.0 TTS 0.5B", Description: "体积较小，适合配置有限的电脑", Memory: "3 GB", Family: "ming3_tts", Repo: "audio-cpp/Ming-3.0-TTS-0.5B-GGUF", File: "ming-3.0-tts-0.5b-q8_0.gguf", Bytes: 1742280896, Size: "1.74 GB", Task: "tts"},
	{ID: "seed_vc_mlx_q8_0", Name: "Seed-VC", Description: "视频改音色效果最好；保留台词与节奏，只换音色", Memory: "5 GB", Family: "seed_vc", Repo: "audio-cpp/audio.cpp-gguf", File: "SeedVC-MLX-GGUF/seed-vc-mlx-q8_0.gguf", Bytes: 3120809440, Size: "2.91 GB", Task: "vc"},
	{ID: "meanvc2_120ms_40ms_q4_k", Name: "MeanVC2", Description: "轻量快速的改音色模型，适合显存有限的电脑", Memory: "2 GB", Family: "meanvc2", Repo: "audio-cpp/audio.cpp-gguf", File: "MeanVC2-GGUF/meanvc2-120ms-40ms-q4_k.gguf", Bytes: 342368032, Size: "0.32 GB", Task: "vc"},
	// ASR 模型：一次完成台词转写、时间戳和说话人分离，用来给导入的视频自动填台词与角色。
	{ID: "moss_transcribe_diarize_q8_0", Name: "MOSS-Transcribe-Diarize", Description: "自动识别台词、时间戳与说话人；支持中文等 50+ 语言", Memory: "3 GB", Family: "moss_transcribe_diarize", Repo: "audio-cpp/audio.cpp-gguf", File: "MOSS-Transcribe-Diarize-GGUF/moss-transcribe-diarize-q8_0.gguf", Bytes: 1132110560, Size: "1.13 GB", Task: "asr"},
}

// ModelTask 返回模型的用途；未知模型返回空。
func ModelTask(id string) string {
	for _, model := range Models {
		if model.ID == id {
			return model.Task
		}
	}
	return ""
}

// ModelsByTask 按用途过滤模型清单，顺序保持注册顺序。
func ModelsByTask(task string) []Model {
	var out []Model
	for _, model := range Models {
		if model.Task == task {
			out = append(out, model)
		}
	}
	return out
}

// DefaultModelID 返回某类用途里的第一个模型 ID；没有时返回空。
func DefaultModelID(task string) string {
	for _, model := range Models {
		if model.Task == task {
			return model.ID
		}
	}
	return ""
}

func ModelFamily(id string) (string, bool) {
	for _, model := range Models {
		if model.ID == id {
			return model.Family, true
		}
	}
	return "", false
}

type Progress struct {
	Downloaded     int64
	Total          int64
	BytesPerSecond int64
}

type Downloader struct {
	root    string
	client  *http.Client
	sources map[string]string
}

func New(userData string) *Downloader {
	return &Downloader{
		root: filepath.Join(userData, "models"),
		sources: map[string]string{
			"modelscope":  "https://www.modelscope.cn/models/",
			"hf-mirror":   "https://hf-mirror.com/",
			"huggingface": "https://huggingface.co/",
		},
		client: &http.Client{Timeout: 0, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return nil
		}},
	}
}

func (d *Downloader) Path(id string) string {
	for _, model := range Models {
		if model.ID == id {
			return filepath.Join(d.root, model.ID+".gguf")
		}
	}
	return ""
}

func (d *Downloader) Download(ctx context.Context, id string, progress func(Progress)) (string, error) {
	var model Model
	for _, candidate := range Models {
		if candidate.ID == id {
			model = candidate
			break
		}
	}
	if model.ID == "" {
		return "", fmt.Errorf("unknown model %q", id)
	}
	final := d.Path(id)
	if validGGUF(final, model.Bytes) {
		return final, nil
	}
	if err := os.MkdirAll(d.root, 0o700); err != nil {
		return "", err
	}
	sources := []string{"modelscope", "hf-mirror", "huggingface"}
	var lastErr error
	for _, src := range sources {
		if err := d.downloadFrom(ctx, model, src, progress); err != nil {
			lastErr = err
			continue
		}
		if !validGGUF(final, model.Bytes) {
			lastErr = errors.New("下载文件校验失败")
			continue
		}
		return final, nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用下载源")
	}
	return "", publicDownloadError(lastErr)
}

func publicDownloadError(err error) error {
	var requestErr *url.Error
	if errors.As(err, &requestErr) {
		return errors.New("模型下载连接失败，请检查网络后重试。未完成文件已保留。")
	}
	return fmt.Errorf("模型下载失败，请重试：%s", err)
}

func (d *Downloader) downloadFrom(ctx context.Context, model Model, source string, progress func(Progress)) error {
	base, ok := d.sources[source]
	if !ok {
		return fmt.Errorf("未知下载源 %q", source)
	}
	revision := "main"
	if source == "modelscope" {
		revision = "master"
	}
	base += model.Repo + "/resolve/" + revision + "/"
	partial := d.Path(model.ID) + ".partial"
	if validGGUF(partial, model.Bytes) {
		return installPartial(partial, d.Path(model.ID))
	}
	var offset int64
	if st, err := os.Stat(partial); err == nil {
		offset = st.Size()
	}
	if model.Bytes > 0 && offset >= model.Bytes {
		offset = 0
		if err := os.Truncate(partial, 0); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+model.File, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	total := model.Bytes
	if offset > 0 {
		if resp.StatusCode != http.StatusPartialContent {
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("HTTP %s", resp.Status)
			}
			offset = 0
		} else {
			start, contentTotal, ok := parseContentRange(resp.Header.Get("Content-Range"))
			if !ok || start != offset || model.Bytes > 0 && contentTotal != model.Bytes {
				return fmt.Errorf("invalid Content-Range %q", resp.Header.Get("Content-Range"))
			}
			total = contentTotal
		}
	} else if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	if resp.StatusCode == http.StatusPartialContent {
		start, contentTotal, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || start != offset || model.Bytes > 0 && contentTotal != model.Bytes {
			return fmt.Errorf("invalid Content-Range %q", resp.Header.Get("Content-Range"))
		}
		total = contentTotal
	} else if total == 0 && resp.ContentLength > 0 {
		total = offset + resp.ContentLength
	}
	if total <= 0 {
		return errors.New("下载响应未提供可校验的文件总长度")
	}
	flags := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_APPEND
	}
	f, err := os.OpenFile(partial, flags, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// 看门狗：30 秒没收到任何字节就取消这次请求（走断点续传重试），
	// 避免服务器半路挂起时下载永远停在最后一个进度上。
	dlCtx, dlCancel := context.WithCancel(ctx)
	defer dlCancel()
	watchdog := time.AfterFunc(30*time.Second, dlCancel)
	defer watchdog.Stop()
	written, err := io.Copy(f, &progressReader{
		ctx: dlCtx, r: resp.Body, n: offset, initial: offset, total: total,
		callback: progress, kick: func() { watchdog.Reset(30 * time.Second) },
		started: time.Now(),
	})
	if err != nil {
		if ctx.Err() == nil && dlCtx.Err() != nil {
			return errors.New("连接中断：超过 30 秒没有收到数据")
		}
		return err
	}
	if offset+written != total {
		return fmt.Errorf("size mismatch: got %d bytes, want %d", offset+written, total)
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if !validGGUF(partial, model.Bytes) {
		return errors.New("GGUF signature or file size mismatch")
	}
	return installPartial(partial, d.Path(model.ID))
}

func installPartial(partial, final string) error {
	if err := os.Rename(partial, final); err == nil {
		return nil
	}
	if err := os.Remove(final); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(partial, final)
}

type progressReader struct {
	ctx      context.Context
	r        io.Reader
	n        int64
	initial  int64
	total    int64
	callback func(Progress)
	kick     func() // 每次读到数据时喂看门狗（下载卡死检测）
	last     time.Time
	started  time.Time
}

func (r *progressReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	r.n += int64(n)
	if n > 0 && r.kick != nil {
		r.kick() // 有数据进来，喂一下看门狗。
	}
	if r.callback != nil && (time.Since(r.last) > 250*time.Millisecond || err != nil) {
		elapsed := time.Since(r.started).Seconds()
		var speed int64
		if elapsed > 0 {
			speed = int64(float64(r.n-r.initial) / elapsed)
		}
		r.callback(Progress{Downloaded: r.n, Total: r.total, BytesPerSecond: speed})
		r.last = time.Now()
	}
	return n, err
}

func validGGUF(path string, expected int64) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < 4 || expected > 0 && st.Size() != expected {
		return false
	}
	var magic [4]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && string(magic[:]) == "GGUF"
}

func parseContentRange(value string) (start, total int64, ok bool) {
	var end int64
	var totalText string
	if _, err := fmt.Sscanf(value, "bytes %d-%d/%s", &start, &end, &totalText); err != nil {
		return 0, 0, false
	}
	total, err := strconv.ParseInt(totalText, 10, 64)
	return start, total, err == nil && end >= start
}
