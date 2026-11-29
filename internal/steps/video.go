package steps

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"time"

	"github.com/mevdschee/psr4win/internal/video"
)

// A recording can be exported as a video: the screenshots one after the
// other, each with the text of its step above it. A video file is pictures
// and nothing else. It cannot hold a script or a macro, as a web page or a
// document can, so it can be opened without a thought, and every player,
// browser and phone shows it.
//
// The video goes as the recording went: a step is on from the moment it
// happened until the next one, so the time in the video is the time in the
// recording. Before the first step it shows the title. The steps are the
// chapters of the video, for players that can go from chapter to chapter,
// and their texts are in it as subtitles as well, so the file has them as
// text too.

// lastShow is how long the last step is shown at least: the recording
// often stops right after it. endShow is how long before the end of the
// video its last picture comes once more: a player like VLC stops at the
// last picture of a video, not at the end of the time that it is shown, so
// without this it would stop when the last step has only just appeared.
const (
	lastShow = 3 * time.Second
	endShow  = 100 * time.Millisecond
)

// Caption draws the text of a step for the video: a picture of width by
// height with the heading and under it the text. Drawing text takes the
// fonts of the system, which this package stays away from.
type Caption func(heading, text string, width, height int) *image.RGBA

// scene is a step in the video: when it begins and how long it is shown.
type scene struct {
	Step
	number        int
	begin, length time.Duration
}

// heading is the line above the text of a step: which step it is and when
// it happened.
func (s *scene) heading(of int) string {
	return fmt.Sprintf("Step %d of %d  ·  %s", s.number, of, Clock(s.At))
}

// scenes places the steps in the video, which ends at the time end from
// the start of the recording, or later. Times are whole milliseconds, and
// of steps that happened in the same one each still gets one.
func scenes(list []Step, end time.Duration) []scene {
	out := make([]scene, len(list))
	for i, s := range list {
		begin := s.At.Truncate(time.Millisecond)
		if i > 0 {
			begin = max(begin, out[i-1].begin+time.Millisecond)
		}
		out[i] = scene{Step: s, number: i + 1, begin: begin}
	}
	for i := range out {
		if i+1 < len(out) {
			out[i].length = out[i+1].begin - out[i].begin
		} else {
			out[i].length = max(end.Truncate(time.Millisecond)-out[i].begin, lastShow)
		}
	}
	return out
}

// videoSize returns the size of the pictures of the video for screenshots
// of at most w by h: both even, and the screenshots made smaller by a
// whole number, shrink, when they are larger than a video can be. captionH
// is the height of the text above the screenshot.
func videoSize(w, h int, caption bool) (width, height, captionH, shrink int) {
	if w <= 0 || h <= 0 {
		w, h = 1280, 720
	}
	for shrink = 1; ; shrink++ {
		width, height = (w+shrink-1)/shrink, (h+shrink-1)/shrink
		width += width & 1
		if caption {
			// Three lines of text that can be read when the video is
			// shown smaller than it is.
			captionH = min(max(width/14, 72), 220) &^ 1
		}
		height += captionH
		height += height & 1
		if ((width+15)/16)*((height+15)/16)*256 <= video.MaxPixels {
			return
		}
	}
}

// smaller makes a picture shrink times as small, each pixel the average of
// the pixels that it stands for.
func smaller(src *image.RGBA, shrink int) *image.RGBA {
	if shrink <= 1 {
		return src
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, (b.Dx()+shrink-1)/shrink, (b.Dy()+shrink-1)/shrink))
	for y := 0; y < dst.Rect.Dy(); y++ {
		for x := 0; x < dst.Rect.Dx(); x++ {
			var sum [3]int
			n := 0
			for sy := y * shrink; sy < min((y+1)*shrink, b.Dy()); sy++ {
				p := src.Pix[sy*src.Stride+x*shrink*4:]
				for sx := 0; sx < shrink && x*shrink+sx < b.Dx(); sx++ {
					sum[0], sum[1], sum[2] = sum[0]+int(p[sx*4]), sum[1]+int(p[sx*4+1]), sum[2]+int(p[sx*4+2])
					n++
				}
			}
			dst.SetRGBA(x, y, color.RGBA{byte(sum[0] / n), byte(sum[1] / n), byte(sum[2] / n), 0xFF})
		}
	}
	return dst
}

// WriteMP4 writes the recording as a video, see above. caption draws the
// texts; without it the video is the screenshots only, with the texts as
// subtitles.
func (r *Recording) WriteMP4(w io.WriteSeeker, caption Caption) error {
	in, list := r.export()
	maxW, maxH := 0, 0
	for _, s := range list {
		if s.Image != nil {
			maxW, maxH = max(maxW, s.Width), max(maxH, s.Height)
		}
	}
	width, height, captionH, shrink := videoSize(maxW, maxH, caption != nil)
	out, err := video.NewWriter(w, width, height)
	if err != nil {
		return err
	}
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	back := image.NewUniform(color.RGBA{0x20, 0x20, 0x20, 0xFF})
	frame := func(heading, text string, s *Step) {
		draw.Draw(canvas, canvas.Rect, back, image.Point{}, draw.Src)
		if caption != nil {
			if bar := caption(heading, text, width, captionH); bar != nil {
				draw.Draw(canvas, image.Rect(0, 0, width, captionH), bar, bar.Bounds().Min, draw.Src)
			}
		}
		if s == nil {
			return
		}
		// The screenshot as it goes into any file, without what is masked,
		// in the middle under the text.
		if pic := s.Picture(); pic != nil {
			pic = smaller(pic, shrink)
			at := image.Pt((width-pic.Rect.Dx())/2, captionH)
			draw.Draw(canvas, pic.Rect.Add(at), pic, image.Point{}, draw.Src)
		}
	}
	all := scenes(list, in.stopped.Sub(in.started))
	// The title, until the first step: all the time when there are none.
	wait := lastShow
	if len(all) > 0 {
		wait = all[0].begin
	}
	// add puts the picture in the video for a time. The last picture of
	// all comes a second time just before the end, see endShow.
	add := func(length time.Duration, chapter, text string, last bool) error {
		if last && length > 2*endShow {
			if err := out.Add(canvas, length-endShow, chapter, text); err != nil {
				return err
			}
			length, chapter = endShow, ""
		}
		return out.Add(canvas, length, chapter, text)
	}
	if wait > 0 {
		summary := in.summary(len(all))
		frame(Title, summary, nil)
		if err := add(wait, Title, summary, len(all) == 0); err != nil {
			return err
		}
	}
	for i := range all {
		s := &all[i]
		frame(s.heading(len(all)), s.Text, &s.Step)
		text := fmt.Sprintf("Step %d: %s", s.number, oneLine(s.Text))
		if err := add(s.length, text, text, i == len(all)-1); err != nil {
			return err
		}
	}
	return out.Close()
}
