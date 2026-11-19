package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
)

// jobs runs the jobs (spec 4.2): one at a time per app (later ones for it
// wait, "queued"), at most Settings.Downloads downloads at once; each
// cancelled through its context. Ended jobs are kept for a while, so a
// client that connects after its job ended still sees how it ended.
type jobs struct {
	service   *Service
	ctx       context.Context
	stop      context.CancelFunc
	running   sync.WaitGroup
	downloads chan struct{}

	lock      sync.Mutex
	list      []*job
	apps      map[string]*sync.Mutex
	next      int
	published time.Time
	pending   bool
}

type job struct {
	akapi.Job
	cancel context.CancelFunc
}

// keepEnded is how long an ended job stays listed.
const keepEnded = 30 * time.Minute

func newJobs(service *Service) *jobs {
	ctx, stop := context.WithCancel(context.Background())
	return &jobs{service: service, ctx: ctx, stop: stop, apps: map[string]*sync.Mutex{},
		downloads: make(chan struct{}, max(service.settings.Downloads, 1))}
}

func (thisRef *jobs) close() {
	thisRef.stop()
	thisRef.running.Wait()
}

// start queues a job for app and runs it once the app's earlier jobs
// ended; run's error ends it failed (or cancelled).
func (thisRef *jobs) start(kind, app, version string, run func(ctx context.Context, current *job) error) akapi.Job {
	thisRef.lock.Lock()
	thisRef.next++
	ctx, cancel := context.WithCancel(thisRef.ctx)
	current := &job{Job: akapi.Job{ID: strconv.Itoa(thisRef.next) + "-" + strconv.FormatInt(time.Now().UnixNano()%1e6, 36),
		App: app, Version: version, Kind: kind, Phase: akapi.PhaseQueued, Started: thisRef.service.stamp()}, cancel: cancel}
	thisRef.prune()
	thisRef.list = append(thisRef.list, current)
	appLock, ok := thisRef.apps[app]
	if !ok {
		appLock = &sync.Mutex{}
		thisRef.apps[app] = appLock
	}
	snapshot := current.Job
	thisRef.lock.Unlock()
	thisRef.publish(true)

	thisRef.running.Add(1)
	go func() {
		defer thisRef.running.Done()
		defer cancel()
		appLock.Lock()
		defer appLock.Unlock()
		err := ctx.Err()
		if err == nil {
			err = run(ctx, current)
		}
		thisRef.update(current, func(state *akapi.Job) {
			state.Ended = thisRef.service.stamp()
			switch {
			case errors.Is(err, errNothing):
				state.Phase, state.Nothing = akapi.PhaseDone, true
			case err == nil:
				state.Phase = akapi.PhaseDone
			case ctx.Err() != nil:
				state.Phase, state.Error = akapi.PhaseCancelled, "cancelled"
			default:
				state.Phase, state.Error, state.Refused = akapi.PhaseFailed, err.Error(), isRefusal(err)
			}
		}, true)
		if err != nil && !errors.Is(err, errNothing) && ctx.Err() == nil {
			thisRef.service.options.Log("warning", fmt.Sprintf("job %s (%s %s): %v", current.ID, kind, app, err))
			thisRef.lock.Lock()
			ended := current.Job
			thisRef.lock.Unlock()
			thisRef.service.failed(ended)
		}
	}()
	return snapshot
}

// errNothing ends a job done with nothing to do.
var errNothing = errors.New("nothing to do")

// prune drops jobs ended long ago; under the lock.
func (thisRef *jobs) prune() {
	kept := thisRef.list[:0]
	for _, each := range thisRef.list {
		if ended, err := time.Parse(time.RFC3339, each.Ended); err == nil && time.Since(ended) > keepEnded && len(thisRef.list) > 20 {
			continue
		}
		kept = append(kept, each)
	}
	thisRef.list = kept
}

// update changes a job's state and tells the clients: at once when now,
// else at most every 200 ms (progress).
func (thisRef *jobs) update(current *job, change func(*akapi.Job), now bool) {
	thisRef.lock.Lock()
	change(&current.Job)
	thisRef.lock.Unlock()
	thisRef.publish(now)
}

// phase moves a job to a phase.
func (thisRef *jobs) phase(current *job, phase string) {
	thisRef.update(current, func(state *akapi.Job) { state.Phase, state.Done, state.Total = phase, 0, 0 }, true)
}

// note adds what the user is to be told.
func (thisRef *jobs) note(current *job, notes ...string) {
	if len(notes) > 0 {
		thisRef.update(current, func(state *akapi.Job) { state.Notes = append(state.Notes, notes...) }, true)
	}
}

func (thisRef *jobs) publish(now bool) {
	thisRef.lock.Lock()
	if !now && time.Since(thisRef.published) < 200*time.Millisecond {
		if !thisRef.pending {
			thisRef.pending = true
			time.AfterFunc(200*time.Millisecond, func() { thisRef.publish(true) })
		}
		thisRef.lock.Unlock()
		return
	}
	thisRef.published, thisRef.pending = time.Now(), false
	state := akapi.JobsState{Jobs: thisRef.snapshot()}
	thisRef.lock.Unlock()
	if tell := thisRef.service.options.Jobs; tell != nil {
		tell(state)
	}
}

// snapshot is the jobs as the API shows them; under the lock.
func (thisRef *jobs) snapshot() []akapi.Job {
	list := make([]akapi.Job, 0, len(thisRef.list))
	for _, each := range thisRef.list {
		list = append(list, each.Job)
	}
	return list
}

// all is the jobs.
func (thisRef *jobs) all() []akapi.Job {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.snapshot()
}

// current is the ID of the app's job not ended, "" when none.
func (thisRef *jobs) current(app string) string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for _, each := range thisRef.list {
		if each.App == app && !each.Over() {
			return each.ID
		}
	}
	return ""
}

// cancel cancels a job.
func (thisRef *jobs) cancelJob(id string) (akapi.Job, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for _, each := range thisRef.list {
		if each.ID == id {
			each.cancel()
			return each.Job, nil
		}
	}
	return akapi.Job{}, fmt.Errorf("no job %s", id)
}

// download holds one of the download slots while fn runs.
func (thisRef *jobs) download(ctx context.Context, fn func() error) error {
	select {
	case thisRef.downloads <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-thisRef.downloads }()
	return fn()
}

// Jobs are the jobs.
func (thisRef *Service) Jobs(context.Context) ([]akapi.Job, error) { return thisRef.jobs.all(), nil }

// Cancel cancels a job.
func (thisRef *Service) Cancel(_ context.Context, id string) (akapi.Job, error) {
	return thisRef.jobs.cancelJob(id)
}
