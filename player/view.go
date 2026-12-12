package player

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// View embeds the player's video image in the current MyGo scene graph.
//
// MyGo beta.12 no longer exposes the old Context.Services.Invalidate hook.
// A per-view signal bridges renderer frame notifications into MyGo's
// reactive image binding, so each decoded frame schedules a scene update.
func View(ctx *ui.Context, p *Player) ui.Element {
	if p == nil {
		return ui.Box()
	}
	frameVersion := ui.NewSignal(uint64(0))
	if ctx != nil {
		p.setInvalidate(func() {
			ctx.Post(func() {
				frameVersion.Set(frameVersion.Peek() + 1)
			})
		})
	}
	return ui.Box().
		Style(style.Width(style.Fill), style.Height(style.Fill)).
		Children(func() {
			ui.Image(func() ui.ImageSource {
				frameVersion.Get()
				return p.ImageSource()
			}).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill))
		}).
		Draw(func(painter *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			scale := painter.Scale()
			w, h := int(r.W*scale), int(r.H*scale)
			w &^= 1
			h &^= 1
			if w > 0 && h > 0 {
				p.SetRenderSize(w, h)
			}
		})
}
