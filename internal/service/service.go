// Package service is appkatalogd's core (spec 4, 5): it owns the state in
// ~/.appkatalog (the registries and their verified copies, what is
// installed, the pinned publisher keys, the folder pins, the settings),
// refreshes registries, and runs the jobs (install, update, remove) through
// the pipeline: resolve, download, verify, unpack, move, link, switch and
// record, any failure leaving the previous state intact.
package service

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/desktop"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/syslib"
	httpclient "goframework.io/networking-http-client"
	sysinfo "goframework.io/system-info-all"
)

// Options configure a Service; the zero value of each is the real one.
type Options struct {
	// Default is the edition's own registry, added once with its
	// directory followed (spec 2.4: appkatalog.net for the plain
	// edition, baked in by self-release.sh); zero for none.
	Default DefaultRegistry
	// Layout is where appkatalog's folder is: ~/.appkatalog by default.
	Layout launch.Layout
	// Home is the user's home folder, where apps' data folders are; the
	// user's by default.
	Home string
	// HTTP fetches registries and proof files (bodies read within limits);
	// Downloads fetches archives. Tests give their own.
	HTTP, Downloads *http.Client
	// Now is the clock.
	Now func() time.Time
	// OSVersion is the running OS's version as min_os compares it
	// (Linux: the kernel's).
	OSVersion func() string
	// GOOS and GOARCH are the platform installed for.
	GOOS, GOARCH string
	// Libraries is the machine the system libraries are looked for on
	// (spec 5.1): this one by default; tests stand in for it.
	Libraries func() syslib.System
	// Desktop makes menu entries; nil: the platform's (Linux and the BSDs
	// only in this milestone).
	Desktop desktop.Integration
	// Shim is appkatalog-shim's program, copied into bin when missing
	// there: by default the one beside the daemon's own program.
	Shim string
	// Jobs is told the jobs each time they change; Log is told what to log.
	Jobs func(akapi.JobsState)
	Log  func(level, text string)
	// Catalogue is told the catalogue's state after each change.
	Catalogue func(akapi.CatalogueState)
	// System makes this the machine's system daemon (spec 4.7): it alone
	// enrols in a fleet; it writes the machine's rules to PolicyFile for
	// the users' daemons, which read them through MachineRules.
	System       bool
	PolicyFile   string
	MachineRules func() *format.FleetRules
	// FleetTLS checks the fleet's certificate at enrolment beside the pin
	// (tests); Version is appkatalogd's, for the fleet's reports.
	FleetTLS *tls.Config
	Version  string
	// RemoteChanged is told when remote access's state changed (the
	// daemon restarts its listener).
	RemoteChanged func()
	// Brand is the edition's brand (internal/brand.Baked), nil for
	// appkatalog's own; BrandLogo says it has a logo.
	Brand     *format.Brand
	BrandLogo bool
	// SelfApp is the edition's own app ID (selfupdate.App), "" for no
	// self-update; Restart is called once a newer copy of the edition is
	// installed: the daemon stops and becomes that copy's (spec 1.1).
	SelfApp string
	Restart func()
	// SystemApps reads the machine's apps installed for everyone (a
	// user's daemon: SystemApps of the system layout's state/everyone.json).
	SystemApps func() map[string]EveryoneApp
	// LibraryPlace is where runtimes' links go (spec 2.5): LibraryPlace(Home,
	// System) by default.
	LibraryPlace string
	// EditionNeeds are the runtimes App Katalog's own desktop UI needs here
	// (main.GUIRuntime, ParseNeeds): installed for it, kept while it is.
	EditionNeeds []format.Requirement
}

// Service is appkatalogd's state and its work.
type Service struct {
	options Options
	layout  launch.Layout

	lock sync.Mutex
	// updating is held while the updates a refresh brings are applied (the
	// apps on auto, then appkatalog itself): by the refresh loop, and after
	// a refresh asked for (Refresh)
	updating   sync.Mutex
	installed  installedState
	registries registriesState
	trust      trustState
	pins       pinsState
	settings   akapi.Settings
	// loaded are the registries' verified copies, by ID.
	loaded map[string]*loadedRegistry

	jobs *jobs
	// refreshing serialises refreshes of one registry.
	refreshing sync.Map
	// dirty asks publishCatalogue for a new state; closed ends it.
	dirty  chan struct{}
	closed chan struct{}

	// the fleet (system daemon): its enrolment, the machine's rules, the
	// connection; reconciling serialises applying the rules
	fleetLock   sync.Mutex
	fleet       fleetState
	rules       *format.FleetRules
	fleetConn   *fleetLink
	reconciling sync.Mutex
	remoteLock  sync.Mutex
	// brandConfig is the brand's config in force.
	brandConfig *format.BrandConfigBody
	// proofChecks are reads of the proof locations of publishers not
	// pinned (a pinned one's is in trust.json), and proofChecking the
	// reads under way; under lock.
	proofChecks   map[string]*proofCheck
	proofChecking map[string]bool
	// placesChecking are the publishers whose further places are being
	// read (places.go); under lock.
	placesChecking map[string]bool
	// depLock lets one job at a time install what an app needs (spec 2.5).
	depLock sync.Mutex
	// libraryLook is the system libraries looked for (found or not),
	// libraryLooked when: the rows' look, at most libraryLookAge old.
	libraryLook   map[string]bool
	libraryLooked time.Time
}

// libraryLookAge is how long the rows take a look for a system library.
const libraryLookAge = time.Minute

// New loads the state (moving aside a state file that does not read) and
// cleans what a crash left: staging folders, half-made version folders.
func New(options Options) (*Service, error) {
	if options.Layout.Root == "" {
		layout, err := launch.UserLayout()
		if err != nil {
			return nil, err
		}
		options.Layout = layout
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Home == "" && !options.System { // the system daemon has no home: no data folders
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		options.Home = home
	}
	if options.LibraryPlace == "" {
		options.LibraryPlace = LibraryPlace(options.Home, options.System)
	}
	if options.GOOS == "" {
		options.GOOS, options.GOARCH = runtime.GOOS, runtime.GOARCH
	}
	if options.OSVersion == nil {
		options.OSVersion = runningOSVersion
	}
	if options.HTTP == nil {
		options.HTTP = httpclient.Client(httpclient.AttemptTimeout(20*time.Second), httpclient.Timeout(2*time.Minute))
	}
	if options.Downloads == nil {
		options.Downloads = httpclient.Client(httpclient.AttemptTimeout(30*time.Second), httpclient.IdleTimeout(time.Minute))
	}
	if options.Desktop == nil {
		options.Desktop = desktop.ForScope(options.System)
	}
	if options.Log == nil {
		options.Log = func(string, string) {}
	}
	if options.Shim == "" {
		if exe, err := os.Executable(); err == nil {
			options.Shim = filepath.Join(filepath.Dir(exe), "appkatalog-shim"+exeSuffix(options.GOOS))
		}
	}
	service := &Service{options: options, layout: options.Layout, loaded: map[string]*loadedRegistry{},
		dirty: make(chan struct{}, 1), closed: make(chan struct{})}
	service.installed.Apps = map[string]*installedApp{}
	service.trust.Publishers = map[string]*pinnedPublisher{}
	for _, folder := range []string{service.layout.Root, service.layout.Bin(), service.layout.Apps(), service.layout.State(),
		service.layout.Shims(), service.layout.Cache(), service.layout.Staging()} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return nil, err
		}
	}
	if options.System {
		// every user runs the system's apps: its folder, bin, apps and the
		// shims' table readable (the state's other files stay the daemon's)
		// (its state in the system's data folder, everyone.json read by each user's daemon)
		for _, folder := range []string{service.layout.Root, service.layout.Bin(), service.layout.Apps(), filepath.Dir(service.layout.State()), service.layout.State(), service.layout.Shims()} {
			os.Chmod(folder, 0o755)
		}
	}
	for _, file := range []struct {
		name  string
		value any
	}{
		{"installed.json", &service.installed},
		{"registries.json", &service.registries},
		{"trust.json", &service.trust},
		{"pins.json", &service.pins},
		{"settings.json", &service.settings},
	} {
		problem, err := readState(filepath.Join(service.layout.State(), file.name), file.value)
		if err != nil {
			return nil, err
		}
		if problem != nil {
			options.Log("warning", problem.Error())
		}
	}
	if service.installed.Apps == nil {
		service.installed.Apps = map[string]*installedApp{}
	}
	if service.trust.Publishers == nil {
		service.trust.Publishers = map[string]*pinnedPublisher{}
	}
	migrated := service.migrateSettings()
	service.settings = withDefaults(service.settings)
	if migrated {
		if err := service.save("settings.json"); err != nil {
			options.Log("warning", "settings.json: "+err.Error())
		}
	}
	service.jobs = newJobs(service)
	service.cleanAtStart()
	for _, registry := range service.registries.Registries {
		if loaded, err := service.loadCached(registry); err == nil {
			service.loaded[registry.ID] = loaded
		}
	}
	if err := service.ensureShim(); err != nil {
		options.Log("warning", err.Error())
	}
	if options.System {
		service.loadFleet()
	}
	service.loadBrand()
	go service.publishCatalogue(service.closed)
	return service, nil
}

// Layout is the service's folder.
func (thisRef *Service) Layout() launch.Layout { return thisRef.layout }

// Close cancels the jobs and waits for them.
func (thisRef *Service) Close() {
	thisRef.jobs.close()
	select {
	case <-thisRef.closed:
	default:
		close(thisRef.closed)
	}
}

// RefreshLoop refreshes every enabled registry now and then every
// CheckHours, and applies the auto-update policy, until ctx ends.
func (thisRef *Service) RefreshLoop(ctx context.Context) {
	thisRef.applyBrand(ctx)
	for {
		thisRef.fetchBrandConfig(ctx)
		thisRef.fleetSources(ctx)
		thisRef.addDefault(ctx)
		thisRef.refreshAll(ctx)
		thisRef.ensureEditionQuietly(ctx)
		thisRef.updating.Lock()
		wait := thisRef.autoUpdate(ctx)
		thisRef.selfUpdate(ctx)
		thisRef.updating.Unlock()
		thisRef.lock.Lock()
		every := time.Duration(thisRef.settings.CheckHours) * time.Hour
		thisRef.lock.Unlock()
		if wait > 0 && wait+time.Minute < every {
			every = wait + time.Minute // the fleet's update window opens
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// migrateSettings reads the caps an earlier settings.json kept in MiB
// (cache_mib, max_unpacked_mib) as MB, once (the owner, M2: powers of
// 1000 everywhere); true when it found any.
func (thisRef *Service) migrateSettings() bool {
	data, err := os.ReadFile(filepath.Join(thisRef.layout.State(), "settings.json"))
	if err != nil {
		return false
	}
	var old struct {
		CacheMiB       int64 `json:"cache_mib"`
		MaxUnpackedMiB int64 `json:"max_unpacked_mib"`
	}
	if json.Unmarshal(data, &old) != nil || old.CacheMiB <= 0 && old.MaxUnpackedMiB <= 0 {
		return false
	}
	mb := func(mib int64) int64 { return (mib*1_048_576 + 999_999) / 1_000_000 }
	if old.CacheMiB > 0 && thisRef.settings.CacheMB <= 0 {
		thisRef.settings.CacheMB = mb(old.CacheMiB)
	}
	if old.MaxUnpackedMiB > 0 && thisRef.settings.MaxUnpackedMB <= 0 {
		thisRef.settings.MaxUnpackedMB = mb(old.MaxUnpackedMiB)
	}
	return true
}

func withDefaults(settings akapi.Settings) akapi.Settings {
	if settings.Language == "" {
		settings.Language = "en"
	}
	if settings.CheckHours <= 0 {
		settings.CheckHours = 6
	}
	if settings.Policy == "" {
		settings.Policy = akapi.PolicyNotify
	}
	if settings.Install == "" {
		settings.Install = "signed"
	}
	if settings.Yanked == "" {
		settings.Yanked = "allow-explicit"
	}
	if settings.KeyChange == "" {
		settings.KeyChange = "ask"
	}
	if settings.Vouched == "" {
		settings.Vouched = "fallback"
	}
	if settings.Downloads <= 0 {
		settings.Downloads = 3
	}
	if settings.CacheMB <= 0 {
		settings.CacheMB = 2000 // 2 GB
	}
	if settings.MaxUnpackedMB <= 0 {
		settings.MaxUnpackedMB = 16000 // 16 GB
	}
	return settings
}

// save writes the state file name holds; under the lock.
func (thisRef *Service) save(name string) error {
	var value any
	switch name {
	case "installed.json":
		value = thisRef.installed
		defer thisRef.writeEveryone()
	case "registries.json":
		value = thisRef.registries
	case "trust.json":
		value = thisRef.trust
	case "pins.json":
		value = thisRef.pins
	case "settings.json":
		value = thisRef.settings
	default:
		return fmt.Errorf("no state file %s", name)
	}
	thisRef.changed()
	return writeState(filepath.Join(thisRef.layout.State(), name), value)
}

// cleanAtStart removes what a crash left (spec 5.1): every staging folder
// and every version folder without a record.
func (thisRef *Service) cleanAtStart() {
	if entries, err := os.ReadDir(thisRef.layout.Staging()); err == nil {
		for _, entry := range entries {
			os.RemoveAll(filepath.Join(thisRef.layout.Staging(), entry.Name()))
		}
	}
	for id, app := range thisRef.installed.Apps {
		entries, err := os.ReadDir(thisRef.layout.App(id))
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.Name() == ".appkatalog" || !entry.IsDir() {
				continue
			}
			if _, recorded := app.Versions[entry.Name()]; !recorded {
				thisRef.options.Log("warning", fmt.Sprintf("%s: removing %s, a version folder without a record (an install that did not end)", id, entry.Name()))
				os.RemoveAll(filepath.Join(thisRef.layout.App(id), entry.Name()))
			}
		}
	}
}

// ensureShim copies appkatalog-shim into bin when it is missing there.
func (thisRef *Service) ensureShim() error {
	target := thisRef.shimProgram()
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	if thisRef.options.Shim == "" {
		return errors.New("appkatalog-shim is not in " + thisRef.layout.Bin() + " and its program is not known")
	}
	data, err := os.ReadFile(thisRef.options.Shim)
	if err != nil {
		return fmt.Errorf("appkatalog-shim is not in %s and %s does not read: %w", thisRef.layout.Bin(), thisRef.options.Shim, err)
	}
	return writeFile(target, data, 0o755)
}

func (thisRef *Service) shimProgram() string {
	return filepath.Join(thisRef.layout.Bin(), "appkatalog-shim"+exeSuffix(thisRef.options.GOOS))
}

func exeSuffix(goos string) string {
	if goos == "windows" {
		return ".exe"
	}
	return ""
}

func (thisRef *Service) now() time.Time { return thisRef.options.Now().UTC() }

func (thisRef *Service) stamp() string { return thisRef.now().Format(time.RFC3339) }

func (thisRef *Service) platform() string { return thisRef.options.GOOS + "/" + thisRef.options.GOARCH }

// runningOSVersion is the running OS's version as min_os compares it.
func runningOSVersion() string {
	os, err := sysinfo.OS()
	if err != nil {
		return ""
	}
	switch runtime.GOOS {
	case "linux", "windows":
		if os.KernelVersion != "" {
			return os.KernelVersion
		}
	}
	return os.Version
}

// newEnough is whether the running OS version is at least minimum,
// compared part by part as numbers; an unknown running version passes.
func newEnough(running, minimum string) bool {
	if minimum == "" || running == "" {
		return true
	}
	have, want := numbers(running), numbers(minimum)
	for i := range max(len(have), len(want)) {
		var a, b int
		if i < len(have) {
			a = have[i]
		}
		if i < len(want) {
			b = want[i]
		}
		if a != b {
			return a > b
		}
	}
	return true
}

// numbers are the leading numeric parts of a version: "6.12.48+deb13" is
// 6, 12, 48.
func numbers(version string) []int {
	var parts []int
	for _, part := range strings.Split(version, ".") {
		n, digits := 0, 0
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			n, digits = n*10+int(r-'0'), digits+1
		}
		if digits == 0 {
			break
		}
		parts = append(parts, n)
		if digits < len(part) {
			break
		}
	}
	return parts
}

// errRefused marks an error as a refusal by policy or trust.
type refusal struct{ err error }

func (thisRef refusal) Error() string { return thisRef.err.Error() }
func (thisRef refusal) Unwrap() error { return thisRef.err }

func refused(format string, args ...any) error { return refusal{fmt.Errorf(format, args...)} }

// isRefusal is whether err is a refusal.
func isRefusal(err error) bool {
	var r refusal
	return errors.As(err, &r)
}
