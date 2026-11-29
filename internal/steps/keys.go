package steps

import (
	"strconv"
	"strings"
)

// The keyboard input of a step is told like Problem Steps Recorder did:
// "... Tab ... Enter", with the keys that do something by their names.
// Problem Steps Recorder never told what was typed: the dots stand for
// typing. Here the text can be told too, as in `"hello" Tab ... Enter`,
// and the dots are left for what is not to be shown, like a password.

// KeyKind is what a key does to the text of the keyboard input.
type KeyKind int

const (
	KeyModifier KeyKind = iota // Shift, Ctrl, Alt and Win: nothing by themselves
	KeyTyping                  // a character: its text, or "..."
	KeyNamed                   // a key that moves or edits, like Tab: its name
	KeyAction                  // a key that does something, like Enter: its name, and the step ends
)

// Mods are the modifier keys that are held down.
type Mods struct{ Ctrl, Alt, Shift, Win bool }

// Virtual key codes of Windows.
const (
	vkBack     = 0x08
	vkTab      = 0x09
	vkReturn   = 0x0D
	vkShift    = 0x10
	vkControl  = 0x11
	vkMenu     = 0x12
	vkPause    = 0x13
	vkCapital  = 0x14
	vkEscape   = 0x1B
	vkSpace    = 0x20
	vkPrior    = 0x21
	vkNext     = 0x22
	vkEnd      = 0x23
	vkHome     = 0x24
	vkLeft     = 0x25
	vkUp       = 0x26
	vkRight    = 0x27
	vkDown     = 0x28
	vkSnapshot = 0x2C
	vkInsert   = 0x2D
	vkDelete   = 0x2E
	vkLWin     = 0x5B
	vkRWin     = 0x5C
	vkApps     = 0x5D
	vkNumpad0  = 0x60
	vkMultiply = 0x6A
	vkDivide   = 0x6F
	vkF1       = 0x70
	vkF24      = 0x87
	vkNumLock  = 0x90
	vkScroll   = 0x91
	vkLShift   = 0xA0
	vkRMenu    = 0xA5
)

var namedKeys = map[uint32]string{
	vkBack: "Backspace", vkTab: "Tab", vkPrior: "Page Up", vkNext: "Page Down",
	vkEnd: "End", vkHome: "Home", vkLeft: "Left", vkUp: "Up", vkRight: "Right",
	vkDown: "Down", vkInsert: "Insert", vkDelete: "Delete",
}

var actionKeys = map[uint32]string{
	vkReturn: "Enter", vkEscape: "Esc", vkPause: "Pause", vkSnapshot: "Print Screen",
	vkApps: "Menu",
	// The browser, volume, media and launch keys.
	0xA6: "Browser Back", 0xA7: "Browser Forward", 0xA8: "Browser Refresh", 0xA9: "Browser Stop",
	0xAA: "Browser Search", 0xAB: "Browser Favorites", 0xAC: "Browser Home",
	0xAD: "Volume Mute", 0xAE: "Volume Down", 0xAF: "Volume Up",
	0xB0: "Next Track", 0xB1: "Previous Track", 0xB2: "Stop Media", 0xB3: "Play/Pause",
	0xB4: "Launch Mail", 0xB5: "Launch Media", 0xB6: "Launch App 1", 0xB7: "Launch App 2",
}

// typingKeys names the character keys, for use in a shortcut like Ctrl+/.
// The names are those of the US keyboard.
var typingKeys = map[uint32]string{
	vkSpace: "Space",
	0xBA:    ";", 0xBB: "=", 0xBC: ",", 0xBD: "-", 0xBE: ".", 0xBF: "/", 0xC0: "`",
	0xDB: "[", 0xDC: `\`, 0xDD: "]", 0xDE: "'",
	vkMultiply: "Num *", 0x6B: "Num +", 0x6D: "Num -", 0x6E: "Num .", vkDivide: "Num /",
}

// Key names a key by its virtual key code and tells its kind.
func Key(vk uint32) (string, KeyKind) {
	switch {
	case vk == vkShift || vk == vkControl || vk == vkMenu || vk == vkLWin || vk == vkRWin ||
		vk >= vkLShift && vk <= vkRMenu || vk == vkCapital || vk == vkNumLock || vk == vkScroll:
		return "", KeyModifier
	case vk >= vkF1 && vk <= vkF24:
		return "F" + strconv.Itoa(int(vk-vkF1+1)), KeyAction
	case vk >= '0' && vk <= '9' || vk >= 'A' && vk <= 'Z':
		return string(rune(vk)), KeyTyping
	case vk >= vkNumpad0 && vk <= vkNumpad0+9:
		return "Num " + strconv.Itoa(int(vk-vkNumpad0)), KeyTyping
	}
	if name, ok := namedKeys[vk]; ok {
		return name, KeyNamed
	}
	if name, ok := actionKeys[vk]; ok {
		return name, KeyAction
	}
	if name, ok := typingKeys[vk]; ok {
		return name, KeyTyping
	}
	return "", KeyTyping // a key of some keyboard layout: a character
}

// Combo names a key that is pressed while modifiers are held. With Ctrl,
// Alt or Win it is a shortcut, like "Ctrl+Shift+S", which is an action. A
// character with or without Shift stays typing.
func Combo(vk uint32, m Mods) (string, KeyKind) {
	name, kind := Key(vk)
	if kind == KeyModifier {
		return "", KeyModifier
	}
	shortcut := m.Ctrl || m.Alt || m.Win
	if !shortcut && (kind == KeyTyping || !m.Shift) {
		return name, kind
	}
	if name == "" {
		name = "key"
	}
	var b strings.Builder
	for _, mod := range []struct {
		held bool
		name string
	}{{m.Ctrl, "Ctrl"}, {m.Alt, "Alt"}, {m.Shift, "Shift"}, {m.Win, "Win"}} {
		if mod.held {
			b.WriteString(mod.name + "+")
		}
	}
	b.WriteString(name)
	if shortcut {
		kind = KeyAction
	}
	return b.String(), kind
}

// Keys collects the keyboard input of one step. Typing is in it as a run
// of characters. A run stays open while the typing goes on, and is sealed
// when it is known whether its text may be shown: text that went into a
// password box is not, and shows as dots.
type Keys struct {
	parts []keyPart
}

type keyPart struct {
	name  string // of a key; empty for typing
	count int    // how often the key was pressed
	text  []rune // what was typed, of typing that may be shown
	open  bool   // typing that goes on: not decided yet whether it is shown
	shown bool   // typing whose text is shown
}

// last returns the typing that goes on, or nil.
func (k *Keys) last() *keyPart {
	if n := len(k.parts); n > 0 && k.parts[n-1].open {
		return &k.parts[n-1]
	}
	return nil
}

// Type adds the typing of a character that is not shown. Typing that goes
// on is not shown with it.
func (k *Keys) Type() {
	k.Seal(false)
	if n := len(k.parts); n > 0 && k.parts[n-1].name == "" && !k.parts[n-1].shown {
		return
	}
	k.parts = append(k.parts, keyPart{count: 1})
}

// Text adds characters to the typing that goes on.
func (k *Keys) Text(s string) {
	if s == "" {
		return
	}
	p := k.last()
	if p == nil {
		k.parts = append(k.parts, keyPart{count: 1, open: true})
		p = &k.parts[len(k.parts)-1]
	}
	p.text = append(p.text, []rune(s)...)
}

// Typing tells that there is typing that goes on.
func (k *Keys) Typing() bool { return k.last() != nil }

// Erase takes the last character from the typing that goes on, as
// Backspace does. It reports false when there is none to take, and
// Backspace is a key like any other.
func (k *Keys) Erase() bool {
	p := k.last()
	if p == nil {
		return false
	}
	p.text = p.text[:len(p.text)-1]
	if len(p.text) == 0 {
		k.parts = k.parts[:len(k.parts)-1]
	}
	return true
}

// Seal ends the typing that goes on. With show its text is shown, without
// it the typing shows as dots.
func (k *Keys) Seal(show bool) {
	p := k.last()
	if p == nil {
		return
	}
	p.open, p.shown = false, show
	if !show {
		p.text = nil
	}
}

// Press adds a key by its name. The same key again is counted. Typing that
// still goes on is not shown: who shows it seals it first.
func (k *Keys) Press(name string) {
	k.Seal(false)
	if n := len(k.parts); n > 0 && k.parts[n-1].name == name {
		k.parts[n-1].count++
		return
	}
	k.parts = append(k.parts, keyPart{name: name, count: 1})
}

// Empty tells that no key was added.
func (k *Keys) Empty() bool { return len(k.parts) == 0 }

// Reset removes the keys.
func (k *Keys) Reset() { k.parts = nil }

// String returns the keys as text, like `"hello" Tab x2 ... Enter`: what
// was typed between quotes, dots for typing that is not shown and the keys
// by their names.
func (k *Keys) String() string {
	var out []string
	for _, p := range k.parts {
		switch {
		case p.name == "" && p.shown:
			out = append(out, `"`+string(p.text)+`"`)
		case p.name == "":
			if n := len(out); n == 0 || out[n-1] != "..." {
				out = append(out, "...")
			}
		case p.count > 1:
			out = append(out, p.name+" x"+strconv.Itoa(p.count))
		default:
			out = append(out, p.name)
		}
	}
	return strings.Join(out, " ")
}
