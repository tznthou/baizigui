package main

import (
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// dataBase 用 LocalAppData：公司網域的電腦會把 AppData\Roaming 同步到別台，金鑰不該跟著走。
func dataBase() (string, error) { return os.UserCacheDir() }

// detached 讓背景服務在啟動它的程式結束後繼續跑，也不會冒出命令列視窗。
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
}

func tryLock(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, new(windows.Overlapped))
}

func openURL(url string) error {
	u, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, windows.StringToUTF16Ptr("open"), u, nil, nil, windows.SW_SHOWNORMAL)
}

func alert(err error) {
	text, e := windows.UTF16PtrFromString(err.Error())
	if e != nil {
		return
	}
	_, _ = windows.MessageBox(0, text, windows.StringToUTF16Ptr("百子櫃沒能啟動"), windows.MB_OK|windows.MB_ICONERROR)
}
