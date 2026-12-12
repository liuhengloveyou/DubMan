package app

import (
	"DubMan/internal/download"
	"DubMan/internal/engine"
	"DubMan/internal/jobs"
	"DubMan/internal/media"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// generateSpeaker 是「按说话人换声音」的生成入口：一个角色一个声音，
// 点一次把该角色所有台词按顺序生成，完成后合成一条新的音轨版本。
func (a *app) generateSpeaker(sid string) {
	if a.generating.Peek() {
		return
	}
	cur := a.currentPeek()
	sp, ok := cur.Speaker(sid)
	if !ok {
		return
	}
	if sp.VoiceID == "" {
		ui.Current().Toast("先给这个角色选择声音")
		return
	}
	pending := 0
	for _, ln := range cur.Lines {
		if ln.SpeakerID != sid || strings.TrimSpace(ln.Text) == "" {
			continue
		}
		pending++
	}
	if pending == 0 {
		ui.Current().Toast("这个角色还没有台词")
		return
	}
	if !a.prepareEngine() {
		return
	}
	a.runGeneration(cur.ID, 0, sid, false)
}

func (a *app) generateLine(id int) {
	// 生成是全局串行的（单引擎）：批量进行中不允许再插队单句，
	// 否则两个 run 会互相覆盖取消函数、中途互相打断。
	if a.generating.Peek() {
		ui.Current().Toast("正在生成配音，等这轮结束再生成这一句")
		return
	}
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
	a.runGeneration(cur.ID, id, "", true)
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

// runGeneration 按顺序合成范围内还没生成的句子；输入没变的已生成句子
// 直接复用现有音频，不重复烧 GPU。onlyLine / onlySpeaker 为空表示全项目。
func (a *app) runGeneration(projectID string, onlyLine int, onlySpeaker string, force bool) {
	// 每次点生成都重新来过：删掉本轮范围内上一轮的配音文件和临时残留，
	// 清空句子状态。这样进度从 0 逐句推进，不会一进来就是满格。
	a.clearTakesForGeneration(projectID, onlyLine, onlySpeaker)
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
	synthesized := 0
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
				c.Post(func() { a.resetRunning(projectID, onlyLine, onlySpeaker) })
				return
			}
			c.Post(func() {
				a.engineState.Set("failed")
				a.engineError.Set(err.Error())
				a.finishGeneration(projectID, onlyLine, onlySpeaker, synthesized, err)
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
			if onlySpeaker != "" && ln.SpeakerID != onlySpeaker {
				continue
			}
			if strings.TrimSpace(ln.Text) == "" {
				// 空台词是占位行，不送给引擎。
				continue
			}
			select {
			case <-ctx.Done():
				c.Post(func() { a.resetRunning(projectID, onlyLine, onlySpeaker) })
				return
			default:
			}
			sp, ok := p.Speaker(ln.SpeakerID)
			if !ok {
				firstErr = errors.New("台词绑定的说话人不存在")
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, "", firstErr)
				continue
			}
			v, ok := findVoiceIn(voices, sp.VoiceID)
			if !ok || v.SamplePath == "" {
				firstErr = fmt.Errorf("说话人「%s」绑定的声音缺少有效样本", sp.Name)
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, "", firstErr)
				continue
			}
			if !safeTakeSegment(projectID) || !safeTakeSegment(v.ID) {
				firstErr = errors.New("项目或声音编号不安全，无法保存生成文件")
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, "", firstErr)
				continue
			}
			// 输入（文本+声音+模型）没变、音频还在：直接复用，不重复合成。
			// 想要同一句话的另一种读法，用单句的「重新生成这一句」（force）。
			sig := takeSignature(ln, v, modelID)
			if !force && ln.Status == takeReady && ln.TakeSig == sig && fileExists(ln.TakePath) {
				continue
			}
			// 一次只有当前这句处于生成中：时间线上是一遍扫过的进度，
			// 而不是所有块同时标成生成中。
			c.Post(func() { a.markLineWorking(projectID, ln.ID) })
			data, err := a.synthesizeTask(ctx, engine.Synthesis{
				Text: ln.Text, ReferencePath: v.SamplePath, ReferenceText: v.SampleText,
				Language: languageCode(v.Lang), ModelFamily: modelFamily, ModelID: "DubMan",
			}, taskKey(projectID, "line", ln.ID), jobs.PriorityBatch)
			if ctx.Err() != nil {
				c.Post(func() { a.resetRunning(projectID, onlyLine, onlySpeaker) })
				return
			}
			if errors.Is(err, jobs.ErrCoalesced) {
				// 同句的更新请求已接管：本任务不写入结果，也不把句子留在"生成中"。
				c.Post(func() { a.resetRunning(projectID, ln.ID, "") })
				continue
			}
			if err == nil {
				err = media.ValidateWAV(data)
			}
			var duration time.Duration
			if err == nil {
				duration, err = media.WAVDuration(data)
			}
			// 引擎偶尔返回极短的坏结果（音色没克隆上，读不出文案）：
			// 文案不短而音频不足 1 秒时，按失败处理并给出可操作的提示。
			if err == nil && duration < time.Second &&
				len([]rune(ln.Text)) >= 8 {
				err = fmt.Errorf("生成结果只有 %.1f 秒；通常是声音样本太短、太吵或缺了样本文本——到角色标签里检查样本后重试", duration.Seconds())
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
				a.postTakeResult(c, projectID, ln.ID, "", "", 0, "", err)
				continue
			}
			synthesized++
			a.postTakeResult(c, projectID, ln.ID, v.ID, takePath, duration.Seconds(), sig, nil)
		}
		c.Post(func() { a.finishGeneration(projectID, onlyLine, onlySpeaker, synthesized, firstErr) })
	}()
}

// clearTakesForGeneration 在每轮生成开始前调用：删除本轮范围内上一次生成的
// 配音文件与临时残留（含中断遗留的 .partial），并清空这些句子的结果状态。
// 这样每次点「生成」都是从零开始，进度条也随逐句合成从 0 推进到 100%。
// onlyLine / onlySpeaker 与 runGeneration 一致：0 / 空表示整项目。
func (a *app) clearTakesForGeneration(projectID string, onlyLine int, onlySpeaker string) {
	list := append([]project(nil), a.projects.Peek()...)
	changed := false
	for i := range list {
		if list[i].ID != projectID {
			continue
		}
		dir := filepath.Join(a.userData, "takes", projectID)
		for j := range list[i].Lines {
			ln := &list[i].Lines[j]
			if onlyLine != 0 && ln.ID != onlyLine {
				continue
			}
			if onlySpeaker != "" && ln.SpeakerID != onlySpeaker {
				continue
			}
			// 删除当前绑定声音对应的成稿与临时文件；文件名是 {lineID}-{voiceID}.wav，
			// 声音换过会留下旧 voiceID 的文件，这里用行号前缀一并清掉，避免堆积。
			if ln.TakePath != "" {
				_ = os.Remove(ln.TakePath)
				_ = os.Remove(ln.TakePath + ".partial")
			}
			if entries, err := os.ReadDir(dir); err == nil {
				prefix := fmt.Sprintf("%d-", ln.ID)
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), prefix) {
						_ = os.Remove(filepath.Join(dir, e.Name()))
					}
				}
			}
			if ln.Status != takePending || ln.TakePath != "" || ln.TakeSig != "" || ln.TakeError != "" || ln.TakeDuration != 0 || ln.TakeVoice != "" {
				ln.Status, ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeSig, ln.TakeError = takePending, "", "", 0, "", ""
				changed = true
			}
		}
	}
	// 状态变了才写回，避免无意义地触发整棵 UI 重绘与落盘。
	if changed {
		a.projects.Set(list)
		a.persist()
	}
}

// takeSignature 是决定一句配音结果的全部输入：文本、声音（样本文件、
// 样本文本、语言）和模型。签名没变，合成结果就没必要重做。
func takeSignature(ln line, v voice, modelID string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s", ln.Text, v.ID, v.SampleText, v.Lang, modelID)
	if st, err := os.Stat(v.SamplePath); err == nil {
		fmt.Fprintf(h, "%d\x00%d", st.Size(), st.ModTime().UnixNano())
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// markLineWorking 把一句话标记为生成中（清掉上一轮的结果）。
// 只在合成它的前后调用，时间线上同一时刻只有一句是生成中。
func (a *app) markLineWorking(projectID string, lineID int) {
	a.update(func(p *project) {
		for i := range p.Lines {
			ln := &p.Lines[i]
			if ln.ID != lineID {
				continue
			}
			ln.Status = takeWorking
			ln.TakeVoice, ln.TakePath, ln.TakeDuration = "", "", 0
			ln.TakeError = ""
			return
		}
	})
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

func (a *app) postTakeResult(c *ui.Context, projectID string, lineID int, voiceID, path string, duration float64, sig string, resultErr error) {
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
					ln.Status, ln.TakeVoice, ln.TakePath, ln.TakeDuration, ln.TakeSig, ln.TakeError = takeReady, voiceID, path, duration, sig, ""
					// 生成结果同时成为时间轴素材：创建/更新 Asset 与 Clip，
					// 记录真实时长与对齐结果，不静默截断到台词结束位置。
					a.syncTakesToTimeline(&list[i])
				}
				a.projects.Set(list)
				a.persist()
				return
			}
		}
	})
}

func (a *app) resetRunning(projectID string, onlyLine int, onlySpeaker string) {
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID != projectID {
			continue
		}
		for j := range list[i].Lines {
			ln := &list[i].Lines[j]
			if ln.Status != takeWorking {
				continue
			}
			if onlyLine != 0 && ln.ID != onlyLine {
				continue
			}
			if onlySpeaker != "" && ln.SpeakerID != onlySpeaker {
				continue
			}
			ln.Status, ln.TakeError = takePending, ""
		}
	}
	a.projects.Set(list)
	a.persist()
}

// finishGeneration 在整轮结束后收尾：有新合成的句子才追加一条音轨版本
// （全部复用时音轨内容也不会变，不新增）；失败时报告第一个错误。
func (a *app) finishGeneration(projectID string, onlyLine int, onlySpeaker string, synthesized int, runErr error) {
	if a.generationCancel != nil {
		a.generationCancel()
		a.generationCancel = nil
	}
	a.resetRunning(projectID, onlyLine, onlySpeaker)
	a.generating.Set(false)
	// 有新合成的句子就把它们出成音轨，再报告失败——不能因为个别句子
	// 失败，就让所有已合成的新音频一直见不到音轨。
	target := ""
	if synthesized > 0 {
		target = onlySpeaker
		if target == "" && onlyLine != 0 {
			if p, ok := findProject(a.projects.Peek(), projectID); ok {
				for _, ln := range p.Lines {
					if ln.ID == onlyLine {
						target = ln.SpeakerID
						break
					}
				}
			}
		}
		a.buildTrackFromTakes(projectID, target)
	}
	if runErr != nil {
		if synthesized > 0 {
			ui.Current().Toast(fmt.Sprintf("已合成 %d 句并出成音轨；本轮有失败：%s", synthesized, runErr.Error()))
		} else {
			ui.Current().Toast("生成失败：" + runErr.Error())
		}
		return
	}
	if synthesized == 0 {
		ui.Current().Toast("台词和声音都没变，沿用现有配音")
		return
	}
	ui.Current().Toast(fmt.Sprintf("配音完成（合成 %d 句），时间线上多了一条配音音轨", synthesized))
}
