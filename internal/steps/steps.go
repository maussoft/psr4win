// Package steps is the recording of psr4win: the steps with their
// descriptions and screenshots, and the HTML and RTF files that are made of
// them. It has no user interface and is tested on any platform.
package steps

import (
	"fmt"
	"image"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Title is the title of a recording in the files that are made of it.
const Title = "Recorded Steps"

// Kind is the kind of thing the user did in a step.
type Kind int

const (
	Click Kind = iota
	DoubleClick
	DragStart
	DragEnd
	Wheel
	Keyboard
	Comment
)

// Action is what the user did.
type Action struct {
	Kind   Kind
	Button string // of the mouse: "Left", "Right", "Middle", "Back" or "Forward"
	Wheel  string // the direction of the wheel: "up", "down", "left" or "right"
	Keys   string // the keys of keyboard input, like "... Enter"
	Text   string // the text of a comment
}

// Target is what the action was done to: the element under the pointer,
// in a window, of a program. Every field can be empty.
type Target struct {
	Name  string // of the element: "Save"
	Type  string // of the element: "button"
	Class string // the window class of the control
	ID    string // the automation id of the element

	Window      string // the title of the window
	WindowClass string

	Program string // the file name of the program: "notepad.exe"
	Product string // what the program calls itself: "Notepad"
	Version string // of the program

	X, Y    int  // the pointer, on the screen
	Pointer bool // X and Y are set
}

// Step is one step of the recording.
type Step struct {
	ID     int           // counts up with the steps as they are recorded
	At     time.Duration // when it happened, from the start of the recording
	Time   time.Time
	Action Action
	Target Target

	// Text describes the step. It is Describe(Action, Target) until the
	// user changes it.
	Text   string
	Edited bool

	// The screenshot, as a PNG or JPEG file. Without one, Note tells why.
	Image         []byte
	Format        string // "png" or "jpeg"
	Width, Height int
	Note          string
	Pending       bool // the screenshot is still being made

	// Origin is where the screenshot is on the screen: its top left.
	Origin image.Point

	// The parts of the screenshot that are blacked out, in its pixels,
	// see Picture and Shot. The recording keeps the boxes, see Box, and
	// fills this in for the steps that it hands out.
	Boxes []image.Rectangle
}

// In a description the name of an element is maxName characters at most
// and the title of a window maxTitle: a description is a line in a list.
// The details of a step have them as they are, up to maxDetail.
const (
	maxName   = 80
	maxTitle  = 40
	maxDetail = 300
)

// oneLine makes a text one line.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
}

// cut makes a line of text max characters at most, by leaving out its end.
func cut(s string, max int) string {
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max-3])) + "..."
	}
	return s
}

// title makes the title of a window fit in a description. A long title
// loses its middle: it begins with what the window shows and ends with the
// program, as in "Report of the third quar ... Microsoft Word".
func title(s string) string {
	r := []rune(s)
	if len(r) <= maxTitle {
		return s
	}
	const dots = " ... "
	tail := (maxTitle - len(dots)) * 2 / 5
	head := maxTitle - len(dots) - tail
	return strings.TrimSpace(string(r[:head])) + dots + strings.TrimSpace(string(r[len(r)-tail:]))
}

// Vague tells that the type of an element says nothing without a name.
func Vague(typ string) bool {
	switch typ {
	case "", "pane", "window", "group", "custom", "dialog", "application", "border", "white space":
		return true
	}
	return false
}

func article(noun string) string {
	if noun != "" && strings.ContainsRune("aeiou", rune(noun[0])) {
		return "an "
	}
	return "a "
}

// Describe tells what happened in a step, in one line, like
// `Left click on "Save" (button) in window "Save As"`.
func Describe(a Action, t Target) string {
	name, window := oneLine(t.Name), oneLine(t.Window)
	in := ""
	switch {
	case window != "" && window != name:
		in = ` in window "` + title(window) + `"`
	case window == "" && t.Program != "":
		in = " in " + t.Program
	}
	name = cut(name, maxName)
	var what string
	switch a.Kind {
	case Comment:
		return "Comment: " + strings.TrimSpace(a.Text)
	case Keyboard:
		if a.Keys == "" {
			return "Keyboard input" + in
		}
		return "Keyboard input" + in + " [" + a.Keys + "]"
	case Click:
		what = a.Button + " click"
	case DoubleClick:
		what = a.Button + " double click"
	case DragStart:
		what = a.Button + " mouse drag start"
	case DragEnd:
		what = a.Button + " mouse drag end"
	case Wheel:
		what = "Mouse wheel " + a.Wheel
	}
	what = strings.TrimSpace(what)
	switch {
	case name != "" && t.Type != "":
		what += ` on "` + name + `" (` + t.Type + `)`
	case name != "":
		what += ` on "` + name + `"`
	case t.Type == "desktop" || t.Type == "taskbar":
		return what + " on the " + t.Type
	case !Vague(t.Type):
		what += " on " + article(t.Type) + t.Type
	}
	return what + in
}

// Recording is a list of steps. It is filled while it is shown, so all
// access goes through its methods.
type Recording struct {
	mu      sync.Mutex
	steps   []*Step
	started time.Time
	stopped time.Time
	system  string
	program string

	// The boxes that black out parts of the screenshots, see Box.
	boxes []Box
	ids   int // the last ID of a step or a box

	// The steps and boxes before the edits, and after those that were
	// taken back.
	undo, redo []version
}

// New starts a recording. system names the Windows it is made on and
// program the version of psr4win; both end up in the files.
func New(system, program string) *Recording {
	return &Recording{started: time.Now(), system: system, program: program}
}

// Stop sets the time at which the recording ended.
func (r *Recording) Stop() {
	r.mu.Lock()
	r.stopped = time.Now()
	r.mu.Unlock()
}

// Started returns the time at which the recording began.
func (r *Recording) Started() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.started
}

// Add puts a step at the end.
func (r *Recording) Add(s *Step) {
	r.mu.Lock()
	r.ids++
	s.ID = r.ids
	if !s.Time.IsZero() {
		s.At = max(0, s.Time.Sub(r.started))
	}
	r.steps = append(r.steps, s)
	r.mu.Unlock()
}

// Clock tells a time from the start of the recording as minutes and
// seconds, like 0:42, with hours before them when there are any.
func Clock(d time.Duration) string {
	s := int(d / time.Second)
	if s < 0 {
		s = 0
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Change changes a step that was added.
func (r *Recording) Change(s *Step, change func(*Step)) {
	r.mu.Lock()
	change(s)
	r.mu.Unlock()
}

// Describe writes the text of a step again, after its action or its target
// changed. Text that the user wrote is kept.
func (r *Recording) Describe(s *Step, change func(*Step)) {
	r.mu.Lock()
	change(s)
	if !s.Edited {
		s.Text = Describe(s.Action, s.Target)
	}
	r.mu.Unlock()
}

// Len returns the number of steps.
func (r *Recording) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.steps)
}

// Step returns a copy of step i.
func (r *Recording) Step(i int) (Step, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i < 0 || i >= len(r.steps) {
		return Step{}, false
	}
	return r.withBoxes(r.steps[i]), true
}

// Steps returns a copy of all steps.
func (r *Recording) Steps() []Step {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Step, len(r.steps))
	for i, s := range r.steps {
		out[i] = r.withBoxes(s)
	}
	return out
}

// Pending returns the number of steps whose screenshot is not ready.
func (r *Recording) Pending() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, s := range r.steps {
		if s.Pending {
			n++
		}
	}
	return n
}

// Size returns the number of bytes of all screenshots together.
func (r *Recording) Size() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for _, s := range r.steps {
		n += int64(len(s.Image))
	}
	return n
}

// info is what the files tell about the recording as a whole.
type info struct {
	started, stopped time.Time
	system, program  string
}

func (r *Recording) export() (info, []Step) {
	steps := r.Steps()
	r.mu.Lock()
	defer r.mu.Unlock()
	in := info{r.started, r.stopped, r.system, r.program}
	if in.stopped.IsZero() {
		in.stopped = time.Now()
	}
	return in, steps
}

// summary is the line under the title of a file.
func (in info) summary(steps int) string {
	var b strings.Builder
	b.WriteString("Recorded on " + in.started.Format("2 January 2006") + " from " +
		in.started.Format("15:04:05") + " to " + in.stopped.Format("15:04:05"))
	if steps == 1 {
		b.WriteString(", 1 step.")
	} else {
		b.WriteString(", " + strconv.Itoa(steps) + " steps.")
	}
	if in.system != "" {
		b.WriteString(" " + in.system + ".")
	}
	return b.String()
}

// detail is one line of the details of a step.
type detail struct{ name, value string }

// details lists what is known about a step beyond its description.
func (s *Step) details() []detail {
	var out []detail
	add := func(name, value string) {
		if value = cut(oneLine(value), maxDetail); value != "" {
			out = append(out, detail{name, value})
		}
	}
	t := s.Target
	program := t.Product
	if t.Version != "" && program != "" {
		program += " " + t.Version
	}
	if t.Program != "" {
		if program != "" {
			program += " (" + t.Program + ")"
		} else {
			program = t.Program
		}
	}
	add("Program", program)
	window := t.Window
	if t.WindowClass != "" {
		if window != "" {
			window += " (class " + t.WindowClass + ")"
		} else {
			window = "class " + t.WindowClass
		}
	}
	add("Window", window)
	element := t.Name
	if t.Type != "" {
		if element != "" {
			element += " (" + t.Type + ")"
		} else {
			element = t.Type
		}
	}
	add("Element", element)
	add("Control class", t.Class)
	add("Automation ID", t.ID)
	if t.Pointer {
		add("Pointer", strconv.Itoa(t.X)+", "+strconv.Itoa(t.Y))
	}
	if s.Width > 0 {
		add("Screenshot", strconv.Itoa(s.Width)+" x "+strconv.Itoa(s.Height))
	}
	return out
}
