// Package steps is the recording of psr4win: the steps with their
// descriptions and screenshots, and the HTML and RTF files that are made of
// them. It has no user interface and is tested on any platform.
package steps

import (
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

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
}

// maxName is the longest name of an element or a window in a description.
const maxName = 80

// clean makes a name fit for one line of a description.
func clean(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if r := []rune(s); len(r) > maxName {
		s = strings.TrimSpace(string(r[:maxName-3])) + "..."
	}
	return s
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
// `Left click on "Save" (button) in "Save As"`.
func Describe(a Action, t Target) string {
	name, window := clean(t.Name), clean(t.Window)
	in := ""
	switch {
	case window != "" && window != name:
		in = ` in "` + window + `"`
	case window == "" && t.Program != "":
		in = " in " + t.Program
	}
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
	r.steps = append(r.steps, s)
	r.mu.Unlock()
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
	return *r.steps[i], true
}

// Steps returns a copy of all steps.
func (r *Recording) Steps() []Step {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Step, len(r.steps))
	for i, s := range r.steps {
		out[i] = *s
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

// Delete removes step i.
func (r *Recording) Delete(i int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i >= 0 && i < len(r.steps) {
		r.steps = append(r.steps[:i], r.steps[i+1:]...)
	}
}

// SetText gives step i the text that the user wrote.
func (r *Recording) SetText(i int, text string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i >= 0 && i < len(r.steps) {
		r.steps[i].Text, r.steps[i].Edited = text, true
	}
}

// DroppedNote is why a step lost its screenshot to Limit.
const DroppedNote = "The screenshot was dropped, because only the last ones are kept."

// Limit keeps the screenshots of the last max steps that have one and
// drops the older ones, so a long recording does not fill the memory.
func (r *Recording) Limit(max int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if max < 1 {
		return
	}
	n := 0
	for i := len(r.steps) - 1; i >= 0; i-- {
		s := r.steps[i]
		if s.Image == nil && !s.Pending {
			continue
		}
		if n++; n > max && s.Image != nil {
			s.Image, s.Width, s.Height, s.Note = nil, 0, 0, DroppedNote
		}
	}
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
		if value = clean(value); value != "" {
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
