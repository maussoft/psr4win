//go:build windows

package ui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/mevdschee/psr4win/internal/config"
	"github.com/mevdschee/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/x/cosh"
	"github.com/rodrigocfd/windigo/x/winsh"
	"golang.org/x/sys/windows"
)

// fileType is a type of file in a file dialog.
type fileType struct {
	name, spec, ext, kind string
}

// The types of the Export dialog, in the order of the list, and the type
// of a recording file, which Open, Save and Save As are about.
var exportTypes = []fileType{
	{"MP4 Video (*.mp4)", "*.mp4", "mp4", config.TypeMP4},
	{"Rich Text Format (*.rtf)", "*.rtf", "rtf", config.TypeRTF},
}

var recordingTypes = []fileType{
	{"psr4win Recording (*.psr)", "*.psr", "psr", ""},
}

// confirmSave asks what to do with steps that are not saved. It returns
// false when the user cancels, or when saving fails.
func (a *App) confirmSave() bool {
	if !a.dirty || a.count() == 0 {
		return true
	}
	const question = "Do you want to save the recorded steps?"
	const idSave, idDont = 100, 101
	ret, err := win.TaskDialogIndirect(&win.TASKDIALOGCONFIG{
		HwndParent:      a.wnd.Hwnd(),
		Flags:           co.TDF_ALLOW_DIALOG_CANCELLATION | co.TDF_POSITION_RELATIVE_TO_WINDOW,
		WindowTitle:     appName,
		MainInstruction: question,
		Buttons: []win.TASKDIALOG_BUTTON{
			{Id: idSave, Text: "&Save"},
			{Id: idDont, Text: "Do&n't Save"},
			{Id: co.ID_CANCEL, Text: "Cancel"},
		},
		DefaultButtonId: idSave,
	})
	if err != nil { // no task dialogs: the plain question
		ret, _ = a.wnd.Hwnd().MessageBox(question, appName, co.MB_YESNOCANCEL|co.MB_ICONEXCLAMATION)
		switch ret {
		case co.ID_YES:
			ret = idSave
		case co.ID_NO:
			ret = idDont
		}
	}
	switch ret {
	case idSave:
		return a.save()
	case idDont:
		return true
	}
	return false
}

// name returns the name to offer for a file of the recording, without
// what it ends in: that of its recording file, or one of its date.
func (a *App) name() string {
	if a.path != "" {
		return strings.TrimSuffix(a.path, filepath.Ext(a.path))
	}
	return filepath.Join(a.cfg.SaveDir, steps.Title+" "+a.rec.Started().Format("2006-01-02 1504"))
}

// save saves the recording in its recording file, or asks for one when it
// has none yet.
func (a *App) save() bool {
	if a.state != stopped || a.count() == 0 {
		return false
	}
	if a.path == "" {
		return a.saveAs()
	}
	return a.store(a.path)
}

// saveAs asks for a recording file and saves the recording in it.
func (a *App) saveAs() bool {
	if a.state != stopped || a.count() == 0 {
		return false
	}
	path, ok := fileDialog(a.wnd.Hwnd(), true, a.name(), recordingTypes, 0)
	if !ok {
		return false
	}
	return a.store(path)
}

// store writes the recording to a recording file: the steps as they were
// recorded, to go on with later.
func (a *App) store(path string) bool {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	restore := waitCursor()
	err := save(path, func(f *os.File) error { return a.rec.Save(f) })
	restore()
	if err != nil {
		a.wnd.Hwnd().MessageBox("Cannot save "+path+".\n\n"+reason(err), appName, co.MB_ICONEXCLAMATION)
		return false
	}
	a.path, a.dirty = path, false
	a.cfg.SaveDir = filepath.Dir(path)
	a.message = "Saved as " + path
	a.update()
	return true
}

// openFile asks for a recording file and opens it.
func (a *App) openFile() {
	if a.state != stopped || !a.confirmSave() {
		return
	}
	dir := a.cfg.SaveDir
	if a.path != "" {
		dir = filepath.Dir(a.path)
	}
	if path, ok := fileDialog(a.wnd.Hwnd(), false, filepath.Join(dir, "x"), recordingTypes, 0); ok {
		a.open(path)
	}
}

// open opens a recording file, in the place of the steps that are there.
func (a *App) open(path string) bool {
	if a.state != stopped {
		return false
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	restore := waitCursor()
	var rec *steps.Recording
	f, err := os.Open(path)
	if err == nil {
		var info os.FileInfo
		if info, err = f.Stat(); err == nil {
			rec, err = steps.Open(f, info.Size())
		}
		f.Close()
	}
	restore()
	if err != nil {
		a.wnd.Hwnd().MessageBox("Cannot open "+path+".\n\n"+reason(err), appName, co.MB_ICONEXCLAMATION)
		return false
	}
	a.clear()
	a.rec, a.path = rec, path
	a.cfg.SaveDir = filepath.Dir(path)
	a.stepsChanged()
	a.layout()
	if a.count() > 0 {
		a.selectStep(0)
		a.list.Focus()
	}
	a.update()
	return true
}

// kindOf tells the type of an export by the name of its file: rich text
// for .rtf, and a video for anything else.
func kindOf(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".rtf") {
		return config.TypeRTF
	}
	return config.TypeMP4
}

// export asks for a file and exports the steps to it: as a video or as
// rich text, for others to see.
func (a *App) export() bool {
	if a.state != stopped || a.count() == 0 {
		return false
	}
	index := 0
	for i, t := range exportTypes {
		if t.kind == a.cfg.SaveType {
			index = i
		}
	}
	path, ok := fileDialog(a.wnd.Hwnd(), true, a.name(), exportTypes, index)
	if !ok {
		return false
	}
	return a.write(path, a.cfg.OpenSaved)
}

// output saves the recording in the file that the command line names: a
// recording file when the name ends in .psr, an export otherwise.
func (a *App) output(path string) bool {
	if strings.EqualFold(filepath.Ext(path), steps.Extension) {
		return a.store(path)
	}
	return a.write(path, false)
}

// save writes a file by way of a temporary file next to it, which then
// replaces it: a file that exists is not lost when writing fails.
func save(path string, write func(f *os.File) error) error {
	tmp := path + ".psr4win.tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	err = write(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = replaceFile(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// write exports the steps to a file, of the type that its name tells. A
// video is never written under another name than one that ends in .mp4:
// a video that calls itself a web page would be opened as one.
func (a *App) write(path string, open bool) bool {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	kind := kindOf(path)
	if kind == config.TypeMP4 && !strings.EqualFold(filepath.Ext(path), ".mp4") {
		path += ".mp4"
	}
	restore := waitCursor()
	var err error
	if kind == config.TypeRTF {
		paper := steps.Letter
		if metric() {
			paper = steps.A4
		}
		err = save(path, func(f *os.File) error { return a.rec.WriteRTF(f, paper) })
	} else {
		err = save(path, func(f *os.File) error { return a.rec.WriteMP4(f, caption) })
	}
	restore()
	if err != nil {
		a.wnd.Hwnd().MessageBox("Cannot export to "+path+".\n\n"+reason(err), appName, co.MB_ICONEXCLAMATION)
		return false
	}
	// A recording that has no file of its own is as good as saved now. One
	// that has, still has edits that are not in that file.
	if a.path == "" {
		a.dirty = false
	}
	a.cfg.SaveDir, a.cfg.SaveType = filepath.Dir(path), kind
	a.message = "Exported to " + path
	a.update()
	if open {
		shellOpen(a.wnd.Hwnd(), path)
	}
	return true
}

// reason tells why a file could not be written, without its name.
func reason(err error) string {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err.Error()
	}
	if le, ok := err.(*os.LinkError); ok {
		return le.Err.Error()
	}
	return err.Error()
}

// replaceFile moves tmp over path.
func replaceFile(tmp, path string) error {
	t, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(t, p, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.PathError{Op: "write", Path: path, Err: err}
	}
	return nil
}

// fileDialog shows the dialog to save a file, or to open one, of one of
// the types, with types[index] chosen. current is the folder to begin in
// and the name to offer, without what it ends in.
func fileDialog(owner win.HWND, saving bool, current string, types []fileType, index int) (string, bool) {
	rel := win.NewOleReleaser()
	defer rel.Release()
	var dlg *winsh.IFileDialog
	if saving {
		var d *winsh.IFileSaveDialog
		if err := win.CoCreateInstance(rel, &cosh.CLSID_FileSaveDialog, nil, co.CLSCTX_INPROC_SERVER, &d); err != nil {
			return "", false
		}
		dlg = &d.IFileDialog
		opts, _ := dlg.GetOptions()
		dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_OVERWRITEPROMPT)
		dlg.SetFileName(filepath.Base(current))
	} else {
		var d *winsh.IFileOpenDialog
		if err := win.CoCreateInstance(rel, &cosh.CLSID_FileOpenDialog, nil, co.CLSCTX_INPROC_SERVER, &d); err != nil {
			return "", false
		}
		dlg = &d.IFileDialog
		opts, _ := dlg.GetOptions()
		dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_FILEMUSTEXIST)
	}
	var specs []winsh.COMDLG_FILTERSPEC
	for _, t := range types {
		specs = append(specs, winsh.COMDLG_FILTERSPEC{Name: t.name, Spec: t.spec})
	}
	dlg.SetFileTypes(specs)
	dlg.SetFileTypeIndex(index + 1)
	// The dialog adds what the name of a file of the chosen type ends in.
	dlg.SetDefaultExtension(types[index].ext)
	if dir := filepath.Dir(current); dir != "." && dir != "" {
		var folder *winsh.IShellItem
		if winsh.SHCreateItemFromParsingName(rel, dir, &folder) == nil {
			dlg.SetFolder(folder)
		}
	}
	if ok, _ := dlg.Show(owner); !ok {
		return "", false
	}
	item, err := dlg.GetResult(rel)
	if err != nil {
		return "", false
	}
	path, err := item.GetDisplayName(cosh.SIGDN_FILESYSPATH)
	return path, err == nil && path != ""
}
