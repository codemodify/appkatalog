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
