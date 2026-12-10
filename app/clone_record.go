package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"DubMan/internal/model"

	"github.com/egoist/mygo/ui"
)

const (
	cloneByUpload     = 0
	cloneByRecord     = 1
	cloneRecordMax    = 30
	cloneRecordPrompt = "大家好，我是配音侠。现在录一段声音样本，用来克隆我的音色。"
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
	go func() {
		normalized := filepath.Join(a.userData, "runtime", fmt.Sprintf("clone-sample-%d.wav", time.Now().UnixNano()))
		quality, err := a.media.Convert(source, normalized)
		_ = os.Remove(source)
		if err != nil {
			c.Post(func() { a.recordError.Set("录音解码失败：" + err.Error()) })
			return
		}
		info := model.FmtDuration(quality.Duration.Seconds()) + " · 麦克风录音"
		if len(quality.Warnings) > 0 {
			info += " · " + strings.Join(quality.Warnings, "；")
		}
		c.Post(func() {
			if old := a.samplePath.Peek(); old != "" {
				_ = os.Remove(old)
			}
			a.cloneSample.Set("麦克风录音")
			a.samplePath.Set(normalized)
			a.sampleInfo.Set(info)
			a.samplePeaks.Set(quality.Peaks)
			a.cloneSampleText.Set(text)
			a.recordError.Set("")
			a.recordSeconds.Set(0)
			a.recordLevel.Set(0)
		})
	}()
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
