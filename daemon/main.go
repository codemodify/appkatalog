// Command appkatalogd is appkatalog's daemon (spec 4): it owns every piece
// of appkatalog's state in ~/.appkatalog (the registries and their
// verified copies, what is installed, the pinned publisher keys, the
// folder pins, the settings), refreshes the registries at start and every
// few hours, and runs the jobs (install, update, remove) that its clients
// ask for: the CLI now, the GUI, TUI and WUI later. Apps never run as its
// children: the shims start them.
//
// Its clients reach it over goframework's application protocol on a Unix
// socket (a named pipe on Windows) in the user's runtime folder, which
// only the user reaches (LocalSockets); the GUI's and the WUI's page
// servers pass their page's WebSocket on to a second one,
// appkatalogd-web.sock, an HTTP server on a Unix socket taking
// WebSockets (Clients.Handler, LocalHandler). It opens no TCP port.
//
//	appkatalogd             # serve
//	appkatalogd install     # start at every login, as the user's service (and now)
//	appkatalogd uninstall   # stop starting at login
//	appkatalogd --version
//
// A second appkatalogd for the same user says so and ends with 3
// (app-plugin's ensure.ExitAnother).
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/service"
	app "goframework.io/app-as-service-w-plugins"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-spec/protocol"
	"goframework.io/app-spec/protocol/transport"
	logconfig "goframework.io/logging-config"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// Version is appkatalogd's version; a release sets it with -ldflags
// "-X main.Version=...".
var Version = "0.1.0"

// Name is the application's name, which its runtime folder and lock are
// named after.
const Name = "appkatalog"

// Config is appkatalogd's configuration (the daemon's own; the user's
// settings are in ~/.appkatalog/state/settings.json).
type Config struct {
	// Listen are where clients connect: the Unix socket appkatalogd.sock
	// in the runtime folder by default.
	Listen []string `json:"listen,omitempty"`
}

func main() {
	app.AnswerVersion("appkatalogd", Version)
	if command(os.Args[1:]) { // install, uninstall
		return
	}
	places, err := disk.UserPlaces(Name)
	if err != nil {
		fail(err)
	}
	lock, err := disk.Single(context.Background(), Name)
	if errors.Is(err, vfs.ErrLocked) {
		fmt.Fprintln(os.Stderr, "appkatalogd: another appkatalogd runs for this user")
		os.Exit(ensure.ExitAnother)
	} else if err != nil {
		fail(err)
	}
	defer lock.Unlock()

	var clients *app.Clients
	var katalog *service.Service
	var pages *http.Server
	var cancelRefresh context.CancelFunc
	app.Run(app.App[Config]{
		Name:    "appkatalogd",
		Version: Version,
		Config:  Config{Listen: []string{SocketAddress(places.Runtime)}},
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[Config]) error {
			if err := disk.MkdirAll(places.Runtime, 0o700); err != nil {
				return err
			}
			katalog, err = service.New(service.Options{
				Jobs: func(state akapi.JobsState) {
					if clients != nil {
						if _, err := clients.SetState(akapi.JobsEvent, state); err != nil {
							a.Log.Errorf("telling the clients: %v", err)
						}
					}
				},
				Catalogue: func(state akapi.CatalogueState) {
					if clients != nil {
						if _, err := clients.SetState(akapi.CatalogueEvent, state); err != nil {
							a.Log.Errorf("telling the clients: %v", err)
						}
					}
				},
				Log: func(level, text string) {
					switch level {
					case "warning":
						a.Log.Warningf("%s", text)
					case "error":
						a.Log.Errorf("%s", text)
					default:
						a.Log.Infof("%s", text)
					}
				},
			})
			if err != nil {
				return err
			}
			clients = app.NewClients(app.ClientsConfig{
				Listen:       a.Config().Listen,
				LocalSockets: true,
				LocalHandler: true,
			}, app.Implement[akapi.Katalog](katalog, akapi.Version))
			clients.SetState(akapi.JobsEvent, akapi.JobsState{Jobs: []akapi.Job{}})
			clients.SetState(akapi.CatalogueEvent, katalog.CatalogueState())
			if err := clients.Start(ctx, app.Info{Name: a.Name, Version: a.Version}, a.LogPipe()); err != nil {
				return err
			}
			listener, err := pageListener(places.Runtime)
			if err != nil {
				return err
			}
			pages = &http.Server{Handler: clients.Handler(), ReadHeaderTimeout: 10 * time.Second}
			go func() {
				if err := pages.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
					a.Log.Errorf("the pages' socket: %v", err)
				}
			}()
			var refresh context.Context
			refresh, cancelRefresh = context.WithCancel(context.Background())
			go katalog.RefreshLoop(refresh)
			a.Log.Infof("serving appkatalog at %v, its folder %s", a.Config().Listen, katalog.Layout().Root)
			return nil
		},
		Stop: func(ctx context.Context, a *app.Context[Config]) error {
			if cancelRefresh != nil {
				cancelRefresh()
			}
			if pages != nil {
				pages.Shutdown(ctx)
			}
			clients.Stop(ctx)
			katalog.Close()
			return nil
		},
	}, nil)
}

// pageListener is the pages' socket, appkatalogd-web.sock in the runtime
// folder, made for the user only.
func pageListener(runtime string) (net.Listener, error) {
	address, err := protocol.ParseAddress("unix://" + filepath.ToSlash(filepath.Join(runtime, akapi.WebSocketName)))
	if err != nil {
		return nil, err
	}
	return transport.Listen(address)
}

// SocketAddress is the daemon's Unix socket in the runtime folder.
func SocketAddress(runtime string) string {
	return "unix://" + filepath.ToSlash(filepath.Join(runtime, akapi.SocketName))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appkatalogd:", err)
	os.Exit(1)
}
