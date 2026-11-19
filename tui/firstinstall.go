package main

import (
	"context"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// install installs an app, use making the version active; a first
// install of an app that asks something (spec 6.4: its file types, URL
// schemes, starting at login; Row.Asks) asks it first, in one dialog,
// each answer no unless ticked, as the page does. Every install goes
// through it: the row's button, Ctrl+Enter, the details' Install, a
// version's Install, Retry.
func (thisRef *view) install(id, version string, use bool) {
	row, ok := thisRef.rowOf(id)
	if !ok || len(row.Installed) > 0 || row.Asks == nil {
		thisRef.startInstall(akapi.InstallRequest{ID: id, Version: version, Use: use})
		return
	}
	thisRef.askFirstInstall(row, func(answers akapi.Answers) {
		thisRef.startInstall(akapi.InstallRequest{ID: id, Version: version, Use: use,
			Defaults: answers.Defaults, Handlers: answers.Handlers, Autostart: answers.Autostart})
	})
}

// startInstall asks the daemon for an install.
func (thisRef *view) startInstall(request akapi.InstallRequest) {
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		_, err := katalog.Install(ctx, request)
		return err
	}, nil)
}

// rowOf is an app's row: the list's, else the details' shown.
func (thisRef *view) rowOf(id string) (akapi.Row, bool) {
	for _, row := range thisRef.rows {
		if row.ID == id {
			return row, true
		}
	}
	if thisRef.details != nil && thisRef.details.id == id {
		return thisRef.details.data.Row, true
	}
	return akapi.Row{}, false
}

// firstInstall is the first install's dialog, for the tests.
type firstInstall struct {
	dialog                    *widgets.Dialog
	defaults, handlers, login *widgets.Checkbox
	install, cancel           *widgets.Button
}

// askFirstInstall asks a first install's questions, the page's words:
// "Install <title>", "<title> asks:", a box a question, none ticked;
// Cancel (or Escape) installs nothing, Install (focused) gives answer
// what was ticked.
func (thisRef *view) askFirstInstall(row akapi.Row, answer func(akapi.Answers)) *firstInstall {
	title, asks := titleOf(row), row.Asks
	made := &firstInstall{}
	content := ui.Column(widgets.NewLabel(title + " asks:"))
	if len(asks.FileTypes) > 0 {
		made.defaults = widgets.NewCheckbox("Open "+strings.Join(asks.FileTypes, ", ")+" with "+title+" by default", false, nil)
		content.Add(made.defaults)
	}
	if len(asks.Schemes) > 0 {
		schemes := make([]string, len(asks.Schemes))
		for index, scheme := range asks.Schemes {
			schemes[index] = scheme + ":"
		}
		made.handlers = widgets.NewCheckbox("Handle "+strings.Join(schemes, ", ")+" links with "+title, false, nil)
		content.Add(made.handlers)
	}
	if asks.Autostart {
		made.login = widgets.NewCheckbox("Start "+title+" at login", false, nil)
		content.Add(made.login)
	}
	ticked := func(box *widgets.Checkbox) bool { return box != nil && box.Checked() }
	made.cancel = widgets.NewButton("Cancel", func() { made.dialog.Close() })
	made.install = widgets.NewButton("Install", func() {
		made.dialog.Close()
		answer(akapi.Answers{Defaults: ticked(made.defaults), Handlers: ticked(made.handlers), Autostart: ticked(made.login)})
	})
	made.install.SetPrimary(true)
	made.dialog = widgets.ShowDialog(thisRef.app, "Install "+title, content, made.cancel, made.install)
	made.dialog.SetWidth(ui.Cells(min(max(thisRef.app.Size().Width-8, 30), 72)))
	made.install.Focus()
	return made
}
