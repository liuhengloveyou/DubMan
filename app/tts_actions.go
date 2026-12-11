package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"DubMan/internal/engine"
	"DubMan/internal/media"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const ttsMaxChars = 3000

// ttsDefaultText 是朗读框的默认文案，用来介绍产品，也让新用户可直接点「生成语音」体验。
const ttsDefaultText = "配音侠是一款本地运行的视频配音桌面应用。导入视频后，添加说话人和台词，再用上传的声音样本克隆音色，就能逐句生成配音。文字与声音都只在本机处理，不会上传。"

// pickTTSVoice 返回选中的声音；没有明确选择时用声音库第一个。
func pickTTSVoice(list []voice, id string) *voice {
	if id != "" {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
	}
	if len(list) > 0 {
		return &list[0]
	}
	return nil
}

// ttsLanguage 返回当前声音的样本语言：文本语言跟随声音，不单独提供选择。
func (a *app) ttsLanguage() string {
	v := pickTTSVoice(a.voices.Peek(), a.ttsVoiceID.Peek())
	if v == nil {
		return "中文"
	}
	if v.Lang == "" {
		return "中文"
	}
	return v.Lang
}

// ttsBlockReason 按优先级返回「生成语音」的禁用原因，空串表示可以生成。
// 界面在按钮旁显示这条原因，而不是只靠 tooltip。
func (a *app) ttsBlockReason() string {
	switch {
	case len(a.voices.Get()) == 0:
		return "声音库是空的，先克隆一个音色"
	case strings.TrimSpace(a.ttsText.Get()) == "":
		return "输入要朗读的文字"
	case a.ttsVoiceID.Get() == "":
		return "从右侧选择一个声音"
	}
	v := pickTTSVoice(a.voices.Peek(), a.ttsVoiceID.Peek())
	switch {
	case v == nil:
		return "从右侧选择一个声音"
	case v.SamplePath == "":
		return "所选声音缺少样本，请重新克隆后再生成"
	case !a.modelAvailable.Get():
		return "需先选择并下载模型后才能生成"
	default:
		return ""
	}
}

// watchTTS 在文字/声音变化时丢弃上一次的结果，避免把旧音频当成新文本的结果。
func (a *app) watchTTS() {
	// 声音库有内容时默认选第一个，省去用户多一步操作。
	ui.Watch(func() string {
		vs := a.voices.Get()
		if len(vs) == 0 {
			return ""
		}
		return fmt.Sprintf("%d:%s", len(vs), vs[0].ID)
	}, func(_, _ string) {
		if a.ttsVoiceID.Peek() == "" {
			if vs := a.voices.Peek(); len(vs) > 0 {
				a.ttsVoiceID.Set(vs[0].ID)
			}
		}
	})
	// 文字/声音变了，上一次结果就不再对应，清掉避免误用。
	ui.Watch(func() string {
		return a.ttsText.Get() + "\x00" + a.ttsVoiceID.Get()
	}, func(_, prev string) {
		if prev == "" {
			return // 首次渲染不算编辑
		}
		a.clearTTSResult()
	})
}

func (a *app) generateTTS() {
	if a.ttsWorking.Peek() {
		return
	}
	text := strings.TrimSpace(a.ttsText.Peek())
	if text == "" {
		ui.Current().Toast("请先输入要转换的文字")
		return
	}
	if utf8.RuneCountInString(text) > ttsMaxChars {
		ui.Current().Toast(fmt.Sprintf("最多输入 %d 个字，请精简后再试", ttsMaxChars))
		return
	}
	v := pickTTSVoice(a.voices.Peek(), a.ttsVoiceID.Peek())
	if v == nil {
		ui.Current().Toast("请先在声音库克隆一个声音")
		return
	}
	if v.SamplePath == "" {
		ui.Current().Toast("所选声音缺少有效样本，请重新克隆")
		return
	}
	if !a.modelAvailable.Peek() {
		ui.Current().Toast("请先在设置中下载语音模型")
		return
	}
	if !a.prepareEngine() {
		return
	}

	a.stopTTSSample()
	a.clearTTSResult()
	a.ttsError.Set("")
	a.ttsWorking.Set(true)
	a.ttsJob++
	job := a.ttsJob
	ctx, cancel := context.WithCancel(context.Background())
	a.ttsCancel = cancel

	voiceID, refPath, refText := v.ID, v.SamplePath, v.SampleText
	lang := v.Lang
	if lang == "" {
		lang = "中文"
	}
	family := familyFor(a.modelID.Peek())
	out := filepath.Join(a.userData, "tts", fmt.Sprintf("tts-%s-%d.wav", voiceID, time.Now().UnixNano()))
	c := ui.Current()

	go func() {
		data, err := a.engine.Synthesize(ctx, engine.Synthesis{
			Text: text, ReferencePath: refPath, ReferenceText: refText,
			Language: languageCode(lang), ModelFamily: family, ModelID: "DubMan",
		})
		var duration float64
		var peaks []media.Peak
		if err == nil {
			err = media.ValidateWAV(data)
		}
		if err == nil {
			var d time.Duration
			d, err = media.WAVDuration(data)
			duration = d.Seconds()
		}
		if err == nil {
			err = os.MkdirAll(filepath.Dir(out), 0o700)
		}
		if err == nil {
			tmp := out + ".partial"
			if writeErr := os.WriteFile(tmp, data, 0o600); writeErr != nil {
				err = writeErr
				_ = os.Remove(tmp)
			} else if renameErr := os.Rename(tmp, out); renameErr != nil {
				err = renameErr
				_ = os.Remove(tmp)
			}
		}
		if err == nil && a.media != nil {
			peaks, _ = a.media.Peaks(out)
		}

		c.Post(func() {
			if a.ttsJob != job {
				_ = os.Remove(out)
				return
			}
			a.ttsCancel = nil
			a.ttsWorking.Set(false)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.ttsError.Set(err.Error())
				a.engineState.Set("failed")
				a.engineError.Set(err.Error())
				return
			}
			a.ttsResultPath.Set(out)
			a.ttsDuration.Set(duration)
			a.ttsPeaks.Set(peaks)
			a.ttsError.Set("")
			a.engineState.Set("ready")
			a.engineError.Set("")
			a.playAudio(out, "语音")
		})
	}()
}

func (a *app) cancelTTS() {
	if a.ttsCancel == nil {
		return
	}
	a.ttsCancel()
	a.ttsCancel = nil
	a.ttsJob++
	a.ttsWorking.Set(false)
}

// clearTTSResult 删除内部临时音频并清空结果状态。
func (a *app) clearTTSResult() {
	if path := a.ttsResultPath.Peek(); path != "" {
		// 可能正在播放：先停掉播放器再删文件。
		a.closeAudioPlayer()
		_ = os.Remove(path)
	}
	a.ttsResultPath.Set("")
	a.ttsDuration.Set(0)
	a.ttsPeaks.Set(nil)
}

// resultPlaying 报告生成结果是否正在播放，用于按钮切换。
func (a *app) resultPlaying() bool {
	return a.ttsResultPath.Get() != "" && a.ttsSampleID.Get() == "" && a.audioPlayer.Get() != nil
}

// toggleTTSResult 播放/停止生成的结果。
func (a *app) toggleTTSResult() {
	if a.resultPlaying() {
		a.closeAudioPlayer()
		return
	}
	a.playAudio(a.ttsResultPath.Peek(), "语音")
}

// saveTTS 把生成的音频另存到用户指定位置。
func (a *app) saveTTS() {
	src := a.ttsResultPath.Peek()
	if src == "" {
		return
	}
	defaultPath := filepath.Join(expandHome(a.exportDir.Peek()), "文本转语音.wav")
	c := ui.Current()
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "保存语音",
			DefaultPath: defaultPath,
			Filters:     []mygo.FileFilter{{Name: "WAV 音频", Extensions: []string{"wav"}}},
		})
		if err != nil || path == "" {
			return
		}
		data, err := os.ReadFile(src)
		if err != nil {
			c.Post(func() { c.Toast("读取音频失败：" + err.Error()) })
			return
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			c.Post(func() { c.Toast("创建目录失败：" + err.Error()) })
			return
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			c.Post(func() { c.Toast("保存失败：" + err.Error()) })
			return
		}
		c.Post(func() { c.Toast("已保存：" + filepath.Base(path)) })
	}()
}

func (a *app) clearTTSInput() {
	a.ttsText.Set("")
	a.ttsError.Set("")
}

// toggleTTSSample 试听/停止所选声音的样本；同一时刻只播一段。
func (a *app) toggleTTSSample(v voice) {
	if a.ttsSampleID.Peek() == v.ID {
		a.closeAudioPlayer()
		a.ttsSampleID.Set("")
		return
	}
	if v.SamplePath == "" {
		ui.Current().Toast("这个声音缺少有效的样本")
		return
	}
	a.closeAudioPlayer()
	player, err := a.media.Play(v.SamplePath)
	if err != nil {
		ui.Current().Toast("无法播放声音样本：" + err.Error())
		return
	}
	a.audioPlayer.Set(player)
	a.ttsSampleID.Set(v.ID)
	c := ui.Current()
	player.OnEnd(func() {
		player.Close()
		c.Post(func() {
			if a.audioPlayer.Peek() == player {
				a.audioPlayer.Set(nil)
			}
			if a.ttsSampleID.Peek() == v.ID {
				a.ttsSampleID.Set("")
			}
		})
	})
	player.Play()
}

// stopTTSSample 离开页面或生成前停掉正在试听的样本。
func (a *app) stopTTSSample() {
	if a.ttsSampleID.Peek() == "" {
		return
	}
	a.closeAudioPlayer()
	a.ttsSampleID.Set("")
}

// ttsSamplePlaying 报告某个声音是否正在试听。
func (a *app) ttsSamplePlaying(id string) bool {
	return a.ttsSampleID.Get() == id && a.audioPlayer.Get() != nil
}
