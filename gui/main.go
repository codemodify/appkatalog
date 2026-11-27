// Command appkatalog-gui is appkatalog's desktop UI (spec 6.1, 6.7): the
// same page as appkatalog-wui, in a desktop-web window (fat: Chromium
// through CEF, the owner's choice after M1), frameless, the page drawing
// its own title bar (Config.PageTitleBar); the page (the WUI's code, the
// owner's answer 11) served by desktop-web itself at https://appkatalog.invalid
// (EmbeddedContent.Files, goframework R338: no loopback server, no port),
// the daemon reached through the window's relay (R309); a tray icon (Open, Update all (N), Quit,
// the count drawn on it: goframework R308), notifications (updates available, installed, failed, a key
// changed, a version marked dangerous), start in the tray at login when
// the person said yes (asked at the first start).
//
//	appkatalog-gui                   # the window
//	appkatalog-gui --start-to-tray   # at login: the tray alone
//
// Build: go build -tags fat ./gui (desktop-web's fat renderer: CEF's
// runtime and fat-native's wrapper beside the program, see desktop-web's
// guide.md). Without the tag it says so and ends.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/layoutmove"
	"github.com/codemodify/appkatalog/internal/link"
	"github.com/codemodify/appkatalog/internal/open"
	"github.com/codemodify/appkatalog/internal/page"
	"github.com/codemodify/appkatalog/internal/pagesrv"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	desktopweb "goframework.io/desktop-web"
	disk "goframework.io/vfs-source-disk"
)

// Version is appkatalog-gui's version; a release sets it with -ldflags
// "-X main.Version=...".
var Version = "0.1.0"

// AppID is the window's application ID (the desktop's, the single
// instance's).
const AppID = "net.appkatalog.gui"

// appID is the edition's: AppID, a branded edition's AppID.<brand> (it
// installs beside appkatalog's: launching one never hands over to the
// other's running GUI, nor shares its window's memory).
func appID() string {
	if baked := brand.Baked(); baked != nil && baked.ID != "" {
		return AppID + "." + baked.ID
	}
	return AppID
}

func main() {
	selfupdate.HandoffUser("appkatalog-gui", Version)
	os.Exit(desktopweb.RunApp(os.Args, nil, run))
}

func run(args []string) int {
	startToTray := false
	for _, arg := range args[1:] {
		switch arg {
		case "--version":
			fmt.Println("appkatalog-gui", Version)
			return 0
		case "--start-to-tray":
			startToTray = true
		default:
			fmt.Fprintf(os.Stderr, "appkatalog-gui: unknown argument %q (appkatalog-gui [--start-to-tray])\n", arg)
			return 2
		}
	}
	if err := gui(startToTray); err != nil {
		fmt.Fprintln(os.Stderr, "appkatalog-gui:", err)
		return 1
	}
	return 0
}

func gui(startToTray bool) error {
	if err := desktopweb.ConfigureApp(desktopweb.BorderFrameless, true); err != nil {
		return err
	}
	places, err := disk.UserPlaces("appkatalog")
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()

	tell := &notices{}
	backend := &pagesrv.Backend{Name: "appkatalog-gui", Version: Version, Jobs: tell.jobs, Catalogue: tell.catalogue,
		Log: func(format string, v ...any) { fmt.Fprintf(os.Stderr, "appkatalog-gui: "+format+"\n", v...) }}
	backend.Start(ctx)
	tell.updateAll = func() {
		if katalog := backend.Katalog(); katalog != nil {
			if _, err := katalog.Update(ctx, akapi.UpdateRequest{All: true}); err != nil {
				backend.Log("Update all: %v", err)
			}
		}
	}
	// the page reaches the daemon through the window's relay (goframework
	// R309): its socket, no port and no WebSocket for it
	daemonSocket := filepath.Join(places.Runtime, akapi.SocketName)
	startup := &startupSetting{places: places}
	icon, err := trayIcon(places.Runtime)
	if err != nil {
		return err
	}

	frameless, closeToTray := true, true
	// the window's title (the taskbar's, alt-tab's): a branded edition's its
	// brand's name (spec 8.6), the page's title bar the same
	title := "App Katalog"
	if baked := brand.Baked(); baked != nil && baked.Name.In("en") != "" {
		title = baked.Name.In("en")
	}
	cfg := desktopweb.Config{
		// the first start's size (the owner, 2026-11-23: narrow, Toolbox-like);
		// then the size and place the person gave it, desktop-web's
		// RememberWindow (R397), held to the work area; a tray click shows
		// the window beside the tray icon or hides it (TrayToggleBeside, R396)
		Title: title, AppID: appID(), Width: 440, Height: 640,
		TrayClick: desktopweb.TrayToggleBeside, RememberWindow: true,
		// the page's least and largest size: resizes and a remembered size
		// held to them (R398)
		MinWidth: 320, MinHeight: 400, MaxWidth: 1366, MaxHeight: 768,
		Frameless: &frameless, PageTitleBar: true,
		Tray: true, StartToTray: startToTray, CloseToTray: &closeToTray, TrayIcon: icon,
		SingleInstance: true,
		// the page's own origin, served by the engine from Files (goframework
		// R338: no loopback server, no port another local user could reach)
		URL: Origin + "/",
		Permissions: desktopweb.Permissions{
			Origins:  []string{Origin},
			External: desktopweb.ExternalBrowser, // a description's link opens in the browser
			// the page's strict policy, as the WUI's server sends it (a meta
			// element: frame-ancestors has no say there)
			CSP: "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; object-src 'none'; base-uri 'none'; form-action 'self'",
		},
	}
	if cfg.DataFolder, err = dataFolder(); err != nil {
		return err
	}
	return desktopweb.RunEmbedded(cfg, desktopweb.EmbeddedContent{
		Files: newGUIFiles(page.Files, backend.Katalog),
		Setup: func(session desktopweb.EmbeddedSession) error {
			// Open and the start at login: bound calls from the page
			if err := session.Bind("open", func(ctx context.Context, id string) error { return openApp(ctx, backend.Katalog, id) }); err != nil {
				return err
			}
			if err := session.Bind("startup", func() startupState { return startup.state() }); err != nil {
				return err
			}
			if err := session.Bind("setStartup", func(on bool) (startupState, error) {
				if err := startup.change(on); err != nil {
					return startupState{}, err
				}
				return startup.state(), nil
			}); err != nil {
				return err
			}
			dial := func(ctx context.Context) (io.ReadWriteCloser, error) {
				var dialer net.Dialer
				connection, err := dialer.DialContext(ctx, "unix", daemonSocket)
				if err != nil {
					backend.Unreachable()
				}
				return connection, err
			}
			if err := session.Relay("daemon", dial); err != nil {
				return err
			}
			// an app's details in a window of their own (details.go)
			details := &detailsWindow{session: session, dial: dial, katalog: backend.Katalog}
			if err := session.Bind("openDetails", func(id, title string) error { return details.show(id, title) }); err != nil {
				return err
			}
			tell.start(session)
			return nil
		},
		OnSecondInstance: func([]string) {},
	})
}

// Origin is the GUI page's origin: desktop-web serves the page's files at
// it (WebView2, CEF; desktop-web://appkatalog.invalid on WebKit).
const Origin = "https://appkatalog.invalid"

// openApp starts an installed app's main command (the page's Open), from
// this process, never the daemon's.
func openApp(ctx context.Context, katalog func() akapi.Katalog, id string) error {
	daemon := katalog()
	if daemon == nil {
		return fmt.Errorf("appkatalogd cannot be reached")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	details, err := daemon.App(ctx, id)
	if err != nil {
		return err
	}
	if details.Active == "" || details.Command == "" {
		return fmt.Errorf("%s is not installed", id)
	}
	return openCommand(details.Command)
}

// openCommand starts an installed app's main command (Open), from this
// process, never the daemon's.
func openCommand(command string) error {
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	err = open.Command(layout, command)
	if err != nil { // an app installed for everyone: the system's shims
		if system := open.Command(link.SystemLayout(""), command); system == nil {
			return nil
		}
	}
	return err
}

// dataFolder is the window's desktop-web folder (its profile, its window
// state): the suite's one layout (the owner, 2026-11-26), ~/.data/
// appkatalog-gui, a branded edition's ~/.data/appkatalog-gui-<brand>.
// The plain edition's folder before, desktop-web's default for the page's
// origin (~/.data/desktop-web/appkatalog.invalid), moves there once,
// never over a folder there; a move that fails (a window of the old
// version still holding it) keeps the old folder for this start.
func dataFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	name := "appkatalog-gui"
	if baked := brand.Baked(); baked != nil && baked.ID != "" {
		name += "-" + baked.ID
		return filepath.Join(home, ".data", name), nil
	}
	folder := filepath.Join(home, ".data", name)
	old := filepath.Join(home, ".data", "desktop-web", strings.TrimPrefix(Origin, "https://"))
	moved, err := layoutmove.Folder(old, folder)
	switch {
	case moved:
		fmt.Fprintf(os.Stderr, "appkatalog-gui: moved to the suite's layout: %s -> %s\n", old, folder)
	case err != nil:
		fmt.Fprintf(os.Stderr, "appkatalog-gui: moving %s to %s: %v (kept where it is)\n", old, folder, err)
		return old, nil
	}
	return folder, nil
}
