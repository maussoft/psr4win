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

// A recording is exported as a video: the screenshots one after the other,
// each with the text of its step above it. A video file is pictures and
// nothing else. It cannot hold a script or a macro, so it can be opened
// without a thought, and every player, browser and phone shows it.
//
// The video begins with the title. After it each step is on for as long as
// it took, until the next step, unless the user set another time for it.
// The steps are the chapters of the video, for players that can go from
// chapter to chapter, and their texts are in it as subtitles as well, so
// the file has them as text too.

const (
	// titleShow is how long the title is shown, before the first step.
	titleShow = 3 * time.Second
	// A step is shown for stepShow at least, unless the user sets less: a
	// step that happened in the same moment as the next would not be seen.
	stepShow = time.Second
	// lastShow is how long the last step is shown at least: the recording
	// often stops right after it.
	lastShow = 3 * time.Second
	// endShow is how long before the end of the video its last picture
	// comes once more: a player like VLC stops at the last picture of a
	// video, not at the end of the time that it is shown, so without this
	// it would stop when the last step has only just appeared.
	endShow = 100 * time.Millisecond

	// MinShown and MaxShown are the least and the most time that a step
	// can be set to be shown.
	MinShown = 100 * time.Millisecond
	MaxShown = time.Hour
)

// Caption draws the text of a step for the video: a picture of width by
// height with the heading and under it the text. Drawing text takes the
// fonts of the system, which this package stays away from.
type Caption func(heading, text string, width, height int) *image.RGBA

// shown returns how long step i of a list is shown in the video. end is
// when the recording stopped, from its start.
func shown(list []*Step, i int, end time.Duration) time.Duration {
	s := list[i]
	if s.Shown > 0 {
		return s.Shown
	}
	if i+1 < len(list) {
		return max((list[i+1].At - s.At).Round(time.Millisecond), stepShow)
	}
	return max((end - s.At).Round(time.Millisecond), lastShow)
}

// length is how long the recording took, 0 while it still goes on.
func (r *Recording) length() time.Duration {
	if r.stopped.Before(r.started) {
		return 0
	}
	return r.stopped.Sub(r.started)
}

// Shown returns how long step i is shown in the video: as long as it took,
// or as long as SetShown set.
func (r *Recording) Shown(i int) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return 0
	}
	return shown(r.steps, i, r.length())
}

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

// scenes places the steps in the video, after the title.
func (r *Recording) scenes() []scene {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]scene, len(r.steps))
	begin := titleShow
	for i, s := range r.steps {
		out[i] = scene{Step: r.withBoxes(s), number: i + 1, begin: begin, length: shown(r.steps, i, r.length())}
		begin += out[i].length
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
	in, _ := r.export()
	all := r.scenes()
	maxW, maxH := 0, 0
	for _, s := range all {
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
		// The screenshot without what is masked, in the middle under the
		// text.
		if pic := s.Picture(); pic != nil {
			pic = smaller(pic, shrink)
			at := image.Pt((width-pic.Rect.Dx())/2, captionH)
			draw.Draw(canvas, pic.Rect.Add(at), pic, image.Point{}, draw.Src)
		}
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
	summary := in.summary(len(all))
	frame(Title, summary, nil)
	if err := add(titleShow, Title, summary, len(all) == 0); err != nil {
		return err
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
