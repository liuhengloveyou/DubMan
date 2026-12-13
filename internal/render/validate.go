package render

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"DubMan/internal/model"
)

// ValidateProject 在导出前检查项目数据，返回第一个发现的阻塞问题。
// 检查项：视频存在、素材存在、Clip 不越界、无空文件、无未完成台词、
// 无采样率异常、非全部静音。
func ValidateProject(p model.Project) error {
	if p.VideoPath == "" {
		return errors.New("项目没有视频文件")
	}
	if st, err := os.Stat(p.VideoPath); err != nil || st.IsDir() || st.Size() == 0 {
		return fmt.Errorf("视频文件不可用：%s", p.VideoPath)
	}
	duration := p.Timeline.DurationNS
	if duration <= 0 {
		duration = model.SecondsToNS(p.Duration)
	}
	if duration <= 0 {
		return errors.New("项目时长无效")
	}

	// 未完成的台词生成任务。
	for _, ln := range p.Lines {
		if ln.Status == model.TakeWorking {
			return fmt.Errorf("台词 %d 还在生成中，等完成后再导出", ln.ID)
		}
	}

	// 时间轴存在时检查素材与 Clip 边界。
	if len(p.Timeline.Tracks) > 0 {
		assets := make(map[string]model.Asset, len(p.Assets))
		for _, a := range p.Assets {
			assets[a.ID] = a
		}
		anyEnabledAudio := false
		for _, tr := range p.Timeline.Tracks {
			if tr.Type != model.TrackAudio || !tr.Enabled || tr.Muted {
				continue
			}
			for _, cl := range tr.Clips {
				if !cl.Enabled || cl.Muted {
					continue
				}
				asset, ok := assets[cl.AssetID]
				if !ok {
					return fmt.Errorf("%w：%s", errors.New("素材缺失"), cl.AssetID)
				}
				if asset.Path == "" {
					return fmt.Errorf("素材 %s 没有文件路径", cl.AssetID)
				}
				if st, err := os.Stat(asset.Path); err != nil || st.IsDir() || st.Size() == 0 {
					return fmt.Errorf("音频素材不可用：%s", asset.Path)
				}
				if asset.Audio != nil && asset.Audio.SampleRate > 0 && asset.Audio.SampleRate < 8000 {
					return fmt.Errorf("素材 %s 采样率异常：%d", cl.AssetID, asset.Audio.SampleRate)
				}
				// 片段越过时间轴末尾不是阻塞问题（方案 §5.9/§5.13）：
				// 自动对齐的 L3 会保留完整音频并标记 overflow（方案 §7.4），
				// 最后一句配音几乎必然超时；混音输出按内容结束时间覆盖，
				// 呈现方式由 ExportPolicy 决定。只有素材侧的范围错误
				//（出点早于入点）才是数据损坏。
				if cl.SourceOutNS < cl.SourceInNS {
					return fmt.Errorf("片段 %s 时间范围无效", cl.ID)
				}
				anyEnabledAudio = true
			}
		}
		if !anyEnabledAudio {
			return errors.New("没有启用的音轨，成片将没有声音")
		}
	}
	return nil
}

// ValidateOutput 在导出后检查成片（方案 §5.13：不能只检查 FFmpeg 退出码）：
//   - 文件存在、大小正常；
//   - 用随包 FFmpeg 做全量解码（-f null），确保整个文件可解码、无损坏；
//   - 从解码输出解析容器时长，与预期成片时长比对。
//
// ffmpegBin 是随包 FFmpeg 的可执行文件路径。
func ValidateOutput(path string, expectedSeconds float64, ffmpegBin string) error {
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("成片文件不存在：%w", err)
	}
	if st.IsDir() || st.Size() < 1024 {
		return fmt.Errorf("成片文件异常：大小 %d 字节", st.Size())
	}
	if ffmpegBin == "" {
		return errors.New("媒体验证工具不可用")
	}
	actualSeconds, err := probeMediaSeconds(ffmpegBin, path)
	if err != nil {
		return err
	}
	const toleranceSec = 0.5 // AAC 编码器延迟等正常封装开销
	diff := actualSeconds - expectedSeconds
	if diff < 0 {
		diff = -diff
	}
	if diff > toleranceSec {
		return fmt.Errorf("成片时长不完整：期望约 %.3fs，实际 %.3fs", expectedSeconds, actualSeconds)
	}
	return nil
}

// probeMediaSeconds 用 ffmpeg -f null 全量解码媒体文件并解析容器时长。
// 解码失败（文件损坏、流不完整）会直接返回错误。
func probeMediaSeconds(bin, path string) (float64, error) {
	cmd := exec.Command(bin, "-nostdin", "-hide_banner", "-i", path, "-f", "null", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		summary := stderr.String()
		if len(summary) > 2000 {
			summary = summary[len(summary)-2000:]
		}
		return 0, fmt.Errorf("成片无法完整解码：%v\n%s", err, strings.TrimSpace(summary))
	}
	m := durationRe.FindStringSubmatch(stderr.String())
	if m == nil {
		return 0, errors.New("无法从成片中读取媒体时长")
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	sec, err := strconv.ParseFloat(m[3], 64)
	if err != nil {
		return 0, fmt.Errorf("成片时长解析失败：%w", err)
	}
	return float64(h*3600+min*60) + sec, nil
}

var durationRe = regexp.MustCompile(`Duration: (\d+):(\d{2}):(\d+(?:\.\d+)?)`)
