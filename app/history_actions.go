package app

import (
	"os"
	"path/filepath"

	"DubMan/internal/history"

	"github.com/egoist/mygo/ui"
)

// 撤销/重做与可追踪编辑（方案 §9.5）。
//
// 规则：
//   - 一次用户操作 = 一条命令；拖动/裁剪在松开时提交，不在移动过程中入栈。
//   - 删除类操作返回墓碑（文件路径），物理清理延迟到命令被淘汰出栈或
//     应用关闭时，且清理前复核引用关系。
//   - Apply 与 Revert 都使 Timeline.Version 递增，预览缓存随之失效。

// updateTracked 执行一次可撤销的项目修改。fn 返回删除操作涉及的文件
// 路径（墓碑）；没有文件操作时返回 nil。返回 false 表示项目不存在。
func (a *app) updateTracked(desc string, fn func(p *project) []string) bool {
	id := a.openID.Peek()
	list := append([]project(nil), a.projects.Peek()...)
	for i := range list {
		if list[i].ID != id {
			continue
		}
		before := history.Capture(&list[i])
		tombstones := fn(&list[i])
		after := history.Capture(&list[i])
		list[i].Updated = "刚刚"
		a.projects.Set(list)
		// 删除类操作：相关素材与文件立即一起删除，不留残留；
		// 文件内容备份进命令，撤销时原样写回。
		backups := a.removeUnreferencedFiles(tombstones)
		a.history.Push(&history.Command{
			Desc: desc, Before: before, After: after,
			Tombstones: tombstones, FileBackups: backups,
		})
		a.persist()
		return true
	}
	return false
}

// undoTimelineEdit 撤销最近一次可追踪的编辑。
func (a *app) undoTimelineEdit() {
	cmd := a.history.Undo()
	if cmd == nil {
		ui.Current().Toast("没有可撤销的操作")
		return
	}
	a.applyHistoryState(cmd.Desc+"：已撤销", cmd.Before, cmd.FileBackups, true)
}

// redoTimelineEdit 重做最近一次被撤销的编辑。
func (a *app) redoTimelineEdit() {
	cmd := a.history.Redo()
	if cmd == nil {
		ui.Current().Toast("没有可重做的操作")
		return
	}
	a.applyHistoryState(cmd.Desc+"：已重做", cmd.After, cmd.FileBackups, false)
}

// applyHistoryState 把历史状态恢复到当前项目。
// 恢复也必须使预览缓存失效（方案 §9.5：撤销后的预览必须与撤销前一致）。
func (a *app) applyHistoryState(label string, st history.State, backups map[string][]byte, restore bool) {
	// 先处理文件再恢复状态，避免项目短时指向已删除/未恢复的文件。
	if restore {
		for path, data := range backups {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				continue
			}
			_ = os.WriteFile(path, data, 0o600)
		}
	} else {
		for path := range backups {
			_ = os.Remove(path)
		}
	}
	a.update(func(p *project) {
		st.Restore(p)
		p.Timeline.Version++
		// 撤销删除后，当前选中的音轨可能已不存在；回退到原声。
		sel := a.audioTrackSel.Peek()
		if sel != audioTrackOriginal && selectionTrackID(p, sel) == "" {
			a.audioTrackSel.Set(audioTrackOriginal)
		}
	})
	a.syncDubPlayback(a.positionPeek())
	ui.Current().Toast(label)
}

// referencedPaths 汇总所有项目仍在使用的媒体文件路径。
func referencedPaths(projects []project) map[string]bool {
	referenced := map[string]bool{}
	for i := range projects {
		p := &projects[i]
		for _, as := range p.Assets {
			if as.Path != "" {
				referenced[as.Path] = true
			}
		}
		for _, t := range p.AudioTracks {
			if t.File != "" {
				referenced[t.File] = true
			}
		}
		for j := range p.Lines {
			if p.Lines[j].TakePath != "" {
				referenced[p.Lines[j].TakePath] = true
			}
		}
	}
	return referenced
}

// removeUnreferencedFiles 立即物理删除无引用的媒体文件，并返回内容备份，
// 供撤销时写回。删除失败或仍被引用时不改动文件。
func (a *app) removeUnreferencedFiles(paths []string) map[string][]byte {
	referenced := referencedPaths(a.projects.Peek())
	backups := make(map[string][]byte)
	for _, path := range paths {
		if path == "" || referenced[path] {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if err := os.Remove(path); err != nil {
			continue
		}
		backups[path] = data
	}
	return backups
}

// evictTombstones 是历史栈淘汰时的兜底复核：真正无引用的残留文件才清理。
func (a *app) evictTombstones(paths []string) {
	if len(paths) == 0 {
		return
	}
	referenced := referencedPaths(a.projects.Peek())
	for _, path := range paths {
		if referenced[path] {
			continue
		}
		_ = os.Remove(path)
	}
}

// canUndo / canRedo 供 UI 按钮展示可用状态。
func (a *app) canUndo() bool { return a.history.CanUndo() }
func (a *app) canRedo() bool { return a.history.CanRedo() }
