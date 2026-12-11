package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"DubMan/internal/engine"
	"DubMan/internal/media"
	"DubMan/internal/model"
	"DubMan/internal/transcribe"

	"github.com/egoist/mygo"

	s "github.com/egoist/mygo/style"

	"github.com/egoist/mygo/ui"
)

// cloneLangs 是声音样本可选的语言，向导和声音详情共用。
var cloneLangs = []string{"中文", "粤语", "英语", "日语", "韩语", "德语", "西班牙语", "法语", "意大利语", "俄语"}

// cloneSamplePreviewSeconds 是选文件后为画波形只解开的开头时长。
// cloneRefSeconds 是引擎参考样本保留的时长；克隆声音用不了整段长音频。
const (
	cloneSamplePreviewSeconds = 20.0
	cloneRefSeconds           = 30.0
)

// sampleTextRequiredForFamily 报告该模型的克隆是否必须填写样本文本：
// CosyVoice 用样本文本对齐参考音频，缺了文本克隆结果会与文案对不上。
func sampleTextRequiredForFamily(family string) bool {
	return family == "cosyvoice3"
}

// normalizedText 把文本归一化后用于比对：去空白与标点、转小写。
func normalizedText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), unicode.IsPunct(r), unicode.IsSymbol(r):
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// textMatchesReference 宽容地判断「样本台词」和自动识别结果是否一致：
// 一方包含另一方，或编辑距离相似度 ≥ 0.6 就算对（识别器可能有小误差）。
func textMatchesReference(userText, got string) bool {
	u, g := normalizedText(userText), normalizedText(got)
	if u == "" || g == "" {
		return false
	}
	if strings.Contains(g, u) || strings.Contains(u, g) {
		return true
	}
	return editSimilarity(u, g) >= 0.6
}

func editSimilarity(a, b string) float64 {
	d := editDistance(a, b)
	m := max(len([]rune(a)), len([]rune(b)))
	if m == 0 {
		return 1
	}
	return 1 - d/float64(m)
}

func editDistance(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := 0; j <= len(rb); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(min(cur[j-1]+1, prev[j]+1), prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return float64(prev[len(rb)])
}

// verifyAndSave 是克隆向导「保存到声音库」的入口：
// 需要样本台词的模型先自动校验——把参考音频转写出来和填的台词比对，
// 一致才保存；不一致给出识别结果并允许一键替换。可以跳过校验的模型直接保存。
func (a *app) verifyAndSave() {
	if a.cloneCheckRunning.Peek() {
		return
	}
	text := strings.TrimSpace(a.cloneSampleText.Peek())
	if !sampleTextRequiredForFamily(familyFor(a.modelID.Peek())) || text == "" {
		a.saveClone()
		return
	}
	if a.media == nil || a.engine == nil || !a.asrModelAvailable() {
		// 无法校验（没有识别模型）时不再拦着保存。
		a.saveClone()
		return
	}
	refPath, err := a.ensureSampleRef()
	if err != nil {
		a.cloneError.Set(err.Error())
		return
	}
	a.cloneCheckRunning.Set(true)
	a.cloneCheckMsg.Set("")
	a.cloneCheckGot.Set("")
	a.cloneCheckJob++
	job := a.cloneCheckJob
	c := ui.Current()
	go func() {
		got, terr := a.transcribeSampleText(refPath)
		c.Post(func() {
			if a.cloneCheckJob != job {
				return
			}
			a.cloneCheckRunning.Set(false)
			if terr != nil {
				a.cloneCheckMsg.Set("自动校验失败，无法确认样本台词：" + terr.Error() + "。可以再点一次保存重试。")
				return
			}
			if textMatchesReference(text, got) {
				a.saveClone()
				return
			}
			a.cloneCheckGot.Set(got)
			a.cloneCheckMsg.Set(fmt.Sprintf("样本台词和参考音频对不上（识别出来是「%s」）。点「用识别结果」自动填入，或改好后再保存。", previewQuote(got)))
		})
	}()
}

// previewQuote 截短识别结果用于提示文案。
func previewQuote(s string) string {
	r := []rune(s)
	if len(r) <= 30 {
		return s
	}
	return string(r[:30]) + "……"
}

// autoTranscribeCloneSample 在选好样本后台自动识别文案：用「自动识别」模型
// 把参考音频转成文字，填进样本文本框；识别错了用户可以改。
// 没选样本、已有文本、识别模型缺失时不动。
func (a *app) autoTranscribeCloneSample() {
	if a.cloneASRRunning.Peek() || a.media == nil || a.engine == nil {
		return
	}
	if strings.TrimSpace(a.cloneSampleText.Peek()) != "" || a.samplePath.Peek() == "" {
		return
	}
	if !a.asrModelAvailable() {
		return
	}
	a.cloneASRRunning.Set(true)
	a.cloneASRError.Set("")
	job := a.cloneASRJob + 1
	a.cloneASRJob = job
	c := ui.Current()
	sample := a.samplePath.Peek()
	go func() {
		text, err := a.transcribeSampleText(sample)
		c.Post(func() {
			if a.cloneASRJob != job {
				return
			}
			a.cloneASRRunning.Set(false)
			if err != nil {
				a.cloneASRError.Set(err.Error())
				return
			}
			// 用户在识别期间自己打了字就不覆盖；识别出的内容可以继续编辑。
			if strings.TrimSpace(a.cloneSampleText.Peek()) == "" && text != "" {
				a.cloneSampleText.Set(text)
			}
		})
	}()
}

// transcribeSampleText 把样本音频转成 16 kHz 单声道 WAV 并调用识别模型转文字。
// 返回干净的台词文本：优先用 segments 拼接（不含时间戳/说话人标记），
// 没有分句时退回顶层 text 并清掉 [0.16][S01] 这类标记。
func (a *app) transcribeSampleText(sample string) (string, error) {
	dir, err := a.tempDir("clone-asr")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	// 注册可取消的 context：弹窗关掉时终止识别，不再白占引擎。
	ctx, cancel := context.WithCancel(context.Background())
	a.cloneASRMu.Lock()
	if old := a.cloneASRCancel; old != nil {
		old()
	}
	a.cloneASRToken++
	token := a.cloneASRToken
	a.cloneASRCancel = cancel
	a.cloneASRMu.Unlock()
	defer func() {
		a.cloneASRMu.Lock()
		if a.cloneASRToken == token {
			a.cloneASRCancel = nil
		}
		a.cloneASRMu.Unlock()
		cancel()
	}()
	wav := filepath.Join(dir, "sample.wav")
	if _, err := a.media.ExtractAudio(sample, wav, 16000); err != nil {
		return "", fmt.Errorf("读取样本音频失败：%w", err)
	}
	tr, err := a.engine.Transcribe(ctx, engine.Transcription{AudioPath: wav})
	if err != nil {
		return "", err
	}
	if len(tr.Segments) > 0 {
		texts := make([]string, 0, len(tr.Segments))
		for _, seg := range tr.Segments {
			if t := strings.TrimSpace(seg.Text); t != "" {
				texts = append(texts, t)
			}
		}
		return transcribe.JoinTexts(texts), nil
	}
	return transcribe.CleanTranscript(tr.Text), nil
}

// cancelCloneASR 终止还在跑的样本转写（关弹窗时调用），把引擎让给别的任务。
func (a *app) cancelCloneASR() {
	a.cloneASRMu.Lock()
	defer a.cloneASRMu.Unlock()
	if a.cloneASRCancel != nil {
		a.cloneASRCancel()
	}
}

// ensureSampleRef 在真正需要引擎参考样本时才转码，且一次选中只转一次并缓存。
// 试听与其他界面只读 samplePath（原文件），不经过这里。
func (a *app) ensureSampleRef() (string, error) {
	if a.sampleRefPath != "" {
		return a.sampleRefPath, nil
	}
	source := a.samplePath.Peek()
	if source == "" {
		return "", fmt.Errorf("请先选择声音样本")
	}
	out := filepath.Join(a.userData, "runtime", fmt.Sprintf("clone-ref-%d.wav", time.Now().UnixNano()))
	if _, err := a.media.ConvertSegment(source, out, cloneRefSeconds); err != nil {
		return "", err
	}
	a.sampleRefPath = out
	a.sampleRefOwned = true
	return out, nil
}

// releaseSample 清掉当前选中的样本及其按需生成的参考 WAV。
func (a *app) releaseSample() {
	if a.sampleRefOwned && a.sampleRefPath != "" {
		_ = os.Remove(a.sampleRefPath)
	}
	if a.sampleSourceOwned && a.samplePath.Peek() != "" {
		_ = os.Remove(a.samplePath.Peek())
	}
	a.sampleRefPath = ""
	a.sampleRefOwned = false
	a.sampleSourceOwned = false
}

func (a *app) cloneInfoStep() {
	// 样本区：波形旁就是播放，再听一遍原样本不用往下找。
	ui.Row().
		Style(s.Padding(9, 11), s.Gap(9), s.Align(s.Center), s.Radius(9), s.Background(surfaceSubtle)).
		Children(func() {
			ghostIconButton("播放原样本", icoPlay, func() {
				if a.clonePreview.Get() {
					a.closeAudioPlayer()
					a.clonePreview.Set(false)
					return
				}
				a.previewCloneSample()
			}).Style(s.Width(26), s.Height(26), s.Padding(0))
			ui.Box().Style(s.Grow(1)).Children(func() {
				wave := ui.Box().
					Style(s.Height(26), s.Width(s.Fill)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						drawAudioPeaks(pt, r, a.samplePeaks.Peek(), speakerColor(0).Alpha(0.8), s.RGBA(25, 28, 35, 0.13))
					})
				// 重新上传时波形信号变了但盒子不会自动重绘：跟踪信号并手动重画。
				ui.Effect(func() { a.samplePeaks.Get(); wave.Repaint() })
			})
			ui.Text(func() string { return a.cloneSample.Get() }).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.MaxLines(1))
		})
	ui.Show(func() bool { return a.clonePreview.Get() }, func() {
		ui.Text("正在播放：原样本").Style(s.FontSize(fsMicro), s.TextColor(ink2))
	})

	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("给声音起个名字").Style(label)
		ui.TextInput(a.cloneName).
			Placeholder("例如：温和旁白").
			Label("声音名字").
			Style(s.Width(s.Fill), s.FontSize(fsBody), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
		ui.Show(func() bool { return strings.TrimSpace(a.cloneName.Get()) == "" }, func() {
			ui.Text("请先给声音起个名字。").Style(s.FontSize(fsMicro), s.TextColor(warnCol))
		})
	})

	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("风格描述（可选）").Style(label)
		ui.TextInput(a.cloneDesc).
			Placeholder("例如：适合日常 vlog 的温和男声").
			Label("风格描述").
			Style(s.Width(s.Fill), s.FontSize(fsCaption), s.Padding(8, 10), s.Radius(9), s.BorderWidth(1), s.BorderColor(rule))
	})

	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text("样本语言").Style(label)
		ui.Select(a.cloneLang, cloneLangs).
			Label("声音样本的语言").Style(s.Width(s.Fill), s.FontSize(fsCaption))
	})

	ui.Column().Style(s.Gap(6)).Children(func() {
		required := sampleTextRequiredForFamily(familyFor(a.modelID.Peek()))
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if required {
					return "样本台词（必填）"
				}
				return "样本台词（可选）"
			}).Style(label)
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool {
				return a.cloneASRRunning.Get()
			}, func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(11), s.Height(11))
					ui.Text("自动识别文案中…").Style(s.FontSize(fsMicro), s.TextColor(ink3))
				})
			})
			ui.Show(func() bool {
				return !a.cloneASRRunning.Get() && a.samplePath.Get() != "" &&
					strings.TrimSpace(a.cloneSampleText.Get()) == "" && a.asrModelAvailable()
			}, func() {
				ui.Button("").
					Label("自动识别文案").
					Tooltip("用「自动识别」模型转写样本音频，识别结果可以再改").
					OnClick(a.autoTranscribeCloneSample).
					Style(s.PaddingX(8), s.PaddingY(2), s.Radius(7), s.Gap(5), s.FontSize(fsMicro),
						s.Background(accentSoft), s.BorderWidth(0), s.TextColor(accentInk), s.NoShrink(true)).
					Children(func() {
						ui.Icon(icoSpark).Style(s.Width(11), s.Height(11), s.TextColor(accentInk))
						ui.Text("自动识别文案").Style(s.NoWrap(true))
					})
			})
		})
		// 需要样本文本的模型：把要求说清楚，别等到生成出来不对才知道。
		ui.Show(func() bool {
			return required && strings.TrimSpace(a.cloneSampleText.Get()) == "" && !a.cloneASRRunning.Get()
		}, func() {
			ui.Row().
				Style(s.Padding(8, 10), s.Gap(7), s.Align(s.Start), s.Radius(8), s.Background(warnSurface)).
				Children(func() {
					ui.Icon(icoInfo).Style(s.Width(13), s.Height(13), s.TextColor(warnInk), s.NoShrink(true))
					ui.Text("这个模型需要样本台词：把样本里说的那句话填进来，克隆结果才能对上文案。上传/录音后可点「自动识别文案」自动填写。").
						Style(s.FontSize(fsMicro), s.TextColor(warnInk), s.LineHeight(1.45), s.Grow(1))
				})
		})
		ui.TextArea(a.cloneSampleText).Lines(2, 3).
			Placeholder("样本里念的那句话，例如：大家好，欢迎来到我的频道。").
			Label("声音样本的对应台词").
			Style(s.Width(s.Fill), s.FontSize(fsMicro), s.LineHeight(1.45), s.Padding(8), s.Radius(8), s.BorderWidth(1),
				s.Dynamic(func() s.Attr {
					if sampleTextRequiredForFamily(familyFor(a.modelID.Peek())) &&
						strings.TrimSpace(a.cloneSampleText.Get()) == "" {
						return s.BorderColor(warnInk)
					}
					return s.BorderColor(rule)
				}))
		ui.Show(func() bool { return a.cloneASRError.Get() != "" }, func() {
			ui.Text(func() string { return a.cloneASRError.Get() }).
				Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.4))
		})
		// 保存前校验的结果：对不上时给出识别结果和一键替换。
		ui.Show(func() bool { return a.cloneCheckRunning.Get() }, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(11), s.Height(11))
				ui.Text("正在校验样本台词和音频是否一致…").Style(s.FontSize(fsMicro), s.TextColor(ink2))
			})
		})
		ui.Show(func() bool { return a.cloneCheckMsg.Get() != "" && !a.cloneCheckRunning.Get() }, func() {
			ui.Column().
				Style(s.Padding(8, 10), s.Gap(7), s.Radius(8), s.Background(badSurface)).
				Children(func() {
					ui.Text(func() string { return a.cloneCheckMsg.Get() }).
						Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.45))
					ui.Show(func() bool { return a.cloneCheckGot.Get() != "" }, func() {
						ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
							secondaryWithIcon("用识别结果", icoSpark, func() {
								a.cloneSampleText.Set(a.cloneCheckGot.Get())
								a.cloneCheckMsg.Set("")
							}).Style(s.PaddingX(9), s.PaddingY(4), s.FontSize(fsMicro))
						})
					})
				})
		})
		ui.Show(func() bool {
			// 识别模型缺失又必须填时，给出一条可操作的路径。
			return !a.cloneASRRunning.Get() && a.samplePath.Get() != "" &&
				strings.TrimSpace(a.cloneSampleText.Get()) == "" && !a.asrModelAvailable()
		}, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text("想自动识别文案？先在设置下载「自动识别」模型。").
					Style(s.FontSize(fsMicro), s.TextColor(ink3), s.Grow(1), s.MaxLines(1), s.Ellipsis("…"))
				ui.Button("去下载").
					OnClick(func() { a.openModelDialog("asr") }).
					Style(s.PaddingX(8), s.PaddingY(3), s.FontSize(fsMicro), s.TextColor(accentInk))
			})
		})
		ui.Show(func() bool {
			return !sampleTextRequiredForFamily(familyFor(a.modelID.Peek()))
		}, func() {
			ui.Text("引擎用这句原文对照样本音频，填了克隆效果更准。").Style(s.FontSize(fsMicro), s.TextColor(ink3))
		})
	})

	// 克隆试听（可选）：用样本现场生成一句，完成后自动播放。
	ui.Column().Style(s.Padding(12), s.Gap(10), s.Radius(10), s.Background(canvas)).Children(func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("克隆试听").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink), s.NoWrap(true), s.NoShrink(true))
				ui.Box().Style(s.Grow(1))
				genLabel := func() string {
					if a.cloneResultPath.Get() != "" {
						return "再生成一次"
					}
					return "生成试听"
				}
				ui.Button("").
					Label(genLabel).
					Disabled(func() bool {
						return !a.modelAvailable.Get() || a.cloneSynthesis.Get() || a.samplePath.Get() == ""
					}).
					OnClick(a.generateClonePreview).
					Style(
						s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
						s.FontSize(fsCaption), s.FontWeight(s.Medium),
						s.Background(accentSoft), s.BorderWidth(1), s.BorderColor(s.Transparent),
						s.TextColor(accentInk),
					).
					Children(func() {
						ui.Icon(icoSpark).Style(s.Width(15), s.Height(15), s.TextColor(accent))
						ui.Text(genLabel).Style(s.NoWrap(true))
					})
			})
			ui.Text(func() string {
				said := "试听会念「" + clonePreviewTextQuote(a.cloneLang.Get()) + "」"
				switch {
				case a.samplePath.Get() == "":
					return "先准备声音样本，才能在这里生成试听。"
				case strings.TrimSpace(a.cloneSampleText.Get()) != "":
					return said + "，音色来自声音样本和台词。"
				default:
					return said + "，音色来自声音样本。"
				}
			}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.LineHeight(1.5))
			ui.Show(func() bool { return a.cloneSynthesis.Get() }, func() {
				ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
					ui.Text("正在生成试听，完成后自动播放。").Style(s.FontSize(fsMicro), s.TextColor(ink2))
					ui.Box().Style(s.Grow(1))
					ui.Button("取消").OnClick(a.cancelClonePreview).
						Style(s.Padding(4, 7), s.FontSize(fsMicro))
				})
			}, func() {
				ui.Show(func() bool { return a.cloneResultPath.Get() != "" }, func() {
					ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
						secondaryWithIcon("再听一次", icoPlay, a.playClonePreview)
						ui.Show(func() bool {
							return a.audioPlayer.Get() != nil && !a.clonePreview.Get()
						}, func() {
							ui.Text("正在播放：克隆效果").Style(s.FontSize(fsMicro), s.TextColor(ink2))
						})
					})
				})
			})
			ui.Show(func() bool { return !a.modelAvailable.Get() }, func() {
				ui.Text("需先在“设置 → 语音模型”下载模型；也可以先保存声音，稍后再生成。").
					Style(s.FontSize(fsMicro), s.TextColor(warnCol), s.LineHeight(1.5))
			})
			ui.Show(func() bool { return a.cloneError.Get() != "" }, func() {
				ui.Text(func() string { return a.cloneError.Get() }).
					Style(s.FontSize(fsMicro), s.TextColor(badCol), s.LineHeight(1.5))
			})
		})
	})

	// 来自说话人入口时，保存后直接把新声音绑定到该说话人。
	ui.Show(func() bool { return a.cloneForSpeaker.Get() != "" }, func() {
		ui.Column().
			Style(s.Padding(12), s.Gap(8), s.Radius(10), s.Background(canvas)).
			Children(func() {
				ui.Checkbox(a.cloneAssign, "保存后立即分配给这位说话人").
					Style(s.FontSize(fsMicro))
				ui.Text(func() string {
					return "当前说话人：" + a.speakerGet(a.cloneForSpeaker.Get()).Name
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3))
			})
	})
}

func (a *app) pickCloneSample() {
	c := ui.Current()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:       "选择声音样本",
			ButtonLabel: "使用",
			Filters: []mygo.FileFilter{
				{Name: "音频或视频", Extensions: []string{"wav", "mp3", "m4a", "aac", "mp4", "mov"}},
			},
		})
		if err != nil {
			c.Post(func() { a.cloneUploadError.Set("无法打开文件选择窗口：" + err.Error()) })
			return
		}
		if len(paths) == 0 {
			return
		}
		source := paths[0]
		if !media.IsSupported(source) {
			c.Post(func() { a.cloneUploadError.Set("不支持这种样本格式，请换一个音频或视频文件。") })
			return
		}
		// 选文件不再转码：只读时长、解开头一小段画波形，原文件直接用于试听。
		info := ""
		if duration, err := a.media.Duration(source); err == nil {
			info = model.FmtDuration(duration.Seconds())
		}
		peaks, err := a.media.PeaksSegment(source, cloneSamplePreviewSeconds)
		if err != nil {
			// 解不出波形通常意味着文件损坏：现在提醒，好过克隆时才报模糊的错。
			c.Post(func() {
				a.cloneUploadError.Set("这个文件读不出音频内容，可能已损坏，建议换一个样本。")
			})
			return
		}
		if peaks == nil {
			peaks = []media.Peak{}
		}
		c.Post(func() {
			a.releaseSample()
			a.cloneSample.Set(filepath.Base(source))
			a.samplePath.Set(source)
			a.sampleSourceOwned = false
			a.sampleInfo.Set(info)
			a.samplePeaks.Set(peaks)
			a.cloneUploadError.Set("")
			a.autoTranscribeCloneSample()
		})
	}()
}

func (a *app) previewCloneSample() {
	path := a.samplePath.Peek()
	if path == "" {
		ui.Current().Toast("请先上传样本")
		return
	}
	// 直接播放原文件：视频、mp3、m4a 都由解码器边读边播，无需先转成 WAV。
	player, err := a.media.Play(path)
	if err != nil {
		ui.Current().Toast("无法试听样本：" + err.Error())
		return
	}
	a.closeAudioPlayer()
	a.audioPlayer.Set(player)
	a.clonePreview.Set(true)
	c := ui.Current()
	player.OnEnd(func() {
		player.Close()
		c.Post(func() {
			a.clonePreview.Set(false)
			if a.audioPlayer.Peek() == player {
				a.audioPlayer.Set(nil)
			}
		})
	})
	player.Play()
}

func (a *app) saveClone() {
	name := strings.TrimSpace(a.cloneName.Peek())
	if name == "" {
		ui.Current().Toast("先给声音起个名字")
		return
	}
	family := familyFor(a.modelID.Peek())
	text := strings.TrimSpace(a.cloneSampleText.Peek())
	if text == "" && sampleTextRequiredForFamily(family) {
		ui.Current().Toast("CosyVoice 需要样本文本：填上参考音频里说的那句话，克隆才会对上文案")
		a.cloneError.Set("这个模型需要样本文本。把参考音频里说的那句话填进「样本文本」，克隆结果才能对上文案；不填的话生成的声音会不完整。")
		return
	}
	desc := strings.TrimSpace(a.cloneDesc.Peek())
	if desc == "" {
		desc = "我的克隆 · " + a.cloneLang.Peek()
	}
	list := append([]voice(nil), a.voices.Peek()...)
	id := ""
	for i := 1; ; i++ {
		cand := fmt.Sprintf("v%d", len(list)+i)
		exists := false
		for _, v := range list {
			if v.ID == cand {
				exists = true
				break
			}
		}
		if !exists {
			id = cand
			break
		}
	}
	refPath, err := a.ensureSampleRef()
	if err != nil {
		ui.Current().Toast("准备声音样本失败：" + err.Error())
		return
	}
	sampleData, err := os.ReadFile(refPath)
	if err != nil {
		ui.Current().Toast("读取样本失败：" + err.Error())
		return
	}
	savedSample := filepath.Join(a.userData, "engine", "voices", id, "ref.wav")
	if err := os.MkdirAll(filepath.Dir(savedSample), 0o700); err != nil {
		ui.Current().Toast("创建声音目录失败：" + err.Error())
		return
	}
	tmpSample := savedSample + ".partial"
	if err := os.WriteFile(tmpSample, sampleData, 0o600); err != nil {
		ui.Current().Toast("保存样本失败：" + err.Error())
		return
	}
	if err := os.Rename(tmpSample, savedSample); err != nil {
		_ = os.Remove(tmpSample)
		ui.Current().Toast("保存样本失败：" + err.Error())
		return
	}
	list = append(list, voice{
		ID: id, Name: name, Desc: desc, Lang: a.cloneLang.Peek(),
		Color: len(list) % len(speakerColors), Created: "刚刚", SamplePath: savedSample,
		SampleText: text,
		Peaks:      a.samplePeaks.Peek(),
	})
	a.voices.Set(list)
	a.persist()

	sid := a.cloneForSpeaker.Peek()
	a.closeClone()
	if sid != "" && a.cloneAssign.Peek() {
		a.updateSpeaker(sid, func(sp *speaker) { sp.VoiceID = id })
		a.selSpeaker.Set(sid)
		a.selLine.Set(0)
		ui.Current().Toast("已保存「" + name + "」，并分配到说话人")
		return
	}
	ui.Current().Toast("已保存「" + name + "」到声音库")
	if a.openID.Peek() == "" {
		a.page.Set(pageVoices)
	}
}
