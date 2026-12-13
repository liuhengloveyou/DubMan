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
	if len(parts) != 3 {
		return 0, fmt.Errorf("时间格式应为 HH:MM:SS.mmm")
	}
	hour, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || hour < 0 {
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

// scriptTargetTimeCell 是右侧台词行的目标时间编辑器。
// 它只更新 Line 目标时间及其关联 Clip 的项目位置，不改变源对白时间，也不改 Timeline UI。
func (a *app) scriptTargetTimeCell(id int) ui.Element {
	ln := a.lineGet(id)
	startNS, endNS := lineTargetRange(ln)
	start := ui.NewSignal(formatScriptClock(startNS))
	end := ui.NewSignal(formatScriptClock(endNS))
	ui.Watch(func() string {
		current := a.lineGet(id)
		sv, ev := lineTargetRange(current)
		return formatScriptClock(sv) + "|" + formatScriptClock(ev)
	}, func(value, _ string) {
		parts := strings.SplitN(value, "|", 2)
		if len(parts) != 2 { return }
		if start.Peek() != parts[0] { start.Set(parts[0]) }
		if end.Peek() != parts[1] { end.Set(parts[1]) }
	})
	return ui.Column().Style(style.Width(166), style.Gap(3), style.NoShrink(true)).Children(func() {
		ui.Row().Style(style.Gap(3), style.Align(style.Center)).Children(func() {
			ui.TextInput(start).Placeholder("开始").Label("配音目标开始时间，HH:MM:SS.mmm").Style(style.Width(75), style.Height(25), style.FontSize(fsMicro), style.Padding(2, 4))
			ui.TextInput(end).Placeholder("结束").Label("配音目标结束时间，HH:MM:SS.mmm").Style(style.Width(75), style.Height(25), style.FontSize(fsMicro), style.Padding(2, 4))
		})
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.Text("目标时间").Style(style.FontSize(fsMicro), style.TextColor(ink3), style.Grow(1), style.NoWrap(true))
			ui.Button("应用").OnClick(func() {
				newStart, startErr := parseScriptClock(start.Peek())
				newEnd, endErr := parseScriptClock(end.Peek())
				oldStart, oldEnd := lineTargetRange(a.lineGet(id))
				startChanged := start.Peek() != formatScriptClock(oldStart)
				endChanged := end.Peek() != formatScriptClock(oldEnd)
				if startChanged && !endChanged {
					newEnd = newStart + (oldEnd - oldStart)
				}
				if endChanged && !startChanged {
					newStart = oldStart
				}
				if startErr != nil || endErr != nil || newEnd <= newStart {
					ui.Current().Toast("时间无效：请使用 HH:MM:SS.mmm，且结束时间必须晚于开始时间")
					return
				}
				a.update(func(p *project) {
					for i := range p.Lines {
						if p.Lines[i].ID == id {
							p.Lines[i].TargetStartNS = newStart
							p.Lines[i].TargetEndNS = newEnd
							break
						}
					}
					lineID := strconv.Itoa(id)
					for ti := range p.Timeline.Tracks {
						for ci := range p.Timeline.Tracks[ti].Clips {
							clip := &p.Timeline.Tracks[ti].Clips[ci]
							if clip.LineID == lineID {
								clip.StartNS = newStart
							}
						}
					}
					for vi := range p.DubVersions {
						for ti := range p.DubVersions[vi].Timeline.Tracks {
							for ci := range p.DubVersions[vi].Timeline.Tracks[ti].Clips {
								clip := &p.DubVersions[vi].Timeline.Tracks[ti].Clips[ci]
								if clip.LineID == lineID {
									clip.StartNS = newStart
								}
							}
						}
					}
				})
				ui.Current().Toast("台词目标时间已保存")
			}).Style(style.Height(24), style.PaddingX(8), style.FontSize(fsMicro))
		})
	})
}
