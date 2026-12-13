package app

import (
	"math"
	"os"
	"sort"
	"strings"
	"unicode"

	"DubMan/internal/model"

	"github.com/egoist/mygo/ui"
)

// 台词编辑都先算出新的台词切片，再交给 update 写回项目。
// 这里的纯函数只动数据，不碰界面，方便测试。

const (
	minLineGap  = 0.2 // 一句台词至少要留出的时长
	insertPause = 0.05
)

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func lineFits(start, end, duration float64) bool {
	if start < 0 || end <= start {
		return false
	}
	if duration > 0 && end > duration+0.05 {
		return false
	}
	return true
}

func findLineIndex(lines []line, id int) int {
	for i := range lines {
		if lines[i].ID == id {
			return i
		}
	}
	return -1
}

func nextLineID(lines []line) int {
	id := 1
	for _, ln := range lines {
		if ln.ID >= id {
			id = ln.ID + 1
		}
	}
	return id
}

// resetTake 把一句台词的生成结果清空：改动文字、时间或角色后，
// 原来的配音已经不能代表这一句。作废的音频文件一并删掉。
func resetTake(ln *line) {
	invalidateLineTakes(ln)
}

// removeLineTakeFiles 清理被删除台词的全部历史 Take 文件。
func removeLineTakeFiles(ln line) {
	paths := make(map[string]struct{})
	if ln.TakePath != "" { paths[ln.TakePath] = struct{}{} }
	for _, take := range ln.Takes {
		if take.Path != "" { paths[take.Path] = struct{}{} }
	}
	for path := range paths { _ = os.Remove(path) }
}

// insertLineAfter 在 id 这句之后插入一句同角色的空白台词，
// 时间放在它与下一句之间的空隙里；没有空隙时返回 false。
func insertLineAfter(lines []line, id, newID int, duration float64) ([]line, line, bool) {
	idx := findLineIndex(lines, id)
	if idx < 0 {
		return lines, line{}, false
	}
	cur := lines[idx]
	start := round1(cur.End + insertPause)
	limit := math.Inf(1)
	if duration > 0 {
		limit = duration
	}
	for _, other := range lines {
		if other.ID == id {
			continue
		}
		if other.Start >= cur.End-0.05 && other.Start-insertPause < limit {
			limit = other.Start - insertPause
		}
	}
	end := round1(start + 3)
	if end > limit {
		end = math.Floor(limit*10) / 10
	}
	if end-start < minLineGap || !lineFits(start, end, duration) {
		return lines, line{}, false
	}
	created := line{ID: newID, SpeakerID: cur.SpeakerID, Start: start, End: end, TargetStartNS: model.SecondsToNS(start), TargetEndNS: model.SecondsToNS(end), Status: takePending}
	out := make([]line, 0, len(lines)+1)
	out = append(out, lines[:idx+1]...)
	out = append(out, created)
	out = append(out, lines[idx+1:]...)
	sortLines(out)
	return out, created, true
}

func sortLines(lines []line) {
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].Start != lines[j].Start {
			return lines[i].Start < lines[j].Start
		}
		return lines[i].ID < lines[j].ID
	})
}

// splitLine 在 at 处把一句台词切成两句。原句保留前半段，
// 新句接上后半段；两边的配音都作废，需要重新生成。
func splitLine(lines []line, id, newID int, at, duration float64) ([]line, line, bool) {
	idx := findLineIndex(lines, id)
	if idx < 0 {
		return lines, line{}, false
	}
	cur := lines[idx]
	at = round1(at)
	if at-cur.Start < minLineGap || cur.End-at < minLineGap {
		return lines, line{}, false
	}
	if !lineFits(cur.Start, at, duration) || !lineFits(at, cur.End, duration) {
		return lines, line{}, false
	}
	targetStart, targetEnd := lineTargetRange(cur)
	first := cur
	first.End = at
	first.TargetStartNS, first.TargetEndNS = targetStart, model.SecondsToNS(at)
	resetTake(&first)
	second := line{ID: newID, SpeakerID: cur.SpeakerID, Start: at, End: cur.End, TargetStartNS: model.SecondsToNS(at), TargetEndNS: targetEnd, Status: takePending}
	out := append([]line(nil), lines...)
	out[idx] = first
	out = append(out, line{})
	copy(out[idx+2:], out[idx+1:])
	out[idx+1] = second
	sortLines(out)
	return out, second, true
}

// mergePrevFor 返回按时间排序后，紧挨在 id 前面、且同一角色的那句。
func mergePrevFor(lines []line, id int) (line, bool) {
	curIdx := findLineIndex(lines, id)
	if curIdx < 0 {
		return line{}, false
	}
	order := make([]int, len(lines))
	for i := range lines {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := lines[order[i]], lines[order[j]]
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.ID < b.ID
	})
	for pos, idx := range order {
		if idx != curIdx {
			continue
		}
		if pos == 0 {
			return line{}, false
		}
		prev := lines[order[pos-1]]
		if prev.SpeakerID != lines[curIdx].SpeakerID {
			return line{}, false
		}
		return prev, true
	}
	return line{}, false
}

// mergeWithPrev 把 id 这句合并到同角色的上一句：文字接上，
// 结束时间取两句中更晚的那个。合并后是一句新的台词，原来的两次生成都作废。
func mergeWithPrev(lines []line, id, newID int) ([]line, line, bool) {
	prev, ok := mergePrevFor(lines, id)
	if !ok {
		return lines, line{}, false
	}
	curIdx := findLineIndex(lines, id)
	if curIdx < 0 {
		return lines, line{}, false
	}
	cur := lines[curIdx]
		prevTargetStart, prevTargetEnd := lineTargetRange(prev)
		_, curTargetEnd := lineTargetRange(cur)
	merged := line{
		ID:        newID,
		SpeakerID: prev.SpeakerID,
		Start:     prev.Start,
		End:       math.Max(prev.End, cur.End),
		TargetStartNS: prevTargetStart,
		TargetEndNS: max(prevTargetEnd, curTargetEnd),
		Text:      joinScript(prev.Text, cur.Text),
		Status:    takePending,
	}

	out := make([]line, 0, len(lines)-1)
	for _, ln := range lines {
		switch ln.ID {
		case prev.ID, id:
			// 被合并掉，只留下新的那一句。
		default:
			out = append(out, ln)
		}
	}
	out = append(out, merged)
	sortLines(out)
	return out, merged, true
}

func removeLine(lines []line, id int) ([]line, line, bool) {
	idx := findLineIndex(lines, id)
	if idx < 0 {
		return lines, line{}, false
	}
	removed := lines[idx]
	out := make([]line, 0, len(lines)-1)
	out = append(out, lines[:idx]...)
	out = append(out, lines[idx+1:]...)
	return out, removed, true
}

// joinScript 接两句台词：中文直接相连，西文之间补一个空格。
func joinScript(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	ra, rb := []rune(a), []rune(b)
	last, first := ra[len(ra)-1], rb[0]
	if isWideRune(last) || isWideRune(first) || unicode.IsPunct(last) || unicode.IsSpace(last) {
		return a + b
	}
	return a + " " + b
}

func isWideRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// ---------- 界面动作 ----------

func (a *app) selectLine(id int) {
	ln, ok := a.currentPeek().LineByID(id)
	if !ok {
		return
	}
	if a.selLine.Peek() != id {
		a.selLine.Set(id)
	}
	if a.selSpeaker.Peek() != ln.SpeakerID {
		a.selSpeaker.Set(ln.SpeakerID)
	}
	if role := a.scriptRole.Peek(); role != "all" && role != "" && role != ln.SpeakerID {
		a.scriptRole.Set(ln.SpeakerID)
	}
	a.seek(ln.Start)
}

func (a *app) insertLineAfter(id int) {
	p := a.currentPeek()
	if _, ok := p.LineByID(id); !ok {
		return
	}
	newID := nextLineID(p.Lines)
	lines, created, ok := insertLineAfter(p.Lines, id, newID, p.Duration)
	if !ok {
		ui.Current().Toast("这句后面没有足够空间，先调整时间或缩短下一句")
		return
	}
	a.update(func(p *project) { p.Lines = lines })
	a.selectLine(created.ID)
	a.revealLine(created.ID)
}

func (a *app) splitLineAtPlayhead(id int) {
	p := a.currentPeek()
	if _, ok := p.LineByID(id); !ok {
		return
	}
	newID := nextLineID(p.Lines)
	lines, created, ok := splitLine(p.Lines, id, newID, a.position(), p.Duration)
	if !ok {
		ui.Current().Toast("把播放头移到这句中间再拆分")
		return
	}
	a.update(func(p *project) { p.Lines = lines })
	a.selLine.Set(created.ID)
	a.revealLine(created.ID)
	ui.Current().Toast("已在播放头处拆成两句")
}

func (a *app) mergeLineWithPrev(id int) {
	p := a.currentPeek()
	prev, ok := mergePrevFor(p.Lines, id)
	if !ok {
		ui.Current().Toast("上一句不是同一个角色，无法合并")
		return
	}
	cur, _ := p.LineByID(id)
	lines, merged, ok := mergeWithPrev(p.Lines, id, nextLineID(p.Lines))
	if !ok {
		return
	}
	removeLineTakeFiles(prev)
	removeLineTakeFiles(cur)
	a.update(func(p *project) { p.Lines = lines })
	a.selLine.Set(merged.ID)
	a.selSpeaker.Set(merged.SpeakerID)
	a.revealLine(merged.ID)
	if role := a.scriptRole.Peek(); role != "all" && role != merged.SpeakerID {
		a.scriptRole.Set(merged.SpeakerID)
	}
	ui.Current().Toast("已合并到「" + prev.Text + "」")
}

func (a *app) deleteLine(id int) {
	p := a.currentPeek()
	ids := a.scriptLineIDs(a.scriptRole.Peek())
	removedIdx := -1
	for i, got := range ids {
		if got == id {
			removedIdx = i
			break
		}
	}
	lines, removed, ok := removeLine(p.Lines, id)
	if !ok {
		return
	}
	removeLineTakeFiles(removed)
	a.update(func(p *project) { p.Lines = lines })
	if a.selLine.Peek() == id {
		// 在当前标签页里就近选下一句，不擅自切到别的角色。
		next := 0
		switch {
		case removedIdx >= 0 && removedIdx < len(ids)-1:
			next = ids[removedIdx+1]
		case len(ids) > 1:
			next = ids[len(ids)-2]
		}
		a.selLine.Set(next)
		if next != 0 {
			if ln, ok := a.currentPeek().LineByID(next); ok {
				a.selSpeaker.Set(ln.SpeakerID)
				a.seek(ln.Start)
			}
		}
		a.revealLine(next)
	}
	ui.Current().Toast("已删除这句台词")
}

func (a *app) assignLineSpeaker(id int, sid string) {
	sp, ok := a.currentPeek().Speaker(sid)
	if !ok {
		return
	}
	a.update(func(p *project) {
		for i := range p.Lines {
			ln := &p.Lines[i]
			if ln.ID != id {
				continue
			}
			if ln.SpeakerID == sid {
				return
			}
			ln.SpeakerID = sid
			resetTake(ln)
			return
		}
	})
	a.selSpeaker.Set(sid)
	ui.Current().Toast("已改由「" + sp.Name + "」来说这句")
}
