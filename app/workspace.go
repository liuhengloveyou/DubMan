package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"DubMan/internal/model"
	"DubMan/internal/playback"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

func (a *app) workspace() {
	ctx := ui.Current()
	if a.playback != nil {
		a.playback.SetOnChange(func(s playback.Snapshot) { ctx.Post(func() { a.syncPlaybackUI(s) }) })
	}
	ui.Watch(func() float64 {
		player := a.player.Get()
		if player == nil {
			return 0
		}
		return player.Snapshot().Duration.Seconds()
	}, func(duration, _ float64) {
		if duration <= 0 {
			return
		}
		current, ok := findProject(a.projects.Peek(), a.openID.Peek())
		if !ok || current.Duration == duration {
			return
		}
		a.update(func(p *project) { p.Duration = duration })
	})

	// 播放时记住台词面板当前该高亮哪一句。
	ui.Watch(func() int {
		// 播放位置变化驱动高亮；项目数据在回调中用 Peek 读取，
		// 项目切换由下面独立的 openID watcher 负责重置，避免把非播放依赖
		// 混入逐帧 watcher。
		cur := a.currentPeek()
		t := a.displayPosition()
		for _, ln := range cur.Lines {
			if t >= ln.Start && t <= ln.End {
				return ln.ID
			}
		}
		return 0
	}, func(id, _ int) {
		if a.nowLine.Peek() != id {
			a.nowLine.Set(id)
		}
	})
	ui.Watch(func() string { return a.openID.Get() }, func(_, _ string) {
		a.nowLine.Set(0)
	})

	// 打开项目时恢复当前启用的配音版本，确保预览与导出使用同一条版本轨道。
	ui.Watch(func() string { return a.openID.Get() }, func(projectID, _ string) {
		p, ok := findProject(a.projects.Peek(), projectID)
		if !ok {
			a.audioTrackSel.Set(audioTrackOriginal)
			return
		}
		selected := audioTrackOriginal
		for i := range p.Timeline.Tracks {
			tr := &p.Timeline.Tracks[i]
			// 分离层轨是混音层，不代表用户选的配音音轨。
			if !tr.Enabled || tr.Muted || strings.HasPrefix(tr.ID, "track_stem_") {
				continue
			}
			if key := playbackTrackKey(&p, tr.ID); key != "" {
				selected = key
				break
			}
		}
		a.audioTrackSel.Set(selected)
	})

	// 播放头显示：位置信号（约 250ms 一次）只作为锚点，帧循环按单调时钟外推。
	// 该 watcher 不做任何 Seek / 同步纠偏，播放头永远不是音频时钟。
	ui.Watch(func() time.Duration {
		player := a.player.Get()
		if player == nil {
			return 0
		}
		return player.Snapshot().Position
	}, func(pos, _ time.Duration) {
		a.anchorPlayhead(pos)
	})
	ui.OnFrame(func(f ui.Frame) bool {
		a.framePlayhead(f.Now)
		return true
	})

	// 统一播放：音轨选择只切换当前 Player 的音轨；时间轴版本变化时才刷新外部音轨集合。
	// 位置信号不再参与同步，避免任何 UI 轮询驱动音频纠偏。
	ui.Watch(func() string { return a.computePlaybackIdentity() }, func(id, _ string) {
		a.refreshPreview(id)
	})

	ui.Column().Style(fill).
		OnFileDrop(func(paths []string) { a.importDroppedFiles(paths) }).
		Children(func() {
		a.workspaceTop()
		a.engineBanner()
		ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Overflow(s.Clip)).Children(func() {
			a.stage()
			a.scriptPanel()
		})
		// 剪辑式时间线固定在窗口最底部，横贯全宽。
		a.timeline()
	})

	ui.Shortcut(0, ui.KeyEscape, func() {
		a.selLine.Set(0)
		a.selSpeaker.Set("")
	})
	ui.Shortcut(0, ui.KeyUp, func() {
		if !ui.Current().FocusTakesText() {
			a.moveLineSelection(-1)
		}
	})
	ui.Shortcut(0, ui.KeyDown, func() {
		if !ui.Current().FocusTakesText() {
			a.moveLineSelection(1)
		}
	})
	ui.Shortcut(0, ui.KeySpace, func() {
		// 台词文本域里按空格是在打字，不能顺便触发播放。
		if !ui.Current().FocusTakesText() {
			a.togglePlay()
		}
	})
}

// ---------- 顶栏与步骤 ----------

func (a *app) workspaceTop() {
	ui.Row().
		Style(
			s.Height(60), s.Padding(0, 14, 0, 10),
			s.Background(card),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(rule),
			s.Align(s.Center), s.Gap(12),
			s.NoShrink(true),
		).
		// 项目内的顶栏也当作窗口拖动区。
		DragWindow().
		Children(func() {
			ghostIconButton("返回项目", icoBack, a.closeProject)

			ui.Column().Style(s.Gap(1), s.MaxWidth(280)).Children(func() {
				ui.DynamicOn(func() string { return a.currentGet().Name }, func(name string) {
					ui.Text(name).Style(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…"))
				})
				ui.DynamicOn(func() string {
					p := a.currentGet()
					return fmt.Sprintf("%s|%d|%.6f|%s|%s", p.Video, len(p.Speakers), p.Duration, p.MediaProbeStatus, p.MediaProbeError)
				}, func(_ string) {
					p := a.currentPeek()
					summary := fmt.Sprintf("%s · %d 位说话人 · %s", p.Video, len(p.Speakers), model.FmtDuration(p.Duration))
					if p.MediaProbeStatus != "" {
						summary += " · " + mediaProbeSummary(p)
					}
					ui.Text(summary).
						Style(s.FontSize(fsCaption), s.TextColor(ink3), s.MaxLines(1), s.Ellipsis("…"))
				})
			})

			ui.Box().Style(s.Grow(1))

			a.stepBar()

			ui.Box().Style(s.Grow(1))

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				// 导出视频：把勾选的配音音轨封装进成片；导出中显示进度和取消。
				ui.Show(a.exportWorking.Get, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(func() string {
							return fmt.Sprintf("正在导出 %d%%", int(a.exportRatio.Get()*100))
						}).Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(accentInk), s.NoShrink(true))
						ui.ProgressBar(func() float64 { return a.exportRatio.Get() }).
							Style(s.Width(120), s.Height(5), s.MinWidth(60))
						ui.Button("取消").OnClick(func() { a.exportCancel() }).
							Style(s.Padding(5, 8), s.FontSize(fsMicro), s.TextColor(badCol), s.NoShrink(true))
					})
				}, func() {
					ui.PrimaryButton("").
						Label("导出视频").
						Disabled(a.exportDisabled).
						Tooltip(a.exportTooltip).
						OnClick(a.exportDubVideo).
						Style(s.PaddingX(15), s.PaddingY(8), s.Radius(9), s.Gap(7), s.FontSize(fsBody), s.FontWeight(s.Semibold)).
						Children(func() {
							ui.Icon(icoExport).Style(s.Width(15), s.Height(15))
							ui.Text("导出视频").Style(s.NoWrap(true))
						})
				})
			})
		})
}

// stepBar 展示添加台词、选择声音、生成配音和导出四步。

func (a *app) stepBar() {
	stepOn := func(i int) bool {
		p := a.currentPeek()
		switch i {
		case 0:
			return len(p.Speakers) > 0 && len(p.Lines) > 0
		case 1:
			return p.AllVoiced()
		case 2:
			return p.AllReady()
		default:
			return p.Exported
		}
	}
	stepOnPeek := func(i int) bool {
		p := a.currentPeek()
		switch i {
		case 0:
			return len(p.Speakers) > 0 && len(p.Lines) > 0
		case 1:
			return p.AllVoiced()
		case 2:
			return p.AllReady()
		default:
			return p.Exported
		}
	}
	current := func() int {
		p := a.currentPeek()
		switch {
		case len(p.Speakers) == 0 || len(p.Lines) == 0:
			return 0
		case !p.AllVoiced():
			return 1
		case !p.AllReady():
			return 2
		case !p.Exported:
			return 3
		default:
			return 3
		}
	}
	labels := []string{"添加台词", "选声音", "生成", "导出"}

	ui.Row().Style(s.Align(s.Center), s.Gap(0)).Children(func() {
		for i, label := range labels {
			if i > 0 {
				ui.Box().
					Style(s.Width(26), s.Height(1.5), s.Background(rule), s.AlignSelf(s.Center), s.MarginX(5)).
					Children(func() {
						ui.Box().Style(
							s.Width(func() float32 {
								if stepOnPeek(i) {
									return 26
								}
								return 0
							}),
							s.Height(s.Fill),
							s.Background(okCol),
						)
					})
			}
			ui.Row().
				Style(s.Gap(6), s.Align(s.Center), s.PaddingX(4), s.PaddingY(3), s.Radius(7)).
				Children(func() {
					ui.Box().
						Style(
							s.Width(19), s.Height(19), s.Radius(10),
							s.Align(s.Center), s.Justify(s.Center),
							s.Dynamic(func() s.Attr {
								switch {
								case stepOn(i):
									return s.Background(okCol)
								case current() == i:
									return s.Background(accent)
								default:
									return s.Background(line2)
								}
							}),
						).
						Children(func() {
							ui.Show(func() bool { return stepOn(i) }, func() {
								ui.Icon(icoCheck).Style(s.Width(11), s.Height(11), s.TextColor(s.RGB(255, 255, 255)))
							}, func() {
								ui.Text(fmt.Sprintf("%d", i+1)).Style(
									s.FontSize(fsMicro), s.FontWeight(s.Bold),
									s.Dynamic(func() s.Attr {
										if current() == i {
											return s.TextColor(s.RGB(255, 255, 255))
										}
										return s.TextColor(ink3)
									}),
								)
							})
						})
					ui.Text(label).Style(
						s.FontSize(fsMicro),
						s.Dynamic(func() s.Attr {
							switch {
							case stepOn(i):
								return s.TextColor(ink)
							case current() == i:
								return s.TextColor(ink)
							default:
								return s.TextColor(ink3)
							}
						}),
						s.NoWrap(true),
					)
				})
		}
	})
}

// ---------- 左侧：说话人 ----------
