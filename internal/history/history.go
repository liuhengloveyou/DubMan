// Package history 实现编辑命令与撤销/重做（方案 §9.5）。
//
// 设计要点：
//   - 命令模式：一次用户操作 = 一条 Command，保存变更前后的完整状态快照。
//     Timeline 是值语义结构，深拷贝即可回退。
//   - 素材可逆：删除类命令通过 Tombstones 延迟物理清理——文件在命令被
//     淘汰出栈或栈关闭时才删除（删除前由回调方复核引用），保证撤销删除
//     能完整恢复引用与文件。
//   - 上限：历史栈深度与内存占用都有上限；超出后从最早的命令开始淘汰。
//   - 栈只在内存，不持久化；崩溃后不恢复历史，但当前项目状态由调用方落盘。
package history

import (
	"encoding/json"
	"sync"

	"DubMan/internal/model"
)

// State 是可撤销的项目可编辑状态子集（方案 §9.5 范围）：
// Timeline / Assets / Lines / Speakers / 版本轨道 / 对齐记录。
// 生成任务、下载、导出等不可逆操作不进历史栈。
type State struct {
	Timeline    model.Timeline
	Assets      []model.Asset
	Lines       []model.Line
	Speakers    []model.Speaker
	AudioTracks []model.AudioTrack
	Alignments  []model.AlignmentRecord
}

// Capture 对项目可编辑状态做深拷贝。必须覆盖全部切片，不能只拷贝切片头。
// Timeline 的 Tracks/Clips 是嵌套切片，浅拷贝会共享底层数组——
// 修改项目时会把“历史快照”一起改掉，这是方案 §9.5 明确禁止的。
func Capture(p *model.Project) State {
	return State{
		Timeline:    cloneTimeline(p.Timeline),
		Assets:      cloneAssets(p.Assets),
		Lines:       cloneLines(p.Lines),
		Speakers:    cloneSpeakers(p.Speakers),
		AudioTracks: cloneAudioTracks(p.AudioTracks),
		Alignments:  cloneAlignments(p.Alignments),
	}
}

// Restore 把快照深拷贝回项目。撤销/重做都必须经由它。
func (s State) Restore(p *model.Project) {
	p.Timeline = cloneTimeline(s.Timeline)
	p.Assets = cloneAssets(s.Assets)
	p.Lines = cloneLines(s.Lines)
	p.Speakers = cloneSpeakers(s.Speakers)
	p.AudioTracks = cloneAudioTracks(s.AudioTracks)
	p.Alignments = cloneAlignments(s.Alignments)
}

func cloneTimeline(in model.Timeline) model.Timeline {
	out := in
	out.Tracks = make([]model.Track, len(in.Tracks))
	copy(out.Tracks, in.Tracks)
	for i := range out.Tracks {
		clips := make([]model.Clip, len(out.Tracks[i].Clips))
		copy(clips, out.Tracks[i].Clips)
		out.Tracks[i].Clips = clips
	}
	return out
}

// Equal 判断两次快照是否一致，用于跳过“实际没有变化”的操作。
func Equal(a, b State) bool {
	return equalJSON(a.Timeline, b.Timeline) &&
		equalJSON(a.Assets, b.Assets) &&
		equalJSON(a.Lines, b.Lines) &&
		equalJSON(a.Speakers, b.Speakers) &&
		equalJSON(a.AudioTracks, b.AudioTracks) &&
		equalJSON(a.Alignments, b.Alignments)
}

// Bytes 估算快照占用的内存（JSON 序列化长度，含头部的近似值）。
func (s State) Bytes() int64 {
	n := int64(0)
	for _, v := range []any{s.Timeline, s.Assets, s.Lines, s.Speakers, s.AudioTracks, s.Alignments} {
		if data, err := json.Marshal(v); err == nil {
			n += int64(len(data))
		}
	}
	// JSON 估算偏低（字符串指针、切片容量），放大 2 倍兜底。
	return n*2 + 256
}

func equalJSON(a, b any) bool {
	ab, aok := json.Marshal(a)
	bb, bok := json.Marshal(b)
	return aok == nil && bok == nil && string(ab) == string(bb)
}

func cloneAssets(in []model.Asset) []model.Asset {
	out := make([]model.Asset, len(in))
	copy(out, in)
	return out
}

func cloneLines(in []model.Line) []model.Line {
	out := make([]model.Line, len(in))
	copy(out, in)
	return out
}

func cloneSpeakers(in []model.Speaker) []model.Speaker {
	out := make([]model.Speaker, len(in))
	copy(out, in)
	return out
}

func cloneAudioTracks(in []model.AudioTrack) []model.AudioTrack {
	out := make([]model.AudioTrack, len(in))
	copy(out, in)
	return out
}

func cloneAlignments(in []model.AlignmentRecord) []model.AlignmentRecord {
	out := make([]model.AlignmentRecord, len(in))
	copy(out, in)
	return out
}

// Command 是一条已执行的编辑命令。
type Command struct {
	Desc   string // 展示用描述，如“移动配音片段”
	Before State
	After  State
	// Tombstones 是删除类命令涉及的媒体文件路径，供淘汰时复核引用。
	Tombstones []string
	// FileBackups 是该命令物理删除的文件内容。删除立即生效，
	// 撤销时按原样写回，保证文件删除本身也是可撤销的。
	FileBackups map[string][]byte
}

func (c *Command) fileBytes() int64 {
	var n int64
	for _, data := range c.FileBackups {
		n += int64(len(data))
	}
	return n
}

func (c *Command) bytes() int64 {
	return c.Before.Bytes() + c.After.Bytes() + c.fileBytes()
}

// DefaultLimit 是历史栈默认深度（方案 §9.5：200 条 / 64MB）。
const (
	DefaultLimit  = 200
	DefaultMaxMem = int64(64) << 20
)

// Stack 是撤销/重做历史栈。
//
// 语义：cmds[:cursor] 是已应用且可撤销的命令；cmds[cursor:] 是已撤销、
// 可重做的命令。Push 会截断 redo 分支。
type Stack struct {
	mu       sync.Mutex
	cmds     []*Command
	cursor   int
	limit    int
	maxBytes int64
	bytes    int64
	onEvict  func(paths []string)
}

// NewStack 创建历史栈。limit <= 0 或 maxBytes <= 0 用默认值；
// onEvict 在命令被淘汰或栈关闭时收到其中的墓碑文件路径（可为 nil）。
func NewStack(limit int, maxBytes int64, onEvict func(paths []string)) *Stack {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxMem
	}
	return &Stack{limit: limit, maxBytes: maxBytes, onEvict: onEvict}
}

// Push 记录一条命令。状态无变化（Before == After）时直接忽略。
// 返回是否入栈。
func (s *Stack) Push(cmd *Command) bool {
	if cmd == nil {
		return false
	}
	if Equal(cmd.Before, cmd.After) {
		return false
	}
	s.mu.Lock()
	// 截断 redo 分支：新命令使已撤销的历史作废。
	dropped := s.cmds[s.cursor:]
	s.cmds = s.cmds[:s.cursor:s.cursor]
	for _, d := range dropped {
		s.evictLocked(d)
	}
	s.cmds = append(s.cmds, cmd)
	s.cursor = len(s.cmds)
	s.bytes += cmd.bytes()
	// 超限时从最早的命令开始淘汰（方案 §9.5）。
	for len(s.cmds) > s.limit || (s.bytes > s.maxBytes && len(s.cmds) > 1) {
		oldest := s.cmds[0]
		s.cmds = s.cmds[1:]
		s.cursor--
		s.bytes -= oldest.bytes()
		s.evictLocked(oldest)
	}
	s.mu.Unlock()
	return true
}

// Undo 回退最近一条命令，返回它（调用方负责把 Before 恢复到项目）。
// 没有可撤销的命令时返回 nil。
func (s *Stack) Undo() *Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cursor <= 0 {
		return nil
	}
	cmd := s.cmds[s.cursor-1]
	s.cursor--
	return cmd
}

// Redo 重做最近一条被撤销的命令，返回它（调用方负责把 After 应用到项目）。
// 没有可重做的命令时返回 nil。
func (s *Stack) Redo() *Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cursor >= len(s.cmds) {
		return nil
	}
	cmd := s.cmds[s.cursor]
	s.cursor++
	return cmd
}

// CanUndo / CanRedo 报告是否有可撤销 / 可重做的命令。
func (s *Stack) CanUndo() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor > 0
}

func (s *Stack) CanRedo() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor < len(s.cmds)
}

// Len 返回可撤销的命令数（诊断用）。
func (s *Stack) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor
}

// Close 清空栈并触发全部墓碑清理（项目关闭时调用）。
func (s *Stack) Close() {
	s.mu.Lock()
	cmds := s.cmds
	s.cmds = nil
	s.cursor = 0
	s.bytes = 0
	s.mu.Unlock()
	for _, cmd := range cmds {
		s.evict(cmd)
	}
}

func (s *Stack) evictLocked(cmd *Command) {
	if len(cmd.Tombstones) == 0 {
		return
	}
	if s.onEvict != nil {
		go func(paths []string) { s.onEvict(paths) }(append([]string(nil), cmd.Tombstones...))
	}
}

func (s *Stack) evict(cmd *Command) {
	if len(cmd.Tombstones) == 0 {
		return
	}
	if s.onEvict != nil {
		s.onEvict(append([]string(nil), cmd.Tombstones...))
	}
}
