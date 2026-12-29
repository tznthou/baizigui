package fsx

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var findFirstFileEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("FindFirstFileExW")
var findNextFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("FindNextFileW")

const nameSurrogate = 0x20000000 // 指向別處的標記：捷徑、連接點

func openDir(path string) (*os.File, error) { return os.Open(path) }

// findData 是 WIN32_FIND_DATAW。x/sys 的版本少一個字，不能直接交給系統填。
type findData struct {
	attrs                    uint32
	created, accessed, wrote windows.Filetime
	sizeHigh, sizeLow        uint32
	tag, _                   uint32
	name                     [windows.MAX_PATH]uint16
	short                    [14]uint16
}

func list(path string, enter func(dev uint64) bool, each func(*Entry) bool) error {
	h, d, err := findFirst(path)
	if err != nil {
		return listAny(path, enter, each) // 空的磁碟、特殊的檔案系統，或真的打不開
	}
	defer windows.FindClose(h)
	if !enter(0) { // 和 Usage 一樣不分磁碟：連接點本來就不會走進去
		return nil
	}
	return listFind(h, d, path, each)
}

// findFirst 一次要一大批，也不要短檔名。實測比 os.File.ReadDir 快十幾倍。
func findFirst(path string) (windows.Handle, *findData, error) {
	p, err := windows.UTF16PtrFromString(filepath.Join(path, "*"))
	if err != nil {
		return 0, nil, err
	}
	const basic, largeFetch = 1, 2
	d := new(findData)
	r, _, err := findFirstFileEx.Call(uintptr(unsafe.Pointer(p)), basic, uintptr(unsafe.Pointer(d)), 0, 0, largeFetch)
	if h := windows.Handle(r); h != windows.InvalidHandle {
		return h, d, nil
	}
	return 0, nil, err
}

func listFind(h windows.Handle, d *findData, path string, each func(*Entry) bool) error {
	var e Entry
	for {
		if name := syscall.UTF16ToString(d.name[:]); name != "." && name != ".." {
			link := d.attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 && d.tag&nameSurrogate != 0
			e = Entry{Name: name, Dir: d.attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 && !link}
			if !e.Dir {
				e.Stat = usage(d.attrs, int64(d.sizeHigh)<<32|int64(d.sizeLow), func() string { return filepath.Join(path, name) })
			}
			if !each(&e) {
				return nil
			}
		}
		if r, _, err := findNextFile.Call(uintptr(h), uintptr(unsafe.Pointer(d))); r == 0 {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return nil
			}
			return &os.PathError{Op: "FindNextFile", Path: path, Err: err}
		}
	}
}
