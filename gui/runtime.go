package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/link"
	desktopweb "goframework.io/desktop-web"
)

// The GUI ships without CEF where it is fat (spec 2.5): CEF is a runtime
// App Katalog installs once on the machine, shared by every fat app. At a
// start without it (an OS package installed, its first start before
// `appkatalog setup`), the GUI asks the daemon for what it needs (what the
// daemon would fetch by itself as soon as a registry lists it) and waits,
// saying so on its standard error, then starts its window.

// runtimeWait is how long the GUI waits for its runtime at a start.
const runtimeWait = 10 * time.Minute

// ensureRuntime gets the renderer's runtime when desktop-web finds none;
// nil when it is there (or the GUI is thin).
func ensureRuntime() error {
	if _, err := desktopweb.RuntimeFolder(); err == nil || !errors.Is(err, desktopweb.ErrNotSupported) {
		return nil
	}
	ctx, stop := context.WithTimeout(context.Background(), runtimeWait)
	defer stop()
	daemon, err := link.Connect(ctx, link.Options{Name: "appkatalog-gui", Version: Version})
	if err != nil {
		return fmt.Errorf("its web engine (CEF) is not installed, and appkatalogd could not be reached to get it: %w", err)
	}
	defer daemon.Close()
	fmt.Fprintln(os.Stderr, "appkatalog-gui: getting its web engine (CEF), once for every app needing it")
	var jobs []akapi.Job
	for {
		jobs, err = daemon.EnsureEdition(ctx)
		if err == nil || ctx.Err() != nil {
			break
		}
		// no registry lists it yet: the daemon's first start adds them
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	if err != nil {
		return fmt.Errorf("its web engine (CEF) could not be installed: %w", err)
	}
	for _, job := range jobs {
		ended, err := waitJob(ctx, daemon, job.ID)
		if err != nil {
			return err
		}
		if ended.Phase != akapi.PhaseDone {
			return fmt.Errorf("its web engine (%s %s) could not be installed: %s %s", ended.App, ended.Version, ended.Phase, ended.Error)
		}
		fmt.Fprintf(os.Stderr, "appkatalog-gui: %s %s installed\n", ended.App, ended.Version)
	}
	if _, err := desktopweb.RuntimeFolder(); err != nil {
		return fmt.Errorf("its web engine (CEF) is installed but not found: %w", err)
	}
	return nil
}

// waitJob waits for a job to end, telling its progress now and then.
func waitJob(ctx context.Context, daemon *link.Link, id string) (akapi.Job, error) {
	said := time.Now()
	for {
		jobs, err := daemon.Jobs(ctx)
		if err != nil {
			return akapi.Job{}, err
		}
		for _, job := range jobs {
			if job.ID != id {
				continue
			}
			if job.Over() {
				return job, nil
			}
			if time.Since(said) > 5*time.Second {
				said = time.Now()
				progress := job.Phase
				if job.Total > 0 {
					progress += fmt.Sprintf(" %d%%", job.Done*100/job.Total)
				}
				fmt.Fprintf(os.Stderr, "appkatalog-gui: %s %s: %s\n", job.App, job.Version, strings.TrimSpace(progress))
			}
		}
		select {
		case <-ctx.Done():
			return akapi.Job{}, fmt.Errorf("its web engine was not installed in %s", runtimeWait)
		case <-time.After(500 * time.Millisecond):
		}
	}
}
