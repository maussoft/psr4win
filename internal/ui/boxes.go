//go:build windows

package ui

// Masking boxes are drawn on the screenshot with the mouse: press the left
// button on the screenshot, drag and let go. What is in the box is black
// from then on, in the window and in the file. Esc or the right button
// gives up a box that is being drawn, and Undo takes one off again.

import (
	"image"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const (
	htClient = 1
	vkEscape = 0x1B
	// boxLine is the colour of the line around a box while it is drawn:
	// black on a dark screenshot would not be seen. It is #0078D7.
	boxLine = 0x00D77800
)

// mousePos is the place of the mouse in a mouse message. It can be left of
// the window or above it while the mouse is captured.
func mousePos(l win.LPARAM) win.POINT {
	return win.POINT{X: int32(int16(uint16(l))), Y: int32(int16(uint16(l >> 16)))}
}

func keyDown(vk uintptr) bool {
	state, _, _ := procGetAsyncKeyState.Call(vk)
	return state&0x8000 != 0
}

// shotRect is where the screenshot is in the window, empty without one.
func (a *App) shotRect() win.RECT {
	if a.compact || !a.drawn || a.shot.Right <= a.shot.Left || a.shot.Bottom <= a.shot.Top {
		return win.RECT{}
	}
	view := a.viewRect()
	return win.RECT{Left: view.Left + a.shot.Left, Top: view.Top + a.shot.Top,
		Right: view.Left + a.shot.Right, Bottom: view.Top + a.shot.Bottom}
}

// canBox tells that boxes can be drawn on the screenshot that is shown:
// there is one, and nothing is being recorded.
func (a *App) canBox() bool {
	s, ok := a.step(a.shown)
	return ok && a.state == stopped && a.pic != nil && s.Image != nil
}

func (a *App) boxEvents() {
	on := a.wnd.On()
	on.WmLButtonDown(func(p ui.WmMouse) {
		if pt := mousePos(p.Raw.LParam); a.canBox() && inRect(a.shotRect(), pt) {
			a.boxing, a.boxFrom, a.boxTo = true, pt, pt
			a.wnd.Hwnd().SetCapture()
		}
	})
	on.WmMouseMove(func(p ui.WmMouse) {
		switch {
		case !a.boxing:
		case keyDown(vkEscape):
			a.endBox(false)
		default:
			a.moveBox(mousePos(p.Raw.LParam))
		}
	})
	on.WmLButtonUp(func(p ui.WmMouse) {
		if a.boxing {
			a.moveBox(mousePos(p.Raw.LParam))
			a.endBox(!keyDown(vkEscape))
		}
	})
	on.WmRButtonDown(func(_ ui.WmMouse) {
		if a.boxing {
			a.endBox(false)
		}
	})
	// Another window took the mouse: the box is given up.
	on.WmCaptureChanged(func(_ ui.WmCaptureChanged) {
		if a.boxing {
			a.endBox(false)
		}
	})
	// A cross on a screenshot that a box can be drawn on.
	on.Wm(co.WM_SETCURSOR, func(p ui.Wm) uintptr {
		h := a.wnd.Hwnd()
		if win.HWND(p.WParam) == h && uint16(p.LParam) == htClient && a.canBox() {
			if pt, err := win.GetCursorPos(); err == nil && h.ScreenToClientPt(&pt) == nil && inRect(a.shotRect(), pt) {
				procSetCursor.Call(loadCursor(idcCross))
				return 1
			}
		}
		return h.DefWindowProc(p.Msg, p.WParam, p.LParam)
	})
}

// band is the box that is being drawn, in the window.
func (a *App) band() win.RECT {
	return win.RECT{Left: min(a.boxFrom.X, a.boxTo.X), Top: min(a.boxFrom.Y, a.boxTo.Y),
		Right: max(a.boxFrom.X, a.boxTo.X), Bottom: max(a.boxFrom.Y, a.boxTo.Y)}
}

// invalidateBand has the box that is being drawn painted again, with a
// little around it.
func (a *App) invalidateBand() {
	rc := a.band()
	rc.Left, rc.Top, rc.Right, rc.Bottom = rc.Left-2, rc.Top-2, rc.Right+2, rc.Bottom+2
	a.wnd.Hwnd().InvalidateRect(&rc, false)
}

// moveBox takes the corner of the box that is being drawn to where the
// mouse is, or as near as the screenshot goes.
func (a *App) moveBox(pt win.POINT) {
	shot := a.shotRect()
	pt.X = max(shot.Left, min(pt.X, shot.Right))
	pt.Y = max(shot.Top, min(pt.Y, shot.Bottom))
	if pt == a.boxTo {
		return
	}
	a.invalidateBand()
	a.boxTo = pt
	a.invalidateBand()
}

// endBox ends the drawing of a box. With keep, and when it is more than a
// click, the box goes on the screenshot.
func (a *App) endBox(keep bool) {
	band, shot := a.band(), a.shotRect()
	a.invalidateBand()
	a.boxing = false
	win.ReleaseCapture()
	fw, fh := int(shot.Right-shot.Left), int(shot.Bottom-shot.Top)
	if !keep || a.pic == nil || fw <= 0 || fh <= 0 || band.Right-band.Left < a.px(3) || band.Bottom-band.Top < a.px(3) {
		return
	}
	// From the window to the pixels of the screenshot, which is drawn
	// smaller when it does not fit: outwards, so the box covers all that
	// it covered in the window.
	w, h := a.pic.w, a.pic.h
	box := image.Rect(
		int(band.Left-shot.Left)*w/fw, int(band.Top-shot.Top)*h/fh,
		(int(band.Right-shot.Left)*w+fw-1)/fw, (int(band.Bottom-shot.Top)*h+fh-1)/fh)
	if a.rec.AddBox(a.shown, box) {
		a.edited(a.shown)
	}
}

// paintBox paints the box that is being drawn: black, as it will be, with a
// line around it.
func (a *App) paintBox(hdc uintptr) {
	if !a.boxing {
		return
	}
	rc := a.band()
	if rc.Right <= rc.Left || rc.Bottom <= rc.Top {
		return
	}
	fillRect(hdc, &rc, boxLine)
	if rc.Right-rc.Left > 2 && rc.Bottom-rc.Top > 2 {
		inner := win.RECT{Left: rc.Left + 1, Top: rc.Top + 1, Right: rc.Right - 1, Bottom: rc.Bottom - 1}
		fillRect(hdc, &inner, 0)
	}
}
