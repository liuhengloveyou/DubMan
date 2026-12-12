package player

import (
	"image"
	"image/color"
	"sync"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type stubRenderer struct {
	mu            sync.Mutex
	src           ui.ImageSource
	viewportW     int
	viewportH     int
	viewportCalls int
	videoW        int
	videoH        int
	redrawCalls   int
	frames        uint64
	closed        bool
}

func (s *stubRenderer) SetViewportSize(w, h int) {
	s.mu.Lock()
	s.viewportW, s.viewportH = w, h
	s.viewportCalls++
	s.mu.Unlock()
}
func (s *stubRenderer) SetVideoSize(w, h int) {
	s.mu.Lock()
	s.videoW, s.videoH = w, h
	s.mu.Unlock()
}
func (s *stubRenderer) RequestRedraw() {
	s.mu.Lock()
	s.redrawCalls++
	s.mu.Unlock()
}
func (s *stubRenderer) FramesRendered() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frames
}
func (s *stubRenderer) FrameSize() (w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.videoW, s.videoH
}
func (s *stubRenderer) ImageSource() ui.ImageSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.src
}
func (s *stubRenderer) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}
func (s *stubRenderer) setSource(src ui.ImageSource, w, h int) {
	s.mu.Lock()
	s.src, s.videoW, s.videoH = src, w, h
	s.frames++
	s.mu.Unlock()
}
func (s *stubRenderer) lastViewport() (w, h, calls int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewportW, s.viewportH, s.viewportCalls
}
func makeSplitBitmap(w, h int, top, bottom color.RGBA) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		c := top
		if y >= h/2 { c = bottom }
		for x := range w { img.SetRGBA(x, y, c) }
	}
	return ui.NewBitmap(img)
}
func testView(p *Player) {
	View(ui.Current(), p).Style(style.Width(style.Fill), style.Height(style.Fill))
}

func TestViewNilPlayer(t *testing.T) {
	tt := ui.NewTester(func() { testView(nil) }, 120, 80)
	tt.Frame()
	if img := tt.Image(); img == nil {
		t.Fatal("View(nil) did not produce a renderable scene")
	}
}

func TestViewBindsFrameNotifications(t *testing.T) {
	stub := &stubRenderer{}
	p := &Player{renderer: stub, snap: Snapshot{State: StatePlaying}}
	tt := ui.NewTester(func() { testView(p) }, 160, 120)
	tt.Frame()

	p.mu.RLock()
	hasInvalidationBridge := p.invalidate != nil
	p.mu.RUnlock()
	if !hasInvalidationBridge {
		t.Fatal("View did not bind renderer frame notifications to MyGo")
	}
	p.notifyFrame()
	tt.Frame()
	if tt.Image() == nil {
		t.Fatal("frame notification left the scene without an image")
	}
}

func TestViewReportsPhysicalViewportSizeEvenPixels(t *testing.T) {
	stub := &stubRenderer{}
	p := &Player{renderer: stub, snap: Snapshot{State: StatePlaying}}
	tt := ui.NewTester(func() { testView(p) }, 161, 121)
	tt.Frame()

	w, h, calls := stub.lastViewport()
	if calls == 0 || w != 160 || h != 120 {
		t.Fatalf("1x odd viewport: got (%d,%d) calls=%d, want (160,120) calls>0", w, h, calls)
	}
	tt = ui.NewTester(func() { testView(p) }, 160, 120)
	tt.SetScale(2)
	tt.Frame()
	w, h, _ = stub.lastViewport()
	if w != 320 || h != 240 {
		t.Fatalf("scaled physical viewport: got (%d,%d), want (320,240)", w, h)
	}
	tt = ui.NewTester(func() { testView(p) }, 100, 80)
	tt.SetScale(1.25)
	tt.Frame()
	w, h, _ = stub.lastViewport()
	if w != 124 || h != 100 {
		t.Fatalf("odd physical viewport: got (%d,%d), want (124,100)", w, h)
	}
}

func TestViewZeroSizeDoesNotReportViewport(t *testing.T) {
	stub := &stubRenderer{}
	p := &Player{renderer: stub, snap: Snapshot{State: StatePlaying}}
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			View(ui.Current(), p).Style(style.Width(0), style.Height(0))
		})
	}, 160, 120)
	tt.Frame()
	if w, h, calls := stub.lastViewport(); calls != 0 {
		t.Fatalf("zero-sized View called SetViewportSize(%d,%d) %d times, want 0", w, h, calls)
	}
}

func TestViewOverlayCompositing(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	stub := &stubRenderer{}
	stub.setSource(makeSplitBitmap(160, 120, red, blue), 160, 120)
	p := &Player{renderer: stub, snap: Snapshot{State: StatePlaying}}
	tt := ui.NewTester(func() {
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			View(ui.Current(), p).Style(style.Width(style.Fill), style.Height(style.Fill))
			ui.Box().Style(style.Position(style.Absolute), style.Left(70), style.Top(50),
				style.Width(20), style.Height(20), style.Background(style.RGB(0, 255, 0)))
		})
	}, 160, 120)
	p.notifyFrame()
	tt.Frame()
	img := tt.Image()
	if img == nil { t.Fatal("missing rendered image") }
	top, bottom, mid := img.RGBAAt(120, 25), img.RGBAAt(120, 95), img.RGBAAt(80, 60)
	if top.R < 220 || top.B > 20 { t.Fatalf("top expected RED, got %+v", top) }
	if bottom.B < 220 || bottom.R > 20 { t.Fatalf("bottom expected BLUE, got %+v", bottom) }
	if mid.G < 220 || mid.R > 20 || mid.B > 20 { t.Fatalf("center overlay expected GREEN, got %+v", mid) }
}
