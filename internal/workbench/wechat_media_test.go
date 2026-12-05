//go:build wxhelper && windows

package workbench

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWeChatThumbnailWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shot.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	im := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			im.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	if err := png.Encode(file, im); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	_, options := newWorld(t)
	state := newTestState(t, options)
	if _, status := state.wechatThumbnail(path); status != "loading" {
		t.Fatalf("first call = %q", status)
	}
	for attempt := 0; attempt < 40; attempt++ {
		time.Sleep(10 * time.Millisecond)
		state.pumpWeChat()
		item := state.wechat.thumbs[path]
		if item != nil && !item.loading {
			if item.err != "" {
				t.Fatalf("thumbnail error: %s", item.err)
			}
			if item.bitmap.Width != 120 || item.bitmap.Height != 80 {
				t.Fatalf("bitmap = %dx%d", item.bitmap.Width, item.bitmap.Height)
			}
			return
		}
	}
	t.Logf("thumb = %+v", state.wechat.thumbs[path])
	t.Fatal("thumbnail did not finish")
}
