//go:build windows

package recorder

// What is under the pointer: its name ("Save"), what it is ("button") and
// where it is. Windows knows that through UI Automation, and for older
// programs through Microsoft Active Accessibility (MSAA). Both ask the
// program that owns the window, which can take a while, or forever when the
// program hangs. So the asking is done by one thread of its own, and the
// recorder waits for an answer only as long as it can afford.
//
// The same thread tells whether the typing goes into a password box, which
// is asked of what has the focus.

import (
	"image"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/steps"
)

// element is what is under the pointer.
type element struct {
	name, kind string
	class, id  string
	rect       image.Rectangle // on the screen; empty when not known
	found      bool
	source     string // "uia" or "msaa", for the log
}

// lookup is a question to the accessibility thread.
type lookup struct {
	pt    point
	asked time.Time
	done  chan element // gets one answer, always
}

// staleAfter is how old a question may be when its turn comes. Older ones
// get no answer: the screen has changed since.
const staleAfter = 2 * time.Second

type access struct {
	queue chan func() // what the thread is to do
	log   func(format string, args ...any)
	pid   uint32 // of psr4win

	mu     sync.Mutex
	closed bool

	// The rest belongs to the thread.
	uia        uintptr // IUIAutomation, 0 without
	pointFails int     // how often UI Automation could not tell what is at a point
	noFocus    bool    // UI Automation cannot tell what has the focus
}

func newAccess(pid uint32, log func(string, ...any)) *access {
	a := &access{queue: make(chan func(), 32), log: log, pid: pid}
	go a.run()
	return a
}

// put gives the thread something to do. It reports false when the queue is
// full, which is when a program keeps the thread waiting, and after close.
func (a *access) put(fn func()) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return false
	}
	select {
	case a.queue <- fn:
		return true
	default:
		return false
	}
}

// ask puts the question what is at a point in the queue. It returns nil
// when the queue is full.
func (a *access) ask(pt point) *lookup {
	l := &lookup{pt: pt, asked: time.Now(), done: make(chan element, 1)}
	ok := a.put(func() {
		var el element
		if time.Since(l.asked) < staleAfter {
			el = a.find(l.pt)
			a.log("element at %d,%d: %q (%s) class %q id %q rect %v, %s in %v", l.pt.x, l.pt.y,
				el.name, el.kind, el.class, el.id, el.rect, el.source, time.Since(l.asked).Round(time.Millisecond))
		}
		l.done <- el
	})
	if !ok {
		return nil
	}
	return l
}

// close ends the thread, after what is in the queue.
func (a *access) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed {
		a.closed = true
		close(a.queue)
	}
}

func (a *access) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, 0); !failed(hr) { // COINIT_MULTITHREADED
		defer procCoUninitialize.Call()
	}
	a.uia = createAutomation()
	a.log("accessibility: UI Automation %v", a.uia != 0)
	for fn := range a.queue {
		fn()
	}
	if a.uia != 0 {
		comCall(a.uia, vtRelease)
	}
}

func (a *access) find(pt point) (el element) {
	// A program can hand out an object that crashes when it is used. That
	// costs this step its name, not the recording.
	defer func() {
		if r := recover(); r != nil {
			a.log("accessibility: %v", r)
			el = element{}
		}
	}()
	if a.uia != 0 && a.pointFails < 3 {
		if el, ok := a.fromAutomation(pt); ok {
			return el
		}
	}
	return fromAccessible(pt)
}

// ---- UI Automation ----

type guid struct {
	d1 uint32
	d2 uint16
	d3 uint16
	d4 [8]byte
}

var (
	clsidCUIAutomation  = guid{0xff48dba4, 0x60ef, 0x4201, [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	clsidCUIAutomation8 = guid{0xe22ad333, 0xb25f, 0x460c, [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidIAccessible      = guid{0x618736e0, 0x3c3d, 0x11cf, [8]byte{0x81, 0x0c, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}
	iidIUIAutomation    = guid{0x30cbe57d, 0xd9d0, 0x452a, [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	iidIUIAutomation2   = guid{0x34723aff, 0x0c9d, 0x49d0, [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
)

// The places of the methods in the method tables, counted in
// uiautomationclient.h and oleacc.h.
const (
	vtQueryInterface = 0
	vtRelease        = 2

	// IUIAutomation and IUIAutomation2
	vtElementFromPoint      = 7
	vtGetFocusedElement     = 8
	vtPutConnectionTimeout  = 61
	vtPutTransactionTimeout = 63

	// IUIAutomationElement
	vtCurrentControlType       = 21
	vtCurrentName              = 23
	vtCurrentAutomationId      = 29
	vtCurrentClassName         = 30
	vtCurrentIsPassword        = 35
	vtCurrentBoundingRectangle = 43

	// IAccessible
	vtAccName     = 10
	vtAccRole     = 13
	vtAccState    = 14
	vtAccFocus    = 18
	vtAccLocation = 22
)

const (
	clsctxInprocServer = 0x1
	eNotImpl           = 0x80004001
	// automationTimeout is how long UI Automation waits for a program, in
	// milliseconds. Its own patience is 20 seconds.
	automationTimeout = 1500
)

// createAutomation makes the UI Automation object, the one of Windows 8
// when there is one: it can be told not to wait long for a program.
func createAutomation() uintptr {
	var uia uintptr
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation8)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&uia)))
	if failed(hr) || uia == 0 {
		uia = 0
		hr, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&uia)))
		if failed(hr) {
			return 0
		}
		return uia
	}
	var uia2 uintptr
	if hr := comCall(uia, vtQueryInterface, uintptr(unsafe.Pointer(&iidIUIAutomation2)), uintptr(unsafe.Pointer(&uia2))); !failed(hr) && uia2 != 0 {
		comCall(uia2, vtPutConnectionTimeout, automationTimeout)
		comCall(uia2, vtPutTransactionTimeout, automationTimeout)
		comCall(uia2, vtRelease)
	}
	return uia
}

func (a *access) fromAutomation(pt point) (element, bool) {
	var elem uintptr
	hr := comCall(a.uia, vtElementFromPoint, pt.pack(), uintptr(unsafe.Pointer(&elem)))
	if failed(hr) || elem == 0 {
		// Wine has UI Automation, but not this part of it. After a few
		// times it is not asked again.
		if uint32(hr) == eNotImpl {
			a.pointFails++
		}
		return element{}, false
	}
	defer comCall(elem, vtRelease)
	el := element{found: true, source: "uia"}
	var kind int32
	if hr := comCall(elem, vtCurrentControlType, uintptr(unsafe.Pointer(&kind))); !failed(hr) {
		el.kind = steps.ControlType(int(kind))
	}
	el.name = bstrProp(elem, vtCurrentName, nil)
	// The name of a box to type in is its label, but a program can make it
	// what was typed. That of a password is not for the recording.
	var password int32
	if hr := comCall(elem, vtCurrentIsPassword, uintptr(unsafe.Pointer(&password))); !failed(hr) && password != 0 {
		el.name = ""
	}
	el.id = bstrProp(elem, vtCurrentAutomationId, nil)
	el.class = bstrProp(elem, vtCurrentClassName, nil)
	var rc rect
	if hr := comCall(elem, vtCurrentBoundingRectangle, uintptr(unsafe.Pointer(&rc))); !failed(hr) {
		el.rect = rc.image()
	}
	return el, true
}

// bstrProp reads a text property of a COM object. An argument, when the
// property has one, is a VARIANT, which is passed as the address of a copy.
func bstrProp(obj uintptr, index int, arg *variant) string {
	var b uintptr
	var hr uintptr
	if arg != nil {
		c := *arg
		hr = comCall(obj, index, uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&b)))
	} else {
		hr = comCall(obj, index, uintptr(unsafe.Pointer(&b)))
	}
	if failed(hr) || b == 0 {
		return ""
	}
	defer procSysFreeString.Call(b)
	n, _, _ := procSysStringLen.Call(b)
	if n == 0 {
		return ""
	}
	// b is the address of the text (the cast keeps go vet quiet).
	text := unsafe.Slice(*(**uint16)(unsafe.Pointer(&b)), min(n, 4096))
	return syscall.UTF16ToString(text)
}

// ---- Microsoft Active Accessibility ----

// variant is VARIANT, with a number or a pointer in val.
type variant struct {
	vt  uint16
	_   [6]byte
	val uintptr
	_   uintptr
}

const (
	vtI4       = 3
	vtDispatch = 9
)

func fromAccessible(pt point) element {
	if procAccessibleObjectFromPoint.Find() != nil {
		return element{}
	}
	var acc uintptr
	var child variant
	hr, _, _ := procAccessibleObjectFromPoint.Call(pt.pack(), uintptr(unsafe.Pointer(&acc)), uintptr(unsafe.Pointer(&child)))
	if hr != 0 || acc == 0 {
		return element{}
	}
	defer comCall(acc, vtRelease)
	defer procVariantClear.Call(uintptr(unsafe.Pointer(&child)))
	if child.vt != vtI4 {
		child = variant{vt: vtI4} // the object itself
	}
	el := element{found: true, source: "msaa"}
	el.name = bstrProp(acc, vtAccName, &child)
	// A VARIANT argument is passed as the address of a copy.
	var role variant
	arg := child
	if hr := comCall(acc, vtAccRole, uintptr(unsafe.Pointer(&arg)), uintptr(unsafe.Pointer(&role))); !failed(hr) {
		if role.vt == vtI4 {
			el.kind = steps.Role(int(int32(role.val)))
		}
		procVariantClear.Call(uintptr(unsafe.Pointer(&role)))
	}
	var x, y, cx, cy int32
	arg = child
	if hr := comCall(acc, vtAccLocation, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)),
		uintptr(unsafe.Pointer(&cx)), uintptr(unsafe.Pointer(&cy)), uintptr(unsafe.Pointer(&arg))); hr == 0 {
		el.rect = image.Rect(int(x), int(y), int(x+cx), int(y+cy))
	}
	return el
}

// ---- what has the focus ----

const (
	wmNull          = 0x0000
	smtoAbortIfHung = 0x0002
	esPassword      = 0x0020
	objidClient     = 0xFFFFFFFC
	stateProtected  = 0x20000000 // STATE_SYSTEM_PROTECTED

	// pingTime is how long a program gets to show that it listens, in
	// milliseconds.
	pingTime = 100
)

// secret tells whether what is typed now is not for the recording: it goes
// into a password box, or it cannot be told where it goes. The doubt is
// against showing it. why is for the log.
//
// A program tells what its boxes are for; one that draws everything itself
// without telling Windows, like a terminal or a remote desktop, has no
// password boxes that anybody can see.
func (a *access) secret() (secret bool, why string) {
	defer func() {
		if r := recover(); r != nil {
			a.log("accessibility: %v", r)
			secret, why = true, "it could not be asked"
		}
	}()
	hwnd := focusWindow()
	if hwnd == 0 {
		return true, "no window has the focus"
	}
	if windowProcess(hwnd) == a.pid {
		return true, "psr4win has the focus"
	}
	// A program that is busy has not seen the keys before this one. One of
	// those can be Tab, on its way to move the focus to a password box.
	var result uintptr
	if ok, _, _ := procSendMessageTimeoutW.Call(hwnd, wmNull, 0, 0, smtoAbortIfHung, pingTime, uintptr(unsafe.Pointer(&result))); ok == 0 {
		return true, "the program does not answer"
	}
	// An edit box of Windows itself says it in its style.
	class := className(hwnd)
	if c := strings.ToLower(class); (strings.Contains(c, "edit") || strings.Contains(c, "textbox")) && windowStyle(hwnd)&esPassword != 0 {
		return true, "a password box (" + class + ")"
	}
	// UI Automation knows of every kind of program. When it gives no
	// answer the older way is tried, and without an answer of that either
	// nothing is known.
	if a.uia != 0 && !a.noFocus {
		if password, ok := a.focusAutomation(); ok && password {
			return true, "a password box (uia, in " + class + ")"
		} else if ok {
			return false, "uia, in " + class
		}
	}
	if password, ok := focusAccessible(hwnd); ok && password {
		return true, "a password box (msaa, in " + class + ")"
	} else if ok {
		return false, "msaa, in " + class
	}
	return true, "nothing tells what has the focus in " + class
}

// focusAutomation asks UI Automation whether what has the focus is a
// password box.
func (a *access) focusAutomation() (password, ok bool) {
	var elem uintptr
	hr := comCall(a.uia, vtGetFocusedElement, uintptr(unsafe.Pointer(&elem)))
	if failed(hr) || elem == 0 {
		a.log("accessibility: no element with the focus (%#x)", uint32(hr))
		if uint32(hr) == eNotImpl {
			a.noFocus = true // Wine
		}
		return false, false
	}
	defer comCall(elem, vtRelease)
	var is int32
	if hr := comCall(elem, vtCurrentIsPassword, uintptr(unsafe.Pointer(&is))); failed(hr) {
		a.log("accessibility: the element with the focus does not tell what it is (%#x)", uint32(hr))
		if uint32(hr) == eNotImpl {
			a.noFocus = true // Wine
		}
		return false, false
	}
	return is != 0, true
}

// focusAccessible asks the same of Microsoft Active Accessibility: from
// the window down to the part of it that has the focus, which is a
// password box when it is protected.
func focusAccessible(hwnd uintptr) (password, ok bool) {
	if procAccessibleObjectFromWindow.Find() != nil {
		return false, false
	}
	var acc uintptr
	hr, _, _ := procAccessibleObjectFromWindow.Call(hwnd, objidClient, uintptr(unsafe.Pointer(&iidIAccessible)), uintptr(unsafe.Pointer(&acc)))
	if hr != 0 || acc == 0 {
		return false, false
	}
	child := variant{vt: vtI4} // the object itself
	for depth := 0; depth < 16; depth++ {
		var focus variant
		if hr := comCall(acc, vtAccFocus, uintptr(unsafe.Pointer(&focus))); hr != 0 {
			break // nothing in it has the focus: it has it itself
		}
		var next uintptr
		switch {
		case focus.vt == vtDispatch && focus.val != 0:
			comCall(focus.val, vtQueryInterface, uintptr(unsafe.Pointer(&iidIAccessible)), uintptr(unsafe.Pointer(&next)))
		case focus.vt == vtI4:
			child = focus // a part without an object of its own, or itself
		}
		procVariantClear.Call(uintptr(unsafe.Pointer(&focus)))
		if next == 0 {
			break
		}
		if next == acc {
			comCall(next, vtRelease)
			break
		}
		comCall(acc, vtRelease)
		acc = next
	}
	defer comCall(acc, vtRelease)
	var state variant
	if hr := comCall(acc, vtAccState, uintptr(unsafe.Pointer(&child)), uintptr(unsafe.Pointer(&state))); failed(hr) || state.vt != vtI4 {
		procVariantClear.Call(uintptr(unsafe.Pointer(&state)))
		return false, false
	}
	return state.val&stateProtected != 0, true
}
