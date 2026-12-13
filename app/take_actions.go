package app

import "github.com/egoist/mygo/ui"

// invalidateLineTakes 保留历史素材，只取消当前选用关系并标记旧候选过期。
func invalidateLineTakes(ln *line) {
	for i := range ln.Takes {
		ln.Takes[i].Stale = true
	}
	ln.ActiveTakeID = ""
	ln.Status = takePending
}

// selectLineTake 切换一句台词当前使用的候选 Take，并刷新工作素材轨。
func (a *app) selectLineTake(lineID int, takeID string) {
	selected, changed, speakerID := false, false, ""
	a.update(func(p *project) {
		for i := range p.Lines {
			ln := &p.Lines[i]
			if ln.ID != lineID {
				continue
			}
			changed = ln.ActiveTakeID != takeID
			if !ln.SelectTake(takeID) {
				return
			}
			_, ok := ln.ActiveTake()
			if !ok {
				return
			}
			selected = true
			speakerID = ln.SpeakerID
			if changed {
				a.syncTakesToTimeline(p)
			}
			return
		}
	})
	if selected {
		ui.Current().Toast("已切换当前 Take")
		if changed {
			a.buildTrackFromTakes(a.openID.Peek(), speakerID)
		}
	}
}
