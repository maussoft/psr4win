package steps

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"testing"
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
		{Action{Kind: Click, Button: "Left"}, with("File", "menu item"), `Left click on "File" (menu item) in "Untitled - Notepad"`},
		{Action{Kind: Click, Button: "Right"}, with("", "edit box"), `Right click on an edit box in "Untitled - Notepad"`},
		{Action{Kind: Click, Button: "Left"}, with("", "pane"), `Left click in "Untitled - Notepad"`},
		{Action{Kind: Click, Button: "Left"}, with("OK", ""), `Left click on "OK" in "Untitled - Notepad"`},
		{Action{Kind: DoubleClick, Button: "Left"}, with("report.txt", "list item"), `Left double click on "report.txt" (list item) in "Untitled - Notepad"`},
		{Action{Kind: DragStart, Button: "Left"}, with("", "scroll bar"), `Left mouse drag start on a scroll bar in "Untitled - Notepad"`},
		{Action{Kind: DragEnd, Button: "Left"}, notepad, `Left mouse drag end in "Untitled - Notepad"`},
		{Action{Kind: Wheel, Wheel: "down"}, notepad, `Mouse wheel down in "Untitled - Notepad"`},
		{Action{Kind: Keyboard, Keys: "... Enter"}, notepad, `Keyboard input in "Untitled - Notepad" [... Enter]`},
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
	} {
		if got := Describe(c.a, c.t); got != c.want {
			t.Errorf("Describe(%+v, %+v)\n got %s\nwant %s", c.a, c.t, got, c.want)
		}
	}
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
		if r.AddBox(0, image.Rect(700, 10, 800, 20)) || r.AddBox(0, image.Rectangle{}) || r.AddBox(1, image.Rect(0, 0, 9, 9)) || r.ClearBoxes(0) {
			t.Errorf("%s: added a box outside the screenshot, or removed boxes that are not there", format)
		}
		// The second box sticks out of the screenshot and is cut off.
		if !r.AddBox(0, image.Rect(100, 100, 200, 160)) || !r.AddBox(0, image.Rect(600, 300, 700, 400)) {
			t.Fatalf("%s: did not add the boxes", format)
		}
		s, _ := r.Step(0)
		want := []image.Rectangle{image.Rect(100, 100, 200, 160), image.Rect(600, 300, 640, 360)}
		if len(s.Boxes) != 2 || s.Boxes[0] != want[0] || s.Boxes[1] != want[1] || !s.HasMask() {
			t.Fatalf("%s: boxes %v, want %v", format, s.Boxes, want)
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
		// The files get the screenshot with the boxes, not the one of the step.
		var html, rtf bytes.Buffer
		if err := r.WriteHTML(&html); err != nil {
			t.Fatal(err)
		}
		if err := r.WriteRTF(&rtf, A4); err != nil {
			t.Fatal(err)
		}
		enc := base64.StdEncoding.EncodeToString
		if !strings.Contains(html.String(), enc(data)) || strings.Contains(html.String(), enc(original.Image)) {
			t.Errorf("%s: the HTML file does not have the screenshot with the boxes", format)
		}
		flat := strings.ReplaceAll(rtf.String(), "\r\n", "")
		if !strings.Contains(flat, hex.EncodeToString(data)) || strings.Contains(flat, hex.EncodeToString(original.Image)) {
			t.Errorf("%s: the RTF file does not have the screenshot with the boxes", format)
		}
		if !r.ClearBoxes(0) {
			t.Fatalf("%s: did not remove the boxes", format)
		}
		s, _ = r.Step(0)
		if data, _, _ := s.Shot(); s.HasMask() || !bytes.Equal(data, original.Image) {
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
	edits := []func() bool{
		func() bool { return r.SetText(0, "first") },
		func() bool { return r.AddBox(1, image.Rect(5, 5, 50, 50)) },
		func() bool { return r.AddBox(2, image.Rect(1, 1, 9, 9)) },
		func() bool { return r.AddBox(2, image.Rect(20, 20, 30, 30)) },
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
	if got, want := states[4], "first; two boxes 1; three boxes 2"; got != want {
		t.Fatalf("after four edits: %q, want %q", got, want)
	}
	if r.Len() != 0 || states[len(states)-1] != "" {
		t.Fatalf("after all edits: %q", texts())
	}
	// An edit that changes nothing is not an edit.
	if r.SetText(0, "x") || r.Delete(0) || r.AddBox(0, image.Rect(1, 1, 9, 9)) || len(r.undo) != len(edits) {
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
	if got, want := texts(), "first; two boxes 1; other"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	r.Undo()
	if got, want := texts(), states[2]; got != want {
		t.Errorf("got %q, want %q", got, want)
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

func TestWriteHTML(t *testing.T) {
	r := testRecording(t)
	var buf bytes.Buffer
	if err := r.WriteHTML(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"<!DOCTYPE html>", "<title>Recorded Steps</title>", `content="psr4win 1.2.3"`,
		"3 steps. Windows 11 (build 26100).",
		`<h2>Step 1 <span>`,
		`Left click on &#34;Save &lt;now&gt; &amp; &#34;exit&#34;&#34; (button) in &#34;Editor {1} \ café&#34;`,
		`<div class="step comment" id="step3">`, "<p>Comment: It should not close.</p>",
		`<p class="none">No screenshot.</p>`,
		"<h2 class=\"more\">Additional details</h2>",
		"<tr><th>Program</th><td>Editor 2.0 (editor.exe)</td></tr>",
		"<tr><th>Window</th><td>Editor {1} \\ café (class EditorWnd)</td></tr>",
		"<tr><th>Automation ID</th><td>btnSave</td></tr>",
		"<tr><th>Pointer</th><td>115, 57</td></tr>",
		"<tr><th>Screenshot</th><td>40 x 20</td></tr>",
		"</html>\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the HTML lacks %s", want)
		}
	}
	if strings.Contains(out, "<script") {
		t.Error("the HTML has a script")
	}
	// The screenshots are whole in the file.
	urls := regexp.MustCompile(`src="data:image/(png|jpeg);base64,([A-Za-z0-9+/=]+)"`).FindAllStringSubmatch(out, -1)
	if len(urls) != 2 || urls[0][1] != "png" || urls[1][1] != "jpeg" {
		t.Fatalf("%d data URLs", len(urls))
	}
	for i, u := range urls {
		data, err := base64.StdEncoding.DecodeString(u[2])
		step, _ := r.Step(i)
		if err != nil || !bytes.Equal(data, step.Image) {
			t.Errorf("screenshot %d is not the one of the step: %v", i+1, err)
		}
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
		`Left click on "Save <now> & "exit"" (button) in "Editor \{1\} \\ caf\u233?"`,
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
