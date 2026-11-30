//go:build windows

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/mevdschee/psr4win/internal/config"
	"github.com/mevdschee/psr4win/internal/recorder"
	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

const (
	appName = "psr4win"
	repoURL = "https://github.com/mevdschee/psr4win"
	author  = "Maurits van der Schee"
	iconId  = 1 // RT_GROUP_ICON "#1" in winres/winres.json

	// windowClass is the class of the main window, by which "psr4win
	// /stop" finds the psr4win that is recording.
	windowClass = "psr4win"

	hint = "Click Start Record and do the steps that show the problem.\n\n" +
		"psr4win takes a screenshot at every click. What you type is not recorded."

	timerClock = 1

	textStart  = "St&art Record"
	textPause  = "P&ause Record"
	textResume = "Resume Record"
)

// Menu and accelerator commands.
const (
	cmdNew uint16 = 0x9000 + iota
	cmdExport
	cmdSettings
	cmdExit
	cmdUndo
	cmdRedo
	cmdRecord // start, pause or resume
	cmdStop
	cmdComment
	cmdEdit
	cmdTime      // set how long the step is shown in the video
	cmdBoxRemove // remove the selected masking box from this step on
	cmdBoxFirst  // go to the first step that has the selected masking box
	cmdUnbox     // remove all masking boxes from this step on
	cmdDelete    // delete the step
	cmdDel       // the Del key: the selected masking box, or else the step
	cmdHelp
	cmdUpdate
	cmdAbout
)

// state is what the recorder is doing.
type state int

const (
	stopped state = iota
	recording
	paused
)

// Options are the command line arguments.
type Options struct {
	Start  bool   // start to record right away
	Output string // export the recording to this file when it stops, and exit
	Demo   bool   // open with a recording that is made up, and keep no settings
}

// App is the main window with its recording.
type App struct {
	wnd        *ui.Main
	sb         *ui.StatusBar
	list       *ui.ListView
	btnRecord  *ui.Button
	btnStop    *ui.Button
	btnComment *ui.Button
	menu       win.HMENU
	cfg        *config.Settings
	cfgDir     string
	version    string
	opts       Options

	rec      *steps.Recording   // nil before the first recording
	recorder *recorder.Recorder // while recording
	state    state
	dirty    bool   // there are steps that are not saved
	path     string // the file the steps were saved in
	message  string // what the status bar tells
	posted   atomic.Bool

	shown int      // the step whose screenshot is shown, -1 for none
	pic   *picture // that screenshot, nil until it is drawn
	picOf *byte    // the file of that screenshot, to tell when it changes

	// Where the screenshot is drawn in the view, empty without one, and
	// the masking box that is being drawn on it with the mouse.
	shot           win.RECT
	boxing         bool
	boxFrom, boxTo win.POINT // in the window
	selBox         int       // the masking box that is selected, 0 for none
	skipMenu       bool      // the right button gave up a box: no menu when it goes up

	// While recording the window is only the bar, on top of all others.
	compact bool
	normal  win.WINDOWPLACEMENT // where the whole window was

	dpi      int     // of the screen the window is on
	font     uintptr // of the buttons, the list and what is drawn
	textLeft int32   // where the text in the bar starts

	// The view as it is on screen: the text and the screenshot of the step
	// at the size of the window. Painting copies it; it is drawn again
	// when the step, the size or the colours change.
	memDC      win.HDC
	memBmp     win.HBITMAP
	oldBmp     win.HBITMAP
	memW, memH int32
	drawn      bool
	sizing     bool // the window is being dragged to another size
	rough      bool // the view was drawn fast and not well, while sizing

	title    string
	status   [4]string
	sbHooked bool

	logFile *os.File
	logMu   sync.Mutex
}

// wmStop is what "psr4win /stop" sends to the window, wmChanged what the
// recorder posts when a step changed and wmStart runs once the window is up.
var wmStop = func() co.WM {
	id, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr("psr4win.stop"))))
	return co.WM(id)
}()

const (
	wmStart   = co.WM(wmUser + 100)
	wmChanged = co.WM(wmUser + 101)
)

// Stop tells the psr4win that is running to stop recording. It reports
// whether there is one.
func Stop() bool {
	h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(utf16Ptr(windowClass))), 0)
	if h == 0 {
		return false
	}
	procPostMessageW.Call(h, uintptr(wmStop), 0, 0)
	return true
}

// Run shows the main window and returns the exit code.
func Run(version string, opts Options) int {
	a := &App{version: version, opts: opts, shown: -1, dpi: 96}
	a.cfgDir, _ = config.Dir()
	a.cfg = config.Default()
	if !opts.Demo {
		a.cfg = config.Load(a.cfgDir)
	}
	a.openLog()
	initTheme()

	a.menu = buildMenu()
	a.wnd = ui.NewMain(ui.OptsMain().
		ClassName(windowClass).
		Title(appName).
		ClassIconId(iconId).
		ClassBrush(win.HBRUSH(0)).
		Menu(a.menu).
		AccelTable(accelerators()).
		Size(ui.Dpi(980, 620)).
		Center(true).
		CmdShow(a.showCommand()).
		Style(co.WS_OVERLAPPEDWINDOW | co.WS_CLIPCHILDREN))

	// The places and sizes are those of layout, which runs when the window
	// is there.
	button := func(text string) *ui.Button {
		return ui.NewButton(a.wnd, ui.OptsButton().Text(text).Position(ui.Dpi(10, 8)).Width(ui.DpiX(124)).Height(ui.DpiY(30)))
	}
	a.btnRecord = button(textStart)
	a.btnStop = button("St&op Record")
	a.btnComment = button("Add &Comment")
	a.list = ui.NewListView(a.wnd, ui.OptsListView().
		Position(0, ui.DpiY(46)).Size(ui.Dpi(320, 200)).
		CtrlStyle(co.LVS_REPORT|co.LVS_NOCOLUMNHEADER|co.LVS_SINGLESEL|co.LVS_SHOWSELALWAYS|co.LVS_OWNERDATA).
		CtrlExStyle(co.LVS_EX_FULLROWSELECT|co.LVS_EX_DOUBLEBUFFER).
		WndStyle(co.WS_CHILD|co.WS_GROUP|co.WS_TABSTOP).
		WndExStyle(co.WS_EX_LEFT).
		Column("Step", ui.DpiX(300)))
	a.sb = ui.NewStatusBar(a.wnd, ui.OptsStatusBar().
		FlexPart(1, "").
		FixedPart(ui.DpiX(90), "").
		FixedPart(ui.DpiX(110), "").
		FixedPart(ui.DpiX(90), ""))

	a.events()
	code := a.wnd.RunAsMain()
	if a.logFile != nil {
		a.logFile.Close()
	}
	return code
}

func buildMenu() win.HMENU {
	bar, _ := win.CreateMenu()
	popup := func(title string, items ...any) {
		m, _ := win.CreatePopupMenu()
		for i := 0; i < len(items); i++ {
			if id, ok := items[i].(uint16); ok {
				i++
				appendMenu(m, mfString, uintptr(id), items[i].(string))
			} else {
				appendMenu(m, mfSeparator, 0, "")
			}
		}
		appendMenu(bar, mfPopup, uintptr(m), title)
	}
	popup("&File",
		cmdNew, "&New Recording\tCtrl+N",
		cmdExport, "&Export...\tCtrl+E",
		nil,
		cmdSettings, "Se&ttings...",
		nil,
		cmdExit, "E&xit")
	popup("&Edit",
		cmdUndo, "&Undo\tCtrl+Z",
		cmdRedo, "&Redo\tCtrl+Y")
	popup("&Record",
		cmdRecord, "&Start Record\tAlt+A",
		cmdStop, "S&top Record\tAlt+O",
		nil,
		cmdComment, "Add &Comment...\tAlt+C")
	popup("&Step",
		cmdEdit, "&Edit Description...\tF2",
		cmdTime, "Edit &Time...\tF3",
		nil,
		cmdBoxRemove, "&Remove Masking Box\tDel",
		cmdBoxFirst, "&Jump to First Occurrence",
		cmdUnbox, "Remove &All Masking Boxes",
		nil,
		cmdDelete, "&Delete Step\tDel")
	popup("&Help",
		cmdHelp, "View &Help\tF1",
		cmdUpdate, "Check for &Updates...",
		nil,
		cmdAbout, "&About "+appName)
	return bar
}

func accelerators() win.HACCEL {
	const (
		key   = co.ACCELF_VIRTKEY
		ctrl  = co.ACCELF_VIRTKEY | co.ACCELF_CONTROL
		shift = co.ACCELF_VIRTKEY | co.ACCELF_CONTROL | co.ACCELF_SHIFT
		alt   = co.ACCELF_VIRTKEY | co.ACCELF_ALT
	)
	h, _ := win.CreateAcceleratorTable(
		win.ACCEL{FVirt: ctrl, Key: co.VK('N'), Cmd: cmdNew},
		win.ACCEL{FVirt: ctrl, Key: co.VK('E'), Cmd: cmdExport},
		win.ACCEL{FVirt: ctrl, Key: co.VK('S'), Cmd: cmdExport}, // the key of saving, which this is
		win.ACCEL{FVirt: ctrl, Key: co.VK('W'), Cmd: cmdExit},
		win.ACCEL{FVirt: ctrl, Key: co.VK('Z'), Cmd: cmdUndo},
		win.ACCEL{FVirt: ctrl, Key: co.VK('Y'), Cmd: cmdRedo},
		win.ACCEL{FVirt: shift, Key: co.VK('Z'), Cmd: cmdRedo},
		// The keys of Problem Steps Recorder.
		win.ACCEL{FVirt: alt, Key: co.VK('A'), Cmd: cmdRecord},
		win.ACCEL{FVirt: alt, Key: co.VK('O'), Cmd: cmdStop},
		win.ACCEL{FVirt: alt, Key: co.VK('C'), Cmd: cmdComment},
		win.ACCEL{FVirt: key, Key: co.VK_F2, Cmd: cmdEdit},
		win.ACCEL{FVirt: key, Key: co.VK_F3, Cmd: cmdTime},
		win.ACCEL{FVirt: key, Key: co.VK_DELETE, Cmd: cmdDel},
		win.ACCEL{FVirt: key, Key: co.VK_F1, Cmd: cmdHelp},
	)
	return h
}

func (a *App) events() {
	on := a.wnd.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		a.restoreWindow()
		a.setDpi(a.wnd.Hwnd().GetDpiForWindow())
		a.applyTheme()
		a.update()
		// Start to record once the window is up.
		a.wnd.Hwnd().PostMessage(wmStart, 0, 0)
		return 0
	})
	on.Wm(wmStart, func(_ ui.Wm) uintptr {
		if a.opts.Demo {
			a.demo()
		}
		if a.opts.Start {
			a.start()
		}
		return 0
	})
	on.Wm(wmStop, func(_ ui.Wm) uintptr {
		a.stop()
		return 0
	})
	on.Wm(wmChanged, func(_ ui.Wm) uintptr {
		a.posted.Store(false)
		a.stepsChanged()
		return 0
	})
	on.WmSize(func(p ui.WmSize) {
		if p.Request() != co.SIZE_REQ_MINIMIZED {
			a.layout()
		}
	})
	on.WmEnterSizeMove(func() { a.sizing = true })
	on.WmExitSizeMove(func() {
		a.sizing = false
		if a.rough {
			a.redraw()
		}
	})
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmPaint(a.paint)
	on.WmTimer(timerClock, func() { a.invalidateBar() })
	on.WmClose(func() {
		a.stop()
		if !a.confirmExport() {
			return
		}
		a.saveSettings()
		a.wnd.Hwnd().DestroyWindow()
	})
	on.WmDestroy(func() {
		a.freePicture()
		if a.memDC != 0 {
			a.memDC.SelectObjectBmp(a.oldBmp)
			a.memBmp.DeleteObject()
			a.memDC.DeleteDC()
		}
		deleteObject(a.font)
	})
	on.Wm(co.WM_QUERYENDSESSION, func(_ ui.Wm) uintptr {
		a.saveSettings()
		return 1
	})
	on.WmInitMenuPopup(func(_ ui.WmInitMenuPopup) { a.enableCommands() })
	on.WmGetMinMaxInfo(func(p ui.WmGetMinMaxInfo) {
		if a.compact {
			p.Info().PtMinTrackSize = win.POINT{X: 1, Y: 1}
			return
		}
		p.Info().PtMinTrackSize = win.POINT{X: a.px(560), Y: a.px(320)}
	})
	// The window went to a screen with another scale.
	on.Wm(co.WM_DPICHANGED, func(p ui.Wm) uintptr {
		a.setDpi(int(p.WParam & 0xFFFF))
		if a.compact {
			a.fitBar(false)
		} else {
			rc := *(**win.RECT)(unsafe.Pointer(&p.LParam)) // the size for that scale
			a.wnd.Hwnd().SetWindowPos(0, win.POINT{X: rc.Left, Y: rc.Top},
				win.SIZE{Cx: rc.Right - rc.Left, Cy: rc.Bottom - rc.Top}, co.SWP_NOZORDER|co.SWP_NOACTIVATE)
		}
		return 0
	})
	for _, msg := range []co.WM{wmSettingChange, co.WM_SYSCOLORCHANGE, co.WM_THEMECHANGED} {
		on.Wm(msg, func(p ui.Wm) uintptr {
			if loadTheme() || p.Msg != wmSettingChange {
				a.applyTheme()
			}
			return a.wnd.Hwnd().DefWindowProc(p.Msg, p.WParam, p.LParam)
		})
	}
	a.menuBarEvents()

	a.btnRecord.On().BnClicked(a.record)
	a.btnStop.On().BnClicked(a.stop)
	a.btnComment.On().BnClicked(a.comment)
	a.listEvents()
	a.boxEvents()

	commands := map[uint16]func(){
		cmdNew:       a.newRecording,
		cmdExport:    func() { a.export() },
		cmdSettings:  a.showSettings,
		cmdExit:      func() { a.wnd.Hwnd().PostMessage(co.WM_CLOSE, 0, 0) },
		cmdUndo:      a.undo,
		cmdRedo:      a.redo,
		cmdRecord:    a.record,
		cmdStop:      a.stop,
		cmdComment:   a.comment,
		cmdEdit:      a.editStep,
		cmdTime:      a.editTime,
		cmdBoxRemove: a.removeBox,
		cmdBoxFirst:  a.firstOfBox,
		cmdUnbox:     a.clearBoxes,
		cmdDel: func() {
			if a.selBox != 0 {
				a.removeBox()
			} else {
				a.deleteStep()
			}
		},
		cmdDelete: a.deleteStep,
		cmdHelp:   func() { shellOpen(a.wnd.Hwnd(), repoURL+"#readme") },
		cmdUpdate: a.checkForUpdates,
		cmdAbout:  func() { showAbout(a) },
	}
	for id, fn := range commands {
		on.WmCommandAccelMenu(id, func() {
			// A key can ask for what its menu item does not offer now.
			if a.allowed(id) {
				fn()
			}
		})
	}
}

// allowed tells whether a command can run in the state of the window.
func (a *App) allowed(id uint16) bool {
	busy := a.state != stopped
	switch id {
	case cmdStop, cmdComment:
		return busy
	case cmdNew, cmdExport:
		return !busy && a.count() > 0
	case cmdEdit, cmdTime, cmdDelete:
		return !busy && a.selected() >= 0
	case cmdUndo:
		return !busy && a.rec != nil && a.rec.CanUndo()
	case cmdRedo:
		return !busy && a.rec != nil && a.rec.CanRedo()
	case cmdUnbox:
		s, ok := a.step(a.selected())
		return !busy && ok && len(s.Boxes) > 0
	case cmdBoxRemove:
		return !busy && a.selBox != 0
	case cmdBoxFirst:
		first, ok := 0, false
		if a.rec != nil && a.selBox != 0 {
			first, ok = a.rec.FirstStep(a.selBox)
		}
		return !busy && ok && first != a.shown
	case cmdDel:
		return !busy && (a.selBox != 0 || a.selected() >= 0)
	case cmdSettings, cmdUpdate, cmdAbout:
		return !busy
	}
	return true
}

func (a *App) enableCommands() {
	for _, id := range []uint16{cmdNew, cmdExport, cmdSettings, cmdUndo, cmdRedo, cmdStop, cmdComment,
		cmdEdit, cmdTime, cmdBoxRemove, cmdBoxFirst, cmdUnbox, cmdDelete, cmdUpdate, cmdAbout} {
		flags := uintptr(mfGrayed)
		if a.allowed(id) {
			flags = 0
		}
		procEnableMenuItem.Call(uintptr(a.menu), uintptr(id), flags)
	}
	setMenuText(a.menu, cmdRecord, map[state]string{
		stopped: "&Start Record\tAlt+A", recording: "&Pause Record\tAlt+A", paused: "&Resume Record\tAlt+A"}[a.state])
}

// ---- window ----

// px is a size of 96 dots per inch at the scale of the window's screen.
func (a *App) px(n int) int32 { return int32(n * a.dpi / 96) }

// setDpi takes over the scale of the screen the window is on.
func (a *App) setDpi(dpi int) {
	if dpi < 96 {
		dpi = 96
	}
	a.dpi = dpi
	lf := messageFont() // at the scale of the main screen
	lf.Height = lf.Height * int32(dpi) / int32(ui.DpiY(96))
	old := a.font
	a.font = createFont(&lf)
	for _, h := range []win.HWND{a.btnRecord.Hwnd(), a.btnStop.Hwnd(), a.btnComment.Hwnd(), a.list.Hwnd()} {
		h.SendMessage(co.WM_SETFONT, win.WPARAM(a.font), 1)
	}
	deleteObject(old)
	a.layout()
}

// menuLine is the height of the line between the menu bar and the bar in
// dark mode, at the top of the client area. In light mode Windows draws
// the lines under the menu bar.
func (a *App) menuLine() int32 {
	if ownBar && !a.compact {
		return 1
	}
	return 0
}

// barHeight is the height of the bar with the buttons.
func (a *App) barHeight() int32 { return a.px(46) }

// barWidth is the width of the bar when it is all there is of the window:
// the buttons and room for the time and the number of steps.
func (a *App) barWidth() int32 { return a.px(10) + 3*a.px(124+8) + a.px(210) }

// bodyRect is the part of the window under the bar: the list and the view.
func (a *App) bodyRect() win.RECT {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	rc.Top = a.menuLine() + a.barHeight()
	if !a.compact {
		sr, _ := a.sb.Hwnd().GetWindowRect()
		rc.Bottom -= sr.Bottom - sr.Top
	}
	rc.Bottom = max(rc.Bottom, rc.Top)
	return rc
}

// listWidth is the width of the list of steps, 0 when there are none.
func (a *App) listWidth() int32 {
	if a.count() == 0 || a.compact {
		return 0
	}
	rc, _ := a.wnd.Hwnd().GetClientRect()
	return max(a.px(240), min(rc.Right*36/100, a.px(440)))
}

// viewRect is the part of the window for the step that is selected.
func (a *App) viewRect() win.RECT {
	rc := a.bodyRect()
	if w := a.listWidth(); w > 0 {
		rc.Left = min(w+1, rc.Right) // a line between the list and the view
	}
	return rc
}

// move places a child window.
func move(h win.HWND, x, y, cx, cy int32) {
	h.SetWindowPos(0, win.POINT{X: x, Y: y}, win.SIZE{Cx: max(cx, 0), Cy: max(cy, 0)},
		co.SWP_NOZORDER|co.SWP_NOACTIVATE)
}

// show shows or hides a child window without activating it.
func show(h win.HWND, on bool) {
	style, _ := h.GetWindowLongPtr(co.GWLP_STYLE)
	if on == (style&uintptr(co.WS_VISIBLE) != 0) {
		return
	}
	if on {
		h.ShowWindow(co.SW_SHOWNA)
	} else {
		h.ShowWindow(co.SW_HIDE)
	}
}

// layout places the buttons and the list.
func (a *App) layout() {
	if a.wnd.Hwnd() == 0 || a.list.Hwnd() == 0 {
		return
	}
	x, w, h := a.px(10), a.px(124), a.px(30)
	y := a.menuLine() + (a.barHeight()-h)/2
	for _, b := range []*ui.Button{a.btnRecord, a.btnStop, a.btnComment} {
		move(b.Hwnd(), x, y, w, h)
		x += w + a.px(8)
	}
	a.textLeft = x + a.px(8)
	lw := a.listWidth()
	show(a.list.Hwnd(), lw > 0)
	if lw > 0 {
		body := a.bodyRect()
		move(a.list.Hwnd(), 0, body.Top, lw, body.Bottom-body.Top)
		a.list.Hwnd().SendMessage(co.LVM_SETCOLUMNWIDTH, 0, win.LPARAM(^uintptr(1))) // LVSCW_AUTOSIZE_USEHEADER: all the width
	}
	a.redraw()
}

// restoreWindow puts the window, which is still hidden, where it was.
func (a *App) restoreWindow() {
	h := a.wnd.Hwnd()
	wp, err := h.GetWindowPlacement()
	if err == nil && a.cfg.Width >= 200 && a.cfg.Height >= 120 {
		wp.RcNormalPosition = win.RECT{Left: int32(a.cfg.X), Top: int32(a.cfg.Y), Right: int32(a.cfg.X + a.cfg.Width), Bottom: int32(a.cfg.Y + a.cfg.Height)}
		wp.ShowCmd = co.SW_HIDE
		wp.SetLength()
		h.SetWindowPlacement(&wp) // moves it back on screen when needed
	}
}

// showCommand tells how the window appears: as it was closed, unless a
// shortcut asks for minimized or maximized.
func (a *App) showCommand() co.SW {
	show := co.SW_SHOWNORMAL
	if a.cfg.Maximized {
		show = co.SW_SHOWMAXIMIZED
	}
	var si syscall.StartupInfo
	if syscall.GetStartupInfo(&si) == nil && si.Flags&1 != 0 { // STARTF_USESHOWWINDOW
		switch co.SW(si.ShowWindow) {
		case co.SW_SHOWMINIMIZED, co.SW_SHOWMAXIMIZED, co.SW_MINIMIZE, co.SW_SHOWMINNOACTIVE:
			show = co.SW(si.ShowWindow)
		}
	}
	return show
}

func (a *App) saveSettings() {
	h := a.wnd.Hwnd()
	if wp, err := h.GetWindowPlacement(); err == nil && !a.compact {
		rc := wp.RcNormalPosition
		a.cfg.X, a.cfg.Y = int(rc.Left), int(rc.Top)
		a.cfg.Width, a.cfg.Height = int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
		a.cfg.Maximized = h.IsZoomed()
	}
	a.keepSettings()
}

// keepSettings writes the settings to their file. The demo does not: it
// runs with the settings of a first run and leaves those of the user alone.
func (a *App) keepSettings() {
	if !a.opts.Demo {
		a.cfg.Save(a.cfgDir)
	}
}

// count is the number of recorded steps.
func (a *App) count() int {
	if a.rec == nil {
		return 0
	}
	return a.rec.Len()
}

// update refreshes the title, the buttons and the status bar, where they
// changed.
func (a *App) update() {
	n := a.count()
	title := appName
	switch {
	case a.state == recording:
		title = "Recording - " + appName
	case a.state == paused:
		title = "Paused - " + appName
	case n > 0:
		name := steps.Title
		if a.path != "" {
			name = filepath.Base(a.path)
		}
		if a.dirty {
			name = "*" + name
		}
		title = name + " - " + appName
	}
	if title != a.title {
		a.title = title
		a.wnd.Hwnd().SetWindowText(title)
	}
	record := map[state]string{stopped: textStart, recording: textPause, paused: textResume}[a.state]
	if a.btnRecord.Text() != record {
		a.btnRecord.SetText(record)
	}
	a.btnStop.Hwnd().EnableWindow(a.state != stopped)
	a.btnComment.Hwnd().EnableWindow(a.state != stopped)
	a.invalidateBar()

	var count, shot, total string
	if n == 1 {
		count = " 1 step"
	} else if n > 0 {
		count = fmt.Sprintf(" %d steps", n)
	}
	if s, ok := a.step(a.shown); ok && s.Width > 0 {
		shot = fmt.Sprintf(" %d x %d", s.Width, s.Height)
	}
	if n > 0 {
		total = " " + humanSize(a.rec.Size())
	}
	message := a.message
	if message == "" && a.state == stopped && n > 0 {
		message = "Check that nothing shows that is not for others to see. Drag on a screenshot to black out a part of it, there and on the steps after it."
	}
	a.setStatus(" "+message, count, shot, total)
}

func (a *App) setStatus(parts ...string) {
	for i, text := range parts {
		if a.status[i] != text {
			a.status[i] = text
			// Not windigo's SetText: it panics when the status bar says no,
			// which Wine's does for every text.
			send(a.sb.Hwnd(), co.SB_SETTEXT, uintptr(i), uintptr(unsafe.Pointer(utf16Ptr(text))))
		}
	}
}

func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d bytes", n)
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

// systemName names the Windows that the recording is made on.
func systemName() string {
	major, minor, build := windows.RtlGetNtVersionNumbers()
	build &= 0xFFFF
	name := fmt.Sprintf("Windows %d.%d", major, minor)
	if major == 10 {
		name = "Windows 10"
		if build >= 22000 {
			name = "Windows 11"
		}
	}
	return fmt.Sprintf("%s (build %d)", name, build)
}

// ---- the log ----

// openLog opens the file that PSR4WIN_LOG names. With it psr4win writes
// down what it records and what Windows tells about it, which helps to
// find out why a step is not described well.
func (a *App) openLog() {
	if name := os.Getenv("PSR4WIN_LOG"); name != "" {
		a.logFile, _ = os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
}

func (a *App) logf(format string, args ...any) {
	if a.logFile == nil {
		return
	}
	a.logMu.Lock()
	defer a.logMu.Unlock()
	fmt.Fprintf(a.logFile, time.Now().Format("15:04:05.000 ")+format+"\r\n", args...)
}
