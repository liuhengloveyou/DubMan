package mixer

import (
	"fmt"
	"strconv"
	"strings"

	"DubMan/internal/audioformat"
)

// inputSpec 是一个 FFmpeg 输入：要么是普通文件，要么是 lavfi 虚拟源。
type inputSpec struct {
	path  string
	lavfi bool // 为 true 时需要 -f lavfi -i
}

// filterPlan 是一次 filter_complex 构建的中间结果。
type filterPlan struct {
	inputs      []inputSpec
	filter      string
	outputLabel string
}

// nsToSamples 把纳秒换算成最接近的采样点。先拆整数秒和余数，
// 避免 ns*sampleRate 在长项目上溢出。
func nsToSamples(ns int64, sampleRate int) int64 {
	if ns <= 0 || sampleRate <= 0 {
		return 0
	}
	whole := ns / 1_000_000_000
	rem := ns % 1_000_000_000
	return whole*int64(sampleRate) + (rem*int64(sampleRate)+500_000_000)/1_000_000_000
}

// clampVolume 把音量限制在合理范围：0 静音，默认 1，最大不放大超过 4 倍。
func clampVolume(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v == 0 {
		return 0
	}
	if v > 4 {
		return 4
	}
	return v
}

// buildFilterPlan 根据混音配置生成 FFmpeg 的 -i 列表与 filter_complex 图。
//
// 每条启用且未静音、且有有效片段的音轨：
//
//	每个 Input 经 atrim（按素材内时长）+ asetpts + volume + afade + adelay
//	处理后得到一路；同轨多路先用 amix 合为一条轨；
//	所有轨的音量乘上轨道音量后，最终用一个 amix 混合；
//	apad + atrim 保证输出恰好等于 cfg.DurationNS。
//
// cfg.DurationNS 是「内容结束时间」：所有启用片段的最晚结束位置
// （方案 §3.2/§5.10），由 Timeline Compiler 计算并传入。它不是节目时长，
// 混音器绝不按节目时长截断任何片段——片段越过视频结尾是 L3 的合法结果，
// 如何呈现由预览/导出策略决定。
//
// 注意 amix 会把每路音量按输入数归一化，这里给 amix 显式
// normalize=0，避免两路语音各自被压到一半音量。
func buildFilterPlan(cfg Config) (filterPlan, error) {
	var p filterPlan
	if cfg.DurationNS <= 0 {
		return p, fmt.Errorf("混音时长必须大于 0")
	}
	rate := cfg.SampleRate
	if rate <= 0 {
		rate = audioformat.Standard().SampleRate
	}
	channels := cfg.Channels
	if channels <= 0 {
		channels = audioformat.Standard().Channels
	}

	type trackStream struct{ label string }
	var trackStreams []trackStream
	inputIndex := 0
	filterParts := []string{}

	addInput := func(path string) string {
		p.inputs = append(p.inputs, inputSpec{path: path})
		// filter_complex 里引用输入流必须用 "[文件序号:流选择符]"，
		// 例如 [0:a]；写成 [a0] 会被 FFmpeg 判为 "Invalid stream specifier"。
		label := fmt.Sprintf("[%d:a]", inputIndex)
		inputIndex++
		return label
	}

	for ti, tr := range cfg.Tracks {
		if !tr.Enabled || tr.Muted || len(tr.Inputs) == 0 {
			continue
		}
		trackVol := clampVolume(tr.Volume)
		if trackVol == 0 {
			continue
		}
		var streamLabels []string
		for _, in := range tr.Inputs {
			if in.Muted || in.Path == "" {
				continue
			}
			durNS := in.EndNS - in.StartNS
			if durNS <= 0 {
				continue
			}
			inLabel := addInput(in.Path)
			outLabel := fmt.Sprintf("[t%d_%d]", ti, len(streamLabels))
			var f []string
			// 按素材内部入点裁剪，再重置 PTS；不能总从文件开头取音频。
			sourceInNS := in.SourceInNS
			if sourceInNS < 0 {
				sourceInNS = 0
			}
			playbackRate := in.PlaybackRate
			if playbackRate == 0 {
				playbackRate = 1
			}
			sourceOutNS := in.SourceOutNS
			if sourceOutNS <= sourceInNS {
				sourceOutNS = sourceInNS + int64(float64(durNS)*playbackRate+0.5)
			}
			if sourceOutNS <= sourceInNS {
				return p, fmt.Errorf("片段素材范围无效: %s", in.Path)
			}
			f = append(f, fmt.Sprintf("%satrim=start=%s:end=%s", inLabel, nsFloat(sourceInNS), nsFloat(sourceOutNS)))
			// atempo 改变时长但保持音高；限制范围由 Timeline Compiler 保证。
			if playbackRate < 0.999999 || playbackRate > 1.000001 {
				f = append(f, fmt.Sprintf("atempo=%s", fmtFloat(playbackRate)))
			}
			f = append(f, "asetpts=PTS-STARTPTS")
			// 淡入/淡出属于时间轴上的播放时长，必须在 atempo 之后应用。
			// 若放在 atempo 前，0.5x/2x 时淡出位置和时长都会错位。
			if in.FadeInNS > 0 {
				f = append(f, fmt.Sprintf("afade=t=in:st=0:d=%s", nsFloat(in.FadeInNS)))
			}
			if in.FadeOutNS > 0 && in.FadeOutNS < durNS {
				f = append(f, fmt.Sprintf("afade=t=out:st=%s:d=%s", nsFloat(durNS-in.FadeOutNS), nsFloat(in.FadeOutNS)))
			}
			vol := clampVolume(in.Volume) * trackVol
			if vol != 1 {
				f = append(f, fmt.Sprintf("volume=%s", fmtFloat(vol)))
			}
			// 先重采样到项目采样率，再用 adelay 的 S 后缀按采样点延迟，
			// 避免毫秒取整让片段起点最多偏移半毫秒。
			f = append(f, fmt.Sprintf("aresample=%d", rate))
			delaySamples := nsToSamples(in.StartNS, rate)
			f = append(f, fmt.Sprintf("adelay=%dS:all=1", delaySamples))
			// 输出标签必须直接贴在最后一个滤镜后面。把它当成一个滤镜元素
			// 用逗号连接会生成 "adelay=…,[t0_0]"，FFmpeg 解析到空滤镜名
			// 会直接报 "No such filter: ''" 并崩溃——整条混音链路全部失败。
			filterParts = append(filterParts, strings.Join(f, ",")+outLabel)
			streamLabels = append(streamLabels, outLabel)
		}
		if len(streamLabels) == 0 {
			continue
		}
		trackOut := fmt.Sprintf("[track%d]", ti)
		if len(streamLabels) == 1 {
			// 单片段也接一个 anull 以便统一打标签。
			filterParts = append(filterParts, streamLabels[0]+"anull"+trackOut)
		} else {
			filterParts = append(filterParts,
				fmt.Sprintf("%samix=inputs=%d:normalize=0:duration=longest%s",
					strings.Join(streamLabels, ""), len(streamLabels), trackOut))
		}
		trackStreams = append(trackStreams, trackStream{label: trackOut})
	}

	if len(trackStreams) == 0 {
		// 没有可播放的音轨：输出一段静音，保证时长正确、不产生异常声音。
		src := fmt.Sprintf("anullsrc=r=%d:cl=%s", rate, channelLayout(channels))
		p.inputs = []inputSpec{{path: src, lavfi: true}}
		p.filter = "atrim=end=" + nsFloat(cfg.DurationNS) + ",asetpts=PTS-STARTPTS[out]"
		p.outputLabel = "[out]"
		return p, nil
	}

	labels := make([]string, 0, len(trackStreams))
	for _, ts := range trackStreams {
		labels = append(labels, ts.label)
	}
	// 先拼接所有片段/轨道的处理链，再接最终混音。漏掉前半段会导致
	// adelay、volume、afade 等全部失效——片段会挤在 0 时刻一起播放。
	// apad 把较短的轨补到内容结束时间；atrim 只是兜底（正常情况下
	// 没有任何流会超过由最长片段决定的内容结束时间）。
	finalMix := fmt.Sprintf("%samix=inputs=%d:normalize=0:duration=longest,"+
		"apad,atrim=end=%s,asetpts=PTS-STARTPTS,"+
		"aresample=%d,aformat=channel_layouts=%s[out]",
		strings.Join(labels, ""), len(labels), nsFloat(cfg.DurationNS),
		rate, channelLayout(channels))
	filterParts = append(filterParts, finalMix)
	p.filter = strings.Join(filterParts, ";")
	p.outputLabel = "[out]"
	return p, nil
}

// nsFloat 把纳秒格式化为 FFmpeg 可接受的小数秒，保留到纳秒位。
func nsFloat(ns int64) string {
	if ns <= 0 {
		return "0"
	}
	whole, fraction := ns/1_000_000_000, ns%1_000_000_000
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%09d", whole, fraction), "0"), ".")
}

func fmtFloat(v float64) string {
	if v == 0 {
		return "0"
	}
	// atempo 的参数精度必须与 Clip.PlaybackRate 一致。
	// 三位小数会让例如 1.2345x 被实际渲染为 1.235x，
	// 造成片段真实输出时长与 Timeline EndNS 不一致。
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func channelLayout(channels int) string {
	if channels >= 2 {
		return "stereo"
	}
	return "mono"
}
