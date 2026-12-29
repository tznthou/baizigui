package fsx

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func make1(t *testing.T, p string, n int) os.FileInfo {
	t.Helper()
	if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

func setAttr(t *testing.T, p string, a uint32) os.FileInfo {
	t.Helper()
	if err := windows.SetFileAttributes(windows.StringToUTF16Ptr(p), a); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi
}

func Test身分搬動後不變(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	sa, sb := StatOf(a, make1(t, a, 5000)), StatOf(b, make1(t, b, 1))
	if sa.Ino == 0 || sa.Dev == 0 || sa.Ino == sb.Ino || sa.Alloc != 8192 || sa.Nlink != 1 {
		t.Fatalf("%+v %+v", sa, sb)
	}
	c := filepath.Join(d, "c")
	if err := RenameNoReplace(a, c); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Lstat(c)
	if s := StatOf(c, fi); s != sa {
		t.Errorf("%+v 變成 %+v", sa, s)
	}
}

// 別的程式獨占開著的檔案：認得出身分，搬不動時要說得出原因。
func Test使用中的檔案(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.docx")
	fi := make1(t, p, 10)
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(p), windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if StatOf(p, fi).Ino == 0 {
		t.Error("認不出身分")
	}
	err = RenameNoReplace(p, filepath.Join(d, "b.docx"))
	if err == nil || !strings.Contains(Explain(err), "正在使用") {
		t.Errorf("%v：%q", err, Explain(err))
	}
}

func Test雲端與隱藏屬性(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.jpg")
	if fi := make1(t, p, 9000); Dataless(fi) || Hidden(fi) || !Regular(p, fi) {
		t.Error("一般檔案認錯了")
	}
	if fi := setAttr(t, p, windows.FILE_ATTRIBUTE_OFFLINE); !Dataless(fi) || Usage(p, fi).Alloc != 0 {
		t.Error("只在雲端的檔案沒認出來")
	}
	if fi := setAttr(t, p, windows.FILE_ATTRIBUTE_HIDDEN); !Hidden(fi) || Dataless(fi) {
		t.Error("隱藏檔沒認出來")
	}
	for tag, want := range map[uint32]bool{0x9000001A: true, 0x9000701A: true, 0x9000F01A: true, 0x80000017: true, 0xA000000C: false, 0xA0000003: false, 0x8000001B: false} {
		if ordinaryTag(tag) != want {
			t.Errorf("%x", tag)
		}
	}
}

func Test解開連接點和短檔名(t *testing.T) {
	d, err := Resolve(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dst, link := filepath.Join(d, "真的 資料夾"), filepath.Join(d, "連接點")
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, dst).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, p := range []string{link, strings.ToUpper(dst), dst + `\`, `\\?\` + dst} {
		if got, err := Resolve(p); err != nil || got != dst {
			t.Errorf("%s：%q %v", p, got, err)
		}
	}
	if fi, err := os.Lstat(link); err != nil || fi.IsDir() || Regular(link, fi) {
		t.Error("連接點不能當成資料夾走進去，也不是一般檔案")
	}
	if got, err := Resolve(`C:\PROGRA~1`); err == nil && !strings.EqualFold(got, `C:\Program Files`) {
		t.Errorf("%q", got)
	}
	if _, err := Resolve(filepath.Join(d, "沒有")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%v", err)
	}
	if got := trimDevice(`\\?\UNC\nas\share\x`); got != `\\nas\share\x` {
		t.Error(got)
	}
}

func Test很長的路徑(t *testing.T) {
	d := t.TempDir()
	for range 6 {
		d = filepath.Join(d, strings.Repeat("長", 50))
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(d, "a"), filepath.Join(d, "b")
	if s := StatOf(a, make1(t, a, 1)); s.Ino == 0 {
		t.Error("認不出身分")
	}
	if err := RenameNoReplace(a, b); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(d); err != nil {
		t.Error(err)
	}
}
