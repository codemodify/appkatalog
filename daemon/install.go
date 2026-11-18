package main

// Starting at login. The renderers start appkatalogd when it does
// not answer (goframework's app-plugin/client/ensure, R115), the user's
// service first: userservice.Starter("appkatalogd"). `install`
// makes that service, so the daemon starts at every login and the
// service manager restarts it after a crash; `uninstall` takes it away.
// Both go through goframework's system-service-all/manage in the user's
// scope, so whatever the system runs: a systemd user unit, a launchd
// agent, the Windows Run key's entry, a crontab's @reboot line (the BSDs,
// OpenRC, SysV).
//
//	appkatalogd install     # start at every login (and now)
//	appkatalogd uninstall   # stop starting at login

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"goframework.io/app-plugin/client/ensure"
	"goframework.io/system-service-all/manage"
	spec "goframework.io/system-service-spec"
	disk "goframework.io/vfs-source-disk"
)

// DaemonName is the daemon's program, and its user service's name: the
// one the renderers' ensure starts (userservice.Starter).
const DaemonName = "appkatalogd"

// The service managers, and whether a daemon answers; the tests stand in
// for them: they must never reach the user's own service manager.
var (
	newManager  = manage.New
	openManager = manage.Open
	running     = daemonAnswers
)

// userService is the user service that runs the program at exe at every login,
// restarted after a failure, but not after ending because another
// appkatalogd runs (ensure.ExitAnother: restarting would only meet
// it again).
func userService(exe string) spec.Service {
	return spec.Service{
		Name:            DaemonName,
		Description:     "appkatalog's daemon: it installs, updates and removes apps from signed registries",
		Documentation:   "https://github.com/codemodify/appkatalog",
		Executable:      exe,
		Scope:           spec.ScopeUser,
		StartAtBoot:     true, // at login, for the user's scope
		Restart:         spec.RestartOnFailure,
		RestartDelaySec: 5,
		Extras: map[string]map[string][]string{
			"systemd": {"Service.RestartPreventExitStatus": {fmt.Sprint(ensure.ExitAnother)}},
		},
	}
}

// installService makes appkatalogd (the program at exe) start at
// every login, as the user's service, started now too unless a daemon
// already answers. It says what it did.
func installService(exe string) (string, error) {
	if !filepath.IsAbs(exe) {
		return "", fmt.Errorf("%q is not an absolute path", exe)
	}
	wanted := userService(exe)
	manager, err := newManager(wanted)
	if errors.Is(err, spec.ErrUnsupported) && wanted.Restart != spec.RestartNever {
		// a manager whose user services are not restarted (the Windows Run
		// key): one that starts at login all the same
		wanted.Restart, wanted.RestartDelaySec = spec.RestartNever, 0
		manager, err = newManager(wanted)
	}
	if err != nil {
		return "", fmt.Errorf("a user service: %w", err)
	}
	answering := running()
	if err := manager.Install(); err != nil {
		return "", fmt.Errorf("installing the user service: %w", err)
	}
	msg := "Installed " + where(manager) + "; " + DaemonName + " starts at every login."
	if answering {
		return msg + " An " + DaemonName + " is running now, so the service was not started; it takes over at the next login, or when a UI starts after that one stopped.", nil
	}
	if err := manager.Start(); err != nil {
		return "", fmt.Errorf("installed %s, but starting it: %w", where(manager), err)
	}
	return msg + " Started it now.", nil
}

// uninstallService undoes installService: the service is stopped, disabled
// and removed (a daemon it ran stops with it; the next renderer starts one
// of its own).
func uninstallService() (string, error) {
	manager, err := openManager(DaemonName, spec.ScopeUser)
	if errors.Is(err, spec.ErrNotInstalled) || errors.Is(err, spec.ErrUnsupported) {
		return DaemonName + " was not set to start at login.", nil
	}
	if err != nil {
		return "", fmt.Errorf("the user service: %w", err)
	}
	place := where(manager)
	if err := manager.Uninstall(); err != nil {
		return "", fmt.Errorf("removing the user service: %w", err)
	}
	return "Removed " + place + ". " + DaemonName + " no longer starts at login.", nil
}

// where names the service as installed: its file where the manager has one
// (a systemd unit), else its name and the manager's.
func where(manager spec.Manager) string {
	if file, ok := manager.(interface{ Path() (string, error) }); ok {
		if path, err := file.Path(); err == nil && path != "" {
			return filepath.FromSlash(path)
		}
	}
	system, err := manage.System()
	if err != nil {
		system = "the system's"
	}
	return "the user service " + DaemonName + " (" + system + ")"
}

// daemonAnswers reports whether an appkatalogd answers on its
// default socket.
func daemonAnswers() bool {
	places, err := disk.UserPlaces(Name)
	if err != nil {
		return false
	}
	address := strings.TrimPrefix(SocketAddress(places.Runtime), "unix://")
	connection, err := net.DialTimeout("unix", filepath.FromSlash(address), 300*time.Millisecond)
	if err != nil {
		return false
	}
	connection.Close()
	return true
}

// command runs the install or uninstall command, when args (os.Args[1:])
// are one, and reports whether they were.
func command(args []string) bool {
	if len(args) != 1 || (args[0] != "install" && args[0] != "uninstall") {
		return false
	}
	var msg string
	var err error
	if args[0] == "install" {
		var exe string
		if exe, err = os.Executable(); err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err == nil {
			msg, err = installService(exe)
		}
	} else {
		msg, err = uninstallService()
	}
	if err != nil {
		fail(err)
	}
	fmt.Println(msg)
	return true
}
