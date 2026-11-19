// Command appkatalog-gui is appkatalog's desktop UI (spec 6.1, 6.7): the
// same page as appkatalog-wui, in a desktop-web window (fat: Chromium
// through CEF, the owner's choice after M1), frameless, the page drawing
// its own title bar (Config.PageTitleBar); the page's own loopback server
// on 127.0.0.1:0 for this window alone (the owner's answer 11: the WUI's
// code; desktop-web's bridge when goframework R309 lands), signed in by a
// one-time link the window opens; a tray icon (Open, Update all (N), Quit,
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
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/link"
	"github.com/codemodify/appkatalog/internal/open"
	"github.com/codemodify/appkatalog/internal/page"
	"github.com/codemodify/appkatalog/internal/pagesrv"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	desktopweb "goframework.io/desktop-web"
	httpserver "goframework.io/networking-http-server"
	disk "goframework.io/vfs-source-disk"
)

// Version is appkatalog-gui's version; a release sets it with -ldflags
// "-X main.Version=...".
var Version = "0.1.0"

// AppID is the window's application ID (the desktop's, the single
// instance's).
const AppID = "net.appkatalog.gui"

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
	// this window's own server: a port of its own, gone with the window
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	address := listener.Addr().String()
	_, port, _ := net.SplitHostPort(address)
	startup := &startupSetting{places: places}
	handler, err := pagesrv.New(pagesrv.Config{Page: page.Files, Listen: address, SignIn: true, Cookie: "appkatalog-gui-" + port,
		Katalog: backend.Katalog, Open: openCommand, Unreachable: backend.Unreachable, Log: backend.Log,
		Extra: func(mux *httpserver.Mux, origins httpserver.Middleware) {
			mux.HandleFunc("GET /gui/startup", startup.get)
			mux.Handle("POST /gui/startup", origins(http.HandlerFunc(startup.set)))
		}})
	if err != nil {
		return err
	}
	server := &httpserver.Server{HTTP: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}}
	go server.Serve(listener)
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
	}()
	origin := strings.TrimSuffix(pagesrv.PageAddress(address), "/")
	link, err := handler.Link(origin + "/")
	if err != nil {
		return err
	}
	icon, err := trayIcon(places.Runtime)
	if err != nil {
		return err
	}

	frameless, closeToTray := true, true
	cfg := desktopweb.Config{
		Title: "appkatalog", AppID: AppID, Width: 1200, Height: 700,
		Frameless: &frameless, PageTitleBar: true,
		Tray: true, StartToTray: startToTray, CloseToTray: &closeToTray, TrayIcon: icon,
		SingleInstance: true,
		Permissions: desktopweb.Permissions{
			Origins:     []string{origin},
			External:    desktopweb.ExternalBrowser, // a description's link opens in the browser
			CallOrigins: []string{origin},
		},
	}
	return desktopweb.RunEmbedded(cfg, desktopweb.EmbeddedContent{
		HTML: loading,
		Setup: func(session desktopweb.EmbeddedSession) error {
			if err := session.Relay("daemon", func(ctx context.Context) (io.ReadWriteCloser, error) {
				var dialer net.Dialer
				connection, err := dialer.DialContext(ctx, "unix", daemonSocket)
				if err != nil {
					backend.Unreachable()
				}
				return connection, err
			}); err != nil {
				return err
			}
			tell.start(session)
			session.Window().Navigate(link)
			return nil
		},
		OnSecondInstance: func([]string) {},
	})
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
		if system := open.Command(launch.Layout{Root: link.SystemRoot()}, command); system == nil {
			return nil
		}
	}
	return err
}

// loading is the window's first page, while it goes to the page's server.
const loading = `<!doctype html><meta charset="utf-8"><title>appkatalog</title>` +
	`<style>html,body{margin:0;height:100%;background:#eff0f1;color:#232629;font:14px sans-serif;display:grid;place-items:center}</style>` +
	`<p>Opening appkatalog…</p>`
