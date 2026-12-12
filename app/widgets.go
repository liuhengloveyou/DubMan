package app

import (
	"strings"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 通用的小组件与画法，页面只负责组合。

func speakerColor(i int) s.Color {
	if i < 0 || i >= len(speakerColors) {
		return speakerColors[0]
	}
	return speakerColors[i]
}

// initial 取名字的第一个字符，用作头像。
func initial(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) == 0 {
		return "?"
	}
	return string(r[0])
}

func avatar(name string, color int, size float32) ui.Element {
	return avatarLive(func() string { return name }, color, size)
}

// avatarLive 的头像字母跟着名字变化。
func avatarLive(name func() string, color int, size float32) ui.Element {
	return ui.Box().
		Style(
			s.Width(size), s.Height(size), s.Radius(size),
			s.Background(speakerColor(color)),
			s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true),
		).
		Children(func() {
			ui.Text(func() string { return initial(name()) }).Style(
				s.FontSize(size*0.42),
				s.FontWeight(s.Bold),
				s.TextColor(s.RGB(255, 255, 255)),
			)
		})
}

func pill(label string, fg, bg s.Color) ui.Element {
	return ui.Box().
		Style(s.PaddingX(7), s.PaddingY(2.5), s.Radius(999), s.Background(bg), s.NoShrink(true)).
		Children(func() {
			ui.Text(label).Style(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(fg), s.NoWrap(true))
		})
}

func dot(c s.Color, size float32) ui.Element {
	return ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size), s.Background(c), s.NoShrink(true))
}

func ghostIconButton(label string, svg *ui.SVG, onClick func()) ui.Element {
	hover := ui.NewSignal(false)
	return ui.Button("").
		Label(label).
		Tooltip(label).
		OnClick(onClick).
		OnHover(func(in bool) { hover.Set(in) }).
		Style(
			s.Width(30), s.Height(30), s.Padding(0),
			s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Transparent), s.BorderWidth(0),
			s.Dynamic(func() s.Attr {
				if hover.Get() {
					return s.Background(line2)
				}
				return s.Attr{}
			}),
		).
		Children(func() {
			ui.Icon(svg).Style(s.Width(17), s.Height(17), s.TextColor(ink2))
		})
}

func iconButton(label string, svg *ui.SVG, dark bool, onClick func()) ui.Element {
	hover := ui.NewSignal(false)
	fg := ink2
	if dark {
		fg = darkIcon
	}
	return ui.Button("").
		Label(label).
		Tooltip(label).
		OnClick(onClick).
		OnHover(func(in bool) { hover.Set(in) }).
		Style(
			s.Width(34), s.Height(34), s.Padding(0),
			s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.Transparent), s.BorderWidth(0),
			s.Dynamic(func() s.Attr {
				if hover.Get() {
					if dark {
						return s.Background(railHi)
					}
					return s.Background(line2)
				}
				return s.Attr{}
			}),
		).
		Children(func() {
			ui.Icon(svg).Style(s.Width(17), s.Height(17), s.TextColor(fg))
		})
}

func primaryWithIcon(label string, svg *ui.SVG, onClick func()) ui.Element {
	return ui.PrimaryButton("").
		Label(label).
		OnClick(onClick).
		Style(s.PaddingX(15), s.PaddingY(8), s.Radius(9), s.Gap(7), s.FontSize(fsBody), s.FontWeight(s.Semibold)).
		Children(func() {
			ui.Icon(svg).Style(s.Width(16), s.Height(16))
			ui.Text(label).Style(s.NoWrap(true))
		})
}

func secondaryWithIcon(label string, svg *ui.SVG, onClick func()) ui.Element {
	return ui.Button("").
		Label(label).
		OnClick(onClick).
		Style(
			s.PaddingX(13), s.PaddingY(7), s.Radius(9), s.Gap(7),
			s.FontSize(fsCaption), s.FontWeight(s.Medium),
			s.Background(card), s.BorderWidth(1), s.BorderColor(rule),
			s.TextColor(ink),
		).
		Children(func() {
			ui.Icon(svg).Style(s.Width(15), s.Height(15), s.TextColor(ink2))
			ui.Text(label).Style(s.NoWrap(true))
		})
}

func drawAudioPeaks(p *ui.Painter, r ui.Rect, peaks []model.Peak, active, rest s.Color) {
	if len(peaks) == 0 {
		p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 1, rest)
		return
	}
	n := min(len(peaks), max(int(r.W/3), 1))
	bw := r.W / float32(n)
	for i := 0; i < n; i++ {
		start, end := i*len(peaks)/n, (i+1)*len(peaks)/n
		minimum, maximum := peaks[start].Min, peaks[start].Max
		for j := start + 1; j < end; j++ {
			minimum = min(minimum, peaks[j].Min)
			maximum = max(maximum, peaks[j].Max)
		}
		top := r.Y + (1-float32(maximum))*r.H/2
		bottom := r.Y + (1-float32(minimum))*r.H/2
		if bottom-top < 1 {
			bottom = top + 1
		}
		p.Fill(ui.Rect{
			X: r.X + float32(i)*bw,
			Y: top,
			W: max(bw-1, 1),
			H: bottom - top,
		}, active, 1)
	}
}

// timelineRuler 画时间轴上的刻度。
func drawRuler(p *ui.Painter, r ui.Rect, duration float64) {
	if duration <= 0 {
		return
	}
	step := 5.0
	if duration > 90 {
		step = 15
	} else if duration > 45 {
		step = 10
	}
	// 大刻度每 4 个一档，画得更高，小刻度矮一截，读起来有节奏。
	for i := 0; ; i++ {
		t := float64(i) * step
		if t > duration {
			break
		}
		x := r.X + r.W*float32(t/duration)
		h := float32(4)
		if i%4 == 0 {
			h = 9
		}
		p.Line(x, r.Y+r.H-h, x, r.Y+r.H, 1, ruleStrong)
	}
}

// cardHover 让卡片在悬停时抬起一档：换更强的投影，边框也跟着亮一点。
func cardHover(hover *ui.Signal[bool]) s.Attr {
	return s.Dynamic(func() s.Attr {
		if hover.Get() {
			return s.Of(
				s.BorderColor(ruleStrong),
				s.Shadow(shadowCardHover),
			)
		}
		return s.Of(s.Shadow(shadowCard))
	})
}
