package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"baizigui/internal/kind"
)

func put(t *testing.T, path string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + n)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRun(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "a.mp4"), 64<<10)
	put(t, filepath.Join(d, "sub/b.png"), 32<<10)
	put(t, filepath.Join(d, "sub/deep/c.png"), 8<<10)
	put(t, filepath.Join(d, "X.app/Contents/bin"), 16<<10)
	if err := os.Link(filepath.Join(d, "a.mp4"), filepath.Join(d, "a2.mp4")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(d, filepath.Join(d, "sub/loop")); err != nil {
		t.Fatal(err)
	}
	r, err := Run(context.Background(), d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Files != 6 {
		t.Errorf("檔案數 = %d", r.Files)
	}
	want := int64(120 << 10)
	if runtime.GOOS == "windows" {
		want += 64 << 10 // Windows 上為了速度不查硬連結
	}
	if r.Size < want || r.Size > want+20<<10 {
		t.Errorf("大小 = %d，硬連結應該只算一次", r.Size)
	}
	if r.Main() != kind.Media {
		t.Errorf("主要種類 = %v", r.Main())
	}
	if r.Dirs[0].Name != "sub" {
		t.Errorf("子資料夾沒有由大到小：%s", r.Dirs[0].Name)
	}
	if a := r.Find("X.app"); a == nil || !a.Opaque || len(a.Dirs) != 0 {
		t.Error("套件不該展開")
	}
	if s := r.Find("sub"); s == nil || s.Pruned {
		t.Error("第一層應該保留細節")
	}
	if r.Find("sub/deep") != nil {
		t.Error("小而深的資料夾應該省略細節")
	}
	if r.Find("沒有") != nil {
		t.Error("不存在的應該是 nil")
	}
}

func Test只留最大的幾個檔案(t *testing.T) {
	d := t.TempDir()
	for i := 1; i <= topFiles+5; i++ {
		put(t, filepath.Join(d, fmt.Sprintf("f%02d", i)), i*4096)
	}
	r, err := Run(context.Background(), d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Top) != topFiles || r.RestN != 5 {
		t.Fatalf("top=%d rest=%d", len(r.Top), r.RestN)
	}
	var sum int64
	for i, f := range r.Top {
		sum += f.Size
		if i > 0 && f.Size > r.Top[i-1].Size {
			t.Fatal("沒有由大到小")
		}
	}
	if sum+r.Rest != r.Size {
		t.Errorf("加總對不起來：%d + %d != %d", sum, r.Rest, r.Size)
	}
	if r.Top[0].Name != fmt.Sprintf("f%02d", topFiles+5) {
		t.Errorf("最大的是 %s", r.Top[0].Name)
	}
}

func TestRun錯誤(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "f"), 1)
	if _, err := Run(context.Background(), filepath.Join(d, "f"), nil); err == nil {
		t.Error("檔案不是資料夾")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, d, nil); err == nil {
		t.Error("取消後應該回傳錯誤")
	}
}
