package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/model"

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
	p.ActiveDubVersionID = audioVersionTrackID(p, target)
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

// buildTrackFromTakes 把已生成的配音按说话人分别合成音轨，追加到项目。
// 每次生成都为涉及的说话人各出一条音轨；onlySpeaker 非空时只为该说话人出音轨。
// 音轨命名为「说话人x-音色名-N」：音色名是生成时该说话人绑定的声音，N 是
// 同一「说话人-音色」组合下已有音轨数 +1（说话人1-大气女声-1、-2 …）。
// 每次出轨就是一次独立编排，各自保存一份逐句素材快照，后续重新生成不改旧轨。
func (a *app) buildTrackFromTakes(projectID, onlySpeaker string) {
	cur, ok := findProject(a.projects.Peek(), projectID)
	if !ok {
		return
	}
	mix := a.timelineMixer
	if mix == nil {
		ui.Current().Toast("时间轴混音器未初始化")
		return
	}
	c := ui.Current()
	build := func(sp speaker) {
		voiceName := "未命名声音"
		if v, ok := findVoiceIn(a.voices.Peek(), sp.VoiceID); ok {
			voiceName = v.Name
		}
		base := fmt.Sprintf("%s-%s", sp.Name, voiceName)
		seq := 0
		for _, t := range cur.AudioTracks {
			if t.Name == base || strings.HasPrefix(t.Name, base+"-") {
				seq++
			}
		}
		name := fmt.Sprintf("%s-%d", base, seq+1)

		// 只收集这个说话人当前选中的 Take。
		versionLines := make([]line, 0, len(cur.Lines))
		selections := make([]model.DubVersionLine, 0, len(cur.Lines))
		for _, source := range cur.Lines {
			if source.SpeakerID != sp.ID {
				continue
			}
			take, ok := source.ActiveTake()
			if !ok || !fileExists(take.Path) {
				continue
			}
			versionLines = append(versionLines, source)
			selections = append(selections, model.DubVersionLine{
				LineID: source.ID, SpeakerID: source.SpeakerID, Text: source.Text,
				TargetStartNS: source.TargetStartNS, TargetEndNS: source.TargetEndNS, TakeID: take.ID,
			})
		}
		if len(versionLines) == 0 {
			return
		}

		id := fmt.Sprintf("v%d", time.Now().UnixNano())
		file := filepath.Join(a.userData, "tracks", cur.ID, id+".wav")
		go func() {
			versionDir := filepath.Join(a.userData, "takes", cur.ID, "versions", id)
			versionAssets := make([]model.Asset, 0, len(versionLines))
			versionClips := make([]model.Clip, 0, len(versionLines))
			newAligns := make([]model.AlignmentRecord, 0, len(versionLines))
			if err := os.MkdirAll(versionDir, 0o700); err != nil {
				c.Post(func() { ui.Current().Toast("创建版本素材目录失败：" + err.Error()) })
				return
			}
			cleanup := func() { _ = os.RemoveAll(versionDir) }
			for _, ln := range versionLines {
				take, ok := ln.ActiveTake()
				if !ok {
					cleanup()
					return
				}
				data, readErr := os.ReadFile(take.Path)
				if readErr != nil {
					cleanup()
					c.Post(func() { ui.Current().Toast("读取配音素材失败：" + readErr.Error()) })
					return
				}
				dst := filepath.Join(versionDir, fmt.Sprintf("%d-%s.wav", ln.ID, take.ID))
				if writeErr := os.WriteFile(dst, data, 0o600); writeErr != nil {
					cleanup()
					c.Post(func() { ui.Current().Toast("保存版本素材失败：" + writeErr.Error()) })
					return
				}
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
					DerivedFrom: &model.Derivation{SourceAssetID: takeAssetID(ln.ID), Model: take.ModelID, Params: take.Signature},
				})
				placement := a.aligner.applyTake(&cur, &ln, durNS, false, a.media)
				if record, ok := cur.AlignmentFor(ln.ID); ok {
					newAligns = append(newAligns, record)
				}
				versionClips = append(versionClips, model.Clip{
					ID: fmt.Sprintf("clip_%s_%d", id, ln.ID), AssetID: assetID, LineID: fmt.Sprint(ln.ID),
					StartNS: placement.StartNS, SourceInNS: placement.SourceInNS, SourceOutNS: placement.SourceOutNS,
					PlaybackRate: placement.Rate, Volume: 1, Enabled: true,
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
			versionTimeline := model.Timeline{DurationNS: cur.Timeline.DurationNS, Tracks: []model.Track{versionTrack}, Version: 1}
			version := model.DubVersion{ID: id, Name: name, CreatedAt: time.Now().Format(time.RFC3339Nano), Lines: selections, Timeline: versionTimeline}
			c.Post(func() {
				a.update(func(p *project) {
					p.DubVersions = append(p.DubVersions, version)
					p.ActiveDubVersionID = id
					p.AudioTracks = append(p.AudioTracks, model.AudioTrack{ID: id, Name: name, File: file, Created: time.Now().Format("15:04"), SpeakerID: sp.ID})
					p.Assets = append(p.Assets, versionAssets...)
					p.Timeline.Tracks = append(p.Timeline.Tracks, versionTrack)
					for _, record := range newAligns {
						p.SetAlignment(record)
					}
					setSelectedAudioVersion(p, id)
					p.Timeline.Version++
				})
				a.audioTrackSel.Set(id)
			})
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
		versions := make([]model.DubVersion, 0, len(p.DubVersions))
		for _, version := range p.DubVersions {
			if version.ID != id {
				versions = append(versions, version)
			}
		}
		p.DubVersions = versions
		if p.ActiveDubVersionID == id {
			p.ActiveDubVersionID = ""
		}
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
		}
	}
	ui.Current().Toast("已删除音轨 " + removedName + "（可撤销）")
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
