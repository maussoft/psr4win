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

// The file types of the Save As dialog, in the order of the list.
var fileTypes = []struct {
	name, spec, ext, kind string
}{
	{"Web Page (*.html)", "*.html;*.htm", "html", config.TypeHTML},
	{"Rich Text Format (*.rtf)", "*.rtf", "rtf", config.TypeRTF},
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
		return a.saveAs()
	case idDont:
		return true
	}
	return false
}

// saveAs asks for a file and saves the steps in it.
func (a *App) saveAs() bool {
	if a.state != stopped || a.count() == 0 {
		return false
	}
	name := a.path
	if name == "" {
		name = filepath.Join(a.cfg.SaveDir, steps.Title+" "+a.rec.Started().Format("2006-01-02 1504"))
	}
	path, ok := saveFileDialog(a.wnd.Hwnd(), name, a.cfg.SaveType)
	if !ok {
		return false
	}
	return a.write(path, a.cfg.OpenSaved)
}

// kindOf tells the type of a file by its name: rich text for .rtf, a web
// page for anything else.
func kindOf(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".rtf") {
		return config.TypeRTF
	}
	return config.TypeHTML
}

// write saves the steps in a file, of the type that its name tells. The
// steps go to a temporary file next to it first, which then replaces it,
// so a file that exists is not lost when writing fails.
func (a *App) write(path string, open bool) bool {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	kind := kindOf(path)
	restore := waitCursor()
	tmp := path + ".psr4win.tmp"
	f, err := os.Create(tmp)
	if err == nil {
		if kind == config.TypeRTF {
			paper := steps.Letter
			if metric() {
				paper = steps.A4
			}
			err = a.rec.WriteRTF(f, paper)
		} else {
			err = a.rec.WriteHTML(f)
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = replaceFile(tmp, path)
		}
		if err != nil {
			os.Remove(tmp)
		}
	}
	restore()
	if err != nil {
		a.wnd.Hwnd().MessageBox("Cannot save "+path+".\n\n"+reason(err), appName, co.MB_ICONEXCLAMATION)
		return false
	}
	a.path, a.dirty = path, false
	a.cfg.SaveDir, a.cfg.SaveType = filepath.Dir(path), kind
	a.message = "Saved as " + path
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

// saveFileDialog shows the Save As dialog, with the name and the folder
// of current and the file type of kind.
func saveFileDialog(owner win.HWND, current, kind string) (string, bool) {
	rel := win.NewOleReleaser()
	defer rel.Release()
	var dlg *winsh.IFileSaveDialog
	if err := win.CoCreateInstance(rel, &cosh.CLSID_FileSaveDialog, nil, co.CLSCTX_INPROC_SERVER, &dlg); err != nil {
		return "", false
	}
	opts, _ := dlg.GetOptions()
	dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_OVERWRITEPROMPT)
	var specs []winsh.COMDLG_FILTERSPEC
	index := 1
	if ext := filepath.Ext(current); ext != "" {
		kind = kindOf(current)
		current = strings.TrimSuffix(current, ext)
	}
	for i, t := range fileTypes {
		specs = append(specs, winsh.COMDLG_FILTERSPEC{Name: t.name, Spec: t.spec})
		if t.kind == kind {
			index = i + 1
		}
	}
	dlg.SetFileTypes(specs)
	dlg.SetFileTypeIndex(index)
	// The dialog adds the extension of the file type that is chosen.
	dlg.SetDefaultExtension(fileTypes[index-1].ext)
	dlg.SetFileName(filepath.Base(current))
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
