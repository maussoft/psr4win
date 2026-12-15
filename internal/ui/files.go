//go:build windows

package ui

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/maussoft/psr4win/internal/diag"
	"github.com/maussoft/psr4win/internal/steps"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/x/cosh"
	"github.com/rodrigocfd/windigo/x/winsh"
	"golang.org/x/sys/windows"
)

// confirmExport asks what to do with steps that are not exported. It
// returns false when the user cancels, or when the export fails.
func (a *App) confirmExport() bool {
	if !a.dirty || a.count() == 0 {
		return true
	}
	const question = "Do you want to export the recorded steps?"
	const idExport, idDont = 100, 101
	ret, err := win.TaskDialogIndirect(&win.TASKDIALOGCONFIG{
		HwndParent:      a.wnd.Hwnd(),
		Flags:           co.TDF_ALLOW_DIALOG_CANCELLATION | co.TDF_POSITION_RELATIVE_TO_WINDOW,
		WindowTitle:     appName,
		MainInstruction: question,
		Buttons: []win.TASKDIALOG_BUTTON{
			{Id: idExport, Text: "&Export"},
			{Id: idDont, Text: "Do&n't Export"},
			{Id: co.ID_CANCEL, Text: "Cancel"},
		},
		DefaultButtonId: idExport,
	})
	if err != nil { // no task dialogs: the plain question
		ret, _ = a.wnd.Hwnd().MessageBox(question, appName, co.MB_YESNOCANCEL|co.MB_ICONEXCLAMATION)
		switch ret {
		case co.ID_YES:
			ret = idExport
		case co.ID_NO:
			ret = idDont
		}
	}
	switch ret {
	case idExport:
		return a.export()
	case idDont:
		return true
	}
	return false
}

// export asks for a file and exports the steps to it, as a video.
func (a *App) export() bool {
	if a.state != stopped || a.count() == 0 {
		return false
	}
	name := a.path
	if name == "" {
		name = filepath.Join(a.cfg.SaveDir, steps.Title+" "+a.rec.Started().Format("2006-01-02 1504"))
	}
	path, ok := saveDialog(a.wnd.Hwnd(), name)
	if !ok {
		return false
	}
	return a.write(path, a.cfg.OpenSaved)
}

// videoPath returns the name of a file as the name of a video: one that
// ends in .mp4. Another ending makes place for it.
func videoPath(path string) string {
	ext := filepath.Ext(path)
	if strings.EqualFold(ext, ".mp4") {
		return path
	}
	return strings.TrimSuffix(path, ext) + ".mp4"
}

// write exports the steps to a file, as a video. The steps go to a
// temporary file next to it first, which then replaces it, so a file that
// exists is not lost when writing fails.
func (a *App) write(path string, open bool) bool {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	path = videoPath(path)
	logged := diag.File("export", path)
	restore := waitCursor()
	tmp := path + ".psr4win.tmp"
	f, err := os.Create(tmp)
	if err == nil {
		err = a.rec.WriteMP4(f)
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
	logged(err)
	if err != nil {
		a.wnd.Hwnd().MessageBox("Cannot export to "+path+".\n\n"+reason(err), appName, co.MB_ICONEXCLAMATION)
		return false
	}
	a.path, a.dirty = path, false
	a.cfg.SaveDir = filepath.Dir(path)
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

// saveDialog shows the dialog to save the video, with the name and the
// folder of current.
func saveDialog(owner win.HWND, current string) (string, bool) {
	rel := win.NewOleReleaser()
	defer rel.Release()
	var dlg *winsh.IFileSaveDialog
	if err := win.CoCreateInstance(rel, &cosh.CLSID_FileSaveDialog, nil, co.CLSCTX_INPROC_SERVER, &dlg); err != nil {
		return "", false
	}
	opts, _ := dlg.GetOptions()
	dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_OVERWRITEPROMPT)
	dlg.SetFileTypes([]winsh.COMDLG_FILTERSPEC{{Name: "MP4 Video (*.mp4)", Spec: "*.mp4"}})
	dlg.SetFileTypeIndex(1)
	dlg.SetDefaultExtension("mp4") // which the dialog adds to the name
	dlg.SetFileName(filepath.Base(strings.TrimSuffix(current, filepath.Ext(current))))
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
