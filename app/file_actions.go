package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"DubMan/internal/model"
	"DubMan/internal/platform"
	"DubMan/internal/render"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// exportDubVideo 把当前勾选的配音音轨封装进视频：画面不重编码，音轨 AAC。
// 保存路径默认用设置里的「导出位置」，导出完成后在系统里定位该文件。
func (a *app) exportProjectVideo() {
	if a.exportWorking.Peek() {
		return
	}
	cur := a.currentPeek()
	if cur.VideoPath == "" {
		ui.Current().Toast("当前项目没有可导出的视频")
		return
	}
	// 新导出流程：从项目 Timeline 编译混音，预览与成片共用同一份时间轴数据。
	// Timeline 为空的历史项目回退到旧的“勾选整轨”封装流程。
	useTimeline := len(cur.Timeline.Tracks) > 0 && a.renderer != nil
	trackFile := a.selectedTrackFile()
	// 导出项目：默认用完整 Timeline；若用户勾选了某条整轨，则只让那条整轨
	// 进入混音，保证“导出与试听所选一致”。
	exportProject := cur
	if useTimeline && trackFile != "" {
		if p, ok := selectedTrackProject(cur, trackFile); ok {
			exportProject = p
		}
	}
	if !useTimeline && trackFile == "" {
		ui.Current().Toast("先在时间线勾选一条配音音轨，再导出视频")
		return
	}
	if !useTimeline && a.muxer == nil {
		ui.Current().Toast("封装工具未初始化")
		return
	}
	c := ui.Current()
	go func() {
		name := strings.TrimSuffix(cur.Video, filepath.Ext(cur.Video)) + "_配音.mp4"
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "导出配音视频",
			DefaultPath: filepath.Join(expandHome(a.exportDir.Peek()), name),
			Filters:     []mygo.FileFilter{{Name: "视频", Extensions: []string{"mp4", "mov"}}},
		})
		if err != nil || path == "" {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		c.Post(func() {
			a.exportDir.Set(filepath.Dir(path))
			a.exportCancel = cancel
			a.exportRatio.Set(0)
			a.exportWorking.Set(true)
		})
		var muxErr error
		if useTimeline {
			// Render Engine 内部：验证 → Timeline Compiler 混音 → FFmpeg 封装 → 验证 → 原子替换。
			muxErr = a.renderer.Render(ctx, render.Config{
				Project:    exportProject,
				OutputPath: path,
				DurationNS: exportProject.Timeline.DurationNS,
			}, func(ratio float64) {
				c.Post(func() { a.exportRatio.Set(ratio) })
			})
		} else {
			muxErr = a.muxer.Mux(ctx, cur.VideoPath, trackFile, path, cur.Duration, func(ratio float64) {
				c.Post(func() { a.exportRatio.Set(ratio) })
			})
		}
		cancel()
		c.Post(func() {
			a.exportWorking.Set(false)
			a.exportCancel = nil
			switch {
			case ctx.Err() != nil:
				_ = os.Remove(path + ".partial.mp4")
				c.Toast("已取消导出")
			case muxErr != nil:
				c.Toast("导出失败：" + muxErr.Error())
			default:
				a.update(func(p *project) { p.Exported, p.ExportPath = true, path })
				c.Toast("导出完成：" + filepath.Base(path))
				revealFile(path)
			}
		})
	}()
}

// revealFile 在系统的文件管理器里定位导出好的文件。
func revealFile(path string) {
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", "-R", path).Start()
	case "windows":
		_ = exec.Command("explorer", "/select,", path).Start()
	}
}

func defaultExportDir() string {
	// 绿色软件：导出默认放在程序数据目录下的「导出」，随整个目录一起带走。
	return filepath.Join(platform.DataDir(), "导出")
}

func expandHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// importVideo 打开文件选择器并创建尚未转写的项目。

func (a *app) importVideo() {
	c := ui.Current()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:       "导入视频",
			ButtonLabel: "导入",
			Filters: []mygo.FileFilter{{
				Name:       "视频",
				Extensions: []string{"mp4", "mov", "m4v"},
				MIMETypes:  []string{"video/*"},
			}},
		})
		if err != nil {
			c.Post(func() { c.Toast("导入失败：" + err.Error()) })
			return
		}
		if len(paths) == 0 {
			return
		}
		c.Post(func() { a.addImportedProject(paths[0]) })
	}()
}

func (a *app) addImportedProject(path string) {
	// ID 用纳秒时间戳：跨重启也不会和已有项目撞车。
	id := fmt.Sprintf("p%d", time.Now().UnixNano())
	p := model.ImportedProject(path, id)
	list := append([]project(nil), a.projects.Peek()...)
	list = append([]project{p}, list...)
	a.projects.Set(list)
	a.persist()
	a.openProject(id)
	ui.Current().Toast("视频已导入。点右侧「自动识别」可自动填写台词与角色。")
}

// ---------- 视图 ----------

var (
	fill = s.Of(s.Width(s.Fill), s.Height(s.Fill))
)
