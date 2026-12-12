package mixer

import (
	"fmt"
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

// nsToMS 把纳秒换算成毫秒字符串。FFmpeg 的时间参数用毫秒足够精确，
// 且避免浮点秒在不同 locale 下的小数点歧义。
func nsToMS(ns int64) int64 {
	if ns <= 0 {
		return 0
	}
	return (ns + 500_000) / 1_000_000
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
//   每个 Input 经 atrim（按素材内时长）+ asetpts + volume + afade + adelay
//   处理后得到一路；同轨多路先用 amix 合为一条轨；
//   所有轨的音量乘上轨道音量后，最终用一个 amix 混合；
//   apad + atrim 保证输出恰好等于项目时长。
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
		label := fmt.Sprintf("[a%d]", inputIndex)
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
			if in.Path == "" {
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
			sourceOutNS := sourceInNS + durNS
			f = append(f, fmt.Sprintf("%satrim=start=%s:end=%s", inLabel, msFloat(sourceInNS), msFloat(sourceOutNS)))
			f = append(f, "asetpts=PTS-STARTPTS")
			vol := clampVolume(in.Volume) * trackVol
			if vol != 1 {
				f = append(f, fmt.Sprintf("volume=%s", fmtFloat(vol)))
			}
			if in.FadeInNS > 0 {
				f = append(f, fmt.Sprintf("afade=t=in:st=0:d=%s", msFloat(in.FadeInNS)))
			}
			if in.FadeOutNS > 0 && in.FadeOutNS < durNS {
				f = append(f, fmt.Sprintf("afade=t=out:st=%s:d=%s", msFloat(durNS-in.FadeOutNS), msFloat(in.FadeOutNS)))
			}
			// adelay 参数单位是毫秒（不是秒），把片段放到时间轴 StartNS 处。
			delayMS := nsToMS(in.StartNS)
			f = append(f, fmt.Sprintf("adelay=%d|%d:all=1", delayMS, delayMS))
			f = append(f, outLabel)
			filterParts = append(filterParts, strings.Join(f, ","))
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
		p.filter = "atrim=end=" + msFloat(cfg.DurationNS) + ",asetpts=PTS-STARTPTS[out]"
		p.outputLabel = "[out]"
		return p, nil
	}

	labels := make([]string, 0, len(trackStreams))
	for _, ts := range trackStreams {
		labels = append(labels, ts.label)
	}
	// 先拼接所有片段/轨道的处理链，再接最终混音。漏掉前半段会导致
	// adelay、volume、afade 等全部失效——片段会挤在 0 时刻一起播放。
	finalMix := fmt.Sprintf("%samix=inputs=%d:normalize=0:duration=longest,"+
		"apad,atrim=end=%s,asetpts=PTS-STARTPTS,"+
		"aresample=%d,aformat=channel_layouts=%s[out]",
		strings.Join(labels, ""), len(labels), msFloat(cfg.DurationNS),
		rate, channelLayout(channels))
	filterParts = append(filterParts, finalMix)
	p.filter = strings.Join(filterParts, ";")
	p.outputLabel = "[out]"
	return p, nil
}

// msFloat 把纳秒格式化成 FFmpeg 可接受的小数秒（毫秒精度）。
func msFloat(ns int64) string {
	ms := nsToMS(ns)
	return fmtFloat(float64(ms) / 1000)
}

func fmtFloat(v float64) string {
	s := fmt.Sprintf("%.3f", v)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

func channelLayout(channels int) string {
	if channels >= 2 {
		return "stereo"
	}
	return "mono"
}
