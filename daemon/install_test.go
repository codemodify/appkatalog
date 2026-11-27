package main

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	spec "goframework.io/system-service-spec"
	systemd "goframework.io/system-service-systemd/manage"
)

// fakeManager is a user service the tests install: what was asked of it,
// recorded; none reaches the user's own service manager.
type fakeManager struct {
	spec.Manager
	service spec.Service
	calls   *[]string
	path    string
}

func (thisRef fakeManager) Service() spec.Service { return thisRef.service }
func (thisRef fakeManager) Install() error {
	*thisRef.calls = append(*thisRef.calls, "install")
	return nil
}
func (thisRef fakeManager) Start() error {
	*thisRef.calls = append(*thisRef.calls, "start")
	return nil
}
func (thisRef fakeManager) Uninstall() error {
	*thisRef.calls = append(*thisRef.calls, "uninstall")
	return nil
}
func (thisRef fakeManager) Path() (string, error) { return thisRef.path, nil }

// standIn replaces the service managers, what the system's does and the
// daemon's check for the test, in a home of the test's own, and puts them back
// at its end.
func standIn(t *testing.T, answering bool, newer func(spec.Service) (spec.Manager, error), opener func(string, spec.Scope) (spec.Manager, error)) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR"} {
		t.Setenv(name, home)
	}
	oldNew, oldOpen, oldRunning, oldSupports := newManager, openManager, running, supportsIn
	t.Cleanup(func() { newManager, openManager, running, supportsIn = oldNew, oldOpen, oldRunning, oldSupports })
	newManager, openManager = newer, opener
	running = func() bool { return answering }
	supportsIn = systemdUser
}

// systemdUser is systemd's manager for a user's service: it restarts on
// failure and keeps exit 3 from restarting.
func systemdUser(spec.Scope, spec.Feature) bool { return true }

// install makes the user service the UIs' ensure starts
// (userservice.Starter("appkatalogd")): at every login, restarted after a
// failure but not after exit 3, started now when nothing answers; uninstall
// takes it away.
func TestInstallService(t *testing.T) {
	var calls []string
	var made []spec.Service
	unit := "/home/someone/.config/systemd/user/appkatalogd.service"
	standIn(t, false, func(service spec.Service) (spec.Manager, error) {
		made = append(made, service)
		return fakeManager{service: service, calls: &calls, path: unit}, nil
	}, func(name string, scope spec.Scope) (spec.Manager, error) {
		if name != DaemonName || scope != spec.ScopeUser {
			t.Errorf("opened %q in scope %v", name, scope)
		}
		return fakeManager{calls: &calls, path: unit}, nil
	})

	exe := "/opt/appkatalog here/appkatalogd"
	msg, err := installService(exe)
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 1 {
		t.Fatalf("%d services made", len(made))
	}
	got := made[0]
	if got.Name != "appkatalogd" || got.Executable != exe || got.Scope != spec.ScopeUser || !got.StartAtBoot ||
		got.Restart != spec.RestartOnFailure || got.RestartDelaySec != 5 || !slices.Equal(got.RestartPreventExitStatus, []int{3}) || got.Extras != nil {
		t.Fatalf("the service: %+v", got)
	}
	if strings.Join(calls, "|") != "install|start" || msg != "Installed "+unit+"; appkatalogd starts at every login. Started it now." {
		t.Fatalf("calls %q msg %q", calls, msg)
	}

	calls = nil
	if msg, err := uninstallService(); err != nil || strings.Join(calls, "|") != "uninstall" || msg != "Removed "+unit+". appkatalogd no longer starts at login." {
		t.Fatalf("uninstall: calls %q msg %q err %v", calls, msg, err)
	}

	if _, err := installService("relative/appkatalogd"); err == nil {
		t.Fatal("installed a relative path")
	}
}

// A daemon answering already is left as it is: installed, not started.
func TestInstallServiceWithADaemonRunning(t *testing.T) {
	var calls []string
	standIn(t, true, func(service spec.Service) (spec.Manager, error) {
		return fakeManager{service: service, calls: &calls, path: "/u/appkatalogd.service"}, nil
	}, nil)
	msg, err := installService("/usr/bin/appkatalogd")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, "|") != "install" || !strings.Contains(msg, "is running now, so the service was not started") {
		t.Fatalf("calls %q msg %q", calls, msg)
	}
}

// A manager that restarts nothing for a user's service (the Windows Run key,
// cron's @reboot), or cannot tell exit 3 from a failure (launchd), is asked
// for a service without restarts at once: it starts at login all the same.
func TestInstallServiceWithoutRestarts(t *testing.T) {
	for name, supports := range map[string]func(spec.Scope, spec.Feature) bool{
		"run key": func(spec.Scope, spec.Feature) bool { return false },
		"launchd": func(_ spec.Scope, feature spec.Feature) bool { return feature == spec.FeatureRestartOnFailure },
	} {
		var calls []string
		var made []spec.Service
		standIn(t, false, func(service spec.Service) (spec.Manager, error) {
			made = append(made, service)
			return fakeManager{service: service, calls: &calls}, nil
		}, nil)
		supportsIn = supports
		if _, err := installService("/usr/bin/appkatalogd"); err != nil {
			t.Fatal(name, err)
		}
		if len(made) != 1 || made[0].Restart != spec.RestartNever || made[0].RestartDelaySec != 0 || made[0].RestartPreventExitStatus != nil ||
			!made[0].StartAtBoot || strings.Join(calls, "|") != "install|start" {
			t.Fatalf("%s: made %+v, calls %q", name, made, calls)
		}
	}

	// a refusal is the error, said
	standIn(t, false, func(spec.Service) (spec.Manager, error) {
		return nil, errors.New("no service manager")
	}, nil)
	if _, err := installService("/usr/bin/appkatalogd"); err == nil || !strings.Contains(err.Error(), "no service manager") {
		t.Fatalf("err %v", err)
	}
}

// Uninstalling with none installed, or no service manager, says so.
func TestUninstallServiceNotInstalled(t *testing.T) {
	for _, refusal := range []error{spec.ErrNotInstalled, spec.ErrUnsupported} {
		standIn(t, false, nil, func(string, spec.Scope) (spec.Manager, error) { return nil, refusal })
		if msg, err := uninstallService(); err != nil || msg != "appkatalogd was not set to start at login." {
			t.Fatalf("%v: msg %q err %v", refusal, msg, err)
		}
	}
}

// The unit systemd would get (rendered, nothing written): the program, at
// login (default.target), restarted on failure after 5 s, not after 3.
func TestTheSystemdUnit(t *testing.T) {
	manager, err := systemd.New(userService("/opt/appkatalog here/appkatalogd", systemdUser))
	if err != nil {
		t.Fatal(err)
	}
	unit, err := manager.Render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`ExecStart="/opt/appkatalog here/appkatalogd"`, "Restart=on-failure", "RestartSec=5s",
		"RestartPreventExitStatus=3", "WantedBy=default.target"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("%q not in the unit:\n%s", want, unit)
		}
	}
}

// Only install, uninstall and help, alone, are commands; anything else serves.
// --help names them.
func TestCommandsAreOnlyThose(t *testing.T) {
	var out bytes.Buffer
	old := commandOutput
	t.Cleanup(func() { commandOutput = old })
	commandOutput = &out
	for _, args := range [][]string{nil, {"--version"}, {"install", "now"}, {"serve"}, {"--system"}} {
		if command(args) {
			t.Errorf("%q taken as a command", args)
		}
	}
	for _, help := range []string{"-h", "--help", "help"} {
		out.Reset()
		if !command([]string{help}) {
			t.Fatalf("%s not a command", help)
		}
		for _, want := range []string{"appkatalogd install ", "appkatalogd uninstall ", "start at every login", "--version"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%s: %q not in\n%s", help, want, out.String())
			}
		}
	}
}
