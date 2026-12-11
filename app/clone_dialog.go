package app

import (
	"fmt"
	"os"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) startClone(speakerID string) {
	a.closeClone()
	a.cloneForSpeaker.Set(speakerID)
	a.cloneStep.Set(0)
	a.cloneSample.Set("")
	a.cloneName.Set("")
	a.cloneDesc.Set("")
	a.cloneLang.Set("中文")
	a.cloneSampleText.Set("")
	a.recordError.Set("")
	a.recordSeconds.Set(0)
	a.recordLevel.Set(0)
	a.releaseSample()
	a.samplePath.Set("")
	a.sampleInfo.Set("")
	a.samplePeaks.Set(nil)
	a.clonePreview.Set(false)
	a.cloneUploadError.Set("")
	a.cloneAssign.Set(speakerID != "")
	a.cloneOpen.Set(true)
}

func (a *app) closeClone() {
	a.cancelCloneRecording()
	a.cancelCloneASR()
	// An intentional close: the modal watch in cloneDialog lets this one
	// through, while dismissals from outside the dialog are refused.
	a.closingClone = true
	if a.clonePreviewCancel != nil {
		a.clonePreviewCancel()
		a.clonePreviewCancel = nil
	}
	a.clonePreviewJob++
	a.closeAudioPlayer()
	a.releaseSample()
	a.samplePath.Set("")
	a.clonePreview.Set(false)
	a.cloneSynthesis.Set(false)
	if path := a.cloneResultPath.Peek(); path != "" {
		_ = os.Remove(path)
	}
	a.cloneResultPath.Set("")
	a.cloneError.Set("")
	a.cloneUploadError.Set("")
	a.cloneASRError.Set("")
	a.cloneASRRunning.Set(false)
	a.cloneCheckRunning.Set(false)
	a.cloneCheckMsg.Set("")
	a.cloneCheckGot.Set("")
	a.cloneCheckJob++
	a.cloneOpen.Set(false)
}

func (a *app) cloneDialog() {
	// The clone wizard is modal: a press outside it or Escape is refused,
	// so a stray click cannot discard work in progress; it closes only
	// through its own controls, which run closeClone.
	ui.Watch(a.cloneOpen.Get, func(open, was bool) {
		if a.closingClone {
			a.closingClone = false
			return
		}
		if was && !open {
			a.cloneOpen.Set(true)
		}
	})
	// 用户改了样本台词，上一次校验结果就过期了：清掉旧提示，重新保存时再验。
	ui.Watch(a.cloneSampleText.Get, func(v, _ string) {
		if a.cloneCheckMsg.Peek() != "" {
			a.cloneCheckMsg.Set("")
		}
	})
	ui.Dialog(a.cloneOpen, func(panel ui.Element) {
		panel.Style(s.Width(560), s.Padding(0), s.Radius(18), s.Gap(0), s.Background(card), s.Overflow(s.Clip))
		ui.Row().Style(s.Padding(18, 22, 10, 22), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("克隆新声音").Style(s.FontSize(fsDialog), s.FontWeight(s.Bold), s.TextColor(ink))
				ui.Text("上传一段清晰的样本，保存后即可用来配音。").Style(mutedSm)
			})
			ghostIconButton("关闭", icoClose, a.closeClone)
		})
		// 步骤条：数字圆点 + 全宽连接线；当前与走过的步骤用主色。
		ui.Row().Style(s.Padding(0, 22, 12, 22), s.Gap(7), s.Align(s.Center)).Children(func() {
			for i, label := range []string{"上传样本", "声音信息"} {
				if i > 0 {
					ui.Box().Style(s.Grow(1), s.Height(1), s.Dynamic(func() s.Attr {
						if a.cloneStep.Get() >= i {
							return s.Background(accent)
						}
						return s.Background(rule)
					}))
				}
				ui.Box().Style(s.Width(18), s.Height(18), s.Radius(999), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center), s.Dynamic(func() s.Attr {
						if a.cloneStep.Get() >= i {
							return s.Background(accent)
						}
						return s.Background(line2)
					})).Children(func() {
					ui.Text(fmt.Sprintf("%d", i+1)).Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.Dynamic(func() s.Attr {
						if a.cloneStep.Get() >= i {
							return s.TextColor(card)
						}
						return s.TextColor(ink3)
					}))
				})
				ui.Text(label).Style(s.FontSize(fsMicro), s.NoShrink(true), s.Dynamic(func() s.Attr {
					if a.cloneStep.Get() == i {
						return s.Of(s.TextColor(ink), s.FontWeight(s.Semibold))
					}
					return s.TextColor(ink3)
				}))
			}
		})
		ui.Box().Style(s.Padding(0, 22), s.Gap(12)).Children(func() {
			ui.DynamicOn(a.cloneStep.Get, func(step int) {
				if step == 0 {
					a.cloneSampleStep()
				} else {
					a.cloneInfoStep()
				}
			})
		})
		ui.Row().Style(s.Padding(14, 22), s.BorderWidth(1, 0, 0, 0), s.BorderColor(line2), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Box().Style(s.Grow(1))
			ui.Button("取消").OnClick(a.closeClone)
			ui.Show(func() bool { return a.cloneStep.Get() > 0 }, func() {
				ui.Button("上一步").OnClick(func() { a.cloneStep.Update(func(n int) int { return max(n-1, 0) }) })
			})
			ui.PrimaryButton(func() string {
				if a.cloneStep.Get() == 0 {
					return "下一步"
				}
				if a.cloneCheckRunning.Get() {
					return "正在校验…"
				}
				return "保存到声音库"
			}).
				Disabled(func() bool {
					if a.cloneStep.Get() == 0 {
						return a.samplePath.Get() == ""
					}
					if a.cloneCheckRunning.Get() {
						return true
					}
					if strings.TrimSpace(a.cloneName.Get()) == "" || a.samplePath.Get() == "" {
						return true
					}
					// 需要样本台词的模型：台词没填就不让保存，引导用户补齐。
					if sampleTextRequiredForFamily(familyFor(a.modelID.Peek())) &&
						strings.TrimSpace(a.cloneSampleText.Get()) == "" {
						return true
					}
					return false
				}).
				OnClick(func() {
					if a.cloneStep.Peek() < 1 {
						a.cloneStep.Update(func(n int) int { return n + 1 })
						return
					}
					a.verifyAndSave()
				})
		})
	})
}

func (a *app) cloneSampleStep() {
	ui.Show(func() bool { return a.samplePath.Get() == "" }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			// 分段选择：灰底容器 + 白底选中段，标准分段控件形态。
			ui.Row().Style(s.Gap(2), s.Padding(3), s.Radius(9), s.Background(canvas)).Children(func() {
				for _, opt := range []struct {
					label string
					mode  int
				}{
					{"上传文件", cloneByUpload},
					{"朗读录音", cloneByRecord},
				} {
					label, mode := opt.label, opt.mode
					ui.Button(label).
						Disabled(func() bool { return mode == cloneByRecord && a.recorder == nil }).
						OnClick(func() {
							if mode == cloneByUpload && a.recording.Peek() {
								a.cancelCloneRecording()
							}
							a.cloneMode.Set(mode)
						}).
						Style(s.PaddingX(14), s.PaddingY(5), s.FontSize(fsMicro), s.Radius(7), s.BorderWidth(0),
							s.Dynamic(func() s.Attr {
								if a.cloneMode.Get() == mode {
									return s.Of(s.Background(card), s.TextColor(accentInk), s.FontWeight(s.Semibold))
								}
								return s.Of(s.Background(s.Transparent), s.TextColor(ink3))
							}))
				}
			})
			// 麦克风提示放在分段控件下面，不混在灰条里。
			ui.Show(func() bool { return a.recorder == nil }, func() {
				ui.Text("麦克风不可用").Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
			ui.DynamicOn(a.cloneMode.Get, func(mode int) {
				if mode == cloneByRecord {
					a.cloneRecordPanel()
					return
				}
				a.cloneUploadPanel()
			})
		})
	}, func() {
		a.cloneSampleReady()
	})
}

func (a *app) cloneUploadPanel() {
	ui.Column().Style(
		s.Width(s.Fill), s.MinHeight(164), s.Gap(10), s.Radius(12), s.Padding(22),
		s.Background(surfaceSubtle), s.BorderWidth(1.5), s.BorderColor(ruleStrong),
		s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		ui.Icon(icoWave).Style(s.Width(28), s.Height(28), s.TextColor(accent))
		ui.Text("上传音频或视频样本").Style(s.FontSize(fsBody), s.FontWeight(s.Semibold), s.TextColor(ink))
		ui.Text("支持音频或视频文件，建议清晰、单人语音。").Style(s.FontSize(fsCaption), s.TextColor(ink3))
		ui.Text("请只使用本人或已获授权的声音。").Style(s.FontSize(fsMicro), s.TextColor(ink3))
		secondaryWithIcon("选择文件", icoUpload, a.pickCloneSample)
		ui.Show(func() bool { return a.cloneUploadError.Get() != "" }, func() {
			ui.Text(func() string { return a.cloneUploadError.Get() }).
				Style(s.FontSize(fsMicro), s.TextColor(badCol), s.TextAlign(s.Center), s.LineHeight(1.4))
		})
	})
}

func (a *app) cloneRecordPanel() {
	ui.Column().Style(
		s.Width(s.Fill), s.Gap(9), s.Radius(12), s.Padding(14),
		s.Background(surfaceSubtle), s.BorderWidth(1.5), s.BorderColor(ruleStrong),
	).Children(func() {
		ui.Text("请朗读下面这段文字").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
		ui.TextArea(a.cloneRecordText).Lines(2, 4).
			Placeholder("输入你要朗读的文字，录完会自动填入样本台词。").
			Label("朗读文字").
			Style(s.Width(s.Fill), s.FontSize(fsCaption), s.LineHeight(1.45), s.Padding(9),
				s.Radius(8), s.BorderWidth(1), s.BorderColor(rule))
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Button(func() string {
				if a.recording.Get() {
					return "停止录音"
				}
				return "开始录音"
			}).
				Disabled(func() bool { return strings.TrimSpace(a.cloneRecordText.Get()) == "" }).
				OnClick(a.toggleCloneRecording).
				Style(s.Padding(7, 12), s.FontSize(fsCaption), s.FontWeight(s.Medium), s.Radius(8),
					s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk))
			ui.Text(a.recordClock).Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(ink2))
			ui.ProgressBar(func() float64 { return a.recordLevel.Get() }).
				Style(s.Width(120), s.Height(5))
			ui.Box().Style(s.Grow(1))
			ui.Show(a.recording, func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(11), s.Height(11))
					ui.Text("正在录音").Style(s.FontSize(fsMicro), s.TextColor(ink2))
				})
			})
		})
		ui.Text("最长 30 秒，录音只保存在本机；请只录入本人或已获授权的声音。").
			Style(s.FontSize(fsMicro), s.TextColor(ink3), s.LineHeight(1.4))
		ui.Show(func() bool { return a.recordError.Get() != "" }, func() {
			ui.Text(func() string { return a.recordError.Get() }).
				Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4))
		})
	})
}

func (a *app) cloneSampleReady() {
	ui.Column().Style(s.Gap(10)).Children(func() {
		ui.Row().Style(s.Padding(10, 12), s.Gap(10), s.Align(s.Center), s.Radius(10), s.Background(surfaceSubtle)).Children(func() {
			ui.Icon(icoCheck).Style(s.Width(16), s.Height(16), s.TextColor(okCol))
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(func() string { return a.cloneSample.Get() }).Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink))
				ui.Text(func() string { return a.sampleInfo.Get() }).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(2))
			})
			ui.Text("播放样本").Style(s.FontSize(fsCaption), s.TextColor(accentInk), s.Cursor(s.CursorPointer)).OnClick(a.previewCloneSample)
			ui.Text("重新上传").Style(s.FontSize(fsCaption), s.TextColor(accentInk), s.Cursor(s.CursorPointer)).OnClick(a.pickCloneSample)
			ui.Show(func() bool { return a.recorder != nil }, func() {
				ui.Text("重新录音").Style(s.FontSize(fsCaption), s.TextColor(accentInk), s.Cursor(s.CursorPointer)).OnClick(func() {
					a.removeCloneSample()
					a.cloneMode.Set(cloneByRecord)
				})
			})
			ui.Text("移除").Style(s.FontSize(fsCaption), s.TextColor(ink3), s.Cursor(s.CursorPointer)).OnClick(a.removeCloneSample)
		})
		ui.Box().Style(s.Height(82), s.Width(s.Fill), s.Radius(10), s.Background(surfaceSubtle), s.Padding(8, 12)).
			Children(func() {
				wave := ui.Box().
					Style(s.Width(s.Fill), s.Height(s.Fill)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						drawAudioPeaks(pt, r, a.samplePeaks.Peek(), accent, s.RGBA(25, 28, 35, 0.1))
					})
				// 换样本时信号变了但 Draw 不会自动重跑：跟踪信号并手动重画。
				ui.Effect(func() { a.samplePeaks.Get(); wave.Repaint() })
			})
		ui.Show(func() bool { return a.clonePreview.Get() }, func() {
			ui.Text("正在播放原始参考样本。").Style(s.FontSize(fsMicro), s.TextColor(ink2))
		})
	})
}

func (a *app) removeCloneSample() {
	a.closeAudioPlayer()
	a.releaseSample()
	a.cloneSample.Set("")
	a.samplePath.Set("")
	a.sampleInfo.Set("")
	a.samplePeaks.Set(nil)
}
