package steps

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDescribe(t *testing.T) {
	notepad := Target{Window: "Untitled - Notepad", Program: "notepad.exe"}
	with := func(name, typ string) Target {
		n := notepad
		n.Name, n.Type = name, typ
		return n
	}
	for _, c := range []struct {
		a    Action
		t    Target
		want string
	}{
		{Action{Kind: Click, Button: "Left"}, with("File", "menu item"), `Left click on "File" (menu item) in window "Untitled - Notepad"`},
		{Action{Kind: Click, Button: "Right"}, with("", "edit box"), `Right click on an edit box in window "Untitled - Notepad"`},
		{Action{Kind: Click, Button: "Left"}, with("", "pane"), `Left click in window "Untitled - Notepad"`},
		{Action{Kind: Click, Button: "Left"}, with("OK", ""), `Left click on "OK" in window "Untitled - Notepad"`},
		{Action{Kind: DoubleClick, Button: "Left"}, with("report.txt", "list item"), `Left double click on "report.txt" (list item) in window "Untitled - Notepad"`},
		{Action{Kind: DragStart, Button: "Left"}, with("", "scroll bar"), `Left mouse drag start on a scroll bar in window "Untitled - Notepad"`},
		{Action{Kind: DragEnd, Button: "Left"}, notepad, `Left mouse drag end in window "Untitled - Notepad"`},
		{Action{Kind: Wheel, Wheel: "down"}, notepad, `Mouse wheel down in window "Untitled - Notepad"`},
		{Action{Kind: Keyboard, Keys: "... Enter"}, notepad, `Keyboard input in window "Untitled - Notepad" [... Enter]`},
		{Action{Kind: Keyboard}, Target{}, `Keyboard input`},
		{Action{Kind: Comment, Text: " This is wrong \n"}, notepad, `Comment: This is wrong`},
		{Action{Kind: Click, Button: "Left"}, Target{}, `Left click`},
		{Action{Kind: Click, Button: "Left"}, Target{Program: "app.exe"}, `Left click in app.exe`},
		{Action{Kind: Click, Button: "Right"}, Target{Type: "desktop", Window: "Program Manager", Program: "explorer.exe"}, `Right click on the desktop`},
		{Action{Kind: Click, Button: "Left"}, Target{Type: "taskbar", Program: "explorer.exe"}, `Left click on the taskbar`},
		{Action{Kind: Click, Button: "Left"}, Target{Name: "Start", Type: "button", Program: "explorer.exe"}, `Left click on "Start" (button) in explorer.exe`},
		// The title bar of a window has the name of the window.
		{Action{Kind: Click, Button: "Left"}, Target{Name: "Calc", Type: "title bar", Window: "Calc"}, `Left click on "Calc" (title bar)`},
		// Names are one line, and not too long.
		{Action{Kind: Click, Button: "Left"}, Target{Name: "two\r\n  lines"}, `Left click on "two lines"`},
		{Action{Kind: Click, Button: "Left"}, Target{Name: strings.Repeat("x", 200)}, `Left click on "` + strings.Repeat("x", 77) + `..."`},
		// The title of a window is shorter still, and loses its middle: the
		// program at its end stays.
		{Action{Kind: Click, Button: "Left"}, Target{Name: "OK", Type: "button", Window: "A title of forty characters, not one more"[:40]},
			`Left click on "OK" (button) in window "A title of forty characters, not one mor"`},
		{Action{Kind: Click, Button: "Left"}, Target{Name: "OK", Type: "button", Window: "Report of the third quarter of the year, with the numbers.docx - Microsoft Word"},
			`Left click on "OK" (button) in window "Report of the third q ... Microsoft Word"`},
		{Action{Kind: Keyboard, Keys: `"a"`}, Target{Window: "Sign in to your account\r\nand more of a very long page title · Example - Google Chrome"},
			`Keyboard input in window "Sign in to your accou ... Google Chrome" ["a"]`},
		// A long title is still the title, for the title bar that has it as its name.
		{Action{Kind: Click, Button: "Left"}, Target{Name: strings.Repeat("Long title ", 9), Type: "title bar", Window: strings.Repeat("Long title ", 9)},
			`Left click on "` + strings.TrimSpace(strings.Repeat("Long title ", 7)) + `..." (title bar)`},
	} {
		if got := Describe(c.a, c.t); got != c.want {
			t.Errorf("Describe(%+v, %+v)\n got %s\nwant %s", c.a, c.t, got, c.want)
		}
	}
}

func TestClock(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "0:00", 999 * time.Millisecond: "0:00", 42 * time.Second: "0:42", 61500 * time.Millisecond: "1:01",
		59*time.Minute + 59*time.Second: "59:59", time.Hour: "1:00:00", 25*time.Hour + 3*time.Minute + 4*time.Second: "25:03:04",
		-time.Second: "0:00",
	} {
		if got := Clock(d); got != want {
			t.Errorf("Clock(%v) = %q, want %q", d, got, want)
		}
	}
	// A step gets its time from the start of the recording when it is added.
	r := New("Windows", "psr4win test")
	a, b, c := &Step{Time: r.Started().Add(42 * time.Second)}, &Step{}, &Step{Time: r.Started().Add(-time.Minute)}
	r.Add(a)
	r.Add(b)
	r.Add(c)
	if a.At != 42*time.Second || b.At != 0 || c.At != 0 {
		t.Errorf("steps at %v, %v and %v", a.At, b.At, c.At)
	}
}

func TestDetailsKeepTitle(t *testing.T) {
	// The description shortens the title of the window, the details do not.
	long := "Report of the third quarter of the year, with the numbers.docx - Microsoft Word"
	s := Step{Target: Target{Window: long, WindowClass: "OpusApp"}}
	for _, d := range s.details() {
		if d.name == "Window" {
			if want := long + " (class OpusApp)"; d.value != want {
				t.Errorf("window in the details: %q, want %q", d.value, want)
			}
			return
		}
	}
	t.Error("no window in the details")
}

func TestKey(t *testing.T) {
	for _, c := range []struct {
		vk   uint32
		m    Mods
		name string
		kind KeyKind
	}{
		{'A', Mods{}, "A", KeyTyping},
		{'A', Mods{Shift: true}, "A", KeyTyping},
		{'S', Mods{Ctrl: true}, "Ctrl+S", KeyAction},
		{'S', Mods{Ctrl: true, Shift: true}, "Ctrl+Shift+S", KeyAction},
		{0x73, Mods{Alt: true}, "Alt+F4", KeyAction},
		{'E', Mods{Win: true}, "Win+E", KeyAction},
		{0x0D, Mods{}, "Enter", KeyAction},
		{0x09, Mods{}, "Tab", KeyNamed},
		{0x09, Mods{Shift: true}, "Shift+Tab", KeyNamed},
		{0x09, Mods{Alt: true}, "Alt+Tab", KeyAction},
		{0x2E, Mods{Ctrl: true, Alt: true}, "Ctrl+Alt+Delete", KeyAction},
		{0x70, Mods{}, "F1", KeyAction},
		{0x7B, Mods{Shift: true}, "Shift+F12", KeyAction},
		{0x10, Mods{Shift: true}, "", KeyModifier},
		{0xA2, Mods{Ctrl: true}, "", KeyModifier},
		{0x5B, Mods{Win: true}, "", KeyModifier},
		{0xBF, Mods{Ctrl: true}, "Ctrl+/", KeyAction},
		{0xE2, Mods{}, "", KeyTyping},
		{0xE2, Mods{Ctrl: true}, "Ctrl+key", KeyAction},
		{0x20, Mods{}, "Space", KeyTyping},
		{0x60, Mods{}, "Num 0", KeyTyping},
	} {
		if name, kind := Combo(c.vk, c.m); name != c.name || kind != c.kind {
			t.Errorf("Combo(%#x, %+v) = %q, %d; want %q, %d", c.vk, c.m, name, kind, c.name, c.kind)
		}
	}
}

func TestKeys(t *testing.T) {
	var k Keys
	if !k.Empty() || k.String() != "" {
		t.Fatalf("empty: %q", k.String())
	}
	for range 5 {
		k.Type()
	}
	k.Press("Tab")
	k.Press("Tab")
	k.Press("Tab")
	k.Type()
	k.Press("Enter")
	if got, want := k.String(), "... Tab x3 ... Enter"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	k.Reset()
	if !k.Empty() {
		t.Error("not empty after Reset")
	}
}

// shot adds a step with a grey screenshot of 640 by 360 to a recording.
func shot(t *testing.T, r *Recording, format string) *Step {
	t.Helper()
	s := &Step{Action: Action{Kind: Click, Button: "Left"}, Text: "Left click", Pending: true}
	r.Add(s)
	f := &Frame{Pix: make([]byte, 640*360*4), Rect: image.Rect(100, 50, 740, 410)}
	for i := range f.Pix {
		f.Pix[i] = 0x80
	}
	if err := r.Shoot(s, f, format); err != nil {
		t.Fatal(err)
	}
	return s
}

// grey tells that a pixel has the colour of the screenshots of shot, also
// after JPEG had its way with it.
func grey(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	near := func(v uint32) bool { return v>>8 > 0x78 && v>>8 < 0x88 }
	return near(r) && near(g) && near(b)
}

func black(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r>>8 < 8 && g>>8 < 8 && b>>8 < 8
}

func TestBoxes(t *testing.T) {
	for _, format := range []string{"png", "jpeg"} {
		r := New("Windows", "psr4win test")
		shot(t, r, format)
		original, _ := r.Step(0)
		if r.AddBox(0, image.Rect(700, 10, 800, 20)) != 0 || r.AddBox(0, image.Rectangle{}) != 0 || r.AddBox(1, image.Rect(0, 0, 9, 9)) != 0 || r.ClearBoxes(0) {
			t.Errorf("%s: added a box outside the screenshot, or removed boxes that are not there", format)
		}
		// The second box sticks out of the screenshot and is cut off.
		one, two := r.AddBox(0, image.Rect(100, 100, 200, 160)), r.AddBox(0, image.Rect(600, 300, 700, 400))
		if one == 0 || two == 0 || one == two {
			t.Fatalf("%s: did not add the boxes", format)
		}
		s, _ := r.Step(0)
		want := []image.Rectangle{image.Rect(100, 100, 200, 160), image.Rect(600, 300, 640, 360)}
		if len(s.Boxes) != 2 || s.Boxes[0] != want[0] || s.Boxes[1] != want[1] || !s.HasMask() {
			t.Fatalf("%s: boxes %v, want %v", format, s.Boxes, want)
		}
		if placed := r.BoxesAt(0); len(placed) != 2 || placed[0] != (Placed{one, want[0]}) || placed[1] != (Placed{two, want[1]}) {
			t.Errorf("%s: placed %v", format, placed)
		}
		if !bytes.Equal(s.Image, original.Image) {
			t.Fatalf("%s: a box changed the screenshot of the step", format)
		}
		data, got, err := s.Shot()
		if err != nil || got != format || bytes.Equal(data, original.Image) {
			t.Fatalf("%s: shot of %s, %v", format, got, err)
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		pic := s.Picture()
		for _, c := range []struct {
			x, y  int
			black bool
		}{{150, 130, true}, {104, 104, true}, {196, 156, true}, {620, 340, true}, {639, 359, true},
			{90, 130, false}, {150, 90, false}, {210, 130, false}, {150, 170, false}, {590, 340, false}, {320, 180, false}} {
			if black(img.At(c.x, c.y)) != c.black || grey(img.At(c.x, c.y)) == c.black {
				t.Errorf("%s: pixel %d,%d of the file: %v, black %v", format, c.x, c.y, img.At(c.x, c.y), c.black)
			}
			if black(pic.At(c.x, c.y)) != c.black {
				t.Errorf("%s: pixel %d,%d of the picture: %v, black %v", format, c.x, c.y, pic.At(c.x, c.y), c.black)
			}
		}
		// The file gets the screenshot with the boxes, not the one of the step.
		var rtf bytes.Buffer
		if err := r.WriteRTF(&rtf, A4); err != nil {
			t.Fatal(err)
		}
		flat := strings.ReplaceAll(rtf.String(), "\r\n", "")
		if !strings.Contains(flat, hex.EncodeToString(data)) || strings.Contains(flat, hex.EncodeToString(original.Image)) {
			t.Errorf("%s: the RTF file does not have the screenshot with the boxes", format)
		}
		if !r.RemoveBox(one, 0) || r.RemoveBox(one, 0) || r.RemoveBox(two, 5) {
			t.Fatalf("%s: did not remove the first box, or removed it twice", format)
		}
		if s, _ = r.Step(0); len(s.Boxes) != 1 || s.Boxes[0] != want[1] {
			t.Fatalf("%s: boxes %v after removing the first", format, s.Boxes)
		}
		if !r.ClearBoxes(0) {
			t.Fatalf("%s: did not remove the boxes", format)
		}
		s, _ = r.Step(0)
		if data, _, _ := s.Shot(); s.HasMask() || !bytes.Equal(data, original.Image) || len(r.boxes) != 0 {
			t.Errorf("%s: the screenshot is not as it was", format)
		}
		// A screenshot that cannot be read is black all over.
		broken := Step{Image: []byte("not a picture"), Format: format, Width: 64, Height: 64, Boxes: want[:1]}
		data, got, err = broken.Shot()
		if err != nil || got != format || bytes.Contains(data, broken.Image) {
			t.Fatalf("%s: an unreadable screenshot with a box: %s, %v", format, got, err)
		}
		if img, _, err := image.Decode(bytes.NewReader(data)); err != nil || img.Bounds().Dx() != 64 || !black(img.At(1, 1)) || !black(img.At(60, 60)) {
			t.Errorf("%s: an unreadable screenshot with a box is not black in the file", format)
		}
		if pic := broken.Picture(); pic == nil || !black(pic.At(1, 1)) || !black(pic.At(60, 60)) {
			t.Errorf("%s: an unreadable screenshot with a box is not shown black", format)
		}
		if pic := (&Step{Image: broken.Image, Format: format, Width: 64, Height: 64}).Picture(); pic != nil {
			t.Errorf("%s: an unreadable screenshot is shown", format)
		}
	}
}

// boxes tells on which steps of a recording there are boxes, as a line
// like "- 1 1 2 -": the number of boxes on the screenshot of each step.
func boxes(r *Recording) string {
	var out []string
	for _, s := range r.Steps() {
		if len(s.Boxes) == 0 {
			out = append(out, "-")
		} else {
			out = append(out, strconv.Itoa(len(s.Boxes)))
		}
	}
	return strings.Join(out, " ")
}

func TestBoxesOverSteps(t *testing.T) {
	r := New("Windows", "psr4win test")
	for range 6 {
		shot(t, r, "png")
	}
	// A step without a screenshot in the middle.
	r.Add(&Step{Action: Action{Kind: Comment, Text: "no screenshot"}})
	shot(t, r, "png")
	check := func(what, want string) {
		t.Helper()
		if got := boxes(r); got != want {
			t.Errorf("%s: boxes %q, want %q", what, got, want)
		}
	}
	// A box is on the step that it is drawn on and on all steps after it.
	a := r.AddBox(2, image.Rect(10, 10, 60, 40))
	check("a box on step 3", "- - 1 1 1 1 - 1")
	b := r.AddBox(4, image.Rect(300, 200, 400, 260))
	check("a second box on step 5", "- - 1 1 2 2 - 2")
	if first, ok := r.FirstStep(a); !ok || first != 2 {
		t.Errorf("first step of the first box: %d, %v", first, ok)
	}
	if first, ok := r.FirstStep(b); !ok || first != 4 {
		t.Errorf("first step of the second box: %d, %v", first, ok)
	}
	if _, ok := r.FirstStep(999); ok {
		t.Error("first step of a box that is not there")
	}
	// It has the same place in every screenshot.
	for i := 2; i < 6; i++ {
		if p := r.BoxesAt(i); len(p) == 0 || p[0] != (Placed{a, image.Rect(10, 10, 60, 40)}) {
			t.Errorf("step %d: %v", i+1, p)
		}
	}
	// Removed on a later step, it stays on the steps before that one.
	if r.RemoveBox(a, 1) || r.RemoveBox(a, 6) {
		t.Error("removed a box from a step that it is not on")
	}
	if !r.RemoveBox(a, 5) {
		t.Fatal("did not remove the box from step 6")
	}
	check("the first box removed from step 6 on", "- - 1 1 2 1 - 1")
	if first, _ := r.FirstStep(a); first != 2 {
		t.Errorf("first step of the first box after removing it later: %d", first)
	}
	// Removed again on an earlier step, it ends there.
	if !r.RemoveBox(a, 3) {
		t.Fatal("did not remove the box from step 4")
	}
	check("the first box removed from step 4 on", "- - 1 - 1 1 - 1")
	// Removed on the step where it begins, it is gone.
	if !r.RemoveBox(a, 2) || len(r.boxes) != 1 {
		t.Fatalf("did not remove the box altogether: %v", r.boxes)
	}
	check("the first box removed", "- - - - 1 1 - 1")
	// Deleting steps does not move a box to other screenshots.
	c := r.AddBox(1, image.Rect(0, 0, 5, 5))
	check("a third box on step 2", "- 1 1 1 2 2 - 2")
	r.RemoveBox(c, 5)
	check("the third box removed from step 6 on", "- 1 1 1 2 1 - 1")
	r.Delete(1) // where the third box begins
	check("step 2 deleted", "- 1 1 2 1 - 1")
	if first, _ := r.FirstStep(c); first != 1 {
		t.Errorf("first step of the third box after its step is deleted: %d", first)
	}
	r.Delete(4) // where the third box ends
	check("step 6 deleted", "- 1 1 2 - 1")
	r.Delete(3) // where the second box begins
	check("step 5 deleted", "- 1 1 - 1")
	if first, _ := r.FirstStep(b); first != 4 {
		t.Errorf("first step of the second box after its step is deleted: %d", first)
	}
	// All boxes off a step, and off the steps after it.
	if !r.ClearBoxes(2) || r.ClearBoxes(2) {
		t.Fatal("did not remove the boxes of step 3, or removed them twice")
	}
	check("the boxes removed from step 3 on", "- 1 - - 1")
	if !r.ClearBoxes(4) || len(r.boxes) != 1 {
		t.Fatalf("did not remove the last box of the second kind: %v", r.boxes)
	}
	check("the boxes removed from the last step", "- 1 - - -")
	// Every one of those edits can be taken back, to none at all.
	for r.CanUndo() {
		r.Undo()
	}
	check("all taken back", "- - - - - - - -")
	if r.Len() != 8 || len(r.boxes) != 0 {
		t.Errorf("%d steps and %d boxes after taking all back", r.Len(), len(r.boxes))
	}
	for r.CanRedo() {
		r.Redo()
	}
	check("all done again", "- 1 - - -")
}

func TestBoxesOnOtherScreens(t *testing.T) {
	// A box is a place on the screen. A screenshot of another part of the
	// screen has it where that place is in it, or not at all.
	r := New("Windows", "psr4win test")
	add := func(area image.Rectangle) {
		s := &Step{Pending: true}
		r.Add(s)
		if err := r.Shoot(s, &Frame{Pix: make([]byte, area.Dx()*area.Dy()*4), Rect: area}, "png"); err != nil {
			t.Fatal(err)
		}
	}
	add(image.Rect(0, 0, 400, 300))       // the screen
	add(image.Rect(100, 50, 300, 250))    // a window on it
	add(image.Rect(400, 0, 800, 300))     // the screen next to it
	add(image.Rect(-400, 0, 0, 300))      // and the one on the other side
	add(image.Rect(150, 100, 1000, 1000)) // a window that the box is half in
	id := r.AddBox(0, image.Rect(120, 80, 200, 140))
	for i, want := range []image.Rectangle{
		image.Rect(120, 80, 200, 140), image.Rect(20, 30, 100, 90), {}, {}, image.Rect(0, 0, 50, 40),
	} {
		var got image.Rectangle
		if p := r.BoxesAt(i); len(p) == 1 && p[0].ID == id {
			got = p[0].Rect
		}
		if got != want {
			t.Errorf("screenshot %d: box at %v, want %v", i+1, got, want)
		}
	}
	// Drawn on the window, it is at the same place of the screen.
	r.ClearBoxes(0)
	r.AddBox(1, image.Rect(0, 0, 10, 10))
	if p := r.BoxesAt(4); len(p) != 0 {
		t.Errorf("a box outside the last screenshot is on it: %v", p)
	}
	r.AddBox(1, image.Rect(100, 100, 150, 150))
	if p := r.BoxesAt(4); len(p) != 1 || p[0].Rect != image.Rect(50, 50, 100, 100) {
		t.Errorf("box in the last screenshot: %v", p)
	}
	if p := r.BoxesAt(0); len(p) != 0 {
		t.Errorf("a box is on a step before the one it was drawn on: %v", p)
	}
}

func TestUndo(t *testing.T) {
	r := New("Windows", "psr4win test")
	shot(t, r, "png")
	shot(t, r, "png")
	shot(t, r, "png")
	texts := func() string {
		var out []string
		for _, s := range r.Steps() {
			text := s.Text
			if len(s.Boxes) > 0 {
				text += " boxes " + strconv.Itoa(len(s.Boxes))
			}
			out = append(out, text)
		}
		return strings.Join(out, "; ")
	}
	if _, ok := r.Undo(); ok || r.CanUndo() || r.CanRedo() {
		t.Fatal("something to undo in a new recording")
	}
	r.Change(r.steps[0], func(s *Step) { s.Text = "one" })
	r.Change(r.steps[1], func(s *Step) { s.Text = "two" })
	r.Change(r.steps[2], func(s *Step) { s.Text = "three" })
	states := []string{texts()}
	var box int
	edits := []func() bool{
		func() bool { return r.SetText(0, "first") },
		func() bool { box = r.AddBox(1, image.Rect(5, 5, 50, 50)); return box != 0 },
		func() bool { return r.AddBox(2, image.Rect(1, 1, 9, 9)) != 0 },
		func() bool { return r.RemoveBox(box, 2) },
		func() bool { return r.Delete(1) },
		func() bool { return r.ClearBoxes(1) },
		func() bool { return r.SetText(1, "last") },
		func() bool { return r.Delete(0) },
		func() bool { return r.Delete(0) },
	}
	about := []int{0, 1, 2, 2, 1, 1, 1, 0, 0}
	for i, edit := range edits {
		if !edit() {
			t.Fatalf("edit %d did nothing", i)
		}
		states = append(states, texts())
	}
	for i, want := range map[int]string{
		3: "first; two boxes 1; three boxes 2",
		4: "first; two boxes 1; three boxes 1",
		5: "first; three boxes 1",
		6: "first; three",
	} {
		if states[i] != want {
			t.Fatalf("after %d edits: %q, want %q", i, states[i], want)
		}
	}
	if r.Len() != 0 || states[len(states)-1] != "" {
		t.Fatalf("after all edits: %q", texts())
	}
	// An edit that changes nothing is not an edit.
	if r.SetText(0, "x") || r.Delete(0) || r.AddBox(0, image.Rect(1, 1, 9, 9)) != 0 || len(r.undo) != len(edits) {
		t.Fatal("an edit of a step that is not there")
	}
	// All the way back, all the way forward and back again.
	for round := range 3 {
		back := round != 1
		for n := range edits {
			i := len(edits) - 1 - n // the edit that is taken back
			step, want := r.Undo, states[i]
			if !back {
				i = n
				step, want = r.Redo, states[i+1]
			}
			at, ok := step()
			if !ok || texts() != want {
				t.Fatalf("round %d, edit %d: %q, want %q", round, i, texts(), want)
			}
			if wantAt := min(about[i], r.Len()-1); at != wantAt {
				t.Errorf("round %d, edit %d: about step %d, want %d", round, i, at, wantAt)
			}
		}
		if back && (r.CanUndo() || !r.CanRedo()) || !back && (!r.CanUndo() || r.CanRedo()) {
			t.Fatalf("round %d: undo %v, redo %v", round, r.CanUndo(), r.CanRedo())
		}
	}
	// A new edit after going back forgets what was taken back.
	r.Redo()
	r.Redo()
	if !r.SetText(2, "other") || r.CanRedo() {
		t.Fatal("redo after a new edit")
	}
	if got, want := texts(), "first; two boxes 1; other boxes 1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	r.Undo()
	if got, want := texts(), states[2]; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestVideo(t *testing.T) {
	r := New("Windows", "psr4win test")
	// Steps at 0:02, 0:03 and 0:20, the last without a screenshot, and the
	// second and third in the same millisecond once more.
	for i, at := range []time.Duration{2 * time.Second, 3 * time.Second, 20 * time.Second} {
		s := &Step{Time: r.Started().Add(at), Text: "Step number " + strconv.Itoa(i+1) + "\r\nof three", Pending: i < 2}
		r.Add(s)
		if i < 2 {
			f := &Frame{Pix: make([]byte, 320*200*4), Rect: image.Rect(0, 0, 320, 200)}
			for k := range f.Pix {
				f.Pix[k] = 0x80
			}
			if err := r.Shoot(s, f, "png"); err != nil {
				t.Fatal(err)
			}
		}
	}
	r.AddBox(1, image.Rect(100, 50, 200, 100))
	r.Stop() // right away: the last step is still shown for a while

	// The video goes as the recording went.
	list := r.Steps()
	all := scenes(list, 0)
	for i, want := range [][2]time.Duration{{2 * time.Second, time.Second}, {3 * time.Second, 17 * time.Second}, {20 * time.Second, 3 * time.Second}} {
		if all[i].begin != want[0] || all[i].length != want[1] || all[i].number != i+1 {
			t.Errorf("step %d begins at %v for %v, want %v", i+1, all[i].begin, all[i].length, want)
		}
	}
	// A recording that went on after the last step, and steps at the same
	// moment, of which each gets a millisecond.
	list[2].At = list[1].At + 300*time.Microsecond
	all = scenes(list, 30*time.Second)
	if all[1].length != time.Millisecond || all[2].begin != 3001*time.Millisecond || all[2].length != 26999*time.Millisecond {
		t.Errorf("steps at the same moment: %v for %v, then %v for %v", all[1].begin, all[1].length, all[2].begin, all[2].length)
	}

	// The text of a step above its screenshot, here as a red bar.
	var headings []string
	caption := func(heading, text string, w, h int) *image.RGBA {
		headings = append(headings, heading+" | "+text)
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{0xC0, 0, 0, 0xFF}), image.Point{}, draw.Src)
		return img
	}
	path := filepath.Join(t.TempDir(), "steps.mp4")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.WriteMP4(f, caption); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if len(headings) != 4 || !strings.HasPrefix(headings[0], "Recorded Steps | Recorded on ") || !strings.Contains(headings[0], ", 3 steps.") ||
		headings[2] != "Step 2 of 3  ·  0:03 | Step number 2\r\nof three" {
		t.Errorf("captions: %q", headings)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg to play the video with")
	}
	// The title and the three steps, 320 by 200 with 72 for the text above.
	raw, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-f", "rawvideo", "-pix_fmt", "rgb24", "-fps_mode", "passthrough", "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The last one comes twice: once more just before the end.
	const w, h = 320, 272
	if len(raw) != 5*w*h*3 {
		t.Fatalf("%d bytes of pictures, want 5 of %d by %d", len(raw), w, h)
	}
	if !bytes.Equal(raw[3*w*h*3:4*w*h*3], raw[4*w*h*3:]) {
		t.Error("the last picture is not the one before it once more")
	}
	near := func(frame, x, y int, c color.RGBA) bool {
		p := raw[frame*w*h*3+(y*w+x)*3:]
		d := func(a, b byte) bool { return int(a)-int(b) < 6 && int(b)-int(a) < 6 }
		return d(p[0], c.R) && d(p[1], c.G) && d(p[2], c.B)
	}
	red, grey, dark, black := color.RGBA{0xC0, 0, 0, 0xFF}, color.RGBA{0x80, 0x80, 0x80, 0xFF}, color.RGBA{0x20, 0x20, 0x20, 0xFF}, color.RGBA{0, 0, 0, 0xFF}
	for _, c := range []struct {
		frame, x, y int
		want        color.RGBA
	}{
		{0, 10, 10, red}, {0, 10, 80, dark}, {0, 150, 72 + 75, dark},
		{1, 10, 10, red}, {1, 10, 80, grey}, {1, 150, 72 + 75, grey}, {1, 310, 265, grey},
		{2, 10, 10, red}, {2, 10, 80, grey}, {2, 150, 72 + 75, black}, {2, 104, 72 + 54, black}, {2, 90, 72 + 75, grey},
		{3, 10, 10, red}, {3, 10, 80, dark}, {3, 150, 72 + 75, dark},
	} {
		if !near(c.frame, c.x, c.y, c.want) {
			p := raw[c.frame*w*h*3+(c.y*w+c.x)*3:]
			t.Errorf("picture %d at %d,%d: %v, want %v", c.frame+1, c.x, c.y, p[:3], c.want)
		}
	}
	// The texts are in the video as subtitles, at the times of the steps.
	srt, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-map", "0:s:0", "-f", "srt", "-").CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg cannot read the subtitles: %v\n%s", err, srt)
	}
	plain := regexp.MustCompile(`<[^>]*>|\r`).ReplaceAllString(string(srt), "")
	for _, part := range []string{"00:00:00,000 --> 00:00:02,000\nRecorded on ", "00:00:02,000 --> 00:00:03,000\nStep 1: Step number 1 of three\n",
		"00:00:03,000 --> 00:00:20,000\nStep 2: Step number 2 of three\n", "00:00:20,000 --> 00:00:22,900\nStep 3: Step number 3 of three\n",
		"00:00:22,900 --> 00:00:23,000\nStep 3: Step number 3 of three\n"} {
		if !strings.Contains(plain, part) {
			t.Errorf("the subtitles do not have %q:\n%s", part, plain)
		}
	}
	if probe, err := exec.LookPath("ffprobe"); err == nil {
		out, _ := exec.Command(probe, "-v", "error", "-show_entries", "format=duration:chapter=start_time:chapter_tags=title",
			"-of", "default=noprint_wrappers=1", path).CombinedOutput()
		for _, part := range []string{"duration=23.000000", "start_time=0.000000", "TAG:title=Recorded Steps", "start_time=2.000000",
			"start_time=3.000000", "start_time=20.000000", "TAG:title=Step 2: Step number 2 of three"} {
			if !strings.Contains(string(out), part) {
				t.Errorf("ffprobe does not tell %q:\n%s", part, out)
			}
		}
	}

	// Without steps the video is the title.
	empty := New("Windows", "psr4win test")
	empty.Stop()
	f, _ = os.Create(path)
	if err := empty.WriteMP4(f, nil); err != nil {
		t.Errorf("a video of no steps: %v", err)
	}
	f.Close()
}

func TestFile(t *testing.T) {
	r := New("Windows 11 (build 26100)", "psr4win 1.2.3")
	shot(t, r, "png")
	shot(t, r, "jpeg")
	r.Add(&Step{Time: r.Started().Add(5 * time.Second), Action: Action{Kind: Comment, Text: "what\nis wrong"}, Text: "Comment: what is wrong"})
	late := &Step{Time: r.Started().Add(7 * time.Second), Text: "Mouse wheel down", Note: "There is no screenshot.",
		Action: Action{Kind: Wheel, Wheel: "down"},
		Target: Target{Name: "List", Type: "list", Class: "SysListView32", ID: "1001", Window: "Files — café", WindowClass: "CabinetWClass",
			Program: "explorer.exe", Product: "Windows Explorer", Version: "10.0.26100.1", X: -20, Y: 300, Pointer: true}}
	r.Add(late)
	keys := &Step{Time: r.Started().Add(8 * time.Second), Action: Action{Kind: Keyboard, Keys: `"a" Enter`}, Pending: true}
	r.Add(keys)
	if err := r.Shoot(keys, &Frame{Pix: make([]byte, 100*60*4), Rect: image.Rect(-300, 40, -200, 100)}, "png"); err != nil {
		t.Fatal(err)
	}
	r.Describe(keys, func(*Step) {})
	a := r.AddBox(0, image.Rect(110, 60, 150, 90))
	r.AddBox(1, image.Rect(0, 0, 9, 9))
	r.RemoveBox(a, 1)
	r.SetText(1, "Typed the name")
	r.Stop()

	var file bytes.Buffer
	if err := r.Save(&file); err != nil {
		t.Fatal(err)
	}
	got, err := Open(bytes.NewReader(file.Bytes()), int64(file.Len()))
	if err != nil {
		t.Fatal(err)
	}
	// The recording is as it was, apart from the edits that could be taken
	// back, which are not in the file.
	if !got.started.Equal(r.started) || !got.stopped.Equal(r.stopped) || got.system != r.system || got.program != r.program {
		t.Errorf("the recording: %v, %v, %q, %q", got.started, got.stopped, got.system, got.program)
	}
	if got.CanUndo() || got.CanRedo() || !r.CanUndo() {
		t.Error("a recording that was opened has edits to take back")
	}
	want, have := r.Steps(), got.Steps()
	if len(have) != len(want) {
		t.Fatalf("%d steps, want %d", len(have), len(want))
	}
	for i := range want {
		w, h := want[i], have[i]
		if !h.Time.Equal(w.Time) || h.At != w.At.Truncate(time.Millisecond) || !bytes.Equal(h.Image, w.Image) || !slices.Equal(h.Boxes, w.Boxes) {
			t.Errorf("step %d: time %v at %v, %d bytes, boxes %v; want %v at %v, %d bytes, boxes %v", i+1,
				h.Time, h.At, len(h.Image), h.Boxes, w.Time, w.At, len(w.Image), w.Boxes)
		}
		// The rest, field by field.
		w.Time, h.Time, w.At, h.At, w.Image, h.Image, w.Boxes, h.Boxes = time.Time{}, time.Time{}, 0, 0, nil, nil, nil, nil
		if !reflect.DeepEqual(w, h) {
			t.Errorf("step %d:\n got %+v\nwant %+v", i+1, h, w)
		}
	}
	if got, want := boxes(got), "1 1 - - -"; got != want {
		t.Errorf("boxes %q, want %q", got, want)
	}
	if got, want := boxes(r), "1 1 - - -"; got != want {
		t.Errorf("boxes of the recording itself %q, want %q", got, want)
	}
	// It can be edited on: a new box gets a number of its own.
	if id := got.AddBox(0, image.Rect(1, 1, 5, 5)); id == 0 || id == a || !got.CanUndo() {
		t.Errorf("a new box in a recording that was opened: %d", id)
	}
	if b := got.BoxesAt(0); len(b) != 2 || b[0].ID == b[1].ID {
		t.Errorf("boxes on the first step: %v", b)
	}

	// The file is a ZIP file with the list and the screenshots as files.
	z, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if got, want := strings.Join(names, " "), "00001.png 00002.jpg 00005.png recording.json"; got != want {
		t.Errorf("files %q, want %q", got, want)
	}

	// What is not a recording is not opened.
	rezip := func(change func(name string, data []byte) (string, []byte)) []byte {
		var out bytes.Buffer
		w := zip.NewWriter(&out)
		for _, f := range z.File {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			rc.Close()
			if name, data := change(f.Name, data); name != "" {
				fw, _ := w.Create(name)
				fw.Write(data)
			}
		}
		w.Close()
		return out.Bytes()
	}
	list := func(old, new string) []byte {
		return rezip(func(name string, data []byte) (string, []byte) {
			if name == fileList {
				if !bytes.Contains(data, []byte(old)) {
					t.Fatalf("the list has no %q", old)
				}
				data = bytes.Replace(data, []byte(old), []byte(new), 1)
			}
			return name, data
		})
	}
	for what, data := range map[string][]byte{
		"an empty file":              nil,
		"a text file":                []byte("Recorded Steps"),
		"a ZIP file of other things": rezip(func(name string, data []byte) (string, []byte) { return "x" + name, data }),
		"a list of another program":  list(`"format": "psr4win recording"`, `"format": "something else"`),
		"a list that is no JSON":     list(`"format"`, `format`),
		"a newer version":            list(`"version": 1`, `"version": 2`),
		"a kind that is not known":   list(`"kind": "wheel"`, `"kind": "jump"`),
		"steps in another order":     list(`"id": 2`, `"id": 1`),
		"a box of no step":           list(`"from": 1`, `"from": 0`),
		"a screenshot that is gone": rezip(func(name string, data []byte) (string, []byte) {
			if name == "00002.jpg" {
				return "", nil
			}
			return name, data
		}),
		"a screenshot that is no picture": rezip(func(name string, data []byte) (string, []byte) {
			if name == "00001.png" {
				return name, []byte("<script>alert(1)</script>")
			}
			return name, data
		}),
	} {
		if r, err := Open(bytes.NewReader(data), int64(len(data))); err == nil {
			t.Errorf("opened %s: %d steps", what, r.Len())
		}
	}
	// And a list that changed in what it may: that is opened.
	data := list(`"text": "Typed the name"`, `"text": "Typed another name"`)
	other, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := other.Step(1); s.Text != "Typed another name" || !s.Edited {
		t.Errorf("step 2 of a list that was changed: %q", s.Text)
	}
}

func TestVideoSize(t *testing.T) {
	for _, c := range []struct {
		w, h             int
		caption          bool
		width, height    int
		captionH, shrink int
	}{
		{1280, 800, true, 1280, 890, 90, 1},
		{1280, 800, false, 1280, 800, 0, 1},
		{1919, 1079, true, 1920, 1216, 136, 1},
		{321, 201, true, 322, 274, 72, 1},
		{3840, 2160, true, 3840, 2380, 220, 1},
		{0, 0, true, 1280, 810, 90, 1},
		// Two screens of 4K next to each other are more than a video can be.
		{7680, 2160, true, 3840, 1300, 220, 2},
	} {
		width, height, captionH, shrink := videoSize(c.w, c.h, c.caption)
		if width != c.width || height != c.height || captionH != c.captionH || shrink != c.shrink {
			t.Errorf("videoSize(%d, %d, %v) = %d, %d, %d, %d; want %d, %d, %d, %d", c.w, c.h, c.caption,
				width, height, captionH, shrink, c.width, c.height, c.captionH, c.shrink)
		}
	}
	// Made smaller, a picture is the average of its pixels.
	src := image.NewRGBA(image.Rect(0, 0, 5, 3))
	for i := range src.Pix {
		src.Pix[i] = byte(i % 4 * 60)
	}
	src.SetRGBA(0, 0, color.RGBA{200, 0, 0, 255})
	src.SetRGBA(1, 0, color.RGBA{0, 100, 0, 255})
	src.SetRGBA(0, 1, color.RGBA{0, 0, 40, 255})
	src.SetRGBA(1, 1, color.RGBA{0, 0, 0, 255})
	dst := smaller(src, 2)
	if dst.Rect != image.Rect(0, 0, 3, 2) || dst.RGBAAt(0, 0) != (color.RGBA{50, 25, 10, 255}) {
		t.Errorf("smaller: %v, first pixel %v", dst.Rect, dst.RGBAAt(0, 0))
	}
	if smaller(src, 1) != src {
		t.Error("smaller by 1 is another picture")
	}
}

func TestKeysText(t *testing.T) {
	var k Keys
	k.Text("")
	if !k.Empty() || k.Typing() || k.Erase() {
		t.Fatal("empty text is typing")
	}
	// Text that is sealed to be shown, with what Backspace took out of it.
	k.Text("helo")
	k.Text("o")
	if !k.Typing() || !k.Erase() || !k.Erase() {
		t.Fatal("no typing to erase")
	}
	k.Text("lo wörld")
	if got, want := k.String(), "..."; got != want {
		t.Errorf("typing that goes on: got %q, want %q", got, want)
	}
	k.Seal(true)
	k.Press("Tab")
	// A password: sealed not to be shown.
	k.Text("secret")
	k.Seal(false)
	k.Press("Tab")
	// Typing that nobody sealed is not shown either.
	k.Text("forgotten")
	k.Press("Enter")
	if got, want := k.String(), `"hello wörld" Tab ... Tab ... Enter`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if k.Typing() || k.Erase() {
		t.Error("typing after a key")
	}

	// Backspace takes the typing away, and then is a key.
	k.Reset()
	k.Text("ab")
	if !k.Erase() || !k.Erase() || k.Erase() || !k.Empty() {
		t.Error("erasing all typing does not leave it empty")
	}
	k.Press("Backspace")
	k.Text("c")
	k.Seal(true)
	if got, want := k.String(), `Backspace "c"`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	// Typing that is not shown, of two kinds, is one run of dots.
	k.Reset()
	k.Text("a")
	k.Type()
	k.Type()
	k.Text("b")
	k.Seal(false)
	k.Text(`say "hi" `)
	k.Seal(true)
	if got, want := k.String(), `... "say "hi" "`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTypes(t *testing.T) {
	for id, want := range map[int]string{50000: "button", 50004: "edit box", 50011: "menu item", 50032: "window", 50040: "app bar", 50041: "", 49999: "", 0: ""} {
		if got := ControlType(id); got != want {
			t.Errorf("ControlType(%d) = %q, want %q", id, got, want)
		}
	}
	for id, want := range map[int]string{1: "title bar", 10: "", 12: "menu item", 42: "edit box", 43: "button", 64: "tree button", 0: "", 65: ""} {
		if got := Role(id); got != want {
			t.Errorf("Role(%d) = %q, want %q", id, got, want)
		}
	}
	if len(controlTypes) != 41 || len(roles) != 64 {
		t.Errorf("%d control types and %d roles, want 41 and 64", len(controlTypes), len(roles))
	}
	for class, want := range map[string]string{"Button": "button", "Edit": "edit box", "RichEdit50W": "edit box", "#32768": "menu", "Notepad": ""} {
		if got := ClassType(class); got != want {
			t.Errorf("ClassType(%q) = %q, want %q", class, got, want)
		}
	}
}

// testFrame is a frame at 100, 50 on the screen, 40 by 20 pixels, in which
// the pixel at x, y is blue x, green y and red 200.
func testFrame() *Frame {
	f := &Frame{Rect: image.Rect(100, 50, 140, 70)}
	f.Pix = make([]byte, 40*20*4)
	for y := range 20 {
		for x := range 40 {
			i := (y*40 + x) * 4
			f.Pix[i], f.Pix[i+1], f.Pix[i+2] = byte(x), byte(y), 200
		}
	}
	return f
}

func TestFrameImage(t *testing.T) {
	f := testFrame()
	img := f.Image()
	if img.Rect != image.Rect(0, 0, 40, 20) {
		t.Fatalf("rect %v", img.Rect)
	}
	if got, want := img.RGBAAt(7, 3), (color.RGBA{200, 3, 7, 255}); got != want {
		t.Errorf("pixel %v, want %v", got, want)
	}
	if !img.Opaque() {
		t.Error("the picture is not opaque")
	}

	// A mark of 2 pixels around 110..120, 55..60 on the screen: that is
	// around 10..20, 5..10 in the picture.
	img = f.Image(Mark{Rect: image.Rect(110, 55, 120, 60), Width: 2})
	for _, p := range []image.Point{{8, 3}, {9, 4}, {21, 11}, {8, 7}, {21, 7}, {15, 3}, {15, 11}} {
		if img.RGBAAt(p.X, p.Y) != MarkColor {
			t.Errorf("no mark at %v", p)
		}
	}
	for _, p := range []image.Point{{10, 5}, {19, 9}, {7, 7}, {22, 7}, {15, 2}, {15, 12}} {
		if img.RGBAAt(p.X, p.Y) == MarkColor {
			t.Errorf("mark at %v", p)
		}
	}
	// A mark that is partly, or all, off the picture must not panic.
	f.Image(Mark{Rect: image.Rect(90, 40, 105, 55), Width: 3}, Mark{Rect: image.Rect(500, 500, 600, 600), Width: 3})
}

func TestFrameCrop(t *testing.T) {
	f := testFrame()
	c := f.Crop(image.Rect(110, 55, 500, 500))
	if c.Rect != image.Rect(110, 55, 140, 70) || len(c.Pix) != 30*15*4 {
		t.Fatalf("rect %v, %d bytes", c.Rect, len(c.Pix))
	}
	if got, want := c.Image().RGBAAt(0, 0), (color.RGBA{200, 5, 10, 255}); got != want {
		t.Errorf("pixel %v, want %v", got, want)
	}
	if got, want := c.Image().RGBAAt(29, 14), (color.RGBA{200, 19, 39, 255}); got != want {
		t.Errorf("pixel %v, want %v", got, want)
	}
	if f.Crop(f.Rect) != f || f.Crop(image.Rect(0, 0, 10, 10)) != f || f.Crop(image.Rect(0, 0, 1000, 1000)) != f {
		t.Error("a crop to all or nothing is not the frame itself")
	}
}

func TestMarkFits(t *testing.T) {
	f := &Frame{Rect: image.Rect(0, 0, 1000, 1000)}
	at := image.Pt(500, 500)
	for _, c := range []struct {
		r    image.Rectangle
		want bool
	}{
		{image.Rect(450, 480, 550, 520), true},
		{image.Rect(499, 499, 501, 501), false}, // a speck
		{image.Rect(600, 600, 700, 700), false}, // not at the pointer
		{image.Rect(0, 0, 1000, 1000), false},   // all of it
		{image.Rect(100, 100, 900, 900), false}, // most of it
		{image.Rect(200, 200, 800, 800), true},
		{image.Rect(-5000, 400, 5000, 600), true}, // wider than the screenshot
	} {
		if got := f.MarkFits(c.r, at); got != c.want {
			t.Errorf("MarkFits(%v) = %v", c.r, got)
		}
	}
}

func TestEncode(t *testing.T) {
	img := testFrame().Image()
	data, err := Encode(img, "png")
	if err != nil {
		t.Fatal(err)
	}
	back, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := back.At(7, 3).RGBA(); r>>8 != 200 || g>>8 != 3 || b>>8 != 7 {
		t.Errorf("png pixel %d %d %d", r>>8, g>>8, b>>8)
	}
	data, err = Encode(img, "jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 40 || cfg.Height != 20 {
		t.Errorf("jpeg %v %v", cfg, err)
	}
}

// testRecording has three steps: a click with a PNG screenshot, keyboard
// input with a JPEG one and a comment without.
func testRecording(t *testing.T) *Recording {
	t.Helper()
	r := New("Windows 11 (build 26100)", "psr4win 1.2.3")
	add := func(a Action, tg Target) *Step {
		s := &Step{Time: r.Started(), Action: a, Target: tg, Text: Describe(a, tg), Pending: true}
		r.Add(s)
		return s
	}
	click := add(Action{Kind: Click, Button: "Left"}, Target{Name: "Save <now> & \"exit\"", Type: "button",
		Class: "Button", ID: "btnSave", Window: "Editor {1} \\ café", WindowClass: "EditorWnd",
		Program: "editor.exe", Product: "Editor", Version: "2.0", X: 115, Y: 57, Pointer: true})
	if err := r.Shoot(click, testFrame(), "png", Mark{Rect: image.Rect(110, 55, 120, 60), Width: 2}); err != nil {
		t.Fatal(err)
	}
	keys := add(Action{Kind: Keyboard, Keys: "... Enter"}, Target{Window: "Editor"})
	if err := r.Shoot(keys, testFrame(), "jpeg"); err != nil {
		t.Fatal(err)
	}
	comment := add(Action{Kind: Comment, Text: "It should not close."}, Target{})
	r.Change(comment, func(s *Step) { s.Pending, s.Note = false, "No screenshot." })
	r.Stop()
	return r
}

func TestRecording(t *testing.T) {
	r := testRecording(t)
	if r.Len() != 3 || r.Pending() != 0 || r.Size() == 0 {
		t.Fatalf("%d steps, %d pending, %d bytes", r.Len(), r.Pending(), r.Size())
	}
	s, ok := r.Step(0)
	if !ok || s.Format != "png" || s.Width != 40 || s.Height != 20 || s.Image == nil {
		t.Fatalf("step 0: %+v", s)
	}
	if _, ok := r.Step(3); ok {
		t.Error("there is a step 3")
	}
	r.SetText(1, "Typed the name")
	if s, _ := r.Step(1); s.Text != "Typed the name" || !s.Edited {
		t.Errorf("step 1: %q", s.Text)
	}
	// Text that the user wrote survives a new description.
	steps := r.steps
	r.Describe(steps[1], func(s *Step) { s.Target.Window = "Other" })
	r.Describe(steps[0], func(s *Step) { s.Action.Kind = DoubleClick })
	if s, _ := r.Step(1); s.Text != "Typed the name" {
		t.Errorf("step 1: %q", s.Text)
	}
	if s, _ := r.Step(0); !strings.HasPrefix(s.Text, "Left double click on ") {
		t.Errorf("step 0: %q", s.Text)
	}

	r.Delete(0)
	r.Delete(7)
	if s, _ := r.Step(0); r.Len() != 2 || s.Text != "Typed the name" {
		t.Errorf("after Delete: %d steps, first %q", r.Len(), s.Text)
	}
}

func TestWriteRTF(t *testing.T) {
	r := testRecording(t)
	var buf bytes.Buffer
	if err := r.WriteRTF(&buf, Letter); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		`{\rtf1\ansi`, `\paperw15840\paperh12240\landscape`, `\b Recorded Steps\b0`,
		`Left click on "Save <now> & "exit"" (button) in window "Editor \{1\} \\ caf\u233?"`,
		`{\pict\pngblip\picw40\pich20\picwgoal600\pichgoal300`,
		`{\pict\jpegblip\picw40\pich20\picwgoal600\pichgoal300`,
		`Comment: It should not close.`, `\i No screenshot.\i0`,
		`\b Additional details\b0`, `Program\cf0\tab Editor 2.0 (editor.exe)`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the RTF lacks %s", want)
		}
	}
	if !strings.HasSuffix(out, "}\r\n") || strings.Count(out, "{")-strings.Count(out, `\{`) != strings.Count(out, "}")-strings.Count(out, `\}`) {
		t.Error("the braces of the RTF do not match")
	}
	// The screenshots are whole in the file, as hex digits.
	picts := regexp.MustCompile(`(?s)\\pichgoal\d+\r\n([0-9a-f\r\n]+)\}`).FindAllStringSubmatch(out, -1)
	if len(picts) != 2 {
		t.Fatalf("%d pictures", len(picts))
	}
	for i, p := range picts {
		data, err := hex.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(p[1]))
		step, _ := r.Step(i)
		if err != nil || !bytes.Equal(data, step.Image) {
			t.Errorf("picture %d is not the one of the step: %v", i+1, err)
		}
	}
}

func TestFit(t *testing.T) {
	for _, c := range [][6]int{
		{600, 300, 1000, 1000, 600, 300},    // fits
		{2000, 1000, 1000, 1000, 1000, 500}, // too wide
		{1000, 2000, 1000, 1000, 500, 1000}, // too high
		{4000, 3000, 1000, 500, 666, 500},   // both
		{28800, 16200, 15398, 8066, 14340, 8066},
	} {
		if w, h := fit(c[0], c[1], c[2], c[3]); w != c[4] || h != c[5] {
			t.Errorf("fit(%d, %d, %d, %d) = %d, %d; want %d, %d", c[0], c[1], c[2], c[3], w, h, c[4], c[5])
		}
	}
}

func TestSummary(t *testing.T) {
	r := New("", "psr4win dev")
	in, steps := r.export()
	if got := in.summary(len(steps)); !regexp.MustCompile(`^Recorded on \d+ \w+ \d{4} from \d\d:\d\d:\d\d to \d\d:\d\d:\d\d, 0 steps\.$`).MatchString(got) {
		t.Errorf("summary %q", got)
	}
	if got := in.summary(1); !strings.HasSuffix(got, ", 1 step.") {
		t.Errorf("summary %q", got)
	}
}
