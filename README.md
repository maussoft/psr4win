# psr4win

Problem Steps Recorder (psr.exe, later called Steps Recorder) is leaving
Windows. psr4win brings it back, free and small: it records what you click and
type, with a screenshot of every step, and makes one file of that to send to
whoever has to solve the problem. Written in Go with
[Windigo](https://github.com/rodrigocfd/windigo).

![psr4win](screenshot.png)

It works like the original: Start Record, do the steps that show the problem,
Stop Record, Export. The differences are in what you get. The recording is
one small video file that any player shows and that cannot hold a script or
a macro, not a ZIP with an MHT that only Internet Explorer opens. It tells
what was typed, where the original only told that there was typing. It keeps
the screenshot of every step, where the original dropped all but the last 25
without saying so. And before you export you can look at every step, change
its description and how long it is shown, black out what is not for others to
see on its screenshot, or delete it. Every one of those edits can be undone.

There is no account and nothing is sent anywhere. psr4win listens to the mouse
and the keyboard only while it records. What you type is in the recording,
except what goes into a password box; a setting turns that off.

## Features

- A step for every click (left, right, middle, back and forward), double click,
  drag, turn of the mouse wheel and piece of keyboard input.
- A screenshot with every step, taken before the click reaches the program, so
  it shows what you clicked on, also when the click closes it (a menu, a
  dialog). The mouse pointer is in the screenshot and a green line goes around
  what was clicked.
- Descriptions like `Left click on "Save" (button) in window "Save As"`.
  Windows tells what is under the pointer, through UI Automation and, for
  older programs, Microsoft Active Accessibility.
- Keyboard input with what was typed: `Keyboard input in window "Log in"
  ["maurits" Tab ... Enter]`. The text is between quotes and the keys that do
  something have a name: Enter, Esc, Tab, the arrows, the function keys and
  shortcuts like Ctrl+S. What goes into a password box is left out: the dots
  stand for typing that is not shown.
- Add Comment: drag a rectangle around what you mean on the screen and write
  what is wrong with it.
- Pause and resume.
- After Stop Record: the list of steps, with the screenshot of the selected
  one. F2 changes the description of a step and Del deletes it; a right click
  on a step offers the same.
- Masking, for what is not for others to see: drag a box on a screenshot to
  black out a part of it. The box is on the steps after it too, until the
  step where you remove it.
- Undo and redo of every edit, without a limit, for as long as the window is
  open.
- No maximum number of screenshots. Problem Steps Recorder kept the last 25,
  or the number in its settings, and did not tell when it dropped the others.
- Export as a video (MP4): one small file that cannot hold a script or a
  macro and that plays everywhere.
- Every step has its time from the start of the recording, and is shown in
  the video for as long as it took, or for as long as you set.
- Screenshots of the screen with the pointer, of all screens or of only the
  window, as PNG (sharp) or JPEG (smaller files).
- The command line of psr.exe: `/start`, `/output` and `/stop`.
- Follows the light and dark app mode of Windows.
- Checks for a newer release on request (Help, Check for Updates) and installs
  it, or opens the download page in a portable copy. Nothing is checked
  automatically.

## Recording

Start Record makes the window small: only the bar with the buttons stays, on
top of all other windows, with the time and the number of steps. Drag it to
where it is not in the way; it comes back there the next time. The bar is not
in the screenshots (on Windows 10 version 2004 and later; before that it is)
and clicks on psr4win itself are not recorded.

What becomes a step:

- A mouse button that goes down. A second click right after it makes the step
  a double click. A button that goes up somewhere else makes it the start of a
  drag and adds a step for the end of it.
- Turning the mouse wheel. Turning on in the same window and the same direction
  is one step, with the screenshot of before the first turn.
- Keyboard input in one window. It becomes a step when a key does something
  (Enter, Esc, a function key, a shortcut), when you click, when the input
  goes to another window and when you stop typing for two seconds. A key that
  does something is in the screenshot as it was before the key, like a click.

Stop Record brings the whole window back with the steps. Closing the bar stops
the recording too, and asks whether to save it before psr4win exits. Every
step keeps its screenshot, however long the recording is. It is kept in
memory; the status bar tells how large it is.

Things to know:

- Windows does not let a program listen to the windows of a program that runs
  as administrator. To record those, start psr4win as administrator too (as
  with Problem Steps Recorder).
- What Windows tells about an element is what the program tells Windows. Most
  programs name their buttons and menu items; a game or a remote desktop is
  one picture to Windows, and a click there is described by its window alone.
- The names of buttons and windows are in the language of the program. The
  rest of a description is in English.
- Before you send a recording, look through the steps: the screenshots show
  everything that was on the screen and the descriptions what was typed.
  Black out what shows too much or delete the step, see "Editing the steps"
  below, and set "Screenshots show" to "The window" before you record to
  have less on the screenshots.

### What is typed

The text of keyboard input is what the keys type, in the keyboard layout of
the window. Backspace takes the last character out of it again. What is
pasted, picked from suggestions or made by an input method (as for Chinese or
Japanese) is not typed, and not in the text.

While you type, psr4win asks Windows what has the focus. The text is shown
when every answer was that it is not a password box, from the first character
to the key or the click that can move the focus (which waits a moment for the
last answer). In any doubt it shows dots: a password box, a program that is
too busy to answer, typing that is over before it could be asked.

That goes by what a program tells Windows. The programs of Windows itself,
browsers and most others tell what a password box is. A program that draws
its whole window itself does not: a terminal that asks for a password, a
remote desktop or a virtual machine, a game, many Java programs. Before you
type a password there, turn off "Record what is typed" in the settings, or
pause the recording. And afterwards you can change the description of a step
or delete it.

## Editing the steps

After Stop Record the steps can be edited before they are exported.

- Step, Edit Description (F2, Enter or a double click on the step) changes
  the text of a step.
- Step, Edit Time (F3) sets how many seconds the step is shown in the video.
  Until then that is as long as the step took, until the next one: a second
  at least, and three for the last step. The time is above the screenshot,
  next to the moment at which the step happened. Half a minute of looking
  for something is half a minute of the same picture in the video, which is
  what this is for.
- Dragging on the screenshot draws a masking box: what is in it is black.
  Draw as many as needed, also one over the whole screenshot. Esc or the
  right mouse button gives up a box that is being drawn.
- A masking box is also on the screenshots of all steps after the one it is
  drawn on, at the same place on the screen: what has to be hidden is mostly
  there for a number of steps. To end it, go to the first step that should
  not have it and remove it there. The steps before keep the box, that step
  and all after it lose it. Removed on the step where it begins, the box is
  gone.
- A click on a masking box selects it, with a line around it. Del removes
  the selected box, and so does a right click on a box, which also offers
  Jump to First Occurrence: the first step that has the box. Both are in the
  Step menu too, with Remove All Masking Boxes for all boxes of the step.
- Step, Delete Step (Del, when no box is selected) removes the step.
- Edit, Undo (Ctrl+Z) takes the last edit back and Edit, Redo (Ctrl+Y) does
  it again. That goes for every edit, back to the recording as it was made,
  until the window is closed or a new recording is started. Exporting does
  not end it.

Masking is done when the steps are exported. psr4win itself keeps every
screenshot as it was made, which is what lets a box be taken off again. The
video gets the screenshot without what is masked: the pixels under a box are
not in it, in any form.

A box is a place on the screen. On a screenshot of another screen, or of
only a window, it is where that place is in it, or not on it at all. A
window that moved between two steps has moved out from under its boxes.

## Settings

File, Settings has four settings. They are for the recordings to come, not
for the one that is open.

| Setting                                         | What it does                                                                                           |
| ----------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| Screenshots show                                | The screen with the pointer (the default), all screens, or only the window that is clicked or typed in |
| Screenshot format                               | PNG (sharp, the default) or JPEG (smaller files)                                                       |
| Record what is typed, but not in password boxes | On by default. Off, keyboard input is told as Problem Steps Recorder did: `[... Tab ... Enter]`         |
| Open the file after exporting it                | On by default: the video opens in the video player                                                     |

## The video

File, Export (Ctrl+E) writes the steps to one file: an MP4 video. psr4win
keeps the recording itself in memory only, until the window is closed or a
new recording is started.

A document can hold a script or a macro, and whoever gets one cannot see
from the outside whether it does, which is why mail filters often stop them.
A video is pictures and nothing else, so it can be sent to somebody who has
no reason to trust you, and it plays where it lands: in a mail program, a
chat, a ticket.

- The pictures of the video are the screenshots, one after the other, with
  nothing drawn on them. What is masked is not in them.
- The texts are a subtitle track in the file: for every step its number,
  its time from the start of the recording and its description. They are
  text, not pixels, so a player can show them or not. VLC shows them when
  the video opens, and V turns them off and on.
- A step is on for as long as it took, or for as long as you set with Edit
  Time.
- The steps are the chapters of the video. In a player that knows chapters,
  like VLC, the next and the previous chapter are the next and the previous
  step, which is the way to go through a long recording.
- When the recording was made, how many steps it has and on which Windows
  is in the title and the comment of the file, which a player shows as the
  information about it.
- The name of the file ends in `.mp4`. Another ending is replaced by it.

psr4win writes the video itself, without a codec of Windows, as H.264 in its
most widely supported kind (Constrained Baseline). It is made to be small:

- What did not change from one step to the next takes no room, and neither
  does what only scrolled up or down.
- Text and the lines of windows are kept as sharp as in the screenshot.
  Photos and soft backgrounds are kept less precisely, which is hardly seen
  and is where a picture costs most.
- In a test, seven steps of filling in a form on a screen of 1280 by 800
  pixels made a video of 22 KB. A screen full of photos takes more.

Video keeps colour for every two by two pixels, so coloured text is a little
less sharp than in the screenshot.

## Keyboard

| Key                  | Action                                                   |
| -------------------- | -------------------------------------------------------- |
| Alt+A                | Start Record, Pause Record, Resume Record                |
| Alt+O                | Stop Record                                              |
| Alt+C                | Add Comment                                              |
| Ctrl+N               | New Recording                                            |
| Ctrl+E, Ctrl+S       | Export                                                   |
| F3                   | Edit the time of the step                                |
| F2, Enter            | Edit the description of the step                         |
| Del                  | Remove the selected masking box, or else delete the step |
| Shift+F10, Menu      | The menu of the step                                     |
| Ctrl+Z               | Undo                                                     |
| Ctrl+Y, Ctrl+Shift+Z | Redo                                                     |
| Ctrl+W               | Close the window                                         |
| F1                   | Help                                                     |

The Alt keys are those of Problem Steps Recorder. They work when the window of
psr4win has the focus. While you mark the area of a comment, Enter goes on
without a mark and Esc cancels the comment.

## Command line

    psr4win /start
    psr4win /start /output C:\Temp\steps.mp4
    psr4win /stop
    psr4win --demo

`/start` starts to record right away. With `/output` the recording is
exported to that file when it stops, and psr4win exits. `/stop` stops the
psr4win that is recording, from a script or another program; it exits with 1
when there is none. The options of psr.exe that are not listed here are
accepted and ignored.

`--demo` is for screenshots of psr4win itself: it opens with a recording
that is made up, of a program that does not exist, and with the settings of
a first run. Nothing is recorded for it. The saved settings are not read and
not changed, so it is safe to use next to a real install. The demo can be
edited and exported like any recording.

## Install

Download `psr4win-<version>-amd64.msi` from the
[releases](https://github.com/maussoft/psr4win/releases) and run it. It
installs `psr4win.exe` in `%LOCALAPPDATA%\Programs\psr4win` and adds a
"psr4win" shortcut to the Start menu. It installs for the current user only,
so it does not need admin rights. Newer versions replace older ones. The
installer is signed by Maussoft B.V., see "Code signing" below.

After the install `psr4win` works in the Run box, as `psr` did.

To use it without installing, download `psr4win-<version>-amd64.exe` instead
and run it from anywhere. It is the same program the installer installs. The
settings still go to `%APPDATA%\psr4win`, and Check for Updates opens the
download page instead of installing. For Windows on ARM there is
`psr4win-<version>-arm64.exe`, a native build that is only available as a
portable exe; the installer works there too, but runs the amd64 build
emulated.

Each release has a `SHA256SUMS` file. To check a download, compare its hash
with the one listed there, for example in PowerShell:

    Get-FileHash psr4win-<version>-amd64.exe

### Code signing

The installer and the exes are signed with a Certum code signing certificate
issued to Maussoft B.V. To check, right-click the file in Explorer, choose
Properties and open the "Digital Signatures" tab. SmartScreen may still warn
about a new release until enough people have downloaded it ("More info", "Run
anyway"). Do not run a file that is not signed by Maussoft B.V. The source and
the build script are in this repository, so you can also build the exe
yourself.

It runs on 64-bit Windows 10 and 11.

## Data

Settings (what the screenshots show, their format, whether what is typed is
recorded, the window position and the folder of the last file) are in
`%APPDATA%\psr4win\settings.json`. A recording is kept in memory; nothing of
it is written to disk before you export it. The only network access is the
update check you start yourself.

psr4win keeps no log. When you record a problem in bugs4win, psr4win sends to
it what you do and what it does, with pictures of its windows, until you stop the
recording. What you type in password boxes is left out.

## Build (on Linux)

Install the tools once:

    sudo apt install jq wixl msitools wine
    go install github.com/tc-hib/go-winres@latest

The icon, manifest (visual styles, DPI awareness) and version info are compiled
from `winres/` into `cmd/psr4win/rsrc_windows_<arch>.syso`, which is not
committed. `run.sh` and `release.sh` generate it. The manifest asks for the
scale of each screen ("per monitor v2"), so the screenshots and the places
that Windows reports are in the real pixels of every screen.

    go test ./...
    ./run.sh

`run.sh` builds `psr4win.exe` and runs it with Wine. Wine has its own
`%APPDATA%`, so the settings there are kept apart from a real install.
`PSR4WIN_THEME=dark ./run.sh` shows the dark colours. Wine draws the menu bar
itself, always white, and has no dark menus and scrollbars. `./run.sh --demo`
opens with the made-up recording that the screenshot above shows.

`./screenshot.sh` makes the picture in this readme, with `--demo`
in Wine and the title bar of Windows 11 drawn around it.

Under Wine psr4win records the programs that run in the same Wine, for example
with `wine explorer /desktop=test,1280x800 psr4win.exe` and `wine explorer
/desktop=test,1280x800 notepad`. Wine 9 has no windows that stay on top, so the
bar goes behind the window you click in, it cannot keep the bar out of the
screenshots, and it lacks the parts of UI Automation that find the element
under the pointer and tell what a password box is, so both come from
Microsoft Active Accessibility.

`PSR4WIN_LOG=steps.log` makes psr4win write down every step, what Windows
told about the element under the pointer and what it answered when asked
whether the typing goes into a password box. That helps to find out why a
step is not described well, or why typed text shows as dots. The log has the
descriptions of the steps in it, so also the text that they show.

The icon is `winres/icon.svg`. After changing it, run `go run ./tools/genicon`
(needs Inkscape) to render the PNG files next to it.

## Release

    ./release.sh          # 0.1.0 -> 0.1.1 (build, the default)
    ./release.sh minor    # 0.1.1 -> 0.2.0
    ./release.sh major    # 0.2.0 -> 1.0.0
    ./release.sh msi      # only build the MSI of the current version

`release.sh` needs a clean working tree. It raises the version in
`winres/winres.json` (`file_version`, as `major.minor.build.revision`; the
revision goes up on every release), runs the tests, builds
`dist/psr4win-<version>-amd64.msi`, the portable
`dist/psr4win-<version>-amd64.exe` and `dist/psr4win-<version>-arm64.exe` and
`dist/SHA256SUMS`, commits and pushes the version bump and creates the GitHub
release with those four files. wixl cannot build an arm64 MSI, so arm64 is only
a portable exe. Besides the build tools above it needs the GitHub CLI (`gh`).
The installer is defined in `installer/psr4win.wxs`. `release.sh` signs the
exes and the MSI with [ssctl](https://github.com/mevdschee/simplysign-go) and
the Certum certificate in SimplySign; run `ssctl login` first and log in with a
token from the SimplySign mobile app. SimplySign Desktop is not needed.

## Layout

- `internal/steps`: the recording. The steps and their descriptions, the names
  of keys and of kinds of elements, the screenshots (marks, PNG and JPEG),
  the edits with undo and redo (`edit.go`), masking (`mask.go`) and the
  export as a video (`video.go`). No user interface, tested on any platform.
- `internal/video`: the MP4 file with H.264 video that a recording is
  exported as: `encode.go` the encoder, see the top of `h264.go` for what it
  does and leaves out, `tables.go` the codes of the standard and `mp4.go`
  the file. Tested on any platform, against ffmpeg when that is there.
- `internal/recorder`: what records. `recorder.go` the mouse and keyboard
  hooks and what becomes a step, `typing.go` what the keys type and whether
  that may be shown, `capture.go` the screenshots, `access.go` what is under
  the pointer and whether a password box has the focus (UI Automation and
  Microsoft Active Accessibility). Windows only.
- `internal/ui`: the window. `app.go` the window and its commands, `record.go`
  starting and stopping, the bar, the list of steps and the edits of them,
  `preview.go` what the window draws, `boxes.go` drawing masking boxes on a
  screenshot, `overlay.go` marking the area of a comment, `files.go` exporting,
  `dialogs.go` the settings and the text dialogs, `theme.go` light and dark,
  `demo.go` the made-up recording of `--demo`.
- `internal/config`, `internal/update`: settings and the update check.

## License

MIT, see [LICENSE](LICENSE).
