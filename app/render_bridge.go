package app

import (
	"context"
	"fmt"
	"os"

	"DubMan/internal/playback/mixer"
	"DubMan/internal/model"
	"DubMan/internal/render"
	"DubMan/internal/playback/timeline"
)

// timelineMixProvider 把 timeline.Compiler 适配成 render.MixProvider。
// 它不绑定某个具体项目：每次 Mix 调用都用传入项目的 Assets 构造解析器，
// 因此同一实例可安全用于切换项目后的导出。
type timelineMixProvider struct {
	mixer mixer.Mixer
	cache *timeline.Cache
}

func (p *timelineMixProvider) Mix(ctx context.Context, project model.Project, output string, progress func(float64)) error {
	if p.mixer == nil {
		return fmt.Errorf("时间轴混音器未初始化")
	}
	if len(project.Timeline.Tracks) == 0 {
		return fmt.Errorf("项目没有时间轴数据，无法按时间轴混音")
	}
	// 缓存命中：直接复用已有混音，不重复完整混音。
	// 键的计算包含素材内容指纹；cache 为 nil（独立版本试听）时跳过。
	if p.cache != nil {
		key := p.cache.ProjectCacheKey(project)
		if cached, ok := p.cache.Get(key); ok {
			if progress != nil {
				progress(1)
			}
			return copyFile(cached, output)
		}
		compiler := timeline.NewCompiler(p.mixer, timeline.NewResolver(project.Assets))
		if err := compiler.CompileAudio(ctx, project.Timeline, output, progress); err != nil {
			return err
		}
		// 缓存本次结果，供后续播放/导出复用。
		_, _ = p.cache.Put(key, output)
		return nil
	}
	compiler := timeline.NewCompiler(p.mixer, timeline.NewResolver(project.Assets))
	return compiler.CompileAudio(ctx, project.Timeline, output, progress)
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
