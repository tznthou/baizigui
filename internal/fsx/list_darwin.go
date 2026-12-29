package fsx

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// macOS 可以一次問完一批檔案的名稱和大小（getattrlistbulk），不必每個檔案各問一次系統。

type attrList struct {
	bitmapcount, _                                   uint16
	commonattr, volattr, dirattr, fileattr, forkattr uint32
}

const (
	wantCommon = unix.ATTR_CMN_RETURNED_ATTRS | unix.ATTR_CMN_ERROR | unix.ATTR_CMN_NAME | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_FILEID
	wantFile   = unix.ATTR_FILE_LINKCOUNT | unix.ATTR_FILE_ALLOCSIZE
	vDir       = 2 // VDIR
	bulkBuf    = 64 << 10
)

var bufs = sync.Pool{New: func() any { return new([bulkBuf]byte) }}

// 直接用檔案描述子，不經過 os.File：資料夾一多，省下的幾次系統呼叫很可觀。
func list(path string, enter func(dev uint64) bool, each func(*Entry) bool) error {
	fd, err := openRetry(path)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return err
	}
	if !enter(uint64(st.Dev)) {
		return nil
	}
	buf := bufs.Get().(*[bulkBuf]byte)
	defer bufs.Put(buf)
	al := attrList{bitmapcount: unix.ATTR_BIT_MAP_COUNT, commonattr: wantCommon, fileattr: wantFile}
	for first := true; ; {
		n, _, errno := syscall.Syscall6(unix.SYS_GETATTRLISTBULK, uintptr(fd), uintptr(unsafe.Pointer(&al)), uintptr(unsafe.Pointer(&buf[0])), bulkBuf, 0, 0)
		if errno == syscall.EINTR {
			continue
		}
		if errno != 0 {
			if first {
				return listAny(path, enter, each) // 這個檔案系統不支援
			}
			return errno
		}
		if n == 0 || !parseBulk(buf[:], int(n), path, each) {
			return nil
		}
		first = false
	}
}

func openRetry(path string) (int, error) {
	for {
		fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
		if err != syscall.EINTR {
			return fd, err
		}
	}
}

// parseBulk 讀出一批項目。每一項的欄位順序：長度、實際回傳了哪些、錯誤、名稱、種類、編號、連結數、占用空間。
// 系統沒給齊的，改用一般的方法再問一次。回傳 false 表示不用再讀了。
func parseBulk(b []byte, n int, path string, each func(*Entry) bool) bool {
	le := binary.LittleEndian
	for ; n > 0 && len(b) >= 24; n-- {
		size := int(le.Uint32(b))
		if size < 24 || size > len(b) {
			return true
		}
		r := b[:size]
		b = b[size:]
		common, file := le.Uint32(r[4:]), le.Uint32(r[16:])
		at := 24
		u32 := func() uint32 {
			if at+4 > len(r) {
				return 0
			}
			v := le.Uint32(r[at:])
			at += 4
			return v
		}
		u64 := func() uint64 { lo := u32(); return uint64(u32())<<32 | uint64(lo) }
		var e Entry
		failed := common&unix.ATTR_CMN_ERROR != 0 && u32() != 0
		if common&unix.ATTR_CMN_NAME == 0 {
			continue
		}
		base := at
		off, length := int(int32(u32())), int(u32())
		if s := base + off; length > 1 && s >= 0 && s+length <= len(r) {
			e.Name = unsafe.String(&r[s], length-1) // 結尾有一個 0
		} else {
			continue
		}
		var typ uint32
		if common&unix.ATTR_CMN_OBJTYPE != 0 {
			typ = u32()
		}
		if common&unix.ATTR_CMN_FILEID != 0 {
			e.Ino = u64()
		}
		e.Dir = typ == vDir
		if e.Dir && !failed {
			if !each(&e) {
				return false
			}
			continue
		}
		if failed || typ == 0 || file&wantFile != wantFile {
			p := filepath.Join(path, e.Name)
			fi, err := os.Lstat(p)
			if err != nil {
				continue
			}
			e.Dir, e.Stat = fi.IsDir(), Usage(p, fi)
			if !each(&e) {
				return false
			}
			continue
		}
		e.Nlink = uint64(u32())
		e.Alloc = int64(u64())
		if !each(&e) {
			return false
		}
	}
	return true
}
