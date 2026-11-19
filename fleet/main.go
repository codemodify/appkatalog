// Command appkatalog-fleet is a company's control server (spec 10):
// machines' system daemons enrol with a one-time code and keep one wss://
// connection, on which the fleet holds its signed policy (allowed,
// required and pinned apps, denied ones, users' installs, vouching,
// updates) and they report what is installed and what failed.
//
//	appkatalog-fleet serve --config fleet.json
//	appkatalog-fleet enrol new --group build-servers [--config fleet.json]
//	appkatalog-fleet machines [--group G] [--failing] [--json]
//	appkatalog-fleet machine ID
//	appkatalog-fleet policy sign --key policy.key policy.json > signed.json   # offline
//	appkatalog-fleet policy push signed.json
//
// fleet.json: listen ("127.0.0.1:50170"), hosts, tls {cert, key} (TLS is
// required: machines pin the fleet's certificate at enrolment), state (a
// folder), key (the policy key, public: <id>:ed25519:<key>), admin (the
// administration's Unix socket, by default state/admin.sock, the owner's
// only).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/fleetapi"
	fleetcore "github.com/codemodify/appkatalog/internal/fleet"
	"github.com/codemodify/appkatalog/internal/sign"
	app "goframework.io/app-as-service-w-plugins"
	appclient "goframework.io/app-plugin/client"
	config "goframework.io/config-json"
	source "goframework.io/config-source-file"
	logconfig "goframework.io/logging-config"
	httpserver "goframework.io/networking-http-server"
)

// Version is appkatalog-fleet's version.
var Version = "0.1.0"

// Config is fleet.json.
type Config struct {
	Listen string   `json:"listen,omitempty"`
	Hosts  []string `json:"hosts,omitempty"`
	TLS    struct {
		Cert string `json:"cert"`
		Key  string `json:"key"`
	} `json:"tls"`
	State string `json:"state"`
	Key   string `json:"key"`
	Admin string `json:"admin,omitempty"`
}

func load(file string) Config {
	settings := Config{Listen: "127.0.0.1:50170"}
	if file == "" {
		file = "fleet.json"
	}
	if _, err := config.Load(&settings, source.Open(file), source.Environment("APPKATALOG_FLEET")); err != nil {
		fail(err)
	}
	if settings.Admin == "" && settings.State != "" {
		settings.Admin = filepath.Join(settings.State, "admin.sock")
	}
	return settings
}

func main() {
	app.AnswerVersion("appkatalog-fleet", Version)
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
	}
	switch {
	case args[0] == "serve":
		serve(args[1:])
	case len(args) > 1 && args[0] == "enrol" && args[1] == "new":
		set := flag.NewFlagSet("enrol new", flag.ExitOnError)
		file := set.String("config", "", "fleet.json")
		var groups listFlag
		set.Var(&groups, "group", "a machine group, repeated")
		set.Parse(args[2:])
		code, err := admin(load(*file)).NewCode(context.Background(), fleetapi.CodeRequest{Groups: groups})
		check(err)
		fmt.Printf("code %s (good once, until %s)\non the machine (an administrator):\n  appkatalog --system fleet join https://<this fleet> --code %s --key %s\n", code.Code, code.Expires, code.Code, code.Key)
	case args[0] == "machines":
		set := flag.NewFlagSet("machines", flag.ExitOnError)
		file := set.String("config", "", "fleet.json")
		group := set.String("group", "", "a machine group")
		failing := set.Bool("failing", false, "only machines with failures")
		asJSON := set.Bool("json", false, "JSON")
		set.Parse(args[1:])
		list, err := admin(load(*file)).Machines(context.Background(), fleetapi.MachineFilter{Group: *group, Failing: *failing})
		check(err)
		if *asJSON {
			json.NewEncoder(os.Stdout).Encode(map[string]any{"machines": list})
			return
		}
		fmt.Printf("%-18s %-22s %-10s %-8s %-7s %s\n", "MACHINE", "GROUPS", "OS", "APPS", "SERIAL", "CONTACT")
		for _, each := range list {
			fmt.Printf("%-18s %-22s %-10s %-8d %-7d %s\n", each.ID, strings.Join(each.Groups, ","), each.Inventory.OS, len(each.Inventory.Apps), each.Inventory.Serial, each.Contact)
			for _, failure := range each.Failures {
				fmt.Printf("  failed %s %s (%s): %s\n", failure.App, failure.Version, failure.Phase, failure.Error)
			}
		}
	case args[0] == "machine" && len(args) >= 2:
		set := flag.NewFlagSet("machine", flag.ExitOnError)
		file := set.String("config", "", "fleet.json")
		set.Parse(args[2:])
		found, err := admin(load(*file)).Machine(context.Background(), args[1])
		check(err)
		data, _ := json.MarshalIndent(found, "", "  ")
		fmt.Println(string(data))
	case len(args) > 1 && args[0] == "policy" && args[1] == "sign":
		set := flag.NewFlagSet("policy sign", flag.ExitOnError)
		keyFile := set.String("key", "", "the policy key's secret file")
		set.Parse(args[2:])
		if set.NArg() != 1 || *keyFile == "" {
			usage()
		}
		key, err := sign.ReadSecretFile(*keyFile)
		check(err)
		body, err := os.ReadFile(set.Arg(0))
		check(err)
		signed, err := fleetcore.SignPolicy(body, key)
		check(err)
		fmt.Println(string(signed))
	case len(args) > 1 && args[0] == "policy" && args[1] == "push":
		set := flag.NewFlagSet("policy push", flag.ExitOnError)
		file := set.String("config", "", "fleet.json")
		set.Parse(args[2:])
		if set.NArg() != 1 {
			usage()
		}
		data, err := os.ReadFile(set.Arg(0))
		check(err)
		pushed, err := admin(load(*file)).Push(context.Background(), data)
		check(err)
		fmt.Printf("policy %d pushed to %d machines\n", pushed.Serial, pushed.Machines)
	default:
		usage()
	}
}

// listFlag is a repeated flag.
type listFlag []string

func (thisRef *listFlag) String() string         { return strings.Join(*thisRef, ",") }
func (thisRef *listFlag) Set(value string) error { *thisRef = append(*thisRef, value); return nil }

// admin is the running fleet's administration, on its Unix socket.
func admin(settings Config) fleetapi.Admin {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := appclient.Connect(ctx, appclient.Options{Address: "unix://" + filepath.ToSlash(settings.Admin), Name: "appkatalog-fleet", Version: Version})
	if err != nil {
		fail(fmt.Errorf("the fleet's administration at %s (is appkatalog-fleet serve running?): %w", settings.Admin, err))
	}
	return fleetapi.NewAdmin(connection)
}

func serve(args []string) {
	set := flag.NewFlagSet("serve", flag.ExitOnError)
	file := set.String("config", "", "fleet.json")
	set.Parse(args)
	settings := load(*file)
	var service *fleetcore.Fleet
	var machines, administration *app.Clients
	var web *httpserver.Server
	var listener net.Listener
	app.Run(app.App[Config]{
		Name: "appkatalog-fleet", Version: Version, Config: settings,
		Logging: logconfig.Config{Level: logconfig.Info},
		Start: func(ctx context.Context, a *app.Context[Config]) error {
			c := a.Config()
			if c.TLS.Cert == "" || c.TLS.Key == "" {
				return errors.New("tls.cert and tls.key: the machines pin the fleet's certificate at enrolment")
			}
			var err error
			service, err = fleetcore.New(ctx, fleetcore.Config{State: c.State, Key: c.Key, Log: a.Log.Infof})
			if err != nil {
				return err
			}
			machines = service.Clients()
			handler, err := service.Handler(c.Listen, c.Hosts, machines) // the machines' Handler made before Start
			if err != nil {
				return err
			}
			if err := machines.Start(ctx, app.Info{Name: a.Name, Version: a.Version}, a.LogPipe()); err != nil {
				return err
			}
			administration = app.NewClients(app.ClientsConfig{Listen: []string{"unix://" + filepath.ToSlash(c.Admin)}, LocalSockets: true},
				app.Implement[fleetapi.Admin](fleetcore.Admin{Fleet: service}, fleetapi.Version))
			if err := administration.Start(ctx, app.Info{Name: a.Name, Version: a.Version}, a.LogPipe()); err != nil {
				return err
			}
			if listener, err = net.Listen("tcp", c.Listen); err != nil {
				return err
			}
			web = &httpserver.Server{HTTP: &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}}
			a.Log.Infof("the fleet at https://%s/ (enrolment %s, machines %s), its administration at %s", listener.Addr(), fleetapi.EnrolPath, fleetapi.ClientsPath, c.Admin)
			return nil
		},
		Run: func(context.Context, *app.Context[Config]) error {
			err := web.HTTP.ServeTLS(listener, settings.TLS.Cert, settings.TLS.Key)
			if errors.Is(err, http.ErrServerClosed) {
				return nil
			}
			return err
		},
		Stop: func(ctx context.Context, a *app.Context[Config]) error {
			err := web.Shutdown(ctx)
			machines.Stop(ctx)
			administration.Stop(ctx)
			service.Close(ctx)
			return err
		},
	}, nil)
}

func check(err error) {
	if err != nil {
		fail(err)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `appkatalog-fleet serve --config fleet.json
appkatalog-fleet enrol new --group G [--config fleet.json]
appkatalog-fleet machines [--group G] [--failing] [--json] [--config fleet.json]
appkatalog-fleet machine ID [--config fleet.json]
appkatalog-fleet policy sign --key policy.key policy.json
appkatalog-fleet policy push signed.json [--config fleet.json]`)
	os.Exit(2)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appkatalog-fleet:", err)
	os.Exit(1)
}
