package server

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const denied = "沒有權限讀這個資料夾。它可能屬於別的使用者或系統。"

// usual 列出畫面左邊的常用資料夾。桌面和文件常被 OneDrive 搬走，所以問系統實際位置。
func usual(home string) []place {
	real, err := windows.KnownFolderPath(windows.FOLDERID_Profile, 0)
	mine := err == nil && strings.EqualFold(filepath.Clean(real), filepath.Clean(home))
	var out []place
	for _, p := range []struct {
		name, dir string
		id        *windows.KNOWNFOLDERID
	}{
		{"下載", "Downloads", windows.FOLDERID_Downloads}, {"桌面", "Desktop", windows.FOLDERID_Desktop},
		{"文件", "Documents", windows.FOLDERID_Documents}, {"圖片", "Pictures", windows.FOLDERID_Pictures},
		{"影片", "Videos", windows.FOLDERID_Videos}, {"音樂", "Music", windows.FOLDERID_Music},
	} {
		full := filepath.Join(home, p.dir)
		if mine {
			if k, err := windows.KnownFolderPath(p.id, windows.KF_FLAG_DONT_VERIFY); err == nil {
				full = k
			}
		}
		out = append(out, place{p.name, full})
	}
	return append(out, place{"使用者資料夾", home})
}

// tidyPath 收下檔案總管「複製路徑」帶的引號，也讓 D: 代表 D:\。
func tidyPath(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		p = p[1 : len(p)-1]
	}
	if len(p) == 2 && p[1] == ':' {
		p += `\`
	}
	return p
}

// replace 換上新檔。別的程式（例如防毒軟體）剛好開著舊檔時會被拒絕，稍等一下再試。
func replace(from, to string) error {
	var err error
	for i := range 20 {
		if err = os.Rename(from, to); err == nil || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
		time.Sleep(time.Duration(i+1) * 5 * time.Millisecond)
	}
	return err
}

// launch 用預設的程式打開檔案。只給 open 檢查過的檔案用。
func launch(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), p, nil, nil, windows.SW_SHOWNORMAL)
}

// show 在檔案總管裡選取檔案。explorer 的參數不照一般規則加引號，而且成功也回傳 1，所以只看有沒有啟動。
func show(path string) error {
	if strings.Contains(path, `"`) {
		return errors.New("路徑不對")
	}
	dir, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return err
	}
	exe := filepath.Join(dir, "explorer.exe")
	cmd := exec.Command(exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" /select,"` + filepath.Clean(path) + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
