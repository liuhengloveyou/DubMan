package app

import (
	"fmt"

	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/stem"
)

// 人声/伴奏分离产物登记（方案 §8.1）。
//
// 引擎负责调用分离模型并输出两路 WAV；这里负责硬性校验、派生链登记与
// 时间轴轨道创建。校验失败时不写项目，也不允许拉伸/补静音凑长度。

const (
	stemVocalAssetPrefix = "asset_stem_vocal_"
	stemInstAssetPrefix  = "asset_stem_inst_"
	stemVocalTrackID     = "track_stem_vocal"
	stemInstTrackID      = "track_stem_inst"
)

// registerStemOutputs 校验并把分离产物登记为源素材的派生 Asset。
// 返回人声、伴奏 Asset ID。重复登记同一源素材时覆盖旧对象，不累积孤立素材。
func registerStemOutputs(p *project, sourceAssetID, modelVersion, params, vocalPath, instPath string, svc *media.Service) (string, string, error) {
	if p == nil || svc == nil {
		return "", "", fmt.Errorf("项目或媒体服务未初始化")
	}
	var source model.Asset
	sourceFound := false
	for _, a := range p.Assets {
		if a.ID == sourceAssetID {
			source, sourceFound = a, true
			break
		}
	}
	if !sourceFound || source.Path == "" {
		return "", "", fmt.Errorf("分离源素材 %s 不存在或缺少路径", sourceAssetID)
	}
	srcSamples, srcRate, err := svc.MonoPCM(source.Path)
	if err != nil {
		return "", "", fmt.Errorf("读取分离源音轨失败：%w", err)
	}
	vocalSamples, vocalRate, err := svc.MonoPCM(vocalPath)
	if err != nil {
		return "", "", fmt.Errorf("读取人声轨失败：%w", err)
	}
	instSamples, instRate, err := svc.MonoPCM(instPath)
	if err != nil {
		return "", "", fmt.Errorf("读取伴奏轨失败：%w", err)
	}
	report, err := stem.Validate(
		stem.Samples{Data: srcSamples, Rate: srcRate},
		stem.Samples{Data: vocalSamples, Rate: vocalRate},
		stem.Samples{Data: instSamples, Rate: instRate},
	)
	if err != nil {
		return "", "", err
	}
	_ = report // 警告由调用方展示，不影响登记。

	vocalID, instID := stemVocalAssetPrefix+sourceAssetID, stemInstAssetPrefix+sourceAssetID
	derivation := func() *model.Derivation {
		return &model.Derivation{
			SourceAssetID: sourceAssetID,
			Model:         "source-separation",
			ModelVersion:  modelVersion,
			Params:        params,
		}
	}
	vocalAsset := model.Asset{
		ID: vocalID, Type: model.AssetAudio, Name: "人声（分离）", Path: vocalPath,
		DurationNS: int64(float64(report.SampleCount) / float64(srcRate) * 1e9),
		Audio:      audioFormatOf(vocalPath), DerivedFrom: derivation(),
	}
	instAsset := model.Asset{
		ID: instID, Type: model.AssetAudio, Name: "伴奏", Path: instPath,
		DurationNS: vocalAsset.DurationNS,
		Audio:      audioFormatOf(instPath), DerivedFrom: derivation(),
	}
	upsertAsset(p, vocalAsset)
	upsertAsset(p, instAsset)
	p.Timeline.Version++
	return vocalID, instID, nil
}

func upsertAsset(p *project, asset model.Asset) {
	for i := range p.Assets {
		if p.Assets[i].ID == asset.ID {
			p.Assets[i] = asset
			return
		}
	}
	p.Assets = append(p.Assets, asset)
}

// addStemTracks 把人声与伴奏作为独立轨加入 Timeline，参与统一混音。
// 已存在时只更新素材引用与时长，保持用户的音量/静音设置。
func addStemTracks(p *project, vocalID, instID string) {
	if p == nil {
		return
	}
	ensure := func(id, name, assetID string) {
		dur := int64(0)
		for _, a := range p.Assets {
			if a.ID == assetID {
				dur = a.DurationNS
				break
			}
		}
		for i := range p.Timeline.Tracks {
			tr := &p.Timeline.Tracks[i]
			if tr.ID != id {
				continue
			}
			tr.Name, tr.Type, tr.Enabled = name, model.TrackAudio, true
			if len(tr.Clips) == 0 {
				tr.Clips = []model.Clip{{ID: id + "_clip", AssetID: assetID, SourceOutNS: dur, Volume: 1, Enabled: true}}
			} else {
				tr.Clips[0].AssetID = assetID
				tr.Clips[0].SourceOutNS = dur
			}
			return
		}
		p.Timeline.Tracks = append(p.Timeline.Tracks, model.Track{
			ID: id, Name: name, Type: model.TrackAudio, Enabled: true, Volume: 1,
			Clips: []model.Clip{{ID: id + "_clip", AssetID: assetID, SourceOutNS: dur, Volume: 1, Enabled: true}},
		})
	}
	ensure(stemVocalTrackID, "人声（分离）", vocalID)
	ensure(stemInstTrackID, "伴奏", instID)
	p.Timeline.Version++
}
