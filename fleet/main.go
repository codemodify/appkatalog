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
//	appkatalog-fleet policy sign --key policy.key --policy policy.json > signed.json   # offline
//	appkatalog-fleet policy push --policy signed.json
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
	"goframework.io/cliflags"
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

// The commands' flags (cliflags; the machine's ID a positional argument).
type (
	configFlags struct {
		Config string `flagName:"config" flagDescription:"fleet.json (default ./fleet.json)"`
	}
	enrolFlags struct {
		Config string `flagName:"config" flagDescription:"fleet.json (default ./fleet.json)"`
		Group  string `flagName:"group" flagRequired:"true" flagDescription:"The machine's groups, comma-separated"`
	}
	machinesFlags struct {
		Config  string `flagName:"config" flagDescription:"fleet.json (default ./fleet.json)"`
		Group   string `flagName:"group" flagDescription:"Only this group's machines"`
		Failing bool   `flagName:"failing" flagDescription:"Only machines with failures"`
		JSON    bool   `flagName:"json" flagDescription:"Write JSON"`
	}
	machineFlags struct {
		Config string `flagName:"config" flagDescription:"fleet.json (default ./fleet.json)"`
		ID     string `argName:"id" flagRequired:"true" flagDescription:"The machine's ID"`
	}
	signFlags struct {
		Key    string `flagName:"key" flagRequired:"true" flagDescription:"The policy key's secret file"`
		Policy string `flagName:"policy" flagRequired:"true" flagDescription:"The policy's JSON file"`
	}
	pushFlags struct {
		Config string `flagName:"config" flagDescription:"fleet.json (default ./fleet.json)"`
		Policy string `flagName:"policy" flagRequired:"true" flagDescription:"The signed policy file (policy sign's output)"`
	}
)

func main() {
	app.AnswerVersion("appkatalog-fleet", Version)
	err := cliflags.Execute(commands)
	if err == nil {
		return
	}
	var bad *cliflags.Error
	if errors.As(err, &bad) {
		fmt.Fprintln(os.Stderr, "appkatalog-fleet:", err)
		os.Exit(2)
	}
	fail(err)
}

func commands() (*cliflags.Command, error) {
	ctx := context.Background()
	root := &cliflags.Command{Name: "appkatalog-fleet", Description: "A company's control server: machines enrol, follow its signed policy and report", Version: Version}
	enrol := &cliflags.Command{Name: "enrol", Description: "Enrolment codes"}
	if err := enrol.AddCommand(&cliflags.Command{Name: "new", Description: "A one-time code for a machine to join with", Flags: enrolFlags{},
		Examples: []string{"appkatalog-fleet enrol new --group build-servers"},
		Handler: func(i *cliflags.Invocation) error {
			flags := i.Flags.(enrolFlags)
			var groups []string
			for _, group := range strings.Split(flags.Group, ",") {
				if group = strings.TrimSpace(group); group != "" {
					groups = append(groups, group)
				}
			}
			code, err := admin(load(flags.Config)).NewCode(ctx, fleetapi.CodeRequest{Groups: groups})
			if err != nil {
				return err
			}
			fmt.Printf("code %s (good once, until %s)\non the machine (an administrator):\n  appkatalog --system fleet join https://<this fleet> --code %s --key %s\n", code.Code, code.Expires, code.Code, code.Key)
			return nil
		}}); err != nil {
		return nil, err
	}
	policy := &cliflags.Command{Name: "policy", Description: "The fleet's signed policy"}
	if err := policy.AddCommand(
		&cliflags.Command{Name: "sign", Description: "Sign a policy with the policy key, offline; the signed policy is written to standard output", Flags: signFlags{},
			Examples: []string{"appkatalog-fleet policy sign --key policy.key --policy policy.json > signed.json"},
			Handler: func(i *cliflags.Invocation) error {
				flags := i.Flags.(signFlags)
				key, err := sign.ReadSecretFile(flags.Key)
				if err != nil {
					return err
				}
				body, err := os.ReadFile(flags.Policy)
				if err != nil {
					return err
				}
				signed, err := fleetcore.SignPolicy(body, key)
				if err != nil {
					return err
				}
				fmt.Println(string(signed))
				return nil
			}},
		&cliflags.Command{Name: "push", Description: "Give the running fleet a signed policy; its machines apply it in seconds", Flags: pushFlags{},
			Examples: []string{"appkatalog-fleet policy push --policy signed.json"},
			Handler: func(i *cliflags.Invocation) error {
				flags := i.Flags.(pushFlags)
				data, err := os.ReadFile(flags.Policy)
				if err != nil {
					return err
				}
				pushed, err := admin(load(flags.Config)).Push(ctx, data)
				if err != nil {
					return err
				}
				fmt.Printf("policy %d pushed to %d machines\n", pushed.Serial, pushed.Machines)
				return nil
			}},
	); err != nil {
		return nil, err
	}
	if err := root.AddCommand(
		&cliflags.Command{Name: "serve", Description: "Run the fleet", Flags: configFlags{},
			Examples: []string{"appkatalog-fleet serve --config fleet.json"},
			Handler:  func(i *cliflags.Invocation) error { serve(i.Flags.(configFlags).Config); return nil }},
		enrol,
		&cliflags.Command{Name: "machines", Description: "The enrolled machines, their inventory and failures", Flags: machinesFlags{},
			Examples: []string{"appkatalog-fleet machines --failing"},
			Handler: func(i *cliflags.Invocation) error {
				flags := i.Flags.(machinesFlags)
				list, err := admin(load(flags.Config)).Machines(ctx, fleetapi.MachineFilter{Group: flags.Group, Failing: flags.Failing})
				if err != nil {
					return err
				}
				if flags.JSON {
					return json.NewEncoder(os.Stdout).Encode(map[string]any{"machines": list})
				}
				fmt.Printf("%-18s %-22s %-10s %-8s %-7s %s\n", "MACHINE", "GROUPS", "OS", "APPS", "SERIAL", "CONTACT")
				for _, each := range list {
					fmt.Printf("%-18s %-22s %-10s %-8d %-7d %s\n", each.ID, strings.Join(each.Groups, ","), each.Inventory.OS, len(each.Inventory.Apps), each.Inventory.Serial, each.Contact)
					for _, failure := range each.Failures {
						fmt.Printf("  failed %s %s (%s): %s\n", failure.App, failure.Version, failure.Phase, failure.Error)
					}
				}
				return nil
			}},
		&cliflags.Command{Name: "machine", Description: "One machine, in full (JSON)", Flags: machineFlags{},
			Examples: []string{"appkatalog-fleet machine m-3f9a2c"},
			Handler: func(i *cliflags.Invocation) error {
				flags := i.Flags.(machineFlags)
				found, err := admin(load(flags.Config)).Machine(ctx, flags.ID)
				if err != nil {
					return err
				}
				data, _ := json.MarshalIndent(found, "", "  ")
				fmt.Println(string(data))
				return nil
			}},
		policy,
	); err != nil {
		return nil, err
	}
	return root, nil
}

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

func serve(file string) {
	settings := load(file)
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

func fail(err error) {
	fmt.Fprintln(os.Stderr, "appkatalog-fleet:", err)
	os.Exit(1)
}
