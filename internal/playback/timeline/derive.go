package timeline

import "DubMan/internal/model"

// ResolveDerivationClosure 返回 selected 素材及其全部派生祖先的合集。
//
// 版本快照混音只携带版本素材，但派生素材必须能追溯到源素材
// （方案 §4.1：派生链断裂不得参与混音）。编译前先补齐祖先，
// 让 AssetResolver 能解析整条链。
func ResolveDerivationClosure(selected, universe []model.Asset) []model.Asset {
	byID := make(map[string]model.Asset, len(universe))
	for _, a := range universe {
		byID[a.ID] = a
	}
	included := make(map[string]bool, len(selected))
	out := make([]model.Asset, 0, len(selected))
	queue := make([]string, 0, len(selected))
	for _, a := range selected {
		included[a.ID] = true
		// 调用方可能只传 ID（例如版本快照只带 AssetID 列表）。此时以
		// universe 中的完整对象为准，否则派生链信息会丢失。
		if canonical, ok := byID[a.ID]; ok {
			a = canonical
		}
		out = append(out, a)
		if a.DerivedFrom != nil && a.DerivedFrom.SourceAssetID != "" {
			queue = append(queue, a.DerivedFrom.SourceAssetID)
		}
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if included[id] {
			continue
		}
		src, ok := byID[id]
		if !ok {
			// 祖先缺失：留给 Compiler 的派生链校验报可诊断错误。
			continue
		}
		included[id] = true
		out = append(out, src)
		if src.DerivedFrom != nil && src.DerivedFrom.SourceAssetID != "" {
			queue = append(queue, src.DerivedFrom.SourceAssetID)
		}
	}
	return out
}
