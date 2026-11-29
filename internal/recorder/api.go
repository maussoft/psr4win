//go:build windows

// Package recorder records what the user does. It listens to the mouse and
// the keyboard of all programs through low-level hooks, takes a screenshot
// at each step and asks Windows what is under the pointer.
package recorder

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	oleaut32 = windows.NewLazySystemDLL("oleaut32.dll")
	oleacc   = windows.NewLazySystemDLL("oleacc.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procSetWindowsHookExW        = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx      = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx           = user32.NewProc("CallNextHookEx")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procPeekMessageW             = user32.NewProc("PeekMessageW")
	procPostThreadMessageW       = user32.NewProc("PostThreadMessageW")
	procSetTimer                 = user32.NewProc("SetTimer")
	procKillTimer                = user32.NewProc("KillTimer")
	procWindowFromPoint          = user32.NewProc("WindowFromPoint")
	procGetAncestor              = user32.NewProc("GetAncestor")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procInternalGetWindowText    = user32.NewProc("InternalGetWindowText")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procGetDoubleClickTime       = user32.NewProc("GetDoubleClickTime")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procGetCursorInfo            = user32.NewProc("GetCursorInfo")
	procGetIconInfo              = user32.NewProc("GetIconInfo")
	procDrawIconEx               = user32.NewProc("DrawIconEx")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procGetGUIThreadInfo         = user32.NewProc("GetGUIThreadInfo")
	procSendMessageTimeoutW      = user32.NewProc("SendMessageTimeoutW")
	procGetWindowLongW           = user32.NewProc("GetWindowLongW")
	procGetKeyboardLayout        = user32.NewProc("GetKeyboardLayout")
	procGetKeyState              = user32.NewProc("GetKeyState")
	procToUnicodeEx              = user32.NewProc("ToUnicodeEx")

	procCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procBitBlt             = gdi32.NewProc("BitBlt")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procDeleteDC           = gdi32.NewProc("DeleteDC")
	procGdiFlush           = gdi32.NewProc("GdiFlush")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procNormalizeString  = kernel32.NewProc("NormalizeString")

	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	procSysFreeString = oleaut32.NewProc("SysFreeString")
	procSysStringLen  = oleaut32.NewProc("SysStringLen")
	procVariantClear  = oleaut32.NewProc("VariantClear")

	procAccessibleObjectFromPoint  = oleacc.NewProc("AccessibleObjectFromPoint")
	procAccessibleObjectFromWindow = oleacc.NewProc("AccessibleObjectFromWindow")

	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
)

type point struct{ x, y int32 }

func (p point) image() image.Point { return image.Pt(int(p.x), int(p.y)) }

// pack is a POINT as an argument: both numbers in one register.
func (p point) pack() uintptr { return uintptr(uint32(p.x)) | uintptr(uint32(p.y))<<32 }

type rect struct{ left, top, right, bottom int32 }

func (r rect) image() image.Rectangle {
	return image.Rect(int(r.left), int(r.top), int(r.right), int(r.bottom))
}

// message is MSG.
type message struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

// mouseEvent is MSLLHOOKSTRUCT and keyEvent KBDLLHOOKSTRUCT.
type mouseEvent struct {
	pt                     point
	mouseData, flags, time uint32
	extra                  uintptr
}

type keyEvent struct {
	vk, scan, flags, time uint32
	extra                 uintptr
}

// guiThreadInfo is GUITHREADINFO.
type guiThreadInfo struct {
	size, flags                                        uint32
	active, focus, capture, menuOwner, moveSize, caret uintptr
	caretRect                                          rect
}

type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}

type cursorInfo struct {
	size, flags uint32
	cursor      uintptr
	pos         point
}

type iconInfo struct {
	icon        int32
	xHot, yHot  uint32
	mask, color uintptr
}

type bitmapInfoHeader struct {
	size                         uint32
	width, height                int32
	planes, bitCount             uint16
	compression, sizeImage       uint32
	xPelsPerMeter, yPelsPerMeter int32
	clrUsed, clrImportant        uint32
}

const (
	whKeyboardLL = 13
	whMouseLL    = 14

	wmQuit        = 0x0012
	wmTimer       = 0x0113
	wmKeyUp       = 0x0101
	wmSysKeyUp    = 0x0105
	wmMouseMove   = 0x0200
	wmLButtonDown = 0x0201
	wmLButtonUp   = 0x0202
	wmRButtonDown = 0x0204
	wmRButtonUp   = 0x0205
	wmMButtonDown = 0x0207
	wmMButtonUp   = 0x0208
	wmMouseWheel  = 0x020A
	wmXButtonDown = 0x020B
	wmXButtonUp   = 0x020C
	wmMouseHWheel = 0x020E
	wmCall        = 0x8000 + 1 // WM_APP + 1: run the functions in Recorder.calls

	gaRoot      = 2
	gaRootOwner = 3

	smSwapButton     = 23
	smCxDoubleClk    = 36
	smCyDoubleClk    = 37
	smXVirtualScreen = 76
	smYVirtualScreen = 77
	smCxVirtualScree = 78
	smCyVirtualScree = 79

	monitorDefaultToNearest = 2

	vkControl  = 0x11
	vkMenu     = 0x12
	vkShift    = 0x10
	vkCapital  = 0x14
	vkLWin     = 0x5B
	vkRWin     = 0x5C
	vkRControl = 0xA3
	vkRMenu    = 0xA5

	srcCopy    = 0x00CC0020
	captureBlt = 0x40000000
)

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

// comCall calls method index of a COM object. The arguments can be
// addresses: the line below keeps what they point to in place and alive
// during the call.
//
//go:uintptrescapes
func comCall(obj uintptr, index int, args ...uintptr) uintptr {
	// obj points to a pointer to the method table (the casts keep go vet quiet).
	table := **(***[128]uintptr)(unsafe.Pointer(&obj))
	r, _, _ := syscall.SyscallN(table[index], append([]uintptr{obj}, args...)...)
	return r
}

func failed(hr uintptr) bool { return int32(hr) < 0 }

func metric(index uintptr) int32 {
	v, _, _ := procGetSystemMetrics.Call(index)
	return int32(v)
}

func windowFromPoint(pt point) uintptr {
	h, _, _ := procWindowFromPoint.Call(pt.pack())
	return h
}

func ancestor(hwnd, which uintptr) uintptr {
	if hwnd == 0 {
		return 0
	}
	h, _, _ := procGetAncestor.Call(hwnd, which)
	return h
}

func foreground() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}

// focusWindow returns the window that the keyboard types in: the one that
// has the focus in the foreground.
func focusWindow() uintptr {
	gui := guiThreadInfo{size: uint32(unsafe.Sizeof(guiThreadInfo{}))}
	if ok, _, _ := procGetGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&gui))); ok != 0 {
		if gui.focus != 0 {
			return gui.focus
		}
		if gui.active != 0 {
			return gui.active
		}
	}
	return foreground()
}

func windowThread(hwnd uintptr) uintptr {
	if hwnd == 0 {
		return 0
	}
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	return tid
}

func windowStyle(hwnd uintptr) uint32 {
	style, _, _ := procGetWindowLongW.Call(hwnd, ^uintptr(15)) // GWL_STYLE
	return uint32(style)
}

func windowProcess(hwnd uintptr) uint32 {
	var pid uint32
	if hwnd != 0 {
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	}
	return pid
}

// windowText is the text of a window as Windows keeps it, which is the
// title of a top-level window and the label of a button. Nothing is asked
// of the window itself, so a program that hangs cannot hold this up.
func windowText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [512]uint16
	n, _, _ := procInternalGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:min(int(n), len(buf))])
}

func className(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var buf [256]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf[:min(int(n), len(buf))])
}

func windowRect(hwnd uintptr) image.Rectangle {
	var rc rect
	if hwnd == 0 {
		return image.Rectangle{}
	}
	// The frame as it is drawn: the window rectangle of Windows 10 and 11
	// has invisible borders around it.
	if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, 9, uintptr(unsafe.Pointer(&rc)), unsafe.Sizeof(rc)); hr != 0 { // DWMWA_EXTENDED_FRAME_BOUNDS
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc))); ok == 0 {
			return image.Rectangle{}
		}
	}
	return rc.image()
}

// windowDpi returns the dots per inch of the screen a window is on.
func windowDpi(hwnd uintptr) int {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi >= 96 {
			return int(dpi)
		}
	}
	return 96
}

func virtualScreen() image.Rectangle {
	x, y := int(metric(smXVirtualScreen)), int(metric(smYVirtualScreen))
	return image.Rect(x, y, x+int(metric(smCxVirtualScree)), y+int(metric(smCyVirtualScree)))
}

func monitorRect(monitor uintptr) image.Rectangle {
	mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return image.Rectangle{}
	}
	return mi.monitor.image()
}

// screenAt returns the screen that a point is on, or nearest to.
func screenAt(p image.Point) image.Rectangle {
	m, _, _ := procMonitorFromPoint.Call(point{int32(p.X), int32(p.Y)}.pack(), monitorDefaultToNearest)
	return monitorRect(m)
}

func screenOf(hwnd uintptr) image.Rectangle {
	m, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	return monitorRect(m)
}

func keyHeld(vk uintptr) bool {
	state, _, _ := procGetAsyncKeyState.Call(vk)
	return state&0x8000 != 0
}

// programPath returns the file of the program that a window belongs to.
func programPath(hwnd uintptr) string {
	pid := windowProcess(hwnd)
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var buf [1024]uint16
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// fileInfo is what a program file tells about itself.
type fileInfo struct{ product, version string }

var (
	fileInfos   = map[string]fileInfo{}
	fileInfosMu sync.Mutex
)

// programInfo reads the description and the version of a program file from
// its version resource. The file is read once.
func programInfo(path string) fileInfo {
	if path == "" {
		return fileInfo{}
	}
	fileInfosMu.Lock()
	defer fileInfosMu.Unlock()
	key := strings.ToLower(path)
	if fi, ok := fileInfos[key]; ok {
		return fi
	}
	fi := readFileInfo(path)
	fileInfos[key] = fi
	return fi
}

func readFileInfo(path string) (fi fileInfo) {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return
	}
	block := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&block[0])) != nil {
		return
	}
	var fixed *windows.VS_FIXEDFILEINFO
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&block[0]), `\`, unsafe.Pointer(&fixed), &n) == nil && fixed != nil && n >= uint32(unsafe.Sizeof(*fixed)) {
		v := []uint32{fixed.FileVersionMS >> 16, fixed.FileVersionMS & 0xFFFF, fixed.FileVersionLS >> 16, fixed.FileVersionLS & 0xFFFF}
		fi.version = fmt.Sprintf("%d.%d.%d.%d", v[0], v[1], v[2], v[3])
	}
	// The description, in the first language that the file has.
	var langs *[2]uint16
	sub := `\StringFileInfo\040904B0\FileDescription`
	if windows.VerQueryValue(unsafe.Pointer(&block[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&langs), &n) == nil && langs != nil && n >= 4 {
		const digits = "0123456789ABCDEF"
		hex := func(v uint16) string {
			return string([]byte{digits[v>>12], digits[v>>8&15], digits[v>>4&15], digits[v&15]})
		}
		sub = `\StringFileInfo\` + hex(langs[0]) + hex(langs[1]) + `\FileDescription`
	}
	var text *uint16
	if windows.VerQueryValue(unsafe.Pointer(&block[0]), sub, unsafe.Pointer(&text), &n) == nil && text != nil && n > 0 {
		fi.product = strings.TrimSpace(windows.UTF16PtrToString(text))
	}
	if fi.product == "" {
		fi.product = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return
}
