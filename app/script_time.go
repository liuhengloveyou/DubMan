package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"DubMan/internal/model"
)

// parseScriptClock 解析 HH:MM:SS.mmm；内部使用纳秒，避免浮点时间累计误差。
func parseScriptClock(value string) (int64, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 3 || len(parts[0]) < 2 {
		return 0, fmt.Errorf("时间格式应为 HH:MM:SS.mmm")
	}
	hour, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || hour < 0 || hour > (1<<63-1)/3_600_000_000_000 {
		return 0, fmt.Errorf("小时无效")
	}
	minute, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || minute < 0 || minute >= 60 {
		return 0, fmt.Errorf("分钟必须在 00–59 之间")
	}
	secParts := strings.Split(parts[2], ".")
	if len(secParts) != 2 || len(secParts[1]) != 3 {
		return 0, fmt.Errorf("秒必须使用三位毫秒，例如 12.350")
	}
	second, err := strconv.ParseInt(secParts[0], 10, 64)
	if err != nil || second < 0 || second >= 60 {
		return 0, fmt.Errorf("秒必须在 00–59 之间")
	}
	millis, err := strconv.ParseInt(secParts[1], 10, 64)
	if err != nil || millis < 0 || millis >= 1000 {
		return 0, fmt.Errorf("毫秒无效")
	}
	return (((hour*60+minute)*60+second)*1000 + millis) * 1_000_000, nil
}

func formatScriptClock(ns int64) string {
	if ns < 0 {
		ns = 0
	}
	ms := ns / 1_000_000
	h := ms / 3_600_000
	m := (ms / 60_000) % 60
	s := (ms / 1_000) % 60
	milli := ms % 1_000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, milli)
}

func lineTargetRange(ln line) (int64, int64) {
	start, end := ln.TargetStartNS, ln.TargetEndNS
	if end <= start {
		start = model.SecondsToNS(ln.Start)
		end = model.SecondsToNS(ln.End)
	}
	return start, end
}

// applyScriptTargetRange 立即保存右侧台词时间，并同步当前工作时间轴。
// 这里不创建配音版本：文本输入过程中的每次有效变化都应即时生效，
// 但不能因为用户逐位输入时间而产生一串版本快照。
func (a *app) applyScriptTargetRange(id int, startNS, endNS int64) {
	if startNS < 0 || endNS <= startNS {
		return
	}
	a.update(func(p *project) {
		for i := range p.Lines {
			if p.Lines[i].ID == id {
				p.Lines[i].TargetStartNS = startNS
				p.Lines[i].TargetEndNS = endNS
				break
			}
		}
		lineID := strconv.Itoa(id)
		for ti := range p.Timeline.Tracks {
			track := &p.Timeline.Tracks[ti]
			if !strings.HasPrefix(track.ID, "track_dub_") {
				continue
			}
			for ci := range track.Clips {
				clip := &track.Clips[ci]
				if clip.LineID == lineID {
					clip.StartNS = startNS
				}
			}
		}
		a.syncTakesToTimeline(p)
	})
}

// scriptTargetTimeCell 是右侧台词行内的时间编辑器。
// 输入合法值后立即保存，不需要额外的「应用」操作。
func (a *app) scriptTargetTimeCell(id int) ui.Element {
	ln, _ := a.currentPeek().LineByID(id)
	startNS, endNS := lineTargetRange(ln)
	start := ui.NewSignal(formatScriptClock(startNS))
	end := ui.NewSignal(formatScriptClock(endNS))

	ui.Watch(start.Get, func(value, _ string) {
		newStart, err := parseScriptClock(value)
		if err != nil {
			return // 输入尚未完整时暂不提交
		}
		oldStart, oldEnd := lineTargetRange(a.lineGet(id))
		if newStart == oldStart {
			return
		}
		newEnd := oldEnd + (newStart - oldStart)
		if newEnd <= newStart {
			return
		}
		a.applyScriptTargetRange(id, newStart, newEnd)
		end.Set(formatScriptClock(newEnd))
	})

	ui.Watch(end.Get, func(value, _ string) {
		newEnd, err := parseScriptClock(value)
		if err != nil {
			return
		}
		oldStart, oldEnd := lineTargetRange(a.lineGet(id))
		if newEnd == oldEnd || newEnd <= oldStart {
			return
		}
		a.applyScriptTargetRange(id, oldStart, newEnd)
	})

	return ui.Column().Style(style.Width(156), style.Gap(3), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Width(156), style.Gap(5), style.Align(style.Center)).Children(func() {
			ui.Text("开始").Style(style.Width(26), style.FontSize(fsMicro), style.TextColor(ink3))
			ui.TextInput(start).
				Placeholder("00:00:00.000").
				Style(style.Width(125), style.Height(22), style.FontSize(fsMicro), style.Padding(1, 5), style.Radius(4))
		})
		ui.Row().Style(style.Width(156), style.Gap(5), style.Align(style.Center)).Children(func() {
			ui.Text("结束").Style(style.Width(26), style.FontSize(fsMicro), style.TextColor(ink3))
			ui.TextInput(end).
				Placeholder("00:00:00.000").
				Style(style.Width(125), style.Height(22), style.FontSize(fsMicro), style.Padding(1, 5), style.Radius(4))
		})
	})
}
