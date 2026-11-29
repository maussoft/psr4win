//go:build windows

package ui

// Masking boxes are drawn on the screenshot with the mouse: press the left
// button on the screenshot, drag and let go. What is in the box is black
// from then on, in the window and in the file, on this step and on all
// steps after it: see steps.Box.
//
// A click on a box selects it. Del takes the selected box off this step
// and the steps after it, and a right click on a box offers that too, and
// to go to the first step that has the box. Esc or the right button gives
// up a box that is being drawn, and Undo takes back whatever was done.

import (
	"image"

	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const (
	htClient = 1
	vkEscape = 0x1B
	// boxLine is the colour of the line around a box that is being drawn
	// or that is selected: black on a dark screenshot would not be seen.
	// It is #0078D7.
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

// placed returns the boxes on the screenshot that is shown.
func (a *App) placed() []steps.Placed {
	if a.rec == nil || !a.canBox() {
		return nil
	}
	return a.rec.BoxesAt(a.shown)
}

// boxAt returns the box at a place in the window, 0 for none. Of boxes
// that are over each other it is the one that was drawn last.
func (a *App) boxAt(pt win.POINT) int {
	shot := a.shotRect()
	fw, fh := int(shot.Right-shot.Left), int(shot.Bottom-shot.Top)
	if !inRect(shot, pt) || a.pic == nil || fw <= 0 || fh <= 0 {
		return 0
	}
	at := image.Pt(int(pt.X-shot.Left)*a.pic.w/fw, int(pt.Y-shot.Top)*a.pic.h/fh)
	boxes := a.placed()
	for k := len(boxes) - 1; k >= 0; k-- {
		if at.In(boxes[k].Rect) {
			return boxes[k].ID
		}
	}
	return 0
}

// boxRect returns where a box is in the window.
func (a *App) boxRect(id int) (win.RECT, bool) {
	shot := a.shotRect()
	fw, fh := int(shot.Right-shot.Left), int(shot.Bottom-shot.Top)
	if id == 0 || a.pic == nil || fw <= 0 || fh <= 0 {
		return win.RECT{}, false
	}
	w, h := a.pic.w, a.pic.h
	for _, p := range a.placed() {
		if p.ID == id {
			return win.RECT{
				Left: shot.Left + int32(p.Rect.Min.X*fw/w), Top: shot.Top + int32(p.Rect.Min.Y*fh/h),
				Right:  shot.Left + int32((p.Rect.Max.X*fw+w-1)/w),
				Bottom: shot.Top + int32((p.Rect.Max.Y*fh+h-1)/h)}, true
		}
	}
	return win.RECT{}, false
}

// invalidateShot has the screenshot painted again, with what is drawn over
// it.
func (a *App) invalidateShot() {
	rc := a.shotRect()
	rc.Left, rc.Top, rc.Right, rc.Bottom = rc.Left-2, rc.Top-2, rc.Right+2, rc.Bottom+2
	if h := a.wnd.Hwnd(); h != 0 {
		h.InvalidateRect(&rc, false)
	}
}

// selectBox selects a box on the screenshot that is shown, or none with 0.
func (a *App) selectBox(id int) {
	if a.selBox != id {
		a.selBox = id
		a.invalidateShot()
	}
}

func (a *App) boxEvents() {
	on := a.wnd.On()
	on.WmLButtonDown(func(p ui.WmMouse) {
		pt := mousePos(p.Raw.LParam)
		a.skipMenu = false
		if a.canBox() && inRect(a.shotRect(), pt) {
			a.boxing, a.boxFrom, a.boxTo = true, pt, pt
			a.wnd.Hwnd().SetCapture()
		} else {
			a.selectBox(0)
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
			a.skipMenu = true
		}
	})
	// Another window took the mouse: the box is given up.
	on.WmCaptureChanged(func(_ ui.WmCaptureChanged) {
		if a.boxing {
			a.endBox(false)
		}
	})
	// A cross on a screenshot that a box can be drawn on, and the arrow
	// on a box, which a click selects.
	on.Wm(co.WM_SETCURSOR, func(p ui.Wm) uintptr {
		h := a.wnd.Hwnd()
		if win.HWND(p.WParam) == h && uint16(p.LParam) == htClient && a.canBox() {
			if pt, err := win.GetCursorPos(); err == nil && h.ScreenToClientPt(&pt) == nil &&
				inRect(a.shotRect(), pt) && (a.boxing || a.boxAt(pt) == 0) {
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

// endBox ends the drawing of a box. With keep the box goes on the
// screenshot, and is selected. A box that is no more than a click is a
// click: it selects the box that it is on, or none.
func (a *App) endBox(keep bool) {
	band, shot := a.band(), a.shotRect()
	a.invalidateBand()
	a.boxing = false
	win.ReleaseCapture()
	fw, fh := int(shot.Right-shot.Left), int(shot.Bottom-shot.Top)
	if !keep || a.pic == nil || fw <= 0 || fh <= 0 {
		return
	}
	if band.Right-band.Left < a.px(3) || band.Bottom-band.Top < a.px(3) {
		a.selectBox(a.boxAt(a.boxFrom))
		return
	}
	// From the window to the pixels of the screenshot, which is drawn
	// smaller when it does not fit: outwards, so the box covers all that
	// it covered in the window.
	w, h := a.pic.w, a.pic.h
	box := image.Rect(
		int(band.Left-shot.Left)*w/fw, int(band.Top-shot.Top)*h/fh,
		(int(band.Right-shot.Left)*w+fw-1)/fw, (int(band.Bottom-shot.Top)*h+fh-1)/fh)
	if id := a.rec.AddBox(a.shown, box); id != 0 {
		a.selBox = id
		a.edited(a.shown)
	}
}

// removeBox takes the selected box off the screenshot that is shown and
// off those of all steps after it. The steps before keep it.
func (a *App) removeBox() {
	if a.state != stopped || a.rec == nil || a.selBox == 0 {
		return
	}
	if a.rec.RemoveBox(a.selBox, a.shown) {
		a.selBox = 0
		a.edited(a.shown)
	}
}

// firstOfBox goes to the first step that has the selected box, with the
// box still selected: where it was drawn, unless that step is gone.
func (a *App) firstOfBox() {
	if a.state != stopped || a.rec == nil || a.selBox == 0 {
		return
	}
	if first, ok := a.rec.FirstStep(a.selBox); ok && first != a.shown {
		box := a.selBox
		a.selectStep(first)
		a.selectBox(box)
	}
}

// boxMenu shows the menu of the masking box at a place on the screen that
// was right-clicked.
func (a *App) boxMenu(at win.POINT) {
	if a.skipMenu || a.state != stopped {
		a.skipMenu = false
		return
	}
	pt := at
	if a.wnd.Hwnd().ScreenToClientPt(&pt) != nil {
		return
	}
	id := a.boxAt(pt)
	if id == 0 {
		return
	}
	a.selectBox(id)
	menu, err := win.CreatePopupMenu()
	if err != nil {
		return
	}
	defer menu.DestroyMenu()
	item := func(cmd uint16, text string) {
		flags := uintptr(mfString)
		if !a.allowed(cmd) {
			flags |= mfGrayed
		}
		appendMenu(menu, flags, uintptr(cmd), text)
	}
	item(cmdBoxRemove, "&Remove Masking Box\tDel")
	item(cmdBoxFirst, "&Jump to First Occurrence")
	cmd, _ := menu.TrackPopupMenu(co.TPM_RIGHTBUTTON|co.TPM_RETURNCMD, int(at.X), int(at.Y), a.wnd.Hwnd())
	switch uint16(cmd) {
	case cmdBoxRemove:
		a.removeBox()
	case cmdBoxFirst:
		a.firstOfBox()
	}
}

// frame draws a line of two pixels along the inside of a rectangle.
func frame(hdc uintptr, rc win.RECT, color uint32) {
	const t = 2
	for _, side := range []win.RECT{
		{Left: rc.Left, Top: rc.Top, Right: rc.Right, Bottom: rc.Top + t},
		{Left: rc.Left, Top: rc.Bottom - t, Right: rc.Right, Bottom: rc.Bottom},
		{Left: rc.Left, Top: rc.Top, Right: rc.Left + t, Bottom: rc.Bottom},
		{Left: rc.Right - t, Top: rc.Top, Right: rc.Right, Bottom: rc.Bottom},
	} {
		if side.Right > side.Left && side.Bottom > side.Top {
			fillRect(hdc, &side, color)
		}
	}
}

// paintBox paints what is drawn over the screenshot: a line around the box
// that is selected, and the box that is being drawn, black as it will be,
// with a line around it.
func (a *App) paintBox(hdc uintptr) {
	if rc, ok := a.boxRect(a.selBox); ok {
		// Around the box, so the line shows on a box at the edge too.
		rc.Left, rc.Top, rc.Right, rc.Bottom = rc.Left-1, rc.Top-1, rc.Right+1, rc.Bottom+1
		frame(hdc, rc, boxLine)
	}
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
