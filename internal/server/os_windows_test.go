package server

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func Test路徑寫法(t *testing.T) {
	for in, want := range map[string]string{`"C:\a b"`: `C:\a b`, `D:`: `D:\`, `D:\x`: `D:\x`, `"`: `"`, ``: ``} {
		if got := tidyPath(in); got != want {
			t.Errorf("%q：%q", in, got)
		}
	}
	s, home := start(t)
	put(t, filepath.Join(home, `子\a.txt`), "1")
	for _, in := range []string{`~\子`, `~/子`, `"` + home + `\子"`} {
		if got, err := s.resolve(in); err != nil || got != filepath.Join(home, "子") {
			t.Errorf("%q：%q %v", in, got, err)
		}
	}
}

func Test常用資料夾(t *testing.T) {
	fake := usual(`X:\me`)
	if fake[0].Path != `X:\me\Downloads` || fake[len(fake)-1].Path != `X:\me` {
		t.Errorf("別的家目錄不該混進目前使用者的資料夾：%v", fake)
	}
	home, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0)
	if err != nil {
		t.Fatal(err)
	}
	want, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, windows.KF_FLAG_DONT_VERIFY)
	if err != nil {
		t.Fatal(err)
	}
	if got := usual(home); got[1].Path != want {
		t.Errorf("%v，桌面應該是 %s", got, want)
	}
}

// 有人正開著設定檔時（例如防毒軟體在掃），等對方放手再換上。
func Test舊檔被開著也換得掉(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a")
	put(t, p, "舊")
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(p), windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- WriteFileAtomic(p, []byte("新")) }()
	windows.SleepEx(100, false)
	windows.CloseHandle(h)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "新" {
		t.Errorf("%s", b)
	}
}
