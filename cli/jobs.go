package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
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
	for len(waiting) > 0 {
		var states []akapi.Job
		select {
		case state := <-current.jobs:
			states = state.Jobs
		case <-poll.C:
			// the events are the way; a poll covers a state that came
			// before the job was known
			api, _ := katalog()
			states, _ = api.Jobs(context.Background())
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
