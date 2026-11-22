package main

import (
	"github.com/codemodify/appkatalog/akapi"
	colors "goframework.io/terminal-colors"
	ui "goframework.io/terminal-ui"
	widgets "goframework.io/terminal-ui-widgets"
)

// action is a row's main action (spec 6.2: one per state).
type action int

const (
	actionNone action = iota
	actionInstall
	actionUpdate
	actionOpen
	actionCancel
	actionRetry
	actionRemove
)

// mainOf is a row's main action: Cancel while a job runs, Retry after one
// failed, Remove for a version marked dangerous, Update while one waits,
// Open for an installed app with a menu entry, Install for one not
// installed that runs here.
func mainOf(row akapi.Row, job *akapi.Job) action {
	installed := len(row.Installed) > 0
	switch {
	case job != nil && !job.Over():
		return actionCancel
	case job != nil && job.Phase == akapi.PhaseFailed:
		return actionRetry
	case installed && dangerous(row) && !required(row):
		return actionRemove
	case installed && row.Update:
		return actionUpdate
	case installed && row.Menu && row.Command != "":
		return actionOpen
	case !installed && row.Latest != "":
		return actionInstall
	}
	return actionNone
}

// appRow is a row of the list (spec 6.9; three lines, the owner,
// 2026-11-22): "Title (summary)" with, at the right, the version pair or
// the job's progress and the row's action button; the full app ID and the
// badges; the install command after a prompt's $, with Copy at the right.
// A failed job's error under them, in red, with Retry. It takes the focus:
// the row with it is the selected one.
type appRow struct {
	ui.Node
	view   *view
	row    akapi.Row
	job    *akapi.Job
	action *widgets.Button // Install, Update, Open, Remove…, Cancel
	copy   *widgets.Button // copies the install command
	retry  *widgets.Button
	bar    *widgets.ProgressBar
	// statusEnd is where the status (the version pair, the phase) ends,
	// left of the bar and the button, as Arrange placed them; copyStart
	// where Copy starts, on the third line
	statusEnd int
	copyStart int
}

func newAppRow(view *view) *appRow {
	made := &appRow{view: view}
	made.SetFocusable(true)
	made.action = widgets.NewButton("", func() { made.press() })
	made.retry = widgets.NewButton("Retry", func() {
		if made.job != nil {
			view.retry(*made.job)
		}
	})
	made.copy = widgets.NewButton("Copy", func() { view.copyCommand(made.row.ID) })
	made.bar = widgets.NewProgressBar()
	made.bar.SetLabel("")
	made.Add(made.bar, made.action, made.copy, made.retry)
	made.AddCommand(ui.Command{Name: "row.details", Title: "Details", Keys: []string{"enter"}, Hidden: true, Run: func() { view.openDetails(made.row.ID) }})
	return made
}

// set shows a row as the daemon describes it.
func (thisRef *appRow) set(row akapi.Row, job *akapi.Job) {
	thisRef.row = row
	thisRef.setJobs(job)
}

// setJobs shows the app's job: its progress while it runs, its error once
// it failed.
func (thisRef *appRow) setJobs(job *akapi.Job) {
	thisRef.job = job
	running := job != nil && !job.Over()
	failed := job != nil && job.Phase == akapi.PhaseFailed
	thisRef.bar.SetHidden(!running)
	if running {
		thisRef.bar.SetProgress(progressOf(*job))
	}
	thisRef.retry.SetHidden(!failed)
	title := ""
	switch {
	case running:
		title = "Cancel"
	case len(thisRef.row.Installed) > 0 && dangerous(thisRef.row) && !required(thisRef.row):
		title = "Remove…"
	case len(thisRef.row.Installed) > 0 && thisRef.row.Update:
		title = "Update"
	case len(thisRef.row.Installed) > 0 && thisRef.row.Menu && thisRef.row.Command != "":
		title = "Open"
	case len(thisRef.row.Installed) == 0 && thisRef.row.Latest != "":
		title = "Install"
		if thisRef.row.Size > 0 {
			title += " " + sizeText(thisRef.row.Size)
		}
	}
	if thisRef.action.Title() != title {
		thisRef.action.SetTitle(title)
	}
	thisRef.action.SetHidden(title == "")
	thisRef.view.tips.Set(thisRef.action, thisRef.actionTip(title))
	thisRef.view.tips.Set(thisRef.copy, "Copy: "+installCommand(thisRef.row.ID))
	thisRef.Relayout()
}

// actionTip says what the row's button does, and its key.
func (thisRef *appRow) actionTip(title string) string {
	row := thisRef.row
	switch {
	case title == "Cancel":
		return "Cancel " + titleOf(row) + "'s job (" + thisRef.view.keyName("ctrl+.") + ")"
	case title == "":
		return ""
	case title == "Update":
		return "Update " + titleOf(row) + " to " + row.Latest + " (" + thisRef.view.keyName("ctrl+enter") + ")"
	case title == "Open":
		return "Open " + titleOf(row) + " (" + thisRef.view.keyName("ctrl+enter") + ")"
	case title == "Remove…":
		return "A version you have was marked dangerous: remove it (" + thisRef.view.keyName("delete") + ")"
	}
	tip := "Install " + titleOf(row) + " " + row.Latest
	if row.Size > 0 {
		tip += ", download " + sizeText(row.Size)
	}
	if row.Unpacked > 0 {
		tip += ", " + sizeText(row.Unpacked) + " on disk"
	}
	return tip + " (" + thisRef.view.keyName("ctrl+enter") + ")"
}

// press does what the row's button says.
func (thisRef *appRow) press() {
	if thisRef.job != nil && !thisRef.job.Over() {
		thisRef.view.cancel(thisRef.job.ID)
		return
	}
	job := thisRef.job
	if job != nil && job.Phase == akapi.PhaseFailed {
		job = nil // the button is the row's action; Retry is under it
	}
	thisRef.view.act(thisRef.row, job)
}

// failed says the app's last job failed.
func (thisRef *appRow) failed() bool {
	return thisRef.job != nil && thisRef.job.Phase == akapi.PhaseFailed
}

// rowLines are a row's lines: the title, the ID, the install command.
const rowLines = 3

func (thisRef *appRow) Measure(constraints ui.Constraints) ui.Size {
	height := rowLines
	if thisRef.failed() {
		height++
	}
	return constraints.Constrain(ui.Size{Width: constraints.Max.Width, Height: height})
}

func (thisRef *appRow) Arrange(content ui.Rect) {
	x := content.X + content.Width
	if !thisRef.action.Hidden() {
		width := ui.Measure(thisRef.action, ui.Loose(ui.Size{Width: content.Width, Height: 1})).Width
		x -= width
		ui.Place(thisRef.action, ui.Rect{X: x, Y: content.Y, Width: width, Height: 1})
		x--
	}
	if !thisRef.bar.Hidden() {
		x -= 12
		ui.Place(thisRef.bar, ui.Rect{X: x, Y: content.Y, Width: 12, Height: 1})
		x--
	}
	thisRef.statusEnd = x - content.X
	copyWidth := ui.Measure(thisRef.copy, ui.Loose(ui.Size{Width: content.Width, Height: 1})).Width
	ui.Place(thisRef.copy, ui.Rect{X: content.X + content.Width - copyWidth, Y: content.Y + 2, Width: copyWidth, Height: 1})
	thisRef.copyStart = content.Width - copyWidth
	if !thisRef.retry.Hidden() {
		width := ui.Measure(thisRef.retry, ui.Loose(ui.Size{Width: content.Width, Height: 1})).Width
		ui.Place(thisRef.retry, ui.Rect{X: content.X + content.Width - width, Y: content.Y + rowLines, Width: width, Height: 1})
	}
}

// Handle selects the row as it takes the focus; a double click opens the
// details.
func (thisRef *appRow) Handle(event ui.Event) bool {
	switch event := event.(type) {
	case ui.FocusChange:
		if event.Focused && thisRef.view.selected != thisRef.row.ID {
			thisRef.view.selected = thisRef.row.ID
			thisRef.view.list.Invalidate()
		}
	case ui.Mouse:
		if event.Button == ui.MouseLeft && event.Action == ui.MousePress && event.Clicks == 2 {
			thisRef.view.openDetails(thisRef.row.ID)
			return true
		}
	}
	return false
}

func (thisRef *appRow) Paint(painter *ui.Painter) {
	theme := painter.Theme()
	selected := thisRef.view.selected == thisRef.row.ID
	style := theme.Text
	switch {
	case thisRef.HasFocus():
		style = theme.SelectionFocused
	case selected:
		style = theme.Selection
	}
	width := painter.Size().Width
	painter.Fill(ui.Rect{Width: width, Height: rowLines}, style)
	on := func(role ui.Style) ui.Style {
		role.Background = style.Background
		if style.Attributes&colors.Reverse != 0 {
			role = style
		}
		return role
	}
	row := thisRef.row

	// the status at the right: the job's phase, or the version pair
	var status []ui.Span
	switch {
	case thisRef.job != nil && !thisRef.job.Over():
		status = []ui.Span{{Text: phaseText(*thisRef.job), Style: style}}
	case len(row.Installed) > 0:
		active := row.Active
		if active == "" {
			active = row.Installed[len(row.Installed)-1]
		}
		installed := style
		if row.Update {
			installed = on(theme.Error) // red while an update waits, with the word Update on its button
			installed.Attributes |= colors.Bold
		}
		if row.Latest != "" {
			status = append(status, ui.Span{Text: row.Latest + " -> ", Style: style})
		}
		status = append(status, ui.Span{Text: active, Style: installed})
	case row.Latest != "":
		status = []ui.Span{{Text: row.Latest + "  ", Style: style}, {Text: "not installed", Style: style}}
	default:
		status = []ui.Span{{Text: "no version runs here", Style: on(theme.Muted)}}
	}
	statusWidth := 0
	for _, span := range status {
		statusWidth += painter.Width(span.Text)
	}
	end := min(thisRef.statusEnd, width)
	statusX := max(end-statusWidth-1, 0)
	painter.Area(ui.Rect{X: statusX, Width: max(end-statusX, 0), Height: 1}).Spans(0, 0, status...)

	// the first line: the title, bold, and its summary in parentheses
	left := painter.Area(ui.Rect{Width: max(statusX-2, 0), Height: 1})
	marker := "  "
	if selected {
		marker = "> "
	}
	x := left.Text(0, 0, marker, style)
	title := on(theme.Text)
	title.Attributes |= colors.Bold
	if style.Attributes&colors.Reverse != 0 {
		title = style
	}
	model := painter.Model()
	room := max(statusX-2-x, 0)
	name := model.Truncate(titleOf(row), room, "…")
	x += left.Text(x, 0, name, title)
	if row.Summary != "" && room-painter.Width(name) > 4 {
		left.Text(x, 0, model.Truncate(" ("+row.Summary+")", room-painter.Width(name), "…)"), on(theme.Muted))
	}

	// the second line: the full ID (never cut while there is room), the badges
	second := painter.Area(ui.Rect{Y: 1, Width: width, Height: 1})
	x = 2
	x += second.Text(x, 0, row.ID, style)
	for _, each := range badges(row) {
		ink := on(theme.Muted)
		if each.warn {
			ink = on(theme.Error)
		}
		x += 2
		x += second.Text(x, 0, each.text, ink)
	}

	// the third line: the prompt's $ and the install command, Copy at the right
	third := painter.Area(ui.Rect{Y: 2, Width: max(min(thisRef.copyStart, width)-1, 0), Height: 1})
	x = 2
	x += third.Text(x, 0, promptGlyph+" ", on(theme.Muted))
	third.Text(x, 0, installCommand(row.ID), style)

	if thisRef.failed() {
		line := painter.Area(ui.Rect{Y: rowLines, Width: max(width-10, 0), Height: 1})
		line.Text(4, 0, failureText(*thisRef.job), theme.Error)
	}
}
