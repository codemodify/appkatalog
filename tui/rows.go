package main

import (
	"slices"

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
// Run for an installed app with a UI or a menu entry, Install for one not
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
	case installed && (len(row.UIs) > 0 || row.Menu && row.Command != ""):
		return actionOpen
	case !installed && row.Latest != "":
		return actionInstall
	}
	return actionNone
}

// appRow is a row of the list (spec 6.9; two lines, the owner,
// 2026-11-23): the title, bold, the job's bar and the row's action button
// at the right; the install command after a prompt's $, faint, then
// right-aligned under the button the badges and the version pair
// (agoratool's ×·×·× in red where none is installed) or the job's phase,
// Copy at the right. A failed
// job's error under them, in red, with Retry. It takes the focus: the row
// with it is the selected one.
type appRow struct {
	ui.Node
	view   *view
	row    akapi.Row
	job    *akapi.Job
	action *widgets.Button // Install, Update, Open, Remove…, Cancel
	copy   *widgets.Button // copies the install command
	retry  *widgets.Button
	bar    *widgets.ProgressBar
	// statusEnd is where the title ends, left of the bar and the button, as Arrange placed them; copyStart where Copy starts, on the second
	// line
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
	case len(thisRef.row.Installed) > 0 && (len(thisRef.row.UIs) > 0 || thisRef.row.Menu && thisRef.row.Command != ""):
		title = "Run" // a menu of its UIs when it has several (spec 6.2)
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
	case title == "Run":
		if len(row.UIs) > 1 {
			return "Run " + titleOf(row) + ": Window, Terminal or Browser (" + thisRef.view.keyName("ctrl+enter") + ")"
		}
		return "Run " + titleOf(row) + " (" + thisRef.view.keyName("ctrl+enter") + ")"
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

// rowLines are a row's lines: the title and the versions, the install command.
const rowLines = 2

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
	ui.Place(thisRef.copy, ui.Rect{X: content.X + content.Width - copyWidth, Y: content.Y + 1, Width: copyWidth, Height: 1})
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

	// the version pair or the job's phase, then the badges
	var status []ui.Span
	missing := "×·×·×"       // agoratool's three crosses: no version there
	faint := on(theme.Muted) // fainter than the title (the owner, 2026-11-22)
	switch {
	case thisRef.job != nil && !thisRef.job.Over():
		status = []ui.Span{{Text: phaseText(*thisRef.job), Style: faint}}
	case len(row.Installed) > 0:
		active := row.Active
		if active == "" {
			active = row.Installed[len(row.Installed)-1]
		}
		installed := faint
		if row.Update {
			installed = on(theme.Error) // red while an update waits, with the word Update on its button
			installed.Attributes |= colors.Bold
		}
		latest := row.Latest
		if latest == "" {
			latest = missing
		}
		status = []ui.Span{{Text: latest + " -> ", Style: faint}, {Text: active, Style: installed}}
	case row.Latest != "":
		status = []ui.Span{{Text: row.Latest + " -> ", Style: faint}, {Text: missing, Style: on(theme.Error)}}
	default:
		status = []ui.Span{{Text: missing + " -> ", Style: on(theme.Muted)}, {Text: missing, Style: on(theme.Error)}}
	}
	for _, each := range slices.Backward(badges(row)) {
		ink := on(theme.Muted)
		if each.warn {
			ink = on(theme.Error)
		}
		status = append([]ui.Span{{Text: each.text + "  ", Style: ink}}, status...)
	}
	statusWidth := 0
	for _, span := range status {
		statusWidth += painter.Width(span.Text)
	}

	// the first line (the owner, 2026-11-23): the title, bold, the button
	// at the right
	room := max(min(thisRef.statusEnd, width)-1, 0)
	first := painter.Area(ui.Rect{Width: room, Height: 1})
	marker := "  "
	if selected {
		marker = "> "
	}
	x := first.Text(0, 0, marker, style)
	title := on(theme.Text)
	title.Attributes |= colors.Bold
	if style.Attributes&colors.Reverse != 0 {
		title = style
	}
	model := painter.Model()
	if room-x > 0 {
		first.Text(x, 0, model.Truncate(titleOf(row), room-x, "…"), title)
	}

	// the second line: the prompt's $ and the install command, faint, cut
	// before the badges and the version pair, which end under the button,
	// left of Copy
	end := max(min(thisRef.copyStart, width)-1, 0)
	second := painter.Area(ui.Rect{Y: 1, Width: end, Height: 1})
	x = 2
	x += second.Text(x, 0, promptGlyph+" ", on(theme.Muted))
	command := installCommand(row.ID)
	if fits := end - x - 2 - statusWidth; painter.Width(command) > fits {
		command = model.Truncate(command, max(fits, 1), "…")
	}
	second.Text(x, 0, command, on(theme.Muted)) // fainter than the title (the owner, 2026-11-22)
	x = max(end-statusWidth-1, x)
	for _, span := range status {
		x += second.Text(x, 0, span.Text, span.Style)
	}

	if thisRef.failed() {
		line := painter.Area(ui.Rect{Y: rowLines, Width: max(width-10, 0), Height: 1})
		line.Text(4, 0, failureText(*thisRef.job), theme.Error)
	}
}
