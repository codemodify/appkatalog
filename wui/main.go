// Command appkatalog-wui is appkatalog's web UI (spec 6.1): it serves the
// page (the same one appkatalog-gui shows in its window) on the loopback
// interface, 127.0.0.1:50140 by default, and passes the page's connection
// on to appkatalogd's pages socket; appkatalogd is started when it does
// not answer.
//
// Sign-in is on by default (spec 6.1): the page is for the person given
// its link, a launch link good once for ten minutes, which the browser
// exchanges for a session (HttpOnly, SameSite=Strict); the page holds no
// token. appkatalog-wui prints one at start when its output is a
// terminal, and
//
//	appkatalog-wui link   prints a new one
//	appkatalog-wui open   opens a new one in the default browser
//
// (the links are signed with the key in appkatalog-wui.key, in the user's
// runtime folder, which only the user may read). appkatalog-wui.json in
// the user's config folder for "appkatalog" configures it (Config); the
// environment's APPKATALOG_WUI_* override that.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/open"
	"github.com/codemodify/appkatalog/internal/page"
	"github.com/codemodify/appkatalog/internal/pagesrv"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	app "goframework.io/app-as-service"
	"goframework.io/app-spec/protocol/transport"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
	sysopen "goframework.io/system-open"
	all "goframework.io/system-process-all"
	spec "goframework.io/system-process-spec"
	disk "goframework.io/vfs-source-disk"
)

// Version is appkatalog-wui's version; a release sets it with -ldflags
// "-X main.Version=...".
var Version = "0.1.0"

// KeyFile holds the key the launch links are signed with, in the runtime
// folder.
const KeyFile = "appkatalog-wui.key"

// Config is appkatalog-wui.json.
type Config struct {
	// Listen is where the page is served: "127.0.0.1:50140" by default.
	Listen string `json:"listen,omitempty"`
	// Hosts are more names the page is reached by, beyond Listen's and,
	// on the loopback interface, localhost's.
	Hosts []string `json:"hosts,omitempty"`
	// SignIn is the launch link's sign-in: on by default.
	SignIn *bool `json:"signIn,omitempty"`
}

func (thisRef Config) signIn() bool { return thisRef.SignIn == nil || *thisRef.SignIn }

func main() {
	app.AnswerVersion("appkatalog-wui", Version)
	selfupdate.HandoffUser("appkatalog-wui", Version)
	places, err := disk.UserPlaces("appkatalog")
	if err != nil {
		fail(err)
	}
	settings := Config{Listen: "127.0.0.1:50140"}
	if _, err := config.Load(&settings,
		source.Open(filepath.Join(places.Config, "appkatalog-wui.json")),
		source.Environment("APPKATALOG_WUI"),
	); err != nil {
		fail(err)
	}
	if args := os.Args[1:]; len(args) == 1 && (args[0] == "link" || args[0] == "open") {
		if err := giveLink(args[0], places, settings); err != nil {
			fail(err)
		}
		return
	} else if len(args) > 0 {
		fail(fmt.Errorf("unknown arguments %q: appkatalog-wui [link | open]", strings.Join(args, " ")))
	}

	backendContext, stopBackend := context.WithCancel(context.Background())
	defer stopBackend()
	var listener net.Listener
	var web *httpserver.Server
	app.Run(app.App[Config]{
		Name:    "appkatalog-wui",
		Version: Version,
		Config:  settings,
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[Config]) error {
			settings := a.Config()
			key, err := launchKey(places)
			if err != nil {
				return err
			}
			socket, err := pagesrv.Socket()
			if err != nil {
				return err
			}
			backend := &pagesrv.Backend{Name: "appkatalog-wui", Version: Version, Log: a.Log.Warningf}
			backend.Start(backendContext)
			handler, err := pagesrv.New(pagesrv.Config{Page: page.Files, Listen: settings.Listen, Hosts: settings.Hosts,
				SignIn: settings.signIn(), Key: key, Cookie: "appkatalog-wui", Socket: socket, Katalog: backend.Katalog,
				Open: openCommand, Unreachable: backend.Unreachable, Log: a.Log.Warningf})
			if err != nil {
				return err
			}
			if listener, err = net.Listen("tcp", settings.Listen); err != nil {
				return err
			}
			web = &httpserver.Server{HTTP: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}}
			a.Log.Infof("serving the page at http://%s/", listener.Addr())
			// the link only where the person sees it: a terminal, never a log
			if info, err := os.Stdout.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
				link, err := handler.Link(pagesrv.PageAddress(listener.Addr().String()))
				if err != nil {
					return err
				}
				fmt.Printf("appkatalog-wui: open %s (good once, for ten minutes; appkatalog-wui link gives another)\n", link)
			} else {
				a.Log.Infof("for the page's link, run appkatalog-wui link (or appkatalog-wui open)")
			}
			return nil
		},
		Run: func(ctx context.Context, a *app.Context[Config]) error {
			return web.Serve(listener)
		},
		Stop: func(ctx context.Context, a *app.Context[Config]) error {
			stopBackend()
			return web.Shutdown(ctx)
		},
	})
}

// openCommand starts an installed app's main command (Open).
func openCommand(kind, command string) error { return open.Installed(kind, command) }

// launchKey is the key the links are signed with: appkatalog-wui.key's,
// made when missing, only the user may read it.
func launchKey(places disk.Places) ([]byte, error) {
	if err := disk.MkdirAll(places.Runtime, 0o700); err != nil {
		return nil, err
	}
	text, err := transport.TokenFile(filepath.Join(places.Runtime, KeyFile))
	if err != nil {
		return nil, err
	}
	return []byte(text), nil
}

// giveLink prints a new launch link ("link") or opens it in the default
// browser ("open") through a page in the runtime folder, so the link is
// never on a command line other users may read. With sign-in off, the
// page's plain address. "open" first starts the server, detached, when
// none answers at Listen (the suite's WUIs' standard, spec 2.3: what
// App Katalog's Run starts for a WUI).
func giveLink(how string, places disk.Places, settings Config) error {
	address := pagesrv.PageAddress(settings.Listen)
	if how == "open" {
		if err := serving(settings.Listen); err != nil {
			return err
		}
	}
	if !settings.signIn() {
		if how == "link" {
			fmt.Println(address)
			return nil
		}
		return sysopen.URI(address, "http")
	}
	key, err := launchKey(places)
	if err != nil {
		return err
	}
	link, err := httpserver.LaunchLink(key, address)
	if err != nil {
		return err
	}
	if how == "link" {
		fmt.Println(link)
		return nil
	}
	page, err := writeOpenPage(places.Runtime, link)
	if err != nil {
		return err
	}
	return sysopen.File(page)
}

// serving starts this program as the server, detached, when nothing
// answers at listen, and waits (10 s at most) until it does.
func serving(listen string) error {
	answers := func() bool {
		conn, err := net.DialTimeout("tcp", listen, time.Second)
		if err == nil {
			conn.Close()
		}
		return err == nil
	}
	if answers() {
		return nil
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if _, err := all.Start(spec.Definition{Program: self, Detached: true}); err != nil {
		return fmt.Errorf("starting appkatalog-wui: %w", err)
	}
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if answers() {
			return nil
		}
	}
	return fmt.Errorf("appkatalog-wui started, but nothing answers at %s", listen)
}

// writeOpenPage writes appkatalog-wui-open.html, only the user may read
// it, a page sending the browser on to link at once.
func writeOpenPage(folder, link string) (string, error) {
	page := filepath.Join(folder, "appkatalog-wui-open.html")
	escaped := strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(link)
	content := "<!doctype html><meta charset=utf-8><meta name=referrer content=no-referrer><meta http-equiv=refresh content=\"0;url=" + escaped + "\"><title>appkatalog</title><a href=\"" + escaped + "\">appkatalog</a>\n"
	os.Remove(page)
	file, err := os.OpenFile(page, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := file.WriteString(content); err != nil {
		file.Close()
		return "", err
	}
	return page, file.Close()
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appkatalog-wui:", err)
	os.Exit(1)
}
