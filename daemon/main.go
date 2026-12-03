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
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/desktop"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/layoutmove"
	"github.com/codemodify/appkatalog/internal/link"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	"github.com/codemodify/appkatalog/internal/service"
	app "goframework.io/app-as-service-w-plugins"
	"goframework.io/app-plugin/client/ensure"
	"goframework.io/app-spec/protocol"
	"goframework.io/app-spec/protocol/transport"
	logconfig "goframework.io/logging-config"
	"goframework.io/terminal/console"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// Version is appkatalogd's version; a release sets it with -ldflags
// "-X main.Version=...".
var Version = "0.1.0"

// DefaultRegistryURL and DefaultRegistryRoot are the plain edition's own
// registry (appkatalog.net's, spec 2.4), baked in by scripts/self-release.sh
// (-ldflags -X): added at the first start with its directory followed.
// Empty in a developer's build, and unused by a branded edition (its
// registries are its config's).
var DefaultRegistryURL, DefaultRegistryRoot string

// GUIRuntime is the runtime the edition's desktop UI needs on this
// platform, "<id>@<range>" ("appkatalog.net/cef@>=156.0.28"), baked in by
// scripts/self-release.sh where the GUI is fat and ships without CEF
// (spec 2.5): the daemon installs it as soon as a registry lists it.
// Empty: the GUI needs none (thin, or CEF beside it).
var GUIRuntime string

// Name is the application's name, which its runtime folder and lock are
// named after.
const Name = "appkatalog"

// Config is appkatalogd's configuration (the daemon's own; the user's
// settings are in ~/.data/appkatalog/state/settings.json).
type Config struct {
	// Listen are where clients connect: the Unix socket appkatalogd.sock
	// in the runtime folder by default.
	Listen []string `json:"listen,omitempty"`
}

// systemFlags reads --system, --root DIR and --socket PATH (spec 4.7:
// the machine's system daemon, run by an administrator or the system's
// service manager), and returns the other arguments.
func systemFlags(args []string) (system bool, root, socket string, rest []string) {
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--system":
			system = true
		case (arg == "--root" || arg == "--socket") && i+1 < len(args):
			if arg == "--root" {
				root = args[i+1]
			} else {
				socket = args[i+1]
			}
			i++
		default:
			rest = append(rest, arg)
		}
	}
	return
}

func main() {
	console.AttachParent() // Windows: no console window at logon, a prompt's when run from one
	app.AnswerVersion("appkatalogd", Version)
	system, root, socket, rest := systemFlags(os.Args[1:])
	if !system && command(rest) { // install, uninstall (the user's service)
		return
	}
	if len(rest) > 0 {
		fail(fmt.Errorf("unknown arguments %q: appkatalogd [--system [--root DIR] [--socket PATH]] | install | uninstall", rest))
	}
	// a user's folders; the system daemon has none (a service manager
	// starts it without a HOME)
	var places disk.Places
	if !system {
		var err error
		if places, err = disk.UserPlaces(Name); err != nil {
			fail(err)
		}
	}
	selfApp := selfupdate.App(brand.Baked())
	format.AllowOwnApp(selfApp) // its commands may be appkatalog's names
	layout, err := launch.UserLayout()
	if system {
		layout, err = link.SystemLayout(root), nil
		root = layout.Root
	}
	if err != nil {
		fail(err)
	}
	// the suite's one layout (2026-11-26): the state and the cache moved
	// once out of ~/.appkatalog, before anything reads them
	moved, err := layoutmove.Layout(layout)
	if err != nil {
		fail(err)
	}
	// a newer copy of the edition installed (spec 1.1): it runs instead
	selfupdate.Handoff(layout, selfApp, "appkatalogd", Version)
	options := service.Options{Version: Version, Brand: brand.Baked(), BrandLogo: brand.Logo() != nil, SelfApp: selfApp}
	if options.Brand == nil && DefaultRegistryURL != "" {
		options.Default = service.DefaultRegistry{URL: DefaultRegistryURL, Root: DefaultRegistryRoot}
	}
	if options.EditionNeeds, err = service.ParseNeeds(GUIRuntime); err != nil {
		fail(fmt.Errorf("main.GUIRuntime %q: %w", GUIRuntime, err))
	}
	var listen string
	if !system {
		listen = SocketAddress(places.Runtime)
	}
	var release func()
	if system {
		if socket != "" {
			listen = "unix://" + filepath.ToSlash(socket)
		} else {
			listen = link.SystemAddress()
		}
		options.System, options.Layout, options.PolicyFile = true, layout, filepath.Join(root, "policy.json")
		if desktopRoot := os.Getenv("APPKATALOG_SYSTEM_DESKTOP_ROOT"); desktopRoot != "" {
			// every user's desktop entries under another root (tests, an image)
			options.Desktop = desktop.ForSystemRoot(desktopRoot)
		}
		if err := os.MkdirAll(root, 0o755); err != nil {
			fail(err)
		}
		folder, err := disk.Open(root)
		if err != nil {
			fail(err)
		}
		held, err := folder.Lock(context.Background(), "appkatalogd.lock")
		if errors.Is(err, vfs.ErrLocked) {
			fmt.Fprintln(os.Stderr, "appkatalogd: another system appkatalogd runs on", root)
			os.Exit(ensure.ExitAnother)
		} else if err != nil {
			fail(err)
		}
		defer held.Unlock()
		release = func() { held.Unlock() }
	} else {
		// a user's daemon applies the machine's fleet rules (spec 4.7)
		options.MachineRules = service.MachineRules(filepath.Join(link.SystemRoot(), "policy.json"))
		// and lists, read-only, the apps installed for everyone
		options.SystemApps = service.SystemApps(filepath.Join(link.SystemLayout("").State(), service.EveryoneFile))
		lock, err := disk.Single(context.Background(), Name)
		if errors.Is(err, vfs.ErrLocked) {
			fmt.Fprintln(os.Stderr, "appkatalogd: another appkatalogd runs for this user")
			os.Exit(ensure.ExitAnother)
		} else if err != nil {
			fail(err)
		}
		defer lock.Unlock()
		release = func() { lock.Unlock() }
	}

	var clients *app.Clients
	var katalog *service.Service
	var pages *http.Server
	var cancelLoops context.CancelFunc
	remote := &remoteHost{}
	app.Run(app.App[Config]{
		Name:    "appkatalogd",
		Version: Version,
		Config:  Config{Listen: []string{listen}},
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[Config]) error {
			if !system {
				if err := disk.MkdirAll(places.Runtime, 0o700); err != nil {
					return err
				}
			}
			if system {
				if path := strings.TrimPrefix(listen, "unix://"); path != listen {
					os.MkdirAll(filepath.Dir(filepath.FromSlash(path)), 0o755)
				}
			}
			loops, cancel := context.WithCancel(context.Background())
			cancelLoops = cancel
			options.Jobs = func(state akapi.JobsState) {
				if clients != nil {
					if _, err := clients.SetState(akapi.JobsEvent, state); err != nil {
						a.Log.Errorf("telling the clients: %v", err)
					}
				}
				remote.setState(akapi.JobsEvent, state)
			}
			options.Catalogue = func(state akapi.CatalogueState) {
				if clients != nil {
					if _, err := clients.SetState(akapi.CatalogueEvent, state); err != nil {
						a.Log.Errorf("telling the clients: %v", err)
					}
				}
				remote.setState(akapi.CatalogueEvent, state)
			}
			options.Log = func(level, text string) {
				switch level {
				case "warning":
					a.Log.Warningf("%s", text)
				case "error":
					a.Log.Errorf("%s", text)
				default:
					a.Log.Infof("%s", text)
				}
			}
			options.RemoteChanged = func() { go remote.apply(loops) }
			var restarting sync.Once
			options.Restart = func() {
				restarting.Do(func() {
					// stopped as Stop does, then this process becomes the
					// newer copy's appkatalogd; were it gone, the service
					// manager restarts (exit 75)
					a.Log.Infof("appkatalog updated itself: restarting as the new version")
					cancel()
					stopping, done := context.WithTimeout(context.Background(), 20*time.Second)
					defer done()
					if pages != nil {
						pages.Shutdown(stopping)
					}
					remote.stop(stopping)
					clients.Stop(stopping)
					katalog.Close() // no job runs (restartIfNewer waited)
					release()
					selfupdate.Handoff(layout, selfApp, "appkatalogd", Version)
					os.Exit(ExitRestart)
				})
			}
			if len(moved) > 0 {
				a.Log.Infof("moved to the suite's layout: %s", strings.Join(moved, ", "))
			}
			katalog, err = service.New(options)
			if err != nil {
				return err
			}
			remote.katalog, remote.info, remote.log = katalog, app.Info{Name: a.Name, Version: a.Version}, a.Log.Warningf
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
			if !system { // the pages (the GUI's and the WUI's) are the user's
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
			}
			remote.apply(loops)
			go katalog.RefreshLoop(loops)
			go katalog.FleetLoop(loops)
			a.Log.Infof("serving appkatalog at %v, its folder %s", a.Config().Listen, katalog.Layout().Root)
			return nil
		},
		Stop: func(ctx context.Context, a *app.Context[Config]) error {
			if cancelLoops != nil {
				cancelLoops()
			}
			if pages != nil {
				pages.Shutdown(ctx)
			}
			remote.stop(ctx)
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

// ExitRestart is the daemon's exit code when it updated itself but could
// not become the new copy: the service manager starts it again.
const ExitRestart = 75

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appkatalogd:", err)
	os.Exit(1)
}
