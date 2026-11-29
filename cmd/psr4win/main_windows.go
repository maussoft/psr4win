// Command psr4win records the steps that show a problem, with screenshots,
// like the Problem Steps Recorder (psr.exe) of Windows did.
package main

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/mevdschee/psr4win/internal/ui"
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

	// COM is needed for the file dialog.
	win.CoInitializeEx(co.COINIT_APARTMENTTHREADED | co.COINIT_DISABLE_OLE1DDE)
	defer win.CoUninitialize()

	os.Exit(ui.Run(version, opts))
}

// parseArgs reads the command line, which is the one of psr.exe as far as
// it goes: "/start" starts to record right away, "/output file" saves the
// recording in that file when it stops and exits, and "/stop" stops the
// psr4win that is recording. A name by itself is a recording file to open.
func parseArgs(args []string) (opts ui.Options, stop bool) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "/") && !strings.HasPrefix(arg, "-") {
			if opts.Open == "" {
				opts.Open = arg // a recording file, as Explorer passes one
			}
			continue
		}
		switch strings.ToLower(strings.TrimLeft(arg, "/-")) {
		case "start":
			opts.Start = true
		case "stop":
			stop = true
		case "output":
			if i+1 < len(args) {
				i++
				opts.Output = args[i]
			}
		}
	}
	return opts, stop
}
