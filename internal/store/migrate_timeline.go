package store

import (
	"errors"
	"fmt"
	"os"

	"DubMan/internal/model"

	"github.com/egoist/mygo/audio"
)

// errDurationUnavailable 表示素材文件不存在或无法读出时长。
var errDurationUnavailable = errors.New("素材时长不可用")

// resolveDurationNS 用音频解码器读出文件的真实时长（纳秒）。
// 迁移必须用真实时长，而不是拿 line.End-line.Start 顶替——生成的语音
// 长度和台词时长通常不一致。
func resolveDurationNS(path string) (int64, error) {
	if path == "" {
		return 0, errDurationUnavailable
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() == 0 {
		return 0, errDurationUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, errDurationUnavailable
	}
	defer f.Close()
	d, _, err := audio.NewDecoder(f)
	if err != nil {
		return 0, errDurationUnavailable
	}
	frames := d.Len()
	if frames < 0 || d.SampleRate() <= 0 {
		return 0, errDurationUnavailable
	}
	return model.SamplesToNS(frames, d.SampleRate()), nil
}

// MigrateProject 把旧项目的 Line.TakePath / AudioTracks / 视频字段迁移成
// 统一的 Assets + Timeline。它是幂等的：已有 Timeline 的项目原样返回。
//
// 规则：
//   - 原视频 → 一个 video Asset + 视频轨一个从 0 开始的 Clip。
//   - 已生成的台词（TakeReady 且 TakePath 非空）→ 一个 audio Asset +
//     对应说话人配音轨上一个 Clip，时长取文件真实时长。
//   - 旧的每条 AudioTrack → 一个 audio Asset + 一条独立音轨，
//     文件保留不重新生成。
//
// resolve 用于读取素材真实时长，测试时可注入假实现；传入 nil 时用解码器。
// 返回迁移出的素材数与是否发生了迁移。
func MigrateProject(p *model.Project, resolve func(string) (int64, error)) (bool, error) {
	if len(p.Timeline.Tracks) > 0 {
		return false, nil // 已迁移过，保持幂等，不覆盖用户后续编辑。
	}
	if resolve == nil {
		resolve = resolveDurationNS
	}
	for i := range p.Lines { p.Lines[i].EnsureTargetRange() }

	tl := model.Timeline{DurationNS: model.SecondsToNS(p.Duration), Version: 1}
	assets := append([]model.Asset(nil), p.Assets...)
	seen := map[string]bool{}
	for _, a := range assets {
		seen[a.ID] = true
	}
	addAsset := func(a model.Asset) {
		if seen[a.ID] {
			return
		}
		seen[a.ID] = true
		assets = append(assets, a)
	}

	// 视频轨。
	if p.VideoPath != "" {
		id := "video_original"
		addAsset(model.Asset{ID: id, Type: model.AssetVideo, Name: p.Video, Path: p.VideoPath, DurationNS: tl.DurationNS})
		tl.Tracks = append(tl.Tracks, model.Track{
			ID: "track_video", Name: "视频", Type: model.TrackVideo,
			Enabled: true, Volume: 1,
			Clips: []model.Clip{{
				ID: "clip_video", AssetID: id,
				StartNS: 0, SourceInNS: 0, SourceOutNS: tl.DurationNS,
				Volume: 1, Enabled: true,
			}},
		})
	}

	// 逐句台词：按说话人分到各自的配音轨。
	bySpeaker := map[string][]model.Clip{}
	for _, ln := range p.Lines {
		take, ready := ln.ActiveTake()
		if !ready { continue }
		dur, err := resolve(take.Path)
		if err != nil {
			// 素材缺失也要迁移 Clip，只是时长退化为业务记录值；
			// 导出前验证会明确报出失效素材，不会静默丢数据。
			dur = model.SecondsToNS(take.Duration)
		}
		if dur <= 0 {
			dur = model.SecondsToNS(take.Duration)
		}
		assetID := fmt.Sprintf("take_%d", ln.ID)
		addAsset(model.Asset{ID: assetID, Type: model.AssetAudio,
			Name: fmt.Sprintf("台词%d", ln.ID), Path: take.Path, DurationNS: dur})
		bySpeaker[ln.SpeakerID] = append(bySpeaker[ln.SpeakerID], model.Clip{
			ID: fmt.Sprintf("clip_take_%d", ln.ID), AssetID: assetID, LineID: fmt.Sprint(ln.ID),
			StartNS: model.SecondsToNS(ln.Start), SourceInNS: 0, SourceOutNS: dur,
			Volume: 1, Enabled: true,
		})
	}
	// 说话人顺序稳定：按 Speakers 声明顺序，未绑定的放最后按 ID。
	speakerIDs := make([]string, 0, len(bySpeaker))
	for _, sp := range p.Speakers {
		if _, ok := bySpeaker[sp.ID]; ok {
			speakerIDs = append(speakerIDs, sp.ID)
		}
	}
	for sid := range bySpeaker {
		found := false
		for _, s := range speakerIDs {
			if s == sid {
				found = true
				break
			}
		}
		if !found {
			speakerIDs = append(speakerIDs, sid)
		}
	}
	for _, sid := range speakerIDs {
		name := sid
		if sp, ok := p.Speaker(sid); ok {
			name = sp.Name
		}
		tl.Tracks = append(tl.Tracks, model.Track{
			ID: "track_dub_" + sid, Name: name + "·配音", Type: model.TrackAudio,
			Enabled: len(p.AudioTracks) == 0, Muted: len(p.AudioTracks) > 0, Volume: 1, Clips: bySpeaker[sid],
		})
	}

	// 旧合成整轨：每条作为一条独立音轨，默认只有第一条启用，其余静音关闭，
	// 避免历史项目里多条整轨同时播放造成声音重叠。
	for i, at := range p.AudioTracks {
		dur, err := resolve(at.File)
		if err != nil || dur <= 0 {
			dur = tl.DurationNS
		}
		assetID := "track_asset_" + at.ID
		addAsset(model.Asset{ID: assetID, Type: model.AssetAudio,
			Name: at.Name, Path: at.File, DurationNS: dur})
		tl.Tracks = append(tl.Tracks, model.Track{
			ID: "track_" + at.ID, Name: at.Name, Type: model.TrackAudio,
			Enabled: i == 0, Muted: i > 0, Volume: 1,
			Clips: []model.Clip{{
				ID: "clip_" + at.ID, AssetID: assetID,
				StartNS: 0, SourceInNS: 0, SourceOutNS: dur,
				Volume: 1, Enabled: true,
			}},
		})
	}

	tl.Normalize()
	p.Timeline = tl
	p.Assets = assets
	return true, nil
}

// EnsureAudioTrackTracks 为每个「有配音版本记录、但时间轴上没有对应轨道」
// 的 AudioTrack 补建整轨轨道与素材。
//
// 这种情况来自历史数据或中途失败的写入：AudioTracks 里有版本，时间轴却只有
// 视频轨和逐句工作轨。结果是版本在界面上可选，但选择被静默忽略、预览编译
// 因为没有任何启用音频而失败。补建后版本重新可播、可导出。
//
// 与 MigrateProject 的整轨规则保持一致：轨道 ID 为 track_<版本ID>，
// 素材 ID 为 track_asset_<版本ID>，时长取文件真实时长，探测失败退回时间轴时长。
// 返回是否发生了补建。
func EnsureAudioTrackTracks(p *model.Project) bool {
	if len(p.AudioTracks) == 0 {
		return false
	}
	if len(p.Timeline.Tracks) == 0 {
		return false // 完全没有时间轴的项目交给 MigrateProject 整体迁移
	}
	existing := make(map[string]bool, len(p.Timeline.Tracks))
	for _, tr := range p.Timeline.Tracks {
		existing[tr.ID] = true
	}
	assets := make(map[string]bool, len(p.Assets))
	for _, a := range p.Assets {
		assets[a.ID] = true
	}
	changed := false
	for _, at := range p.AudioTracks {
		if at.ID == "" {
			continue
		}
		versionID, legacyID := "track_version_"+at.ID, "track_"+at.ID
		if existing[versionID] || existing[legacyID] {
			continue
		}
		dur, err := resolveDurationNS(at.File)
		if err != nil || dur <= 0 {
			// 文件缺失也要补轨道：混音阶段会明确报「音频素材不可用」，
			// 比让版本在界面上点不动更容易排查。
			dur = p.Timeline.DurationNS
		}
		assetID := "track_asset_" + at.ID
		if !assets[assetID] {
			p.Assets = append(p.Assets, model.Asset{
				ID: assetID, Type: model.AssetAudio, Name: at.Name,
				Path: at.File, DurationNS: dur,
			})
			assets[assetID] = true
		}
		p.Timeline.Tracks = append(p.Timeline.Tracks, model.Track{
			ID: legacyID, Name: at.Name, Type: model.TrackAudio,
			// 默认全部关闭：由 normalizeAudioVersionTracks 决定当前选中哪条。
			Enabled: false, Muted: true, Volume: 1,
			Clips: []model.Clip{{
				ID: "clip_" + at.ID, AssetID: assetID,
				StartNS: 0, SourceInNS: 0, SourceOutNS: dur,
				Volume: 1, Enabled: true,
			}},
		})
		existing[legacyID] = true
		changed = true
	}
	if changed {
		// 与 MigrateProject「第一条整轨启用」的语义保持一致：如果没有任何
		// 版本轨道处于启用状态，就让第一条版本可用，避免补建之后打开项目
		// 只能听原声、用户还以为配音丢了。
		// 只认「版本轨道」：逐句工作轨（track_dub_*）和分离层轨（track_stem_*）
		// 不是用户可选的配音版本，不能算作已选。
		versionTracks := make(map[string]bool, len(p.AudioTracks)*2)
		for _, at := range p.AudioTracks {
			versionTracks["track_"+at.ID] = true
			versionTracks["track_version_"+at.ID] = true
		}
		anyEnabled := false
		for _, tr := range p.Timeline.Tracks {
			if tr.Enabled && versionTracks[tr.ID] {
				anyEnabled = true
				break
			}
		}
		if !anyEnabled && len(p.AudioTracks) > 0 {
			first := p.AudioTracks[0].ID
			for i := range p.Timeline.Tracks {
				if p.Timeline.Tracks[i].ID == "track_"+first || p.Timeline.Tracks[i].ID == "track_version_"+first {
					p.Timeline.Tracks[i].Enabled, p.Timeline.Tracks[i].Muted = true, false
				}
			}
		}
		p.Timeline.Version++
	}
	return changed
}

// MigrateAll 对项目列表逐条迁移。返回发生迁移的项目数。
func MigrateAll(projects []model.Project, resolve func(string) (int64, error)) (int, error) {
	changed := 0
	for i := range projects {
		ok, err := MigrateProject(&projects[i], resolve)
		if err != nil {
			return changed, fmt.Errorf("migrate project %s: %w", projects[i].ID, err)
		}
		if ok {
			changed++
		}
	}
	return changed, nil
}
