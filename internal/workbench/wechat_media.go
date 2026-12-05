//go:build wxhelper

package workbench

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	stddraw "image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/vivaui/viva/gfx"
)

const (
	wechatThumbMaxWidth  = 230
	wechatThumbMaxHeight = 170
	wechatThumbCacheSize = 64
	wechatThumbWorkers   = 3
	wechatThumbSourceMax = 20 << 20
	wechatThumbPixelMax  = 32 << 20
)

func (state *State) ensureWeChatThumbs() {
	wechatState := &state.wechat
	if wechatState.thumbs == nil {
		wechatState.thumbs = map[string]*weChatThumb{}
	}
	if wechatState.thumbSlots == nil {
		wechatState.thumbSlots = make(chan struct{}, wechatThumbWorkers)
	}
	if wechatState.thumbResults == nil {
		wechatState.thumbResults = make(chan weChatThumbResult, 128)
	}
}

// wechatThumbnail returns "ok", "loading" or an error string. Decoding and
// scaling happen on a small worker pool; paint only reads the cached bitmap.
func (state *State) wechatThumbnail(path string) (gfx.Bitmap, string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return gfx.Bitmap{}, "empty"
	}
	state.ensureWeChatThumbs()
	wechatState := &state.wechat
	wechatState.thumbUse++
	use := wechatState.thumbUse
	if item := wechatState.thumbs[path]; item != nil {
		item.lastUse = use
		if item.err != "" {
			return gfx.Bitmap{}, item.err
		}
		if item.loading {
			return gfx.Bitmap{}, "loading"
		}
		return item.bitmap, "ok"
	}
	select {
	case wechatState.thumbSlots <- struct{}{}:
	default:
		return gfx.Bitmap{}, "loading"
	}
	item := &weChatThumb{loading: true, lastUse: use}
	wechatState.thumbs[path] = item
	results := wechatState.thumbResults
	slots := wechatState.thumbSlots
	go func() {
		bitmap, err := loadWeChatThumbnail(path)
		<-slots
		// The channel holds 128 results while at most three decodes run, so a
		// blocking send never keeps a worker waiting on a full queue.
		results <- weChatThumbResult{key: path, bitmap: bitmap, err: err}
	}()
	return gfx.Bitmap{}, "loading"
}

func (state *State) trimWeChatThumbs() {
	wechatState := &state.wechat
	for len(wechatState.thumbs) > wechatThumbCacheSize {
		var oldestKey string
		var oldest uint64
		for key, item := range wechatState.thumbs {
			if item.loading {
				continue
			}
			if oldestKey == "" || item.lastUse < oldest {
				oldestKey, oldest = key, item.lastUse
			}
		}
		if oldestKey == "" {
			return
		}
		delete(wechatState.thumbs, oldestKey)
	}
}

func loadWeChatThumbnail(path string) (gfx.Bitmap, error) {
	info, err := os.Stat(path)
	if err != nil {
		return gfx.Bitmap{}, err
	}
	if info.IsDir() {
		return gfx.Bitmap{}, fmt.Errorf("%s is a directory", filepath.Base(path))
	}
	if info.Size() > wechatThumbSourceMax {
		return gfx.Bitmap{}, fmt.Errorf("%s is too large for a thumbnail", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return gfx.Bitmap{}, err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, err
	}
	if config.Width <= 0 || config.Height <= 0 {
		return gfx.Bitmap{}, fmt.Errorf("invalid image dimensions")
	}
	if int64(config.Width)*int64(config.Height) > wechatThumbPixelMax {
		return gfx.Bitmap{}, fmt.Errorf("image dimensions exceed the thumbnail limit")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, err
	}
	width, height := wechatThumbnailSize(config.Width, config.Height)
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), source, source.Bounds(), stddraw.Src, nil)

	hash := fnv.New64a()
	_, _ = hash.Write([]byte(path))
	_, _ = hash.Write([]byte(fmt.Sprintf("|%d|%d", info.Size(), info.ModTime().UnixNano())))
	return gfx.Bitmap{Pix: dst.Pix, Width: width, Height: height, Stride: dst.Stride, ID: hash.Sum64(), Version: 1}, nil
}

func wechatThumbnailSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 1, 1
	}
	scale := float64(wechatThumbMaxWidth) / float64(width)
	if limit := float64(wechatThumbMaxHeight) / float64(height); limit < scale {
		scale = limit
	}
	if scale > 1 {
		scale = 1
	}
	outWidth := int(float64(width) * scale)
	outHeight := int(float64(height) * scale)
	if outWidth < 1 {
		outWidth = 1
	}
	if outHeight < 1 {
		outHeight = 1
	}
	return outWidth, outHeight
}
