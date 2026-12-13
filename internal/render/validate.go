package render

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"DubMan/internal/model"
)

// ValidationSeverity 是导出前质量检查的问题级别。
type ValidationSeverity string

const (
	ValidationError   ValidationSeverity = "error"
	ValidationWarning ValidationSeverity = "warning"
)

// ValidationIssue 是一条可定位到台词或时间轴片段的质量问题。
type ValidationIssue struct {
	Code     string
	Severity ValidationSeverity
	LineID   int
	ClipID   string
	Message  string
}

// ValidationReport 汇总一次导出前检查发现的全部问题，而不是只暴露第一个错误。
// Errors 是阻塞导出的硬错误；Warnings 供 UI 提示但不阻塞导出。
type ValidationReport struct {
	Errors   []ValidationIssue
	Warnings []ValidationIssue
}

func (r ValidationReport) Passed() bool { return len(r.Errors) == 0 }

func (r ValidationReport) Error() error {
	if r.Passed() {
		return nil
	}
	parts := make([]string, 0, len(r.Errors))
	for _, issue := range r.Errors {
		parts = append(parts, issue.Message)
	}
	return errors.New(strings.Join(parts, "；"))
}

func (r *ValidationReport) add(code string, severity ValidationSeverity, lineID int, clipID, message string) {
	issue := ValidationIssue{Code: code, Severity: severity, LineID: lineID, ClipID: clipID, Message: message}
	if severity == ValidationWarning {
		r.Warnings = append(r.Warnings, issue)
	} else {
		r.Errors = append(r.Errors, issue)
	}
}

// ValidateProject 在导出前检查项目数据，并保留旧的 error API。
// 需要展示完整检查结果时使用 ValidateProjectReport。
func ValidateProject(p model.Project) error { return ValidateProjectReport(p).Error() }

// ValidateProjectReport 检查视频、台词、素材和对白时间轴。
// 关键硬约束：启用的对白不得重叠；不存在活动 Take、适配溢出或非法素材范围时
// 不允许进入导出。片段超出视频节目时长本身不是错误，编译器会延长混音输出，
// 由导出策略决定是否冻结最后一帧或拒绝保持视频时长。
func ValidateProjectReport(p model.Project) ValidationReport {
	var report ValidationReport
	if p.VideoPath == "" {
		report.add("missing_video", ValidationError, 0, "", "项目没有视频文件")
	}
	if p.VideoPath != "" {
		if st, err := os.Stat(p.VideoPath); err != nil || st.IsDir() || st.Size() == 0 {
			report.add("invalid_video", ValidationError, 0, "", fmt.Sprintf("视频文件不可用：%s", p.VideoPath))
		}
	}
	duration := p.Timeline.DurationNS
	if duration <= 0 {
		duration = model.SecondsToNS(p.Duration)
	}
	if duration <= 0 {
		report.add("invalid_duration", ValidationError, 0, "", "项目时长无效")
	}

	// 台词必须有可用的活动 Take；否则导出会产生缺句或静音。
	for _, ln := range p.Lines {
		if ln.Status == model.TakeWorking {
			report.add("take_working", ValidationError, ln.ID, "", fmt.Sprintf("台词 %d 还在生成中，等完成后再导出", ln.ID))
			continue
		}
		if _, ok := ln.ActiveTake(); !ok {
			report.add("take_missing", ValidationError, ln.ID, "", fmt.Sprintf("台词 %d 没有可用配音 Take", ln.ID))
		}
	}

	// 时间轴存在时检查素材与 Clip 边界。
	var dialogue []dialogueClip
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
					report.add("missing_asset", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("素材缺失：%s", cl.AssetID))
					continue
				}
				if asset.Path == "" {
					report.add("asset_path_missing", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("素材 %s 没有文件路径", cl.AssetID))
					continue
				}
				if st, err := os.Stat(asset.Path); err != nil || st.IsDir() || st.Size() == 0 {
					report.add("asset_unreadable", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("音频素材不可用：%s", asset.Path))
					continue
				}
				if asset.Audio != nil && asset.Audio.SampleRate > 0 && asset.Audio.SampleRate < 8000 {
					report.add("sample_rate_low", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("素材 %s 采样率异常：%d", cl.AssetID, asset.Audio.SampleRate))
				}
				// 片段越过时间轴末尾不是阻塞问题（方案 §5.9/§5.13）：
				// 自动对齐的 L3 会保留完整音频并标记 overflow（方案 §7.4），
				// 最后一句配音几乎必然超时；混音输出按内容结束时间覆盖，
				// 呈现方式由 ExportPolicy 决定。只有素材侧的范围错误
				//（出点早于入点）才是数据损坏。
				if cl.SourceOutNS < cl.SourceInNS {
					report.add("invalid_clip_range", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("片段 %s 时间范围无效", cl.ID))
				}
				if cl.DurationNS() <= 0 {
					report.add("empty_clip", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("片段 %s 没有可播放时长", cl.ID))
				}
				if cl.LineID != "" && (cl.OverflowNS > 0 || cl.AlignLevel == model.AlignL3) {
					report.add("dialogue_overflow", ValidationError, lineIDForClip(cl), cl.ID, fmt.Sprintf("台词 %d 无法在目标时间内完整放置，溢出 %s", lineIDForClip(cl), formatValidationDuration(cl.OverflowNS)))
				}
				anyEnabledAudio = true
				if cl.LineID != "" {
					dialogue = append(dialogue, dialogueClip{lineID: lineIDForClip(cl), clip: cl})
				}
			}
		}
		if !anyEnabledAudio {
			report.add("no_audio", ValidationError, 0, "", "没有启用的音轨，成片将没有声音")
		}
		sort.SliceStable(dialogue, func(i, j int) bool {
			if dialogue[i].clip.StartNS != dialogue[j].clip.StartNS {
				return dialogue[i].clip.StartNS < dialogue[j].clip.StartNS
			}
			return dialogue[i].clip.ID < dialogue[j].clip.ID
		})
	}
	for i := 1; i < len(dialogue); i++ {
		previous, current := dialogue[i-1], dialogue[i]
		if previous.clip.EndNS() > current.clip.StartNS {
			report.add("dialogue_overlap", ValidationError, current.lineID, current.clip.ID, fmt.Sprintf("对白台词 %d 与台词 %d 重叠 %s", previous.lineID, current.lineID, formatValidationDuration(previous.clip.EndNS()-current.clip.StartNS)))
		}
	}
	return report
}

type dialogueClip struct {
	lineID int
	clip   model.Clip
}

func lineIDForClip(cl model.Clip) int {
	if cl.LineID == "" {
		return 0
	}
	var id int
	_, _ = fmt.Sscanf(cl.LineID, "%d", &id)
	return id
}

func formatValidationDuration(ns int64) string {
	if ns < 0 {
		ns = 0
	}
	return fmt.Sprintf("%.3fs", float64(ns)/1_000_000_000)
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
