package app

import "github.com/egoist/mygo/ui"

func mustSVG(s string) *ui.SVG { return ui.MustParseSVG([]byte(s)) }

const svgOpen = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">`
const svgEnd = `</svg>`

var (
	// 品牌标记：与 resources/icon.png 的声波图形同构（32 格坐标按 24 格缩放，
	// 实心五条圆角条），rail 品牌块与 Dock 图标保持一致。
	icoBrand    = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><rect x="3.75" y="8.25" width="2.25" height="7.5" rx="1.125"/><rect x="7.5" y="5.25" width="2.25" height="13.5" rx="1.125"/><rect x="11.25" y="3" width="2.25" height="18" rx="1.125"/><rect x="15" y="6.75" width="2.25" height="10.5" rx="1.125"/><rect x="18.75" y="9" width="2.25" height="6" rx="1.125"/></svg>`)
	icoFilm     = mustSVG(svgOpen + `<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M7.5 4v16M16.5 4v16M3 8.5h4.5M3 15.5h4.5M16.5 8.5H21M16.5 15.5H21"/></svg>`)
	icoMic      = mustSVG(svgOpen + `<rect x="9" y="3" width="6" height="11" rx="3"/><path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21M9 21h6"/></svg>`)
	icoWave     = mustSVG(svgOpen + `<path d="M3 12h1.5M7 8.5v7M10.5 5v14M14 9.5v5M17.5 7v10M21 11v2"/></svg>`)
	icoGear     = mustSVG(svgOpen + `<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-2.9 1.2V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-2.9-1.2l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1A1.7 1.7 0 0 0 4.1 14H4a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.2-2.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1A1.7 1.7 0 0 0 11 4.1V4a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 2.9 1.2l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1A1.7 1.7 0 0 0 19.9 11H20a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"/></svg>`)
	icoPlay     = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M8 5.6c0-.9 1-1.4 1.7-.9l8.4 6.4c.6.4.6 1.3 0 1.8l-8.4 6.4c-.7.5-1.7 0-1.7-.9z"/></svg>`)
	icoPause    = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><rect x="6.5" y="5" width="3.6" height="14" rx="1.3"/><rect x="13.9" y="5" width="3.6" height="14" rx="1.3"/></svg>`)
	icoBack     = mustSVG(svgOpen + `<path d="M19 12H5M11 18l-6-6 6-6"/></svg>`)
	icoUpload   = mustSVG(svgOpen + `<path d="M12 16V4M7.5 8.5 12 4l4.5 4.5M4 16v2.5A2.5 2.5 0 0 0 6.5 21h11a2.5 2.5 0 0 0 2.5-2.5V16"/></svg>`)
	icoExport   = mustSVG(svgOpen + `<path d="M12 4v12M7.5 11.5 12 16l4.5-4.5M4 16v2.5A2.5 2.5 0 0 0 6.5 21h11a2.5 2.5 0 0 0 2.5-2.5V16"/></svg>`)
	icoPlus     = mustSVG(svgOpen + `<path d="M12 5v14M5 12h14"/></svg>`)
	icoCheck    = mustSVG(svgOpen + `<path d="m5 12.5 4.5 4.5L19 7.5"/></svg>`)
	icoSpark    = mustSVG(svgOpen + `<path d="M12 3.5 13.8 9l5.5 1.8-5.5 1.8L12 18l-1.8-5.4L4.7 10.8 10.2 9z"/><path d="M19 3.5v3M17.5 5h3M5.5 17.5v2.5M4.25 18.75h2.5"/></svg>`)
	icoUser     = mustSVG(svgOpen + `<circle cx="12" cy="8" r="3.4"/><path d="M5 20c.7-3.4 3.4-5.2 7-5.2s6.3 1.8 7 5.2"/></svg>`)
	icoSearch   = mustSVG(svgOpen + `<circle cx="10.8" cy="10.8" r="6.3"/><path d="m15.5 15.5 4 4"/></svg>`)
	icoVolume   = mustSVG(svgOpen + `<path d="M4 9.5h3l4.5-3.5v12L7 14.5H4z"/><path d="M15 9a4 4 0 0 1 0 6M17.5 6.5a7.5 7.5 0 0 1 0 11"/></svg>`)
	icoClose    = mustSVG(svgOpen + `<path d="M6 6l12 12M18 6 6 18"/></svg>`)
	icoChevR    = mustSVG(svgOpen + `<path d="m9 5 7 7-7 7"/></svg>`)
	icoDots     = mustSVG(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><circle cx="6" cy="12" r="1.7"/><circle cx="12" cy="12" r="1.7"/><circle cx="18" cy="12" r="1.7"/></svg>`)
	icoClock    = mustSVG(svgOpen + `<circle cx="12" cy="12" r="8.5"/><path d="M12 7.5V12l3 2"/></svg>`)
	icoInfo     = mustSVG(svgOpen + `<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 8h.01"/></svg>`)
	icoFolder   = mustSVG(svgOpen + `<path d="M3.5 7.5A2 2 0 0 1 5.5 5.5h4l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg>`)
	icoLink     = mustSVG(svgOpen + `<path d="M10 13.5a4 4 0 0 0 5.7 0l2.3-2.3a4 4 0 0 0-5.7-5.7L11 6.8"/><path d="M14 10.5a4 4 0 0 0-5.7 0L6 12.8a4 4 0 0 0 5.7 5.7l1.3-1.3"/></svg>`)
	icoScissors = mustSVG(svgOpen + `<circle cx="6" cy="6" r="2.5"/><circle cx="6" cy="18" r="2.5"/><path d="M8 7.5 20 18M8 16.5 20 6"/></svg>`)
	icoTrash    = mustSVG(svgOpen + `<path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l.8 12.5h9.4L17.5 7"/><path d="M10 11v5M14 11v5"/></svg>`)
	// 撤销/重做（时间轴传输行）。
	icoUndo      = mustSVG(svgOpen + `<path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11"/></svg>`)
	icoRedo      = mustSVG(svgOpen + `<path d="m15 14 5-5-5-5"/><path d="M20 9H9.5a5.5 5.5 0 0 0 0 11H13"/></svg>`)
	icoVoiceSwap = mustSVG(svgOpen + `<path d="M4 8.5a8 8 0 0 1 13.5-3.5M20 15.5A8 8 0 0 1 6.5 19"/><path d="M17.5 2.5 18 5.3l-2.8.5M6.5 21.5 6 18.7l2.8-.5"/><path d="M9.5 12.2c.9.7 1.9 1 2.5 1s1.6-.3 2.5-1"/><path d="M9 9.5v.8M15 9.5v.8"/></svg>`)
	icoText      = mustSVG(svgOpen + `<path d="M6 4.5h12a1.5 1.5 0 0 1 1.5 1.5v12a1.5 1.5 0 0 1-1.5 1.5H6A1.5 1.5 0 0 1 4.5 18V6A1.5 1.5 0 0 1 6 4.5z"/><path d="M8 9.5h8M8 13h8M8 16.5h5"/></svg>`)
)
