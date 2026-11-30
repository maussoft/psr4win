//go:build windows

package ui

import (
	"image"
	"time"

	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/win"
)

// With --demo psr4win opens with a recording that is made up, to make a
// screenshot of psr4win without recording anything that is real. The
// screenshots of that recording are drawn here: a program that does not
// exist, in which an invoice cannot be saved.

// The size of the screenshots of the demo, at 96 dots per inch: what fits
// in the window as it opens, so they are shown as they are.
const demoW, demoH = 588, 460

// Colours, as Windows counts them: blue first.
const (
	demoText   = 0x00202020
	demoGrey   = 0x00707070
	demoLine   = 0x00C8C8C8
	demoFace   = 0x00F3F3F3
	demoWhite  = 0x00FFFFFF
	demoAccent = 0x00C06700
)

// demoBar is where the taskbar begins.
const demoBar = demoH - 36

// demoScene draws a screenshot of the demo. Places and sizes are in pixels
// at 96 dots per inch.
type demoScene struct {
	hdc uintptr
	dpi int
}

func (d *demoScene) k(v int) int { return v * d.dpi / 96 }

// rect is a rectangle in the pixels of the screenshot.
func (d *demoScene) rect(x, y, w, h int) image.Rectangle {
	return image.Rect(d.k(x), d.k(y), d.k(x+w), d.k(y+h))
}

func (d *demoScene) fill(x, y, w, h int, color uint32) {
	r := d.rect(x, y, w, h)
	rc := win.RECT{Left: int32(r.Min.X), Top: int32(r.Min.Y), Right: int32(r.Max.X), Bottom: int32(r.Max.Y)}
	fillRect(d.hdc, &rc, color)
}

// box is a rectangle of a colour with a line around it.
func (d *demoScene) box(x, y, w, h int, line, color uint32) {
	d.fill(x, y, w, h, line)
	d.fill(x+1, y+1, w-2, h-2, color)
}

func (d *demoScene) text(s string, x, y, w, h int, color uint32, flags uintptr) {
	r := d.rect(x, y, w, h)
	rc := win.RECT{Left: int32(r.Min.X), Top: int32(r.Min.Y), Right: int32(r.Max.X), Bottom: int32(r.Max.Y)}
	procSetTextColor.Call(d.hdc, uintptr(color))
	drawText(d.hdc, s, &rc, flags|dtSingleLine|dtVCenter|dtNoPrefix)
}

// desktop is what is behind the windows: blue, lighter at the top, with
// the taskbar under it.
func (d *demoScene) desktop() {
	const bands = 53
	for i := 0; i < bands; i++ {
		mix := func(top, bottom int) uint32 { return uint32(top + (bottom-top)*i/(bands-1)) }
		d.fill(0, i*demoBar/bands, demoW, demoBar/bands+1, mix(0xB8, 0x80)<<16|mix(0x80, 0x4C)<<8|mix(0x30, 0x16))
	}
	d.fill(0, demoBar, demoW, demoH-demoBar, 0x00F7F2EE)
	d.fill(0, demoBar, demoW, 1, 0x00D8D0C8)
	x, y := (demoW-4*32-18)/2, demoBar+9
	for i := 0; i < 4; i++ { // the start button
		d.fill(x+i%2*10, y+i/2*10, 8, 8, demoAccent)
	}
	for i, color := range []uint32{0x0000A5FF, 0x0043A02E, 0x00808080, demoAccent} {
		d.fill(x+(i+1)*32, y, 18, 18, color)
	}
	d.fill(x+4*32+5, y+21, 8, 2, demoGrey) // the program that runs
	d.text("09:41", demoW-70, demoBar, 58, demoH-demoBar, demoText, dtRight)
}

// window is a window with its title bar. A dialog has only the button
// that closes it.
func (d *demoScene) window(title string, x, y, w, h int, dialog bool) {
	d.box(x, y, w, h, demoGrey, demoFace)
	d.fill(x+1, y+1, w-2, 30, demoWhite)
	d.fill(x+10, y+9, 14, 14, demoAccent)
	d.text(title, x+32, y+1, w-150, 30, demoText, 0)
	cx, cy := x+w-23, y+16
	for i := -4; i <= 4; i++ { // the cross
		d.fill(cx+i, cy+i, 1, 1, demoText)
		d.fill(cx+i, cy-i, 1, 1, demoText)
	}
	if !dialog {
		d.box(cx-40, cy-4, 9, 9, demoText, demoWhite)
		d.fill(cx-76, cy, 9, 1, demoText)
	}
}

// edit is a box with text in it and its name before it.
func (d *demoScene) edit(name, text string, x, y, left, w int, readOnly bool) image.Rectangle {
	d.text(name, x, y, left, 26, demoText, 0)
	back, color := uint32(demoWhite), uint32(demoText)
	if readOnly {
		back, color = demoFace, demoGrey
	}
	d.box(x+left, y, w, 26, demoLine, back)
	d.fill(x+left, y+25, w, 1, demoGrey)
	d.text(text, x+left+8, y, w-16, 26, color, 0)
	return d.rect(x+left, y, w, 26)
}

// button is a button, in blue when it is the one that Enter presses.
func (d *demoScene) button(text string, x, y, w int, primary bool) image.Rectangle {
	if primary {
		d.fill(x, y, w, 28, demoAccent)
		d.text(text, x, y, w, 28, demoWhite, dtCenter)
	} else {
		d.box(x, y, w, 28, demoLine, 0x00FBFBFB)
		d.text(text, x, y, w, 28, demoText, dtCenter)
	}
	return d.rect(x, y, w, 28)
}

// signIn is the window that asks who is there. It returns where the name
// is typed.
func (d *demoScene) signIn(user, password string) image.Rectangle {
	const x, y, w, h = (demoW - 320) / 2, (demoBar - 220) / 2, 320, 220
	d.desktop()
	d.window("Sign in - Ledger", x, y, w, h, true)
	name := d.edit("User name", user, x+24, y+54, 84, 188, false)
	d.edit("Password", password, x+24, y+92, 84, 188, false)
	d.button("Sign in", x+w-24-88, y+h-18-28, 88, true)
	return name
}

// The window in which an invoice is made.
const demoX, demoY, demoWide, demoHigh = (demoW - 520) / 2, (demoBar - 364) / 2, 520, 364

// invoice draws that window. It returns where the customer is typed, the
// button that saves and the balance of the bank account, which is not for
// others to see.
func (d *demoScene) invoice(customer, amount string) (name, save, balance image.Rectangle) {
	const x, y, w, h = demoX, demoY, demoWide, demoHigh
	d.desktop()
	d.window("New invoice - Ledger", x, y, w, h, false)
	d.text("Balance:", x+w-24-100-120, y+42, 120, 22, demoText, dtRight)
	d.text("\u20AC 12.483,09", x+w-24-92, y+42, 92, 22, demoText, 0)
	d.edit("Number", "2026-0042", x+24, y+78, 126, 160, true)
	name = d.edit("Customer", customer, x+24, y+116, 126, w-48-126, false)
	d.edit("Amount", amount, x+24, y+154, 126, 160, false)
	d.edit("VAT", "21%", x+24, y+192, 126, 160, true)
	d.edit("Total", "", x+24, y+230, 126, 160, true)
	save = d.button("Save", x+w-24-88-8-88, y+h-18-28, 88, true)
	d.button("Cancel", x+w-24-88, y+h-18-28, 88, false)
	return name, save, d.rect(x+w-24-96, y+41, 100, 24)
}

// failed is the message that the invoice could not be saved, on top of the
// invoice. It returns where the message is and its button.
func (d *demoScene) failed() (message, ok image.Rectangle) {
	const x, y, w, h = demoX + 90, demoY + 150, 340, 146
	d.window("Ledger", x, y, w, h, true)
	d.fill(x+1, y+31, w-2, 65, demoWhite)
	d.text("The invoice could not be saved.", x+24, y+40, w-48, 22, demoText, 0)
	d.text("'1250,00' is not a valid amount.", x+24, y+62, w-48, 22, demoText, 0)
	ok = d.button("OK", x+w-24-80, y+h-12-28, 80, true)
	return d.rect(x+18, y+38, 236, 50), ok
}

// demoRecording makes up a recording for screens of a number of dots per
// inch. It returns the recording and the step to show first.
func demoRecording(dpi int, program string) (*steps.Recording, int) {
	d := &demoScene{dpi: dpi}
	pic, pix := newPicture(d.k(demoW), d.k(demoH))
	const length = 34 * time.Second
	rec := steps.NewAt(time.Now().Add(-length), systemName(), program)
	if pic == nil {
		return rec, -1
	}
	defer pic.free()
	d.hdc = uintptr(pic.dc)
	lf := messageFont()
	lf.Height, lf.Width, lf.Quality = -int32(d.k(12)), 0, 4 // smoothed in grey
	font := createFont(&lf)
	defer deleteObject(font)
	old, _, _ := procSelectObject.Call(d.hdc, font)
	defer procSelectObject.Call(d.hdc, old)
	procSetBkMode.Call(d.hdc, 1) // TRANSPARENT

	click := steps.Action{Kind: steps.Click, Button: "Left"}
	keys := func(text string) steps.Action { return steps.Action{Kind: steps.Keyboard, Keys: text} }
	in := func(window, name, kind string) steps.Target {
		return steps.Target{Window: window, Name: name, Type: kind}
	}
	const signIn, invoice = "Sign in - Ledger", "New invoice - Ledger"
	const dots = "\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022\u2022"
	var balance image.Rectangle
	for _, s := range []struct {
		at     time.Duration
		action steps.Action
		target steps.Target
		draw   func() image.Rectangle // returns what the step is about
	}{
		{3 * time.Second, click, in(signIn, "User name", "edit box"), func() image.Rectangle { return d.signIn("", "") }},
		{5 * time.Second, keys(`"anna" Tab ... Enter`), in(signIn, "", ""), func() image.Rectangle {
			d.signIn("anna", dots)
			return image.Rectangle{}
		}},
		{12 * time.Second, click, in(invoice, "Customer", "edit box"), func() image.Rectangle {
			name, _, _ := d.invoice("", "")
			return name
		}},
		{14 * time.Second, keys(`"Example Ltd" Tab "1250,00"`), in(invoice, "", ""), func() image.Rectangle {
			d.invoice("Example Ltd", "1250,00")
			return image.Rectangle{}
		}},
		{21 * time.Second, click, in(invoice, "Save", "button"), func() image.Rectangle {
			_, save, _ := d.invoice("Example Ltd", "1250,00")
			return save
		}},
		{26 * time.Second, steps.Action{Kind: steps.Comment, Text: "A comma in the amount is not accepted"}, steps.Target{}, func() image.Rectangle {
			_, _, balance = d.invoice("Example Ltd", "1250,00")
			message, _ := d.failed()
			return message
		}},
		{31 * time.Second, click, in("Ledger", "OK", "button"), func() image.Rectangle {
			d.invoice("Example Ltd", "1250,00")
			_, ok := d.failed()
			return ok
		}},
	} {
		step := &steps.Step{Time: rec.Started().Add(s.at), Action: s.action, Target: s.target, Text: steps.Describe(s.action, s.target)}
		rec.Add(step)
		var marks []steps.Mark
		if mark := s.draw(); !mark.Empty() {
			marks = append(marks, steps.Mark{Rect: mark, Width: max(2, 3*dpi/96)})
		}
		procGdiFlush.Call()
		frame := &steps.Frame{Pix: append([]byte(nil), pix...), Rect: image.Rect(0, 0, pic.w, pic.h)}
		rec.Shoot(step, frame, "png", marks...)
	}
	rec.Stop()
	// The balance is blacked out from the first step that shows it.
	rec.AddBox(2, balance)
	return rec, 4
}

// demo shows the recording that is made up.
func (a *App) demo() {
	a.clear()
	first := 0
	a.rec, first = demoRecording(a.dpi, appName+" "+a.version)
	a.stepsChanged()
	a.layout()
	a.selectStep(first)
	a.list.Focus()
	a.update()
}
