package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"DubMan/internal/media"
	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// audioAnalysisHeaderButton exposes source-audio analysis independently of ASR;
// users can inspect source tracks before deciding whether recognition or separation is needed.
func (a *app) audioAnalysisHeaderButton() ui.Element {
	return ui.Button("").
		Label("分析原声").
		OnClick(func() { a.analyzeSourceAudio(false) }).
		Disabled(func() bool { return a.audioAnalysisWorking.Get() }).
		Tooltip("分析项目中的每条原始音轨，不修改原视频或原始音频").
		Style(
			s.PaddingX(8), s.PaddingY(4), s.Radius(7), s.Gap(5),
			s.FontSize(fsMicro), s.FontWeight(s.Medium), s.NoShrink(true),
			s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk),
		).
		Children(func() {
			ui.Text(func() string {
				if a.audioAnalysisWorking.Get() { return "分析中…" }
				return "分析原声"
			}).Style(s.NoWrap(true))
		})
}

// analyzeSourceAudio 是原声分析的核心流程；auto 供「自动分析」串联调用
//（完成后台 自动 开始识别）。
func (a *app) analyzeSourceAudio(auto bool) {
	if a.audioAnalysisWorking.Peek() {
		return
	}
	cur := a.currentPeek()
	if cur.MediaProbeStatus != "ready" || len(cur.Timebase.AudioAssetIDs) == 0 {
		ui.Current().Toast("当前项目没有完成探测的原始音轨")
		return
	}
	assets := make([]model.Asset, 0, len(cur.Timebase.AudioAssetIDs))
	for _, id := range cur.Timebase.AudioAssetIDs {
		if asset, ok := cur.AssetByID(id); ok && asset.Type == model.AssetAudio {
			assets = append(assets, asset)
		}
	}
	if len(assets) == 0 {
		ui.Current().Toast("当前项目没有可分析的音频流")
		return
	}

	if a.audioAnalysisCancel != nil { a.audioAnalysisCancel() }
	ctx, cancel := context.WithCancel(context.Background())
	a.audioAnalysisCancel = cancel
	a.audioAnalysisJob++
	job, projectID, videoPath := a.audioAnalysisJob, cur.ID, cur.VideoPath
	c := ui.Current()
		a.audioAnalysisWorking.Set(true)
	a.audioAnalysisStage.Set("正在准备原始音轨…")

	go func() {
		tempDir, err := a.tempDir("audio-analysis")
		if err != nil {
			postAudioAnalysisError(c, a, job, err)
			return
		}
		defer os.RemoveAll(tempDir)
		results := make(map[string]*model.AudioAnalysis, len(assets))
		for i, asset := range assets {
			if err := ctx.Err(); err != nil {
				postAudioAnalysisError(c, a, job, err)
				return
			}
			c.Post(func() {
				if a.audioAnalysisJob == job {
					a.audioAnalysisStage.Set(fmt.Sprintf("正在分析音轨 %d/%d…", i+1, len(assets)))
				}
			})
			wav := filepath.Join(tempDir, fmt.Sprintf("stream-%d.wav", asset.Stream.Index))
			if _, err := media.ExtractAudioStream(ctx, media.ResolveFFmpegPath(), videoPath, asset.Stream.Index, wav, 0); err != nil {
				postAudioAnalysisError(c, a, job, fmt.Errorf("提取音轨 %d 失败：%w", asset.Stream.Index, err))
				return
			}
			report, err := media.AnalyzeAudioFile(wav)
			if err != nil {
				postAudioAnalysisError(c, a, job, fmt.Errorf("分析音轨 %d 失败：%w", asset.Stream.Index, err))
				return
			}
			results[asset.ID] = modelAudioAnalysis(report, time.Now().UnixNano())
		}
		c.Post(func() {
			if a.audioAnalysisJob != job { return }
			a.updateProjectByID(projectID, func(p *project) {
				for i := range p.Assets {
					if report, ok := results[p.Assets[i].ID]; ok {
						p.Assets[i].Analysis = report
					}
				}
			})
			a.audioAnalysisWorking.Set(false)
			a.audioAnalysisStage.Set("")
			a.audioAnalysisCancel = nil
			ui.Current().Toast(fmt.Sprintf("原声分析完成：已分析 %d 条音轨。活动区间是能量候选，不等同于人声识别。", len(results)))
			if auto {
				a.startRecognition()
			}
		})
	}()
}

func postAudioAnalysisError(c *ui.Context, a *app, job int, err error) {
	c.Post(func() {
		if a.audioAnalysisJob != job { return }
		a.audioAnalysisWorking.Set(false)
		a.audioAnalysisStage.Set("")
		a.audioAnalysisCancel = nil
		if !errors.Is(err, context.Canceled) {
			ui.Current().Toast("原声分析失败：" + err.Error())
		} else {
			ui.Current().Toast("原声分析已取消")
		}
	})
}

func modelAudioAnalysis(report media.AudioAnalysis, analyzedAt int64) *model.AudioAnalysis {
	out := &model.AudioAnalysis{
		AnalyzedAt: analyzedAt, SampleRate: report.SampleRate, Channels: report.Channels,
		SampleFrames: report.SampleFrames, DurationNS: report.DurationNS,
		Peak: report.Peak, RMS: report.RMS, PeakDBFS: report.PeakDBFS, RMSDBFS: report.RMSDBFS,
		NoiseFloorDBFS: report.NoiseFloorDBFS, ClippedRatio: report.ClippedRatio,
		SilenceRatio: report.SilenceRatio, ActivityRatio: report.ActivityRatio,
		Warnings: append([]string(nil), report.Warnings...),
	}
	for _, interval := range report.SilenceIntervals {
		out.SilenceIntervals = append(out.SilenceIntervals, model.AudioInterval{StartNS: interval.StartNS, EndNS: interval.EndNS})
	}
	for _, interval := range report.ActivityIntervals {
		out.ActivityIntervals = append(out.ActivityIntervals, model.AudioInterval{StartNS: interval.StartNS, EndNS: interval.EndNS})
	}
	return out
}


func audioAnalysisStatus(p project) string {
	total := len(p.Timebase.AudioAssetIDs)
	if total == 0 { return "" }
	analyzed := 0
	for _, id := range p.Timebase.AudioAssetIDs {
		if asset, ok := p.AssetByID(id); ok && asset.Analysis != nil {
			analyzed++
		}
	}
	if analyzed == 0 { return "" }
	return fmt.Sprintf("已分析 %d/%d 条音轨", analyzed, total)
}
