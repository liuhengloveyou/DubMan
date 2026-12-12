package player

import "github.com/egoist/mygo/ui"

// View embeds the player's video image in the current MyGo scene graph.
//
// MyGo beta.12 follows native.Texture presentation and ui.Bitmap updates
// directly, so the player does not need the pre-beta.12 Context.Services
// invalidation hook. The parent layout controls the element's size.
func View(_ *ui.Context, p *Player) ui.Element {
	if p == nil {
		return ui.Box()
	}
	return ui.Image(func() ui.ImageSource { return p.ImageSource() }).Fit(ui.Contain).Draw(func(_ *ui.Painter, r ui.Rect) {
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
