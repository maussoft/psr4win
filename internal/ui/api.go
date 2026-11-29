//go:build windows

// Package ui is the psr4win window: a bar with the buttons to record, the
// list of the recorded steps and the screenshot of the step that is
// selected. While recording, only the bar is there.
package ui

import (
	"syscall"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

// Win32 functions that windigo does not wrap, or not in the form needed.
var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	uxtheme  = windows.NewLazySystemDLL("uxtheme.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	ntdll    = windows.NewLazySystemDLL("ntdll.dll")

	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procModifyMenuW              = user32.NewProc("ModifyMenuW")
	procEnableMenuItem           = user32.NewProc("EnableMenuItem")
	procSetMenuInfo              = user32.NewProc("SetMenuInfo")
	procSystemParametersInfoW    = user32.NewProc("SystemParametersInfoW")
	procGetSysColor              = user32.NewProc("GetSysColor")
	procLoadImageW               = user32.NewProc("LoadImageW")
	procDrawIconEx               = user32.NewProc("DrawIconEx")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
	procGetMenuBarInfo           = user32.NewProc("GetMenuBarInfo")
	procGetMenuItemInfoW         = user32.NewProc("GetMenuItemInfoW")
	procDrawTextW                = user32.NewProc("DrawTextW")
	procFillRect                 = user32.NewProc("FillRect")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procSetCursor                = user32.NewProc("SetCursor")
	procLoadCursorW              = user32.NewProc("LoadCursorW")
	procRedrawWindow             = user32.NewProc("RedrawWindow")
	procIsWindowEnabled          = user32.NewProc("IsWindowEnabled")
	procSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procFindWindowW              = user32.NewProc("FindWindowW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procSetCapture               = user32.NewProc("SetCapture")
	procReleaseCapture           = user32.NewProc("ReleaseCapture")
	procSetFocus                 = user32.NewProc("SetFocus")
	procMonitorFromRect          = user32.NewProc("MonitorFromRect")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procSendMessageW             = user32.NewProc("SendMessageW")

	procGetTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")
	procCreateFontIndirectW   = gdi32.NewProc("CreateFontIndirectW")
	procSelectObject          = gdi32.NewProc("SelectObject")
	procDeleteObject          = gdi32.NewProc("DeleteObject")
	procSetTextColor          = gdi32.NewProc("SetTextColor")
	procSetBkColor            = gdi32.NewProc("SetBkColor")
	procSetBkMode             = gdi32.NewProc("SetBkMode")
	procCreateSolidBrush      = gdi32.NewProc("CreateSolidBrush")
	procEllipse               = gdi32.NewProc("Ellipse")
	procGetStockObject        = gdi32.NewProc("GetStockObject")
	procGdiFlush              = gdi32.NewProc("GdiFlush")

	procGetLocaleInfoW = kernel32.NewProc("GetLocaleInfoW")

	procShellExecuteW = shell32.NewProc("ShellExecuteW")

	procSetWindowSubclass = comctl32.NewProc("SetWindowSubclass")
	procDefSubclassProc   = comctl32.NewProc("DefSubclassProc")

	procSetWindowTheme   = uxtheme.NewProc("SetWindowTheme")
	procDwmSetWindowAttr = dwmapi.NewProc("DwmSetWindowAttribute")
	procWineGetVersion   = ntdll.NewProc("wine_get_version")
)

func isWine() bool { return procWineGetVersion.Find() == nil }

// logFont is LOGFONTW.
type logFont struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality, Pitch    byte
	FaceName                                       [32]uint16
}

type size struct{ cx, cy int32 }

// wndClassEx is WNDCLASSEXW.
type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

// message is MSG.
type message struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      win.POINT
	private uint32
}

type monitorInfo struct {
	size          uint32
	monitor, work win.RECT
	flags         uint32
}

const (
	mfString    = 0x0000
	mfGrayed    = 0x0001
	mfPopup     = 0x0010
	mfSeparator = 0x0800

	dtCenter     = 0x0001
	dtVCenter    = 0x0004
	dtWordBreak  = 0x0010
	dtSingleLine = 0x0020
	dtCalcRect   = 0x0400
	dtNoPrefix   = 0x0800
	dtEndEllipse = 0x8000

	dtEditControl = 0x2000 // no half lines at the bottom

	wmSettingChange    = 0x001A
	wmUser             = 0x0400
	spiNonClientMetric = 0x0029
	spiGetHighContrast = 0x0042
)

// send sends a message that has an address in its parameters, written as
// uintptr(unsafe.Pointer(&x)) in the call. A window can call back into Go
// while it handles a message, which can move the stack that x would be on,
// and then the window reads and writes where x no longer is. The line
// below puts x where it stays and keeps it alive during the call.
//
//go:uintptrescapes
func send(h win.HWND, msg co.WM, wParam, lParam uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(uintptr(h), uintptr(msg), wParam, lParam)
	return r
}

func utf16Ptr(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func boolArg(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}

func sysColor(index co.COLOR) uint32 {
	c, _, _ := procGetSysColor.Call(uintptr(index))
	return uint32(c)
}

// brushes caches one solid brush per colour; there are only a few.
var brushes = map[uint32]uintptr{}

func solidBrush(c uint32) uintptr {
	b, ok := brushes[c]
	if !ok {
		b, _, _ = procCreateSolidBrush.Call(uintptr(c))
		brushes[c] = b
	}
	return b
}

func fillRect(hdc uintptr, rc *win.RECT, color uint32) {
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(rc)), solidBrush(color))
}

// drawText draws text in a rectangle and returns the height of the text.
func drawText(hdc uintptr, s string, rc *win.RECT, flags uintptr) int32 {
	u, _ := syscall.UTF16FromString(s)
	h, _, _ := procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u[0])), ^uintptr(0), uintptr(unsafe.Pointer(rc)), flags)
	return int32(h)
}

func appendMenu(h win.HMENU, flags uintptr, id uintptr, text string) {
	var p *uint16
	if text != "" {
		p = utf16Ptr(text)
	}
	procAppendMenuW.Call(uintptr(h), flags, id, uintptr(unsafe.Pointer(p)))
}

// setMenuText changes the text of a menu item.
func setMenuText(h win.HMENU, id uint16, text string) {
	procModifyMenuW.Call(uintptr(h), uintptr(id), mfString, uintptr(id), uintptr(unsafe.Pointer(utf16Ptr(text))))
}

func loadCursor(id uintptr) uintptr {
	h, _, _ := procLoadCursorW.Call(0, id)
	return h
}

const (
	idcArrow = 32512
	idcWait  = 32514
	idcCross = 32515
	idcHand  = 32649
)

// waitCursor shows the hourglass until the returned function is called.
func waitCursor() func() {
	old, _, _ := procSetCursor.Call(loadCursor(idcWait))
	return func() { procSetCursor.Call(old) }
}

// shellOpen opens a file or URL with its default application.
func shellOpen(owner win.HWND, target string) {
	procShellExecuteW.Call(uintptr(owner), uintptr(unsafe.Pointer(utf16Ptr("open"))),
		uintptr(unsafe.Pointer(utf16Ptr(target))), 0, 0, 1) // SW_SHOWNORMAL
}

// nonClientMetrics is NONCLIENTMETRICSW.
type nonClientMetrics struct {
	size                                   uint32
	borderWidth, scrollWidth, scrollHeight int32
	captionWidth, captionHeight            int32
	captionFont                            logFont
	smCaptionWidth, smCaptionHeight        int32
	smCaptionFont                          logFont
	menuWidth, menuHeight                  int32
	menuFont, statusFont, messageFont      logFont
	paddedBorderWidth                      int32
}

// messageFont returns the font of message boxes.
func messageFont() logFont {
	var ncm nonClientMetrics
	ncm.size = uint32(unsafe.Sizeof(ncm))
	procSystemParametersInfoW.Call(spiNonClientMetric, uintptr(ncm.size), uintptr(unsafe.Pointer(&ncm)), 0)
	return ncm.messageFont
}

func createFont(lf *logFont) uintptr {
	h, _, _ := procCreateFontIndirectW.Call(uintptr(unsafe.Pointer(lf)))
	return h
}

func deleteObject(h uintptr) {
	if h != 0 {
		procDeleteObject.Call(h)
	}
}

func textWidth(hdc uintptr, s string) int32 {
	u, _ := syscall.UTF16FromString(s)
	var sz size
	procGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return sz.cx
}

// workArea returns the part of the screen a rectangle is on, or nearest
// to, that is not taken by the taskbar.
func workArea(rc win.RECT) win.RECT {
	m, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&rc)), 2) // MONITOR_DEFAULTTONEAREST
	mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	procGetMonitorInfoW.Call(m, uintptr(unsafe.Pointer(&mi)))
	return mi.work
}

// keepOnScreen moves a window that is partly off its screen back on it.
func keepOnScreen(h win.HWND) {
	rc, err := h.GetWindowRect()
	if err != nil {
		return
	}
	work := workArea(rc)
	if work.Right <= work.Left {
		return
	}
	x := max(work.Left, min(rc.Left, work.Right-(rc.Right-rc.Left)))
	y := max(work.Top, min(rc.Top, work.Bottom-(rc.Bottom-rc.Top)))
	if x != rc.Left || y != rc.Top {
		h.SetWindowPos(0, win.POINT{X: x, Y: y}, win.SIZE{}, co.SWP_NOSIZE|co.SWP_NOZORDER|co.SWP_NOACTIVATE)
	}
}

// metric reports whether Windows measures in millimetres here, which is
// where paper is A4.
func metric() bool {
	var measure uint32
	const localeUserDefault, localeIMeasure, localeReturnNumber = 0x0400, 0x000D, 0x20000000
	n, _, _ := procGetLocaleInfoW.Call(localeUserDefault, localeIMeasure|localeReturnNumber, uintptr(unsafe.Pointer(&measure)), 2)
	return n == 0 || measure == 0
}
