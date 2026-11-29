//go:build windows

package ui

import (
	"image"

	"github.com/rodrigocfd/windigo/win"
)

// caption draws the text of a step for a video: the heading in grey and
// under it the text in white, on a dark bar of width by height pixels. The
// text is as large as three lines of it fit in the bar, and a text that is
// longer ends in dots.
func caption(heading, text string, width, height int) *image.RGBA {
	pic, pix := newPicture(width, height)
	if pic == nil {
		return nil
	}
	defer pic.free()
	hdc := uintptr(pic.dc)
	all := win.RECT{Right: int32(width), Bottom: int32(height)}
	fillRect(hdc, &all, 0x00202020)

	// Grey scale smoothing: the coloured kind of screens does not survive
	// the colours of video.
	const antialiased = 4
	line := height * 10 / 34 // three lines and room around them
	lf := messageFont()
	lf.Height, lf.Width, lf.Quality = -int32(line*10/13), 0, antialiased
	font := createFont(&lf)
	lf.Weight = 700
	bold := createFont(&lf)
	defer deleteObject(font)
	defer deleteObject(bold)

	procSetBkMode.Call(hdc, 1) // TRANSPARENT
	margin := int32(line * 2 / 3)
	top := (int32(height) - 3*int32(line)) / 2
	old, _, _ := procSelectObject.Call(hdc, font)
	procSetTextColor.Call(hdc, 0x00A0A0A0)
	rc := win.RECT{Left: margin, Top: top, Right: int32(width) - margin, Bottom: top + int32(line)}
	drawText(hdc, heading, &rc, dtSingleLine|dtNoPrefix|dtEndEllipse)
	procSelectObject.Call(hdc, bold)
	procSetTextColor.Call(hdc, 0x00FFFFFF)
	rc = win.RECT{Left: margin, Top: top + int32(line), Right: int32(width) - margin, Bottom: top + 3*int32(line)}
	drawText(hdc, text, &rc, dtWordBreak|dtNoPrefix|dtEndEllipse|dtEditControl)
	procSelectObject.Call(hdc, old)
	procGdiFlush.Call()

	// From blue, green and red to red, green and blue.
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], 0xFF
	}
	return img
}
