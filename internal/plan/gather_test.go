package plan

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func customers(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	for _, n := range []string{
		"散.txt", "2026/總表.txt", "2026/甲/發票.pdf", "2026/甲/合約.pdf", "2026/乙/發票.pdf", "2025/舊/發票.pdf",
		"官網/package.json", "官網/發票.pdf", "2026/甲/網站/go.mod", "2026/甲/網站/發票.pdf", "2026/甲/深/更深/最深/發票.pdf",
		".藏/發票.pdf", "node_modules/發票.pdf", "A.app/發票.pdf", Hold + "/發票.pdf", "2026/甲/半.crdownload", "2026/甲/.x", "2026/甲/捷徑.lnk",
	} {
		put(t, filepath.Join(d, n), n)
	}
	if err := os.MkdirAll(filepath.Join(d, "空的/也空"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func rels(p *Plan) []string {
	var out []string
	for _, it := range p.Items {
		out = append(out, filepath.ToSlash(it.Rel))
	}
	return out
}

func TestFolders列出可以挑的資料夾(t *testing.T) {
	d := customers(t)
	rows, more, err := Folders(context.Background(), d, "", nil)
	if err != nil || more != 0 {
		t.Fatal(more, err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%d %s %d %v %s", r.Depth, filepath.ToSlash(r.Rel), r.Files, r.Own, r.Lock))
	}
	want := []string{
		"0 . 1 true ",
		"0 2025 1 false ", "1 2025/舊 1 false ",
		"0 2026 5 false ", "1 2026 1 true ", "1 2026/乙 1 false ",
		"1 2026/甲 3 false ", "2 2026/甲 2 true ", "2 2026/甲/深 1 false ", "2 2026/甲/網站 0 false 程式專案，拆開會壞",
		"0 官網 0 false 程式專案，拆開會壞",
	}
	if !slices.Equal(got, want) {
		t.Errorf("得到\n%s\n應該是\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if rows[3].Bytes != int64(len("2026/總表.txt")+len("2026/乙/發票.pdf")+len("2026/甲/發票.pdf")+len("2026/甲/合約.pdf")+len("2026/甲/深/更深/最深/發票.pdf")) {
		t.Errorf("大小 = %d", rows[3].Bytes)
	}
}

func TestFolders太多時少列幾層(t *testing.T) {
	d := t.TempDir()
	for i := range treeRows/10 + 1 {
		for j := range 10 {
			put(t, filepath.Join(d, fmt.Sprintf("%03d/%d/a.txt", i, j)), "x")
		}
	}
	rows, more, err := Folders(context.Background(), d, "", nil)
	if err != nil || more != (treeRows/10+1)*10 || len(rows) != treeRows/10+1 || rows[0].Files != 10 {
		t.Fatalf("%d 列，還有 %d，%v", len(rows), more, err)
	}
	for i := range treeRows + 2 {
		put(t, filepath.Join(d, fmt.Sprintf("x%03d/a.txt", i)), "x")
	}
	if rows, more, err = Folders(context.Background(), d, "", nil); err != nil || len(rows) != treeRows || more != (treeRows/10+1)*11+2 {
		t.Fatalf("%d 列，還有 %d，%v", len(rows), more, err)
	}
}

func TestFolders不能選的太多就合成一列(t *testing.T) {
	d := t.TempDir()
	for i := range shutRows + 3 {
		put(t, filepath.Join(d, fmt.Sprintf("p%d/go.mod", i)), "")
	}
	rows, _, err := Folders(context.Background(), d, "", nil)
	if err != nil || len(rows) != shutRows+1 || rows[shutRows].Name != "另外 3 個資料夾" || rows[shutRows].Lock == "" {
		t.Fatalf("%+v %v", rows, err)
	}
}

func TestGather只拿勾選範圍裡的(t *testing.T) {
	d := customers(t)
	for name, c := range map[string]struct {
		picks []Pick
		want  []string
	}{
		"整個資料夾":     {[]Pick{{"2026", true}}, []string{"2026/總表.txt", "2026/乙/發票.pdf", "2026/甲/合約.pdf", "2026/甲/發票.pdf", "2026/甲/深/更深/最深/發票.pdf"}},
		"只要這一層":     {[]Pick{{"2026", false}}, []string{"2026/總表.txt"}},
		"最外層":       {[]Pick{{".", false}}, []string{"散.txt"}},
		"跨母資料夾":     {[]Pick{{"2026/乙", true}, {"2025/舊", true}}, []string{"2025/舊/發票.pdf", "2026/乙/發票.pdf"}},
		"重複勾不會重複列":  {[]Pick{{"2026/乙", true}, {"2026/乙", false}, {"2026/乙/", true}}, []string{"2026/乙/發票.pdf"}},
		"不能動的勾了也沒用": {[]Pick{{"官網", true}, {".藏", true}, {"A.app", true}, {"2026/甲/網站", true}, {Hold, true}, {"沒有這個", true}}, nil},
	} {
		p, err := Gather(context.Background(), d, "", c.picks)
		if err != nil {
			t.Fatal(name, err)
		}
		if got := rels(p); !slices.Equal(got, c.want) {
			t.Errorf("%s：得到 %v，應該是 %v", name, got, c.want)
		}
		for i, it := range p.Items {
			if it.Drawer != "" || it.ID != i+1 {
				t.Errorf("%s：一開始要全部留在原地，編號從 1 開始：%+v", name, it)
			}
		}
	}
	p, err := Gather(context.Background(), d, "", []Pick{{"2026/乙", true}})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Sort(p.Folders); !slices.Equal(p.Folders, []string{"2025", "2026", "空的"}) {
		t.Errorf("可以放東西的資料夾 = %v", p.Folders)
	}
	if !slices.Equal(p.Near, []string{"2026"}) {
		t.Errorf("可以告訴 AI 的資料夾 = %v", p.Near)
	}
	for _, bad := range [][]Pick{nil, {{"..", true}}, {{"../x", true}}, {{"2026/../..", true}}, {{"", true}}, {{filepath.Join(d, "2026"), true}}} {
		if _, err := Gather(context.Background(), d, "", bad); err == nil {
			t.Errorf("%v 應該被拒絕", bad)
		}
	}
}

func TestGather不順著捷徑走(t *testing.T) {
	d, other := t.TempDir(), t.TempDir()
	put(t, filepath.Join(other, "外面.pdf"), "x")
	put(t, filepath.Join(d, "a/裡面.pdf"), "x")
	if err := os.Symlink(other, filepath.Join(d, "a/捷徑")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(other, filepath.Join(d, "b")); err != nil {
		t.Skip(err)
	}
	p, err := Gather(context.Background(), d, "", []Pick{{"a", true}, {"b", true}, {"a/捷徑", true}})
	if err != nil || !slices.Equal(rels(p), []string{"a/裡面.pdf"}) {
		t.Errorf("%v %v", rels(p), err)
	}
}

func TestGather超過上限會說(t *testing.T) {
	d := t.TempDir()
	for i := range MaxItems + 2 {
		put(t, filepath.Join(d, "a", fmt.Sprint(i)), "")
	}
	p, err := Gather(context.Background(), d, "", []Pick{{"a", true}})
	if err != nil || len(p.Items) != MaxItems || p.Truncated != 2 {
		t.Fatalf("%d %d %v", len(p.Items), p.Truncated, err)
	}
}

func Test讀不到的資料夾會標出來(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("擋不住這個帳號")
	}
	d := t.TempDir()
	put(t, filepath.Join(d, "鎖/a.txt"), "x")
	if err := os.Chmod(filepath.Join(d, "鎖"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(d, "鎖"), fs.FileMode(0o755)) })
	rows, _, err := Folders(context.Background(), d, "", nil)
	if err != nil || len(rows) != 1 || rows[0].Lock == "" {
		t.Errorf("%+v %v", rows, err)
	}
}

func TestSettle收尾(t *testing.T) {
	d := t.TempDir()
	old := time.Now().Add(-time.Hour)
	for n, data := range map[string]string{
		"甲/a.pdf": "一樣", "乙/a 副本.pdf": "一樣", "丙/a.pdf": "不同", // 大小相同，內容不同
		"發票/已收.pdf": "早就在裡面", "丁/已收.pdf": "早就在裡面", "丁/沒挑.pdf": "一樣",
		"戊/空1.pdf": "", "戊/空2.pdf": "", "己/x.pdf": "放錯地方", "官網/go.mod": "", "庚/y.pdf": "沿用", "Photos/z.pdf": "",
	} {
		put(t, filepath.Join(d, n), data)
	}
	// 外面那份比較舊，還是要留抽屜裡的那份
	if err := os.Chtimes(filepath.Join(d, "丁/已收.pdf"), old, old); err != nil {
		t.Fatal(err)
	}
	p, err := Gather(context.Background(), d, "", []Pick{{"甲", true}, {"乙", true}, {"丙", true}, {"發票", true}, {"丁", true}, {"戊", true}, {"己", true}, {"庚", true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range p.Items {
		switch it.Rel {
		case filepath.Join("丁", "沒挑.pdf"):
		case filepath.Join("己", "x.pdf"):
			it.Drawer = "官網"
		case filepath.Join("庚", "y.pdf"):
			it.Drawer = "photos"
		default:
			it.Drawer = "發票"
		}
	}
	if err := p.Settle(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"甲/a.pdf": "發票", "乙/a 副本.pdf": Hold, "丙/a.pdf": "發票", "發票/已收.pdf": "", "丁/已收.pdf": Hold,
		"丁/沒挑.pdf": "", "戊/空1.pdf": "發票", "戊/空2.pdf": "發票", "己/x.pdf": "", "庚/y.pdf": "Photos",
	}
	for _, it := range p.Items {
		if n := filepath.ToSlash(it.Rel); it.Drawer != want[n] {
			t.Errorf("%s 在 %q，應該是 %q（%s）", n, it.Drawer, want[n], it.Reason)
		}
	}
	for _, it := range p.Items {
		if it.Rel == filepath.Join("丁", "已收.pdf") && it.KeepRel != filepath.Join("發票", "已收.pdf") {
			t.Errorf("保留的是 %q", it.KeepRel)
		}
	}
}

func settled(t *testing.T, d string, change func(), picks ...Pick) map[string]string {
	t.Helper()
	p, err := Gather(context.Background(), d, "", picks)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range p.Items {
		it.Drawer = "發票"
	}
	change()
	if err := p.Settle(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, it := range p.Items {
		m[filepath.ToSlash(it.Rel)] = it.Drawer
	}
	return m
}

// 使用者只說要把外面的收進來，早就收好的不能動，就算裡面有兩份一樣的。
func TestSettle不動抽屜裡原有的(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "發票/a.pdf"), "一樣")
	put(t, filepath.Join(d, "發票/a 副本.pdf"), "一樣")
	put(t, filepath.Join(d, "甲/a.pdf"), "一樣")
	got := settled(t, d, func() {}, Pick{"發票", true}, Pick{"甲", true})
	if got["發票/a.pdf"] != "" || got["發票/a 副本.pdf"] != "" || got["甲/a.pdf"] != Hold {
		t.Errorf("%v", got)
	}
}

// 列出清單之後才改過的檔案，內容已經不是當時那一份，不能拿來認定重複。
func TestSettle不拿變動過的檔案認重複(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "甲/a.pdf"), "一樣")
	put(t, filepath.Join(d, "乙/a.pdf"), "不同")
	got := settled(t, d, func() {
		put(t, filepath.Join(d, "乙/a.pdf"), "一樣")
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(filepath.Join(d, "乙/a.pdf"), old, old); err != nil {
			t.Fatal(err)
		}
	}, Pick{"甲", true}, Pick{"乙", true})
	if got["甲/a.pdf"] != "發票" || got["乙/a.pdf"] != "發票" {
		t.Errorf("%v", got)
	}
}
