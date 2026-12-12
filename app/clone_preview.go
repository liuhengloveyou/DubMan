package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/engine"
	"DubMan/internal/jobs"
	"DubMan/internal/media"

	"github.com/egoist/mygo/ui"
)

func (a *app) generateClonePreview() {
	if a.cloneSynthesis.Peek() {
		return
	}
	refPath, err := a.ensureSampleRef()
	if err != nil {
		a.cloneError.Set(err.Error())
		return
	}
	if !a.modelAvailable.Peek() {
		a.cloneError.Set("尚未下载语音模型；可先保存声音，再到设置下载模型。")
		return
	}
	referenceText := strings.TrimSpace(a.cloneSampleText.Peek())
	if referenceText == "" && sampleTextRequiredForFamily(familyFor(a.modelID.Peek())) {
		a.cloneError.Set("CosyVoice 需要样本文本：把参考音频里说的那句话填进「样本文本」，试听才能对上文案。")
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
	language := a.cloneLang.Peek()
	family := familyFor(a.modelID.Peek())
	text := clonePreviewText(language)
	outputPath := filepath.Join(a.userData, "runtime", fmt.Sprintf("clone-preview-%d.wav", time.Now().UnixNano()))
	c := ui.Current()
	go func() {
		data, err := a.synthesizeTask(ctx, engine.Synthesis{
			Text: text, ReferencePath: refPath, ReferenceText: referenceText,
			Language: languageCode(language), ModelFamily: family, ModelID: "DubMan",
		}, "", jobs.PriorityForeground)
		var duration time.Duration
		if err == nil {
			err = media.ValidateWAV(data)
		}
		if err == nil {
			duration, err = media.WAVDuration(data)
		}
		// 引擎偶尔会返回极短的坏结果（音色没有真正克隆上）：
		// 试听文本很长却只有不到 1.5 秒时，当作失败并给出可操作的提示。
		if err == nil && duration < 1500*time.Millisecond &&
			len([]rune(text)) >= 20 {
			err = fmt.Errorf("克隆试听只有 %.1f 秒；通常是参考样本太短、太吵，或缺了样本文本——换一段清晰的人声样本（5–30 秒）并填好样本文本再试", duration.Seconds())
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

// clonePreviewText 是克隆试听念的文本，长度约半分钟的语音，
// 念得长一些才能听出音色的语气、节奏和停顿。
func clonePreviewText(language string) string {
	switch language {
	case "粤语":
		return "你好，呢段系声音克隆嘅试听。下面会念耐少少嘅一段话，等你听清楚把声嘅效果：语气、节奏，仲有句子之间嘅停顿。把声有嘅温柔，有嘅明亮，亦有啲比较低沉。希望呢段试听可以帮到你。"
	case "英语":
		return "Hello, this is a voice cloning preview. I will read a slightly longer passage, so you can really hear how this voice sounds: the tone, the pacing, and the small pauses between sentences. Every voice is a little different. Some are warm, some are bright, and some are deeper. I hope this preview helps you decide if it is the right fit."
	case "日语":
		return "こんにちは、これは音声クローンの試聴です。もう少し長い文章を読み上げますので、声の感じ、話す速さ、文と文の間のつながりを確かめてみてください。声にはそれぞれ個性があって、柔らかい声もあれば、明るい声、低い声もあります。この試聴がお役に立てばうれしいです。"
	case "韩语":
		return "안녕하세요, 이것은 음성 복제 미리 듣기입니다. 조금 더 긴 문장을 읽어 보겠습니다. 목소리의 느낌과 말하는 속도, 문장 사이의 연결을 확인해 보세요. 목소리마다 개성이 있어서 부드러운 목소리도 있고, 밝은 목소리, 낮은 목소리도 있습니다. 이 미리 듣기가 도움이 되길 바랍니다."
	case "德语":
		return "Hallo, dies ist eine Vorschau der geklonten Stimme. Ich lese einen etwas längeren Text vor, damit du den Klang gut beurteilen kannst: den Ton, das Tempo und die Pausen zwischen den Sätzen. Jede Stimme ist anders. Manche klingen warm, manche hell, manche dunkler. Ich hoffe, diese Vorschau hilft dir weiter."
	case "西班牙语":
		return "Hola, esta es una muestra de la voz clonada. Voy a leer un texto un poco más largo para que puedas apreciar mejor cómo suena: el tono, el ritmo y las pausas entre las frases. Cada voz tiene su propio carácter. Algunas suenan cálidas, otras brillantes y otras más graves. Espero que esta muestra te resulte útil."
	case "法语":
		return "Bonjour, voici un aperçu de la voix clonée. Je vais lire un texte un peu plus long, pour que vous puissiez bien juger le résultat : le ton, le rythme et les pauses entre les phrases. Chaque voix a son caractère. Certaines sont chaleureuses, d'autres brillantes, d'autres plus graves. J'espère que cet aperçu vous sera utile."
	case "意大利语":
		return "Ciao, questa è un'anteprima della voce clonata. Leggerò un testo un po' più lungo, così potrai giudicare meglio il risultato: il tono, il ritmo e le pause tra le frasi. Ogni voce ha il suo carattere. Alcune sono calde, altre brillanti, altre più gravi. Spero che questa anteprima ti sia utile."
	case "俄语":
		return "Здравствуйте, это пробное прослушивание клонированного голоса. Я прочитаю текст чуть длиннее, чтобы вы могли лучше оценить результат: тембр, темп и паузы между фразами. У каждого голоса свой характер. Одни звучат мягко, другие ярко, третьи ниже. Надеюсь, это прослушивание вам поможет."
	default:
		return "你好，这是一段声音克隆的试听。接下来我会念一段稍微长一点的话，这样你可以更完整地听出这个音色的效果：语气、节奏，还有句子之间的停顿。每个人的声音都不太一样，有的温和，有的明亮，也有的低沉。希望这段试听能帮上你的忙。"
	}
}

// previewQuoteRunes 限制试听说明里引用的字数，太长的句子展示时截断。
const previewQuoteRunes = 24

// clonePreviewTextQuote 返回展示用的试听文本：太长时截断加省略号，
// 不影响实际生成时念全文。
func clonePreviewTextQuote(language string) string {
	text := []rune(clonePreviewText(language))
	if len(text) <= previewQuoteRunes {
		return string(text)
	}
	return string(text[:previewQuoteRunes]) + "……"
}
