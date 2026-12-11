package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/media"
	"DubMan/internal/model"

	"github.com/egoist/mygo/ui"
)

const (
	cloneByUpload     = 0
	cloneByRecord     = 1
	cloneRecordMax    = 30
	cloneRecordPrompt = "大家好，我是配音侠。现在我来录一段声音样本，用来克隆我的音色。无论是讲故事、解说视频，还是配上喜怒哀乐的情绪，我都希望它听起来像我的声音一样自然。接下来我会用平稳的语速，把这段话完整地念一遍。"
)

func (a *app) startCloneRecording() {
	if a.recorder == nil {
		a.recordError.Set("当前系统不支持麦克风录音，请改用上传文件。")
		return
	}
	text := strings.TrimSpace(a.cloneRecordText.Peek())
	if text == "" {
		a.recordError.Set("请先填写要朗读的文字。")
		return
	}
	if a.recordPath != "" {
		return
	}
	path := filepath.Join(a.userData, "runtime", fmt.Sprintf("clone-record-%d.wav", time.Now().UnixNano()))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		a.recordError.Set("创建录音目录失败：" + err.Error())
		return
	}
	if err := a.recorder.Start(path); err != nil {
		a.recordError.Set("无法开始录音：" + err.Error())
		return
	}
	a.recordPath = path
	a.recording.Set(true)
	a.recordError.Set("")
	a.recordSeconds.Set(0)
	a.recordLevel.Set(0)

	ctx, cancel := context.WithCancel(context.Background())
	a.recordCancel = cancel
	a.recordJob++
	job := a.recordJob
	c := ui.Current()
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		start := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				seconds := time.Since(start).Seconds()
				c.Post(func() {
					if a.recordJob != job {
						return
					}
					a.recordSeconds.Set(seconds)
					if a.recorder != nil {
						a.recordLevel.Set(a.recorder.Level())
					}
					if seconds >= cloneRecordMax {
						a.stopCloneRecording()
					}
				})
			}
		}
	}()
}

func (a *app) stopCloneRecording() {
	if a.recordPath == "" || a.recorder == nil {
		return
	}
	if a.recordCancel != nil {
		a.recordCancel()
		a.recordCancel = nil
	}
	a.recordJob++
	a.recording.Set(false)
	if err := a.recorder.Stop(); err != nil {
		_ = os.Remove(a.recordPath)
		a.recordPath = ""
		a.recordError.Set("保存录音失败：" + err.Error())
		return
	}
	source, text := a.recordPath, strings.TrimSpace(a.cloneRecordText.Peek())
	a.recordPath = ""
	c := ui.Current()
	// 录音本身就是 WAV，直接作为样本使用，不转码；参考 WAV 按需再生成。
	info := ""
	if duration, err := a.media.Duration(source); err == nil {
		info = model.FmtDuration(duration.Seconds())
	}
	info += " · 麦克风录音"
	peaks, perr := a.media.PeaksSegment(source, cloneSamplePreviewSeconds)
	if peaks == nil {
		peaks = []media.Peak{}
	}
	if perr != nil {
		// 录音自己生成的 WAV 一般不会坏；解不出来就在界面上提醒。
		c.Post(func() { a.cloneUploadError.Set("录音波形解析失败：" + perr.Error()) })
	}
	c.Post(func() {
		a.releaseSample()
		a.cloneSample.Set("麦克风录音")
		a.samplePath.Set(source)
		a.sampleSourceOwned = true
		a.sampleInfo.Set(info)
		a.samplePeaks.Set(peaks)
		a.cloneSampleText.Set(text)
		a.recordError.Set("")
		a.recordSeconds.Set(0)
		a.recordLevel.Set(0)
		a.autoTranscribeCloneSample()
	})
}

func (a *app) toggleCloneRecording() {
	if a.recording.Peek() {
		a.stopCloneRecording()
		return
	}
	a.startCloneRecording()
}

func (a *app) cancelCloneRecording() {
	if a.recordCancel != nil {
		a.recordCancel()
		a.recordCancel = nil
	}
	a.recordJob++
	a.recording.Set(false)
	a.recordSeconds.Set(0)
	a.recordLevel.Set(0)
	if a.recorder != nil && a.recorder.Recording() {
		_ = a.recorder.Stop()
	}
	if a.recordPath != "" {
		_ = os.Remove(a.recordPath)
		a.recordPath = ""
	}
}

func (a *app) recordClock() string {
	seconds := int(a.recordSeconds.Get())
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}
