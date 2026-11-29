package steps

import "strings"

// The kinds of elements, in English. Windows has names for them too, but
// in the language of Windows, and the rest of a description is English.

// controlTypes are the control types of UI Automation, from 50000.
var controlTypes = []string{
	"button", "calendar", "check box", "combo box", "edit box", "link", "image",
	"list item", "list", "menu", "menu bar", "menu item", "progress bar",
	"radio button", "scroll bar", "slider", "spinner", "status bar", "tab",
	"tab item", "text", "toolbar", "tooltip", "tree", "tree item", "custom",
	"group", "thumb", "data grid", "data item", "document", "split button",
	"window", "pane", "header", "header item", "table", "title bar",
	"separator", "semantic zoom", "app bar",
}

// ControlType names a control type of UI Automation (UIA_ButtonControlTypeId
// and so on).
func ControlType(id int) string {
	if i := id - 50000; i >= 0 && i < len(controlTypes) {
		return controlTypes[i]
	}
	return ""
}

// roles are the roles of Microsoft Active Accessibility, from 1
// (ROLE_SYSTEM_TITLEBAR). The names match those of the control types.
var roles = []string{
	"title bar", "menu bar", "scroll bar", "grip", "sound", "cursor", "caret",
	"alert", "window", "", "menu", "menu item", "tooltip", "application",
	"document", "pane", "chart", "dialog", "border", "group", "separator",
	"toolbar", "status bar", "table", "column header", "row header", "column",
	"row", "cell", "link", "help balloon", "character", "list", "list item",
	"tree", "tree item", "tab item", "property page", "indicator", "image",
	"text", "edit box", "button", "check box", "radio button", "combo box",
	"drop-down list", "progress bar", "dial", "hotkey field", "slider",
	"spinner", "diagram", "animation", "equation", "drop-down button",
	"menu button", "drop-down grid button", "white space", "tab", "clock",
	"split button", "IP address", "tree button",
}

// Role names a role of Microsoft Active Accessibility.
func Role(id int) string {
	if i := id - 1; i >= 0 && i < len(roles) {
		return roles[i]
	}
	return ""
}

var classTypes = map[string]string{
	"button": "button", "edit": "edit box", "static": "text", "listbox": "list",
	"combobox": "combo box", "combolbox": "list", "scrollbar": "scroll bar",
	"#32768": "menu", "#32770": "dialog",
	"syslistview32": "list", "systreeview32": "tree", "systabcontrol32": "tab",
	"sysheader32": "header", "toolbarwindow32": "toolbar", "rebarwindow32": "toolbar",
	"msctls_statusbar32": "status bar", "msctls_progress32": "progress bar",
	"msctls_trackbar32": "slider", "msctls_updown32": "spinner",
	"syslink": "link", "sysdatetimepick32": "date picker", "sysmonthcal32": "calendar",
	"tooltips_class32": "tooltip", "shell_traywnd": "taskbar", "progman": "desktop",
	"workerw": "desktop",
}

// ClassType names what a window of a standard window class is. It is what
// is known about a control when Windows tells nothing more about it.
func ClassType(class string) string {
	c := strings.ToLower(class)
	if t, ok := classTypes[c]; ok {
		return t
	}
	if strings.HasPrefix(c, "richedit") {
		return "edit box"
	}
	return ""
}
