package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/selfupdate"
)

// Self-update (spec 1.1, filled in): the edition's own app (Options.
// SelfApp) is installed and updated like any app, automatically unless
// held (by the person or the machine's fleet); once a copy newer than this
// daemon is installed and no job runs, Options.Restart is called: the
// daemon stops and becomes the copy's appkatalogd (selfupdate.Handoff).

// selfDaemon is the program the daemon hands off to.
const selfDaemon = "appkatalogd"

// selfUpdate is the refresh's last step.
func (thisRef *Service) selfUpdate(ctx context.Context) {
	id := thisRef.options.SelfApp
	if id == "" || thisRef.options.Restart == nil {
		return
	}
	thisRef.lock.Lock()
	row, ok := thisRef.row(id)
	thisRef.lock.Unlock()
	if !ok || row.Job != "" {
		return
	}
	running := thisRef.options.Version
	have := running
	if selfupdate.Newer(row.Active, have) {
		have = row.Active
	}
	held := row.Policy == akapi.PolicyHold || slices.Contains(row.Marks, "org-pinned") || thisRef.updateWait() > 0
	if !held && row.Latest != "" && selfupdate.Newer(row.Latest, have) {
		thisRef.logf("info", "updating appkatalog itself: %s to %s", have, row.Latest)
		var jobs []akapi.Job
		var err error
		if len(row.Installed) == 0 {
			var job akapi.Job
			job, err = thisRef.Install(ctx, akapi.InstallRequest{ID: id})
			jobs = []akapi.Job{job}
		} else {
			jobs, err = thisRef.Update(ctx, akapi.UpdateRequest{IDs: []string{id}})
		}
		if err != nil {
			thisRef.logf("warning", "appkatalog's own update: %v", err)
			return
		}
		for _, job := range jobs {
			if ended := thisRef.waitJob(ctx, job.ID); ended.Phase != akapi.PhaseDone {
				thisRef.logf("warning", "appkatalog's own update %s: %s %s", ended.Version, ended.Phase, ended.Error)
				return
			}
		}
	}
	thisRef.restartIfNewer(ctx)
}

// restartIfNewer calls Options.Restart when an installed copy newer than
// this daemon has an appkatalogd to hand off to, once no job runs.
func (thisRef *Service) restartIfNewer(ctx context.Context) {
	if selfupdate.Target(thisRef.layout, thisRef.options.SelfApp, selfDaemon, thisRef.options.Version) == "" {
		return
	}
	for ctx.Err() == nil {
		busy := false
		for _, job := range thisRef.jobs.all() {
			busy = busy || !job.Over()
		}
		if !busy {
			active, _ := selfupdate.Installed(thisRef.layout, thisRef.options.SelfApp)
			thisRef.logf("info", "restarting as appkatalog %s", active)
			thisRef.options.Restart()
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// waitJob waits for a job to end and gives it as it ended.
func (thisRef *Service) waitJob(ctx context.Context, id string) akapi.Job {
	for {
		for _, job := range thisRef.jobs.all() {
			if job.ID == id && job.Over() {
				return job
			}
		}
		select {
		case <-ctx.Done():
			return akapi.Job{ID: id, Phase: akapi.PhaseCancelled}
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (thisRef *Service) logf(level, text string, args ...any) {
	thisRef.options.Log(level, fmt.Sprintf(text, args...))
}

// Self is App Katalog itself (Settings' About, the CLI's self): the running
// version whatever installed it (a script, an OS package, its own app), its
// registry's newest, the runtimes installed.
func (thisRef *Service) Self(context.Context) (akapi.SelfInfo, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	info := akapi.SelfInfo{App: thisRef.options.SelfApp, Version: thisRef.options.Version, Runtimes: []akapi.SelfRuntime{}}
	if id := thisRef.options.SelfApp; id != "" {
		if row, ok := thisRef.row(id); ok {
			have := info.Version
			if selfupdate.Newer(row.Active, have) {
				have = row.Active
			}
			info.Latest = row.Latest
			info.Update = row.Latest != "" && selfupdate.Newer(row.Latest, have)
			info.Held = row.Policy == akapi.PolicyHold || slices.Contains(row.Marks, "org-pinned") || thisRef.updateWait() > 0
			info.Job = row.Job
		}
	}
	for _, id := range thisRef.knownIDs() {
		if row, ok := thisRef.row(id); ok && row.Runtime && len(row.Installed) > 0 {
			info.Runtimes = append(info.Runtimes, akapi.SelfRuntime{ID: row.ID, Title: row.Title, Version: row.Active, NeededBy: row.NeededBy})
		}
	}
	return info, nil
}

// UpdateSelf updates App Katalog now when its registry has a newer version
// and its updates are not held, then restarts it as that version.
func (thisRef *Service) UpdateSelf(ctx context.Context) (akapi.SelfInfo, error) {
	info, err := thisRef.Self(ctx)
	if err != nil || info.App == "" {
		return info, err
	}
	if !info.Update {
		return info, nil
	}
	if info.Held {
		return info, refused("App Katalog's updates are held (your hold, your organisation's pin or its update window)")
	}
	thisRef.lock.Lock()
	row, _ := thisRef.row(info.App)
	thisRef.lock.Unlock()
	var jobs []akapi.Job
	if len(row.Installed) == 0 {
		var job akapi.Job
		job, err = thisRef.Install(ctx, akapi.InstallRequest{ID: info.App})
		jobs = []akapi.Job{job}
	} else {
		jobs, err = thisRef.Update(ctx, akapi.UpdateRequest{IDs: []string{info.App}})
	}
	if err != nil {
		return info, err
	}
	go func() {
		for _, job := range jobs {
			if ended := thisRef.waitJob(context.Background(), job.ID); ended.Phase != akapi.PhaseDone {
				thisRef.logf("warning", "appkatalog's own update %s: %s %s", ended.Version, ended.Phase, ended.Error)
				return
			}
		}
		if thisRef.options.Restart != nil {
			thisRef.restartIfNewer(context.Background())
		}
	}()
	return thisRef.Self(ctx)
}
