package app

// 临时预览：渲染整页写到 /tmp，确认 rail 品牌块图标效果后删除。
// 用法：go test ./app/ -run TestPreviewRender -count=1

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPreviewRender(t *testing.T) {
	a := newApp()
	a.page.Set(pageVoices)
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	img := tt.Image()
	f, err := os.Create("/tmp/rail_preview.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
