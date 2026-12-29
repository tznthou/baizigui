package server

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	thumbSide = 240
	maxDecode = 64 << 20 // 解碼後最多占多少記憶體；再大就不預覽
	// 看內容時放寬，手機拍的照片才看得到。一次只解一張，看完就還。
	maxPeekDecode = 256 << 20
)

var errNoThumb = errors.New("這種檔案沒有預覽")

// thumbnail 產生預覽圖。macOS 交給系統的 Quick Look（另開行程，做完就釋放記憶體），
// 其他情況（包括 Windows）只解碼不太大的 JPEG、PNG、GIF。
func thumbnail(ctx context.Context, path string) ([]byte, string, error) {
	return picture(ctx, path, thumbSide, maxDecode)
}

func picture(ctx context.Context, path string, side int, limit int64) ([]byte, string, error) {
	if runtime.GOOS == "darwin" {
		if b, err := quickLook(ctx, "/usr/bin/qlmanage", path, side); err == nil {
			return b, "image/png", nil
		}
	}
	b, err := decodePicture(path, side, limit)
	return b, "image/jpeg", err
}

func quickLook(ctx context.Context, tool, path string, side int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "baizigui-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := exec.CommandContext(ctx, tool, "-t", "-s", strconv.Itoa(side), "-o", dir, path).Run(); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if strings.EqualFold(filepath.Ext(e.Name()), ".png") {
			return os.ReadFile(filepath.Join(dir, e.Name()))
		}
	}
	return nil, errNoThumb
}

var decoding sync.Mutex

// pixelBytes 估計解碼時每個像素要多少記憶體。JPEG 可能是漸進式，解碼途中比結果大得多，所以從寬估。
func pixelBytes(m color.Model) int64 {
	if _, ok := m.(color.Palette); ok || m == color.GrayModel {
		return 1
	}
	if m == color.RGBAModel || m == color.NRGBAModel {
		return 4
	}
	return 8
}

func decodeThumb(path string) ([]byte, error) { return decodePicture(path, thumbSide, maxDecode) }

func decodePicture(path string, side int, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, errNoThumb
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > limit/pixelBytes(cfg.ColorModel) {
		return nil, errNoThumb
	}
	decoding.Lock() // 一次只解一張，兩張大圖不會同時占記憶體
	defer decoding.Unlock()
	defer debug.FreeOSMemory()
	if _, err := f.Seek(0, 0); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, errNoThumb
	}
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	if m := max(w, h); m > side {
		w, h = max(1, w*side/m), max(1, h*side/m)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// 每個點取格子裡幾處的平均，縮小後截圖上的字才認得出來。
	n := min(4, max(1, sb.Dx()/w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b uint32
			for i := range n * n {
				c := src.At(sb.Min.X+(x*n+i%n)*sb.Dx()/(w*n), sb.Min.Y+(y*n+i/n)*sb.Dy()/(h*n))
				cr, cg, cb, a := c.RGBA()
				r, g, b = r+cr+0xffff-a, g+cg+0xffff-a, b+cb+0xffff-a // 透明的地方當成白底
			}
			k := uint32(n*n) << 8
			dst.SetRGBA(x, y, color.RGBA{uint8(r / k), uint8(g / k), uint8(b / k), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
