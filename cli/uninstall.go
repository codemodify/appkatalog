package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/launch"
	"goframework.io/cliflags"
	entries "goframework.io/system-desktop-entries"
	processes "goframework.io/system-process-all"
	disk "goframework.io/vfs-source-disk"
	"goframework.io/vfs-source-disk/pathenv"
)

// uninstall takes App Katalog away for this user, the reverse of setup and
// of what it did since (the first-time-user gate, 2026-11-27: an OS
// package's removal cannot reach each user's home): every app installed
// for this user removed (their data kept unless --data: a vault is never
// lost unasked), the user's
// service, the tray's start at login, PATH's entries, the running
// programs of App Katalog's and of the apps', then its folders
// (~/.appkatalog, ~/.data/appkatalog, ~/.config/appkatalog, the GUI's
// ~/.data/appkatalog-gui). Apps installed for everyone stay (the system
// daemon's). The OS package itself is the system's to remove: the command
// is printed.
func uninstall(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*uninstallFlags)
	layout, err := launch.UserLayout()
	if err != nil {
		return err
	}
	var done, problems []string
	// the apps, through the daemon (their menu entries, file types, shims, data)
	if api, err := katalog(); err == nil {
		rows, err := api.Catalogue(current.ctx, akapi.Filter{Installed: true})
		if err != nil {
			problems = append(problems, "the installed apps could not be read: "+err.Error())
		}
		// the runtimes installed, never rows of the list (the owner, 2026-12-03): App Katalog's own
		if self, err := api.Self(current.ctx); err == nil {
			for _, runtime := range self.Runtimes {
				if details, err := api.App(current.ctx, runtime.ID); err == nil {
					rows = append(rows, details.Row)
				}
			}
		}
		// the apps first, then the runtimes left (spec 2.5: those installed
		// for the apps go with them; the one App Katalog's UI needs, or one the
		// person installed, here)
		slices.SortStableFunc(rows, func(a, b akapi.Row) int {
			if a.Runtime == b.Runtime {
				return 0
			}
			if a.Runtime {
				return 1
			}
			return -1
		})
		for _, row := range rows {
			if row.Active == "" || slices.Contains(row.Marks, "system") || isSelf(row.ID) {
				continue
			}
			if row.Runtime {
				if left, err := api.App(current.ctx, row.ID); err != nil || len(left.Installed) == 0 {
					continue // gone with the last app needing it
				}
			}
			job, err := api.Remove(current.ctx, akapi.RemoveRequest{ID: row.ID, Data: flags.Data, Leaving: true})
			if err == nil {
				err = follow([]akapi.Job{job})
			}
			if err != nil {
				problems = append(problems, row.ID+": "+err.Error())
				continue
			}
			done = append(done, "removed "+row.ID)
		}
		if current.link != nil {
			current.link.Close()
			current.link = nil
		}
	} else {
		problems = append(problems, "appkatalogd could not be reached, the apps' menu entries and file types may stay: "+err.Error())
	}
	// the user's service: never started at login again
	if output, err := serviceStep("uninstall"); err == nil {
		done = append(done, strings.TrimSpace(string(output)))
	}
	// the tray's start at login (the GUI's Startup): system-desktop-entries' own, then any
	// other entry starting App Katalog's GUI (an older build's, whatever folder it names)
	disabled := (entries.Desktop{}).DisableAutostart("appkatalog-gui") == nil
	home, _ := os.UserHomeDir()
	if removed := removeStartAtLogin(home); len(removed) > 0 || disabled {
		forgetStartAtLogin()
		done = append(done, "no start at login for the tray")
	}
	// the programs still running from App Katalog's folders, and its own
	// the GUI's folders: the processes using them (its browser engine's: WebView2's msedgewebview2,
	// CEF's helpers, which outlive the GUI a moment and hold its profile) stopped with ours
	var guiFolders []string
	if places, err := disk.UserPlaces(guiFolderName()); err == nil {
		guiFolders = append(guiFolders, places.Data, places.Config)
	}
	stopped := stopOurs(layout.Root, guiFolders...)
	if stopped > 0 {
		done = append(done, fmt.Sprintf("stopped %d running program(s)", stopped))
	}
	// PATH
	if err := pathenv.Remove("appkatalog", layout.Bin(), pathenv.User); err != nil {
		problems = append(problems, "PATH: "+err.Error())
	} else {
		done = append(done, layout.Bin()+" off PATH")
	}
	if home, err := os.UserHomeDir(); err == nil {
		removeRC(home)
	}
	if programs := filepath.Dir(beside("appkatalog")); runtime.GOOS == "windows" && underFolder(programs, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")) {
		if err := pathenv.Remove("appkatalog-"+filepath.Base(filepath.Dir(programs)), programs, pathenv.User); err == nil {
			done = append(done, programs+" off PATH")
		}
	}
	// the folders
	folders := []string{layout.Root, layout.Data}
	if places, err := disk.UserPlaces("appkatalog"); err == nil {
		folders = append(folders, places.Config, places.Data)
	}
	folders = append(folders, guiFolders...)
	for _, folder := range uniqueFolders(folders) {
		if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := removeAllSoon(folder); err != nil {
			problems = append(problems, err.Error())
			continue
		}
		done = append(done, "removed "+folder)
	}
	result := map[string]any{"done": done, "problems": problems, "package": packageRemoval()}
	if err := out(result, func(w io.Writer) {
		for _, each := range done {
			fmt.Fprintln(w, "- "+each)
		}
		for _, each := range problems {
			fmt.Fprintln(w, "! "+each)
		}
		if command := packageRemoval(); command != "" {
			fmt.Fprintln(w, "App Katalog's own programs are the system's package; remove it with: "+command)
		}
	}); err != nil {
		return err
	}
	if len(problems) > 0 {
		return exit(1, "")
	}
	return nil
}

// isSelf is the edition's own app (appkatalog.net/appkatalog, a brand's
// self_app): its copy in ~/.appkatalog goes with the folder.
func isSelf(id string) bool {
	if baked := brand.Baked(); baked != nil {
		return id == baked.SelfApp
	}
	return id == "appkatalog.net/appkatalog" || id == "codemodify.net/appkatalog" // its ID now, and before 2026-12-03
}

// guiFolderName is the GUI's own folder's name (gui/main.go's dataFolder).
func guiFolderName() string {
	if baked := brand.Baked(); baked != nil && baked.ID != "" {
		return "appkatalog-gui-" + baked.ID
	}
	return "appkatalog-gui"
}

func uniqueFolders(folders []string) []string {
	var kept []string
	for _, folder := range folders {
		if folder != "" && filepath.IsAbs(folder) && !slices.Contains(kept, folder) {
			kept = append(kept, folder)
		}
	}
	return kept
}

// ourPrograms are App Katalog's programs, by name.
var ourPrograms = []string{"appkatalogd", "appkatalog-gui", "appkatalog-wui", "appkatalog-tui"}

// removeAllSoon is os.RemoveAll, tried again for up to 10 s: a process just
// stopped (a browser engine's child) may hold a file of the folder a moment
// longer (Windows refuses to delete an open file).
func removeAllSoon(folder string) error {
	err := os.RemoveAll(folder)
	for tries := 0; err != nil && tries < 20; tries++ {
		time.Sleep(500 * time.Millisecond)
		err = os.RemoveAll(folder)
	}
	return err
}

// stopOurs stops this user's processes running a program from root (the
// apps', the self-updated App Katalog's) or one of ourPrograms beside this
// CLI, and those whose command line names one of the using folders (the
// GUI's browser engine, its profile there), never this process; the count
// stopped.
func stopOurs(root string, using ...string) int {
	list, err := processes.List()
	if err != nil {
		return 0
	}
	me := os.Getpid()
	uid := fmt.Sprint(os.Getuid())
	if resolved, err := filepath.EvalSymlinks(root); err == nil { // macOS' /tmp is /private/tmp
		root = resolved
	}
	prefix := filepath.Clean(root) + string(filepath.Separator)
	count := 0
	for _, process := range list {
		info, err := process.Info()
		if err != nil || process.ID().PID == me {
			continue
		}
		if runtime.GOOS != "windows" && info.UserID != "" && info.UserID != uid {
			continue
		}
		// the program: its executable, else an absolute first argument (a
		// process that hides its executable: secretvaultd is not dumpable)
		program := info.Executable
		if program == "" && len(info.Args) > 0 && filepath.IsAbs(info.Args[0]) {
			program = info.Args[0]
		}
		name := strings.TrimSuffix(filepath.Base(program), ".exe")
		// App Katalog's own programs only from this edition's folder (the
		// OS package's, beside this CLI): never another copy's, as a test's
		// or a second home's would be
		under := program != "" && strings.HasPrefix(samePath(program), samePath(prefix))
		ours := slices.Contains(ourPrograms, name) && program != "" && samePath(filepath.Dir(program)) == samePath(filepath.Dir(beside("appkatalog")))
		if !under && !ours && !namesFolder(info.Args, using) {
			continue
		}
		if process.Stop() == nil {
			count++
		}
	}
	return count
}

// namesFolder says whether a command line names one of folders (an
// argument holding its path, as --user-data-dir=<folder>\webview2 does).
func namesFolder(args []string, folders []string) bool {
	for _, folder := range folders {
		if folder == "" {
			continue
		}
		folder = samePath(filepath.Clean(folder))
		for _, arg := range args {
			if strings.Contains(samePath(arg), folder) {
				return true
			}
		}
	}
	return false
}

func samePath(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}

// packageRemoval is the command that removes App Katalog's OS package on
// this system ("" where its programs are not a package's).
func packageRemoval() string {
	exe := beside("appkatalog")
	switch runtime.GOOS {
	case "windows":
		if underFolder(exe, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")) {
			return "Settings, Apps, Installed apps, App Katalog, Uninstall (or: winget uninstall \"App Katalog\")"
		}
	case "darwin":
		if strings.HasPrefix(exe, "/usr/local/") {
			id := "net.appkatalog.pkg." + strings.TrimSuffix(filepath.Base(exe), ".exe")
			return "pkgutil --only-files --files " + id + " | sed 's|^|/|' | sudo xargs rm -f; sudo pkgutil --forget " + id
		}
	case "freebsd":
		if strings.HasPrefix(exe, "/usr/local/bin/") {
			return "sudo pkg delete appkatalog"
		}
	case "linux":
		if strings.HasPrefix(exe, "/usr/bin/") || strings.HasPrefix(exe, "/usr/lib/") {
			for _, manager := range []struct{ program, command string }{
				{"/usr/bin/apt", "sudo apt remove appkatalog"}, {"/usr/bin/dnf", "sudo dnf remove appkatalog"},
				{"/usr/bin/pacman", "sudo pacman -R appkatalog"}, {"/usr/bin/zypper", "sudo zypper remove appkatalog"},
			} {
				if _, err := os.Stat(manager.program); err == nil {
					return manager.command
				}
			}
		}
	}
	return ""
}
