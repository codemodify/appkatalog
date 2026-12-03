package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/link"
	"goframework.io/cliflags"
	"goframework.io/system-service-all/manage"
	servicespec "goframework.io/system-service-spec"
	"goframework.io/vfs-source-disk/pathenv"
)

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// beside is a program in the CLI's own folder.
func beside(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return exeName(name)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Join(filepath.Dir(exe), exeName(name))
}

// runApp runs an app's main command as the shim would, in this process
// (exec), without a PATH lookup: the version given, else the folder pin,
// else the active one.
func runApp(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*runFlags)
	arg, err := parseApp(flags.App, !strings.Contains(flags.App, "/"))
	if err != nil {
		return err
	}
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	dir, _ := os.Getwd()
	target, err := layout.ResolveApp(arg.ID, "", arg.Version, dir, os.Getenv("APPKATALOG_PINS") != "off")
	if err != nil {
		var problem *launch.Error
		if errors.As(err, &problem) {
			return exit(problem.Code, "%s", problem.Text)
		}
		return err
	}
	if current.link != nil {
		current.link.Close()
		current.link = nil
	}
	return exit(execute(target.Program, append([]string{target.Program}, flags.Args...)), "")
}

// setup is the first run (spec 1.1): ~/.appkatalog made, appkatalog-shim
// copied into its bin, appk linked beside the CLI, bin put on PATH for new
// sessions, appkatalogd installed as the user's service.
func setup(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*setupFlags)
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	var done []string
	for _, folder := range []string{layout.Root, layout.Bin(), layout.Apps(), layout.State(), layout.Shims(), layout.Cache(), layout.Staging()} {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
	}
	done = append(done, "the folder "+layout.Root)
	shim := filepath.Join(layout.Bin(), exeName("appkatalog-shim"))
	if data, err := os.ReadFile(beside("appkatalog-shim")); err == nil {
		temporary := shim + ".new"
		if err := os.WriteFile(temporary, data, 0o755); err != nil {
			return err
		}
		if err := os.Rename(temporary, shim); err != nil {
			return err
		}
		done = append(done, "appkatalog-shim in "+layout.Bin())
	} else if _, statErr := os.Stat(shim); statErr != nil {
		return fmt.Errorf("appkatalog-shim is not beside %s (%v)", program, err)
	}
	appk := beside("appk")
	if _, err := os.Lstat(appk); errors.Is(err, os.ErrNotExist) {
		if err := os.Link(beside("appkatalog"), appk); err != nil {
			if data, readErr := os.ReadFile(beside("appkatalog")); readErr == nil {
				err = os.WriteFile(appk, data, 0o755)
			}
			if err != nil {
				done = append(done, "appk NOT made beside appkatalog: "+err.Error())
			}
		}
		if err == nil {
			done = append(done, "appk beside appkatalog")
		}
	}
	if !flags.NoPath {
		if err := pathenv.Add("appkatalog", layout.Bin(), pathenv.User); err != nil {
			return fmt.Errorf("putting %s on PATH: %w", layout.Bin(), err)
		}
		done = append(done, layout.Bin()+" on PATH for new sessions")
		// a new terminal window's shell (non-login, interactive) reads ~/.bashrc or ~/.zshrc only
		home, _ := os.UserHomeDir()
		if written, err := addRC(home, layout.Bin()); err != nil {
			return fmt.Errorf("putting %s on PATH in the shells' files: %w", layout.Bin(), err)
		} else if len(written) > 0 {
			done = append(done, layout.Bin()+" on PATH in new terminals ("+strings.Join(written, ", ")+")")
		}
		// the per-user MSI's programs (%LOCALAPPDATA%\Programs\<name>\bin): its
		// own folder on Path too, for appkatalog and appk themselves (an OS
		// package elsewhere puts them in a folder already on PATH)
		if programs := filepath.Dir(beside("appkatalog")); runtime.GOOS == "windows" && underFolder(programs, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")) {
			if err := pathenv.Add("appkatalog-"+filepath.Base(filepath.Dir(programs)), programs, pathenv.User); err != nil {
				return fmt.Errorf("putting %s on PATH: %w", programs, err)
			}
			done = append(done, programs+" on PATH for new sessions")
		}
	}
	if !flags.NoService {
		output, err := serviceStep("install")
		if err != nil {
			return fmt.Errorf("installing the service: %v: %s", err, strings.TrimSpace(string(output)))
		}
		done = append(done, strings.TrimSpace(string(output)))
		// what App Katalog's own desktop UI needs (spec 2.5: CEF where it is
		// fat), fetched now so it starts at once; a registry listing it may
		// come a moment after the daemon's first start
		done = append(done, ensureEdition(2*time.Minute)...)
	}
	return out(map[string]any{"done": done}, func(w io.Writer) {
		for _, each := range done {
			fmt.Fprintln(w, "- "+each)
		}
		if !flags.NoPath && !pathenv.Has(layout.Bin()) {
			fmt.Fprintln(w, "Open a new terminal for PATH to have "+layout.Bin()+" (its apps' commands); the desktop's menu has it at your next login.")
		}
	})
}

// underFolder is whether path is inside folder (case aside: Windows').
func underFolder(path, folder string) bool {
	if os.Getenv("LOCALAPPDATA") == "" || folder == "" {
		return false
	}
	relative, err := filepath.Rel(strings.ToLower(filepath.Clean(folder)), strings.ToLower(filepath.Clean(path)))
	return err == nil && relative != "." && !strings.HasPrefix(relative, "..")
}

// doctor is the daemon's checks and the CLI's own: PATH as this shell
// has it, and as new sessions will.
func doctor(*cliflags.Invocation) error {
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	type check struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Text string `json:"text"`
	}
	checks := []check{{Name: "PATH (this shell)", OK: pathenv.Has(layout.Bin()), Text: layout.Bin()}}
	persisted, err := pathenv.Persisted("appkatalog", layout.Bin(), pathenv.User)
	text := "set for new sessions"
	if err != nil {
		text = err.Error()
	} else if !persisted {
		text = "not set: " + program + " setup"
	}
	checks = append(checks, check{Name: "PATH (new sessions)", OK: persisted, Text: text})
	api, err := katalog()
	if err != nil {
		checks = append(checks, check{Name: "daemon", OK: false, Text: err.Error()})
	} else if report, err := api.Doctor(current.ctx); err != nil {
		checks = append(checks, check{Name: "daemon", OK: false, Text: err.Error()})
	} else {
		checks = append(checks, check{Name: "daemon", OK: true, Text: "answers; its folder " + report.Root})
		for _, each := range report.Checks {
			checks = append(checks, check{Name: each.Name, OK: each.OK, Text: each.Text})
		}
	}
	failed := false
	err = out(map[string]any{"checks": checks}, func(w io.Writer) {
		for _, each := range checks {
			mark := "ok  "
			if !each.OK {
				mark = "FAIL"
			}
			fmt.Fprintf(w, "%s %-22s %s\n", mark, each.Name, each.Text)
		}
	})
	for _, each := range checks {
		failed = failed || !each.OK
	}
	if err == nil && failed {
		return exit(1, "some checks failed")
	}
	return err
}

func daemonStatus(*cliflags.Invocation) error {
	address := current.globals.Daemon
	if address == "" {
		var err error
		if address, err = link.DefaultAddress(); err != nil {
			return err
		}
	}
	answering := false
	if path, ok := strings.CutPrefix(address, "unix://"); ok {
		if connection, err := net.DialTimeout("unix", filepath.FromSlash(path), time.Second); err == nil {
			connection.Close()
			answering = true
		}
	}
	return out(map[string]any{"address": address, "answering": answering}, func(w io.Writer) {
		if answering {
			fmt.Fprintf(w, "appkatalogd answers at %s\n", address)
		} else {
			fmt.Fprintf(w, "appkatalogd does not answer at %s\n", address)
		}
	})
}

func daemonStart(*cliflags.Invocation) error {
	if _, err := katalog(); err != nil {
		return err
	}
	return out(map[string]any{"answering": true}, func(w io.Writer) { fmt.Fprintln(w, "appkatalogd answers") })
}

func daemonStop(*cliflags.Invocation) error {
	manager, err := manage.Open("appkatalogd", servicespec.ScopeUser)
	if err != nil {
		return fmt.Errorf("the user service appkatalogd: %w (a daemon not run as the service stops with its session)", err)
	}
	if err := manager.Stop(); err != nil {
		return err
	}
	return out(map[string]any{"stopped": true}, func(w io.Writer) { fmt.Fprintln(w, "Stopped appkatalogd.") })
}

// serviceStepTimeout bounds appkatalogd install / uninstall (the user's
// service registered or removed): a step that hangs fails, saying so.
const serviceStepTimeout = 2 * time.Minute

// serviceStep runs appkatalogd install or uninstall, its output given.
func serviceStep(what string) ([]byte, error) {
	ctx, done := context.WithTimeout(context.Background(), serviceStepTimeout)
	defer done()
	command := exec.CommandContext(ctx, beside("appkatalogd"), what)
	command.WaitDelay = 5 * time.Second
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		err = fmt.Errorf("appkatalogd %s did not end in %v", what, serviceStepTimeout)
	}
	return output, err
}

func daemonService(what string) func(*cliflags.Invocation) error {
	return func(*cliflags.Invocation) error {
		command := exec.CommandContext(context.Background(), beside("appkatalogd"), what)
		command.Stdout, command.Stderr = current.stdout, current.stderr
		return command.Run()
	}
}

// ensureEdition asks the daemon for what App Katalog's own desktop UI
// needs here and follows its installs, trying for up to wait while no
// registry lists it yet; what it did, in words.
func ensureEdition(wait time.Duration) []string {
	api, err := katalog()
	if err != nil {
		return []string{"App Katalog's desktop UI's needs: the daemon could not be reached (" + err.Error() + "); it fetches them itself"}
	}
	deadline := time.Now().Add(wait)
	for {
		jobs, err := api.EnsureEdition(current.ctx)
		if err == nil && len(jobs) == 0 {
			return nil
		}
		if err == nil {
			var names []string
			for _, job := range jobs {
				names = append(names, job.App+" "+job.Version)
			}
			if err := follow(jobs); err != nil {
				return []string{strings.Join(names, ", ") + " for App Katalog's desktop UI NOT installed (" + err.Error() + "): the daemon tries again at its next refresh, the GUI at its start"}
			}
			return []string{"installed " + strings.Join(names, ", ") + " for App Katalog's desktop UI"}
		}
		if time.Now().After(deadline) || current.ctx.Err() != nil {
			return []string{"App Katalog's desktop UI's needs are not installed yet (" + err.Error() + "): the daemon installs them as soon as a registry lists them"}
		}
		time.Sleep(3 * time.Second)
	}
}
