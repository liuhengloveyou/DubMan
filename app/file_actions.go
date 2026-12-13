package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/platform"
	"DubMan/internal/render"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// exportDubVideo 把当前勾选的配音音轨封装进视频：画面不重编码，音轨 AAC。
// 保存路径默认用设置里的「导出位置」，导出完成后在系统里定位该文件。
func (a *app) exportProjectVideo() {
	if a.exportWorking.Peek() {
		return
	}
	cur := a.currentPeek()
	if cur.VideoPath == "" {
		ui.Current().Toast("当前项目没有可导出的视频")
		return
	}
	// 新导出流程：从项目 Timeline 编译混音，预览与成片共用同一份时间轴数据。
	// Timeline 为空的历史项目回退到旧的“勾选整轨”封装流程。
	useTimeline := len(cur.Timeline.Tracks) > 0 && a.renderer != nil
	trackFile := a.selectedTrackFile()
	// Timeline 是唯一编辑事实来源。当前选中的版本已经通过
	// setSelectedAudioVersion 反映在 Track.Enabled/Muted 上；
	// 不得再用旧的整轨 WAV 覆盖逐句 Clip 的移动、裁剪和淡入淡出。
	exportProject := cur
	if !useTimeline && trackFile == "" {
		ui.Current().Toast("先在时间线勾选一条配音音轨，再导出视频")
		return
	}
	if !useTimeline && a.muxer == nil {
		ui.Current().Toast("封装工具未初始化")
		return
	}
	c := ui.Current()
	go func() {
		name := strings.TrimSuffix(cur.Video, filepath.Ext(cur.Video)) + "_配音.mp4"
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "导出配音视频",
			DefaultPath: filepath.Join(expandHome(a.exportDir.Peek()), name),
			Filters:     []mygo.FileFilter{{Name: "视频", Extensions: []string{"mp4", "mov"}}},
		})
		if err != nil || path == "" {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		c.Post(func() {
			a.exportDir.Set(filepath.Dir(path))
			a.exportCancel = cancel
			a.exportRatio.Set(0)
			a.exportWorking.Set(true)
		})
		var muxErr error
		if useTimeline {
			// Render Engine 内部：验证 → Timeline Compiler 混音 → FFmpeg 封装 →
			// 全量解码验证 → 原子替换。
			// 策略用默认「音频优先」（方案 §5.13）：配音超出视频时长时画面
			// 冻结最后一帧，音频完整保留；Render 拒绝任何静默截断。
			muxErr = a.renderer.Render(ctx, render.Config{
				Project:    exportProject,
				OutputPath: path,
			}, func(ratio float64) {
				c.Post(func() { a.exportRatio.Set(ratio) })
			})
		} else {
			muxErr = a.muxer.Mux(ctx, cur.VideoPath, trackFile, path, cur.Duration, func(ratio float64) {
				c.Post(func() { a.exportRatio.Set(ratio) })
			})
		}
		cancel()
		c.Post(func() {
			a.exportWorking.Set(false)
			a.exportCancel = nil
			switch {
			case ctx.Err() != nil:
				_ = os.Remove(path + ".partial.mp4")
				c.Toast("已取消导出")
			case muxErr != nil:
				c.Toast("导出失败：" + muxErr.Error())
			default:
				a.update(func(p *project) { p.Exported, p.ExportPath = true, path })
				c.Toast("导出完成：" + filepath.Base(path))
				revealFile(path)
			}
		})
	}()
}

// revealFile 在系统的文件管理器里定位导出好的文件。
func revealFile(path string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", "-R", path).Start()
	case "windows":
		_ = exec.Command("explorer", "/select,", path).Start()
	}
}

func defaultExportDir() string {
	// 绿色软件：导出默认放在程序数据目录下的「导出」，随整个目录一起带走。
	return filepath.Join(platform.DataDir(), "导出")
}

func expandHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// importVideo 打开文件选择器并创建尚未转写的项目。

func (a *app) importVideo() {
	c := ui.Current()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:       "导入视频",
			ButtonLabel: "导入",
			Multiple:    true,
			Filters: []mygo.FileFilter{{
				Name:       "视频",
				Extensions: []string{"mp4", "mov", "m4v", "mkv", "webm", "avi", "flv", "ts", "mpg", "mpeg", "wmv", "3gp", "mxf"},
				MIMETypes:  []string{"video/*"},
			}},
		})
		if err != nil {
			c.Post(func() { c.Toast("导入失败：" + err.Error()) })
			return
		}
		if len(paths) == 0 {
			return
		}
		c.Post(func() { a.importDroppedFiles(paths) })
	}()
}

func (a *app) addImportedProject(path string) {
	id := a.createImportedProject(path)
	a.openProject(id)
	a.probeImportedProject(id, path)
	ui.Current().Toast("视频已导入，正在分析媒体流信息。")
}

// importDroppedFiles 支持把一个或多个视频直接拖入项目页或工作区。
func (a *app) importDroppedFiles(paths []string) {
	valid := make([]string, 0, len(paths))
	for _, path := range paths {
		if isSupportedVideoPath(path) {
			valid = append(valid, path)
		}
	}
	if len(valid) == 0 {
		ui.Current().Toast("没有找到支持的视频文件")
		return
	}
	// 倒序插入，项目列表仍按用户拖入的顺序排列。
	var firstID string
	for i := len(valid) - 1; i >= 0; i-- {
		id := a.createImportedProject(valid[i])
		a.probeImportedProject(id, valid[i])
		if i == 0 {
			firstID = id
		}
	}
	if firstID != "" {
		a.openProject(firstID)
	}
	ui.Current().Toast(fmt.Sprintf("已导入 %d 个视频，正在分析媒体流信息。", len(valid)))
}

func isSupportedVideoPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".mov", ".m4v", ".mkv", ".webm", ".avi", ".flv", ".ts", ".mpg", ".mpeg", ".wmv", ".3gp", ".mxf":
		return true
	default:
		return false
	}
}

func (a *app) createImportedProject(path string) string {
	id := fmt.Sprintf("p%d", time.Now().UnixNano())
	p := model.ImportedProject(path, id)
	p.MediaProbeStatus = "probing"
	list := append([]project(nil), a.projects.Peek()...)
	list = append([]project{p}, list...)
	a.projects.Set(list)
	a.persist()
	return id
}

func (a *app) probeImportedProject(id, path string) {
	ctx := ui.Current()
	go func() {
		result, err := media.Probe(context.Background(), path, resolveFFprobePath())
		ctx.Post(func() {
			if err != nil {
				a.updateProjectByID(id, func(current *project) {
					current.MediaProbeStatus = "failed"
					current.MediaProbeError = err.Error()
				})
				ctx.Toast("媒体信息探测失败：" + err.Error())
				return
			}
			assets, clock, duration, buildErr := importedMediaAssets(path, result)
			if buildErr != nil {
				a.updateProjectByID(id, func(current *project) {
					current.MediaProbeStatus = "failed"
					current.MediaProbeError = buildErr.Error()
				})
				ctx.Toast("素材导入失败：" + buildErr.Error())
				return
			}
			a.updateProjectByID(id, func(current *project) {
				current.Assets = assets
				current.Container = model.MediaContainer{
					FormatName: result.FormatName, StartTimeNS: result.StartTimeNS,
					DurationNS: result.ContainerDurationNS, FileSize: result.FileSize,
				}
				current.Timebase = clock
				current.Duration = duration
				current.MediaProbeStatus = "ready"
				current.MediaProbeError = ""
				current.Settings.AudioSampleRate = 48000
				for _, asset := range assets {
					if asset.Type == model.AssetVideo && asset.ID == clock.VideoAssetID {
						current.Settings.Width = asset.Stream.Width
						current.Settings.Height = asset.Stream.Height
						current.Settings.FrameRateNum = asset.Stream.FrameRateNum
						current.Settings.FrameRateDen = asset.Stream.FrameRateDen
						break
					}
				}
				if current.Timeline.DurationNS == 0 {
					current.Timeline.DurationNS = result.DurationNS
				}
			})
			ctx.Toast(fmt.Sprintf("媒体探测完成：%d 条视频流、%d 条音频流", countAssetType(assets, model.AssetVideo), countAssetType(assets, model.AssetAudio)))
		})
	}()
}

// resolveFFmpegPath 优先使用显式配置，其次使用随包 FFmpeg，最后回退 PATH。
func resolveFFmpegPath() string {
	if configured := strings.TrimSpace(os.Getenv("DubMan_FFMPEG_PATH")); configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() { return configured }
	}
	if dir := platform.ResolveFFmpegDir(); dir != "" {
		path := filepath.Join(dir, platform.FFmpegName())
		if info, err := os.Stat(path); err == nil && !info.IsDir() { return path }
	}
	path, _ := exec.LookPath("ffmpeg")
	return path
}

// resolveFFprobePath 优先使用显式配置，其次使用与内置 ffmpeg 同目录的 ffprobe，
// 最后回退 PATH。ffprobe 缺失时由 Probe 返回可操作的错误，不猜测媒体参数。
func resolveFFprobePath() string {
	if configured := strings.TrimSpace(os.Getenv("DubMan_FFPROBE_PATH")); configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() {
			return configured
		}
	}
	if dir := platform.ResolveFFmpegDir(); dir != "" {
		name := "ffprobe"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	path, _ := exec.LookPath("ffprobe")
	return path
}

// importedMediaAssets 为容器中的每条视频/音频流建立独立 Asset。
// 多条流共享原始文件路径，通过 Stream.Index 精确区分，不复制或改写源文件。
func importedMediaAssets(path string, probe media.ProbeResult) ([]model.Asset, model.MediaTimebase, float64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, model.MediaTimebase{}, 0, fmt.Errorf("读取源素材信息失败：%w", err)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, model.MediaTimebase{}, 0, fmt.Errorf("解析源素材路径失败：%w", err)
	}
	absolute = filepath.Clean(absolute)
	originNS := probe.StartTimeNS
	if !probe.HasStartTime {
		first := true
		for _, stream := range probe.Streams {
			if stream.CodecType != "video" && stream.CodecType != "audio" {
				continue
			}
			if first || stream.StartTimeNS < originNS {
				originNS, first = stream.StartTimeNS, false
			}
		}
	}
	clock := model.MediaTimebase{Unit: "ns", OriginNS: originNS, AudioAssetIDs: []string{}}
	assets := make([]model.Asset, 0, len(probe.Streams))
	created := time.Now().UnixNano()
	for _, stream := range probe.Streams {
		var assetType model.AssetType
		switch stream.CodecType {
		case "video":
			assetType = model.AssetVideo
		case "audio":
			assetType = model.AssetAudio
		default:
			continue
		}
		identity := fmt.Sprintf("%s|%s|%d|%d|%d", absolute, assetType, stream.Index, info.Size(), info.ModTime().UnixNano())
		sum := sha256.Sum256([]byte(identity))
		asset := model.Asset{
			ID: "asset_" + hex.EncodeToString(sum[:12]), Type: assetType,
			Name: filepath.Base(path), Path: absolute, DurationNS: stream.DurationNS,
			Stream: stream, FileSize: info.Size(), ModTimeNS: info.ModTime().UnixNano(),
			Revision: info.ModTime().UnixNano(), CreatedAt: created,
		}
		if assetType == model.AssetAudio {
			asset.Audio = &model.AudioFormat{SampleRate: stream.SampleRate, Channels: stream.Channels, BitDepth: stream.BitDepth, Codec: stream.Codec}
			clock.AudioAssetIDs = append(clock.AudioAssetIDs, asset.ID)
		} else if clock.VideoAssetID == "" || stream.Default {
			clock.VideoAssetID = asset.ID
		}
		assets = append(assets, asset)
	}
	if clock.VideoAssetID == "" {
		return nil, model.MediaTimebase{}, 0, fmt.Errorf("导入文件没有视频流")
	}
	durationNS := probe.DurationNS
	if durationNS <= 0 {
		for _, asset := range assets {
			if asset.DurationNS > durationNS {
				durationNS = asset.DurationNS
			}
		}
	}
	return assets, clock, model.NStoSeconds(durationNS), nil
}

// updateProjectByID 在异步导入回调中按项目 ID 更新，避免用户切换项目后
// 把迟到的探测结果写入另一个当前项目。
func (a *app) updateProjectByID(id string, fn func(*project)) {
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID != id {
			continue
		}
		fn(&list[i])
		list[i].Updated = "刚刚"
		a.projects.Set(list)
		a.persist()
		return
	}
}

func countAssetType(assets []model.Asset, assetType model.AssetType) int {
	count := 0
	for _, asset := range assets {
		if asset.Type == assetType {
			count++
		}
	}
	return count
}

// mediaProbeSummary turns the persisted import/probe state into a stable, user-visible
// summary. A transient toast is not enough: users may reopen a project long after import.
func mediaProbeSummary(p project) string {
	switch p.MediaProbeStatus {
	case "probing":
		return "媒体信息分析中"
	case "failed":
		if p.MediaProbeError != "" {
			return "媒体探测失败：" + p.MediaProbeError
		}
		return "媒体探测失败"
	case "ready":
		return fmt.Sprintf("%d 条视频流 · %d 条音频流",
			countAssetType(p.Assets, model.AssetVideo), countAssetType(p.Assets, model.AssetAudio))
	default:
		if len(p.Assets) > 0 {
			return "媒体素材已就绪"
		}
		return "媒体信息待分析"
	}
}

// ---------- 视图 ----------

var (
	fill = s.Of(s.Width(s.Fill), s.Height(s.Fill))
)
