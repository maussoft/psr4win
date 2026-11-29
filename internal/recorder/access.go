//go:build windows

package recorder

// What is under the pointer: its name ("Save"), what it is ("button") and
// where it is. Windows knows that through UI Automation, and for older
// programs through Microsoft Active Accessibility (MSAA). Both ask the
// program that owns the window, which can take a while, or forever when the
// program hangs. So the asking is done by one thread of its own, and the
// recorder waits for an answer only as long as it can afford.

import (
	"image"
	"runtime"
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
	queue chan *lookup
	log   func(format string, args ...any)

	uia      uintptr // IUIAutomation, 0 without
	uiaFails int
}

func newAccess(log func(string, ...any)) *access {
	a := &access{queue: make(chan *lookup, 16), log: log}
	go a.run()
	return a
}

// ask puts a question in the queue. It returns nil when the queue is full,
// which is when a program keeps the thread waiting.
func (a *access) ask(pt point) *lookup {
	l := &lookup{pt: pt, asked: time.Now(), done: make(chan element, 1)}
	select {
	case a.queue <- l:
		return l
	default:
		return nil
	}
}

// close ends the thread, after the questions that are in the queue.
func (a *access) close() { close(a.queue) }

func (a *access) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, 0); !failed(hr) { // COINIT_MULTITHREADED
		defer procCoUninitialize.Call()
	}
	a.uia = createAutomation()
	a.log("accessibility: UI Automation %v", a.uia != 0)
	for l := range a.queue {
		var el element
		if time.Since(l.asked) < staleAfter {
			el = a.find(l.pt)
			a.log("element at %d,%d: %q (%s) class %q id %q rect %v, %s in %v", l.pt.x, l.pt.y,
				el.name, el.kind, el.class, el.id, el.rect, el.source, time.Since(l.asked).Round(time.Millisecond))
		}
		l.done <- el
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
	if a.uia != 0 {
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
		// Wine has UI Automation, but not this part of it.
		if uint32(hr) == eNotImpl {
			if a.uiaFails++; a.uiaFails >= 3 {
				comCall(a.uia, vtRelease)
				a.uia = 0
			}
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

const vtI4 = 3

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
