// Command psr4win records the steps that show a problem, with screenshots,
// like the Problem Steps Recorder (psr.exe) of Windows did.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/maussoft/psr4win/internal/diag"
	"github.com/maussoft/psr4win/internal/ui"
	"github.com/maussoft/psr4win/internal/update"
	"github.com/rodrigocfd/windigo/co"
	wui "github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// version is set at build time by release.sh (-ldflags -X main.version=...).
var version = "dev"

func main() {
	runtime.LockOSThread() // the Win32 GUI is single-threaded

	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			wui.MsgError(nil, "psr4win", "psr4win crashed", fmt.Sprintf("%v\n\n%s", r, debug.Stack()))
			os.Exit(2)
		}
	}()

	opts, stop := parseArgs(os.Args[1:])
	if stop {
		// Tell the psr4win that is recording to stop.
		if !ui.Stop() {
			os.Exit(1)
		}
		return
	}
	diag.Start("psr4win", version, update.Verify)

	// COM is needed for the file dialog.
	win.CoInitializeEx(co.COINIT_APARTMENTTHREADED | co.COINIT_DISABLE_OLE1DDE)
	defer win.CoUninitialize()

	diag.Exit(ui.Run(version, opts))
}

// parseArgs reads the command line, which is the one of psr.exe as far as
// it goes: "/start" starts to record right away, "/output file" exports
// the recording to that file when it stops and exits, and "/stop" stops the
// psr4win that is recording. "--demo" is of psr4win alone: it opens with a
// recording that is made up, for screenshots.
func parseArgs(args []string) (opts ui.Options, stop bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "/") && !strings.HasPrefix(arg, "-") {
			continue
		}
		switch strings.ToLower(strings.TrimLeft(arg, "/-")) {
		case "start":
			opts.Start = true
		case "stop":
			stop = true
		case "demo":
			opts.Demo = true
		case "output":
			if i+1 < len(args) {
				i++
				opts.Output = args[i]
			}
		}
	}
	return opts, stop
}
