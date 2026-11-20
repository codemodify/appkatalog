package main

import (
	"context"
	"slices"

	"github.com/codemodify/appkatalog/akapi"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// openRemove asks which versions of an app to remove (spec 6.4's
// Remove...): every installed version checked, "Also delete its data
// (size)" not; the app's details are asked first, for the data's size.
func (thisRef *view) openRemove(id string) {
	thisRef.call(func(ctx context.Context, katalog akapi.Katalog) error {
		data, err := katalog.App(ctx, id)
		if err == nil {
			thisRef.app.Do(func() { thisRef.showRemove(data) })
		}
		return err
	}, nil)
}

// removeDialog is the Remove... dialog's state, for the tests.
type removeDialog struct {
	dialog         *widgets.Dialog
	remove, cancel *widgets.Button
	versions       []*widgets.Checkbox
	data           *widgets.Checkbox
}

func (thisRef *view) showRemove(data akapi.Details) *removeDialog {
	if len(data.Installed) == 0 {
		widgets.Notify(thisRef.app, titleOf(data.Row)+" is not installed.", widgets.Info)
		return nil
	}
	made := &removeDialog{}
	note := widgets.NewLabel("Which versions of " + titleOf(data.Row) + " to remove:")
	content := ui.Column(note)
	installed := slices.Clone(data.Installed)
	slices.Reverse(installed) // newest first, as Versions lists them
	for _, version := range installed {
		title := version
		if version == data.Active {
			title += " (active)"
		}
		box := widgets.NewCheckbox(title, true, nil)
		made.versions = append(made.versions, box)
		content.Add(box)
	}
	dataTitle := "Also delete its data"
	if data.DataSize > 0 {
		dataTitle += " (" + sizeText(data.DataSize) + ")"
	}
	made.data = widgets.NewCheckbox(dataTitle, false, nil)
	if len(data.Data) > 0 {
		content.Add(made.data)
	}
	content.SetGap(0)
	remove := widgets.NewButton("Remove", func() {
		var chosen []string
		for index, box := range made.versions {
			if box.Checked() {
				chosen = append(chosen, installed[index])
			}
		}
		if len(chosen) == 0 {
			widgets.Notify(thisRef.app, "No version is checked.", widgets.Warning)
			return
		}
		all := len(chosen) == len(installed)
		if made.data.Checked() && !all {
			widgets.Notify(thisRef.app, "Its data goes only with the whole app: check every version.", widgets.Warning)
			return
		}
		made.dialog.Close()
		thisRef.remove(data.ID, chosen, all, all && made.data.Checked())
	})
	remove.SetPrimary(true)
	remove.SetDefault(false) // drawn as the main action; Enter presses Cancel (goframework R211)
	cancel := widgets.NewButton("Cancel", func() { made.dialog.Close() })
	cancel.SetDefault(true)
	made.remove, made.cancel = remove, cancel
	made.dialog = widgets.ShowDialog(thisRef.app, "Remove "+titleOf(data.Row), content, remove, cancel)
	made.dialog.SetWidth(ui.Cells(min(max(thisRef.app.Size().Width-8, 30), 64)))
	made.data.SetHidden(len(data.Data) == 0)
	return made
}
