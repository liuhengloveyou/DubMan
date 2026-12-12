package player

import "github.com/egoist/mygo/ui"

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
	return ui.Image(func() ui.ImageSource {
		frameVersion.Get()
		return p.ImageSource()
	}).Fit(ui.Contain).Draw(func(_ *ui.Painter, r ui.Rect) {
		if r.W <= 0 || r.H <= 0 {
			return
		}
		w, h := int(r.W), int(r.H)
		// Round to even dimensions to keep video/GPU scaling clean.
		w &^= 1
		h &^= 1
		if w > 0 && h > 0 {
			p.SetRenderSize(w, h)
		}
	})
}
