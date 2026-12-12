package app

import (
	"context"
	"fmt"
	"os"

	"DubMan/internal/mixer"
	"DubMan/internal/model"
	"DubMan/internal/render"
	"DubMan/internal/timeline"
)

// selectedTrackProject 构造一个只保留用户所选整轨的导出项目：
// - 找到整轨文件对应的 Asset（按路径匹配，缺失则临时补一个）；
// - Timeline 只保留一条启用音频轨，Clip 从 0 覆盖整条时长。
// 这样导出用的是 Render Engine + Timeline Compiler，但内容与用户试听的整轨一致。
func selectedTrackProject(p model.Project, trackFile string) (model.Project, bool) {
	if trackFile == "" {
		return p, false
	}
	dur := p.Timeline.DurationNS
	if dur <= 0 {
		dur = model.SecondsToNS(p.Duration)
	}
	if dur <= 0 {
		return p, false
	}
	assetID := ""
	for _, a := range p.Assets {
		if a.Path == trackFile {
			assetID = a.ID
			break
		}
	}
	assets := append([]model.Asset(nil), p.Assets...)
	if assetID == "" {
		assetID = "export_selected_track"
		assets = append(assets, model.Asset{
			ID: assetID, Type: model.AssetAudio, Name: "所选配音轨", Path: trackFile, DurationNS: dur,
		})
	}
	out := p
	out.Assets = assets
	out.Timeline = model.Timeline{
		DurationNS: dur,
		// 用负数 Version 区分“单轨导出”与“完整时间轴”两种混音，
		// 避免两者共用缓存键拿到错误结果。缓存键只要求能区分内容即可。
		Version: -(p.Timeline.Version + 1),
		Tracks: []model.Track{{
			ID: "export_track", Name: "所选配音轨", Type: model.TrackAudio,
			Enabled: true, Volume: 1,
			Clips: []model.Clip{{
				ID: "export_clip", AssetID: assetID,
				StartNS: 0, SourceInNS: 0, SourceOutNS: dur,
				Volume: 1, Enabled: true,
			}},
		}},
	}
	return out, true
}

// timelineMixProvider 把 timeline.Compiler 适配成 render.MixProvider。
// 它不绑定某个具体项目：每次 Mix 调用都用传入项目的 Assets 构造解析器，
// 因此同一实例可安全用于切换项目后的导出。
type timelineMixProvider struct {
	mixer mixer.Mixer
	cache *timeline.Cache
}

func (p *timelineMixProvider) Mix(ctx context.Context, project model.Project, output string, progress func(float64)) error {
	if p.mixer == nil { return fmt.Errorf("时间轴混音器未初始化") }
	if len(project.Timeline.Tracks) == 0 {
		return fmt.Errorf("项目没有时间轴数据，无法按时间轴混音")
	}
	key := timeline.CacheKey{
		ProjectID:       project.ID,
		TimelineVersion: project.Timeline.Version,
		MixerVersion:    timeline.MixerVersion,
	}
	// 缓存命中：直接复用已有混音，不重复完整混音。
	if p.cache != nil {
		if cached, ok := p.cache.Get(key); ok {
			if progress != nil {
				progress(1)
			}
			return copyFile(cached, output)
		}
	}
	compiler := timeline.NewCompiler(p.mixer, timeline.NewResolver(project.Assets))
	if err := compiler.CompileAudio(ctx, project.Timeline, output, progress); err != nil {
		return err
	}
	// 缓存本次结果，供后续播放/导出复用。
	if p.cache != nil {
		if path, err := p.cache.Put(key, output); err == nil {
			_ = path
		}
	}
	return nil
}

// copyFile 把 src 复制到 dst（缓存命中时用）。
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o600)
}

// newRenderer 构造使用时间轴编译器的 Render Engine。
func newRenderer(ffmpegDir string, cache *timeline.Cache) render.Renderer {
	provider := &timelineMixProvider{mixer: mixer.NewFFmpeg(ffmpegDir), cache: cache}
	return render.NewFFmpeg(ffmpegDir, provider)
}
