// Package transcribe 把语音识别结果整理成可以写进项目的台词和角色。
//
// 识别模型通常同时给出两类数据：
//   - segments：带开始/结束时间的句子，但不一定说明是谁说的；
//   - speaker_turns：带说话人的时间段，有的模型会在每段里附带文字。
//
// 这里优先使用带文字的 speaker_turns；只有时间段时，按时间重叠把句子
// 分配给最可能说话的角色。这样既支持 MOSS 这类联合模型，也支持
// “先转写、再分说话人”的两段式结果。
package transcribe

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const (
	minLineSeconds = 0.2 // 一句台词至少保留的时长
	mergeGap       = 0.35
	mergeMaxRunes  = 120
)

type Segment struct {
	Start float64
	End   float64
	Text  string
	// Confidence 是模型给出的句级置信度（0–1）；0 表示模型未提供。
	Confidence float64
}

type Turn struct {
	Start      float64
	End        float64
	SpeakerID  string
	Text       string
	Confidence float64
}

// JoinTexts 按文字体系连接多段识别文本：中文直接相连，西文之间补空格。
func JoinTexts(texts []string) string {
	return joinText(texts)
}

// CleanTranscript 清掉识别原文里的时间戳与说话人标记（如 [0.16]、[S01]），
// 并按文字体系收拢空格。引擎顶层 text 字段可能带这些标记。
func CleanTranscript(text string) string {
	var marker = regexp.MustCompile(`\[[^\]]*\]`)
	text = marker.ReplaceAllString(text, " ")
	fields := strings.Fields(text)
	return joinText(fields)
}

// Line 是一条识别出的台词；Speaker 是它在 Result.Speakers 里的下标。
// Confidence 是该句的聚合置信度（取归属 segment 的最小值）；0 表示模型
// 未提供，不参与低置信度提示。Overlapped 表示该句区间与一个不同说话人
// 的区间重叠——多人同时说话，归属可能不可靠。
type Line struct {
	Speaker    int
	Text       string
	Start      float64
	End        float64
	Confidence float64
	Overlapped bool
}

type Result struct {
	// Speakers 按首次出现的顺序保存识别到的说话人标识（如 speaker_0）。
	Speakers []string
	Lines    []Line
}

type turn struct {
	start      float64
	end        float64
	id         string
	text       string
	confidence float64
}

type rawLine struct {
	key        string
	text       string
	start      float64
	end        float64
	confidence float64
	overlapped bool
}

// Build 把识别结果整理成按时间排序、同一角色相邻句子已合并的台词。
// fullText 只在模型没有给出任何分句时兜底使用；duration 大于 0 时用来
// 裁掉越界的时间。
func Build(segments []Segment, turns []Turn, fullText string, duration float64) Result {
	cleanTurns := normalizeTurns(turns)
	cleanSegments := normalizeSegments(segments)

	hasTurnText := false
	for _, t := range cleanTurns {
		if t.text != "" {
			hasTurnText = true
			break
		}
	}

	var raw []rawLine
	switch {
	case hasTurnText:
		for _, t := range cleanTurns {
			text := t.text
			if text == "" {
				text = textWithin(t.start, t.end, cleanSegments)
			}
			raw = append(raw, rawLine{
				key: t.id, text: text, start: t.start, end: t.end,
				confidence: t.confidence, overlapped: overlappedByOther(t.start, t.end, t.id, cleanTurns),
			})
		}
	case len(cleanSegments) > 0:
		for _, seg := range cleanSegments {
			if seg.Text == "" {
				continue
			}
			key := speakerAt(seg.Start, seg.End, cleanTurns)
			raw = append(raw, rawLine{
				key: key, text: seg.Text, start: seg.Start, end: seg.End,
				confidence: seg.Confidence, overlapped: overlappedByOther(seg.Start, seg.End, key, cleanTurns),
			})
		}
	case strings.TrimSpace(fullText) != "":
		end := duration
		if end <= 0 {
			end = 3
		}
		raw = append(raw, rawLine{
			key: "speaker_0", text: strings.TrimSpace(fullText), start: 0, end: end,
		})
	}

	raw = dropEmpty(raw)
	raw = mergeAdjacent(raw)
	lines, speakers := finalize(raw, duration)
	return Result{Speakers: speakers, Lines: lines}
}

// overlappedByOther 报告 [start, end) 是否与一个不同说话人的区间重叠超过
// 阈值。多人同时说话时归属不可靠，结果只做标记，不改变归属决策。
func overlappedByOther(start, end float64, speaker string, turns []turn) bool {
	const overlapThreshold = 0.15 // 重叠超过 150ms 才算明显同时说话
	for _, t := range turns {
		if t.id == speaker {
			continue
		}
		if overlap(start, end, t.start, t.end) > overlapThreshold {
			return true
		}
	}
	return false
}

func normalizeTurns(turns []Turn) []turn {
	out := make([]turn, 0, len(turns))
	for _, t := range turns {
		start, end := cleanSpan(t.Start, t.End)
		if end <= start {
			continue
		}
		id := strings.TrimSpace(t.SpeakerID)
		if id == "" {
			id = "speaker_0"
		}
		out = append(out, turn{start: start, end: end, id: id, text: strings.TrimSpace(t.Text), confidence: t.Confidence})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].start != out[j].start {
			return out[i].start < out[j].start
		}
		return out[i].end < out[j].end
	})
	return out
}

func normalizeSegments(segments []Segment) []Segment {
	out := make([]Segment, 0, len(segments))
	for _, s := range segments {
		start, end := cleanSpan(s.Start, s.End)
		if end <= start {
			continue
		}
		text := strings.TrimSpace(s.Text)
		if text == "" {
			continue
		}
		out = append(out, Segment{Start: start, End: end, Text: text, Confidence: s.Confidence})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].End < out[j].End
	})
	return out
}

func cleanSpan(start, end float64) (float64, float64) {
	if math.IsNaN(start) || math.IsNaN(end) || math.IsInf(start, 0) || math.IsInf(end, 0) {
		return 0, 0
	}
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	return start, end
}

func textWithin(start, end float64, segments []Segment) string {
	var parts []string
	for _, seg := range segments {
		if overlap(start, end, seg.Start, seg.End) > 0.02 {
			parts = append(parts, seg.Text)
		}
	}
	return joinText(parts)
}

func speakerAt(start, end float64, turns []turn) string {
	if len(turns) == 0 {
		return "speaker_0"
	}
	best := turns[0].id
	bestOverlap := -1.0
	for _, t := range turns {
		if o := overlap(start, end, t.start, t.end); o > bestOverlap {
			best, bestOverlap = t.id, o
		}
	}
	if bestOverlap > 0.02 {
		return best
	}
	// 没有说话人时间段和这句重叠（例如段间静音被并进句子）：
	// 取时间上最近的角色，避免所有句子都落到第一个角色。
	best = turns[0].id
	bestDistance := math.Inf(1)
	mid := (start + end) / 2
	for _, t := range turns {
		d := math.Abs(mid - (t.start+t.end)/2)
		if d < bestDistance {
			best, bestDistance = t.id, d
		}
	}
	return best
}

func overlap(aStart, aEnd, bStart, bEnd float64) float64 {
	start := math.Max(aStart, bStart)
	end := math.Min(aEnd, bEnd)
	if end <= start {
		return 0
	}
	return end - start
}

func dropEmpty(lines []rawLine) []rawLine {
	out := lines[:0]
	for _, ln := range lines {
		ln.text = strings.TrimSpace(ln.text)
		if ln.text == "" {
			continue
		}
		out = append(out, ln)
	}
	return out
}

func mergeAdjacent(lines []rawLine) []rawLine {
	if len(lines) < 2 {
		return lines
	}
	out := make([]rawLine, 0, len(lines))
	out = append(out, lines[0])
	for _, ln := range lines[1:] {
		prev := &out[len(out)-1]
		if ln.key == prev.key && ln.start-prev.end <= mergeGap &&
			runeLen(prev.text)+runeLen(ln.text) <= mergeMaxRunes {
			prev.text = joinScriptText(prev.text, ln.text)
			prev.end = math.Max(prev.end, ln.end)
			continue
		}
		out = append(out, ln)
	}
	return out
}

func finalize(raw []rawLine, duration float64) ([]Line, []string) {
	var speakers []string
	index := map[string]int{}
	lines := make([]Line, 0, len(raw))
	for _, ln := range raw {
		start := round1(ln.start)
		end := round1(ln.end)
		if duration > 0 {
			start = math.Min(math.Max(start, 0), duration)
			end = math.Min(end, duration)
		}
		if end-start < minLineSeconds {
			end = math.Min(start+minLineSeconds, duration)
			if duration <= 0 {
				end = start + minLineSeconds
			}
		}
		if end <= start {
			continue
		}
		idx, ok := index[ln.key]
		if !ok {
			idx = len(speakers)
			index[ln.key] = idx
			speakers = append(speakers, ln.key)
		}
		lines = append(lines, Line{
			Speaker: idx, Text: ln.text, Start: start, End: end,
			Confidence: ln.confidence, Overlapped: ln.overlapped,
		})
	}
	return lines, speakers
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func runeLen(s string) int { return len([]rune(s)) }

func joinText(parts []string) string {
	out := ""
	for _, part := range parts {
		out = joinScriptText(out, part)
	}
	return out
}

// joinScriptText 接两段识别文字：中文、日文等直接相连，西文之间补空格。
func joinScriptText(a, b string) string {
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
