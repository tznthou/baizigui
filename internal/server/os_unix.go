//go:build !windows

package server

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const denied = "沒有權限讀這個資料夾。到「系統設定 → 隱私權與安全性 → 檔案與檔案夾」允許百子櫃，再試一次。"

// usual 列出畫面左邊的常用資料夾。
func usual(home string) []place {
	var out []place
	for _, p := range [][2]string{{"下載項目", "Downloads"}, {"桌面", "Desktop"}, {"文件", "Documents"}, {"圖片", "Pictures"}, {"影片", "Movies"}, {"音樂", "Music"}, {"個人專屬", ""}} {
		out = append(out, place{p[0], filepath.Join(home, p[1])})
	}
	return out
}

func tidyPath(p string) string { return p }

func replace(from, to string) error { return os.Rename(from, to) }

// launch 用預設的程式打開檔案。只給 open 檢查過的檔案用。
func launch(path string) error {
	if runtime.GOOS != "darwin" {
		return exec.Command("xdg-open", path).Run()
	}
	return exec.Command("/usr/bin/open", path).Run()
}

func show(path string) error {
	if runtime.GOOS != "darwin" {
		return errors.ErrUnsupported
	}
	return exec.Command("/usr/bin/open", "-R", path).Run()
}
