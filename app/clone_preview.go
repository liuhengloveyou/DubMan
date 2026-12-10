package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/engine"
	"DubMan/internal/media"

	"github.com/egoist/mygo/ui"
)

func (a *app) generateClonePreview() {
	if a.cloneSynthesis.Peek() {
		return
	}
	if a.samplePath.Peek() == "" {
		ui.Current().Toast("请先上传可读取的参考样本")
		return
	}
	if !a.modelAvailable.Peek() {
		a.cloneError.Set("尚未下载语音模型；可先保存声音，再到设置下载模型。")
		return
	}
	if !a.prepareEngine() {
		return
	}
	a.closeAudioPlayer()
	if oldPath := a.cloneResultPath.Peek(); oldPath != "" {
		_ = os.Remove(oldPath)
	}
	a.cloneResultPath.Set("")
	a.cloneError.Set("")
	a.cloneSynthesis.Set(true)
	ctx, cancel := context.WithCancel(context.Background())
	a.clonePreviewCancel = cancel
	a.clonePreviewJob++
	job := a.clonePreviewJob
	samplePath := a.samplePath.Peek()
	referenceText := strings.TrimSpace(a.cloneSampleText.Peek())
	language := a.cloneLang.Peek()
	family := familyFor(a.modelID.Peek())
	text := clonePreviewText(language)
	outputPath := filepath.Join(a.userData, "runtime", fmt.Sprintf("clone-preview-%d.wav", time.Now().UnixNano()))
	c := ui.Current()
	go func() {
		data, err := a.engine.Synthesize(ctx, engine.Synthesis{
			Text: text, ReferencePath: samplePath, ReferenceText: referenceText,
			Language: languageCode(language), ModelFamily: family, ModelID: "DubMan",
		})
		if err == nil {
			err = media.ValidateWAV(data)
		}
		if err == nil {
			_, err = media.WAVDuration(data)
		}
		if err == nil {
			if err = os.MkdirAll(filepath.Dir(outputPath), 0o700); err == nil {
				tmp := outputPath + ".partial"
				err = os.WriteFile(tmp, data, 0o600)
				if err == nil {
					err = os.Rename(tmp, outputPath)
				}
				if err != nil {
					_ = os.Remove(tmp)
				}
			}
		}
		c.Post(func() {
			if a.clonePreviewJob != job {
				_ = os.Remove(outputPath)
				return
			}
			a.clonePreviewCancel = nil
			a.cloneSynthesis.Set(false)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.cloneError.Set(err.Error())
				a.engineState.Set("failed")
				a.engineError.Set(err.Error())
				return
			}
			a.cloneResultPath.Set(outputPath)
			a.engineState.Set("ready")
			a.engineError.Set("")
			// 试听生成完直接播放，用户不用再找播放按钮。
			a.clonePreview.Set(false)
			a.playAudio(outputPath, "克隆试听")
		})
	}()
}

func (a *app) cancelClonePreview() {
	if a.clonePreviewCancel == nil {
		return
	}
	a.clonePreviewCancel()
	a.clonePreviewCancel = nil
	a.clonePreviewJob++
	a.cloneSynthesis.Set(false)
}

func (a *app) playClonePreview() {
	a.clonePreview.Set(false)
	a.playAudio(a.cloneResultPath.Peek(), "克隆试听")
}

func clonePreviewText(language string) string {
	switch language {
	case "粤语":
		return "你好，呢段系声音克隆试听。"
	case "英语":
		return "Hello, this is a voice cloning preview."
	case "日语":
		return "こんにちは、これは音声クローンの試聴です。"
	case "韩语":
		return "안녕하세요. 이것은 음성 복제 미리 듣기입니다."
	case "德语":
		return "Hallo, dies ist eine kurze Vorschau der geklonten Stimme."
	case "西班牙语":
		return "Hola, esta es una breve muestra de la voz clonada."
	case "法语":
		return "Bonjour, voici un aperçu de la voix clonée."
	case "意大利语":
		return "Ciao, questa è un'anteprima della voce clonata."
	case "俄语":
		return "Здравствуйте, это короткое прослушивание клонированного голоса."
	default:
		return "你好，这是一段声音克隆试听。"
	}
}
