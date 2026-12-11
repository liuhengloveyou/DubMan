package app

import (
	"fmt"

	"os"

	"path/filepath"

	"strings"
	"time"

	"DubMan/internal/media"

	"DubMan/internal/model"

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
				ui.Box().
					Style(s.Height(26), s.Width(s.Fill)).
					Draw(func(pt *ui.Painter, r ui.Rect) {
						drawAudioPeaks(pt, r, a.samplePeaks.Peek(), speakerColor(0).Alpha(0.8), s.RGBA(25, 28, 35, 0.13))
					})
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
		ui.Text("样本台词（可选）").Style(label)
		ui.TextArea(a.cloneSampleText).Lines(2, 3).
			Placeholder("样本里念的那句话，例如：大家好，欢迎来到我的频道。").
			Label("声音样本的对应台词").
			Style(s.Width(s.Fill), s.FontSize(fsMicro), s.LineHeight(1.45), s.Padding(8), s.Radius(8), s.BorderWidth(1), s.BorderColor(rule))
		ui.Text("引擎用这句原文对照样本音频，填了克隆效果更准。").Style(s.FontSize(fsMicro), s.TextColor(ink3))
	})

	// 克隆试听（可选）：用样本现场生成一句，完成后自动播放。
	ui.Column().Style(s.Padding(12), s.Gap(10), s.Radius(10), s.Background(canvas)).Children(func() {
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("克隆试听").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink))
				pill("可选", ink3, line2)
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
				said := "试听会念「" + clonePreviewText(a.cloneLang.Get()) + "」"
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
		peaks, _ := a.media.PeaksSegment(source, cloneSamplePreviewSeconds)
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
	savedSample := filepath.Join(a.userData, "voices", id, "ref.wav")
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
		SampleText: strings.TrimSpace(a.cloneSampleText.Peek()),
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
