// Command appkatalog-tui is appkatalog's terminal UI (spec 6.9), on
// goframework's terminal-ui: the same one list as the GUI and the WUI
// page, the details window as a dialog with its two tabs, Overview and
// Versions, and Settings as a dialog; it draws what appkatalogd describes
// and asks it to act, the daemon on this machine (started when it does
// not answer).
//
// The top line is the page's title bar: appkatalog, then Update all (N)
// while updates wait, Refresh and Settings. Under it Search, Installed
// only (N, the updates waiting) and the Registries filter; then the
// problems while they last, the list, and the storage footer with Clear
// cache. A row is the app's title, its full ID, its badges in words, and
// at its right the version pair "<latest> -> <installed>" (the installed
// one red, and Update, while an update waits), "not installed" and Install
// with the download size, or a job's phase in words, its bar and Cancel;
// a failed job's error in red under its row, with Retry; Open for an
// installed app with a menu entry and no update.
//
// The keys are the GUI's (spec 6.8, the owner's answer 21): Ctrl+F
// Search, Escape clears it or closes a dialog, Up, Down, Page Up, Page
// Down, Home and End move in the list, Enter opens the details,
// Ctrl+Enter the row's main action, Ctrl+I Installed only, Ctrl+Shift+U
// Update all, F5 Refresh, Ctrl+, Settings, Delete Remove... (it asks),
// Ctrl+. cancels the row's job, Left and Right switch the details' tabs
// (the tab strip focused) and the large picture's screenshots, Alt+X
// quits. A terminal without the kitty keyboard protocol cannot send some
// of them: there Alt takes Ctrl's place (Alt+Enter, Alt+I, Alt+Shift+U,
// Alt+, and Alt+.), and the tips say so only there. Every action is a
// button too, reached with Tab and pressed with Enter.
//
// A remote daemon (--daemon, --token-file, --fingerprint, spec 4.4) comes
// with a later milestone: today the TUI takes no flags but --version and
// --help.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/link"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	"goframework.io/cliflags"
	"goframework.io/terminal"
	ui "goframework.io/terminal-ui"
	"goframework.io/terminal-ui-widgets/owntheme"
)

// Version is appkatalog-tui's; a release may set it with
// -ldflags "-X main.Version=...".
var Version = "0.1.0"

// program is the TUI's name, as the daemon hears it.
const program = "appkatalog-tui"

type flags struct {
	Daemon      string `flagName:"daemon" flagDescription:"The daemon's address: a remote one, wss://host:7443/clients (default: this user's, started when not running)"`
	TokenFile   string `flagName:"token-file" flagDescription:"A remote daemon's token file"`
	Fingerprint string `flagName:"fingerprint" flagDescription:"A remote daemon's certificate fingerprint, sha256:<hex>"`
	System      bool   `flagName:"system" flagDescription:"The system daemon (system-wide installs; an administrator)"`
}

func main() {
	selfupdate.HandoffUser("appkatalog-tui", Version)
	width := 0
	if size, err := terminal.SizeOf(os.Stdout); err == nil {
		width = size.Columns
	}
	if err := cliflags.Execute(command, cliflags.HelpWidth(width)); err != nil {
		fmt.Fprintln(os.Stderr, program+":", err)
		os.Exit(1)
	}
}

func command() (*cliflags.Command, error) {
	return &cliflags.Command{
		Name:    program,
		Version: Version,
		Description: "appkatalog in a terminal: find, install, update and switch apps, the catalogue appkatalogd keeps " +
			"(the daemon on this machine, started when it does not answer; a remote one with --daemon, --token-file and --fingerprint)",
		Flags:    &flags{},
		Examples: []string{program},
		Handler:  func(invocation *cliflags.Invocation) error { return run(*invocation.Flags.(*flags)) },
	}, nil
}

func run(given flags) error {
	options := link.Options{Name: program, Version: Version, Address: given.Daemon, Fingerprint: given.Fingerprint, Reconnect: given.Daemon != ""}
	if given.System && options.Address == "" {
		options.Address = link.SystemAddress()
	}
	if strings.HasPrefix(given.Daemon, "wss://") && given.TokenFile == "" {
		return fmt.Errorf("a remote daemon takes --token-file")
	}
	if given.TokenFile != "" {
		data, err := os.ReadFile(given.TokenFile)
		if err != nil {
			return err
		}
		options.Token = strings.TrimSpace(string(data))
	}
	app := ui.New(ui.Options{Mouse: ui.MouseAll, Title: "appkatalog",
		// a terminal slow to answer at start (one just opened, a busy
		// machine) is given a second: its answers decide the keys (the
		// kitty keyboard protocol, or the Alt+ fallbacks)
		ProbeTimeout: time.Second})
	view := newView(app, themeFile())
	owntheme.Apply(app, view.themePath) // Light until Dark is picked
	root := view.build()
	app.After(0, func() {
		app.Go(func(ctx context.Context) {
			options.Jobs = func(state akapi.JobsState) { app.Do(func() { view.jobsState(state) }) }
			options.Catalogue = func(state akapi.CatalogueState) { app.Do(func() { view.catalogueState(state) }) }
			connection, err := link.Connect(ctx, options)
			app.Do(func() {
				if err != nil {
					view.unreachable(err)
					return
				}
				view.connected(connection.Katalog)
			})
			if err == nil {
				<-ctx.Done()
				connection.Close()
			}
		})
	})
	return app.Run(root)
}
