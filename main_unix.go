//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

func dataBase() (string, error) { return os.UserConfigDir() }

// detached 讓背景服務在啟動它的程式結束後繼續跑。
func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

func tryLock(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

func openURL(url string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("/usr/bin/open", url).Run()
	}
	return exec.Command("xdg-open", url).Run()
}

func alert(err error) {
	if runtime.GOOS != "darwin" {
		return
	}
	const script = `on run argv
display alert "百子櫃沒能啟動" message (item 1 of argv)
end run`
	_ = exec.Command("/usr/bin/osascript", "-e", script, err.Error()).Run()
}
