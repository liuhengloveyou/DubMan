// Package timeline 把项目时间轴编译成混音输入，并缓存编译结果。
//
// Timeline Compiler 不拼接文件路径、不访问 UI 状态：素材通过 AssetResolver
// 解析，混音通过 mixer.Mixer 执行。实时预览与最终导出共用同一份编译逻辑，
// 保证两者听感一致。
package timeline

import (
	"context"
	"errors"
	"fmt"
	"math"

	"DubMan/internal/audioformat"
	"DubMan/internal/playback/mixer"
	"DubMan/internal/model"
)

// AssetResolver 按 ID 解析素材。
type AssetResolver interface {
	Resolve(assetID string) (model.Asset, bool)
}

// resolverFunc 让函数满足 AssetResolver。
type resolverFunc func(string) (model.Asset, bool)

func (f resolverFunc) Resolve(id string) (model.Asset, bool) { return f(id) }

// NewResolver 从项目的 Assets 列表构造一个解析器。
func NewResolver(assets []model.Asset) AssetResolver {
	byID := make(map[string]model.Asset, len(assets))
	for _, a := range assets {
		byID[a.ID] = a
	}
	return resolverFunc(func(id string) (model.Asset, bool) {
		a, ok := byID[id]
		return a, ok
	})
}

// ErrAssetMissing 表示时间轴引用了不存在的素材。
var ErrAssetMissing = errors.New("时间轴引用了不存在的素材")

// ErrNoAudio 表示时间轴没有任何可播放的音频轨。
var ErrNoAudio = errors.New("时间轴没有启用的音频")

// ErrInvalidClip 表示时间轴片段的素材范围或时间轴位置非法。
var ErrInvalidClip = errors.New("时间轴片段范围无效")

// Compiler 把 Timeline 编译成一路混音音频。
type Compiler struct {
	mixer    mixer.Mixer
	resolver AssetResolver
}

func NewCompiler(m mixer.Mixer, resolver AssetResolver) *Compiler {
	return &Compiler{mixer: m, resolver: resolver}
}

// CompileAudio 遍历 Timeline，收集所有启用的音频轨中的启用 Clip，
// 解析素材后调用 Mixer.Render 生成 output。
//
// 音频时长取 Timeline.DurationNS；片段位置由 Clip.StartNS 与时间范围决定。
func (c *Compiler) CompileAudio(ctx context.Context, tl model.Timeline, output string, progress func(float64)) error {
	cfg := mixer.Config{
		SampleRate: audioformat.Standard().SampleRate,
		Channels:   audioformat.Standard().Channels,
		DurationNS: tl.DurationNS,
	}
	if cfg.DurationNS <= 0 {
		return errors.New("时间轴时长无效")
	}

	audioTracks := 0
	for _, tr := range tl.Tracks {
		if !tr.Enabled || tr.Muted || tr.Type != model.TrackAudio {
			continue
		}
		mt := mixer.Track{Enabled: true, Volume: tr.Volume}
		for _, cl := range tr.Clips {
			if !cl.Enabled || cl.Muted {
				continue
			}
			asset, ok := c.resolver.Resolve(cl.AssetID)
			if !ok {
				return fmt.Errorf("%w: %s", ErrAssetMissing, cl.AssetID)
			}
			if asset.Type != model.AssetAudio || asset.Path == "" {
				return fmt.Errorf("%w: %s 不是有效音频素材", ErrAssetMissing, cl.AssetID)
			}
			// 派生链校验（方案 §4.1）：由模型派生的素材必须能追溯到
			// 存在的源素材；链断裂时拒绝混音并给出可诊断错误。
			if d := asset.DerivedFrom; d != nil && d.SourceAssetID != "" {
				src, ok := c.resolver.Resolve(d.SourceAssetID)
				if !ok {
					return fmt.Errorf("%w: 素材 %s 的派生来源 %s 不存在", ErrAssetMissing, cl.AssetID, d.SourceAssetID)
				}
				if src.Path == "" {
					return fmt.Errorf("%w: 素材 %s 的派生来源 %s 缺少文件路径", ErrAssetMissing, cl.AssetID, d.SourceAssetID)
				}
			}
			clipDurationNS := cl.DurationNS()
			playbackRate := cl.EffectivePlaybackRate()
			if playbackRate < 0.5 || playbackRate > 2 {
				return fmt.Errorf("%w: clip=%s 播放速度 %.3f 超出 0.5–2.0 范围", ErrInvalidClip, cl.ID, playbackRate)
			}
			// 素材侧边界是硬错误：时间轴位置为负、片段为空、
			// 素材出点超出素材真实时长，都会让混音器读到不存在的内容。
			if cl.StartNS < 0 || cl.SourceInNS < 0 || clipDurationNS <= 0 ||
				(asset.DurationNS > 0 && cl.SourceOutNS > asset.DurationNS) {
				return fmt.Errorf("%w: clip=%s asset=%s", ErrInvalidClip, cl.ID, cl.AssetID)
			}
			// 时间轴侧边界不是错误。自动对齐的 L3 明确「保留完整音频并标记
			// overflow」（方案 §7.4），最后一句配音几乎必然越过节目末尾；
			// 把它判成非法会让版本合成与预览重建在最常见的数据上直接失败。
			// 正确语义是按节目时长截断可见部分（混音器最终也只输出
			// Timeline.DurationNS），完全落在节目之外的片段不可闻，直接跳过。
			if cl.StartNS >= tl.DurationNS {
				continue
			}
			endNS := cl.StartNS + clipDurationNS
			sourceOutNS := cl.SourceOutNS
			if endNS > tl.DurationNS {
				visibleNS := tl.DurationNS - cl.StartNS
				// 可见时长是播放时间，素材出点必须乘回播放速度。
				trimmed := cl.SourceInNS + int64(math.Round(float64(visibleNS)*playbackRate))
				if trimmed < sourceOutNS {
					sourceOutNS = trimmed
				}
				endNS = tl.DurationNS
			}
			if sourceOutNS <= cl.SourceInNS {
				continue // 截断后没有可播放内容
			}
			mt.Inputs = append(mt.Inputs, mixer.Input{
				Path:         asset.Path,
				StartNS:      cl.StartNS,
				EndNS:        endNS,
				SourceInNS:   cl.SourceInNS,
				SourceOutNS:  sourceOutNS,
				PlaybackRate: playbackRate,
				Volume:       cl.Volume,
				Muted:        cl.Muted,
				FadeInNS:     cl.FadeInNS,
				FadeOutNS:    cl.FadeOutNS,
			})
		}
		if len(mt.Inputs) == 0 {
			continue
		}
		cfg.Tracks = append(cfg.Tracks, mt)
		audioTracks++
	}
	if audioTracks == 0 {
		return ErrNoAudio
	}
	return c.mixer.Render(ctx, cfg, output, progress)
}
