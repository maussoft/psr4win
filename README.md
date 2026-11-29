# psr4win

Problem Steps Recorder (psr.exe, later called Steps Recorder) is leaving
Windows. psr4win brings it back, free and small: it records what you click and
type, with a screenshot of every step, and makes one file of that to send to
whoever has to solve the problem. Written in Go with
[Windigo](https://github.com/rodrigocfd/windigo).

It works like the original: Start Record, do the steps that show the problem,
Stop Record, Export. The differences are in what you get. The recording is
one video file that any player shows and that cannot hold a script (or a rich
text file for a word processor), not a ZIP with an MHT that only Internet
Explorer opens. It tells
what was typed, where the original only told that there was typing. It keeps
the screenshot of every step, where the original dropped all but the last 25
without saying so. And before you export you can look at every step, change its
description, black out what is not for others to see on its screenshot, or
delete it. Every one of those edits can be undone.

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
- Export as a video (MP4), which cannot hold a script or a macro, or as rich
  text (RTF).
- Save the recording as it is in a file of its own (.psr), to go on with it
  later.
- Every step has its time from the start of the recording.
- Screenshots of the screen with the pointer, of all screens or of only the
  window, as PNG (sharp) or JPEG (smaller files).
- Details of every step at the end of the file: the program with its version,
  the window, the element and the place of the pointer. A long window title
  is shortened in the description of a step and is in full there.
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
  it again. That goes for every edit, back to the recording as it was made
  or opened, until the window is closed or another recording comes in its
  place. Saving and exporting do not end it.

Masking is done when the steps are exported. psr4win itself keeps every
screenshot as it was made, which is what lets a box be taken off again. An
export gets the screenshot without what is masked: the pixels under a box are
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
| Open the file after exporting it                | On by default: the export opens in the video player or the word processor                              |

## Files

There are two kinds of files: the recording file, which is yours, and the
exports, which are for others.

### The recording file

File, Save (Ctrl+S) and File, Save As keep the recording in a file that ends
in `.psr`, and File, Open (Ctrl+O) opens one again, as does a double click on
it once psr4win is installed. It holds the steps as they were recorded: every
screenshot as it was made, the descriptions and the masking boxes next to
them, so a box can still be taken off later. The edits that
could be undone are not in it: a recording that is opened has nothing to
undo.

A recording file is not for others: what a masking box hides is in it. What
you send is an export.

The file is a ZIP file with the screenshots as the PNG or JPEG files that
they are and `recording.json`, the list of the steps.

### Exports

File, Export (Ctrl+E) writes the steps to one file for others, of one of two
types.

| Type                    | Opens in                                    |
| ----------------------- | ------------------------------------------- |
| MP4 Video (.mp4)        | any video player, browser or phone          |
| Rich Text Format (.rtf) | Word, WordPad, LibreOffice Writer, word4win |

The RTF file holds the screenshots and the texts. Its pages are landscape
(A4, or Letter where Windows measures in inches) with one step on a page, and
the details of the steps are at the end. It is the one to choose when the
recording has to be edited further or pasted into a report.
[word4win](https://github.com/mevdschee/word4win) opens it, and makes a PDF
of it.

### The video

A web page can hold a script, and so can a PDF; a document can hold a macro.
Whoever gets such a file cannot see from the outside whether it does, and
mail filters often stop them for that reason. A video is pictures and
nothing else, so it is the type to send to somebody who has no reason to
trust you, and it plays where it lands: in a mail program, a chat, a ticket.

- The video is the screenshots one after the other, each with its step above
  it: the number, the time from the start of the recording and the
  description. What is masked is not in it.
- It goes as the recording went. A step is on from the moment it happened
  until the next step, so the time in the video is the time in the
  recording, and a pause of a minute is a minute of the same picture. Before
  the first step it shows the title, and the last step stays on for three
  seconds at least.
- The steps are the chapters of the video. In a player that knows chapters,
  like VLC, the next and the previous chapter are the next and the previous
  step, which is the way to go through a long recording.
- The texts are in the video as subtitles as well, so they are there as text
  and not only as pixels. A player shows them when subtitles are on.
- It is H.264 in its most widely supported kind (Constrained Baseline), and
  it is exact: a pixel in the video is the pixel of the screenshot, apart
  from what all common video does to colour, which is kept for every two by
  two pixels. Coloured text is a little less sharp for it.
- psr4win writes the video itself, without a codec of Windows. It only
  stores what changed from one step to the next, so a recording of screens
  that differ little is small. A screen full of photos makes it large.

## Keyboard

| Key                  | Action                                                   |
| -------------------- | -------------------------------------------------------- |
| Alt+A                | Start Record, Pause Record, Resume Record                |
| Alt+O                | Stop Record                                              |
| Alt+C                | Add Comment                                              |
| Ctrl+N               | New Recording                                            |
| Ctrl+O               | Open a recording file                                    |
| Ctrl+S               | Save the recording file                                  |
| Ctrl+Shift+S         | Save As                                                  |
| Ctrl+E               | Export                                                   |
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
    psr4win C:\Temp\steps.psr

`/start` starts to record right away. With `/output` the recording goes to
that file when it stops, and psr4win exits: a recording file when the name
ends in `.psr`, rich text when it ends in `.rtf` and a video otherwise (a
name that does not end in `.mp4` gets that added). `/stop` stops the psr4win
that is recording, from a script or another program; it exits with 1 when
there is none. A name by itself is a recording file to open. The options of
psr.exe that are not listed here are accepted and ignored.

## Install

Download `psr4win-<version>-amd64.msi` from the
[releases](https://github.com/mevdschee/psr4win/releases) and run it. It
installs `psr4win.exe` in `%LOCALAPPDATA%\Programs\psr4win` and adds a
"psr4win" shortcut to the Start menu. It installs for the current user only,
so it does not need admin rights. Newer versions replace older ones. The
installer is signed by Maussoft B.V., see "Code signing" below.

After the install `psr4win` works in the Run box, as `psr` did, and a
recording file (`.psr`) opens in psr4win.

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
`%APPDATA%\psr4win\settings.json`. A recording is kept in memory until you save
or export it; nothing is written to disk before that. The only network access
is the update check you start yourself.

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
itself, always white, and has no dark menus and scrollbars.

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
  the edits with undo and redo (`edit.go`), masking (`mask.go`), the recording
  file (`file.go`) and the RTF and video exports. No user interface, tested on any platform.
- `internal/video`: the MP4 file with H.264 video that a recording can be
  exported as, see the top of `h264.go` for how it can be that small. Tested
  on any platform, against ffmpeg when that is there.
- `internal/recorder`: what records. `recorder.go` the mouse and keyboard
  hooks and what becomes a step, `typing.go` what the keys type and whether
  that may be shown, `capture.go` the screenshots, `access.go` what is under
  the pointer and whether a password box has the focus (UI Automation and
  Microsoft Active Accessibility). Windows only.
- `internal/ui`: the window. `app.go` the window and its commands, `record.go`
  starting and stopping, the bar, the list of steps and the edits of them,
  `preview.go` what the window draws, `boxes.go` drawing masking boxes on a
  screenshot, `overlay.go` marking the area of a comment, `files.go` opening, saving and exporting,
  `caption.go` the texts in the video, `dialogs.go` the settings and the text
  dialogs, `theme.go` light and dark.
- `internal/config`, `internal/update`: settings and the update check.

## License

MIT, see [LICENSE](LICENSE).
