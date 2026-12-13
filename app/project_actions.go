package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
)

// askDeleteProject 从项目卡片发起删除：先记录 ID，再弹确认框。
func (a *app) askDeleteProject(id string) {
	a.projectDeleteID = id
	a.projectDeleteAsk.Set(true)
}

// projectDeleteDialog 是删除项目的确认框：删除会连同生成的配音素材一起清理。
func (a *app) projectDeleteDialog() {
	ui.AlertDialog(a.projectDeleteAsk, "删除这个项目？",
		"项目记录、识别出的台词和生成的配音素材都会被删除；原始视频文件不会被改动。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除项目", Destructive: true, OnClick: func() {
			if id := a.projectDeleteID; id != "" {
				a.deleteProject(id)
			}
		}},
	)
}

// deleteProject 删除项目记录及其派生素材目录（takes/tracks/mixcache）。
// 原始视频文件不属于项目数据，保持不动。
func (a *app) deleteProject(id string) {
	// 先从内存列表移除并持久化；找不到说明已被删除，只清理残留目录。
	list := append([]project(nil), a.projects.Peek()...)
	found := false
	kept := list[:0]
	for _, p := range list {
		if p.ID == id {
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if found {
		a.projects.Set(kept)
		a.persist()
	}
	// 生成的配音素材按项目 ID 归档在 userData 子目录里，整体删除。
	for _, sub := range []string{"takes", "tracks", "mixcache"} {
		dir := filepath.Join(a.userData, sub, id)
		if dir != a.userData && strings.HasPrefix(dir, a.userData+string(os.PathSeparator)) {
			_ = os.RemoveAll(dir)
		}
	}
	ui.Current().Toast("项目已删除")
}
