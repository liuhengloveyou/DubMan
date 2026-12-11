package app

import (
	"DubMan/internal/download"
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
)

func (a *app) selectModel(id string) {
	if a.modelProgress.Peek() != "" {
		return
	}
	if download.ModelTask(id) == "vc" {
		a.selectDubModel(id)
		return
	}
	a.modelID.Set(id)
	a.modelError.Set("")
	a.modelErrorID.Set("")
	if a.downloader == nil {
		return
	}
	path := a.downloader.Path(id)
	a.modelPath.Set(path)
	a.modelAvailable.Set(a.modelIsAvailable(id))
	if a.engine != nil {
		if family, ok := download.ModelFamily(id); ok {
			a.engine.SetModel(path, family, "DubMan")
		}
	}
	if a.store != nil {
		_ = a.store.SetSetting("model_id", id)
	}
}

// selectDubModel 选中一个改音色（vc）模型；它不影响转语音用的 TTS 模型。
func (a *app) selectDubModel(id string) {
	a.dubModelID.Set(id)
	a.syncDubModel()
	if a.store != nil {
		_ = a.store.SetSetting("dub_model_id", id)
	}
}

func (a *app) modelIsAvailable(id string) bool {
	for _, installed := range a.modelAvailableIDs.Get() {
		if installed == id {
			return true
		}
	}
	return false
}

func (a *app) downloadModelFor(id string) {
	if a.downloader == nil || a.modelProgress.Peek() != "" {
		return
	}
	if id == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.downloadCancel = cancel
	a.modelProgress.Set("准备下载…")
	a.modelProgressRatio.Set(0)
	a.downloadModelID.Set(id)
	a.modelError.Set("")
	a.modelErrorID.Set("")
	c := ui.Current()
	go func() {
		path, err := a.downloader.Download(ctx, id, func(p download.Progress) {
			text := fmt.Sprintf("%s / %s · %s/秒", formatBytes(p.Downloaded), formatBytes(p.Total), formatBytes(p.BytesPerSecond))
			if p.Total > 0 {
				text += fmt.Sprintf(" · %d%%", p.Downloaded*100/p.Total)
			}
			c.Post(func() {
				a.modelProgress.Set(text)
				if p.Total > 0 {
					a.modelProgressRatio.Set(min(float64(p.Downloaded)/float64(p.Total), 1))
				}
			})
		})
		c.Post(func() {
			a.downloadCancel = nil
			a.modelProgress.Set("")
			a.downloadModelID.Set("")
			if err != nil {
				a.modelProgressRatio.Set(0)
				if ctx.Err() != nil {
					ui.Current().Toast("已取消模型下载，未完成文件已保留")
					return
				}
				a.modelError.Set(err.Error())
				a.modelErrorID.Set(id)
				ui.Current().Toast(err.Error())
				return
			}
			a.modelProgressRatio.Set(1)
			a.modelPath.Set(path)
			installed := append([]string(nil), a.modelAvailableIDs.Peek()...)
			found := false
			for _, modelID := range installed {
				if modelID == id {
					found = true
					break
				}
			}
			if !found {
				installed = append(installed, id)
				a.modelAvailableIDs.Set(installed)
			}
			a.modelError.Set("")
			if download.ModelTask(id) == "vc" {
				a.syncDubModel()
			} else {
				a.modelAvailable.Set(true)
				if family, ok := download.ModelFamily(id); ok {
					a.engine.SetModel(path, family, "DubMan")
				}
			}
			ui.Current().Toast("模型下载完成")
		})
	}()
}

func (a *app) cancelModelDownload() {
	if a.downloadCancel != nil {
		a.downloadCancel()
	}
}

func formatBytes(n int64) string {
	if n >= 1_000_000_000 {
		return fmt.Sprintf("%.2f GB", float64(n)/1_000_000_000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1_000_000)
}

// ---------- 读写项目 ----------
