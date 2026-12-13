package app

import (
	"context"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"DubMan/internal/audioformat"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/playback/mixer"
	"DubMan/internal/playback/timeline"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
)

// 素材/片段/轨道的 ID 与迁移逻辑（store/migrate_timeline.go）保持一致，
// 这样新生成的数据与迁移出的旧数据能共用同一套时间轴。
func takeAssetID(lineID int) string      { return fmt.Sprintf("take_%d", lineID) }
func takeClipID(lineID int) string       { return fmt.Sprintf("clip_take_%d", lineID) }
func dubTrackID(speakerID string) string { return "track_dub_" + speakerID }

// audioFormatOf 读取 WAV 的音频参数，用于 Asset.Audio。失败时返回 nil（未知格式），
// 不阻塞生成；导出前验证会检查采样率异常。
func audioFormatOf(path string) *model.AudioFormat {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil || d.SampleRate() <= 0 {
		return nil
	}
	ch := d.Channels()
	bits := 16 // 引擎输出为 16-bit PCM
	return &model.AudioFormat{SampleRate: d.SampleRate(), Channels: ch, BitDepth: bits, Codec: "pcm"}
}

// syncTakesToTimeline 把所有 ready 台词同步成 Timeline 里的 Asset + Clip。
// 幂等：按 line ID 定位既有 Asset/Clip，存在就更新，不存在才创建。
// 返回配音时长超过台词时间范围的句子数（时间重叠提示用）。
//
// 设计要点：
//   - 生成结果以独立 Take 素材保存，并登记为可独立引用的 Asset。
//   - 重新生成时（TakeSig 变化、TakePath 被覆盖）更新同一个 Asset 的
//     路径/时长/格式，Clip 保持指向它，不会在时间轴上留下孤立片段。
//   - 首次创建 Clip 时使用 Line.Start；之后保留用户在时间轴上调整的位置。
//   - 配音保留完整真实时长，绝不静默截断到 Line.End。
//   - al 非空时按方案 §7.4 做自动时长对齐并记录派生链；nil 时保持旧行为
//     （原样放置），测试与迁移路径使用。
func syncTakesToTimeline(p *project, al *takeAligner, svc *media.Service) int {
	if len(p.Timeline.Tracks) == 0 {
		p.Timeline = model.Timeline{Version: 1}
		if p.Duration > 0 {
			p.Timeline.DurationNS = model.SecondsToNS(p.Duration)
		}
	}
	if p.Timeline.DurationNS <= 0 && p.Duration > 0 {
		p.Timeline.DurationNS = model.SecondsToNS(p.Duration)
	}
	for i := range p.Lines {
		p.Lines[i].EnsureTargetRange()
	}

	assetIndex := make(map[string]int, len(p.Assets))
	for i, a := range p.Assets {
		assetIndex[a.ID] = i
	}
	trackIndex := map[string]int{}
	for i, tr := range p.Timeline.Tracks {
		trackIndex[tr.ID] = i
	}
	clipIndex := func(tr *model.Track, clipID string) int {
		for i, c := range tr.Clips {
			if c.ID == clipID {
				return i
			}
		}
		return -1
	}

	overlaps := 0
	for _, ln := range p.Lines {
		take, ready := ln.ActiveTake()
		if !ready {
			continue
		}
		durNS := model.SecondsToNS(take.Duration)
		if durNS <= 0 {
			if d, err := probeAudioDuration(take.Path); err == nil {
				durNS = d
			}
		}
		assetID := takeAssetID(ln.ID)
		asset := model.Asset{
			ID: assetID, Type: model.AssetAudio,
			Name: fmt.Sprintf("台词%d", ln.ID), Path: take.Path,
			DurationNS: durNS, Audio: audioFormatOf(take.Path),
		}
		// 派生链（方案 §4.1）：TTS take 由模型按输入签名生成；
		// 它没有源素材（文本合成），只记录模型与参数。
		if al != nil {
			asset.DerivedFrom = &model.Derivation{Model: take.ModelID, Params: take.Signature}
		}
		if idx, ok := assetIndex[assetID]; ok {
			p.Assets[idx] = asset
		} else {
			assetIndex[assetID] = len(p.Assets)
			p.Assets = append(p.Assets, asset)
		}

		// 自动时长对齐（方案 §7.4）：重新生成时总是重新计算，
		// 首次创建与更新共用同一摆放结果。
		placement := alignedPlacement{
			StartNS: model.SecondsToNS(ln.Start), SourceInNS: 0,
			SourceOutNS: durNS, Rate: 1, SourceDurationNS: durNS,
		}
		if al != nil {
			placement = al.applyTake(p, &ln, durNS, false, svc)
		}

		trackID := dubTrackID(ln.SpeakerID)
		ti, ok := trackIndex[trackID]
		if !ok {
			name := ln.SpeakerID
			if sp, found := p.Speaker(ln.SpeakerID); found {
				name = sp.Name
			}
			ti = len(p.Timeline.Tracks)
			trackIndex[trackID] = ti
			p.Timeline.Tracks = append(p.Timeline.Tracks, model.Track{
				// 名称保持简短：左侧标签列宽度有限，长后缀会被截断。
				ID: trackID, Name: name + "·逐句", Type: model.TrackAudio,
				Enabled: false, Volume: 1,
			})
		}
		tr := &p.Timeline.Tracks[ti]
		// 当前 Line 的活动 Take 是生成工作区，不是历史版本；不参与最终混音。
		// 真正可播放/导出的版本由 buildTrackFromTakes 创建独立快照轨道。
		tr.Enabled = false
		clip := model.Clip{
			ID: takeClipID(ln.ID), AssetID: assetID, LineID: fmt.Sprint(ln.ID),
			StartNS:    placement.StartNS,
			SourceInNS: placement.SourceInNS, SourceOutNS: placement.SourceOutNS,
			PlaybackRate: placement.Rate,
			Volume:       1, Enabled: true,
			AlignLevel: placement.Level, OverflowNS: placement.OverflowNS,
		}
		if ci := clipIndex(tr, clip.ID); ci >= 0 {
			// 同步生成结果时：素材范围与对齐参数来自新生成的音频，
			// 但不覆盖用户在时间轴上手动移动过的 StartNS，
			// 也不重置片段的音量/淡入淡出。
			existing := tr.Clips[ci]
			clip.StartNS = existing.StartNS
			clip.Volume = existing.Volume
			clip.FadeInNS = existing.FadeInNS
			clip.FadeOutNS = existing.FadeOutNS
			clip.Enabled = existing.Enabled
			tr.Clips[ci] = clip
		} else {
			tr.Clips = append(tr.Clips, clip)
		}
		// 时间重叠提示：启用对齐时以对齐结论为准——只有真正会压到下一句
		// （L3）才算重叠；L2/L2F 都收在台词区间内，句间留白不会被占用。
		if al != nil {
			if placement.OverflowNS > 0 {
				overlaps++
			}
		} else if ln.End > ln.Start && ln.Start > 0 &&
			model.SecondsToNS(ln.Start)+durNS > model.SecondsToNS(ln.End) {
			overlaps++
		}
	}
	p.Timeline.Version++
	return overlaps
}

// probeAudioDuration 用解码器读音频真实时长。
func probeAudioDuration(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil || d.SampleRate() <= 0 || d.Len() < 0 {
		return 0, fmt.Errorf("无法读取音频时长")
	}
	return model.SamplesToNS(d.Len(), d.SampleRate()), nil
}

// moveTimelineClip 移动配音片段，不修改关联台词的原始识别时间。
// 片段允许移动到视频画面结束之后（方案 §5.9）：越界部分会显示为
// 超出区域，混音输出按内容结束时间覆盖，绝不在编辑层静默钳制。
func moveTimelineClip(p *project, trackID, clipID string, startNS int64) bool {
	if startNS < 0 {
		startNS = 0
	}
	for ti := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[ti]
		if tr.ID != trackID {
			continue
		}
		for ci := range tr.Clips {
			if tr.Clips[ci].ID != clipID {
				continue
			}
			tr.Clips[ci].StartNS = startNS
			p.Timeline.Version++
			return true
		}
	}
	return false
}

// setTimelineClipRange 设置时间轴片段的绝对开始/结束时间，保持素材入点不变。
func setTimelineClipRange(p *project, trackID string, lineID int, startNS, endNS int64) bool {
	if startNS < 0 || endNS <= startNS {
		return false
	}
	lineKey := fmt.Sprint(lineID)
	for ti := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[ti]
		if trackID != "" && tr.ID != trackID {
			continue
		}
		for ci := range tr.Clips {
			cl := &tr.Clips[ci]
			if cl.LineID != lineKey {
				continue
			}
			rate := cl.EffectivePlaybackRate()
			if rate < 0.5 || rate > 2 {
				return false
			}
			sourceDuration := int64(math.Round(float64(endNS-startNS) * rate))
			newOut := cl.SourceInNS + sourceDuration
			for _, asset := range p.Assets {
				if asset.ID == cl.AssetID && asset.DurationNS > 0 && newOut > asset.DurationNS {
					return false
				}
			}
			// 允许片段结束位置越过视频画面时长（方案 §5.9）；
			// 只有素材侧边界是硬限制。
			cl.StartNS = startNS
			cl.SourceOutNS = newOut
			p.Timeline.Version++
			return true
		}
	}
	return false
}

// trimTimelineClip 裁剪素材入点/出点。左侧裁剪同时推进时间轴起点，
// 但不改变台词的原始识别区间。
func trimTimelineClip(p *project, trackID, clipID string, deltaNS int64, left bool) bool {
	for ti := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[ti]
		if tr.ID != trackID {
			continue
		}
		for ci := range tr.Clips {
			cl := &tr.Clips[ci]
			if cl.ID != clipID {
				continue
			}
			rate := cl.EffectivePlaybackRate()
			if rate < 0.5 || rate > 2 {
				return false
			}
			sourceDelta := int64(math.Round(float64(deltaNS) * rate))
			if left {
				newIn := cl.SourceInNS + sourceDelta
				newStart := cl.StartNS + deltaNS
				if newIn < 0 || newIn >= cl.SourceOutNS || newStart < 0 {
					return false
				}
				cl.SourceInNS, cl.StartNS = newIn, newStart
			} else {
				newOut := cl.SourceOutNS + sourceDelta
				if newOut <= cl.SourceInNS {
					return false
				}
				// 允许片段越过视频画面时长（方案 §5.9）；
				// 只有素材侧边界是硬限制。
				for _, asset := range p.Assets {
					if asset.ID == cl.AssetID && asset.DurationNS > 0 && newOut > asset.DurationNS {
						return false
					}
				}
				cl.SourceOutNS = newOut
			}
			p.Timeline.Version++
			return true
		}
	}
	return false
}

// rebuildTimelineVersionAudio 使用与导出相同的 Timeline Compiler 重建所选版本的试听 WAV。
// 编辑只更新临时文件；成功后原子替换，避免播放器读到半成品。
func (a *app) rebuildTimelineVersionAudio(trackID string) {
	if !strings.HasPrefix(trackID, "track_version_") {
		return
	}
	versionID := strings.TrimPrefix(trackID, "track_version_")
	p := a.currentPeek()
	output := ""
	for _, t := range p.AudioTracks {
		if t.ID == versionID {
			output = t.File
			break
		}
	}
	if output == "" {
		return
	}
	var selected model.Track
	found := false
	for _, tr := range p.Timeline.Tracks {
		if tr.ID == trackID {
			selected, found = tr, true
			break
		}
	}
	if !found {
		return
	}
	// 重建目标版本时临时启用该轨；版本是否被选中只影响项目总混音，不影响其独立试听文件。
	selected.Enabled, selected.Muted = true, false
	projectSnapshot := p
	projectSnapshot.Timeline.Tracks = []model.Track{selected}
	version := p.Timeline.Version
	tmp := fmt.Sprintf("%s.timeline-%d.tmp", output, time.Now().UnixNano())
	uiContext := ui.Current()
	go func() {
		provider := &timelineMixProvider{mixer: a.timelineMixer, cache: nil}
		if err := provider.Mix(context.Background(), projectSnapshot, tmp, nil); err != nil {
			_ = os.Remove(tmp)
			uiContext.Post(func() {
				ui.Current().Toast("更新配音预览失败：" + err.Error())
			})
			return
		}
		current, ok := findProject(a.projects.Peek(), projectSnapshot.ID)
		if !ok || current.Timeline.Version != version {
			_ = os.Remove(tmp)
			return
		}
		if runtime.GOOS == "windows" {
			// Windows 不允许 Rename 覆盖已存在的目标文件；先保留旧文件为备份，
			// 新文件替换成功后再删除备份，失败则恢复旧版本。
			backup := fmt.Sprintf("%s.backup-%d", output, time.Now().UnixNano())
			if err := os.Rename(output, backup); err != nil {
				_ = os.Remove(tmp)
				uiContext.Post(func() { ui.Current().Toast("备份旧配音预览失败：" + err.Error()) })
				return
			}
			if err := os.Rename(tmp, output); err != nil {
				_ = os.Rename(backup, output)
				_ = os.Remove(tmp)
				uiContext.Post(func() {
					ui.Current().Toast("替换配音预览失败：" + err.Error())
				})
				return
			}
			_ = os.Remove(backup)
		} else if err := os.Rename(tmp, output); err != nil {
			_ = os.Remove(tmp)
			uiContext.Post(func() {
				ui.Current().Toast("替换配音预览失败：" + err.Error())
			})
			return
		}
		uiContext.Post(func() {
			// 整轨文件已被原地替换：递增素材 Revision，使缓存指纹失效
			//（方案 §10：同大小同时间戳的替换也要能被发现）。
			a.update(func(p *project) {
				for i := range p.Assets {
					if p.Assets[i].Path == output {
						p.Assets[i].Revision++
					}
				}
			})
		})
	}()
}

// mixTimelineTrackSnapshot 用 Timeline Compiler 生成某个配音版本的整轨试听文件。
// 初次生成、时间轴编辑后的重建与最终导出共用同一套 Clip 编译规则。
// universe 是项目全部素材：版本素材只是子集，混音前必须补齐派生链祖先
// （方案 §4.1）。
func mixTimelineTrackSnapshot(mix mixer.Mixer, projectID string, duration float64, assets, universe []model.Asset, track model.Track, output string) error {
	durationNS := model.SecondsToNS(duration)
	if durationNS <= 0 {
		return fmt.Errorf("项目时长无效")
	}
	projectSnapshot := model.Project{
		ID:       projectID,
		Duration: duration,
		Assets:   timeline.ResolveDerivationClosure(assets, universe),
		Timeline: model.Timeline{DurationNS: durationNS, Version: 1, Tracks: []model.Track{track}},
	}
	// 期望时长 = max(节目时长, 内容结束时间)：片段允许越过视频画面结尾，
	// 混音输出必须覆盖它（方案 §3.2/§5.10）。
	expectedNS := durationNS
	if contentEnd := projectSnapshot.Timeline.ContentEndNS(); contentEnd > expectedNS {
		expectedNS = contentEnd
	}
	provider := &timelineMixProvider{mixer: mix, cache: nil}
	if err := provider.Mix(context.Background(), projectSnapshot, output, nil); err != nil {
		return err
	}
	// 不能只凭 FFmpeg 退出码认定整轨完整。重新用解码器读取最终 WAV，
	// 验证它确实覆盖完整内容时长；容差最多一个输出采样点。
	actualNS, err := probeAudioDuration(output)
	if err != nil {
		_ = os.Remove(output)
		return fmt.Errorf("混音文件无法完整解码：%w", err)
	}
	if actualNS <= 0 {
		_ = os.Remove(output)
		return fmt.Errorf("混音文件没有音频帧")
	}
	oneSampleNS := model.SamplesToNS(1, audioformat.Standard().SampleRate)
	diff := actualNS - expectedNS
	if diff < 0 {
		diff = -diff
	}
	if diff > oneSampleNS {
		_ = os.Remove(output)
		return fmt.Errorf("混音时长不完整：期望 %.6fs，实际 %.6fs", model.NStoSeconds(expectedNS), model.NStoSeconds(actualNS))
	}
	return nil
}

// syncTakesToTimeline 是 app 级包装：注入对齐器与媒体服务（方案 §7.4）。
func (a *app) syncTakesToTimeline(p *project) int {
	al := a.aligner
	if al == nil {
		al = newTakeAligner()
		al.bind(func() bool { return a.alignmentSetting() }, func() string { return a.modelID.Peek() })
	}
	return syncTakesToTimeline(p, al, a.media)
}

// alignmentSetting 读取“自动时长对齐”开关；缺省开启，"off" 关闭。
func (a *app) alignmentSetting() bool {
	if a.store == nil {
		return true
	}
	v, err := a.store.GetSetting("auto_align")
	return err != nil || v != "off"
}

// healStaleVersionClips 用当前对齐算法重排版本轨上遗留的溢出片段。
//
// 配音版本轨是生成时的快照：对齐算法升级（例如新增 L2F 强制适配）后，
// 旧项目里按旧算法摆放的 L3 片段仍会互相重叠。这里只重算仍被标记为
// L3 / Overflow 的对白片段（它们本身就是坏的），用户手动调整过的正常
// 片段不动。返回需要重建试听音频的版本轨 ID 列表。
func healStaleVersionClips(p *project, al *takeAligner, svc *media.Service) []string {
	affected := map[string]bool{}
	// 项目里只要还有旧算法留下的对齐记录，所有版本轨都要按当前算法重排一次：
	// 陈旧的是整轨混音结果，而不只是单个片段上的越界标记。重算后记录
	// 升级为当前 Schema，后续打开项目不会反复重建。
	legacy := false
	for _, r := range p.Alignments {
		if r.Schema < model.AlignmentSchema {
			legacy = true
			break
		}
	}
	for ti := range p.Timeline.Tracks {
		tr := &p.Timeline.Tracks[ti]
		if !strings.HasPrefix(tr.ID, "track_version_") {
			continue
		}
		for ci := range tr.Clips {
			cl := &tr.Clips[ci]
			if cl.LineID == "" {
				continue
			}
			lineID, err := strconv.Atoi(cl.LineID)
			if err != nil {
				continue
			}
			src, ok := p.LineByID(lineID)
			if !ok {
				continue
			}
			durNS := cl.SourceOutNS - cl.SourceInNS
			if asset, ok := p.AssetByID(cl.AssetID); ok && asset.DurationNS > 0 {
				durNS = asset.DurationNS
			}
			if durNS <= 0 {
				continue
			}
			// 记录版本已与当前算法一致且描述的就是这条素材 → 无需重排。
			// 否则按片段自身的越界标记判断是否真的需要重排；旧 L2F 会占用
			// 句间停顿，片段结束晚于台词区间结束即视为陈旧。
			record, hasRecord := p.AlignmentFor(lineID)
			described := hasRecord && record.Schema >= model.AlignmentSchema && record.SourceDurationNS == durNS
			if !legacy {
				if described {
					continue
				}
				stale := cl.AlignLevel == model.AlignL3 || cl.OverflowNS > 0
				if !stale && cl.AlignLevel == model.AlignL2F {
					_, targetEnd := lineTargetRange(src)
					stale = cl.EndNS() > targetEnd+model.SecondsToNS(0.005)
				}
				if !stale {
					continue
				}
			}
			ln := src
			pl := al.applyTake(p, &ln, durNS, false, svc)
			cl.StartNS = pl.StartNS
			cl.SourceInNS = pl.SourceInNS
			cl.SourceOutNS = pl.SourceOutNS
			cl.PlaybackRate = pl.Rate
			cl.AlignLevel = pl.Level
			cl.OverflowNS = pl.OverflowNS
			affected[tr.ID] = true
		}
	}
	if len(affected) == 0 {
		return nil
	}
	p.Timeline.Version++
	ids := make([]string, 0, len(affected))
	for id := range affected {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// healOpenProject 在打开项目时自愈旧对齐算法留下的重叠版本轨，
// 并异步重建受影响版本的试听 WAV。
func (a *app) healOpenProject() {
	var healed []string
	a.update(func(p *project) {
		al := a.aligner
		if al == nil {
			al = newTakeAligner()
			al.bind(func() bool { return a.alignmentSetting() }, func() string { return a.modelID.Peek() })
		}
		healed = healStaleVersionClips(p, al, a.media)
	})
	for _, trackID := range healed {
		a.rebuildTimelineVersionAudio(trackID)
	}
}
