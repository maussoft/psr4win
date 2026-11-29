//go:build windows

package ui

import (
	"strings"

	"github.com/mevdschee/psr4win/internal/config"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
)

const (
	dmGetDefId = co.WM(wmUser) // DM_GETDEFID
	dcHasDefId = 0x534B        // DC_HASDEFID
)

func label(parent ui.Parent, text string, x, y, cx int) *ui.Static {
	return ui.NewStatic(parent, ui.OptsStatic().Text(text).Position(ui.Dpi(x, y+3)).Size(ui.Dpi(cx, 20)))
}

func okCancel(wnd *ui.Modal, x, y int) (*ui.Button, *ui.Button) {
	ok := ui.NewButton(wnd, ui.OptsButton().Text("OK").Position(ui.Dpi(x, y)).
		CtrlId(uint16(co.ID_OK)).CtrlStyle(co.BS_DEFPUSHBUTTON))
	cancel := ui.NewButton(wnd, ui.OptsButton().Text("Cancel").Position(ui.Dpi(x+96, y)).
		CtrlId(uint16(co.ID_CANCEL)))
	cancel.On().BnClicked(func() { closeModal(wnd) })
	return ok, cancel
}

// checkBox makes a check box with a label. In dark mode the label is a
// separate text (a themed check box draws its text black, also in dark
// mode); clicking it toggles the box.
func checkBox(parent ui.Parent, text string, x, y, cx int, checked bool) *ui.CheckBox {
	state := co.BST_UNCHECKED
	if checked {
		state = co.BST_CHECKED
	}
	if !darkMode {
		return ui.NewCheckBox(parent, ui.OptsCheckBox().Text(text).Position(ui.Dpi(x, y+2)).Size(ui.Dpi(cx, 20)).State(state))
	}
	box := ui.NewCheckBox(parent, ui.OptsCheckBox().Position(ui.Dpi(x, y+2)).Size(ui.Dpi(18, 20)).State(state))
	lbl := ui.NewStatic(parent, ui.OptsStatic().Text(text).Position(ui.Dpi(x+19, y+4)).Size(ui.Dpi(cx-19, 18)).
		CtrlStyle(co.SS_LEFT|co.SS_NOTIFY))
	lbl.On().StnClicked(func() {
		if r, _, _ := procIsWindowEnabled.Call(uintptr(box.Hwnd())); r != 0 {
			box.SetCheckAndTrigger(!box.IsChecked())
		}
	})
	return box
}

// askText asks for a few lines of text: a comment, or the description of
// a step. Enter is OK, as in any dialog.
func (a *App) askText(title, prompt, value string) (string, bool) {
	wnd := newModal(a.wnd, ui.OptsModal().Title(title).Size(ui.Dpi(480, 196)))
	label(wnd, prompt, 14, 10, 452)
	edit := ui.NewEdit(wnd, ui.OptsEdit().Text(value).Position(ui.Dpi(14, 38)).Width(ui.DpiX(452)).Height(ui.DpiY(104)).
		CtrlStyle(co.ES_MULTILINE|co.ES_AUTOVSCROLL|co.ES_NOHIDESEL).
		WndStyle(co.WS_CHILD|co.WS_VISIBLE|co.WS_TABSTOP|co.WS_GROUP|co.WS_VSCROLL))
	ok, _ := okCancel(wnd, 274, 156)
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		wnd.UiThread(func() {
			edit.Focus()
			edit.SetSelection(0, -1)
		})
		return 0
	})
	// An edit box of more than one line asks its dialog which button Enter
	// is for. The window is not a dialog of Windows, so it answers itself.
	wnd.On().Wm(dmGetDefId, func(_ ui.Wm) uintptr { return dcHasDefId<<16 | uintptr(co.ID_OK) })
	result, accepted := "", false
	ok.On().BnClicked(func() {
		// One line of text: a description is a line in the list.
		result, accepted = strings.Join(strings.Fields(edit.Text()), " "), true
		closeModal(wnd)
	})
	wnd.ShowModal()
	return result, accepted
}

// askLine asks for one line of text. check tells what is wrong with what
// was entered, or nothing: with something wrong the dialog stays.
func (a *App) askLine(title, prompt, value string, check func(string) string) (string, bool) {
	wnd := newModal(a.wnd, ui.OptsModal().Title(title).Size(ui.Dpi(400, 112)))
	label(wnd, prompt, 14, 10, 372)
	edit := ui.NewEdit(wnd, ui.OptsEdit().Text(value).Position(ui.Dpi(14, 36)).Width(ui.DpiX(120)).
		CtrlStyle(co.ES_AUTOHSCROLL))
	ok, _ := okCancel(wnd, 194, 72)
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		wnd.UiThread(func() {
			edit.Focus()
			edit.SetSelection(0, -1)
		})
		return 0
	})
	result, accepted := "", false
	ok.On().BnClicked(func() {
		text := edit.Text()
		if wrong := check(text); wrong != "" {
			wnd.Hwnd().MessageBox(wrong, appName, co.MB_ICONEXCLAMATION)
			edit.Focus()
			edit.SetSelection(0, -1)
			return
		}
		result, accepted = text, true
		closeModal(wnd)
	})
	wnd.ShowModal()
	return result, accepted
}

var (
	areas   = []string{config.AreaScreen, config.AreaAll, config.AreaWindow}
	formats = []string{config.FormatPNG, config.FormatJPEG}
)

func indexOf(list []string, value string) int {
	for i, v := range list {
		if v == value {
			return i
		}
	}
	return 0
}

// showSettings shows the settings of the recordings to come.
func (a *App) showSettings() {
	wnd := newModal(a.wnd, ui.OptsModal().Title("Settings").Size(ui.Dpi(440, 194)))
	const lx, fx, fw = 14, 164, 262
	combo := func(y int, text string, selected int, texts ...string) *ui.ComboBox {
		label(wnd, text, lx, y, fx-lx-4)
		return ui.NewComboBox(wnd, ui.OptsComboBox().Position(ui.Dpi(fx, y)).Width(ui.DpiX(fw)).
			Texts(texts...).Select(selected))
	}
	area := combo(14, "&Screenshots show", indexOf(areas, a.cfg.Area),
		"The screen with the pointer", "All screens", "The window")
	format := combo(48, "Screenshot &format", indexOf(formats, a.cfg.Format),
		"PNG (sharp)", "JPEG (smaller files)")
	typed := checkBox(wnd, "&Record what is typed, but not in password boxes", lx, 82, 400, a.cfg.Typed)
	open := checkBox(wnd, "&Open the file after exporting it", lx, 108, 400, a.cfg.OpenSaved)
	ok, _ := okCancel(wnd, 234, 154)
	ok.On().BnClicked(func() {
		a.cfg.Area = areas[max(0, min(area.SelectedIndex(), len(areas)-1))]
		a.cfg.Format = formats[max(0, min(format.SelectedIndex(), len(formats)-1))]
		a.cfg.Typed, a.cfg.OpenSaved = typed.IsChecked(), open.IsChecked()
		a.cfg.Save(a.cfgDir)
		closeModal(wnd)
	})
	wnd.ShowModal()
}
