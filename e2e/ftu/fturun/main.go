// Command ftu-run is the first-time-user gate's hand on App Katalog's
// Run (e2e/ftu): what Run's menu does in the GUI, the TUI and the page
// (gui/main.go's openApp, tui/view.go, internal/pagesrv): the daemon's row
// of the app, open.Choose for the UI asked, open.Installed to start it,
// from this process, never the daemon's. Test tooling, never shipped.
//
//	ftu-run <app> [gui|tui|wui]
//	ftu-run startup <appkatalog-gui's path>
//
// It prints the UI's kind, its menu word and its command, and exits 1 with
// the reason when Run would fail. startup turns App Katalog's start at login
// on as the GUI's Startup setting does (gui/startup.go: the same entry,
// system-desktop-entries' EnableAutostart), for uninstall's check.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	entries "goframework.io/system-desktop-entries"

	"github.com/codemodify/appkatalog/internal/link"
	"github.com/codemodify/appkatalog/internal/open"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "startup" {
		err := (entries.Desktop{}).EnableAutostart(entries.Entry{
			ID: "appkatalog-gui", Title: entries.Text{"": "App Katalog"}, Comment: entries.Text{"": "Apps from signed registries, in the tray"},
			Exec: os.Args[2], Autostart: &entries.Autostart{Args: []string{"--start-to-tray"}},
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "ftu-run: startup:", err)
			os.Exit(1)
		}
		fmt.Println("startup: on")
		return
	}
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: ftu-run <app> [gui|tui|wui]")
		os.Exit(2)
	}
	kind := ""
	if len(os.Args) == 3 {
		kind = os.Args[2]
	}
	if err := run(os.Args[1], kind); err != nil {
		fmt.Fprintln(os.Stderr, "ftu-run:", err)
		os.Exit(1)
	}
}

func run(id, kind string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	daemon, err := link.Connect(ctx, link.Options{Name: "ftu-run"})
	if err != nil {
		return err
	}
	defer daemon.Close()
	details, err := daemon.App(ctx, id)
	if err != nil {
		return err
	}
	words := ""
	for _, ui := range details.Row.UIs {
		words += " " + open.Word(ui.Kind)
	}
	fmt.Printf("menu:%s\n", words)
	kind, command, err := open.Choose(details.Row, kind)
	if err != nil {
		return err
	}
	fmt.Printf("run: %s (%s) %s\n", kind, open.Word(kind), command)
	return open.Installed(kind, command)
}
