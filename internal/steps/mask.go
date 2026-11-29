package steps

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/jpeg" // screenshots are PNG or JPEG files
	_ "image/png"
)

// Parts of a screenshot that are not for others to see can be masked: they
// are blacked out by boxes.
//
// Masking is done when the screenshot goes into a file or on the screen,
// not before. The step keeps the screenshot as it was made, with the boxes
// next to it, so a box can always be taken off again. The file gets what
// Shot returns, in which what is under a box is not there.

// HasMask tells that the screenshot of the step is not shown as it was
// made.
func (s *Step) HasMask() bool { return s.Image != nil && len(s.Boxes) > 0 }

// Picture returns the screenshot of the step as it is shown, with what is
// masked in black, or nil for a step without a screenshot. A screenshot
// that cannot be read while parts of it are to be masked is black all over:
// better too much than what should not be seen.
func (s *Step) Picture() *image.RGBA {
	if s.Image == nil || s.Width <= 0 || s.Height <= 0 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(s.Image))
	if err != nil {
		if len(s.Boxes) == 0 {
			return nil
		}
		rgba := image.NewRGBA(image.Rect(0, 0, s.Width, s.Height))
		draw.Draw(rgba, rgba.Rect, image.Black, image.Point{}, draw.Src)
		return rgba
	}
	b := img.Bounds()
	rgba, ok := img.(*image.RGBA)
	if !ok || b.Min != (image.Point{}) {
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	}
	for _, box := range s.Boxes {
		draw.Draw(rgba, box, image.Black, image.Point{}, draw.Src)
	}
	return rgba
}

// Shot returns the screenshot of the step as it goes into a file, with its
// format, "png" or "jpeg": the file as it was made, or one without what is
// masked. It returns nil for a step without a screenshot.
func (s *Step) Shot() ([]byte, string, error) {
	switch {
	case s.Image == nil:
		return nil, "", nil
	case !s.HasMask():
		return s.Image, s.Format, nil
	}
	data, err := Encode(s.Picture(), s.Format)
	return data, s.Format, err
}
