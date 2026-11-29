package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/link"
	"goframework.io/cliflags"
	line "goframework.io/terminal-progress-line"
	spec "goframework.io/terminal-progress-spec"
)

// follow follows jobs until they end, drawing their progress (one line a
// job, its phase and bytes) or, with --json, writing each change as a
// JSON line; Ctrl+C cancels them, then the CLI ends with 130. The exit
// code is the worst job's: 4 refused, 1 failed, 3 when every job had
// nothing to do.
func follow(started []akapi.Job) error {
	waiting := map[string]akapi.Job{}
	for _, job := range started {
		waiting[job.ID] = job
	}
	var display spec.Display
	tasks := map[string]spec.Task{}
	if !current.globals.JSON {
		display = line.New(spec.Options{Output: current.stderr})
		defer display.Close()
	}
	last := map[string]string{}
	show := func(job akapi.Job) {
		if current.globals.JSON {
			key := job.Phase + fmt.Sprint(job.Done/(1<<20))
			if last[job.ID] != key {
				last[job.ID] = key
				data, _ := json.Marshal(map[string]any{"job": job})
				fmt.Fprintln(current.stdout, string(data))
			}
			return
		}
		task, ok := tasks[job.ID]
		if !ok {
			title := strings.TrimSpace(job.Kind + " " + job.App)
			task = display.Add(title)
			task.Start()
			tasks[job.ID] = task
		}
		message := job.Phase
		if job.Version != "" {
			message = job.Version + "  " + job.Phase
		}
		task.Message(message)
		if job.Total > 0 {
			task.Progress(job.Done, job.Total)
		}
	}
	cancelled := false
	ended := map[string]akapi.Job{}
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	lost := current.lost()
	for len(waiting) > 0 {
		var states []akapi.Job
		select {
		case state := <-current.jobs:
			states = state.Jobs
		case <-poll.C:
			// the events are the way; a poll covers a state that came
			// before the job was known
			api, _ := katalog()
			ctx, done := context.WithTimeout(context.Background(), pollTimeout)
			states, _ = api.Jobs(ctx)
			done()
		case <-lost:
			// the connection ended under the jobs: without this the CLI
			// polled a closed connection for ever (a w11 gate run waited
			// 3 hours on one install)
			var err error
			if states, lost, err = regain(waiting); err != nil {
				return err
			}
		case <-current.ctx.Done():
			if !cancelled {
				cancelled = true
				api, _ := katalog()
				for id := range waiting {
					api.Cancel(context.Background(), id)
				}
			}
			// wait for the jobs to say they ended
			select {
			case state := <-current.jobs:
				states = state.Jobs
			case <-time.After(500 * time.Millisecond):
				api, _ := katalog()
				states, _ = api.Jobs(context.Background())
			}
		}
		for _, job := range states {
			if _, ok := waiting[job.ID]; !ok {
				continue
			}
			show(job)
			if job.Over() {
				delete(waiting, job.ID)
				ended[job.ID] = job
				if task := tasks[job.ID]; task != nil {
					switch job.Phase {
					case akapi.PhaseDone:
						task.Succeed()
					case akapi.PhaseCancelled:
						task.Skip("cancelled")
					default:
						task.Fail(fmt.Errorf("%s", job.Error))
					}
				}
			}
		}
	}
	if display != nil {
		display.Close()
	}
	code, nothing := 0, true
	var problems []string
	for _, job := range started {
		job = ended[job.ID]
		if !current.globals.JSON {
			for _, note := range job.Notes {
				fmt.Fprintf(current.stdout, "%s\n", note)
			}
			if job.Phase == akapi.PhaseDone && !job.Nothing {
				switch job.Kind {
				case "remove":
					if job.Version != "" {
						fmt.Fprintf(current.stdout, "Removed %s %s.\n", job.App, job.Version)
					} else {
						fmt.Fprintf(current.stdout, "Removed %s.\n", job.App)
					}
				default:
					fmt.Fprintf(current.stdout, "Installed %s %s.\n", job.App, job.Version)
				}
			}
		}
		if !job.Nothing {
			nothing = false
		}
		switch {
		case job.Phase == akapi.PhaseCancelled:
			code = 130
		case job.Phase == akapi.PhaseFailed && job.Refused && code != 130:
			code = 4
			problems = append(problems, job.Error)
		case job.Phase == akapi.PhaseFailed && code == 0:
			code = 1
			problems = append(problems, job.Error)
		case job.Phase == akapi.PhaseFailed:
			problems = append(problems, job.Error)
		}
	}
	if cancelled || code == 130 {
		return exit(130, "cancelled")
	}
	if code != 0 {
		return exit(code, "%s", strings.Join(problems, "\n"))
	}
	if nothing {
		return exit(3, "")
	}
	return nil
}

// pollTimeout bounds a poll of the jobs.
const pollTimeout = 30 * time.Second

// regainTries and regainPause are how often and how far apart regain dials.
var (
	regainTries = 3
	regainPause = 2 * time.Second
)

// regain connects to the daemon again after the connection ended while
// jobs ran (the daemon restarted or crashed, or did not answer its pings
// for 10 s, as when the machine stalls under load) and gives the jobs'
// states and the new connection's end. A job the daemon answering now does
// not know (it restarted, and the job with it), or a daemon that does not
// answer again, ends the CLI with an error that says so: never a wait
// without end.
func regain(waiting map[string]akapi.Job) ([]akapi.Job, <-chan struct{}, error) {
	why := current.link.Err()
	if why == nil {
		why = errors.New("closed")
	}
	running := jobNames(waiting)
	var last error
	for attempt := 0; attempt < regainTries; attempt++ {
		if current.link != nil {
			current.link.Close()
			current.link = nil
		}
		if attempt > 0 {
			select {
			case <-time.After(regainPause):
			case <-current.ctx.Done():
				return nil, nil, exit(130, "cancelled")
			}
		}
		api, err := katalog()
		if err != nil {
			last = err
			continue
		}
		ctx, done := context.WithTimeout(current.ctx, pollTimeout)
		states, err := api.Jobs(ctx)
		done()
		if err != nil {
			last = err
			continue
		}
		known := map[string]bool{}
		for _, state := range states {
			known[state.ID] = true
		}
		gone := map[string]akapi.Job{}
		for id, job := range waiting {
			if !known[id] {
				gone[id] = job
			}
		}
		if len(gone) > 0 {
			return nil, nil, exit(1, "the connection to %s ended while %s ran (%v), and the daemon answering now does not know %s: it restarted, and the job ended with it; '%s list' shows what is installed, and the command can be run again",
				link.Daemon, running, why, jobNames(gone), program)
		}
		return states, current.lost(), nil
	}
	return nil, nil, exit(1, "the connection to %s ended while %s ran (%v), and it does not answer again (%v); '%s jobs' shows the job once it does",
		link.Daemon, running, why, last, program)
}

// jobNames names jobs, "install example.com/hello" and the like.
func jobNames(jobs map[string]akapi.Job) string {
	var names []string
	for _, job := range jobs {
		names = append(names, strings.TrimSpace(job.Kind+" "+job.App))
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func jobsCommand(inv *cliflags.Invocation) error {
	flags := inv.Flags.(*jobsFlags)
	api, err := katalog()
	if err != nil {
		return err
	}
	jobs, err := api.Jobs(current.ctx)
	if err != nil {
		return err
	}
	if flags.Follow {
		var running []akapi.Job
		for _, job := range jobs {
			if !job.Over() {
				running = append(running, job)
			}
		}
		if len(running) == 0 {
			return nil
		}
		return follow(running)
	}
	return out(map[string]any{"jobs": jobs}, func(w io.Writer) {
		var rows [][]string
		for _, job := range jobs {
			progress := ""
			if job.Total > 0 {
				progress = fmt.Sprintf("%d/%d", job.Done, job.Total)
			}
			rows = append(rows, []string{job.ID, job.Kind, job.App, orDash(job.Version), job.Phase, progress, job.Error})
		}
		table(w, []string{"JOB", "KIND", "APP", "VERSION", "PHASE", "BYTES", "ERROR"}, rows)
	})
}

func cancel(inv *cliflags.Invocation) error {
	id := inv.Flags.(*cancelFlags).Job
	api, err := katalog()
	if err != nil {
		return err
	}
	job, err := api.Cancel(current.ctx, id)
	if err != nil {
		return err
	}
	return out(job, func(w io.Writer) { fmt.Fprintf(w, "Cancelling job %s (%s %s).\n", job.ID, job.Kind, job.App) })
}
