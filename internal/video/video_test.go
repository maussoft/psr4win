package video

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestBits(t *testing.T) {
	var b bits
	b.u(3, 5)
	b.ue(0)
	b.ue(1)
	b.ue(7)
	b.se(-2)
	b.se(3)
	b.trail()
	// 101 1 010 0001000 00101 00110 1 and zeros.
	if want := []byte{0b10110100, 0b00100000, 0b10100110, 0b10000000}; !bytes.Equal(b.buf, want) {
		t.Errorf("bits %08b, want %08b", b.buf, want)
	}
	if got, want := nal(3, nalSPS, []byte{0, 0, 1, 0, 0, 0, 0, 3, 9}), []byte{0x67, 0, 0, 3, 1, 0, 0, 3, 0, 0, 3, 3, 9}; !bytes.Equal(got, want) {
		t.Errorf("nal % x, want % x", got, want)
	}
}

// frames makes pictures as a recording has them: flat parts, lines, text
// like detail and a photo like part, which change a little from one to the
// next.
func frames(w, h, n int) []*image.RGBA {
	rnd := rand.New(rand.NewSource(1))
	base := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(base, base.Rect, image.NewUniform(color.RGBA{0xF3, 0xF3, 0xF3, 0xFF}), image.Point{}, draw.Src)
	draw.Draw(base, image.Rect(0, 0, w, 30), image.NewUniform(color.RGBA{0x00, 0x78, 0xD7, 0xFF}), image.Point{}, draw.Src)
	draw.Draw(base, image.Rect(0, h-41, w, h), image.NewUniform(color.RGBA{0x20, 0x20, 0x20, 0xFF}), image.Point{}, draw.Src)
	for y := 60; y < h/2; y += 9 { // lines of text
		for x := 20; x < w*2/3; x++ {
			if rnd.Intn(3) > 0 {
				base.SetRGBA(x, y+rnd.Intn(6), color.RGBA{0x10, 0x10, 0x10, 0xFF})
			}
		}
	}
	for y := h / 2; y < h-60; y++ { // a photo
		for x := w / 2; x < w-10; x++ {
			base.SetRGBA(x, y, color.RGBA{byte(x * 3), byte(y * 5), byte(x ^ y), 0xFF})
		}
	}
	for x := 0; x < w; x++ { // a gradient and lines
		for y := 34; y < 40; y++ {
			base.SetRGBA(x, y, color.RGBA{byte(x), byte(x), 0xFF, 0xFF})
		}
	}
	out := []*image.RGBA{base}
	for i := 1; i < n; i++ {
		img := image.NewRGBA(base.Rect)
		copy(img.Pix, out[i-1].Pix)
		switch i % 5 {
		case 1: // a dialog appears
			draw.Draw(img, image.Rect(40+i, 50, 200+i, 150), image.NewUniform(color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}), image.Point{}, draw.Src)
			draw.Draw(img, image.Rect(60+i, 110, 120+i, 135), image.NewUniform(color.RGBA{0xE1, 0xE1, 0xE1, 0xFF}), image.Point{}, draw.Src)
		case 2: // a masking box
			draw.Draw(img, image.Rect(w/2+3, h/2+7, w/2+90, h/2+40), image.Black, image.Point{}, draw.Src)
		case 3: // nothing: the same picture again
		case 4: // one pixel
			img.SetRGBA(w-3, h-3, color.RGBA{0xFF, 0, 0, 0xFF})
		default: // all of it
			copy(img.Pix, base.Pix)
			draw.Draw(img, image.Rect(0, 0, w, h/3), image.NewUniform(color.RGBA{byte(i * 9), 0x80, 0x40, 0xFF}), image.Point{}, draw.Src)
		}
		out = append(out, img)
	}
	return out
}

// TestDecode has ffmpeg play what the encoder made. Every picture has to
// come out as the encoder takes it to come out, to the last bit: it
// predicts the rest of the video from that.
func TestDecode(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg to play the video with")
	}
	for _, size := range [][2]int{{320, 240}, {322, 250}, {16, 16}, {2, 2}, {1280, 800}} {
		w, h := size[0], size[1]
		n := 45 // more than twice keyEvery
		if w > 1000 {
			n = 6
		}
		path := filepath.Join(t.TempDir(), "test.mp4")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		v, err := NewWriter(f, w, h)
		if err != nil {
			t.Fatal(err)
		}
		// What the encoder takes the decoder to make of each picture, and
		// how far that is from the picture itself.
		var want []byte
		worst, bytesIn := 99.0, 0
		for i, img := range frames(w, h, n) {
			if err := v.Add(img, time.Duration(500+100*(i%3))*time.Millisecond, "Step "+string(rune('A'+i%26)), "Text of step "+itoa(i+1)+" é"); err != nil {
				t.Fatal(err)
			}
			e := v.enc
			sum := 0.0
			for y := 0; y < h; y++ {
				row := e.fy[y*e.mbw*16 : y*e.mbw*16+w]
				want = append(want, row...)
				for x, c := range row {
					d := float64(c) - float64(e.y[y*e.mbw*16+x])
					sum += d * d
				}
			}
			for _, plane := range [][]byte{e.fcb, e.fcr} {
				for y := 0; y < h/2; y++ {
					want = append(want, plane[y*e.mbw*8:y*e.mbw*8+w/2]...)
				}
			}
			if sum > 0 {
				worst = min(worst, 10*math.Log10(255*255*float64(w*h)/sum))
			}
			bytesIn += w * h * 3
		}
		if err := v.Close(); err != nil {
			t.Fatal(err)
		}
		info, _ := f.Stat()
		f.Close()
		var stderr bytes.Buffer
		cmd := exec.Command(ffmpeg, "-v", "error", "-i", path, "-f", "rawvideo", "-pix_fmt", "yuv420p", "-fps_mode", "passthrough", "-")
		cmd.Stderr = &stderr
		got, err := cmd.Output()
		if err != nil || stderr.Len() > 0 {
			t.Fatalf("%dx%d: ffmpeg: %v\n%s", w, h, err, stderr.String())
		}
		if len(got) != len(want) {
			t.Fatalf("%dx%d: ffmpeg made %d bytes of pictures, want %d", w, h, len(got), len(want))
		}
		if !bytes.Equal(got, want) {
			size := w*h + w*h/2
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("%dx%d: picture %d differs at byte %d: %d, want %d", w, h, i/size, i%size, got[i], want[i])
				}
			}
		}
		t.Logf("%dx%d: %d pictures, %d KB (%.2f%% of the pixels), the worst picture %.1f dB from what went in",
			w, h, n, info.Size()/1024, 100*float64(info.Size())/float64(bytesIn), worst)
		// Text stays sharp from about 38 dB.
		if worst < 38 {
			t.Errorf("%dx%d: a picture is %.1f dB from what went in", w, h, worst)
		}

		// What the file tells about itself.
		probe, err := exec.LookPath("ffprobe")
		if err != nil {
			continue
		}
		out, err := exec.Command(probe, "-v", "error", "-show_entries",
			"stream=codec_name,profile,width,height,nb_frames,pix_fmt,color_range,color_space:format=duration:chapter=start_time:chapter_tags=title",
			"-of", "default=noprint_wrappers=1", path).CombinedOutput()
		if err != nil {
			t.Fatalf("%dx%d: ffprobe: %v\n%s", w, h, err, out)
		}
		text := string(out)
		for _, part := range []string{"codec_name=h264", "profile=Constrained Baseline", "pix_fmt=yuv420p", "color_range=tv", "color_space=bt709",
			"width=" + itoa(w), "height=" + itoa(h), "nb_frames=" + itoa(n), "TAG:title=Step A", "start_time=0.000000", "start_time=0.500000"} {
			if !strings.Contains(text, part) {
				t.Errorf("%dx%d: ffprobe does not tell %q:\n%s", w, h, part, text)
			}
		}
		if got := strings.Count(text, "TAG:title="); got != n {
			t.Errorf("%dx%d: %d chapters, want %d", w, h, got, n)
		}
		// The texts are in the file as subtitles, which ffmpeg can take
		// out again.
		srt, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-map", "0:s:0", "-f", "srt", "-").CombinedOutput()
		if err != nil {
			t.Fatalf("%dx%d: ffmpeg cannot read the subtitles: %v\n%s", w, h, err, srt)
		}
		// ffmpeg puts the font of the track around each text.
		plain := regexp.MustCompile(`<[^>]*>|\r`).ReplaceAllString(string(srt), "")
		for _, part := range []string{"1\n00:00:00,000 --> 00:00:00,500\nText of step 1 é\n", "2\n00:00:00,500 --> 00:00:01,100\nText of step 2 é\n",
			itoa(n) + "\n", "Text of step " + itoa(n) + " é\n"} {
			if !strings.Contains(plain, part) {
				t.Errorf("%dx%d: the subtitles do not have %q:\n%.300s", w, h, part, plain)
			}
		}
	}
}

// TestScroll is a page that scrolls under a bar that stays, with a window
// next to it that does not move: what scrolled is found again in the
// picture before, which takes far fewer bits than encoding it anew.
func TestScroll(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg to play the video with")
	}
	const w, h = 640, 480
	rnd := rand.New(rand.NewSource(7))
	page := image.NewRGBA(image.Rect(0, 0, 400, 4000))
	draw.Draw(page, page.Rect, image.White, image.Point{}, draw.Src)
	for y := 8; y < 4000; y += 11 { // lines of text, no two the same
		for x := 10; x < 380; x++ {
			if rnd.Intn(3) > 0 {
				page.SetRGBA(x, y+rnd.Intn(7), color.RGBA{0x20, 0x20, byte(rnd.Intn(80)), 0xFF})
			}
		}
	}
	frame := func(scroll int, typed int) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{0x25, 0x6F, 0x95, 0xFF}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(0, 0, w, 40), image.NewUniform(color.RGBA{0x20, 0x20, 0x20, 0xFF}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(30, 40, 430, h-20), page, image.Pt(0, scroll), draw.Src)
		draw.Draw(img, image.Rect(460, 80, 620, 300), image.NewUniform(color.RGBA{0xF0, 0xF0, 0xF0, 0xFF}), image.Point{}, draw.Src)
		for i := 0; i < typed; i++ { // something else changes meanwhile
			img.SetRGBA(470+i*3, 100, color.RGBA{0, 0, 0, 0xFF})
		}
		return img
	}
	// Down by a few lines, by a page, by an odd number, up again, and by
	// more than a video can tell.
	scrolls := []int{0, 100, 220, 221, 380, 360, 120, 121, 900, 1700, 1650}
	size := func(move bool) (int64, []byte) {
		path := filepath.Join(t.TempDir(), "scroll.mp4")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		v, err := NewWriter(f, w, h)
		if err != nil {
			t.Fatal(err)
		}
		var want []byte
		for i, scroll := range scrolls {
			if !move {
				scroll = scrolls[i] / 1000 * 1000 // hardly scrolled at all
			}
			if err := v.Add(frame(scroll, i), time.Second, "", ""); err != nil {
				t.Fatal(err)
			}
			e := v.enc
			for y := 0; y < h; y++ {
				want = append(want, e.fy[y*e.mbw*16:y*e.mbw*16+w]...)
			}
			for _, plane := range [][]byte{e.fcb, e.fcr} {
				for y := 0; y < h/2; y++ {
					want = append(want, plane[y*e.mbw*8:y*e.mbw*8+w/2]...)
				}
			}
		}
		if err := v.Close(); err != nil {
			t.Fatal(err)
		}
		info, _ := f.Stat()
		f.Close()
		got, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-f", "rawvideo", "-pix_fmt", "yuv420p", "-fps_mode", "passthrough", "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			frame := w*h + w*h/2
			for i := range got {
				if i >= len(want) || got[i] != want[i] {
					t.Fatalf("picture %d differs at byte %d", i/frame, i%frame)
				}
			}
			t.Fatalf("ffmpeg made %d bytes of pictures, want %d", len(got), len(want))
		}
		return info.Size(), got
	}
	scrolled, _ := size(true)
	still, _ := size(false)
	t.Logf("a page that scrolls: %d KB, the same page hardly scrolling: %d KB", scrolled/1024, still/1024)
	// The first picture and the two scrolls that are too far are encoded
	// anew; the others are found in the picture before.
	if scrolled > 3*still {
		t.Errorf("scrolling takes %d bytes, more than three times the %d without", scrolled, still)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var s string
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}

func TestWriterRefuses(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "x.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, size := range [][2]int{{0, 16}, {15, 16}, {16, 15}, {-2, 2}, {20000, 20000}} {
		if _, err := NewWriter(f, size[0], size[1]); err == nil {
			t.Errorf("a video of %d by %d", size[0], size[1])
		}
	}
	v, err := NewWriter(f, 32, 32)
	if err != nil {
		t.Fatal(err)
	}
	if v.Add(image.NewRGBA(image.Rect(0, 0, 16, 32)), time.Second, "", "") == nil {
		t.Error("added a picture that is too small")
	}
	if v.Close() == nil {
		t.Error("closed a video without pictures")
	}
}
