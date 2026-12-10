package app

import (
	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/media"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *app) generateAll() {
	if a.generating.Peek() {
		return
	}
	cur := a.currentPeek()
	if !cur.AllVoiced() || cur.AllReady() {
		return
	}
	for _, ln := range cur.Lines {
		if strings.TrimSpace(ln.Text) == "" {
			ui.Current().Toast("请先补齐所有台词内容")
			return
		}
	}
	if !a.prepareEngine() {
		return
	}
	a.update(func(p *project) {
		for i := range p.Lines {
			ln := &p.Lines[i]
			if ln.Status == takeReady || ln.Status == takeWorking {
				continue
			}
			sp, _ := p.Speaker(ln.SpeakerID)
			if sp.VoiceID == "" {
				continue
			}
			ln.Status = takeWorking
			ln.TakeVoice, ln.TakePath, ln.TakeDuration = "", "", 0
			ln.TakeError = ""
		}
	})
	a.runGeneration(cur.ID, 0)
}

func (a *app) generateLine(id int) {
	ln, ok := a.currentPeek().LineByID(id)
	if !ok || strings.TrimSpace(ln.Text) == "" {
		ui.Current().Toast("请先填写台词内容")
		return
	}
	if !a.prepareEngine() {
		return
	}
	cur := a.currentPeek()
	a.update(func(p *project) {
		for i := range p.Lines {
			if p.Lines[i].ID != id {
				continue
			}
			sp, _ := p.Speaker(p.Lines[i].SpeakerID)
			if sp.VoiceID == "" || p.Lines[i].Status == takeWorking {
				return
			}
			p.Lines[i].Status = takeWorking
			p.Lines[i].TakeVoice, p.Lines[i].TakePath, p.Lines[i].TakeDuration = "", "", 0
			p.Lines[i].TakeError = ""
			return
		}
	})
	a.runGeneration(cur.ID, id)
}

func (a *app) prepareEngine() bool {
	if a.engine == nil {
		ui.Current().Toast("语音引擎尚未初始化")
		return false
	}
	modelPath := a.modelPath.Peek()
	if modelPath == "" {
		modelPath = a.downloader.Path(a.modelID.Peek())
		a.modelPath.Set(modelPath)
	}
	if _, err := os.Stat(modelPath); err != nil {
		a.engineState.Set("modelMissing")
		ui.Current().Toast("请先在设置中下载所选语音模型")
		return false
	}
	family, ok := download.ModelFamily(a.modelID.Peek())
	if !ok {
		ui.Current().Toast("所选模型无效，请在设置中重新选择")
		return false
	}
	a.engine.SetModel(modelPath, family, "DubMan")
	return true
}

func (a *app) runGeneration(projectID string, onlyLine int) {
	ctx, cancel := context.WithCancel(context.Background())
	a.generationCancel = cancel
	a.generating.Set(true)
	a.engineState.Set("starting")
	c := ui.Current()
	p, _ := findProject(a.projects.Peek(), projectID)
	lines := append([]line(nil), p.Lines...)
	voices := append([]voice(nil), a.voices.Peek()...)
	modelID := a.modelID.Peek()
	modelFamily := familyFor(modelID)
	go func() {
		devices, _, probeErr := a.engine.Probe(ctx)
		c.Post(func() {
			if probeErr != nil {
				a.engineError.Set(probeErr.Error())
				a.engineState.Set("CPU 后端（设备探测失败）")
			} else {
				a.engineDevices.Set(devices)
			}
		})
		if err := a.engine.Start(ctx); err != nil {
			if ctx.Err() != nil {
				c.Post(func() { a.resetRunning(projectID, onlyLine) })
				return
			}
			c.Post(func() {
				a.engineState.Set("failed")
				a.engineError.Set(err.Error())
				a.finishGeneration(projectID, onlyLine, err)
			})
			return
		}
		c.Post(func() {
			if probeErr == nil {
				a.engineState.Set("ready")
				a.engineError.Set("")
			} else {
				a.engineState.Set("CPU 后端（设备探测失败）")
			}
		})
		var firstErr error
		for _, ln := range lines {
			if onlyLine != 0 && ln.ID != onlyLine {
				continue
			}
			if ln.Status == takeReady || ln.Status == takeFailed {
				continue
			}
			select {
			case <-ctx.Done():
				c.Post(func() { a.resetRunning(projectID, onlyLine) })
				return
			default:
			}
			sp, ok := p.Speaker(ln.SpeakerID)
			if !ok {
				firstErr = errors.New("台词绑定的说话人不存在")
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, firstErr)
				continue
			}
			v, ok := findVoiceIn(voices, sp.VoiceID)
			if !ok || v.SamplePath == "" {
				firstErr = fmt.Errorf("说话人「%s」绑定的声音缺少有效样本", sp.Name)
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, firstErr)
				continue
			}
			if !safeTakeSegment(projectID) || !safeTakeSegment(v.ID) {
				firstErr = errors.New("项目或声音编号不安全，无法保存生成文件")
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, firstErr)
				continue
			}
			data, err := a.engine.Synthesize(ctx, engine.Synthesis{
				Text: ln.Text, ReferencePath: v.SamplePath, ReferenceText: v.SampleText,
				Language: languageCode(v.Lang), ModelFamily: modelFamily, ModelID: "DubMan",
			})
			if ctx.Err() != nil {
				c.Post(func() { a.resetRunning(projectID, onlyLine) })
				return
			}
			if err == nil {
				err = media.ValidateWAV(data)
			}
			var duration time.Duration
			if err == nil {
				duration, err = media.WAVDuration(data)
			}
			takePath := filepath.Join(a.userData, "takes", projectID, fmt.Sprintf("%d-%s.wav", ln.ID, v.ID))
			if err == nil {
				if err = os.MkdirAll(filepath.Dir(takePath), 0o700); err == nil {
					tmp := takePath + ".partial"
					err = os.WriteFile(tmp, data, 0o600)
					if err != nil {
						_ = os.Remove(tmp)
					} else {
						_ = os.Remove(takePath)
						err = os.Rename(tmp, takePath)
						if err != nil {
							_ = os.Remove(tmp)
						}
					}
				}
			}
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, err)
				continue
			}
			a.postTakeResult(c, projectID, ln.ID, v.ID, takePath, duration.Seconds(), nil)
		}
		c.Post(func() { a.finishGeneration(projectID, onlyLine, firstErr) })
	}()
}

func safeTakeSegment(value string) bool {
	return value != "" && value != "." && value != ".." && !strings.ContainsAny(value, `/\`)
}

func familyFor(id string) string {
	family, _ := download.ModelFamily(id)
	return family
}

func languageCode(lang string) string {
	switch strings.ToLower(lang) {
	case "中文", "普通话":
		return "zh"
	case "粤语":
		return "yue"
	case "英语", "英文":
		return "en"
	case "日语", "日本語":
		return "ja"
	case "韩语", "한국어":
		return "ko"
	case "德语":
		return "de"
	case "西班牙语":
		return "es"
	case "法语":
		return "fr"
	case "意大利语":
		return "it"
	case "俄语":
		return "ru"
	default:
		return "zh"
	}
}

func findVoiceIn(voices []voice, id string) (voice, bool) {
	for _, v := range voices {
		if v.ID == id {
			return v, true
		}
	}
	return voice{}, false
}

func (a *app) postTakeResult(c *ui.Context, projectID string, lineID int, voiceID, path string, duration float64, resultErr error) {
	c.Post(func() {
		list := append([]project(nil), a.projects.Peek()...)
		for i := range list {
			if list[i].ID != projectID {
				continue
			}
			for j := range list[i].Lines {
				ln := &list[i].Lines[j]
				if ln.ID != lineID || ln.Status != takeWorking {
					continue
				}
				if resultErr != nil {
					ln.Status, ln.TakeError = takeFailed, resultErr.Error()
				} else {
					ln.Status, ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeError = takeReady, voiceID, path, duration, ""
				}
				a.projects.Set(list)
				a.persist()
				return
			}
		}
	})
}

func (a *app) resetRunning(projectID string, onlyLine int) {
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID != projectID {
			continue
		}
		for j := range list[i].Lines {
			ln := &list[i].Lines[j]
			if ln.Status == takeWorking && (onlyLine == 0 || ln.ID == onlyLine) {
				ln.Status, ln.TakeError = takePending, ""
			}
		}
	}
	a.projects.Set(list)
	a.persist()
}

func (a *app) finishGeneration(projectID string, onlyLine int, runErr error) {
	if a.generationCancel != nil {
		a.generationCancel()
		a.generationCancel = nil
	}
	a.resetRunning(projectID, onlyLine)
	a.generating.Set(false)
	if runErr != nil {
		ui.Current().Toast("生成失败：" + runErr.Error())
		return
	}
	ui.Current().Toast("配音生成完成")
}
