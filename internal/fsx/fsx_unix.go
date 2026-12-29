//go:build !windows

package fsx

import (
	"errors"
	"io/fs"
	"path/filepath"
	"syscall"
)

// StatOf 取出檔案的身分與用量。path 是 fi 的位置。
func StatOf(_ string, fi fs.FileInfo) Stat {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return Stat{Alloc: fi.Size(), Nlink: 1}
	}
	return Stat{Dev: uint64(st.Dev), Ino: st.Ino, Nlink: uint64(st.Nlink), Alloc: st.Blocks * 512}
}

// Usage 是掃描大量檔案時用的 StatOf。這裡兩者一樣快。
func Usage(path string, fi fs.FileInfo) Stat { return StatOf(path, fi) }

func dataless(fi fs.FileInfo) bool { return fi.Size() > 4096 && StatOf("", fi).Alloc == 0 }

// Regular 判斷是不是一般檔案。
func Regular(_ string, fi fs.FileInfo) bool { return fi.Mode().IsRegular() }

// Hidden 判斷檔案有沒有被標成隱藏。句點開頭的名稱由呼叫端判斷。
func Hidden(fs.FileInfo) bool { return false }

// Resolve 解開捷徑，回傳真正的絕對路徑。
func Resolve(path string) (string, error) { return filepath.EvalSymlinks(path) }

// Explain 把系統錯誤翻成看得懂的話；認不出來就回傳空字串。
func Explain(err error) string {
	switch {
	case errors.Is(err, syscall.EXDEV):
		return "抽屜在另一顆磁碟上，不能直接搬"
	case errors.Is(err, syscall.ENOSPC):
		return "磁碟沒有空間了"
	case errors.Is(err, syscall.ENAMETOOLONG):
		return "檔名太長"
	}
	return ""
}
