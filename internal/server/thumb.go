package server

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const (
	thumbSide = 240
	maxDecode = 64 << 20 // 解碼後最多占多少記憶體；再大就不預覽
)

var errNoThumb = errors.New("這種檔案沒有預覽")

// thumbnail 產生預覽圖。macOS 交給系統的 Quick Look（另開行程，做完就釋放記憶體），
// 其他情況（包括 Windows）只解碼不太大的 JPEG、PNG、GIF。
func thumbnail(ctx context.Context, path string) ([]byte, string, error) {
	if runtime.GOOS == "darwin" {
		if b, err := quickLook(ctx, "/usr/bin/qlmanage", path); err == nil {
			return b, "image/png", nil
		}
	}
	b, err := decodeThumb(path)
	return b, "image/jpeg", err
}

func quickLook(ctx context.Context, tool, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "baizigui-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := exec.CommandContext(ctx, tool, "-t", "-s", "240", "-o", dir, path).Run(); err != nil {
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

func decodeThumb(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, errNoThumb
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxDecode/pixelBytes(cfg.ColorModel) {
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
	if m := max(w, h); m > thumbSide {
		w, h = max(1, w*thumbSide/m), max(1, h*thumbSide/m)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	one := image.Rect(0, 0, 1, 1)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := image.Pt(sb.Min.X+x*sb.Dx()/w, sb.Min.Y+y*sb.Dy()/h)
			draw.Draw(dst, one.Add(image.Pt(x, y)), src, p, draw.Over)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
