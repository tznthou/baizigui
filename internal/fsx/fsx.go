// Package fsx 收攏跟作業系統有關的檔案操作。
package fsx

import (
	"errors"
	"io/fs"
	"os"
)

// ErrExists 表示目的地已經有東西，沒有搬動任何檔案。
var ErrExists = errors.New("目的地已經有同名項目")

// Stat 是檔案在磁碟上的身分與用量。
type Stat struct {
	Dev, Ino uint64 // Ino 是 0 表示認不出身分
	Nlink    uint64
	Alloc    int64 // 實際占用的磁碟空間，不是檔案長度
}

// Dataless 判斷檔案是不是只有雲端佔位、內容不在本機（例如 iCloud、OneDrive 已移除下載）。
// 讀取這種檔案會觸發下載，反而吃掉空間，所以縮圖和比對都要跳過。
func Dataless(fi fs.FileInfo) bool { return dataless(fi) }

// RenameNoReplace 搬動檔案，但絕不覆蓋既有項目。
func RenameNoReplace(oldPath, newPath string) error {
	err := renameExcl(oldPath, newPath)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrExist):
		return ErrExists
	case !errors.Is(err, errUnsupported):
		return err
	}
	return renameChecked(oldPath, newPath)
}

var errUnsupported = errors.New("unsupported")

// renameChecked 是檔案系統不支援「不覆蓋」旗標時的退路（例如 exFAT、部分網路磁碟）：先檢查再搬。
func renameChecked(oldPath, newPath string) error {
	if _, err := os.Lstat(newPath); err == nil {
		return ErrExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(oldPath, newPath)
}
