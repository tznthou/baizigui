package fsx

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getCompressedFileSize = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCompressedFileSizeW")

func attrs(fi fs.FileInfo) uint32 {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes
	}
	return 0
}

// open 只要求看屬性，不讀內容：別的程式正在用的檔案也打得開，雲端檔案也不會因此開始下載。
func open(path string, flags uint32) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_NO_RECALL|flags, 0)
	if err != nil {
		return 0, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return h, nil
}

// StatOf 取出檔案的身分與用量。Windows 的檔案編號不在 FileInfo 裡，要另外打開檔案問，所以比較慢。
func StatOf(path string, fi fs.FileInfo) Stat {
	s := Usage(path, fi)
	h, err := open(path, windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if err != nil {
		return s
	}
	defer windows.CloseHandle(h)
	var d windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &d) != nil {
		return s
	}
	s.Dev, s.Nlink = uint64(d.VolumeSerialNumber), uint64(d.NumberOfLinks)
	s.Ino = uint64(d.FileIndexHigh)<<32 | uint64(d.FileIndexLow)
	return s
}

const cluster = 4096 // NTFS 預設的配置單位

// Usage 只估用量、不問身分，掃描大量檔案時才不會慢下來。
func Usage(path string, fi fs.FileInfo) Stat {
	if fi.IsDir() {
		return Stat{Nlink: 1}
	}
	return usage(attrs(fi), fi.Size(), func() string { return path })
}

func usage(attrs uint32, size int64, path func() string) Stat {
	s := Stat{Nlink: 1}
	switch {
	case attrs&cloud != 0:
	case attrs&(windows.FILE_ATTRIBUTE_COMPRESSED|windows.FILE_ATTRIBUTE_SPARSE_FILE) != 0:
		s.Alloc = compressedSize(path(), size)
	default:
		s.Alloc = (size + cluster - 1) / cluster * cluster
	}
	return s
}

func compressedSize(path string, fallback int64) int64 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return fallback
	}
	var high uint32
	low, _, err := getCompressedFileSize.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&high)))
	if uint32(low) == 0xFFFFFFFF && !errors.Is(err, windows.ERROR_SUCCESS) {
		return fallback
	}
	return int64(high)<<32 | int64(uint32(low))
}

// cloud 是內容不在本機的檔案會有的屬性。
const cloud = windows.FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS | windows.FILE_ATTRIBUTE_RECALL_ON_OPEN | windows.FILE_ATTRIBUTE_OFFLINE

func dataless(fi fs.FileInfo) bool {
	return !fi.IsDir() && attrs(fi)&cloud != 0
}

// Regular 判斷是不是一般檔案。OneDrive 等雲端資料夾裡的檔案帶有特殊標記，Go 會當成異常檔案，但它們就是一般檔案。
func Regular(path string, fi fs.FileInfo) bool {
	if fi.Mode().IsRegular() {
		return true
	}
	if fi.Mode().Type() != fs.ModeIrregular || attrs(fi)&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	var d windows.Win32finddata
	h, err := windows.FindFirstFile(p, &d)
	if err != nil {
		return false
	}
	_ = windows.FindClose(h)
	return ordinaryTag(d.Reserved0)
}

// ordinaryTag 認出內容照常讀寫、只是由系統代管的檔案：雲端同步（0x9000x01A）與系統壓縮（WOF）。
func ordinaryTag(tag uint32) bool {
	return tag&0xFFFF0FFF == 0x9000001A || tag == 0x80000017
}

// Hidden 判斷檔案有沒有被標成隱藏或系統檔，例如每個使用者資料夾都有的 desktop.ini。
func Hidden(fi fs.FileInfo) bool {
	return attrs(fi)&(windows.FILE_ATTRIBUTE_HIDDEN|windows.FILE_ATTRIBUTE_SYSTEM) != 0
}

// Resolve 解開捷徑、連接點、8.3 短檔名和大小寫，回傳真正的絕對路徑。
// EvalSymlinks 不解連接點，只靠它的話，指向 C:\Windows 的連接點會躲過保護。
func Resolve(path string) (string, error) {
	h, err := open(path, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 512)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", &os.PathError{Op: "resolve", Path: path, Err: err}
		}
		if int(n) < len(buf) {
			return trimDevice(windows.UTF16ToString(buf[:n])), nil
		}
		buf = make([]uint16, n+1)
	}
}

// trimDevice 去掉系統回傳的 \\?\ 前綴。
func trimDevice(p string) string {
	if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
		return filepath.Clean(`\\` + rest)
	}
	return filepath.Clean(strings.TrimPrefix(p, `\\?\`))
}

// renameExcl 不帶 REPLACE_EXISTING，目的地有東西時系統會拒絕；也不帶 COPY_ALLOWED，不會變成跨磁碟複製再刪除。
func renameExcl(oldPath, newPath string) error {
	from, err := windows.UTF16PtrFromString(oldPath)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(newPath)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(from, to, 0); err != nil {
		return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: err}
	}
	return nil
}

// Explain 把系統錯誤翻成看得懂的話；認不出來就回傳空字串。
func Explain(err error) string {
	is := func(codes ...windows.Errno) bool {
		for _, c := range codes {
			if errors.Is(err, c) {
				return true
			}
		}
		return false
	}
	switch {
	case is(windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION, windows.ERROR_CLOUD_FILE_IN_USE):
		return "別的程式正在使用這個檔案，關掉後再試一次"
	case is(windows.ERROR_NOT_SAME_DEVICE):
		return "抽屜在另一顆磁碟上，不能直接搬"
	case is(windows.ERROR_DISK_FULL, windows.ERROR_HANDLE_DISK_FULL):
		return "磁碟沒有空間了"
	case is(windows.ERROR_FILENAME_EXCED_RANGE):
		return "檔名太長"
	}
	return ""
}
