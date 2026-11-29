package steps

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

// Frame is a part of the screen as it was captured: four bytes per pixel,
// blue first as Windows has them, the rows from the top down.
type Frame struct {
	Pix  []byte
	Rect image.Rectangle // where it is on the screen
}

// Mark is a rectangle that is drawn around something on a screenshot.
type Mark struct {
	Rect  image.Rectangle // on the screen
	Width int             // of the line, in pixels
}

// MarkColor is the colour of a mark: the green of Problem Steps Recorder.
var MarkColor = color.RGBA{0x2E, 0xC2, 0x3E, 0xFF}

// Crop returns the part of the frame that is in r, a rectangle on the
// screen, as a frame of its own. It returns the frame itself when r holds
// all of it or nothing of it.
func (f *Frame) Crop(r image.Rectangle) *Frame {
	r = r.Intersect(f.Rect)
	if r.Empty() || r == f.Rect {
		return f
	}
	out := &Frame{Pix: make([]byte, r.Dx()*r.Dy()*4), Rect: r}
	stride := f.Rect.Dx() * 4
	left := (r.Min.X - f.Rect.Min.X) * 4
	for y := 0; y < r.Dy(); y++ {
		from := (r.Min.Y-f.Rect.Min.Y+y)*stride + left
		copy(out.Pix[y*r.Dx()*4:(y+1)*r.Dx()*4], f.Pix[from:])
	}
	return out
}

// Image makes a picture of the frame, with the marks drawn on it.
func (f *Frame) Image(marks ...Mark) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, f.Rect.Dx(), f.Rect.Dy()))
	src, dst := f.Pix, img.Pix
	for i := 0; i+3 < len(dst) && i+3 < len(src); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 0xFF
	}
	for _, m := range marks {
		outline(img, m.Rect.Sub(f.Rect.Min), m.Width, MarkColor)
	}
	return img
}

// outline draws a line of a width around a rectangle, outside of it, so
// what the rectangle holds stays visible.
func outline(img *image.RGBA, r image.Rectangle, width int, c color.RGBA) {
	if r.Empty() || width < 1 {
		return
	}
	outer := r.Inset(-width)
	fill := func(band image.Rectangle) {
		band = band.Intersect(img.Rect)
		for y := band.Min.Y; y < band.Max.Y; y++ {
			row := img.Pix[img.PixOffset(band.Min.X, y):img.PixOffset(band.Max.X, y)]
			for i := 0; i+3 < len(row); i += 4 {
				row[i], row[i+1], row[i+2], row[i+3] = c.R, c.G, c.B, 0xFF
			}
		}
	}
	fill(image.Rect(outer.Min.X, outer.Min.Y, outer.Max.X, r.Min.Y)) // top
	fill(image.Rect(outer.Min.X, r.Max.Y, outer.Max.X, outer.Max.Y)) // bottom
	fill(image.Rect(outer.Min.X, r.Min.Y, r.Min.X, r.Max.Y))         // left
	fill(image.Rect(r.Max.X, r.Min.Y, outer.Max.X, r.Max.Y))         // right
}

// MarkFits tells whether a rectangle is worth drawing around the element
// under the pointer: it must hold the pointer, be more than a speck and
// less than most of the screenshot, where it would only be a frame.
func (f *Frame) MarkFits(r image.Rectangle, pointer image.Point) bool {
	if r.Dx() < 4 || r.Dy() < 4 || !pointer.In(r.Inset(-2)) {
		return false
	}
	r = r.Intersect(f.Rect)
	return int64(r.Dx())*int64(r.Dy())*2 < int64(f.Rect.Dx())*int64(f.Rect.Dy())
}

// JPEGQuality is the quality of the JPEG screenshots.
const JPEGQuality = 85

// Encode makes a PNG file of a picture, or a JPEG file when the format is
// "jpeg". PNG keeps every pixel; JPEG is smaller and blurs text a little.
func Encode(img *image.RGBA, format string) ([]byte, error) {
	var buf bytes.Buffer
	var err error
	if format == "jpeg" {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: JPEGQuality})
	} else {
		err = png.Encode(&buf, img)
	}
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Shoot stores the screenshot of a step: the frame with the marks, as a
// file of the format.
func (r *Recording) Shoot(s *Step, f *Frame, format string, marks ...Mark) error {
	if format != "jpeg" {
		format = "png"
	}
	data, err := Encode(f.Image(marks...), format)
	r.mu.Lock()
	defer r.mu.Unlock()
	s.Pending = false
	if err != nil {
		s.Note = "The screenshot could not be made: " + err.Error()
		return err
	}
	s.Image, s.Format, s.Width, s.Height, s.Origin = data, format, f.Rect.Dx(), f.Rect.Dy(), f.Rect.Min
	return nil
}
