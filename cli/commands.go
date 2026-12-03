package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	sizes "github.com/codemodify/appkatalog/internal/size"
	"goframework.io/cliflags"
)

type (
	noFlags     struct{}
	searchFlags struct {
		Words []string `argName:"words" flagDescription:"The words to look for"`
	}
	listFlags struct {
		Installed bool   `flagName:"installed" flagDescription:"Installed apps only"`
		Updates   bool   `flagName:"updates" flagDescription:"Apps with an update only"`
		Registry  string `flagName:"registry" flagDescription:"One registry's apps"`
	}
	infoFlags struct {
		App      string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Versions bool   `flagName:"versions" flagDescription:"Every version"`
	}
	installFlags struct {
		App          string `argName:"app" flagRequired:"true" flagDescription:"The app: <id>[@version|#channel]"`
		Use          bool   `flagName:"use" flagDescription:"Make it active even when it is not the newest installed"`
		Yes          bool   `flagName:"yes" flagDescription:"Ask nothing (the CLI asks nothing in this milestone; --defaults and --autostart say yes)"`
		AllowYanked  bool   `flagName:"allow-yanked" flagDescription:"Install a yanked version asked for explicitly (<app>@<version>)"`
		Defaults     bool   `flagName:"defaults" flagDescription:"Make it the default for its file types and URL schemes"`
		Autostart    bool   `flagName:"autostart" flagDescription:"Start it at login, as it asks"`
		TakeCommands bool   `flagName:"take-commands" flagDescription:"Let it take command names another app owns"`
	}
	updateFlags struct {
		Apps []string `argName:"apps" flagDescription:"The apps (default: --all)"`
		All  bool     `flagName:"all" flagDescription:"Every installed app"`
	}
	removeFlags struct {
		App  string `argName:"app" flagRequired:"true" flagDescription:"The app, or <app>@<version> for one version"`
		Data bool   `flagName:"data" flagDescription:"Also delete its data folders"`
		Yes  bool   `flagName:"yes" flagDescription:"Ask nothing"`
	}
	useFlags struct {
		App     string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Version string `argName:"version" flagRequired:"true" flagDescription:"The version"`
	}
	policyFlags struct {
		App     string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Policy  string `argName:"policy" flagRequired:"true" flagDescription:"notify, auto or hold"`
		Version string `argName:"version" flagDescription:"The version held at (hold; default the active one)"`
	}
	channelFlags struct {
		App     string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Channel string `argName:"channel" flagRequired:"true" flagDescription:"The channel"`
	}
	sourceFlags struct {
		App      string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Registry string `argName:"registry" flagRequired:"true" flagDescription:"The registry its updates follow"`
	}
	pinFlags struct {
		App     string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Version string `argName:"version" flagRequired:"true" flagDescription:"The version"`
		Dir     string `argName:"dir" flagDescription:"The folder (default: the current one)"`
	}
	unpinFlags struct {
		App string `argName:"app" flagRequired:"true" flagDescription:"The app"`
		Dir string `argName:"dir" flagDescription:"The folder (default: the current one)"`
	}
	runFlags struct {
		App  string   `argName:"app" flagRequired:"true" flagDescription:"The app, <app>@<version> for a version"`
		Args []string `argName:"args" flagDescription:"The app's arguments, after --"`
	}
	registryAddFlags struct {
		URL    string `argName:"url" flagRequired:"true" flagDescription:"The registry's URL (https:// or file://)"`
		Key    string `flagName:"key" flagDescription:"Its root key, <id>:ed25519:<key> (without: pinned at first use, with a warning)"`
		Follow bool   `flagName:"follow" flagDescription:"Also add the registries its directory lists, as it lists them"`
	}
	registryIDFlags struct {
		ID string `argName:"id" flagRequired:"true" flagDescription:"The registry"`
	}
	registryRefreshFlags struct {
		ID string `argName:"id" flagDescription:"The registry (default: every one)"`
	}
	registryMoveFlags struct {
		ID       string `argName:"id" flagRequired:"true" flagDescription:"The registry"`
		Position string `argName:"position" flagRequired:"true" flagDescription:"Its new position, from 0"`
	}
	trustAcceptFlags struct {
		Publisher string `argName:"publisher" flagRequired:"true" flagDescription:"The publisher"`
		Key       string `argName:"key" flagRequired:"true" flagDescription:"The key: its ID (a key change), or <id>:ed25519:<key>"`
	}
	trustForgetFlags struct {
		Publisher string `argName:"publisher" flagRequired:"true" flagDescription:"The publisher"`
	}
	jobsFlags struct {
		Follow bool `flagName:"follow" flagDescription:"Follow the jobs until they end"`
	}
	cancelFlags struct {
		Job string `argName:"job" flagRequired:"true" flagDescription:"The job"`
	}
	uninstallFlags struct {
		Data bool `flagName:"data" flagDescription:"Also delete the apps' data (their settings and files: a vault, mail); kept by default"`
	}
	setupFlags struct {
		NoPath    bool `flagName:"no-path" flagDescription:"Do not put ~/.appkatalog/bin on PATH"`
		NoService bool `flagName:"no-service" flagDescription:"Do not install appkatalogd as the user's service"`
	}
)

// commands are the commands' flags, by path.
var commands = map[string]any{
	"search":           &searchFlags{},
	"list":             &listFlags{},
	"info":             &infoFlags{},
	"install":          &installFlags{},
	"update":           &updateFlags{},
	"remove":           &removeFlags{},
	"use":              &useFlags{},
	"policy":           &policyFlags{},
	"channel":          &channelFlags{},
	"source":           &sourceFlags{},
	"pin":              &pinFlags{},
	"unpin":            &unpinFlags{},
	"pins":             &noFlags{},
	"run":              &runFlags{},
	"registry list":    &registryListFlags{},
	"self":             &noFlags{},
	"self update":      &noFlags{},
	"registry add":     &registryAddFlags{},
	"registry remove":  &registryIDFlags{},
	"registry enable":  &registryIDFlags{},
	"registry disable": &registryIDFlags{},
	"registry move":    &registryMoveFlags{},
	"registry refresh": &registryRefreshFlags{},
	"registry info":    &registryIDFlags{},
	"trust list":       &noFlags{},
	"trust accept":     &trustAcceptFlags{},
	"trust forget":     &trustForgetFlags{},
	"jobs":             &jobsFlags{},
	"cancel":           &cancelFlags{},
	"cache status":     &noFlags{},
	"cache clear":      &noFlags{},
	"doctor":           &noFlags{},
	"setup":            &setupFlags{},
	"uninstall":        &uninstallFlags{},
	"daemon status":    &noFlags{},
	"daemon start":     &noFlags{},
	"daemon stop":      &noFlags{},
	"daemon install":   &noFlags{},
	"daemon uninstall": &noFlags{},
	"remote status":    &noFlags{},
	"remote enable":    &remoteEnableFlags{},
	"remote disable":   &noFlags{},
	"remote token":     &remoteTokenFlags{},
	"remote revoke":    &remoteRevokeFlags{},
	"fleet status":     &noFlags{},
	"fleet join":       &fleetJoinFlags{},
	"fleet leave":      &noFlags{},
}

type remoteEnableFlags struct {
	Listen string `flagName:"listen" flagRequired:"true" flagDescription:"host:port, 0.0.0.0:7443"`
	Cert   string `flagName:"cert" flagDescription:"a certificate file (PEM; default one the daemon makes)"`
	Key    string `flagName:"key" flagDescription:"its key file"`
}

type remoteTokenFlags struct {
	Name string `argName:"name" flagRequired:"true" flagDescription:"the remote client's name"`
	Role string `flagName:"role" flagDefault:"view" flagDescription:"view (reads) or manage (also installs, updates, removes)"`
}

type remoteRevokeFlags struct {
	Name string `argName:"name" flagRequired:"true" flagDescription:"the remote client's name"`
}

type registryListFlags struct {
	All bool `flagName:"all" flagDescription:"also App Katalog's own registry, built in (its directory)"`
}

type fleetJoinFlags struct {
	URL  string `argName:"url" flagRequired:"true" flagDescription:"the fleet's address, https://"`
	Code string `flagName:"code" flagRequired:"true" flagDescription:"the one-time code (appkatalog-fleet enrol new)"`
	Key  string `flagName:"key" flagRequired:"true" flagDescription:"the fleet's policy key, <id>:ed25519:<key>"`
}

func leaf(name, description string, handler func(*cliflags.Invocation) error, examples ...string) *cliflags.Command {
	return &cliflags.Command{Name: name, Description: description, Flags: commands[name], Handler: handler, Examples: examples}
}

func sub(parent, name, description string, handler func(*cliflags.Invocation) error) *cliflags.Command {
	return &cliflags.Command{Name: name, Description: description, Flags: commands[parent+" "+name], Handler: handler}
}

func newCLI() (*cliflags.Command, error) {
	root := &cliflags.Command{Name: program, Description: "Find, install, update and switch versions of apps from signed registries",
		Flags: &Globals{}, Examples: []string{
			program + " install commander",
			program + " install codemodify.net/commander@2026.11.01 --use",
			program + " list --updates --json",
			program + " use commander 2026.10.20",
			program + " pin commander 2026.11.01 ~/site",
			program + " registry add https://apps.acme.example/registry/ --key a9c3e7f01b22d846:ed25519:...",
		}}
	registry := &cliflags.Command{Name: "registry", Description: "The registries"}
	if err := registry.AddCommand(
		sub("registry", "list", "List the registries", registryList),
		sub("registry", "add", "Add a registry: <url> [--key <id>:ed25519:<key>]", registryAdd),
		sub("registry", "remove", "Remove a registry (installed apps stay)", registryRemove),
		sub("registry", "enable", "Turn a registry on", registryEnable(true)),
		sub("registry", "disable", "Turn a registry off", registryEnable(false)),
		sub("registry", "move", "Move a registry: <id> <position>", registryMove),
		sub("registry", "refresh", "Read the registries again ([<id>])", registryRefresh),
		sub("registry", "info", "A registry's details", registryInfo),
	); err != nil {
		return nil, err
	}
	trust := &cliflags.Command{Name: "trust", Description: "The pinned publisher keys"}
	if err := trust.AddCommand(
		sub("trust", "list", "List the pinned keys", trustList),
		sub("trust", "accept", "Accept a key: <publisher> <key id> (a key change) or <publisher> <id>:ed25519:<key>", trustAccept),
		sub("trust", "forget", "Forget a publisher's keys", trustForget),
	); err != nil {
		return nil, err
	}
	cache := &cliflags.Command{Name: "cache", Description: "The download and picture cache"}
	if err := cache.AddCommand(sub("cache", "status", "The sizes", cacheStatus), sub("cache", "clear", "Empty the cache", cacheClear)); err != nil {
		return nil, err
	}
	daemon := &cliflags.Command{Name: "daemon", Description: "The daemon, appkatalogd"}
	if err := daemon.AddCommand(
		sub("daemon", "status", "Whether it answers", daemonStatus),
		sub("daemon", "start", "Start it (the user's service, else the program)", daemonStart),
		sub("daemon", "stop", "Stop the user's service", daemonStop),
		sub("daemon", "install", "Start it at every login (the user's service)", daemonService("install")),
		sub("daemon", "uninstall", "Stop starting it at login", daemonService("uninstall")),
	); err != nil {
		return nil, err
	}
	remote := &cliflags.Command{Name: "remote", Description: "Remote access to this daemon (off by default: TLS, a token per client)"}
	if err := remote.AddCommand(
		sub("remote", "status", "Whether it is on, its address, the certificate's fingerprint, the tokens", remoteStatus),
		sub("remote", "enable", "Turn it on: --listen host:port [--cert F --key F]", remoteEnable),
		sub("remote", "disable", "Turn it off", remoteDisable),
		sub("remote", "token", "A remote client's token, shown once: <name> --role view|manage", remoteToken),
		sub("remote", "revoke", "Forget a remote client's token: <name>", remoteRevoke),
	); err != nil {
		return nil, err
	}
	fleet := &cliflags.Command{Name: "fleet", Description: "The machine's fleet (the system daemon: --system)"}
	if err := fleet.AddCommand(
		sub("fleet", "status", "The fleet: enrolled, its rules, the last contact", fleetStatus),
		sub("fleet", "join", "Enrol the machine: <url> --code CODE --key KEY (an administrator, with --system)", fleetJoin),
		sub("fleet", "leave", "Leave the fleet (what is installed stays)", fleetLeave),
	); err != nil {
		return nil, err
	}
	if err := root.AddGroup("Apps",
		leaf("search", "Search the catalogue: <words>", search),
		leaf("list", "The catalogue as a table", list),
		leaf("info", "An app's details: <app>", info),
		leaf("install", "Install: <app>[@version|#channel]", install, program+" install codemodify.net/commander#beta"),
		leaf("update", "Update: [<app>...] [--all]", update),
		leaf("remove", "Remove an app or a version: <app>[@version] [--data]", remove),
		leaf("use", "Make a version active: <app> <version>", use),
		leaf("policy", "Updates: <app> notify|auto|hold [<version>]", policy),
		leaf("channel", "Subscribe to a channel: <app> <channel>", channel),
		leaf("source", "The registry updates follow: <app> <registry>", source),
		leaf("run", "Run an app's main command: <app>[@version] [-- args]", runApp, program+" run commander -- --help"),
	); err != nil {
		return nil, err
	}
	if err := root.AddGroup("Folder pins",
		leaf("pin", "Pin a version in a folder (default: the current one)", pin),
		leaf("unpin", "Unpin a version in a folder (default: the current one)", unpin),
		leaf("pins", "The folder pins", pins),
	); err != nil {
		return nil, err
	}
	self := &cliflags.Command{Name: "self", Description: "App Katalog itself: its version, its update, the runtimes", Flags: commands["self"], Handler: selfShow}
	if err := self.AddCommand(sub("self", "update", "Update App Katalog now when a newer version is out", selfUpdate)); err != nil {
		return nil, err
	}
	if err := root.AddGroup("Setup and state",
		self, registry, trust,
		leaf("jobs", "The jobs [--follow]", jobsCommand),
		leaf("cancel", "Cancel a job: <job>", cancel),
		cache,
		leaf("doctor", "Check PATH, the daemon, the registries", doctor),
		leaf("setup", "First-run setup: ~/.appkatalog, the shim, PATH, the service, appk", setup),
		leaf("uninstall", "Take App Katalog away for this user: every app, the service, PATH, its folders; the apps' data kept [--data]", uninstall),
		daemon,
		remote, fleet,
	); err != nil {
		return nil, err
	}
	return root, nil
}

func table(w io.Writer, header []string, rows [][]string) {
	tab := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tab, strings.Join(header, "\t"))
	for _, row := range rows {
		fmt.Fprintln(tab, strings.Join(row, "\t"))
	}
	tab.Flush()
}

func orDash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

func search(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*searchFlags)
	return showRows(akapi.Filter{Words: strings.Join(flags.Words, " ")})
}

func list(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*listFlags)
	return showRows(akapi.Filter{Installed: flags.Installed, Updates: flags.Updates, Registry: flags.Registry})
}

func showRows(filter akapi.Filter) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	rows, err := api.Catalogue(current.ctx, filter)
	if err != nil {
		return err
	}
	return out(map[string]any{"apps": rows}, func(w io.Writer) {
		var lines [][]string
		for _, row := range rows {
			installed := "not installed"
			if row.Active != "" {
				installed = row.Active
				if row.Update {
					installed += " (update)"
				}
				if slices.Contains(row.Marks, "system") {
					installed += " (for everyone)"
				}
			}
			title := row.Title
			if row.Runtime {
				title += " (runtime"
				if len(row.NeededBy) > 0 {
					title += ", needed by " + strings.Join(row.NeededBy, ", ")
				}
				title += ")"
			}
			lines = append(lines, []string{row.ID, orDash(row.Latest), installed, strings.Join(append(row.Registries, row.Marks...), " "), title})
		}
		table(w, []string{"APP", "LATEST", "INSTALLED", "REGISTRIES", "TITLE"}, lines)
	})
}

func info(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*infoFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	api, _ := katalog()
	details, err := api.App(current.ctx, arg.ID)
	if err != nil {
		return err
	}
	return out(details, func(w io.Writer) {
		fmt.Fprintf(w, "%s\n  %s\n  %s\n", details.ID, details.Title, details.Summary)
		fmt.Fprintf(w, "publisher  %s (key %s)\n", details.Publisher, details.Key)
		if trust := details.Trust; trust.Level != "" || len(trust.Places) > 0 {
			fmt.Fprintf(w, "level      %s\n", levelText(trust))
			for _, place := range trust.Places {
				fmt.Fprintf(w, "  also at  %s  %s\n", place.Place, placeText(place))
			}
		}
		fmt.Fprintf(w, "latest     %s  installed %s  active %s\n", orDash(details.Latest), orDash(strings.Join(details.Installed, ", ")), orDash(details.Active))
		fmt.Fprintf(w, "channel    %s  policy %s  registries %s\n", orDash(details.Channel), orDash(details.Policy), strings.Join(details.Registries, ", "))
		if len(details.Marks) > 0 {
			fmt.Fprintf(w, "marks      %s\n", strings.Join(details.Marks, ", "))
		}
		if details.Runtime {
			fmt.Fprintf(w, "runtime    needed by %s\n", orDash(strings.Join(details.NeededBy, ", ")))
		}
		if len(details.Requires) > 0 {
			fmt.Fprintf(w, "needs      %s (installed with it)\n", strings.Join(details.Requires, ", "))
		}
		if details.License != "" {
			fmt.Fprintf(w, "license    %s\n", strings.TrimSpace(details.License+" "+details.LicenseURL))
		}
		for _, pin := range details.Pins {
			fmt.Fprintf(w, "pinned     %s in %s\n", pin.Version, pin.Dir)
		}
		if flags.Versions {
			var rows [][]string
			for _, version := range details.Versions {
				marks := version.State
				if version.Yanked {
					marks += " yanked"
				}
				if version.Revoked != "" {
					marks += " revoked: " + version.Revoked
				}
				if version.Approved {
					marks += " approved"
				}
				if !version.Runs {
					marks += " (not for this system)"
				}
				rows = append(rows, []string{version.Version, strconv.FormatInt(version.Seq, 10), strings.Join(version.Channels, ","), version.Published, marks})
			}
			table(w, []string{"VERSION", "SEQ", "CHANNELS", "PUBLISHED", "STATE"}, rows)
		}
	})
}

func install(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*installFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	if flags.AllowYanked && arg.Version == "" {
		return usage("--allow-yanked takes an explicit version: %s install %s@<version> --allow-yanked", program, arg.ID)
	}
	api, _ := katalog()
	job, err := api.Install(current.ctx, akapi.InstallRequest{ID: arg.ID, Version: arg.Version, Channel: arg.Channel, Use: flags.Use,
		AllowYanked: flags.AllowYanked, Defaults: flags.Defaults, Handlers: flags.Defaults, Autostart: flags.Autostart, TakeCommands: flags.TakeCommands})
	if err != nil {
		return err
	}
	return follow([]akapi.Job{job})
}

func update(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*updateFlags)
	request := akapi.UpdateRequest{All: flags.All}
	for _, name := range flags.Apps {
		arg, err := parseApp(name, true)
		if err != nil {
			return err
		}
		request.IDs = append(request.IDs, arg.ID)
	}
	if len(request.IDs) == 0 {
		request.All = true
	}
	api, err := katalog()
	if err != nil {
		return err
	}
	jobs, err := api.Update(current.ctx, request)
	if err != nil {
		return err
	}
	if len(jobs) == 0 {
		out(map[string]any{"jobs": jobs}, func(w io.Writer) { fmt.Fprintln(w, "No updates.") })
		return exit(3, "")
	}
	return follow(jobs)
}

func remove(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*removeFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	api, _ := katalog()
	job, err := api.Remove(current.ctx, akapi.RemoveRequest{ID: arg.ID, Version: arg.Version, Data: flags.Data})
	if err != nil {
		return err
	}
	return follow([]akapi.Job{job})
}

func use(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*useFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	if flags.Version == "" {
		return usage("use <app> <version>")
	}
	api, _ := katalog()
	result, err := api.SetActive(current.ctx, akapi.SetActiveRequest{ID: arg.ID, Version: flags.Version})
	if err != nil {
		return err
	}
	return out(result, func(w io.Writer) {
		fmt.Fprintf(w, "%s: %s is active.\n", arg.ID, flags.Version)
		if result.Held {
			fmt.Fprintf(w, "Updates are held at %s until you change it: %s policy %s notify\n", flags.Version, program, arg.ID)
		}
	})
}

func policy(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*policyFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	api, _ := katalog()
	row, err := api.SetPolicy(current.ctx, akapi.PolicyRequest{ID: arg.ID, Policy: flags.Policy, Hold: flags.Version})
	if err != nil {
		return err
	}
	return out(row, func(w io.Writer) { fmt.Fprintf(w, "%s: %s %s\n", row.ID, row.Policy, row.Hold) })
}

func channel(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*channelFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	api, _ := katalog()
	row, err := api.SetChannel(current.ctx, akapi.ChannelRequest{ID: arg.ID, Channel: flags.Channel})
	if err != nil {
		return err
	}
	return out(row, func(w io.Writer) {
		fmt.Fprintf(w, "%s: channel %s, latest %s\n", row.ID, row.Channel, orDash(row.Latest))
	})
}

func source(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*sourceFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	api, _ := katalog()
	row, err := api.SetSource(current.ctx, akapi.SourceRequest{ID: arg.ID, Registry: flags.Registry})
	if err != nil {
		return err
	}
	return out(row, func(w io.Writer) { fmt.Fprintf(w, "%s: updates follow %s\n", row.ID, row.Source) })
}

func folder(dir string) (string, error) {
	if dir == "" {
		return os.Getwd()
	}
	return filepath.Abs(dir)
}

func pin(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*pinFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	if flags.Version == "" {
		return usage("pin <app> <version> [<dir>]")
	}
	dir, err := folder(flags.Dir)
	if err != nil {
		return err
	}
	api, _ := katalog()
	pinned, err := api.Pin(current.ctx, akapi.PinRequest{Dir: dir, App: arg.ID, Version: flags.Version})
	if err != nil {
		return err
	}
	return out(pinned, func(w io.Writer) {
		fmt.Fprintf(w, "%s %s is pinned in %s\n", pinned.App, pinned.Version, pinned.Dir)
		if !pinned.Installed {
			fmt.Fprintf(w, "It is not installed: commands started there fail until it is (%s install %s@%s)\n", program, pinned.App, pinned.Version)
		}
	})
}

func unpin(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*unpinFlags)
	arg, err := parseApp(flags.App, true)
	if err != nil {
		return err
	}
	dir, err := folder(flags.Dir)
	if err != nil {
		return err
	}
	api, _ := katalog()
	left, err := api.Unpin(current.ctx, akapi.UnpinRequest{Dir: dir, App: arg.ID})
	if err != nil {
		return err
	}
	return out(map[string]any{"pins": left}, func(w io.Writer) { fmt.Fprintf(w, "%s is not pinned in %s any more\n", arg.ID, dir) })
}

func pins(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	all, err := api.Pins(current.ctx)
	if err != nil {
		return err
	}
	return out(map[string]any{"pins": all}, func(w io.Writer) {
		var rows [][]string
		for _, each := range all {
			installed := "installed"
			if !each.Installed {
				installed = "NOT INSTALLED"
			}
			rows = append(rows, []string{each.App, each.Version, installed, each.Dir})
		}
		table(w, []string{"APP", "VERSION", "", "FOLDER"}, rows)
	})
}

func registryList(inv *cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	registries, err := api.Registries(current.ctx)
	if err != nil {
		return err
	}
	return showRegistriesAll(registries, inv.Flags.(*registryListFlags).All)
}

func showRegistries(registries []akapi.Registry) error { return showRegistriesAll(registries, false) }

// showRegistriesAll lists the registries: App Katalog's own, built in (its
// directory, appkatalog.net: the platform, not a publisher; the owner,
// 2026-12-03), only with all, marked "built in".
func showRegistriesAll(registries []akapi.Registry, all bool) error {
	builtIn := map[string]bool{}
	shown := []akapi.Registry{}
	for _, each := range registries {
		if each.BuiltIn {
			builtIn[each.ID] = true
		}
		if all || !each.BuiltIn {
			shown = append(shown, each)
		}
	}
	return out(map[string]any{"registries": shown}, func(w io.Writer) {
		var rows [][]string
		for i, each := range shown {
			state := "on"
			if !each.Enabled {
				state = "off"
			}
			from := ""
			switch {
			case each.BuiltIn:
				from = "built in"
			case each.Via != "" && builtIn[each.Via]:
				from = "listed by App Katalog's directory"
			case each.Via != "":
				from = "listed by " + each.Via
			case each.Follow:
				from = "a directory, followed"
			}
			rows = append(rows, []string{strconv.Itoa(i), each.ID, state, strconv.Itoa(each.Apps), each.URL, from, each.Problem})
		}
		table(w, []string{"#", "ID", "", "APPS", "URL", "FROM", "PROBLEM"}, rows)
	})
}

func registryAdd(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*registryAddFlags)
	if flags.URL == "" {
		return usage("registry add <url> [--key <id>:ed25519:<key>]")
	}
	api, err := katalog()
	if err != nil {
		return err
	}
	added, err := api.AddRegistry(current.ctx, akapi.AddRegistryRequest{URL: flags.URL, Key: flags.Key, Follow: flags.Follow})
	if err != nil {
		return err
	}
	return out(added, func(w io.Writer) {
		fmt.Fprintf(w, "Added %s (%s): %d apps.\n", added.ID, added.URL, added.Apps)
		if added.FirstUse {
			fmt.Fprintf(w, "WARNING: no key was given; its root key %s was pinned as it is now (trust on first use). Check it with the registry's operator.\n", added.Root)
		}
	})
}

func registryRemove(inv *cliflags.Invocation) error {
	return registryCall(func(api akapi.Katalog, id string) ([]akapi.Registry, error) {
		return api.RemoveRegistry(current.ctx, id)
	}, inv)
}

func registryEnable(on bool) func(*cliflags.Invocation) error {
	return func(inv *cliflags.Invocation) error {
		return registryCall(func(api akapi.Katalog, id string) ([]akapi.Registry, error) {
			return api.EnableRegistry(current.ctx, akapi.EnableRequest{ID: id, Enabled: on})
		}, inv)
	}
}

// registryRefresh reads the registries again; a registry not refreshed
// ends it with 1, after the table.
func registryRefresh(inv *cliflags.Invocation) error {
	err := registryCall(func(api akapi.Katalog, id string) ([]akapi.Registry, error) {
		registries, err := api.Refresh(current.ctx, id)
		if err != nil {
			return nil, err
		}
		var problems []string
		for _, each := range registries {
			if strings.HasPrefix(each.Problem, "not refreshed") {
				problems = append(problems, each.ID+": "+each.Problem)
			}
		}
		if len(problems) > 0 {
			showRegistries(registries)
			return nil, exit(1, "%s", strings.Join(problems, "\n"))
		}
		return registries, nil
	}, inv)
	return err
}

// registryID is a registry command's <id>; empty for refresh without one.
func registryID(inv *cliflags.Invocation) string {
	if flags, ok := inv.Flags.(*registryRefreshFlags); ok {
		return flags.ID
	}
	return inv.Flags.(*registryIDFlags).ID
}

func registryCall(call func(akapi.Katalog, string) ([]akapi.Registry, error), inv *cliflags.Invocation) error {
	id := registryID(inv)
	api, err := katalog()
	if err != nil {
		return err
	}
	registries, err := call(api, id)
	if err != nil {
		return err
	}
	return showRegistries(registries)
}

func registryMove(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*registryMoveFlags)
	position, err := strconv.Atoi(flags.Position)
	if err != nil {
		return usage("registry move <id> <position>: the position is a number")
	}
	api, err := katalog()
	if err != nil {
		return err
	}
	registries, err := api.MoveRegistry(current.ctx, akapi.MoveRequest{ID: flags.ID, Position: position})
	if err != nil {
		return err
	}
	return showRegistries(registries)
}

func registryInfo(inv *cliflags.Invocation) error {
	id := inv.Flags.(*registryIDFlags).ID
	api, err := katalog()
	if err != nil {
		return err
	}
	registries, err := api.Registries(current.ctx)
	if err != nil {
		return err
	}
	for _, each := range registries {
		if each.ID == id {
			return out(each, func(w io.Writer) {
				fmt.Fprintf(w, "%s  %s\nurl        %s\nroot key   %s\nserial     %d\nrefreshed  %s\nexpires    %s\napps       %d\n",
					each.ID, each.Name, each.URL, each.Root, each.Serial, each.Refreshed, each.Expires, each.Apps)
				if each.FirstUse {
					fmt.Fprintln(w, "the root key was pinned at first use")
				}
				if each.Problem != "" {
					fmt.Fprintf(w, "problem    %s\n", each.Problem)
				}
			})
		}
	}
	return exit(1, "no registry %s", id)
}

func trustList(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	publishers, err := api.Trust(current.ctx)
	if err != nil {
		return err
	}
	return out(map[string]any{"publishers": publishers}, func(w io.Writer) {
		var rows [][]string
		for _, publisher := range publishers {
			for _, key := range publisher.Keys {
				state := "valid"
				if key.Retired != "" {
					state = "retired " + key.Retired
				}
				if key.Revoked != "" {
					state = "revoked since " + key.Revoked
				}
				if publisher.Vouched != "" {
					state += " (vouched by " + publisher.Vouched + ")"
				}
				rows = append(rows, []string{publisher.ID, key.ID, state, orDash(publisher.Level)})
			}
			if publisher.Changed != nil {
				rows = append(rows, []string{publisher.ID, publisher.Changed.ID, "CHANGED without a signed rotation: updates stop until accepted", orDash(publisher.Level)})
			}
		}
		table(w, []string{"PUBLISHER", "KEY", "STATE", "LEVEL"}, rows)
	})
}

func trustAccept(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*trustAcceptFlags)
	api, err := katalog()
	if err != nil {
		return err
	}
	publisher, err := api.AcceptKey(current.ctx, akapi.AcceptRequest{Publisher: flags.Publisher, Key: flags.Key})
	if err != nil {
		return err
	}
	return out(publisher, func(w io.Writer) { fmt.Fprintf(w, "%s: %d keys pinned\n", publisher.ID, len(publisher.Keys)) })
}

func trustForget(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*trustForgetFlags)
	api, err := katalog()
	if err != nil {
		return err
	}
	publishers, err := api.ForgetPublisher(current.ctx, flags.Publisher)
	if err != nil {
		return err
	}
	return out(map[string]any{"publishers": publishers}, func(w io.Writer) { fmt.Fprintf(w, "%s's keys are forgotten\n", flags.Publisher) })
}

func cacheStatus(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	storage, err := api.Storage(current.ctx)
	if err != nil {
		return err
	}
	return showStorage(storage)
}

func cacheClear(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	storage, err := api.ClearCache(current.ctx)
	if err != nil {
		return err
	}
	return showStorage(storage)
}

func showStorage(storage akapi.Storage) error {
	return out(storage, func(w io.Writer) {
		fmt.Fprintf(w, "apps   %s\ncache  %s\n", size(storage.Apps), size(storage.Cache))
	})
}

// size is a size in powers of 1000, as every UI writes it (the owner, M2).
func size(bytes int64) string { return sizes.Text(bytes) }

func remoteStatus(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.Remote(current.ctx)
	if err != nil {
		return err
	}
	return printRemote(status)
}

func printRemote(status akapi.RemoteStatus) error {
	return out(status, func(w io.Writer) {
		if status.On {
			fmt.Fprintf(w, "on at %s, the certificate %s\n", status.Listen, status.Fingerprint)
		} else {
			fmt.Fprintln(w, "off")
		}
		for _, token := range status.Tokens {
			fmt.Fprintf(w, "  %s (%s), since %s\n", token.Name, token.Role, token.Created)
		}
	})
}

func remoteEnable(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*remoteEnableFlags)
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.RemoteEnable(current.ctx, akapi.RemoteEnableRequest{Listen: flags.Listen, Cert: flags.Cert, Key: flags.Key})
	if err != nil {
		return err
	}
	return printRemote(status)
}

func remoteDisable(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.RemoteDisable(current.ctx)
	if err != nil {
		return err
	}
	return printRemote(status)
}

func remoteToken(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*remoteTokenFlags)
	api, err := katalog()
	if err != nil {
		return err
	}
	made, err := api.RemoteToken(current.ctx, akapi.RemoteTokenRequest{Name: flags.Name, Role: flags.Role})
	if err != nil {
		return err
	}
	return out(made, func(w io.Writer) {
		fmt.Fprintf(w, "%s's token (%s), shown once: keep it in a file only its user reads (--token-file):\n%s\n", made.Name, made.Role, made.Token)
	})
}

func remoteRevoke(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*remoteRevokeFlags)
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.RemoteRevoke(current.ctx, flags.Name)
	if err != nil {
		return err
	}
	return printRemote(status)
}

func printFleet(status akapi.FleetStatus) error {
	return out(status, func(w io.Writer) {
		switch {
		case status.Enrolled:
			fmt.Fprintf(w, "enrolled in %s at %s as %s (groups %s); policy %d", status.Fleet, status.URL, status.Machine, strings.Join(status.Groups, ", "), status.Serial)
			if status.Contact != "" {
				fmt.Fprintf(w, ", last contact %s", status.Contact)
			}
			fmt.Fprintln(w)
		case status.Managed:
			fmt.Fprintf(w, "managed by the machine's fleet %s (policy %d)\n", status.Fleet, status.Serial)
		default:
			fmt.Fprintln(w, "in no fleet")
		}
		if status.Expired {
			fmt.Fprintln(w, "the policy has expired: its rules stay, required installs wait for a new one")
		}
		if status.Problem != "" {
			fmt.Fprintln(w, "the connection: "+status.Problem)
		}
	})
}

func fleetStatus(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.Fleet(current.ctx)
	if err != nil {
		return err
	}
	return printFleet(status)
}

func fleetJoin(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*fleetJoinFlags)
	if !current.globals.System {
		return usage("only the system daemon enrols the machine: appkatalog --system fleet join ... (an administrator)")
	}
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.FleetJoin(current.ctx, akapi.FleetJoinRequest{URL: flags.URL, Code: flags.Code, Key: flags.Key})
	if err != nil {
		return err
	}
	return printFleet(status)
}

func fleetLeave(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	status, err := api.FleetLeave(current.ctx)
	if err != nil {
		return err
	}
	return printFleet(status)
}

// levelText is a publisher's level in plain words (spec 3.2a): "gold,
// proven in 2 places"; "none: its own address does not prove it" when its
// proof location does not prove its keys.
func levelText(trust akapi.Publisher) string {
	if trust.Level == "" {
		return "none: its own address does not prove it now"
	}
	places := "places"
	if trust.Proven == 1 {
		places = "place"
	}
	return fmt.Sprintf("%s, proven in %d %s", trust.Level, trust.Proven, places)
}

// placeText is what a further place gave, in plain words.
func placeText(place akapi.Place) string {
	switch place.State {
	case "proven":
		return "proven (read " + shortTime(place.Checked) + ")"
	case "same owner":
		return "proven, the same owner as " + place.SameAs + ": counted once"
	case "failed":
		return "does not count: " + place.Problem
	}
	return "not checked yet"
}

// shortTime is a time stamp's date, as given when it does not parse.
func shortTime(stamp string) string {
	if at, err := time.Parse(time.RFC3339, stamp); err == nil {
		return at.Local().Format("2006-01-02")
	}
	return stamp
}

// selfShow is App Katalog itself (the owner, 2026-12-03: never an app of its
// own list): its version whatever installed it, its update, the runtimes.
func selfShow(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	self, err := api.Self(current.ctx)
	if err != nil {
		return err
	}
	return showSelf(self)
}

func showSelf(self akapi.SelfInfo) error {
	return out(self, func(w io.Writer) {
		fmt.Fprintf(w, "version    %s\n", self.Version)
		switch {
		case self.Job != "":
			fmt.Fprintf(w, "update     %s, updating (job %s)\n", self.Latest, self.Job)
		case self.Update && self.Held:
			fmt.Fprintf(w, "update     %s is out, updates held\n", self.Latest)
		case self.Update:
			fmt.Fprintf(w, "update     %s is out: %s self update\n", self.Latest, program)
		case self.Latest != "":
			fmt.Fprintln(w, "update     up to date")
		}
		for _, runtime := range self.Runtimes {
			title := runtime.Title
			if title == "" {
				title = runtime.ID
			}
			fmt.Fprintf(w, "runtime    %s %s, used by %s\n", title, runtime.Version, strings.Join(runtime.NeededBy, ", "))
		}
	})
}

// selfUpdate updates App Katalog now when a newer version is out.
func selfUpdate(*cliflags.Invocation) error {
	api, err := katalog()
	if err != nil {
		return err
	}
	self, err := api.UpdateSelf(current.ctx)
	if err != nil {
		return err
	}
	return showSelf(self)
}
