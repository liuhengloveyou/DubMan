package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// DubMan 的视觉语言（微信式）：主色绿 + 中性浅灰 + 细线分层，左侧浅灰导航栏。
// 页面只引用语义名与字阶常量，不写具体色值或字号。
var (
	// 品牌与强调色对齐微信色板：主色绿、警示橙、错误红、链接蓝灰。
	accent     = s.Hex("#07C160")
	accentSoft = s.Hex("#E7F8EE")
	accentInk  = s.Hex("#0B7E48")

	ink   = s.Hex("#1F2126")
	ink2  = s.Hex("#7C7F86")
	ink3  = s.Hex("#A2A5AB")
	rule  = s.Hex("#E8E9EC")
	line2 = s.Hex("#F2F3F5")

	// 光阶（微信式）：画布是中性浅灰（不带蓝调），卡片纯白，靠亮度差 + 细线分层。
	canvas        = s.Hex("#F5F6F7")
	canvasTop     = s.Hex("#F7F8F9")
	card          = s.Hex("#FFFFFF")
	surfaceSubtle = s.Hex("#F4F5F6")
	ruleStrong    = s.Hex("#DCDEE2")
	surfaceHover  = s.Hex("#EFEFF1")
	surfacePress  = s.Hex("#E8E9EB")

	// 左侧导航栏（微信式浅灰）：深灰图标 + 白色选中胶囊，整条无渐变。
	rail       = s.Hex("#EDEDED")
	railHi     = s.Hex("#FFFFFF")
	railEdge   = s.Hex("#E0E1E4")
	railIcon   = s.Hex("#7E828A")
	railIcon2  = s.Hex("#7E828A")
	railText   = s.Hex("#2A2C31")
	railAvatar = s.Hex("#7C7F86")
	darkIcon   = s.Hex("#B9BFCA")

	// 导航选中：白色胶囊 + 主色图标；hover 是一档更深的灰。
	navActive = s.Hex("#FFFFFF")
	navHover  = s.Hex("#E4E5E7")
	brandFrom = s.Hex("#2BD97C")
	brandTo   = s.Hex("#06B45E")

	okCol       = s.Hex("#07C160")
	okSurface   = s.Hex("#E7F8EE")
	okBorder    = s.Hex("#C9EDD8")
	okInk       = s.Hex("#0B7E48")
	okInkSoft   = s.Hex("#3C8A64")
	warnCol     = s.Hex("#FA9D3B")
	warnSurface = s.Hex("#FDF3E7")
	warnInk     = s.Hex("#A6630C")
	badCol      = s.Hex("#FA5151")
	badSurface  = s.Hex("#FDEDED")
	badBorder   = s.Hex("#F5C4C4")
	info        = s.Hex("#576B9B")
	infoSurface = s.Hex("#EEF1F8")
	infoInk     = s.Hex("#3D5178")

	videoBg  = s.Hex("#0E1015")
	videoBg2 = s.Hex("#1A2130")

	speakerCoral  = s.Hex("#F2614C")
	speakerViolet = s.Hex("#7B6CF0")
	speakerTeal   = s.Hex("#14A3A3")
	speakerAmber  = s.Hex("#E0A02A")
	speakerSlate  = s.Hex("#64748B")
)

// 字阶：7 档，最小 11px。页面不再写裸字号。
const (
	fsDisplay = 22 // 页面主标题
	fsDialog  = 19 // 弹窗标题
	fsSection = 16 // 大区块标题
	fsCard    = 14 // 卡片标题
	fsBody    = 13 // 正文、按钮
	fsCaption = 12 // 说明、计数
	fsMicro   = 11 // 辅助提示、pill
)

// 两段式投影：贴近的一层定边界，散开的一层定浮空感。
// 只有一层浅影时，白卡在灰底上仍会「贴」在背景上。
var (
	shadowCard = []s.BoxShadow{
		{Y: 1, Blur: 2, Color: s.RGBA(24, 30, 44, 0.05)},
		{Y: 4, Blur: 12, Color: s.RGBA(24, 30, 44, 0.04)},
	}
	shadowCardHover = []s.BoxShadow{
		{Y: 2, Blur: 6, Color: s.RGBA(24, 30, 44, 0.08)},
		{Y: 12, Blur: 26, Color: s.RGBA(24, 30, 44, 0.07)},
	}
	// 输入槽、波形槽的「凹」面：内阴影贴着上缘，比纯描边更有深度。
	shadowInset = s.BoxShadow{Y: 1, Blur: 2, Spread: 0, Inset: true, Color: s.RGBA(20, 26, 38, 0.07)}
)

// 每个语义 token 的浅色 / 深色色值。切换主题时整体重写这些变量，
// 再由 ui.DynamicOn 重建界面，让所有样式取到新值。
type tokenColor struct{ light, dark string }

var palette = map[*s.Color]tokenColor{
	&accent:        {"#07C160", "#07C160"},
	&accentSoft:    {"#E7F8EE", "#16301F"},
	&accentInk:     {"#0B7E48", "#3DD98A"},
	&ink:           {"#1F2126", "#ECEDEF"},
	&ink2:          {"#7C7F86", "#A5A7AB"},
	&ink3:          {"#A2A5AB", "#7C7E83"},
	&rule:          {"#E8E9EC", "#2C2D31"},
	&line2:         {"#F2F3F5", "#242528"},
	&canvas:        {"#F5F6F7", "#131415"},
	&canvasTop:     {"#F7F8F9", "#17181A"},
	&card:          {"#FFFFFF", "#1E1F21"},
	&surfaceSubtle: {"#F4F5F6", "#26272A"},
	&ruleStrong:    {"#DCDEE2", "#3B3C41"},
	&surfaceHover:  {"#EFEFF1", "#2A2B2E"},
	&surfacePress:  {"#E8E9EB", "#333438"},
	&rail:          {"#EDEDED", "#2A2A2C"},
	&railHi:        {"#FFFFFF", "#46474C"},
	&railEdge:      {"#E0E1E4", "#3B3C40"},
	&railIcon:      {"#7E828A", "#9E9FA4"},
	&railIcon2:     {"#7E828A", "#9E9FA4"},
	&railText:      {"#2A2C31", "#ECEDEF"},
	&railAvatar:    {"#7C7F86", "#A5A7AB"},
	&navActive:     {"#FFFFFF", "#46474C"},
	&navHover:      {"#E4E5E7", "#3A3A3E"},
	&brandFrom:     {"#2BD97C", "#2BD97C"},
	&brandTo:       {"#06B45E", "#06B45E"},
	&darkIcon:      {"#B9BFCA", "#B9BFCA"},
	&okCol:         {"#07C160", "#07C160"},
	&okSurface:     {"#E7F8EE", "#16301F"},
	&okBorder:      {"#C9EDD8", "#23553A"},
	&okInk:         {"#0B7E48", "#3DD98A"},
	&okInkSoft:     {"#3C8A64", "#7CCDB0"},
	&warnCol:       {"#FA9D3B", "#FBAB55"},
	&warnSurface:   {"#FDF3E7", "#33270F"},
	&warnInk:       {"#A6630C", "#F0B659"},
	&badCol:        {"#FA5151", "#FA5151"},
	&badSurface:    {"#FDEDED", "#361F20"},
	&badBorder:     {"#F5C4C4", "#5A2E30"},
	&info:          {"#576B9B", "#8DA2CC"},
	&infoSurface:   {"#EEF1F8", "#1B2437"},
	&infoInk:       {"#3D5178", "#C3D1EC"},
	&videoBg:       {"#0E1015", "#0E1015"},
	&videoBg2:      {"#1A2130", "#1A2130"},
	&speakerCoral:  {"#F2614C", "#FF7A63"}, // 身份色保留珊瑚系，与品牌色无关
	&speakerViolet: {"#7B6CF0", "#9B8EFF"},
	&speakerTeal:   {"#14A3A3", "#3BC7C7"},
	&speakerAmber:  {"#E0A02A", "#F0BC5A"},
	&speakerSlate:  {"#64748B", "#94A3B8"},
}

// applyPalette 切换浅 / 深两套色值，并刷新身份色切片。
func applyPalette(dark bool) {
	for ptr, c := range palette {
		if dark {
			*ptr = s.Hex(c.dark)
		} else {
			*ptr = s.Hex(c.light)
		}
	}
	speakerColors = []s.Color{speakerCoral, speakerViolet, speakerTeal, speakerAmber, speakerSlate}
}

var speakerColors = []s.Color{
	speakerCoral,
	speakerViolet,
	speakerTeal,
	speakerAmber,
	speakerSlate,
}

func appTheme(dark bool) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
	}
	t = t.WithAccent(accent)
	t.Background = card
	t.Surface = canvas
	t.SurfaceHover = surfaceHover
	t.SurfacePressed = surfacePress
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
	// 标题收紧字距、压低行高：中文大字距放大后容易散，负字距让它成为一块。
	h1      = s.Of(s.FontSize(fsDisplay), s.FontWeight(s.Semibold), s.TextColor(live(&ink)), s.LetterSpacing(-0.3), s.LineHeight(1.22))
	h2      = s.Of(s.FontSize(fsSection), s.FontWeight(s.Semibold), s.TextColor(live(&ink)), s.LetterSpacing(-0.2))
	h3      = s.Of(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(live(&ink)), s.LetterSpacing(-0.1))
	section = s.Of(s.FontSize(fsMicro), s.FontWeight(s.Semibold), s.TextColor(live(&ink3)), s.LetterSpacing(0.4))
	muted   = s.Of(s.FontSize(fsCaption), s.TextColor(live(&ink2)))
	mutedSm = s.Of(s.FontSize(fsMicro), s.TextColor(live(&ink3)))
	label   = s.Of(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(live(&ink2)))

	cardStyle = s.Of(
		s.Background(live(&card)),
		s.BorderWidth(1),
		s.BorderColor(live(&rule)),
		s.Radius(10),
		s.Shadow(shadowCard),
	)
)

// live 让样式里的色值跟着主题走。包级样式变量在 init 时就把颜色值复制走了，
// 切换主题只改变量本身，复制出去的值不会变，所以这里统一用取值函数。
func live(c *s.Color) func() s.Color { return func() s.Color { return *c } }
