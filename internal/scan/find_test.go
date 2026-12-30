package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"baizigui/internal/fsx"
)

func rels(t *testing.T, root, q string) []string {
	t.Helper()
	f, err := Find(context.Background(), root, q)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, h := range f.Hits {
		out = append(out, filepath.ToSlash(h.Rel))
	}
	if int64(len(out)) != min(f.Total, findMax) {
		t.Errorf("%q：列出 %d 個，總數說 %d", q, len(out), f.Total)
	}
	return out
}

func TestFind(t *testing.T) {
	d := t.TempDir()
	for _, p := range []string{"發票 b.pdf", "a 發票.pdf", "工作/2026/Invoice 臺北.PDF", "工作/發票/無關.txt", "工作/全形ＡＢＣ.txt",
		"Demo.app/Contents/發票.pdf", ".隱藏/發票.pdf", ".發票", "cafe\u0301.txt"} {
		put(t, filepath.Join(d, filepath.FromSlash(p)), 10)
	}
	for q, want := range map[string][]string{
		"發票":             {"a 發票.pdf", "發票 b.pdf", "工作/發票"}, // 近的在前；套件裡面和隱藏的不找
		"pdf 發票":         {"a 發票.pdf", "發票 b.pdf"},          // 每個字都要有，順序不拘
		"INVOICE":        {"工作/2026/Invoice 臺北.PDF"},
		"台北":             {"工作/2026/Invoice 臺北.PDF"},
		"臺北":             {"工作/2026/Invoice 臺北.PDF"},
		"abc":            {"工作/全形ＡＢＣ.txt"},
		"caf\u00e9":      {"cafe\u0301.txt"},
		"demo":           {"Demo.app"},
		"沒有這個":           {},
		"  ":             {},
		"*":              {},
		"../":            {},
		filepath.Base(d): {}, // 只看底下的名稱，不看自己的路徑
	} {
		if got := rels(t, d, q); !reflect.DeepEqual(got, want) {
			t.Errorf("找 %q 得到 %v，應該是 %v", q, got, want)
		}
	}
	f, _ := Find(context.Background(), d, "工作")
	if len(f.Hits) != 1 || !f.Hits[0].Dir {
		t.Errorf("資料夾要標成資料夾：%+v", f.Hits)
	}
	if _, err := Find(context.Background(), filepath.Join(d, "a 發票.pdf"), "x"); err == nil {
		t.Error("檔案不能當成資料夾來找")
	}
	if _, err := Find(context.Background(), filepath.Join(d, "不見了"), "x"); err == nil {
		t.Error("資料夾不見了要說")
	}
}

func TestFindMany(t *testing.T) {
	d := t.TempDir()
	for i := range 3000 {
		put(t, filepath.Join(d, "深", fmt.Sprintf("檔 %04d.txt", i)), 0)
	}
	put(t, filepath.Join(d, "檔 近的.txt"), 0)
	f, err := Find(context.Background(), d, "檔")
	if err != nil {
		t.Fatal(err)
	}
	if f.Total != 3001 || len(f.Hits) != findMax {
		t.Fatalf("總數 %d，列出 %d", f.Total, len(f.Hits))
	}
	if f.Hits[0].Rel != "檔 近的.txt" || f.Hits[1].Rel != filepath.Join("深", "檔 0000.txt") || f.Hits[findMax-1].Rel != filepath.Join("深", "檔 0198.txt") {
		t.Errorf("留下的不是最前面的：%s、%s、%s", f.Hits[0].Rel, f.Hits[1].Rel, f.Hits[findMax-1].Rel)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if _, err := Find(ctx, d, "檔"); err == nil {
		t.Error("取消了就不該有結果")
	}
}

func TestFindStaysInside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("建立捷徑要另外的權限")
	}
	out, d := t.TempDir(), t.TempDir()
	put(t, filepath.Join(out, "祕密 目標.txt"), 10)
	if err := os.Symlink(out, filepath.Join(d, "捷徑")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(d, filepath.Join(d, "繞圈")); err != nil {
		t.Fatal(err)
	}
	if got := rels(t, d, "目標"); len(got) != 0 {
		t.Errorf("跟著捷徑走出去了：%v", got)
	}
	if got := rels(t, d, "繞圈"); len(got) != 1 {
		t.Errorf("繞圈的捷徑只該出現一次：%v", got)
	}
}

// 子資料夾掛的是另一顆磁碟時不進去，和算空間的範圍一樣。
func TestFindOneDisk(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "目標.txt"), 1)
	fi, err := os.Stat(d)
	if err != nil {
		t.Fatal(err)
	}
	here := fsx.Usage(d, fi).Dev
	for dev, want := range map[uint64]int64{here: 1, here + 1: 0} {
		f := &finder{ctx: context.Background(), words: []string{"目標"}, dev: dev, run: make(chan struct{}, 1)}
		if err := f.walk(d, ""); err != nil || f.Total != want {
			t.Errorf("磁碟相同 %v：找到 %d 個，應該是 %d（%v）", dev == here, f.Total, want, err)
		}
	}
}

func TestFindDenied(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("要用一般使用者才會被擋")
	}
	d := t.TempDir()
	put(t, filepath.Join(d, "鎖住/目標.txt"), 1)
	put(t, filepath.Join(d, "目標.txt"), 1)
	if err := os.Chmod(filepath.Join(d, "鎖住"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(d, "鎖住"), 0o755) })
	f, err := Find(context.Background(), d, "目標")
	if err != nil || f.Total != 1 || f.Denied != 1 {
		t.Errorf("看不到的資料夾要算出來，其他的照常找：%+v %v", f, err)
	}
	if _, err := Find(context.Background(), filepath.Join(d, "鎖住"), "目標"); err == nil {
		t.Error("一開始的資料夾就看不到，要說原因")
	}
}

func FuzzFold(f *testing.F) {
	for _, s := range []string{"臺北", "Ａ", "ﬁ", "e\u0301", "\xff", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if x := fold(s); strings.Contains(x, "臺") || fold(x) != fold(fold(x)) {
			t.Errorf("%q 換算後是 %q", s, x)
		}
	})
}
