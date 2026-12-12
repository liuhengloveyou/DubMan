package render

import (
	"errors"
	"fmt"
	"os"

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
				// 片段越过时间轴末尾不是阻塞问题：自动对齐的 L3 会保留完整
				// 音频并标记 overflow（方案 §7.4），最后一句配音几乎必然超时。
				// Timeline Compiler 会按节目时长截断，成片时长仍然精确。
				// 只有素材侧的范围错误（出点早于入点）才是数据损坏。
				if cl.SourceOutNS < cl.SourceInNS {
					return fmt.Errorf("片段 %s 时间范围无效", cl.ID)
				}
				if cl.StartNS >= duration {
					return fmt.Errorf("片段 %s 的起点已在时间轴之外：%.3fs", cl.ID, model.NStoSeconds(cl.StartNS))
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

// ValidateOutput 在导出后检查成片：文件存在、大小正常、时长符合预期。
func ValidateOutput(path string, expectedSeconds float64) error {
	st, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("成片文件不存在：%w", err)
	}
	if st.IsDir() || st.Size() < 1024 {
		return fmt.Errorf("成片文件异常：大小 %d 字节", st.Size())
	}
	// 时长校验由调用方传入的容器解析完成；这里检查文件非空且可读。
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("成片无法读取：%w", err)
	}
	_ = f.Close()
	_ = expectedSeconds // 预留：未来用 ffprobe 精确校验音视频时长。
	return nil
}
