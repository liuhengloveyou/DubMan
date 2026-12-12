package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/model"
	"DubMan/internal/playback"

	"github.com/egoist/mygo/ui"
)

// 多音轨：每次生成完成，都会把当时的配音合成一条新的音轨版本，保留下来。
// 播放视频时可以选「原声」或任何一条配音音轨；不需要的版本可以删除。

const audioTrackOriginal = "original"

type audioTrack struct {
	ID    string // original 或 model.AudioTrack.ID
	Name  string
	Model *model.AudioTrack
}

// audioTrackPillsGet 返回当前项目的配音音轨（不含原声——原声就是上面的台词行），
// 用被追踪的读取，供 ui.For 的数据源使用。
func (a *app) audioTrackPillsGet() []audioTrack {
	tracks := []audioTrack{}
	for i := range a.currentGet().AudioTracks {
		tracks = append(tracks, audioTrack{
			ID:    a.currentGet().AudioTracks[i].ID,
			Name:  a.currentGet().AudioTracks[i].Name,
			Model: &a.currentGet().AudioTracks[i],
		})
	}
	return tracks
}

// toggleAudioTrack 勾选/取消勾选一条配音音轨：再点一次已选中的就取消，回到原声。
// audioVersionTrackID 将新式逐句版本轨道和旧项目迁移的整轨映射回 AudioTrack.ID。
func audioVersionTrackID(p *project, trackID string) string {
	for _, at := range p.AudioTracks {
		if trackID == "track_version_"+at.ID || trackID == "track_"+at.ID {
			return at.ID
		}
	}
	return ""
}

// selectionTrackID 把播放音轨选择键解析成 Timeline 轨道 ID。
// 已保存版本用 AudioTrack.ID（对应 track_version_<id> / track_<id>），
// 其余音频轨直接以轨道 ID 作为选择键；原声返回空。
func selectionTrackID(p *project, key string) string {
	if key == audioTrackOriginal {
		return ""
	}
	for i := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[i]
		if tr.Type == model.TrackVideo || tr.ID == "track_video" {
			continue
		}
		if tr.ID == key || tr.ID == "track_version_"+key || tr.ID == "track_"+key {
			return tr.ID
		}
	}
	return ""
}

// playbackTrackKey 返回一条轨道的选择键：版本轨返回 AudioTrack.ID，
// 普通音频轨返回轨道 ID，视频轨返回空（没有声音可选）。
func playbackTrackKey(p *project, trackID string) string {
	for i := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[i]
		if tr.ID != trackID {
			continue
		}
		if tr.Type == model.TrackVideo || tr.ID == "track_video" {
			return ""
		}
		if id := audioVersionTrackID(p, trackID); id != "" {
			return id
		}
		return trackID
	}
	return ""
}

// normalizeAudioVersionTracks 修复旧版本已迁移项目中「逐句工作轨 + 旧整轨」同时启用的问题。
// 保留当前第一个启用的版本；若有整轨版本，则逐句工作轨不再参与最终混音。
func normalizeAudioVersionTracks(p *project) bool {
	if len(p.AudioTracks) == 0 {
		return false
	}
	selected := audioTrackOriginal
	for _, tr := range p.Timeline.Tracks {
		if !tr.Enabled {
			continue
		}
		if id := audioVersionTrackID(p, tr.ID); id != "" {
			selected = id
			break
		}
	}
	changed := false
	for i := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[i]
		if strings.HasPrefix(tr.ID, "track_dub_") && (tr.Enabled || !tr.Muted) {
			tr.Enabled, tr.Muted = false, true
			changed = true
		}
	}
	before := append([]model.Track(nil), p.Timeline.Tracks...)
	setSelectedAudioVersion(p, selected)
	for i := range p.Timeline.Tracks {
		if p.Timeline.Tracks[i].Enabled != before[i].Enabled || p.Timeline.Tracks[i].Muted != before[i].Muted {
			changed = true
		}
	}
	return changed
}

// setSelectedAudioVersion 把选择唯一地写到 Timeline Track 的 Enabled/Muted 上。
// 除视频轨与伴奏/人声分离层轨外，所有音频轨都是互斥的播放选项：
// 只有选中轨启用，其余音频轨禁用并静音；「原声」则全部禁用。
// 层轨（track_stem_*）是混音层，不参与单选，保留自身状态与配音一起混音。
func setSelectedAudioVersion(p *project, selected string) {
	target := selectionTrackID(p, selected)
	for i := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[i]
		if tr.Type == model.TrackVideo || tr.ID == "track_video" || strings.HasPrefix(tr.ID, "track_stem_") {
			continue
		}
		active := target != "" && tr.ID == target
		tr.Enabled = active
		tr.Muted = !active
	}
}

// selectAudioTrack 明确选择一条播放版本。原声也是一个真实可选项。
// 选择状态同时写入 Timeline，保证后续预览和导出使用同一份项目状态。
func (a *app) selectAudioTrack(id string) {
	cur := a.currentPeek()
	if id != audioTrackOriginal && selectionTrackID(&cur, id) == "" {
		// 静默忽略会让用户以为勾选失效。给出可诊断的提示。
		ui.Current().Toast("这条音轨在时间轴上找不到对应轨道，无法播放")
		return
	}
	a.update(func(p *project) {
		setSelectedAudioVersion(p, id)
		p.Timeline.Version++
	})
	a.audioTrackSel.Set(id)
	a.syncDubPlayback(a.positionPeek())
}

// toggleAudioTrack 保留片段点击时“再次点击取消选择”的交互。
func (a *app) toggleAudioTrack(id string) {
	if a.audioTrackSel.Peek() == id {
		a.selectAudioTrack(audioTrackOriginal)
		return
	}
	a.selectAudioTrack(id)
}

// selectedTrackFile 返回选中音轨的 WAV 路径；原声或文件缺失时返回空。
func (a *app) selectedTrackFile() string {
	id := a.audioTrackSel.Peek()
	if id == audioTrackOriginal {
		return ""
	}
	for _, t := range a.currentPeek().AudioTracks {
		if t.ID != id {
			continue
		}
		if _, err := os.Stat(t.File); err != nil {
			return ""
		}
		return t.File
	}
	return ""
}

// buildTrackFromTakes 把已生成的配音按角色合成音轨，追加到项目。
// 每次生成都产生新版本；onlySpeaker 非空时只为该角色出音轨。
// 音轨命名为「说话人x-[声音名]」，声音名是生成时该角色绑定的声音。
func (a *app) buildTrackFromTakes(projectID, onlySpeaker string) {
	cur, ok := findProject(a.projects.Peek(), projectID)
	if !ok {
		return
	}
	voices := a.voices.Peek()
	mix := a.timelineMixer
	if mix == nil {
		ui.Current().Toast("时间轴混音器未初始化")
		return
	}
	build := func(sp speaker) {
		voiceName := "未命名声音"
		if v, ok := findVoiceIn(voices, sp.VoiceID); ok {
			voiceName = v.Name
		}
		// 同一个声音可以配不同模型反复生成，名字带序号区分先后：
		// 说话人1-[大气女声]-1、说话人1-[大气女声]-2 …
		base := fmt.Sprintf("%s-[%s]", sp.Name, voiceName)
		seq := 0
		for _, t := range cur.AudioTracks {
			if t.Name == base || strings.HasPrefix(t.Name, base+"-") {
				seq++
			}
		}
		name := fmt.Sprintf("%s-%d", base, seq+1)
		id := fmt.Sprintf("t%d", time.Now().UnixNano())
		file := filepath.Join(a.userData, "tracks", cur.ID, id+".wav")
		// 每个配音版本保存一份逐句素材快照，后续重新生成不会改变旧版本。
		versionLines := make([]line, 0, len(cur.Lines))
		for _, ln := range cur.Lines {
			if ln.Status == takeReady && ln.TakePath != "" && ln.SpeakerID == sp.ID {
				versionLines = append(versionLines, ln)
			}
		}
		if len(versionLines) == 0 {
			ui.Current().Toast("没有可保存到该版本的逐句配音")
			return
		}
		c := ui.Current()
		go func() {
			versionDir := filepath.Join(a.userData, "takes", cur.ID, "versions", id)
			versionAssets := make([]model.Asset, 0, len(versionLines))
			versionClips := make([]model.Clip, 0, len(versionLines))
			// 对齐记录可能在此协程内新算（take 未同步过时）；落库到真实项目。
			alignBase := len(cur.Alignments)
			if err := os.MkdirAll(versionDir, 0o700); err != nil {
				c.Post(func() { ui.Current().Toast("创建版本素材目录失败：" + err.Error()) })
				return
			}
			// 失败时连目录一起清掉：只删文件会留下一堆空版本目录，
			// 下次排查时既看不出失败点，也会持续堆积。
			cleanup := func() { _ = os.RemoveAll(versionDir) }
			for _, ln := range versionLines {
				data, readErr := os.ReadFile(ln.TakePath)
				if readErr != nil {
					cleanup()
					c.Post(func() { ui.Current().Toast("读取配音素材失败：" + readErr.Error()) })
					return
				}
				dst := filepath.Join(versionDir, fmt.Sprintf("%d.wav", ln.ID))
				if writeErr := os.WriteFile(dst, data, 0o600); writeErr != nil {
					cleanup()
					c.Post(func() { ui.Current().Toast("保存版本素材失败：" + writeErr.Error()) })
					return
				}
				// 不能信任 TTS/VC 返回的 TakeDuration 作为裁剪依据：它可能是
				// 估算值或经过四舍五入。以落盘音频解码器报告的真实帧数为准，
				// 否则 SourceOutNS 偏短会在混音时静默截掉句尾。
				durNS, durationErr := probeAudioDuration(dst)
				if durationErr != nil || durNS <= 0 {
					if durationErr == nil {
						durationErr = fmt.Errorf("音频时长为 0")
					}
					cleanup()
					c.Post(func() {
						ui.Current().Toast(fmt.Sprintf("无法读取台词 %d 的真实音频时长：%v", ln.ID, durationErr))
					})
					return
				}
				assetID := fmt.Sprintf("asset_%s_%d", id, ln.ID)
				versionAssets = append(versionAssets, model.Asset{
					ID: assetID, Type: model.AssetAudio, Name: fmt.Sprintf("%s·台词%d", name, ln.ID),
					Path: dst, DurationNS: durNS, Audio: audioFormatOf(dst),
					// 派生链（方案 §4.1）：版本素材由对应台词的 take 派生。
					DerivedFrom: &model.Derivation{
						SourceAssetID: takeAssetID(ln.ID),
						Model:         a.aligner.model(),
						Params:        ln.TakeSig,
					},
				})
				// 版本快照复用工作轨的对齐结果（方案 §7.4）：
				// 同一素材、同一目标区间不应得到不同摆放。
				placement := a.aligner.applyTake(&cur, &ln, durNS, true, a.media)
				versionClips = append(versionClips, model.Clip{
					ID: fmt.Sprintf("clip_%s_%d", id, ln.ID), AssetID: assetID, LineID: fmt.Sprint(ln.ID),
					StartNS:    placement.StartNS,
					SourceInNS: placement.SourceInNS, SourceOutNS: placement.SourceOutNS,
					PlaybackRate: placement.Rate,
					Volume:       1, Enabled: true,
					AlignLevel: placement.Level, OverflowNS: placement.OverflowNS,
				})
			}
			versionTrack := model.Track{ID: "track_version_" + id, Name: name, Type: model.TrackAudio, Enabled: true, Volume: 1, Clips: versionClips}
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				cleanup()
				c.Post(func() { ui.Current().Toast("创建配音版本目录失败：" + err.Error()) })
				return
			}
			if err := mixTimelineTrackSnapshot(mix, cur.ID, cur.Duration, versionAssets, cur.Assets, versionTrack, file); err != nil {
				_ = os.Remove(file)
				cleanup()
				c.Post(func() { ui.Current().Toast("配音音轨合成失败：" + err.Error()) })
				return
			}
			c.Post(func() {
				newAligns := append([]model.AlignmentRecord(nil), cur.Alignments[alignBase:]...)
				a.update(func(p *project) {
					p.AudioTracks = append(p.AudioTracks, model.AudioTrack{ID: id, Name: name, File: file, Created: time.Now().Format("15:04"), SpeakerID: sp.ID})
					p.Assets = append(p.Assets, versionAssets...)
					p.Timeline.Tracks = append(p.Timeline.Tracks, versionTrack)
					for _, r := range newAligns {
						p.SetAlignment(r)
					}
					setSelectedAudioVersion(p, id)
					p.Timeline.Version++
				})
			})
			c.Post(func() { a.audioTrackSel.Set(id); a.syncDubPlayback(a.positionPeek()) })
		}()
	}
	for _, sp := range cur.Speakers {
		if onlySpeaker != "" && sp.ID != onlySpeaker {
			continue
		}
		build(sp)
	}
}

// deleteAudioTrack 删除一条配音音轨（方案 §9.5：墓碑式删除）。
// 先解除引用并写墓碑，物理清理延迟到命令被历史栈淘汰或应用关闭时，
// 且清理前复核引用关系——这样撤销删除能完整恢复引用与文件。
func (a *app) deleteAudioTrack(id string) {
	var removedName string
	var tombstones []string
	ok := a.updateTracked("删除配音版本", func(p *project) []string {
		removed := model.AudioTrack{}
		removedAssets := []model.Asset{}
		fileReferenced := false
		found := false
		// 项目结构体是浅拷贝进 updateTracked 的，切片与仍在后台运行的
		// 任务共享底层数组。删除必须写进新切片，不能原地 append/过滤，
		// 否则正在进行的预览重建会读到半新半旧的素材表。
		audioTracks := make([]model.AudioTrack, 0, len(p.AudioTracks))
		for _, t := range p.AudioTracks {
			if !found && t.ID == id {
				removed = t
				found = true
				continue
			}
			audioTracks = append(audioTracks, t)
		}
		if !found {
			return nil
		}
		p.AudioTracks = audioTracks
		legacyTrackID, versionTrackID := "track_"+id, "track_version_"+id
		tracks := make([]model.Track, 0, len(p.Timeline.Tracks))
		for _, tr := range p.Timeline.Tracks {
			if tr.ID == legacyTrackID || tr.ID == versionTrackID {
				p.Timeline.Version++
				continue
			}
			tracks = append(tracks, tr)
		}
		p.Timeline.Tracks = tracks
		referenced := make(map[string]bool)
		for _, tr := range p.Timeline.Tracks {
			for _, cl := range tr.Clips {
				referenced[cl.AssetID] = true
			}
		}
		kept := make([]model.Asset, 0, len(p.Assets))
		for _, asset := range p.Assets {
			owned := strings.HasPrefix(asset.ID, "asset_"+id+"_") || asset.ID == "track_asset_"+id
			if owned && !referenced[asset.ID] {
				removedAssets = append(removedAssets, asset)
				continue
			}
			if asset.Path == removed.File {
				fileReferenced = true
			}
			kept = append(kept, asset)
		}
		p.Assets = kept
		// 仍被其他素材共享的整轨文件不算墓碑；无引用的才记录。
		paths := make(map[string]bool)
		if removed.File != "" && !fileReferenced {
			paths[removed.File] = true
		}
		for _, asset := range removedAssets {
			if asset.Path != "" {
				paths[asset.Path] = true
			}
		}
		for path := range paths {
			tombstones = append(tombstones, path)
		}
		removedName = removed.Name
		return tombstones
	})
	if !ok {
		return
	}
	// 选中的可能是版本 ID，也可能是版本轨的轨道 ID；两者都要回退到原声。
	if sel := a.audioTrackSel.Peek(); sel != audioTrackOriginal {
		cur := a.currentPeek()
		if selectionTrackID(&cur, sel) == "" {
			a.audioTrackSel.Set(audioTrackOriginal)
			a.syncDubPlayback(a.positionPeek())
		}
	}
	ui.Current().Toast("已删除 " + removedName + "（可撤销）")
}

// deleteTimelineTrack 删除一条没有对应已保存版本的音频轨（逐句工作轨、
// 分离层轨、BGM 等）。与版本删除共用墓碑式可撤销流程：先解除引用、
// 记录独占素材路径为墓碑，物理清理延迟到命令淘汰或应用关闭。
func (a *app) deleteTimelineTrack(trackID string) {
	cur := a.currentPeek()
	key := playbackTrackKey(&cur, trackID)
	if key == "" {
		return // 视频轨不可删
	}
	if key != trackID {
		a.deleteAudioTrack(key) // 已保存版本走完整版本删除流程
		return
	}
	var removedName string
	ok := a.updateTracked("删除音轨", func(p *project) []string {
		idx := -1
		for i := range p.Timeline.Tracks {
			if p.Timeline.Tracks[i].ID == trackID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil
		}
		removed := p.Timeline.Tracks[idx]
		removedName = removed.Name
		// 与版本删除一样写进新切片：项目是浅拷贝，原地删除会污染后台任务
		// 仍在读取的同一块底层数组。
		tracks := make([]model.Track, 0, len(p.Timeline.Tracks))
		for i, tr := range p.Timeline.Tracks {
			if i != idx {
				tracks = append(tracks, tr)
			}
		}
		p.Timeline.Tracks = tracks
		// 仅清理被删除轨独占的素材；仍被其他 Clip 引用的必须保留。
		remainingRefs := make(map[string]bool)
		for _, tr := range p.Timeline.Tracks {
			for _, cl := range tr.Clips {
				remainingRefs[cl.AssetID] = true
			}
		}
		owned := make(map[string]bool)
		for _, cl := range removed.Clips {
			if !remainingRefs[cl.AssetID] {
				owned[cl.AssetID] = true
			}
		}
		tombstones := []string{}
		kept := make([]model.Asset, 0, len(p.Assets))
		for _, as := range p.Assets {
			if owned[as.ID] {
				if as.Path != "" {
					tombstones = append(tombstones, as.Path)
				}
				continue
			}
			kept = append(kept, as)
		}
		p.Assets = kept
		if sel := a.audioTrackSel.Peek(); sel == trackID || selectionTrackID(p, sel) == "" {
			setSelectedAudioVersion(p, audioTrackOriginal)
		}
		p.Timeline.Version++
		return tombstones
	})
	if !ok {
		return
	}
	if sel := a.audioTrackSel.Peek(); sel != audioTrackOriginal {
		cur := a.currentPeek()
		if selectionTrackID(&cur, sel) == "" {
			a.audioTrackSel.Set(audioTrackOriginal)
			a.syncDubPlayback(a.positionPeek())
		}
	}
	ui.Current().Toast("已删除音轨 " + removedName + "（可撤销）")
}

// syncDubPlayback 保留为调用点兼容入口，但不再驱动任何音频时钟。
// 统一播放后视频与配音处于同一个 muxed preview 媒体会话：不需要静音原声、
// 不需要 Seek 纠偏，也不允许用 UI 位置信号改变播放速率（方案 §11/§12）。
// 它只负责确保没有遗留的独立时间轴音频会话在后台出声。
func (a *app) syncDubPlayback(_ float64) {
	a.stopDubPlayer()
}

// positionPeek 读取当前播放位置，不做被追踪的信号读取（事件回调里用）。
func (a *app) positionPeek() float64 {
	if p := a.player.Peek(); p != nil {
		return p.Snapshot().Position.Seconds()
	}
	return a.playhead.Peek()
}

// tempDir 在数据目录的 runtime 子目录里建临时目录：
// 绿色软件，临时文件也不出数据目录。调用方负责用完删除。
func (a *app) tempDir(prefix string) (string, error) {
	dir := filepath.Join(a.userData, "runtime", prefix+"-"+time.Now().Format("150405.000000000"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// stopDubPlayer 停止视频跟随的配音会话。统一由 Controller 管理，
// 不再单独持有播放器实例。
func (a *app) stopDubPlayer() {
	if a.playback != nil && a.playback.Snapshot().Mode == playback.ModeTimeline {
		a.playback.Stop()
	}
}
