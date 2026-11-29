//go:build windows

package ui

// What the window draws itself: the bar behind the buttons, with the time
// while recording, and the step that is selected, with its screenshot.

import (
	"fmt"
	"image"
	"time"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

// picture is a decoded screenshot: a bitmap of 32 bits per pixel, selected
// in a memory DC from which it is drawn.
type picture struct {
	dc   win.HDC
	bmp  win.HBITMAP
	old  win.HBITMAP
	w, h int
}

// newPicture makes a bitmap and returns it with its pixels, which are rows
// from the top down of blue, green, red and an unused byte.
func newPicture(w, h int) (*picture, []byte) {
	if w <= 0 || h <= 0 || w > 1<<15 || h > 1<<15 {
		return nil, nil
	}
	var bmi win.BITMAPINFO
	bmi.BmiHeader.SetBiSize()
	bmi.BmiHeader.Width, bmi.BmiHeader.Height = int32(w), -int32(h) // top down
	bmi.BmiHeader.Planes, bmi.BmiHeader.BitCount, bmi.BmiHeader.Compression = 1, co.BITCOUNT_32, co.BI_RGB
	dc, err := win.HDC(0).CreateCompatibleDC()
	if err != nil {
		return nil, nil
	}
	bmp, bits, err := dc.CreateDIBSection(&bmi, co.DIB_COLORS_RGB, 0, 0)
	if err != nil || bits == nil {
		dc.DeleteDC()
		return nil, nil
	}
	old, _ := dc.SelectObjectBmp(bmp)
	return &picture{dc: dc, bmp: bmp, old: old, w: w, h: h}, unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
}

func (p *picture) free() {
	p.dc.SelectObjectBmp(p.old)
	p.bmp.DeleteObject()
	p.dc.DeleteDC()
}

// pictureOf makes a picture of a screenshot as it is shown, nil for none.
func pictureOf(rgba *image.RGBA) *picture {
	if rgba == nil {
		return nil
	}
	b := rgba.Bounds()
	pic, pix := newPicture(b.Dx(), b.Dy())
	if pic == nil {
		return nil
	}
	for y := 0; y < b.Dy(); y++ {
		src := rgba.Pix[y*rgba.Stride : y*rgba.Stride+b.Dx()*4]
		dst := pix[y*b.Dx()*4 : (y+1)*b.Dx()*4]
		for i := 0; i < len(src); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 0xFF
		}
	}
	return pic
}

func (a *App) freePicture() {
	if a.pic != nil {
		a.pic.free()
	}
	a.pic, a.picOf = nil, nil
}

// picture returns the screenshot of a step as it is shown, with what is
// masked in black, or nil without one. It is kept until the step or what
// is masked changes: who changes that frees it.
func (a *App) picture(s *steps.Step) *picture {
	if s.Image == nil {
		a.freePicture()
		return nil
	}
	if a.pic == nil || a.picOf != &s.Image[0] {
		a.freePicture()
		restore := waitCursor()
		a.pic = pictureOf(s.Picture())
		restore()
		if a.pic != nil {
			a.picOf = &s.Image[0]
		}
	}
	return a.pic
}

// fit makes w by h smaller, when needed, to fit in maxW by maxH.
func fit(w, h, maxW, maxH int) (int, int) {
	if w <= 0 || h <= 0 || maxW <= 0 || maxH <= 0 {
		return 0, 0
	}
	if w <= maxW && h <= maxH {
		return w, h
	}
	if w*maxH > h*maxW { // the width is what does not fit
		return maxW, max(1, (h*maxW+w/2)/w)
	}
	return max(1, (w*maxH+h/2)/h), maxH
}

// redraw has the view drawn again.
func (a *App) redraw() {
	a.drawn = false
	if h := a.wnd.Hwnd(); h != 0 {
		h.InvalidateRect(nil, false)
	}
}

// invalidateBar has the bar painted again.
func (a *App) invalidateBar() {
	h := a.wnd.Hwnd()
	if h == 0 {
		return
	}
	rc, _ := h.GetClientRect()
	rc.Bottom = a.menuLine() + a.barHeight()
	h.InvalidateRect(&rc, false)
}

func (a *App) paint() {
	var ps win.PAINTSTRUCT
	hdc, err := a.wnd.Hwnd().BeginPaint(&ps)
	if err != nil {
		return
	}
	defer a.wnd.Hwnd().EndPaint(&ps)
	a.paintBar(uintptr(hdc))
	if a.compact {
		return
	}
	body := a.bodyRect()
	rc := a.viewRect()
	if rc.Left > 0 { // the line between the list and the view
		line := win.RECT{Left: rc.Left - 1, Top: body.Top, Right: rc.Left, Bottom: body.Bottom}
		fillRect(uintptr(hdc), &line, colors.barLine)
	}
	w, h := rc.Right-rc.Left, rc.Bottom-rc.Top
	if w <= 0 || h <= 0 {
		return
	}
	if a.memDC == 0 {
		a.memDC, _ = hdc.CreateCompatibleDC()
	}
	if a.memBmp == 0 || a.memW != w || a.memH != h {
		if a.memBmp != 0 {
			a.memDC.SelectObjectBmp(a.oldBmp)
			a.memBmp.DeleteObject()
		}
		a.memBmp, _ = hdc.CreateCompatibleBitmap(int(w), int(h))
		a.oldBmp, _ = a.memDC.SelectObjectBmp(a.memBmp)
		a.memW, a.memH, a.drawn = w, h, false
	}
	if !a.drawn {
		a.draw(w, h)
		a.drawn = true
	}
	hdc.BitBlt(win.POINT{X: rc.Left, Y: rc.Top}, win.SIZE{Cx: w, Cy: h}, a.memDC, win.POINT{}, co.ROP_SRCCOPY)
	a.paintBox(uintptr(hdc))
}

// paintBar paints the bar behind the buttons and, while recording, how
// long the recording is and how many steps it has.
func (a *App) paintBar(hdc uintptr) {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	top := a.menuLine()
	if top > 0 { // the line between the menu bar and the bar
		line := win.RECT{Right: rc.Right, Bottom: top}
		fillRect(hdc, &line, colors.barLine)
	}
	bar := win.RECT{Top: top, Right: rc.Right, Bottom: top + a.barHeight()}
	if a.compact {
		bar.Bottom = max(bar.Bottom, rc.Bottom)
	} else {
		bar.Bottom-- // the line under the bar
		line := win.RECT{Top: bar.Bottom, Right: rc.Right, Bottom: bar.Bottom + 1}
		fillRect(hdc, &line, colors.barLine)
	}
	fillRect(hdc, &bar, colors.bar)
	if a.state == stopped || a.rec == nil {
		return
	}
	// A red dot while recording, a grey one while paused.
	d := a.px(10)
	x, y := a.textLeft, top+(a.barHeight()-d)/2
	dot := uint32(0x002B2BE0) // #E02B2B
	text := "Recording"
	if a.state == paused {
		dot, text = colors.textDisabled, "Paused"
	}
	oldBrush, _, _ := procSelectObject.Call(hdc, solidBrush(dot))
	nullPen, _, _ := procGetStockObject.Call(8) // NULL_PEN
	oldPen, _, _ := procSelectObject.Call(hdc, nullPen)
	procEllipse.Call(hdc, uintptr(x), uintptr(y), uintptr(x+d+1), uintptr(y+d+1))
	procSelectObject.Call(hdc, oldPen)
	procSelectObject.Call(hdc, oldBrush)

	elapsed := int(time.Since(a.rec.Started()).Seconds())
	n := a.count()
	text += fmt.Sprintf("  %d:%02d  ·  %d steps", elapsed/60, elapsed%60, n)
	if n == 1 {
		text = text[:len(text)-1]
	}
	old, _, _ := procSelectObject.Call(hdc, a.font)
	procSetBkMode.Call(hdc, 1) // TRANSPARENT
	procSetTextColor.Call(hdc, uintptr(colors.text))
	line := win.RECT{Left: x + d + a.px(8), Top: bar.Top, Right: rc.Right - a.px(8), Bottom: bar.Bottom}
	drawText(hdc, text, &line, dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllipse)
	procSelectObject.Call(hdc, old)
}

// draw draws the view of w by h: the description of the selected step
// with its screenshot under it, as large as fits, or else what to do.
func (a *App) draw(w, h int32) {
	hdc := uintptr(a.memDC)
	view := win.RECT{Right: w, Bottom: h}
	fillRect(hdc, &view, colors.window)
	a.rough, a.shot = false, win.RECT{}
	old, _, _ := procSelectObject.Call(hdc, a.font)
	defer procSelectObject.Call(hdc, old)
	procSetBkMode.Call(hdc, 1) // TRANSPARENT
	m := a.px(16)
	rc := win.RECT{Left: m, Top: m, Right: max(m, w-m), Bottom: h}

	s, ok := a.step(a.shown)
	if !ok {
		// Nothing to show: the hint, in the middle.
		text := hint
		if a.count() > 0 {
			text = "Select a step."
		}
		procSetTextColor.Call(hdc, uintptr(colors.textDisabled))
		measure := rc
		height := drawText(hdc, text, &measure, dtCenter|dtWordBreak|dtNoPrefix|dtCalcRect)
		rc.Top = max(0, (h-height)/2)
		drawText(hdc, text, &rc, dtCenter|dtWordBreak|dtNoPrefix)
		return
	}

	procSetTextColor.Call(hdc, uintptr(colors.textDisabled))
	head := fmt.Sprintf("Step %d of %d  ·  %s  ·  %s s in the video", a.shown+1, a.count(), steps.Clock(s.At), seconds(a.rec.Shown(a.shown)))
	rc.Top += drawText(hdc, head, &rc, dtSingleLine|dtNoPrefix|dtEndEllipse) + a.px(4)
	procSetTextColor.Call(hdc, uintptr(colors.text))
	measure := rc
	height := min(drawText(hdc, s.Text, &measure, dtWordBreak|dtNoPrefix|dtCalcRect), h/3)
	rc.Bottom = rc.Top + height
	drawText(hdc, s.Text, &rc, dtWordBreak|dtNoPrefix|dtEndEllipse)
	top := rc.Bottom + a.px(12)

	pic := a.picture(&s)
	if pic == nil {
		note := s.Note
		if s.Pending {
			note = "The screenshot is being made..."
		}
		procSetTextColor.Call(hdc, uintptr(colors.textDisabled))
		rc = win.RECT{Left: m, Top: top, Right: max(m, w-m), Bottom: h}
		drawText(hdc, note, &rc, dtWordBreak|dtNoPrefix)
		return
	}
	availW, availH := int(w-2*m-2), int(h-top-m-2)
	fw, fh := fit(pic.w, pic.h, availW, availH)
	if fw <= 0 || fh <= 0 {
		return
	}
	// A line around the screenshot: its edge is often the colour of the
	// window.
	frame := win.RECT{Left: m, Top: top, Right: m + int32(fw) + 2, Bottom: top + int32(fh) + 2}
	fillRect(hdc, &frame, colors.barLine)
	// Halftone is the mode that makes a picture smaller well, by taking the
	// average of the pixels. It is too slow to keep up with a window that
	// is dragged to another size, so then pixels are skipped instead.
	mode := co.STRETCH_HALFTONE
	if a.sizing && fw != pic.w {
		mode, a.rough = co.STRETCH_COLORONCOLOR, true
	}
	a.memDC.SetStretchBltMode(mode)
	a.memDC.SetBrushOrgEx(win.POINT{}) // as halftone asks
	a.memDC.StretchBlt(win.POINT{X: m + 1, Y: top + 1}, win.SIZE{Cx: int32(fw), Cy: int32(fh)},
		pic.dc, win.POINT{}, win.SIZE{Cx: int32(pic.w), Cy: int32(pic.h)}, co.ROP_SRCCOPY)
	a.shot = win.RECT{Left: m + 1, Top: top + 1, Right: m + 1 + int32(fw), Bottom: top + 1 + int32(fh)}
}
