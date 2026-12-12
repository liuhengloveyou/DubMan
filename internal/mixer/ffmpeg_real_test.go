package mixer

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"DubMan/internal/platform"
)

// 滤镜图里不允许出现空滤镜。历史上输出标签曾被当成滤镜元素用逗号连接，
// 生成 "adelay=…,[t0_0]"，FFmpeg 会报 "No such filter: ”" 并直接崩溃；
// 输入流标签也曾写成 [a0]（非法流选择符）。两者都只能靠真实 FFmpeg 发现，
// 所以这里既有结构断言，也有真实渲染测试。
func TestFilterPlanHasNoEmptyFilterAndValidInputLabels(t *testing.T) {
	cfg := cfgWithTracks(4_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{
			{Path: "/a.wav", StartNS: 0, EndNS: 1_000_000_000},
			{Path: "/b.wav", StartNS: 2_000_000_000, EndNS: 3_000_000_000},
		}},
	)
	p, err := buildFilterPlan(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.filter, ",[") || strings.Contains(p.filter, "[,") {
		t.Fatalf("滤镜图出现空滤镜段：%s", p.filter)
	}
	if strings.Contains(p.filter, "][") && strings.Contains(p.filter, "[a0]") {
		t.Fatalf("输入流标签必须写成 [N:a]：%s", p.filter)
	}
	for i := range p.inputs {
		label := fmt.Sprintf("[%d:a]", i)
		if !strings.Contains(p.filter, label) {
			t.Fatalf("缺少输入标签 %s：%s", label, p.filter)
		}
	}
}

// testFFmpegDir 找到可用的 FFmpeg 目录。go test 下 mygo.App.Path 拿不到
// 打包资源路径，所以再从源码树里找一次；都找不到就跳过。
func testFFmpegDir(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("DubMan_FFMPEG_DIR"); dir != "" {
		return dir
	}
	if dir := platform.ResolveFFmpegDir(); dir != "" {
		return dir
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		candidate := filepath.Join(dir, "resources", runtime.GOOS+"-"+runtime.GOARCH, "ffmpeg")
		if st, err := os.Stat(filepath.Join(candidate, platform.FFmpegName())); err == nil && !st.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// 真实 FFmpeg 渲染：两路素材按时间轴摆放，输出时长必须精确等于项目时长。
func TestFFmpegRendersRealTimeline(t *testing.T) {
	dir := testFFmpegDir(t)
	if dir == "" {
		t.Skip("没有随包 FFmpeg，跳过真实渲染测试")
	}
	tmp := t.TempDir()
	a := writeTestWav(t, filepath.Join(tmp, "a.wav"), 24000, 1.0, 220)
	b := writeTestWav(t, filepath.Join(tmp, "b.wav"), 24000, 0.5, 440)

	out := filepath.Join(tmp, "mix.wav")
	cfg := cfgWithTracks(3_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{
			{Path: a, StartNS: 0, EndNS: 1_000_000_000},
			{Path: b, StartNS: 2_000_000_000, EndNS: 2_500_000_000},
		}},
	)
	if err := NewFFmpeg(dir).Render(context.Background(), cfg, out, nil); err != nil {
		t.Fatalf("真实混音失败：%v", err)
	}
	frames, rate := readWavFrames(t, out)
	if rate != 48000 {
		t.Fatalf("输出采样率 = %d, want 48000", rate)
	}
	if frames != 3*48000 {
		t.Fatalf("输出帧数 = %d, want %d（时长必须精确等于项目时长）", frames, 3*48000)
	}
}

// 越界素材：片段比项目长时输出仍必须精确等于项目时长（末尾截断，不报错）。
func TestFFmpegRendersClipLongerThanTimeline(t *testing.T) {
	dir := testFFmpegDir(t)
	if dir == "" {
		t.Skip("没有随包 FFmpeg，跳过真实渲染测试")
	}
	tmp := t.TempDir()
	a := writeTestWav(t, filepath.Join(tmp, "a.wav"), 24000, 5.0, 220)
	out := filepath.Join(tmp, "mix.wav")
	cfg := cfgWithTracks(2_000_000_000,
		Track{Enabled: true, Volume: 1, Inputs: []Input{
			{Path: a, StartNS: 0, EndNS: 5_000_000_000, SourceInNS: 0, SourceOutNS: 5_000_000_000},
		}},
	)
	if err := NewFFmpeg(dir).Render(context.Background(), cfg, out, nil); err != nil {
		t.Fatalf("越界片段不应导致混音失败：%v", err)
	}
	if frames, _ := readWavFrames(t, out); frames != 2*48000 {
		t.Fatalf("输出帧数 = %d, want %d", frames, 2*48000)
	}
}

// writeTestWav 写一个 16-bit 单声道正弦 WAV。
func writeTestWav(t *testing.T, path string, rate int, seconds float64, freq float64) string {
	t.Helper()
	frames := int(float64(rate) * seconds)
	data := make([]byte, 0, frames*2)
	for i := 0; i < frames; i++ {
		v := int16(0.3 * 32767 * math.Sin(2*math.Pi*freq*float64(i)/float64(rate)))
		data = binary.LittleEndian.AppendUint16(data, uint16(v))
	}
	header := make([]byte, 0, 44)
	header = append(header, []byte("RIFF")...)
	header = binary.LittleEndian.AppendUint32(header, uint32(36+len(data)))
	header = append(header, []byte("WAVEfmt ")...)
	header = binary.LittleEndian.AppendUint32(header, 16)
	header = binary.LittleEndian.AppendUint16(header, 1)
	header = binary.LittleEndian.AppendUint16(header, 1)
	header = binary.LittleEndian.AppendUint32(header, uint32(rate))
	header = binary.LittleEndian.AppendUint32(header, uint32(rate*2))
	header = binary.LittleEndian.AppendUint16(header, 2)
	header = binary.LittleEndian.AppendUint16(header, 16)
	header = append(header, []byte("data")...)
	header = binary.LittleEndian.AppendUint32(header, uint32(len(data)))
	if err := os.WriteFile(path, append(header, data...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// readWavFrames 解析标准 44 字节头的 WAV，返回每声道帧数与采样率。
func readWavFrames(t *testing.T, path string) (int64, int) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) < 44 || string(raw[:4]) != "RIFF" {
		t.Fatalf("%s 不是 WAV", path)
	}
	// FFmpeg 会在 data 之前写 LIST/INFO 块，逐块扫描找到 fmt 与 data。
	offset, rate, blockAlign, dataLen := 12, 0, 0, 0
	for offset+8 <= len(raw) {
		id := string(raw[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(raw[offset+4 : offset+8]))
		body := offset + 8
		switch id {
		case "fmt ":
			rate = int(binary.LittleEndian.Uint32(raw[body+4 : body+8]))
			blockAlign = int(binary.LittleEndian.Uint16(raw[body+12 : body+14]))
		case "data":
			dataLen = size
		}
		offset = body + size + size%2
	}
	if rate == 0 || blockAlign == 0 || dataLen == 0 {
		t.Fatalf("%s 缺少 fmt/data 块", path)
	}
	return int64(dataLen / blockAlign), rate
}
