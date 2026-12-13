package app

import (
	"fmt"

	"DubMan/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) projectsPage() {
	ui.Column().Style(fill).
		OnFileDrop(func(paths []string) { a.importDroppedFiles(paths) }).
		Children(func() {
			// 顶栏
			a.pageHeaderEl(func() {
				ui.Row().Style(s.Gap(9), s.Align(s.Center)).Children(func() {
					ui.Text("视频配音").Style(h1)

				})
			}, func() {
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						dot(okCol, 6)
						ui.Text(func() string {
							n := len(a.projects.Get())
							return fmt.Sprintf("%d 个项目", n)
						}).Style(s.FontSize(fsCaption), s.TextColor(ink2))
					})
					primaryWithIcon("导入视频", icoUpload, a.importVideo)
				})
			})

			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Show(func() bool { return len(a.projects.Get()) > 0 }, func() {
					// 有项目：网格视图
					ui.Column().
						Style(
							s.Padding(20, 36, 40, 36),
							s.Gap(16),
							s.Width(s.Fill), s.MaxWidth(1180), s.AlignSelf(s.Center),
						).
						Children(func() {
							ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
								ui.Text("最近项目").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(ink2))
								ui.Box().Style(s.Grow(1))
								ui.Text("按最近更新排序").Style(s.FontSize(fsMicro), s.TextColor(ink3))
							})

							ui.Box().
								Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(18)).
								Children(func() {
									a.importCard()
									ui.For(
										func() []project { return a.projects.Get() },
										func(p project) string { return p.ID },
										func(p project) { a.projectCard(p) },
									)
								})

							ui.Box().Style(s.Height(8))
							a.tipStrip()
						})
				}, func() {
					// 没有项目：一屏居中的引导，替代「导入卡 + 空态卡 + 提示条」三块冗余。
					a.projectsEmptyHero()
				})
			})
		})
}

// projectsEmptyHero 是项目页的空态：一个居中的引导，直接给导入入口。
func (a *app) projectsEmptyHero() {
	ui.Column().
		Style(s.Padding(72, 36), s.Gap(14), s.Width(s.Fill), s.Align(s.Center)).
		Children(func() {
			ui.Box().
				Style(s.Width(64), s.Height(64), s.Radius(20), s.Background(accentSoft), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoFilm).Style(s.Width(28), s.Height(28), s.TextColor(accent))
				})
			ui.Text("从一段视频开始配音").
				Style(s.FontSize(21), s.FontWeight(s.Bold), s.TextColor(ink), s.TextAlign(s.Center))
			ui.Text("导入 MP4 / MOV，点「自动识别」转写台词、时间与说话人；给每个角色选好声音，一键生成整条配音音轨。").
				Style(s.FontSize(fsCaption), s.TextColor(ink3), s.TextAlign(s.Center), s.LineHeight(1.55), s.MaxWidth(460))
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.PaddingTop(6)).Children(func() {
				primaryWithIcon("导入视频", icoUpload, a.importVideo).
					Style(s.PaddingX(14), s.PaddingY(8))
				secondaryWithIcon("去改音色", icoWave, func() { a.goPage(pageDub) }).
					Style(s.PaddingX(14), s.PaddingY(8))
			})
		})
}

// importCard 是网格里的第一张卡：导入新视频。
func (a *app) importCard() {
	hover := ui.NewSignal(false)
	ui.Column().
		Style(
			s.MinHeight(258),
			s.Radius(14),
			s.BorderWidth(1.4), s.BorderColor(ruleStrong),
			s.Background(s.RGBA(255, 255, 255, 0.45)),
			s.Align(s.Center), s.Justify(s.Center),
			s.Gap(10), s.Padding(24),
			s.Cursor(s.CursorPointer),
			s.Dynamic(func() s.Attr {
				if hover.Get() {
					return s.Of(s.BorderColor(accent), s.Background(accentSoft))
				}
				return s.Attr{}
			}),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(a.importVideo).
		Children(func() {
			ui.Box().
				Style(s.Width(46), s.Height(46), s.Radius(14), s.Background(accentSoft), s.Align(s.Center), s.Justify(s.Center)).
				Children(func() {
					ui.Icon(icoPlus).Style(s.Width(20), s.Height(20), s.TextColor(accent))
				})
			ui.Text("导入视频，开始配音").Style(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Text("MP4 / MOV · 导入后可自动识别台词").Style(s.FontSize(fsMicro), s.TextColor(ink3))
		})
}

var thumbGradients = [][2]s.Color{
	{s.Hex("#22344C"), s.Hex("#5E7FA6")},
	{s.Hex("#3A2B52"), s.Hex("#8267C7")},
	{s.Hex("#1F3A35"), s.Hex("#4C8A7C")},
	{s.Hex("#4A2C2A"), s.Hex("#B4685A")},
}

// projectCard 展示一个项目：缩略图、进度、最近更新。
func (a *app) projectCard(p project) {
	hover := ui.NewSignal(false)
	ui.Column().
		Style(
			cardStyle,
			s.Overflow(s.Clip),
			s.Cursor(s.CursorPointer),
			s.Background(card),
			cardHover(hover),
		).
		OnHover(func(in bool) { hover.Set(in) }).
		OnClick(func() { a.openProject(p.ID) }).
		Children(func() {
			// 缩略图
			ui.Box().
				Style(s.Height(146), s.Width(s.Fill), s.Overflow(s.Clip)).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					g := thumbGradients[int(p.ID[len(p.ID)-1])%len(thumbGradients)]
					pt.FillGradient(r, ui.LinearGradient{Angle: 135, From: g[0], To: g[1], Oklab: true}, 0)
					// 一点氛围光
					pt.Fill(ui.Rect{X: r.X + r.W*0.62, Y: r.Y - r.H*0.35, W: r.W * 0.75, H: r.H * 1.1}, s.RGBA(255, 255, 255, 0.055), 999)
					pt.Fill(ui.Rect{X: r.X - r.W*0.18, Y: r.Y + r.H*0.7, W: r.W * 0.7, H: r.H}, s.RGBA(0, 0, 0, 0.12), 999)
					// 画面里的一点字幕感
					pt.Fill(ui.Rect{X: r.X + r.W*0.16, Y: r.Y + r.H*0.7, W: r.W * 0.42, H: 5}, s.RGBA(255, 255, 255, 0.3), 3)
					pt.Fill(ui.Rect{X: r.X + r.W*0.16, Y: r.Y + r.H*0.7 + 10, W: r.W * 0.26, H: 5}, s.RGBA(255, 255, 255, 0.18), 3)
				}).
				Children(func() {
					// 删除按钮：悬停时出现在缩略图右上角；点击不冒泡到打开项目。
					ui.Box().
						Style(s.Position(s.Absolute), s.Top(12), s.Right(12)).
						Children(func() {
							ghostIconButton("删除项目", icoTrash, func() { a.askDeleteProject(p.ID) }).
								Style(s.Background(s.RGBA(8, 10, 14, 0.55)), s.Radius(8), s.Padding(5))
						})
					// 状态
					statusText, fg, bg := "待配音", s.RGB(255, 255, 255), s.RGBA(255, 255, 255, 0.16)
					switch {
					case p.MediaProbeStatus == "probing":
						statusText, fg, bg = "分析素材", s.RGB(255, 255, 255), s.RGBA(45, 110, 180, 0.88)
					case p.MediaProbeStatus == "failed":
						statusText, fg, bg = "素材异常", s.RGB(255, 255, 255), s.RGBA(190, 65, 55, 0.9)
					case p.Exported:
						statusText, fg, bg = "已导出", s.RGB(255, 255, 255), s.RGBA(0, 0, 0, 0.35)
					case p.AllReady():
						statusText, fg, bg = "待导出", s.RGB(255, 255, 255), s.RGBA(0, 0, 0, 0.35)
					case p.Progress() > 0:
						statusText, fg, bg = "配音中", s.RGB(255, 255, 255), s.RGBA(242, 97, 76, 0.85)
					}
					ui.Box().
						Style(s.Position(s.Absolute), s.Top(12), s.Left(12)).
						Children(func() { pill(statusText, fg, bg) })
					// 时长
					ui.Box().
						Style(s.Position(s.Absolute), s.Bottom(11), s.Right(12), s.PaddingX(7), s.PaddingY(2.5), s.Radius(6), s.Background(s.RGBA(8, 10, 14, 0.55))).
						Children(func() {
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								ui.Icon(icoClock).Style(s.Width(11), s.Height(11), s.TextColor(s.RGBA(255, 255, 255, 0.82)))
								ui.Text(model.FmtDuration(p.Duration)).Style(s.FontSize(fsMicro), s.FontWeight(s.Medium), s.TextColor(s.RGBA(255, 255, 255, 0.9)))
							})
						})
					// 播放圈
					ui.Box().
						Style(
							s.Position(s.Absolute), s.Top(54), s.Left(0), s.Right(0),
							s.Justify(s.Center), s.Align(s.Center),
						).
						Children(func() {
							ui.Box().
								Style(s.Width(42), s.Height(42), s.Radius(21), s.Background(s.RGBA(255, 255, 255, 0.2)), s.Align(s.Center), s.Justify(s.Center)).
								Children(func() {
									ui.Icon(icoPlay).Style(s.Width(19), s.Height(19), s.TextColor(s.RGB(255, 255, 255)))
								})
						})
				})

			// 信息
			ui.Column().Style(s.Padding(14, 14, 13, 14), s.Gap(8), s.Grow(1), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(p.Name).Style(s.FontSize(fsCard), s.FontWeight(s.Semibold), s.TextColor(ink), s.MaxLines(1), s.Ellipsis("…")).Style(s.Grow(1))
					ui.Icon(icoChevR).Style(s.Width(14), s.Height(14), s.TextColor(ink3))
				})
				ui.Text(func() string {
					return fmt.Sprintf("%d 位说话人 · %d 句台词 · %s", len(p.Speakers), len(p.Lines), p.Updated)
				}).Style(s.FontSize(fsMicro), s.TextColor(ink3), s.NoWrap(true))

				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Grow(1)).Children(func() {
						ui.ProgressBar(p.Progress()).Style(s.Width(s.Fill), s.Height(4))
					})
					ui.Text(fmt.Sprintf("%d%%", int(p.Progress()*100+0.5))).
						Style(s.FontSize(fsCaption), s.FontWeight(s.Medium), s.TextColor(ink2), s.NoShrink(true))
				})
			})
		})
}

// tipStrip 是底部的轻提示。
func (a *app) tipStrip() {
	ui.Row().
		Style(
			s.Padding(14, 16), s.Gap(10), s.Radius(12),
			s.Background(okSurface),
			s.Align(s.Center),
		).
		Children(func() {
			ui.Box().
				Style(s.Width(28), s.Height(28), s.Radius(9), s.Background(s.RGBA(18, 166, 111, 0.12)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() {
					ui.Icon(icoSpark).Style(s.Width(15), s.Height(15), s.TextColor(okCol))
				})
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("小声提示").Style(s.FontSize(fsCaption), s.FontWeight(s.Semibold), s.TextColor(okInk))
				ui.Text("同语言换声会保留原来的台词和节奏，只替换说话人的音色。先把说话人的声音选好，再一次性生成。").Style(s.FontSize(fsMicro), s.TextColor(okInkSoft))
			})
		})
}
