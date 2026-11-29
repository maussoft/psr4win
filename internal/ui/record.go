//go:build windows

package ui

import (
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/recorder"
	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// ---- recording ----

// record is the first button: it starts a recording, pauses it or goes on
// with it.
func (a *App) record() {
	switch a.state {
	case stopped:
		a.start()
		return
	case recording:
		a.recorder.Pause(true)
		a.state = paused
	case paused:
		a.recorder.Pause(false)
		a.state = recording
	}
	a.update()
}

// start begins a new recording. The window becomes the bar first, so it is
// out of the way and out of the screenshots when the first click comes.
func (a *App) start() {
	if a.state != stopped || !a.confirmExport() {
		return
	}
	a.clear()
	a.rec = steps.New(systemName(), appName+" "+a.version)
	a.recorder = recorder.New(a.rec, recorder.Options{
		Area: a.cfg.Area, Format: a.cfg.Format, Text: a.cfg.Typed,
		Changed: a.changed, Log: a.logf,
	})
	a.setCompact(true)
	if err := a.recorder.Start(); err != nil {
		a.recorder, a.rec = nil, nil
		a.setCompact(false)
		a.update()
		a.wnd.Hwnd().MessageBox("Cannot record.\n\n"+err.Error(), appName, co.MB_ICONEXCLAMATION)
		return
	}
	a.state = recording
	a.wnd.Hwnd().SetTimer(timerClock, 500)
	a.update()
}

// stop ends the recording and shows its steps.
func (a *App) stop() {
	if a.state == stopped {
		return
	}
	h := a.wnd.Hwnd()
	h.KillTimer(timerClock)
	restore := waitCursor()
	a.recorder.Stop()
	a.state = stopped
	a.message = "Making the screenshots..."
	a.setCompact(false)
	a.update()
	h.UpdateWindow()
	a.recorder.Wait() // the last screenshots
	a.recorder = nil
	restore()

	a.message = ""
	a.dirty = a.count() > 0
	a.stepsChanged()
	a.layout()
	if a.count() > 0 {
		a.selectStep(0)
		a.list.Focus()
	}
	a.update()
	h.SetForegroundWindow()
	if a.opts.Output != "" && a.count() > 0 {
		// Started with a file to save in: save and leave, as psr.exe did.
		if a.write(a.opts.Output, false) {
			h.PostMessage(co.WM_CLOSE, 0, 0)
		}
	}
}

// changed is called by the recorder, on its threads, when a step was added
// or changed. One message at a time is on its way to the window.
func (a *App) changed() {
	if a.posted.CompareAndSwap(false, true) {
		a.wnd.Hwnd().PostMessage(wmChanged, 0, 0)
	}
}

// stepsChanged shows the steps as they are now.
func (a *App) stepsChanged() {
	if a.compact {
		a.invalidateBar()
		return
	}
	h := a.list.Hwnd()
	n := a.count()
	if cur, _ := h.SendMessage(co.LVM_GETITEMCOUNT, 0, 0); int(cur) != n {
		h.SendMessage(co.LVM_SETITEMCOUNT, win.WPARAM(n), 2) // LVSICF_NOSCROLL
	}
	h.InvalidateRect(nil, false)
	if s, ok := a.step(a.shown); !ok || s.Image == nil || &s.Image[0] != a.picOf {
		a.freePicture()
		a.redraw()
	}
	a.update()
}

// newRecording throws the steps away.
func (a *App) newRecording() {
	if a.state != stopped || !a.confirmExport() {
		return
	}
	a.clear()
	a.stepsChanged()
	a.layout()
	a.btnRecord.Focus()
}

// clear removes the recording.
func (a *App) clear() {
	a.rec, a.path, a.dirty, a.message, a.shown = nil, "", false, "", -1
	a.freePicture()
	if a.list.Hwnd() != 0 {
		a.list.Hwnd().SendMessage(co.LVM_SETITEMCOUNT, 0, 0)
	}
}

// ---- the bar while recording ----

const (
	hwndTopmost   = win.HWND(^uintptr(0)) // -1
	hwndNoTopmost = win.HWND(^uintptr(1)) // -2
)

// setCompact makes the window the bar alone, on top of all other windows,
// or the whole window again.
func (a *App) setCompact(on bool) {
	if on == a.compact {
		return
	}
	h := a.wnd.Hwnd()
	const resizable = uintptr(co.WS_THICKFRAME | co.WS_MAXIMIZEBOX)
	style, _ := h.GetWindowLongPtr(co.GWLP_STYLE)
	if on {
		a.normal, _ = h.GetWindowPlacement()
		if a.normal.ShowCmd != co.SW_SHOWMAXIMIZED {
			a.normal.ShowCmd = co.SW_SHOWNORMAL
		}
		a.saveSettings() // the place of the whole window, while it is known
		a.compact = true
		if h.IsZoomed() || h.IsIconic() {
			h.ShowWindow(co.SW_RESTORE)
		}
		show(a.list.Hwnd(), false)
		show(a.sb.Hwnd(), false)
		h.SetMenu(0)
		h.SetWindowLongPtr(co.GWLP_STYLE, style&^resizable)
		a.fitBar(true)
		// Not in the screenshots (Windows 10 2004 and later; before that
		// the bar is in them).
		procSetWindowDisplayAffinity.Call(uintptr(h), 0x11) // WDA_EXCLUDEFROMCAPTURE
		return
	}
	if rc, err := h.GetWindowRect(); err == nil && !h.IsIconic() {
		a.cfg.BarX, a.cfg.BarY, a.cfg.BarPlaced = int(rc.Left), int(rc.Top), true
	}
	a.compact = false
	procSetWindowDisplayAffinity.Call(uintptr(h), 0)
	h.SetWindowLongPtr(co.GWLP_STYLE, style|resizable)
	h.SetMenu(a.menu)
	show(a.sb.Hwnd(), true)
	h.SetWindowPos(hwndNoTopmost, win.POINT{}, win.SIZE{}, co.SWP_NOMOVE|co.SWP_NOSIZE|co.SWP_NOACTIVATE|co.SWP_FRAMECHANGED)
	a.normal.SetLength()
	h.SetWindowPlacement(&a.normal)
	a.applyTheme()
	a.layout()
}

// fitBar gives the window the size of the bar. With place it also goes
// where the bar was the last time, or to the top of the screen.
func (a *App) fitBar(place bool) {
	h := a.wnd.Hwnd()
	// The frame as it is now, without the menu.
	h.SetWindowPos(0, win.POINT{}, win.SIZE{}, co.SWP_NOMOVE|co.SWP_NOSIZE|co.SWP_NOZORDER|co.SWP_NOACTIVATE|co.SWP_FRAMECHANGED)
	wr, _ := h.GetWindowRect()
	cr, _ := h.GetClientRect()
	w := a.barWidth() + (wr.Right - wr.Left) - cr.Right
	ht := a.barHeight() + (wr.Bottom - wr.Top) - cr.Bottom
	flags := co.SWP_NOACTIVATE
	pos := win.POINT{X: wr.Left, Y: wr.Top}
	if place {
		work := workArea(wr)
		pos = win.POINT{X: work.Left + (work.Right-work.Left-w)/2, Y: work.Top + a.px(8)}
		if a.cfg.BarPlaced {
			pos = win.POINT{X: int32(a.cfg.BarX), Y: int32(a.cfg.BarY)}
		}
	}
	h.SetWindowPos(hwndTopmost, pos, win.SIZE{Cx: w, Cy: ht}, flags)
	keepOnScreen(h)
	a.layout()
}

// ---- comments ----

// comment adds a step with a comment: the user marks what it is about on
// the screen as it is now, and writes the comment.
func (a *App) comment() {
	if a.state == stopped {
		return
	}
	was := a.state
	a.recorder.Pause(true)
	a.state = paused
	a.update()
	frame := recorder.Screen()
	if mark, ok := a.selectArea(frame); ok {
		if text, ok := a.askText("Add Comment", "&Comment:", ""); ok && strings.TrimSpace(text) != "" {
			a.recorder.Comment(text, frame, mark, int(a.px(3)))
		}
	}
	if was == recording {
		a.recorder.Pause(false)
	}
	a.state = was
	a.update()
}

// ---- the list of steps ----

func (a *App) listEvents() {
	on := a.list.On()
	// The list holds no texts of its own: it asks for the text of a row
	// when it draws one.
	on.LvnGetDispInfo(func(p *win.NMLVDISPINFO) {
		if p.Item.Mask&co.LVIF_TEXT == 0 {
			return
		}
		buf := p.Item.PszText()
		if len(buf) == 0 {
			return
		}
		var text []uint16
		if s, ok := a.step(int(p.Item.IItem)); ok {
			text, _ = syscall.UTF16FromString(fmt.Sprintf("%d. %s", p.Item.IItem+1, s.Text))
		}
		n := copy(buf[:len(buf)-1], text)
		if n > 0 && text[n-1] == 0 {
			n--
		}
		buf[n] = 0
	})
	on.LvnItemChanged(func(p *win.NMLISTVIEW) {
		if p.UChanged&co.LVIF_STATE != 0 && p.UNewState&co.LVIS_SELECTED != 0 && p.UOldState&co.LVIS_SELECTED == 0 {
			a.showStep(int(p.IItem))
		}
	})
	on.NmDblClk(func(_ *win.NMITEMACTIVATE) { a.editStep() })
	on.LvnKeyDown(func(p *win.NMLVKEYDOWN) {
		if p.WVKey == co.VK_RETURN {
			a.editStep()
		}
	})
	// A right click on a step, or Shift+F10 or the menu key in the list.
	// And a right click on a masking box in the screenshot.
	a.wnd.On().WmContextMenu(func(p ui.WmContextMenu) {
		l := uintptr(p.Raw.LParam)
		at := win.POINT{X: int32(int16(l)), Y: int32(int16(l >> 16))}
		switch p.RightClickedWindow() {
		case a.list.Hwnd():
			a.stepMenu(at)
		case a.wnd.Hwnd():
			a.boxMenu(at)
		}
	})
	// A click in the list is about the steps again, not about a box.
	on.NmClick(func(_ *win.NMITEMACTIVATE) { a.selectBox(0) })
}

// stepMenu shows the menu of a step: of the one at a place on the screen
// that was right-clicked, or of the selected one when the menu is asked for
// with the keyboard, which is at -1,-1.
func (a *App) stepMenu(at win.POINT) {
	if a.state != stopped {
		return
	}
	a.selectBox(0)
	h := a.list.Hwnd()
	i := a.selected()
	if at.X == -1 && at.Y == -1 {
		if i < 0 {
			return
		}
		var rc win.RECT // LVIR_BOUNDS
		send(h, co.LVM_GETITEMRECT, uintptr(i), uintptr(unsafe.Pointer(&rc)))
		at = win.POINT{X: rc.Left + a.px(24), Y: rc.Bottom}
		h.ClientToScreenPt(&at)
	} else {
		// The step under the pointer is what the list answers, not what it
		// writes in hit: a wrong 0 there would pick the first step.
		hit := win.LVHITTESTINFO{Pt: at, IItem: -1}
		h.ScreenToClientPt(&hit.Pt)
		under := int(int32(send(h, co.LVM_HITTEST, 0, uintptr(unsafe.Pointer(&hit)))))
		if under < 0 || under >= a.count() {
			return // below the last step
		}
		if i = under; i != a.selected() {
			a.selectStep(i)
		}
	}
	menu, err := win.CreatePopupMenu()
	if err != nil {
		return
	}
	defer menu.DestroyMenu()
	item := func(id uint16, text string) {
		flags := uintptr(mfString)
		if !a.allowed(id) {
			flags |= mfGrayed
		}
		appendMenu(menu, flags, uintptr(id), text)
	}
	item(cmdEdit, "&Edit Description...\tF2")
	item(cmdTime, "Edit &Time...\tF3")
	item(cmdUnbox, "Remove &All Masking Boxes")
	appendMenu(menu, mfSeparator, 0, "")
	item(cmdDelete, "&Delete Step\tDel")
	id, _ := menu.TrackPopupMenu(co.TPM_RIGHTBUTTON|co.TPM_RETURNCMD, int(at.X), int(at.Y), a.wnd.Hwnd())
	switch uint16(id) {
	case cmdEdit:
		a.editStep()
	case cmdUnbox:
		a.clearBoxes()
	case cmdDelete:
		a.deleteStep()
	}
}

// step returns step i of the recording.
func (a *App) step(i int) (steps.Step, bool) {
	if a.rec == nil {
		return steps.Step{}, false
	}
	return a.rec.Step(i)
}

// selected returns the step that is selected in the list, or -1.
func (a *App) selected() int {
	if a.count() == 0 {
		return -1
	}
	i, _ := a.list.Hwnd().SendMessage(co.LVM_GETNEXTITEM, ^win.WPARAM(0), win.LPARAM(co.LVNI_SELECTED))
	return int(int32(i))
}

// selectStep selects a step in the list, which shows it.
func (a *App) selectStep(i int) {
	if i < 0 || i >= a.count() {
		return
	}
	h := a.list.Hwnd()
	item := win.LVITEM{State: co.LVIS_SELECTED | co.LVIS_FOCUSED, StateMask: co.LVIS_SELECTED | co.LVIS_FOCUSED}
	send(h, co.LVM_SETITEMSTATE, uintptr(i), uintptr(unsafe.Pointer(&item)))
	h.SendMessage(co.LVM_ENSUREVISIBLE, win.WPARAM(i), 0)
	a.showStep(i)
}

// showStep shows the screenshot of a step.
func (a *App) showStep(i int) {
	if i == a.shown && a.pic != nil {
		return
	}
	if i != a.shown {
		a.selBox = 0 // a box is selected on one step
	}
	a.shown = i
	a.freePicture()
	a.redraw()
	a.update()
}

// editStep lets the user write the description of the selected step.
func (a *App) editStep() {
	i := a.selected()
	s, ok := a.step(i)
	if !ok || a.state != stopped {
		return
	}
	text, ok := a.askText("Edit Description", fmt.Sprintf("&Description of step %d:", i+1), s.Text)
	a.list.Focus()
	if text = strings.TrimSpace(text); ok && text != "" && a.rec.SetText(i, text) {
		a.edited(i)
	}
}

// seconds writes a time as a number of seconds, like 1.5.
func seconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64)
}

// editTime lets the user set how long the selected step is shown in the
// video, in seconds. Until then it is as long as the step took.
func (a *App) editTime() {
	i := a.selected()
	if _, ok := a.step(i); !ok || a.state != stopped {
		return
	}
	var d time.Duration
	_, ok := a.askLine("Edit Time", fmt.Sprintf("&Seconds that step %d is shown in the video:", i+1), seconds(a.rec.Shown(i)),
		func(text string) string {
			// A comma is a decimal point to many.
			n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(text), ",", "."), 64)
			d = time.Duration(n * float64(time.Second))
			if err != nil || n != n || d < steps.MinShown || d > steps.MaxShown {
				return "Enter a number of seconds between " + seconds(steps.MinShown) + " and " + seconds(steps.MaxShown) + "."
			}
			return ""
		})
	a.list.Focus()
	if ok && a.rec.SetShown(i, d) {
		a.edited(i)
	}
}

// clearBoxes removes the masking boxes from the screenshot of the selected
// step, and with that from those of the steps after it.
func (a *App) clearBoxes() {
	if i := a.selected(); i >= 0 && a.state == stopped && a.rec.ClearBoxes(i) {
		a.edited(i)
	}
}

// deleteStep removes the selected step.
func (a *App) deleteStep() {
	if i := a.selected(); i >= 0 && a.state == stopped && a.rec.Delete(i) {
		a.edited(i)
	}
}

// undo takes the last edit of the steps back, and redo does it again.
func (a *App) undo() {
	if a.state != stopped || a.rec == nil {
		return
	}
	if at, ok := a.rec.Undo(); ok {
		a.edited(at)
	}
}

func (a *App) redo() {
	if a.state != stopped || a.rec == nil {
		return
	}
	if at, ok := a.rec.Redo(); ok {
		a.edited(at)
	}
}

// edited shows the steps after an edit, or after one was taken back or
// done again, with the step that it was about selected.
func (a *App) edited(at int) {
	n := a.count()
	box := a.selBox
	a.dirty, a.message = n > 0, ""
	a.shown = -1
	a.freePicture()
	a.stepsChanged()
	a.layout() // the list comes and goes with its steps
	if n > 0 {
		a.selectStep(max(0, min(at, n-1)))
	} else {
		a.path = ""
		a.btnRecord.Focus()
		a.redraw()
	}
	// The box that was selected stays so, when it is still on the step.
	a.selBox = 0
	for _, p := range a.rec.BoxesAt(a.shown) {
		if p.ID == box {
			a.selBox = box
		}
	}
	a.update()
}
