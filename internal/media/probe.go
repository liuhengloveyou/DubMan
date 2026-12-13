package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os/exec"
	"strconv"
	"strings"

	"DubMan/internal/model"
)

// ProbeResult 是一次 ffprobe 探测的不可变结果。
type ProbeResult struct {
	FormatName         string
	StartTimeNS        int64
	HasStartTime       bool
	ContainerDurationNS int64
	DurationNS         int64
	FileSize           int64
	Streams            []model.StreamInfo
}

type ffprobeOutput struct {
	Format struct {
		FormatName string `json:"format_name"`
		StartTime  string `json:"start_time"`
		Duration   string `json:"duration"`
		Size       string `json:"size"`
	} `json:"format"`
	Streams []struct {
		Index         int    `json:"index"`
		CodecType     string `json:"codec_type"`
		CodecName     string `json:"codec_name"`
		TimeBase      string `json:"time_base"`
		StartPTS      *int64 `json:"start_pts"`
		StartTime     string `json:"start_time"`
		DurationTS    *int64 `json:"duration_ts"`
		Duration      string `json:"duration"`
		AvgFrameRate  string `json:"avg_frame_rate"`
		RFrameRate    string `json:"r_frame_rate"`
		Width         int    `json:"width"`
		Height        int    `json:"height"`
		PixelFormat   string `json:"pix_fmt"`
		SampleRate    string `json:"sample_rate"`
		Channels      int    `json:"channels"`
		ChannelLayout string `json:"channel_layout"`
		BitRate       string `json:"bit_rate"`
		BitsPerSample int    `json:"bits_per_sample"`
		Disposition   struct {
			Default int `json:"default"`
		} `json:"disposition"`
		Tags map[string]string `json:"tags"`
	} `json:"streams"`
}

// Probe 使用 ffprobe 读取容器和每条流的原始元数据。
// 不转码、不抽取、不修改源文件；ffprobe 不存在时明确返回错误。
func Probe(ctx context.Context, path, ffprobePath string) (ProbeResult, error) {
	if strings.TrimSpace(path) == "" {
		return ProbeResult{}, errors.New("媒体路径为空")
	}
	if strings.TrimSpace(ffprobePath) == "" {
		var err error
		ffprobePath, err = exec.LookPath("ffprobe")
		if err != nil {
			return ProbeResult{}, errors.New("找不到 ffprobe：请将 ffprobe 放入 PATH，或配置 DubMan_FFPROBE_PATH")
		}
	}
	cmd := exec.CommandContext(ctx, ffprobePath,
		"-v", "error",
		"-show_entries", "format=format_name,start_time,duration,size:stream=index,codec_type,codec_name,time_base,start_pts,start_time,duration_ts,duration,avg_frame_rate,r_frame_rate,width,height,pix_fmt,sample_rate,channels,channel_layout,bit_rate,bits_per_sample,disposition:stream_disposition=default:stream_tags=language",
		"-of", "json", path,
	)
	raw, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			detail := strings.TrimSpace(string(exitErr.Stderr))
			if detail != "" {
				return ProbeResult{}, fmt.Errorf("媒体探测失败：%s", detail)
			}
		}
		return ProbeResult{}, fmt.Errorf("运行 ffprobe 失败：%w", err)
	}
	var decoded ffprobeOutput
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return ProbeResult{}, fmt.Errorf("解析 ffprobe 结果失败：%w", err)
	}
	if len(decoded.Streams) == 0 {
		return ProbeResult{}, errors.New("文件中没有可识别的媒体流")
	}
	result := ProbeResult{
		FormatName:  decoded.Format.FormatName,
		StartTimeNS: parseDecimalSecondsNS(decoded.Format.StartTime),
		HasStartTime: strings.TrimSpace(decoded.Format.StartTime) != "",
		ContainerDurationNS: parseDecimalSecondsNS(decoded.Format.Duration),
		FileSize:            parseInt64(decoded.Format.Size),
		Streams:     make([]model.StreamInfo, 0, len(decoded.Streams)),
	}
	for _, source := range decoded.Streams {
		num, den := parseRatio(source.TimeBase)
		stream := model.StreamInfo{
			Index: source.Index, CodecType: source.CodecType, Codec: source.CodecName,
			TimeBaseNum: num, TimeBaseDen: den, Width: source.Width, Height: source.Height,
			PixelFormat: source.PixelFormat, Channels: source.Channels,
			ChannelLayout: source.ChannelLayout, BitRate: parseInt64(source.BitRate),
			Default: source.Disposition.Default != 0,
		}
		if source.StartPTS != nil {
			stream.StartPTS, stream.HasStartPTS = *source.StartPTS, true
			if ns, ok := stream.SourceTimeNS(*source.StartPTS); ok {
				stream.StartTimeNS = ns
			}
		} else {
			stream.StartTimeNS = parseDecimalSecondsNS(source.StartTime)
		}
		if source.DurationTS != nil && num > 0 && den > 0 {
			if ns, ok := stream.SourceTimeNS(*source.DurationTS); ok {
				stream.DurationNS = ns
			}
		}
		if stream.DurationNS <= 0 {
			stream.DurationNS = parseDecimalSecondsNS(source.Duration)
		}
		stream.AvgFrameRateNum, stream.AvgFrameRateDen = parseRatio(source.AvgFrameRate)
		stream.RFrameRateNum, stream.RFrameRateDen = parseRatio(source.RFrameRate)
		stream.FrameRateNum, stream.FrameRateDen = stream.AvgFrameRateNum, stream.AvgFrameRateDen
		if stream.FrameRateNum <= 0 || stream.FrameRateDen <= 0 {
			stream.FrameRateNum, stream.FrameRateDen = stream.RFrameRateNum, stream.RFrameRateDen
		}
		stream.SampleRate = int(parseInt64(source.SampleRate))
		stream.BitDepth = source.BitsPerSample
		if lang := source.Tags["language"]; lang != "" {
			stream.Language = lang
		}
		result.Streams = append(result.Streams, stream)
	}
	result.DurationNS = deriveMediaDurationNS(
		result.StartTimeNS, result.HasStartTime, result.ContainerDurationNS, result.Streams,
	)
	return result, nil
}

// deriveMediaDurationNS calculates the project-visible media span. Container duration
// is measured from the container start, while stream durations are measured from each
// stream's own start. Comparing raw duration values directly loses non-zero stream
// offsets; compare absolute end times, then subtract the project origin.
func deriveMediaDurationNS(containerStartNS int64, hasContainerStart bool, containerDurationNS int64, streams []model.StreamInfo) int64 {
	origin := big.NewInt(containerStartNS)
	var earliestStreamStart *big.Int
	var latestEnd *big.Int

	if containerDurationNS > 0 {
		containerStart := int64(0)
		if hasContainerStart {
			containerStart = containerStartNS
		}
		latestEnd = new(big.Int).Add(big.NewInt(containerStart), big.NewInt(containerDurationNS))
	}

	for _, stream := range streams {
		if stream.CodecType != "video" && stream.CodecType != "audio" {
			continue
		}
		start := big.NewInt(stream.StartTimeNS)
		if !hasContainerStart && (earliestStreamStart == nil || start.Cmp(earliestStreamStart) < 0) {
			earliestStreamStart = new(big.Int).Set(start)
		}
		if stream.DurationNS <= 0 {
			continue
		}
		end := new(big.Int).Add(start, big.NewInt(stream.DurationNS))
		if latestEnd == nil || end.Cmp(latestEnd) > 0 {
			latestEnd = end
		}
	}

	if !hasContainerStart {
		if earliestStreamStart != nil {
			origin = earliestStreamStart
		} else {
			origin.SetInt64(0)
		}
	}
	if latestEnd == nil {
		return 0
	}
	duration := new(big.Int).Sub(latestEnd, origin)
	if duration.Sign() <= 0 || !duration.IsInt64() {
		return 0
	}
	return duration.Int64()
}

func parseRatio(value string) (int64, int64) {
	parts := strings.Split(strings.TrimSpace(value), "/")
	if len(parts) != 2 {
		return 0, 0
	}
	n, errN := strconv.ParseInt(parts[0], 10, 64)
	d, errD := strconv.ParseInt(parts[1], 10, 64)
	if errN != nil || errD != nil || n <= 0 || d <= 0 {
		return 0, 0
	}
	return n, d
}

func parseInt64(value string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	return n
}

// parseDecimalSecondsNS 将十进制秒精确换算成纳秒，避免 float64 舍入误差。
func parseDecimalSecondsNS(value string) int64 {
	value = strings.TrimSpace(value)
	if value == "" || value == "N/A" {
		return 0
	}
	r, ok := new(big.Rat).SetString(value)
	if !ok {
		return 0
	}
	r.Mul(r, big.NewRat(1_000_000_000, 1))
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !n.IsInt64() {
		return 0
	}
	return n.Int64()
}
