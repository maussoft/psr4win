//go:build windows

package recorder

// What is typed is recorded as text, unless it goes into a password box.
//
// Whether it does is not known when a key comes: asking takes too long to
// hold up every key, and the program has not handled the key yet. So the
// text of a run of typing is kept apart until it is decided, see typing,
// and it is shown only when every answer on the way was that it is not a
// password. Any doubt, and the run shows as dots.

import (
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// settle is how long after a character it is asked what has the focus.
	// By then the program has handled the character, and the keys before
	// it that moved the focus.
	settle = 100 * time.Millisecond
	// between is the least time from one check to the next, for typing
	// that goes on and on.
	between = 200 * time.Millisecond
	// keyTime is how long a key that ends a run of typing may be held up
	// to ask it one last time, before the key moves the focus.
	keyTime = 100 * time.Millisecond

	// toUnicodeKeepState makes ToUnicodeEx leave the keyboard alone:
	// without it a dead key (an accent that waits for its letter) would be
	// used up here and lost to the program that is typed in. It exists
	// since Windows 10 version 1607, which is build 14393.
	toUnicodeKeepState = 0x4
	keepStateBuild     = 14393
)

// typing is a run of typed text of which it is not decided yet whether it
// is shown. It runs from the first character to the key or the click that
// can move the focus. The answers come from the accessibility thread.
type typing struct {
	mu      sync.Mutex
	last    time.Time // when the last character was typed
	checked time.Time // when the last check that was answered began
	checks  int       // how many were answered
	secret  bool      // one of them found a password box, or nothing
	armed   bool      // a check is on its way
	closed  bool      // decided: later answers do not count
}

// verdict is the answer to the last check of a run, which the key or the
// click that ends the run waits for.
type verdict struct {
	secret chan bool
	until  time.Time // how long it can wait
}

// canType tells whether this Windows can tell what a key types without
// disturbing the typing.
func canType() bool {
	return windows.RtlGetVersion().BuildNumber >= keepStateBuild
}

// typed handles a key that types a character.
func (r *Recorder) typed(e *keyEvent) {
	if !r.text || e == nil {
		r.keys.Type()
		return
	}
	s := r.chars(e)
	if s == "" {
		return
	}
	r.keys.Text(s)
	t := r.typing
	if t == nil {
		t = &typing{}
		r.typing = t
	}
	t.mu.Lock()
	t.last = time.Now()
	arm := !t.armed && !t.secret
	if arm {
		t.armed = true
	}
	t.mu.Unlock()
	if arm {
		r.checkLater(t, settle)
	}
}

// checkLater asks what has the focus in a while. When that cannot be asked
// the run stays without an answer, and is not shown.
func (r *Recorder) checkLater(t *typing, after time.Duration) {
	time.AfterFunc(after, func() {
		r.access.put(func() { r.check(t) })
	})
}

// check asks what has the focus during a run of typing. It runs on the
// accessibility thread.
func (r *Recorder) check(t *typing) {
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return
	}
	start := time.Now()
	secret, why := r.access.secret()
	r.log("typing: secret %v (%s) in %v", secret, why, time.Since(start).Round(time.Millisecond))
	var again time.Duration
	t.mu.Lock()
	if !t.closed {
		t.checks++
		t.checked = start
		t.secret = t.secret || secret
		t.armed = false
		// A character that came shortly before this check, or during it,
		// gets a later one.
		if due := t.last.Add(settle); due.After(start) && !t.secret {
			t.armed = true
			again = max(time.Until(due), time.Until(start.Add(between)), time.Millisecond)
		}
	}
	t.mu.Unlock()
	if again > 0 {
		r.checkLater(t, again)
	}
}

// final begins the last check of the run of typing that goes on, for a key
// or a click that is held up until the answer is there, or until the given
// time. It returns nil when there is nothing to ask: seal then goes by the
// answers so far.
func (r *Recorder) final(until time.Time) *verdict {
	t := r.typing
	if t == nil || !r.keys.Typing() {
		return nil
	}
	t.mu.Lock()
	secret := t.secret
	t.mu.Unlock()
	if secret {
		return nil
	}
	v := &verdict{secret: make(chan bool, 1), until: until}
	start := time.Now()
	ok := r.access.put(func() {
		secret, why := r.access.secret()
		r.log("typing: secret %v (%s) in %v, at its end", secret, why, time.Since(start).Round(time.Millisecond))
		v.secret <- secret
	})
	if !ok {
		return nil
	}
	return v
}

// seal ends the run of typing that goes on and decides whether its text is
// shown. With a last check it waits for the answer. Without one, the text
// is shown when a check after the last character was answered.
func (r *Recorder) seal(final *verdict) {
	t := r.typing
	r.typing, r.dead = nil, 0
	if t == nil {
		r.keys.Seal(false)
		return
	}
	show := false
	if final != nil {
		select {
		case secret := <-final.secret:
			show = !secret
		case <-time.After(max(time.Until(final.until), time.Millisecond)):
			select {
			case secret := <-final.secret:
				show = !secret
			default:
				r.log("typing: no answer in time")
			}
		}
	}
	t.mu.Lock()
	t.closed = true
	switch {
	case t.secret:
		show = false
	case final == nil:
		show = t.checks > 0 && !t.checked.Before(t.last.Add(settle))
	}
	t.mu.Unlock()
	r.keys.Seal(show)
}

// chars returns what a key types, in the keyboard layout of the window
// that is typed in. A dead key types nothing until its letter comes.
func (r *Recorder) chars(e *keyEvent) string {
	// The keys that change what a key types. Ctrl and Alt are held
	// together here only as AltGr.
	var state [256]byte
	for _, vk := range []uintptr{vkShift, vkControl, vkMenu} {
		if keyHeld(vk) {
			state[vk] = 0x80
		}
	}
	if caps, _, _ := procGetKeyState.Call(vkCapital); caps&1 != 0 {
		state[vkCapital] = 1
	}
	layout, _, _ := procGetKeyboardLayout.Call(windowThread(focusWindow()))
	if layout == 0 {
		layout, _, _ = procGetKeyboardLayout.Call(0)
	}
	var buf [16]uint16
	ret, _, _ := procToUnicodeEx.Call(uintptr(e.vk), uintptr(e.scan), uintptr(unsafe.Pointer(&state[0])),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), toUnicodeKeepState, layout)
	n := int(int32(ret))
	dead := r.dead
	r.dead = 0
	if n < 0 {
		// A dead key. A second one in a row types both accents.
		if dead != 0 {
			return string(dead) + printable(buf[:1])
		}
		if c := []rune(printable(buf[:1])); len(c) == 1 {
			r.dead = c[0]
		}
		return ""
	}
	s := printable(buf[:min(n, len(buf))])
	// Windows puts the accent of a dead key on the letter by itself, when
	// the program has handled the dead key by now. A bare letter means
	// that it has not.
	if c := []rune(s); dead != 0 && len(c) == 1 && c[0] < 0x80 && c[0] != dead {
		return accent(dead, c[0])
	}
	return s
}

// printable returns the characters of UTF-16 text that can be seen.
func printable(text []uint16) string {
	var out []rune
	for _, c := range utf16.Decode(text) {
		if c >= 0x20 && c != 0x7F {
			out = append(out, c)
		}
	}
	return string(out)
}

// accents are the accents of dead keys, by themselves and as they go on a
// letter.
var accents = map[rune]rune{
	'\'': 0x301, '´': 0x301, '`': 0x300, '^': 0x302, '"': 0x308, '¨': 0x308, '~': 0x303,
	'¸': 0x327, 'ˇ': 0x30C, '°': 0x30A, '˚': 0x30A, '˝': 0x30B, '˛': 0x328, '˘': 0x306, '˙': 0x307, '¯': 0x304,
}

// accent puts the accent of a dead key on a letter, as Windows does: ´ and
// e make é. An accent that does not go on the letter is typed before it,
// and with a space it is typed by itself.
func accent(dead, letter rune) string {
	if letter == ' ' {
		return string(dead)
	}
	// The US-International keyboard makes a c with a cedilla of ' and c.
	if dead == '\'' && (letter == 'c' || letter == 'C') {
		return string(letter + 'ç' - 'c')
	}
	if mark, ok := accents[dead]; ok && procNormalizeString.Find() == nil {
		src := utf16.Encode([]rune{letter, mark})
		var dst [8]uint16
		n, _, _ := procNormalizeString.Call(1, uintptr(unsafe.Pointer(&src[0])), uintptr(len(src)), // NormalizationC
			uintptr(unsafe.Pointer(&dst[0])), uintptr(len(dst)))
		if int32(n) > 0 && int(n) <= len(dst) {
			if c := utf16.Decode(dst[:n]); len(c) == 1 {
				return string(c)
			}
		}
	}
	return string(dead) + string(letter)
}
