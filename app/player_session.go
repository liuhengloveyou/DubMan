package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"DubMan/internal/playback"
	"github.com/egoist/mygo/ui"
)

// computePlaybackIdentity 描述当前视频预览选择。它用于触发音轨切换或媒体源更新，
// 不再生成 muxed preview：视频和每条配音 WAV 由同一个 Player 实例管理。
func (a *app) computePlaybackIdentity() string {
	p := a.currentGet()
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%s|%s|%d|", p.ID, p.VideoPath, a.audioTrackSel.Get(), p.Timeline.Version)
	for _, track := range p.AudioTracks {
		_, statErr := os.Stat(track.File)
		fmt.Fprintf(&b, "track:%s,%s,%t;", track.ID, track.File, statErr == nil)
	}
	for _, asset := range p.Assets {
		fmt.Fprintf(&b, "asset:%s,%s,%d;", asset.ID, asset.Path, asset.Revision)
	}
	return b.String()
}

func videoSourceIdentity(p project) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|", p.VideoPath)
	revisions := make(map[string]int64, len(p.Assets))
	for _, asset := range p.Assets {
		revisions[asset.Path] = asset.Revision
	}
	for _, track := range p.AudioTracks {
		_, statErr := os.Stat(track.File)
		fmt.Fprintf(&b, "%s:%s:%d:%t;", track.ID, track.File, revisions[track.File], statErr == nil)
	}
	return b.String()
}

func audioTrackSources(p project) []playback.AudioTrackSource {
	revisions := make(map[string]int64, len(p.Assets))
	for _, asset := range p.Assets {
		revisions[asset.Path] = asset.Revision
	}
	tracks := make([]playback.AudioTrackSource, 0, len(p.AudioTracks))
	for _, track := range p.AudioTracks {
		if track.ID == "" || track.File == "" {
			continue
		}
		if _, err := os.Stat(track.File); err != nil {
			continue
		}
		tracks = append(tracks, playback.AudioTrackSource{
			ID:       track.ID,
			Path:     track.File,
			Revision: revisions[track.File],
		})
	}
	return tracks
}

// refreshPreview 将当前项目状态同步到唯一视频会话。
// 视频路径变化才重开 Player；配音轨新增、删除、Revision 替换和选择均在原会话内完成。
func (a *app) refreshPreview(identity string) {
	if identity == a.playbackIdentity {
		return
	}
	a.playbackIdentity = identity
	p := a.currentPeek()
	if p.ID == "" || p.VideoPath == "" {
		a.closePlayerForSwitch()
		return
	}
	a.playbackError.Set("")

	tracks := audioTrackSources(p)
	available := make(map[string]bool, len(tracks))
	for _, track := range tracks {
		available[track.ID] = true
	}
	selected := a.audioTrackSel.Peek()
	if selected != "" && selected != audioTrackOriginal && !available[selected] {
		selected = audioTrackOriginal
		a.audioTrackSel.Set(selected)
	}
	sourceIdentity := videoSourceIdentity(p)
	snap := a.playback.Snapshot()
	if snap.Mode == playback.ModeVideo && (snap.State == playback.StatePlaying || snap.State == playback.StatePaused) && a.playerPath == p.VideoPath {
		if a.playerSourceIdentity != sourceIdentity {
			if err := a.playback.UpdateAudioTracks(tracks); err != nil {
				a.playbackError.Set(err.Error())
				ui.Current().Toast("更新配音音轨失败：" + err.Error())
				return
			}
			a.playerSourceIdentity = sourceIdentity
		}
		if err := a.playback.SelectAudioTrack(selected); err != nil {
			a.playbackError.Set(err.Error())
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
		VideoPath:          path,
		StartPaused:        true,
		SelectedAudioTrack: a.audioTrackSel.Peek(),
	}
	source.AudioTracks = audioTrackSources(cur)
	available := make(map[string]bool, len(source.AudioTracks))
	for _, track := range source.AudioTracks {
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
	if wasPlaying {
		if err := a.playback.Resume(); err != nil {
			ui.Current().Toast("恢复视频播放失败：" + err.Error())
		} else {
			a.videoPlaying.Set(true)
		}
	}
	a.resetPlayhead()
}

// closePlayerForSwitch 只释放当前媒体会话，不清理音频素材文件。
func (a *app) closePlayerForSwitch() {
	a.videoPlaying.Set(false)
	if a.playback != nil && a.playback.Snapshot().Mode != playback.ModeNone {
		a.playback.Stop()
	}
	a.player.Set(nil)
	a.playerPath = ""
	a.playerSourceIdentity = ""
}
