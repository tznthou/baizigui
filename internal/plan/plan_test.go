package plan

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"baizigui/internal/fsx"
	"baizigui/internal/kind"
)

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func drawers(p *Plan) map[string]string {
	m := map[string]string{}
	for _, it := range p.Items {
		m[it.Rel] = it.Drawer
	}
	return m
}

func TestSort只看直屬散檔(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"a.png", "b.png", "發票 1.pdf", "發票 2.pdf", "x.unknown", ".hidden", "半.crdownload", "lone.ttf",
		"sub/deep.png", "A.app/bin", "報表.xlsx", "筆記.txt"} {
		put(t, filepath.Join(d, n), n)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(d, "捷徑.png")); err != nil {
		t.Fatal(err)
	}
	p, err := Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"a.png": kind.DrawerImage, "b.png": kind.DrawerImage,
		"發票 1.pdf": kind.DrawerReceipt, "發票 2.pdf": kind.DrawerReceipt,
		"x.unknown": "", "lone.ttf": "", // 落單的不另開抽屜
		"報表.xlsx": kind.DrawerDoc, "筆記.txt": kind.DrawerDoc, // 落單的試算表併進文件
	}
	got := drawers(p)
	if len(got) != len(want) {
		t.Fatalf("檔案清單不對：%v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s：得到 %q，應該是 %q", k, got[k], v)
		}
	}
	if p.Skipped != 2 {
		t.Errorf("略過數 = %d，應該是 2（下載中、捷徑）", p.Skipped)
	}
	if len(p.Folders) != 1 || p.Folders[0] != "sub" {
		t.Errorf("既有資料夾 = %v", p.Folders)
	}
	ids := map[int]bool{}
	for _, it := range p.Items {
		if it.ID == 0 || ids[it.ID] {
			t.Errorf("編號重複或為零：%+v", it)
		}
		ids[it.ID] = true
	}
}

func TestSort沿用既有同義資料夾(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "Screenshots/x.png"), "1")
	put(t, filepath.Join(d, "螢幕截圖 1.png"), "1")
	p, err := Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := drawers(p)["螢幕截圖 1.png"]; got != "Screenshots" {
		t.Fatalf("得到 %q：既有資料夾就算只收一個檔案也該沿用", got)
	}
}

// Windows 的截圖名稱要和 Mac 的收在同一格；使用者自己開過「螢幕擷取畫面」資料夾就放那裡。
func TestSort認得Windows的截圖(t *testing.T) {
	for _, dir := range []string{"", "螢幕擷取畫面", "螢幕快照"} {
		d, want := t.TempDir(), "螢幕截圖"
		if dir != "" {
			put(t, filepath.Join(d, dir, "x.png"), "1")
			want = dir
		}
		for _, n := range []string{"螢幕擷取畫面 2024-06-22 213654.png", "擷取.PNG", "截圖 2026-12-30 上午9.00.12.png", "S__1.jpg", "IMG_2.jpg"} {
			put(t, filepath.Join(d, n), "1")
		}
		p, err := Sort(context.Background(), d, "")
		if err != nil {
			t.Fatal(err)
		}
		got := drawers(p)
		for _, n := range []string{"螢幕擷取畫面 2024-06-22 213654.png", "擷取.PNG", "截圖 2026-12-30 上午9.00.12.png"} {
			if got[n] != want {
				t.Errorf("%s 得到 %q，應該是 %q", n, got[n], want)
			}
		}
		if got["S__1.jpg"] != "圖片" {
			t.Errorf("不是截圖的照片跑到 %q", got["S__1.jpg"])
		}
	}
}

func TestSort超過上限會說(t *testing.T) {
	d := t.TempDir()
	for i := 0; i < MaxItems+3; i++ {
		put(t, filepath.Join(d, strings.Repeat("a", i%50+1)+time.Unix(int64(i), 0).Format("150405")+".txt"), "")
	}
	n, _ := os.ReadDir(d)
	p, err := Sort(context.Background(), d, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != MaxItems || p.Truncated != len(n)-MaxItems {
		t.Fatalf("items=%d truncated=%d total=%d", len(p.Items), p.Truncated, len(n))
	}
}

func TestCleanDrawer(t *testing.T) {
	for _, bad := range []string{"", "   ", ".", "..", ".隱藏", "a/b", "../x", "~", "~root", `a\b`, "a:b", "a\x00b", "a\nb", "a\u202eb", "a\u200bb", "壞.app", strings.Repeat("長", 41), "\xff"} {
		if got, err := CleanDrawer(bad); err == nil {
			t.Errorf("%q 應該被拒絕，卻得到 %q", bad, got)
		}
	}
	for in, want := range map[string]string{" 發票 ": "發票", "2026 稅務": "2026 稅務", "e\u0301": "é", strings.Repeat("長", 40): strings.Repeat("長", 40)} {
		if got, err := CleanDrawer(in); err != nil || got != want {
			t.Errorf("%q：得到 %q, %v", in, got, err)
		}
	}
}

func TestWindows不收的抽屜名稱(t *testing.T) {
	for _, bad := range []string{"a?", "a*", "<a", "a>", "a|b", `a"b`, "a.", "a..", "CON", "con", "nul.txt", "COM1", "lpt9.x", "AUX .y", "com¹"} {
		if windowsName(bad) {
			t.Errorf("%q 應該不收", bad)
		}
	}
	for _, ok := range []string{"發票", "v1.2 資料", "CONTRACT", "com", "COM10", "公司 CON", "null", "a.b"} {
		if !windowsName(ok) {
			t.Errorf("%q 應該可以用", ok)
		}
	}
	if _, err := CleanDrawer("這是什麼?"); (err != nil) != (runtime.GOOS == "windows") {
		t.Errorf("只有 Windows 要擋：%v", err)
	}
}

func Test捷徑檔不拿來分(t *testing.T) {
	d := t.TempDir()
	data := strings.Repeat("x", minDup)
	for _, n := range []string{"Word.lnk", "Excel.LNK", "官網.url", "a.txt"} {
		put(t, filepath.Join(d, n), data)
	}
	p, err := Sort(context.Background(), d, "")
	if err != nil || len(p.Items) != 1 || p.Skipped != 3 {
		t.Errorf("%+v %v", p, err)
	}
	if p, err = Clean(context.Background(), d, "", time.Now(), nil); err != nil || len(p.Items) != 0 {
		t.Errorf("%+v %v", p, err)
	}
}

func TestMatchFolder不分大小寫與組合字(t *testing.T) {
	if got := MatchFolder("photos", []string{"Photos"}); got != "Photos" {
		t.Error(got)
	}
	if got := MatchFolder("Café", []string{"Cafe\u0301"}); got != "Cafe\u0301" {
		t.Error(got)
	}
	if got := MatchFolder("新的", []string{"舊的"}); got != "新的" {
		t.Error(got)
	}
}

func TestClean找重複(t *testing.T) {
	d := t.TempDir()
	big := strings.Repeat("甲", 40000) // 120 KB，超過開頭比對的長度
	near := big[:len(big)-3] + "乙"    // 大小和開頭都一樣，只有結尾不同
	now := time.Now()
	put(t, filepath.Join(d, "相簿/原圖.jpg"), big)
	put(t, filepath.Join(d, "原圖 (1).jpg"), big)
	put(t, filepath.Join(d, "很像.jpg"), near)
	put(t, filepath.Join(d, "小1.txt"), "same")
	put(t, filepath.Join(d, "小2.txt"), "same")
	put(t, filepath.Join(d, "proj/package.json"), "{}")
	put(t, filepath.Join(d, "proj/copy.jpg"), big)
	put(t, filepath.Join(d, "node_modules/copy.jpg"), big)
	put(t, filepath.Join(d, "X.app/copy.jpg"), big)
	put(t, filepath.Join(d, ".cache/copy.jpg"), big)
	put(t, filepath.Join(d, Hold, "copy.jpg"), big)
	put(t, filepath.Join(d, "old.dmg"), "old installer")
	put(t, filepath.Join(d, "new.dmg"), "new installer")
	if err := os.Link(filepath.Join(d, "相簿/原圖.jpg"), filepath.Join(d, "硬連結.jpg")); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(d, "old.dmg"), old, old); err != nil {
		t.Fatal(err)
	}
	recent := now.Add(-29 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(d, "new.dmg"), recent, recent); err != nil {
		t.Fatal(err)
	}
	p, err := Clean(context.Background(), d, "/nohome", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := drawers(p)
	if len(got) != 2 || got["原圖 (1).jpg"] != Hold || got["old.dmg"] != Hold {
		t.Fatalf("得到 %v", got)
	}
	for _, it := range p.Items {
		if it.Rel == "原圖 (1).jpg" && it.KeepRel != filepath.FromSlash("相簿/原圖.jpg") && it.KeepRel != "硬連結.jpg" {
			t.Errorf("保留的是 %q", it.KeepRel)
		}
	}
}

// 從家目錄開始找時，App 自己的資料不能被當成重複檔搬走。
func TestClean不碰App的資料(t *testing.T) {
	home := t.TempDir()
	lib := "Library"
	if runtime.GOOS == "windows" {
		lib = "AppData"
	}
	data := strings.Repeat("x", minDup)
	for _, n := range []string{lib + "/App/a.db", lib + "/App/b.db", "照片/a.jpg", "照片/b.jpg"} {
		put(t, filepath.Join(home, n), data)
	}
	p, err := Clean(context.Background(), home, home, time.Now(), nil)
	if err != nil || len(p.Items) != 1 || !strings.HasPrefix(p.Items[0].Rel, "照片") || !strings.HasPrefix(p.Items[0].KeepRel, "照片") {
		t.Errorf("%+v %v", p, err)
	}
}

func TestClean保留最像正本的(t *testing.T) {
	d := t.TempDir()
	data := strings.Repeat("x", 20<<10)
	now := time.Now()
	// 複本比正本舊時，仍以檔名判斷
	for i, n := range []string{"報告 copy.pdf", "報告 副本.pdf", "報告 2.pdf", "報告.pdf"} {
		put(t, filepath.Join(d, n), data)
		ts := now.Add(time.Duration(i-10) * time.Hour)
		if err := os.Chtimes(filepath.Join(d, n), ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Clean(context.Background(), d, "", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 3 {
		t.Fatalf("得到 %d 個", len(p.Items))
	}
	for _, it := range p.Items {
		if it.KeepRel != "報告.pdf" {
			t.Errorf("%s 的正本是 %q", it.Rel, it.KeepRel)
		}
	}
}

func TestClean可以取消(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d := t.TempDir()
	put(t, filepath.Join(d, "a"), "1")
	if _, err := Clean(ctx, d, "", time.Now(), nil); err == nil {
		t.Fatal("取消後應該回傳錯誤")
	}
}

// 名稱不是 UTF-8 的檔案寫不進復原紀錄，不能列進提案。macOS 的檔案系統不准這種名稱，所以建不出來就略過。
func Test不處理無法記錄的檔名(t *testing.T) {
	d := t.TempDir()
	data := bytes.Repeat([]byte("x"), minDup)
	if err := os.WriteFile(filepath.Join(d, "a.bin"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	bad := "b\xff.bin"
	if runtime.GOOS == "windows" {
		bad = "b\xed\xa0\x80.bin" // 落單的 UTF-16 代理字元，NTFS 收得下，但不是合格的文字
	}
	if err := os.WriteFile(filepath.Join(d, bad), data, 0o644); err != nil {
		t.Skip(err)
	}
	p, err := Clean(context.Background(), d, "/none", time.Now(), nil)
	if err != nil || len(p.Items) != 0 {
		t.Errorf("%+v %v", p.Items, err)
	}
}

// 有些網路磁碟問不到檔案編號，不能因此把所有檔案都當成同一個。
func Test問不到檔案編號仍找得到重複(t *testing.T) {
	statOf = func(path string, fi os.FileInfo) fsx.Stat { return fsx.Stat{Dev: 1, Nlink: 1, Alloc: fi.Size()} }
	t.Cleanup(func() { statOf = fsx.StatOf })
	in := []found{{rel: "a"}, {rel: "b"}, {rel: "c"}}
	d := t.TempDir()
	for i := range in {
		p := filepath.Join(d, in[i].rel)
		if err := os.WriteFile(p, []byte("一樣"), 0o644); err != nil {
			t.Fatal(err)
		}
		in[i].fi, _ = os.Lstat(p)
	}
	if out := uniqueInodes(d, in); len(out) != 3 {
		t.Errorf("只剩 %d 個", len(out))
	}
}

// 既有的程式專案剛好叫「程式碼」或「設計」時，不能把散檔丟進去。
func TestSort不把專案當抽屜(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"Design/package.json", kind.DrawerCode + "/go.mod", "Library/x/a.txt", "照片/x.jpg", Hold + "/go.mod", "a.psd", "b.psd", "a.py", "b.py", "a.jpg"} {
		put(t, filepath.Join(d, n), n)
	}
	p, err := Sort(context.Background(), d, d)
	if err != nil {
		t.Fatal(err)
	}
	got := drawers(p)
	if got["a.psd"] != kind.DrawerDesign || got["a.py"] != "" || got["b.py"] != "" || got["a.jpg"] != "照片" {
		t.Errorf("%v", got)
	}
	shut := slices.Clone(p.Shut)
	slices.Sort(shut)
	want := []string{"Design", kind.DrawerCode}
	if runtime.GOOS != "windows" {
		want = append(want, "Library")
	}
	slices.Sort(want)
	if !slices.Equal(shut, want) || slices.Contains(p.Folders, "Design") || !slices.Contains(p.Folders, Hold) {
		t.Errorf("不能動的 %v，可以的 %v", shut, p.Folders)
	}
	p.Items[0].Drawer = "design"
	p.Refuse(p.Items[:1])
	if p.Items[0].Drawer != "" || !strings.Contains(p.Items[0].Reason, "design") {
		t.Errorf("只差大小寫也要擋：%+v", p.Items[0])
	}
}
