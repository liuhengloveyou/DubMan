package app

import "github.com/egoist/mygo/ui"

// invalidateLineTakes 保留历史素材，只取消当前选用关系并标记旧候选过期。
func invalidateLineTakes(ln *line) {
	for i := range ln.Takes {
		ln.Takes[i].Stale = true
	}
	ln.ActiveTakeID = ""
	ln.Status = takePending
	ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeSig, ln.TakeError = "", "", 0, "", ""
}

// selectLineTake 切换一句台词当前使用的候选 Take，并刷新工作素材轨。
func (a *app) selectLineTake(lineID int, takeID string) {
	selected := false
	a.update(func(p *project) {
		for i := range p.Lines {
			ln := &p.Lines[i]
			if ln.ID != lineID {
				continue
			}
			if !ln.SelectTake(takeID) {
				return
			}
			take, ok := ln.ActiveTake()
			if !ok {
				return
			}
			ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeSig, ln.TakeError =
				take.VoiceID, take.Path, take.Duration, take.Signature, ""
			selected = true
			a.syncTakesToTimeline(p)
			return
		}
	})
	if selected {
		ui.Current().Toast("已切换当前 Take")
	}
}
