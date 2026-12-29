package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"baizigui/internal/fsx"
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
	if a := r.Pack().Find("X.app"); a == nil || !a.Opaque || len(a.Dirs) != 0 {
		t.Error("套件不該展開")
	}
	if s := r.Pack().Find("sub"); s == nil || s.Pruned {
		t.Error("第一層應該保留細節")
	}
	if r.Pack().Find("sub/deep") != nil {
		t.Error("小而深的資料夾應該省略細節")
	}
	if r.Pack().Find("沒有") != nil {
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

// 照最老實的方法一個一個查，跟 Run 的結果對照。BAIZI_CHECK 可以指定真實的資料夾。
func Test和逐一查詢的結果一樣(t *testing.T) {
	d := t.TempDir()
	for i := range 300 {
		put(t, filepath.Join(d, fmt.Sprintf("甲%d/乙%d/檔案 %d.pdf", i%7, i%31, i)), i*97)
	}
	put(t, filepath.Join(d, "甲1/Demo.app/Contents/bin"), 9000)
	put(t, filepath.Join(d, "甲2/空檔.txt"), 0)
	for i := range 40 { // 分散在各處的硬連結，同時掃也只能算一次
		if err := os.Link(filepath.Join(d, "甲0/乙0/檔案 217.pdf"), filepath.Join(d, fmt.Sprintf("甲%d/連結 %d", i%7, i))); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink("/", filepath.Join(d, "甲3/捷徑"))
	deep := d
	for i := range 60 {
		deep = filepath.Join(deep, fmt.Sprintf("深%d", i))
	}
	put(t, filepath.Join(deep, "底.txt"), 5000)

	for _, root := range append([]string{d}, filepath.SplitList(os.Getenv("BAIZI_CHECK"))...) {
		rfi, err := os.Stat(root)
		if err != nil {
			t.Fatal(err)
		}
		dev := fsx.Usage(root, rfi).Dev
		var files, size int64
		seen := map[uint64]bool{}
		_ = filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			fi, err := os.Lstat(p)
			if err != nil {
				return nil
			}
			st := fsx.Usage(p, fi)
			if fi.IsDir() {
				if st.Dev != dev || p == "/System/Volumes" {
					return filepath.SkipDir
				}
				return nil
			}
			files++
			if st.Nlink <= 1 || !seen[st.Ino] {
				size += st.Alloc
			}
			seen[st.Ino] = st.Nlink > 1
			return nil
		})
		r, err := Run(context.Background(), root, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.Files != files || r.Size != size {
			t.Errorf("%s：%d 個 %d，應該是 %d 個 %d", root, r.Files, r.Size, files, size)
		}
		t.Logf("%s：%d 個檔案，%d MB", root, files, size>>20)
	}
}

func Test取消會停下來(t *testing.T) {
	d := t.TempDir()
	for i := range 400 {
		put(t, filepath.Join(d, fmt.Sprintf("%d/%d/f", i%20, i)), 1)
	}
	for i := range 50 {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(time.Duration(i)*20*time.Microsecond, cancel)
		_, err := Run(ctx, d, nil) // 不能卡住，也不能把掃到一半的當成結果
		if err == nil && ctx.Err() != nil && i == 0 {
			t.Error("取消後不該有結果")
		}
		cancel()
	}
}

// BAIZI_BENCH 指定資料夾，比較同時讀幾個最快。
func BenchmarkRun(b *testing.B) {
	root := os.Getenv("BAIZI_BENCH")
	if root == "" {
		b.Skip("沒有指定 BAIZI_BENCH")
	}
	old := workers
	defer func() { workers = old }()
	for _, n := range []int{1, 2, 4, 6, 8, 16, 32} {
		workers = func() int { return n }
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			for b.Loop() {
				if _, err := Run(context.Background(), root, nil); err != nil {
					b.Fatal(err)
				}
			}
		})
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

// 同樣大的照名稱排，沒列出來的也要算進數量，重掃時畫面才不會跳動。
func Test一樣大的順序固定(t *testing.T) {
	root := t.TempDir()
	const n = 60
	for i := range n {
		i = i * 37 % n // 不照名稱順序建立
		p := filepath.Join(root, fmt.Sprintf("d%02d", i))
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range []string{filepath.Join(p, "x"), filepath.Join(root, fmt.Sprintf("f%02d", i))} {
			if err := os.WriteFile(f, make([]byte, 5000), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	d, err := Run(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Dirs) != n || len(d.Top) != topFiles || d.RestN != n-topFiles || d.Rest != (n-topFiles)*d.Top[0].Size || d.Files != 2*n {
		t.Fatalf("%d 個資料夾、%d 個檔案，沒列出 %d 個共 %d，總共 %d", len(d.Dirs), len(d.Top), d.RestN, d.Rest, d.Files)
	}
	for i := range d.Dirs {
		if want := fmt.Sprintf("d%02d", i); d.Dirs[i].Name != want {
			t.Fatalf("第 %d 個資料夾是 %s", i, d.Dirs[i].Name)
		}
	}
	for i := range d.Top {
		if want := fmt.Sprintf("f%02d", i); d.Top[i].Name != want {
			t.Fatalf("第 %d 個檔案是 %s", i, d.Top[i].Name)
		}
	}
}

// 壓起來再一層一層解開，要和原本的一模一樣。
func Test壓起來再解開(t *testing.T) {
	root := t.TempDir()
	for i := range 300 {
		put(t, filepath.Join(root, fmt.Sprintf("大 %d/中 %d/小 %d", i%3, i%7, i%11), fmt.Sprintf("檔案 😀 %d.%s", i, []string{"jpg", "mp4", "pdf", "zip", "go", "x"}[i%6])), 200<<10+i)
	}
	put(t, filepath.Join(root, "很多/0"), 0)
	for i := range topFiles + 5 {
		put(t, filepath.Join(root, "很多", fmt.Sprint("f", i)), 1000*i)
	}
	put(t, filepath.Join(root, "X.app/Contents/bin"), 16<<10)
	if err := os.MkdirAll(filepath.Join(root, "空的"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range append([]string{root}, filepath.SplitList(os.Getenv("BAIZI_CHECK"))...) {
		d, err := Run(context.Background(), p, nil)
		if err != nil {
			t.Fatal(err)
		}
		pk, n := d.Pack(), 0
		var check func(rel string, want *Dir)
		check = func(rel string, want *Dir) {
			n++
			got := pk.Find(rel)
			if want.Pruned {
				if got != nil {
					t.Fatalf("%s 省略過，不該找得到", rel)
				}
				return
			}
			flat := *want
			flat.Dirs = nil
			for _, c := range want.Dirs {
				k := *c
				k.Dirs, k.Top, k.Rest, k.RestN = nil, nil, 0, 0
				flat.Dirs = append(flat.Dirs, &k)
			}
			if got == nil || !reflect.DeepEqual(clean(*got), clean(flat)) {
				t.Fatalf("%s：%+v，應該是 %+v", rel, got, flat)
			}
			for _, c := range want.Dirs {
				check(filepath.Join(rel, c.Name), c)
			}
		}
		check(".", d)
		if pk.Find("沒有") != nil || pk.Find("很多/f1") != nil || pk.Find("很多/沒有/更深") != nil {
			t.Error("不存在的不該找得到")
		}
		t.Logf("%s：%d 個資料夾，%d KB", p, n, pk.Size()>>10)
	}
}

// 空的和沒有，不必分。
func clean(d Dir) Dir {
	if len(d.Top) == 0 {
		d.Top = nil
	}
	return d
}

func Test壓起來的旗標和長度(t *testing.T) {
	p := (&Dir{Name: "根", Dirs: []*Dir{{Name: "鎖住", Denied: true}, {Name: "套件", Opaque: true}, {Name: "省略", Pruned: true}}}).Pack()
	d := p.Find("")
	if len(d.Dirs) != 3 || !d.Dirs[0].Denied || d.Dirs[0].Opaque || !d.Dirs[1].Opaque || !d.Dirs[2].Pruned || d.Dirs[2].Denied {
		t.Errorf("%+v %+v %+v", d.Dirs[0], d.Dirs[1], d.Dirs[2])
	}
	if cap(p.b) != len(p.b) {
		t.Errorf("多占了 %d", cap(p.b)-len(p.b))
	}
}
