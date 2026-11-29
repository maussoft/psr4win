//go:build windows

package recorder

import (
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/config"
	"github.com/mevdschee/psr4win/internal/steps"
	"golang.org/x/sys/windows"
)

// Options are the settings of a recording.
type Options struct {
	Area   string // what a screenshot shows: config.AreaScreen and so on
	Format string // of the screenshots: config.FormatPNG or config.FormatJPEG
	Text   bool   // what is typed is recorded, unless it is a password

	// Changed is called when a step was added or changed. It is called
	// from other threads than the one of the window and must not wait.
	Changed func()
	// Log gets what happens, for finding out why something is not
	// recorded well. It can be nil.
	Log func(format string, args ...any)
}

const (
	// hookTime is how long a mouse click may be held up to find out what
	// is under the pointer, before the click changes it. Windows drops a
	// hook that takes longer than 300 ms.
	hookTime = 150 * time.Millisecond
	// answerTime is how long a step waits for that answer after the click
	// went on.
	answerTime = 1500 * time.Millisecond
	// typingPause is the pause in typing that ends a step of keyboard
	// input, in milliseconds.
	typingPause = 2000
	// wheelPause is the pause that ends a step of turning the mouse wheel,
	// in milliseconds.
	wheelPause = 1500
)

// Recorder records steps into a recording, from Start until Stop.
type Recorder struct {
	rec  *steps.Recording
	opts Options
	pid  uint32

	thread   uint32        // the thread of the hooks
	ended    chan struct{} // closed when that thread ends
	calls    chan func()   // functions for that thread to run
	paused   atomic.Bool
	access   *access
	waiting  atomic.Int64                // bytes of screenshots that wait to be made into files
	work     sync.WaitGroup              // the steps that are being finished
	encoders chan struct{}               // limits how many screenshots are made at a time
	pointer  atomic.Pointer[image.Point] // where the pointer was at the last step

	text bool // what is typed is recorded as text

	// The rest belongs to the thread of the hooks.
	keys     steps.Keys      // the keyboard input that is not a step yet
	keysWnd  uintptr         // the window it went to
	typing   *typing         // the run of typed text that is not decided on yet
	dead     rune            // the accent of a dead key that waits for its letter
	down     map[uint32]bool // the keys that are held, to tell a repeat
	winAlone bool            // the Windows key is down and nothing else was pressed
	timer    uintptr         // ends the keyboard input after a pause
	last     *press
	wheel    *scroll
}

// press is the last press of a mouse button, which a second press can make
// a double click and a release somewhere else a drag.
type press struct {
	button  string
	pt      point
	time    uint32
	slop    int32 // how far the pointer may move before it is a drag
	step    *steps.Step
	double  bool
	dragged bool
}

// scroll is the last turn of the mouse wheel.
type scroll struct {
	root uintptr
	dir  string
	time uint32
}

// current is the recorder that the hooks report to.
var current atomic.Pointer[Recorder]

var (
	mouseHook = syscall.NewCallback(mouseProc)
	keyHook   = syscall.NewCallback(keyProc)
)

// New makes a recorder that adds steps to rec.
func New(rec *steps.Recording, opts Options) *Recorder {
	return &Recorder{
		rec: rec, opts: opts, pid: windows.GetCurrentProcessId(),
		ended: make(chan struct{}), calls: make(chan func(), 16),
		encoders: make(chan struct{}, max(1, runtime.NumCPU()-1)),
		down:     map[uint32]bool{},
		text:     opts.Text && canType(),
	}
}

func (r *Recorder) log(format string, args ...any) {
	if r.opts.Log != nil {
		r.opts.Log(format, args...)
	}
}

func (r *Recorder) changed() {
	if r.opts.Changed != nil {
		r.opts.Changed()
	}
}

// Start begins to record. The hooks get a thread of their own: Windows
// calls them for every move of the mouse, and that must never wait for the
// window of psr4win.
func (r *Recorder) Start() error {
	ready := make(chan error, 1)
	go r.run(ready)
	if err := <-ready; err != nil {
		return err
	}
	return nil
}

func (r *Recorder) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(r.ended)
	r.thread = windows.GetCurrentThreadId()
	var m message
	procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 0) // makes the message queue of the thread
	module, _, _ := procGetModuleHandleW.Call(0)
	mouse, _, err := procSetWindowsHookExW.Call(whMouseLL, mouseHook, module, 0)
	if mouse == 0 {
		ready <- fmt.Errorf("cannot listen to the mouse: %w", err)
		return
	}
	keys, _, err := procSetWindowsHookExW.Call(whKeyboardLL, keyHook, module, 0)
	if keys == 0 {
		procUnhookWindowsHookEx.Call(mouse)
		ready <- fmt.Errorf("cannot listen to the keyboard: %w", err)
		return
	}
	r.access = newAccess(r.pid, r.log)
	current.Store(r)
	r.log("recording: area %s, format %s, text %v", r.opts.Area, r.opts.Format, r.text)
	ready <- nil

	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		switch {
		case m.message == wmTimer && m.hwnd == 0 && m.wParam == r.timer:
			r.safely(func() { r.flushKeys(nil, nil) })
		case m.message == wmCall && m.hwnd == 0:
			r.runCalls()
		}
	}
	current.Store(nil)
	procUnhookWindowsHookEx.Call(mouse)
	procUnhookWindowsHookEx.Call(keys)
	r.safely(func() { r.flushKeys(nil, nil) })
	r.access.close()
	r.log("recording stopped")
}

func (r *Recorder) runCalls() {
	for {
		select {
		case fn := <-r.calls:
			r.safely(fn)
		default:
			return
		}
	}
}

// call runs a function on the thread of the hooks and waits for it.
func (r *Recorder) call(fn func()) {
	done := make(chan struct{})
	select {
	case r.calls <- func() { defer close(done); fn() }:
	case <-r.ended:
		return
	}
	procPostThreadMessageW.Call(uintptr(r.thread), wmCall, 0, 0)
	select {
	case <-done:
	case <-r.ended:
	}
}

// safely runs a function of the hooks. Whatever goes wrong in it costs a
// step at most: a crash here would take the mouse of the whole computer
// along for a moment.
func (r *Recorder) safely(fn func()) {
	defer func() {
		if e := recover(); e != nil {
			r.log("recorder: %v", e)
		}
	}()
	fn()
}

// Pause stops recording for a while, or goes on with it.
func (r *Recorder) Pause(pause bool) {
	r.paused.Store(pause)
	if pause {
		r.call(func() {
			r.flushKeys(nil, nil)
			r.last, r.wheel, r.winAlone = nil, nil, false
		})
	}
}

// Paused tells whether the recording is paused.
func (r *Recorder) Paused() bool { return r.paused.Load() }

// Stop ends the recording. The last screenshots may still be in the make;
// Wait waits for them.
func (r *Recorder) Stop() {
	procPostThreadMessageW.Call(uintptr(r.thread), wmQuit, 0, 0)
	<-r.ended
	r.rec.Stop()
}

// Wait waits until all steps have their screenshot.
func (r *Recorder) Wait() { r.work.Wait() }

func mouseProc(code, wParam, lParam uintptr) uintptr {
	if int32(code) == 0 && uint32(wParam) != wmMouseMove {
		if r := current.Load(); r != nil && !r.paused.Load() {
			// lParam is the address of the event (the cast keeps go vet quiet).
			e := *(**mouseEvent)(unsafe.Pointer(&lParam))
			r.safely(func() { r.mouse(uint32(wParam), e) })
		}
	}
	ret, _, _ := syscall.SyscallN(procCallNextHookEx.Addr(), 0, code, wParam, lParam)
	return ret
}

func keyProc(code, wParam, lParam uintptr) uintptr {
	if int32(code) == 0 {
		if r := current.Load(); r != nil && !r.paused.Load() {
			e := *(**keyEvent)(unsafe.Pointer(&lParam))
			r.safely(func() { r.key(uint32(wParam), e) })
		}
	}
	ret, _, _ := syscall.SyscallN(procCallNextHookEx.Addr(), 0, code, wParam, lParam)
	return ret
}

// own tells that a window is one of psr4win, which is not recorded.
func (r *Recorder) own(hwnd uintptr) bool { return hwnd != 0 && windowProcess(hwnd) == r.pid }

// ---- the mouse ----

func (r *Recorder) mouse(msg uint32, e *mouseEvent) {
	var button string
	switch msg {
	case wmLButtonDown, wmLButtonUp:
		button = "Left"
	case wmRButtonDown, wmRButtonUp:
		button = "Right"
	case wmMButtonDown, wmMButtonUp:
		button = "Middle"
	case wmXButtonDown, wmXButtonUp:
		button = "Forward"
		if e.mouseData>>16 == 1 {
			button = "Back"
		}
	case wmMouseWheel, wmMouseHWheel:
		r.turn(msg == wmMouseHWheel, int16(e.mouseData>>16), e)
		return
	default:
		return
	}
	// The hook sees the buttons as they are on the mouse. For someone who
	// has them swapped the right one is the one that clicks, which is what
	// a "left click" means to everybody else.
	if metric(smSwapButton) != 0 {
		switch button {
		case "Left":
			button = "Right"
		case "Right":
			button = "Left"
		}
	}
	switch msg {
	case wmLButtonDown, wmRButtonDown, wmMButtonDown, wmXButtonDown:
		r.press(button, e)
	default:
		r.release(button, e)
	}
}

func near(a, b point, dx, dy int32) bool {
	return a.x-b.x <= dx && b.x-a.x <= dx && a.y-b.y <= dy && b.y-a.y <= dy
}

// press handles a mouse button that goes down. It runs before the program
// under the pointer gets the click, so the screenshot shows what the user
// clicked on and Windows can still tell what that is, also when the click
// closes it.
func (r *Recorder) press(button string, e *mouseEvent) {
	start := time.Now()
	hwnd := windowFromPoint(e.pt)
	r.winAlone, r.wheel = false, nil
	if r.own(hwnd) {
		// A click on psr4win is not a step, but it ends the keyboard input,
		// while it is still known where that went.
		r.flushKeys(nil, r.final(start.Add(hookTime)))
		r.last = nil
		return
	}
	// The second click of a double click is not a step: it makes the
	// first one a double click.
	if l := r.last; l != nil && l.button == button && !l.double && !l.dragged {
		wait, _, _ := procGetDoubleClickTime.Call()
		if e.time-l.time <= uint32(wait) && near(e.pt, l.pt, metric(smCxDoubleClk)/2, metric(smCyDoubleClk)/2) {
			l.double = true
			r.rec.Describe(l.step, func(s *steps.Step) { s.Action.Kind = steps.DoubleClick })
			r.changed()
			return
		}
	}
	final := r.final(start.Add(hookTime)) // asked while the screenshot is taken
	frame := r.capture(r.area(e.pt.image(), hwnd), &e.pt)
	r.flushKeys(frame, final) // what was typed before this click is in the same screenshot
	target, exe := r.target(hwnd, true)
	step := r.add(steps.Action{Kind: steps.Click, Button: button}, target, &e.pt)
	look := r.ask(e.pt, start)
	r.finish(step, frame, look, e.pt.image(), controlRect(hwnd), windowDpi(hwnd), exe)
	r.last = &press{button: button, pt: e.pt, time: e.time, slop: int32(8 * windowDpi(hwnd) / 96), step: step}
}

// release handles a mouse button that goes up. Somewhere else than where
// it went down, it ends a drag.
func (r *Recorder) release(button string, e *mouseEvent) {
	l := r.last
	if l == nil || l.button != button || l.double || l.dragged || near(e.pt, l.pt, l.slop, l.slop) {
		return
	}
	start := time.Now()
	l.dragged = true
	r.rec.Describe(l.step, func(s *steps.Step) { s.Action.Kind = steps.DragStart })
	r.changed()
	hwnd := windowFromPoint(e.pt)
	if r.own(hwnd) {
		return
	}
	frame := r.capture(r.area(e.pt.image(), hwnd), &e.pt)
	target, exe := r.target(hwnd, true)
	step := r.add(steps.Action{Kind: steps.DragEnd, Button: button}, target, &e.pt)
	look := r.ask(e.pt, start)
	r.finish(step, frame, look, e.pt.image(), controlRect(hwnd), windowDpi(hwnd), exe)
}

// turn handles the mouse wheel. Turning on in the same window and the same
// direction is one step, with the screenshot of before the first turn.
func (r *Recorder) turn(horizontal bool, delta int16, e *mouseEvent) {
	if delta == 0 {
		return
	}
	dir := "down"
	switch {
	case horizontal && delta > 0:
		dir = "right"
	case horizontal:
		dir = "left"
	case delta > 0:
		dir = "up"
	}
	hwnd := windowFromPoint(e.pt)
	if r.own(hwnd) {
		return
	}
	root := ancestor(hwnd, gaRoot)
	if w := r.wheel; w != nil && w.root == root && w.dir == dir && e.time-w.time < wheelPause {
		w.time = e.time
		return
	}
	frame := r.capture(r.area(e.pt.image(), hwnd), &e.pt)
	r.flushKeys(frame, nil)
	target, exe := r.target(hwnd, false)
	step := r.add(steps.Action{Kind: steps.Wheel, Wheel: dir}, target, &e.pt)
	r.finish(step, frame, nil, e.pt.image(), image.Rectangle{}, 96, exe)
	r.wheel = &scroll{root: root, dir: dir, time: e.time}
	r.last, r.winAlone = nil, false
}

// ---- the keyboard ----

// mods tells which modifier keys are held.
func mods() steps.Mods {
	m := steps.Mods{Ctrl: keyHeld(vkControl), Alt: keyHeld(vkMenu), Shift: keyHeld(vkShift),
		Win: keyHeld(vkLWin) || keyHeld(vkRWin)}
	// AltGr is the right Alt key of many keyboards. Windows makes it Ctrl
	// and Alt together, but it types characters, like Shift.
	if m.Ctrl && m.Alt && keyHeld(vkRMenu) && !keyHeld(vkRControl) {
		m.Ctrl, m.Alt = false, false
	}
	return m
}

// key handles a key that goes down or up. The keys that do something are
// recorded by their names and what is typed as text, or as no more than
// that there was typing: see steps.Keys and typing. Like a click, a key
// that does something is handled before the program gets it.
func (r *Recorder) key(msg uint32, e *keyEvent) {
	vk := e.vk
	windowsKey := vk == vkLWin || vk == vkRWin
	if msg == wmKeyUp || msg == wmSysKeyUp {
		delete(r.down, vk)
		// The Windows key by itself opens the Start menu, when it goes up.
		if windowsKey && r.winAlone {
			r.winAlone = false
			if fg := foreground(); !r.own(fg) {
				r.input(fg, "Win", steps.KeyAction, nil)
			}
		}
		return
	}
	repeat := r.down[vk]
	r.down[vk] = true
	name, kind := steps.Combo(vk, mods())
	if kind == steps.KeyModifier {
		if windowsKey && !repeat {
			r.winAlone = true
		}
		return
	}
	r.winAlone = false
	fg := foreground()
	if r.own(fg) || repeat && kind == steps.KeyAction {
		return
	}
	r.input(fg, name, kind, e)
}

// input adds a key to the keyboard input of a window. e is the key, of a
// key that types.
func (r *Recorder) input(hwnd uintptr, name string, kind steps.KeyKind, e *keyEvent) {
	if hwnd != r.keysWnd {
		r.flushKeys(nil, nil) // what went to another window is a step of its own
		if r.text {
			// A browser tells what has the focus only from when it is
			// first asked. This asks, so it knows by the time it matters.
			r.access.put(func() { r.access.secret() })
		}
	}
	r.keysWnd = hwnd
	r.last, r.wheel = nil, nil
	if kind != steps.KeyTyping {
		r.dead = 0
	}
	switch {
	case kind == steps.KeyTyping:
		r.typed(e)
	case name == "Backspace" && r.keys.Erase():
		// It took the last character of the typing away.
	default:
		// The key can move the focus, which ends the run of typing. It is
		// held up to ask where the typing went while that can be told.
		r.seal(r.final(time.Now().Add(keyTime)))
		r.keys.Press(name)
	}
	if kind == steps.KeyAction {
		r.flushKeys(nil, nil)
		return
	}
	// Typing becomes a step when it pauses.
	r.timer, _, _ = procSetTimer.Call(0, r.timer, typingPause, 0)
}

// flushKeys makes a step of the keyboard input so far. frame is the
// screenshot for it when there is one already, and final the last check of
// the typing that goes on, when what ends it is held up for that.
func (r *Recorder) flushKeys(frame *steps.Frame, final *verdict) {
	if r.timer != 0 {
		procKillTimer.Call(0, r.timer)
		r.timer = 0
	}
	r.seal(final)
	if r.keys.Empty() {
		return
	}
	hwnd := r.keysWnd
	if frame == nil {
		rc := windowRect(ancestor(hwnd, gaRoot))
		at := image.Pt((rc.Min.X+rc.Max.X)/2, (rc.Min.Y+rc.Max.Y)/2)
		if rc.Empty() {
			at = screenOf(hwnd).Min
		}
		frame = r.capture(r.area(at, hwnd), nil)
	}
	target, exe := r.target(hwnd, false)
	step := r.add(steps.Action{Kind: steps.Keyboard, Keys: r.keys.String()}, target, nil)
	r.keys.Reset()
	r.finish(step, frame, nil, image.Point{}, image.Rectangle{}, 96, exe)
}

// ---- steps ----

// target tells what is known of a window without asking the program: the
// title and the class of its top-level window, the program and, with
// control, what the window class says of the control itself. It also
// returns the file of the program.
func (r *Recorder) target(hwnd uintptr, control bool) (steps.Target, string) {
	var t steps.Target
	if hwnd == 0 {
		return t, ""
	}
	root := ancestor(hwnd, gaRoot)
	if root == 0 {
		root = hwnd
	}
	t.Window, t.WindowClass = windowText(root), className(root)
	if owner := ancestor(hwnd, gaRootOwner); t.Window == "" && owner != 0 && owner != root {
		t.Window = windowText(owner) // a menu has no title; the window that owns it has
	}
	exe := programPath(hwnd)
	if exe != "" {
		t.Program = filepath.Base(exe)
	}
	if control {
		t.Class = className(hwnd)
		t.Type = steps.ClassType(t.Class)
		if hwnd != root && (t.Type == "button" || t.Type == "text" || t.Type == "link") {
			t.Name = strings.ReplaceAll(windowText(hwnd), "&", "") // the label, without the mark of its shortcut
		}
	}
	return t, exe
}

// controlRect is where a control is, when the window is one: a child of
// another window.
func controlRect(hwnd uintptr) image.Rectangle {
	if hwnd == 0 || ancestor(hwnd, gaRoot) == hwnd {
		return image.Rectangle{}
	}
	return windowRect(hwnd)
}

// add adds a step, described with what is known so far.
func (r *Recorder) add(a steps.Action, t steps.Target, at *point) *steps.Step {
	if at != nil {
		t.X, t.Y, t.Pointer = int(at.x), int(at.y), true
		p := at.image()
		r.pointer.Store(&p)
	}
	s := &steps.Step{Time: time.Now(), Action: a, Target: t, Text: steps.Describe(a, t), Pending: true}
	r.rec.Add(s)
	r.log("step: %s", s.Text)
	r.changed()
	return s
}

// ask asks what is under the pointer and waits for the answer as long as
// the click may be held up. The answer stays in the lookup for finish.
func (r *Recorder) ask(pt point, start time.Time) *lookup {
	l := r.access.ask(pt)
	if l == nil {
		return nil
	}
	select {
	case el := <-l.done:
		l.done <- el
	case <-time.After(hookTime - time.Since(start)):
		r.log("the click went on before it was known what is under the pointer")
	}
	return l
}

// finish completes a step away from the hooks: it waits for what is under
// the pointer, describes the step with it and makes the screenshot, with a
// mark around the element when it is known where that is, or else around
// the control.
func (r *Recorder) finish(step *steps.Step, frame *steps.Frame, look *lookup, at image.Point, control image.Rectangle, dpi int, exe string) {
	if frame != nil {
		r.waiting.Add(int64(len(frame.Pix)))
	}
	r.work.Add(1)
	go func() {
		defer r.work.Done()
		var el element
		if look != nil {
			select {
			case el = <-look.done:
			case <-time.After(answerTime):
			}
		}
		info := programInfo(exe)
		r.rec.Describe(step, func(s *steps.Step) {
			t := &s.Target
			t.Product, t.Version = info.product, info.version
			if !el.found {
				return
			}
			// What Windows tells about the element goes before what
			// the window class told about the control.
			switch {
			case el.name != "" && el.kind != "":
				t.Name, t.Type = el.name, el.kind
			case el.name != "":
				t.Name = el.name
			case t.Name == "" && !steps.Vague(el.kind):
				t.Type = el.kind
			}
			if el.class != "" {
				t.Class = el.class
			}
			t.ID = el.id
		})
		r.changed()
		if frame == nil {
			r.rec.Change(step, func(s *steps.Step) {
				s.Pending, s.Note = false, "There is no screenshot, because the computer could not keep up."
			})
			r.changed()
			return
		}
		r.encoders <- struct{}{}
		var marks []steps.Mark
		for _, rc := range []image.Rectangle{el.rect, control} {
			if frame.MarkFits(rc, at) {
				marks = append(marks, steps.Mark{Rect: rc, Width: max(2, 3*dpi/96)})
				break
			}
		}
		if err := r.rec.Shoot(step, frame, r.opts.Format, marks...); err != nil {
			r.log("screenshot: %v", err)
		}
		<-r.encoders
		r.waiting.Add(-int64(len(frame.Pix)))
		r.changed()
	}()
}

// Comment adds a step with a comment of the user. frame is a capture of
// all screens from before the comment was written, or nil. mark is what
// the user pointed out on it, or empty, and width the width of the line
// around that.
func (r *Recorder) Comment(text string, frame *steps.Frame, mark image.Rectangle, width int) {
	a := steps.Action{Kind: steps.Comment, Text: text}
	step := &steps.Step{Time: time.Now(), Action: a, Text: steps.Describe(a, steps.Target{}), Pending: frame != nil}
	r.rec.Add(step)
	r.log("step: %s", step.Text)
	r.changed()
	if frame == nil {
		return
	}
	if r.opts.Area != config.AreaAll {
		// The screen with what is pointed out, or else the one of the
		// step before.
		at := image.Pt((mark.Min.X+mark.Max.X)/2, (mark.Min.Y+mark.Max.Y)/2)
		if mark.Empty() {
			at = frame.Rect.Min
			if p := r.pointer.Load(); p != nil {
				at = *p
			}
		}
		frame = frame.Crop(screenAt(at))
	}
	r.waiting.Add(int64(len(frame.Pix)))
	r.work.Add(1)
	go func() {
		defer r.work.Done()
		r.encoders <- struct{}{}
		var marks []steps.Mark
		if !mark.Empty() {
			marks = append(marks, steps.Mark{Rect: mark, Width: max(2, width)})
		}
		if err := r.rec.Shoot(step, frame, r.opts.Format, marks...); err != nil {
			r.log("screenshot: %v", err)
		}
		<-r.encoders
		r.waiting.Add(-int64(len(frame.Pix)))
		r.changed()
	}()
}
