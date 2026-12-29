package fsx

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestZZ(t *testing.T) {
	d := filepath.Join(os.Getenv("USERPROFILE"), "zzbench")
	var dirs []string
	for i := range 400 {
		p := filepath.Join(d, fmt.Sprintf("g%d", i%20), fmt.Sprintf("資料夾 %d", i))
		os.MkdirAll(p, 0o755)
		dirs = append(dirs, p)
		for j := range 100 {
			os.WriteFile(filepath.Join(p, fmt.Sprintf("檔案 %d.pdf", j)), make([]byte, j*37), 0o644)
		}
	}
	par := func(name string, n int, f func(string) int) {
		best := time.Hour
		var total int
		for range 4 {
			s := time.Now()
			ch := make(chan string, len(dirs))
			for _, x := range dirs {
				ch <- x
			}
			close(ch)
			var wg sync.WaitGroup
			var mu sync.Mutex
			total = 0
			for range n {
				wg.Go(func() {
					c := 0
					for x := range ch {
						c += f(x)
					}
					mu.Lock()
					total += c
					mu.Unlock()
				})
			}
			wg.Wait()
			best = min(best, time.Since(s))
		}
		t.Logf("%-28s x%d  %v  %d", name, n, best, total)
	}
	for _, n := range []int{1, 2, 4} {
		par("只開關資料夾", n, func(p string) int { f, _ := os.Open(p); f.Close(); return 1 })
		par("ReadDir 不查", n, func(p string) int { f, _ := os.Open(p); e, _ := f.ReadDir(-1); f.Close(); return len(e) })
		par("List", n, func(p string) int {
			c := 0
			List(p, func(uint64) bool { return true }, func(*Entry) bool { c++; return true })
			return c
		})
		par("FindFirstFileEx", n, func(p string) int {
			u, _ := windows.UTF16PtrFromString(p + `\*`)
			var fd windows.Win32finddata
			h, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("FindFirstFileExW").Call(uintptr(unsafe.Pointer(u)), 1, uintptr(unsafe.Pointer(&fd)), 0, 0, 2)
			c := 1
			for windows.FindNextFile(windows.Handle(h), &fd) == nil {
				c++
			}
			windows.FindClose(windows.Handle(h))
			return c
		})
		for _, cl := range []struct {
			n string
			c uint32
		}{{"ByHandleEx FullDir", 14}, {"ByHandleEx IdBoth", 10}} {
			par(cl.n, n, func(p string) int {
				h, err := open(p, 0)
				if err != nil {
					return -1
				}
				windows.CloseHandle(h)
				u, _ := windows.UTF16PtrFromString(p)
				h, err = windows.CreateFile(u, windows.FILE_LIST_DIRECTORY, 7, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
				if err != nil {
					return -1
				}
				defer windows.CloseHandle(h)
				buf := make([]byte, 64<<10)
				c := 0
				for windows.GetFileInformationByHandleEx(h, cl.c, &buf[0], uint32(len(buf))) == nil {
					for o := uint32(0); ; {
						c++
						nx := *(*uint32)(unsafe.Pointer(&buf[o]))
						if nx == 0 {
							break
						}
						o += nx
					}
				}
				return c
			})
		}
	}
}
