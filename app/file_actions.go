package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"DubMan/internal/model"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) exportVideo() {
	cur := a.currentPeek()
	if !cur.AllReady() {
		return
	}
	c := ui.Current()
	name := strings.TrimSuffix(cur.Video, filepath.Ext(cur.Video)) + "_配音.mp4"
	defaultPath := filepath.Join(expandHome(a.exportDir.Peek()), name)
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "导出配音视频",
			DefaultPath: defaultPath,
			Filters:     []mygo.FileFilter{{Name: "视频", Extensions: []string{"mp4", "mov"}}},
		})
		if err != nil || path == "" {
			return
		}
		c.Post(func() {
			a.update(func(p *project) {
				p.Exported = true
				p.ExportPath = path
			})
			c.Toast("已记录导出路径（当前版本不会混音或生成成片）：" + filepath.Base(path))
		})
	}()
}

func defaultExportDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "配音侠导出"
	}
	directory := "Movies"
	if runtime.GOOS == "windows" {
		directory = "Videos"
	}
	return filepath.Join(home, directory, "配音侠导出")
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
	a.nextProject++
	id := "p" + strings.TrimSpace(time.Now().Format("150405")) + string(rune('a'+a.nextProject))
	p := model.ImportedProject(path, id)
	list := append([]project(nil), a.projects.Peek()...)
	list = append([]project{p}, list...)
	a.projects.Set(list)
	a.persist()
	a.openProject(id)
	ui.Current().Toast("视频已导入。当前版本不自动识别台词，请手动添加说话人与台词。")
}

// ---------- 视图 ----------

var (
	fill = s.Of(s.Width(s.Fill), s.Height(s.Fill))
)
