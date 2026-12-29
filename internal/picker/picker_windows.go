package picker

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Pick 再開一個自己來顯示視窗（見 Show），從 start 開始選。
func Pick(ctx context.Context, start string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return run(ctx, self, "-pick", start)
}

var (
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	create   = ole32.NewProc("CoCreateInstance")
	parse    = shell32.NewProc("SHCreateItemFromParsingName")
	window   = user32.NewProc("CreateWindowExW")
	rectOf   = user32.NewProc("GetWindowRect")
	attach   = user32.NewProc("AttachThreadInput")
	setFront = user32.NewProc("SetForegroundWindow")

	clsidOpen = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidOpen   = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidItem   = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

// IFileOpenDialog 和 IShellItem 的方法在表裡的位置（shobjidl_core.h）。
const (
	release        = 2
	dlgShow        = 3
	dlgSetOptions  = 9
	dlgSetFolder   = 12
	dlgSetTitle    = 17
	dlgSetOK       = 18
	dlgResult      = 20
	itemName       = 5
	fosNoChangeDir = 0x8
	fosFolders     = 0x20
	fosRealFiles   = 0x40
	fosMustExist   = 0x800
	fosNoRecent    = 0x2000000
	sigdnPath      = 0x80058000
	cancelled      = 0x800704C7

	wsPopupVisible = 0x90000000
	wsExTopmost    = 0x8
)

type object struct{ methods *[32]uintptr }

func (o *object) call(i int, args ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(o.methods[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return uint32(r)
}

func failed(hr uint32) bool { return int32(hr) < 0 }

// Show 顯示視窗並等使用者選。只在專門開視窗的那個程式裡呼叫。
func Show(start string) (string, error) {
	runtime.LockOSThread() // 視窗的訊息只送給建立它的執行緒
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil {
		return "", err
	}
	defer windows.CoUninitialize()

	var d *object
	const inproc = 1
	if hr, _, _ := create.Call(uintptr(unsafe.Pointer(&clsidOpen)), 0, inproc, uintptr(unsafe.Pointer(&iidOpen)), uintptr(unsafe.Pointer(&d))); failed(uint32(hr)) {
		return "", fmt.Errorf("CoCreateInstance: %#x", uint32(hr))
	}
	defer d.call(release)
	if hr := d.call(dlgSetOptions, fosFolders|fosRealFiles|fosMustExist|fosNoChangeDir|fosNoRecent); failed(hr) {
		return "", fmt.Errorf("SetOptions: %#x", hr)
	}
	t, ok := windows.StringToUTF16Ptr(title), windows.StringToUTF16Ptr(okay)
	d.call(dlgSetTitle, uintptr(unsafe.Pointer(t)))
	d.call(dlgSetOK, uintptr(unsafe.Pointer(ok)))
	if p, err := windows.UTF16PtrFromString(start); err == nil {
		var from *object
		if hr, _, _ := parse.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidItem)), uintptr(unsafe.Pointer(&from))); !failed(uint32(hr)) {
			d.call(dlgSetFolder, uintptr(unsafe.Pointer(from)))
			from.call(release)
		}
	}

	switch hr := d.call(dlgShow, front(t)); {
	case hr == cancelled:
		return "", nil
	case failed(hr):
		return "", fmt.Errorf("Show: %#x", hr)
	}
	var got *object
	if hr := d.call(dlgResult, uintptr(unsafe.Pointer(&got))); failed(hr) {
		return "", fmt.Errorf("GetResult: %#x", hr)
	}
	defer got.call(release)
	var name *uint16
	if hr := got.call(itemName, sigdnPath, uintptr(unsafe.Pointer(&name))); failed(hr) {
		return "", fmt.Errorf("GetDisplayName: %#x", hr)
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), nil
}

// front 做一個看不見、永遠在最上層的視窗當主人。背景程式開的視窗預設會被瀏覽器蓋住，
// 使用者會以為按了沒反應；主人在最上層，選擇視窗就跟著在最上層。
func front(name *uint16) uintptr {
	now := windows.GetForegroundWindow()
	var r windows.Rect
	rectOf.Call(uintptr(now), uintptr(unsafe.Pointer(&r)))
	class := windows.StringToUTF16Ptr("STATIC")
	own, _, _ := window.Call(wsExTopmost, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(name)), wsPopupVisible,
		uintptr(r.Left+80), uintptr(r.Top+80), 0, 0, 0, 0, 0, 0)
	// 系統只讓前景程式把別人帶到前面，所以先跟它接在一起，鍵盤才會直接進到選擇視窗。
	if tid, _ := windows.GetWindowThreadProcessId(now, nil); tid != 0 && own != 0 {
		me := uintptr(windows.GetCurrentThreadId())
		attach.Call(me, uintptr(tid), 1)
		setFront.Call(own)
		attach.Call(me, uintptr(tid), 0)
	}
	return own
}
