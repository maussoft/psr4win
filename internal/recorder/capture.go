//go:build windows

package recorder

import (
	"image"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/config"
	"github.com/mevdschee/psr4win/internal/steps"
)

// maxWaiting is how many bytes of screenshots may wait to be made into
// files. A step that comes when more is waiting gets no screenshot, so
// clicking faster than the computer can keep up does not fill the memory.
const maxWaiting = 768 << 20

// minWindow is the least width and height of a screenshot of a window.
const minWindow = 64

// area returns the part of the screen to capture for a step at a point in
// a window, as the settings ask: the screen that the point is on, all
// screens, or the window.
func (r *Recorder) area(at image.Point, hwnd uintptr) image.Rectangle {
	all := virtualScreen()
	switch r.opts.Area {
	case config.AreaAll:
		return all
	case config.AreaWindow:
		// The window and the one that owns it: a menu or a list that drops
		// down is a window of its own, owned by the one it belongs to.
		rc := windowRect(ancestor(hwnd, gaRoot)).Union(windowRect(ancestor(hwnd, gaRootOwner))).Intersect(all)
		if rc.Dx() >= minWindow && rc.Dy() >= minWindow {
			return rc
		}
	}
	if rc := screenAt(at); !rc.Empty() {
		return rc
	}
	return all
}

// capture copies a part of the screen, with the pointer drawn in it. With
// pointerAt the pointer is drawn there, which is where the mouse event
// that is being handled puts it; Windows may still have it a little
// behind. It returns nil when there is nothing to capture, or too much is
// waiting already.
func (r *Recorder) capture(area image.Rectangle, pointerAt *point) *steps.Frame {
	if r.waiting.Load() > maxWaiting {
		r.log("no screenshot: %d MB are waiting", r.waiting.Load()>>20)
		return nil
	}
	return captureScreen(area, true, pointerAt)
}

func captureScreen(area image.Rectangle, pointer bool, pointerAt *point) *steps.Frame {
	w, h := area.Dx(), area.Dy()
	if w <= 0 || h <= 0 || w > 1<<15 || h > 1<<15 {
		return nil
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil
	}
	defer procDeleteDC.Call(mem)

	// A bitmap of 32 bits per pixel with the rows from the top down, whose
	// pixels can be read.
	bi := bitmapInfoHeader{width: int32(w), height: -int32(h), planes: 1, bitCount: 32}
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := procCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(mem, bmp)
	defer procSelectObject.Call(mem, old)

	if ok, _, _ := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen,
		uintptr(int32(area.Min.X)), uintptr(int32(area.Min.Y)), srcCopy|captureBlt); ok == 0 {
		return nil
	}
	if pointer {
		drawPointer(mem, area, pointerAt)
	}
	procGdiFlush.Call()

	frame := &steps.Frame{Pix: make([]byte, w*h*4), Rect: area}
	copy(frame.Pix, unsafe.Slice((*byte)(bits), len(frame.Pix)))
	return frame
}

// drawPointer draws the mouse pointer, which is not part of what is copied
// from the screen.
func drawPointer(dc uintptr, area image.Rectangle, at *point) {
	ci := cursorInfo{size: uint32(unsafe.Sizeof(cursorInfo{}))}
	if ok, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 || ci.flags&1 == 0 || ci.cursor == 0 { // CURSOR_SHOWING
		return
	}
	pos := ci.pos
	if at != nil {
		pos = *at
	}
	var ii iconInfo
	if ok, _, _ := procGetIconInfo.Call(ci.cursor, uintptr(unsafe.Pointer(&ii))); ok == 0 {
		return
	}
	x := pos.x - int32(ii.xHot) - int32(area.Min.X)
	y := pos.y - int32(ii.yHot) - int32(area.Min.Y)
	procDrawIconEx.Call(dc, uintptr(x), uintptr(y), ci.cursor, 0, 0, 0, 0, 3) // DI_NORMAL
	if ii.mask != 0 {
		procDeleteObject.Call(ii.mask)
	}
	if ii.color != 0 {
		procDeleteObject.Call(ii.color)
	}
}

// Screen captures all screens. It is what a comment is made on. The
// pointer is left out: it is on the Add Comment button.
func Screen() *steps.Frame { return captureScreen(virtualScreen(), false, nil) }

// ScreenAt returns the rectangle of the screen that a point is on.
func ScreenAt(p image.Point) image.Rectangle { return screenAt(p) }
