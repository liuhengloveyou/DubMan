package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"DubMan/internal/playback"
	mediaPlayer "DubMan/player"

	"github.com/egoist/mygo/ui"
)

// computePreviewIdentity 描述当前视频预览选择。它用于触发音轨切换或媒体源更新，
// 不再生成 muxed preview：视频和每条配音 WAV 由同一个 Player 实例管理。
func (a *app) computePreviewIdentity() string {
	p := a.currentGet()
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s|%d|", p.ID, p.VideoPath, a.audioTrackSel.Get(), p.Timeline.Version)
	for _, track := range p.AudioTracks {
		fmt.Fprintf(&b, "track:%s,%s;", track.ID, track.File)
	}
	for _, asset := range p.Assets {
		fmt.Fprintf(&b, "asset:%s,%s,%d;", asset.ID, asset.Path, asset.Revision)
	}
	return b.String()
}

func videoSourceIdentity(p project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d|", p.VideoPath, p.Timeline.Version)
	for _, track := range p.AudioTracks {
		fmt.Fprintf(&b, "%s:%s;", track.ID, track.File)
	}
	return b.String()
}

// refreshPreview 只在媒体源/音轨素材集合变化时重开媒体。
// 单纯切换原声或配音版本时只切换 libmpv 音轨，不重开视频。
func (a *app) refreshPreview(identity string) {
	if identity == a.previewIdentity {
		return
	}
	a.previewIdentity = identity
	p := a.currentPeek()
	if p.ID == "" || p.VideoPath == "" {
		a.closePlayerForSwitch()
		return
	}
	a.previewBuilding.Set(false)
	a.previewError.Set("")

	sourceIdentity := videoSourceIdentity(p)
	snap := a.playback.Snapshot()
	if snap.Mode == playback.ModeVideo && (snap.State == playback.StatePlaying || snap.State == playback.StatePaused) && a.playerPath == p.VideoPath && a.playerSourceIdentity == sourceIdentity {
		if err := a.playback.SelectAudioTrack(a.audioTrackSel.Peek()); err != nil {
			a.previewError.Set(err.Error())
			ui.Current().Toast("切换音轨失败：" + err.Error())
		}
		return
	}
	a.openVideoSource(p.VideoPath, true)
}

// openVideoSource 在一个 Player 会话中打开原视频并挂载所有可用配音版本。
// 首帧暂停打开，位置与播放状态由 Controller 恢复，避免打开时自动抢播。
func (a *app) openVideoSource(path string, preserve bool) {
	if path == "" || a.playback == nil {
		return
	}
	var position time.Duration
	wasPlaying := false
	if preserve {
		snap := a.playback.Snapshot()
		wasPlaying = snap.Mode == playback.ModeVideo && snap.State == playback.StatePlaying
		position = time.Duration(snap.PositionNS)
		if p := a.player.Peek(); p != nil {
			position = p.Snapshot().Position
		}
	}

	a.closeAudioPlayer()
	a.closePlayerForSwitch()

	cur := a.currentPeek()
	source := playback.Source{
		VideoPath: path,
		StartPaused: true,
		SelectedAudioTrack: a.audioTrackSel.Peek(),
	}
	available := make(map[string]bool, len(cur.AudioTracks))
	for _, track := range cur.AudioTracks {
		if track.ID == "" || track.File == "" {
			continue
		}
		source.AudioTracks = append(source.AudioTracks, playback.AudioTrackSource{ID: track.ID, Path: track.File})
		available[track.ID] = true
	}
	if source.SelectedAudioTrack != "" && source.SelectedAudioTrack != audioTrackOriginal && !available[source.SelectedAudioTrack] {
		ui.Current().Toast("所选配音文件不存在，已切回原声")
		source.SelectedAudioTrack = audioTrackOriginal
		a.audioTrackSel.Set(audioTrackOriginal)
	}

	if err := a.playback.PlayVideo(context.Background(), source, int64(position)); err != nil {
		ui.Current().Toast("无法打开预览视频：" + err.Error())
		a.playerPath = ""
		a.playerSourceIdentity = ""
		return
	}
	a.player.Set(a.playback.ActiveMediaPlayer())
	a.playerPath = path
	a.playerSourceIdentity = videoSourceIdentity(cur)
	a.previewPath.Set("")
	if wasPlaying {
		if err := a.playback.Resume(); err != nil {
			ui.Current().Toast("恢复视频播放失败：" + err.Error())
		}
	}
	a.resetPlayhead()
}

// closePlayerForSwitch 只释放当前媒体会话，不清理音频素材文件。
func (a *app) closePlayerForSwitch() {
	if a.playback != nil && a.playback.Snapshot().Mode != playback.ModeNone {
		a.playback.Stop()
	}
	a.player.Set(nil)
	a.playerPath = ""
	a.playerSourceIdentity = ""
}

// cancelPreviewBuild 兼容尚未移除的旧预览构建任务。
func (a *app) cancelPreviewBuild() {
	if a.previewCancel != nil {
		a.previewCancel()
		a.previewCancel = nil
	}
	a.previewJob++
	a.previewIdentity = ""
	a.previewBuilding.Set(false)
}

// Keep this compile-time assertion close to the app integration boundary.
var _ = (*mediaPlayer.Player)(nil)
