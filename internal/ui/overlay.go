//go:build windows

package ui

// Marking what a comment is about. The screens are shown as they were when
// Add Comment was clicked, a little darker, in a window that covers them
// all. The user drags a rectangle over that picture, which shows in the
// colours it had. It is a picture, so nothing under it can be clicked by
// accident.

import (
	"image"
	"syscall"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

const overlayClass = "psr4win.overlay"

const overlayHint = "Drag a rectangle around what your comment is about.  Enter: no rectangle.  Esc: cancel."

// overlay is the state of the window while it is there.
type overlay struct {
	app          *App
	hwnd         uintptr
	w, h         int32
	bright, dark *picture // the screens, and the screens darker
	back         *picture // what is on the window
	hint         win.RECT // where the hint is, in the window

	dragging bool
	from     win.POINT
	sel      win.RECT // what is marked, in the window
	done     bool
	ok       bool
}

var (
	theOverlay             *overlay
	overlayProc            = syscall.NewCallback(overlayWndProc)
	overlayClassRegistered bool
)

func overlayWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if o := theOverlay; o != nil && (o.hwnd == hwnd || o.hwnd == 0) {
		if r, handled := o.message(hwnd, co.WM(msg), wParam, lParam); handled {
			return r
		}
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

// darker makes a darker copy of pixels.
func darker(dst, src []byte) {
	var table [256]byte
	for i := range table {
		table[i] = byte(i * 11 / 20)
	}
	for i, v := range src[:min(len(src), len(dst))] {
		dst[i] = table[v]
	}
}

// selectArea lets the user mark a rectangle on a capture of all screens.
// It returns the rectangle, on the screen, which is empty when the user
// marked nothing, and false when the user cancelled.
func (a *App) selectArea(frame *steps.Frame) (image.Rectangle, bool) {
	if frame == nil || frame.Rect.Empty() {
		return image.Rectangle{}, true // no picture to mark something on
	}
	w, h := frame.Rect.Dx(), frame.Rect.Dy()
	o := &overlay{app: a, w: int32(w), h: int32(h)}
	var brightPix, darkPix []byte
	o.bright, brightPix = newPicture(w, h)
	o.dark, darkPix = newPicture(w, h)
	o.back, _ = newPicture(w, h)
	defer func() {
		for _, p := range []*picture{o.bright, o.dark, o.back} {
			if p != nil {
				p.free()
			}
		}
	}()
	if o.bright == nil || o.dark == nil || o.back == nil {
		return image.Rectangle{}, true
	}
	copy(brightPix, frame.Pix)
	darker(darkPix, frame.Pix)

	main := a.wnd.Hwnd()
	hInst, _ := main.HInstance()
	if !overlayClassRegistered {
		wc := wndClassEx{wndProc: overlayProc, instance: uintptr(hInst), cursor: loadCursor(idcCross),
			className: utf16Ptr(overlayClass)}
		wc.size = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		overlayClassRegistered = true
	}
	// The hint goes at the top of the screen that the bar is on.
	bar, _ := main.GetWindowRect()
	work := workArea(bar)
	hw, hh := a.px(620), a.px(40)
	left := work.Left + (work.Right-work.Left-hw)/2 - int32(frame.Rect.Min.X)
	top := work.Top + (work.Bottom-work.Top)/6 - int32(frame.Rect.Min.Y)
	o.hint = win.RECT{Left: left, Top: top, Right: left + hw, Bottom: top + hh}

	theOverlay = o
	defer func() { theOverlay = nil }()
	const exStyle = co.WS_EX_TOPMOST | co.WS_EX_TOOLWINDOW
	hwnd, _, _ := procCreateWindowExW.Call(uintptr(exStyle),
		uintptr(unsafe.Pointer(utf16Ptr(overlayClass))), uintptr(unsafe.Pointer(utf16Ptr(appName))),
		uintptr(co.WS_POPUP),
		uintptr(int32(frame.Rect.Min.X)), uintptr(int32(frame.Rect.Min.Y)), uintptr(w), uintptr(h),
		uintptr(main), 0, uintptr(hInst), 0)
	if hwnd == 0 {
		return image.Rectangle{}, true
	}
	o.hwnd = hwnd
	o.compose(win.RECT{Right: o.w, Bottom: o.h})
	win.HWND(hwnd).ShowWindow(co.SW_SHOW)
	procSetForegroundWindow.Call(hwnd)
	procSetFocus.Call(hwnd)

	var m message
	for !o.done {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			if ret == 0 {
				win.PostQuitMessage(int(m.wParam)) // the program ends: pass it on
			}
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	procReleaseCapture.Call()
	procDestroyWindow.Call(hwnd)
	main.SetForegroundWindow()
	if !o.ok {
		return image.Rectangle{}, false
	}
	sel := image.Rect(int(o.sel.Left), int(o.sel.Top), int(o.sel.Right), int(o.sel.Bottom))
	if sel.Dx() < 8 || sel.Dy() < 8 {
		return image.Rectangle{}, true
	}
	return sel.Add(frame.Rect.Min), true
}

// compose draws a part of the window in o.back: the dark screens, the
// bright ones where something is marked, a line around that, and the hint.
func (o *overlay) compose(rc win.RECT) {
	back := o.back.dc
	blit := func(r win.RECT, from win.HDC) {
		r.Left, r.Top = max(r.Left, rc.Left, 0), max(r.Top, rc.Top, 0)
		r.Right, r.Bottom = min(r.Right, rc.Right, o.w), min(r.Bottom, rc.Bottom, o.h)
		if r.Right > r.Left && r.Bottom > r.Top {
			back.BitBlt(win.POINT{X: r.Left, Y: r.Top}, win.SIZE{Cx: r.Right - r.Left, Cy: r.Bottom - r.Top},
				from, win.POINT{X: r.Left, Y: r.Top}, co.ROP_SRCCOPY)
		}
	}
	blit(rc, o.dark.dc)
	hdc := uintptr(back)
	if s := o.sel; s.Right > s.Left && s.Bottom > s.Top {
		blit(s, o.bright.dc)
		t := o.app.px(3)
		c := uint32(steps.MarkColor.R) | uint32(steps.MarkColor.G)<<8 | uint32(steps.MarkColor.B)<<16
		for _, band := range []win.RECT{
			{Left: s.Left - t, Top: s.Top - t, Right: s.Right + t, Bottom: s.Top},
			{Left: s.Left - t, Top: s.Bottom, Right: s.Right + t, Bottom: s.Bottom + t},
			{Left: s.Left - t, Top: s.Top, Right: s.Left, Bottom: s.Bottom},
			{Left: s.Right, Top: s.Top, Right: s.Right + t, Bottom: s.Bottom},
		} {
			fillRect(hdc, &band, c)
		}
	}
	if !o.dragging {
		fillRect(hdc, &o.hint, 0x00202020)
		old, _, _ := procSelectObject.Call(hdc, o.app.font)
		procSetBkMode.Call(hdc, 1) // TRANSPARENT
		procSetTextColor.Call(hdc, 0x00FFFFFF)
		text := o.hint
		drawText(hdc, overlayHint, &text, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipse)
		procSelectObject.Call(hdc, old)
	}
}

// refresh draws the window again where the mark was and is.
func (o *overlay) refresh(before win.RECT) {
	t := o.app.px(3) + 1
	rc := before
	if s := o.sel; s.Right > s.Left {
		if rc.Right <= rc.Left {
			rc = s
		}
		rc = win.RECT{Left: min(rc.Left, s.Left), Top: min(rc.Top, s.Top), Right: max(rc.Right, s.Right), Bottom: max(rc.Bottom, s.Bottom)}
	}
	rc = win.RECT{Left: rc.Left - t, Top: rc.Top - t, Right: rc.Right + t, Bottom: rc.Bottom + t}
	// The hint goes away while dragging and comes back after it.
	rc = win.RECT{Left: min(rc.Left, o.hint.Left), Top: min(rc.Top, o.hint.Top), Right: max(rc.Right, o.hint.Right), Bottom: max(rc.Bottom, o.hint.Bottom)}
	o.compose(rc)
	win.HWND(o.hwnd).InvalidateRect(&rc, false)
}

func pointOf(lParam uintptr) win.POINT {
	return win.POINT{X: int32(int16(lParam)), Y: int32(int16(lParam >> 16))}
}

func (o *overlay) message(hwnd uintptr, msg co.WM, wParam, lParam uintptr) (uintptr, bool) {
	h := win.HWND(hwnd)
	switch msg {
	case co.WM_ERASEBKGND:
		return 1, true
	case co.WM_PAINT:
		var ps win.PAINTSTRUCT
		hdc, err := h.BeginPaint(&ps)
		if err != nil {
			return 0, true
		}
		rc := ps.RcPaint
		hdc.BitBlt(win.POINT{X: rc.Left, Y: rc.Top}, win.SIZE{Cx: rc.Right - rc.Left, Cy: rc.Bottom - rc.Top},
			o.back.dc, win.POINT{X: rc.Left, Y: rc.Top}, co.ROP_SRCCOPY)
		h.EndPaint(&ps)
		return 0, true
	case co.WM_LBUTTONDOWN:
		before := o.sel
		o.dragging, o.from, o.sel = true, pointOf(lParam), win.RECT{}
		procSetCapture.Call(hwnd)
		o.refresh(before)
		return 0, true
	case co.WM_MOUSEMOVE:
		if o.dragging {
			before := o.sel
			p := pointOf(lParam)
			o.sel = win.RECT{Left: max(min(o.from.X, p.X), 0), Top: max(min(o.from.Y, p.Y), 0),
				Right: min(max(o.from.X, p.X), o.w), Bottom: min(max(o.from.Y, p.Y), o.h)}
			o.refresh(before)
		}
		return 0, true
	case co.WM_LBUTTONUP:
		if o.dragging {
			o.dragging = false
			procReleaseCapture.Call()
			if o.sel.Right-o.sel.Left >= 8 && o.sel.Bottom-o.sel.Top >= 8 {
				o.done, o.ok = true, true
			} else { // a click is not a mark
				before := o.sel
				o.sel = win.RECT{}
				o.refresh(before)
			}
		}
		return 0, true
	case co.WM_KEYDOWN:
		switch co.VK(wParam) {
		case co.VK_ESCAPE:
			o.done, o.ok = true, false
		case co.VK_RETURN:
			o.sel = win.RECT{}
			o.done, o.ok = true, true
		}
		return 0, true
	case co.WM_RBUTTONDOWN:
		o.done, o.ok = true, false
		return 0, true
	case co.WM_ACTIVATE:
		// Another window came in front. (The window also hears this when
		// it is closed, after the user is done.)
		if wParam&0xFFFF == 0 && o.hwnd != 0 && !o.done {
			o.done, o.ok = true, false
		}
	case co.WM_CLOSE:
		o.done, o.ok = true, false
		return 0, true
	}
	return 0, false
}
