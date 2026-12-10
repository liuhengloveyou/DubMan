package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DubMan 的视觉语言：暖色珊瑚主色 + 冷灰中性色 + 深色图标栏。
// 所有颜色集中在这里，页面只引用语义名。
var (
	accent     = s.Hex("#F2614C")
	accentSoft = s.Hex("#FDEDE9")
	accentInk  = s.Hex("#C74735")

	ink   = s.Hex("#191C23")
	ink2  = s.Hex("#6F7683")
	ink3  = s.Hex("#9CA2AE")
	rule  = s.Hex("#E7E9EE")
	line2 = s.Hex("#F0F1F4")

	canvas = s.Hex("#F4F5F8")
	card   = s.Hex("#FFFFFF")
	rail   = s.Hex("#14161D")
	railHi = s.Hex("#242833")

	okCol   = s.Hex("#12A66F")
	warnCol = s.Hex("#E39A1C")
	badCol  = s.Hex("#E5484D")

	videoBg = s.Hex("#0E1015")

	speakerCoral  = s.Hex("#F2614C")
	speakerViolet = s.Hex("#7B6CF0")
	speakerTeal   = s.Hex("#14A3A3")
	speakerAmber  = s.Hex("#E0A02A")
	speakerSlate  = s.Hex("#64748B")
)

var speakerColors = []s.Color{
	speakerCoral,
	speakerViolet,
	speakerTeal,
	speakerAmber,
	speakerSlate,
}

func appTheme() *ui.Theme {
	t := ui.LightTheme().WithAccent(accent)
	t.Background = card
	t.Surface = canvas
	t.SurfaceHover = s.Hex("#ECEEF2")
	t.SurfacePressed = s.Hex("#E3E6EC")
	t.Border = rule
	t.Text = ink
	t.TextMuted = ink2
	t.Radius = 9
	t.Scrollbar = s.RGBA(0, 0, 0, 0.22)
	return t
}

// 常用样式片段。
var (
	pageHead = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(16))
	pageCol  = s.Of(s.Gap(6))
	h1       = s.Of(s.FontSize(26), s.FontWeight(s.Bold))
	h2       = s.Of(s.FontSize(17), s.FontWeight(s.Semibold))
	h3       = s.Of(s.FontSize(13), s.FontWeight(s.Semibold))
	muted    = s.Of(s.FontSize(12), s.TextColor(ink2))
	mutedSm  = s.Of(s.FontSize(11), s.TextColor(ink3))
	label    = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(ink2))

	cardStyle = s.Of(
		s.Background(card),
		s.BorderWidth(1),
		s.BorderColor(rule),
		s.Radius(12),
	)
)
