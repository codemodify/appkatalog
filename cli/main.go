// Command appkatalog is appkatalog's command line (spec 7), also run as
// appk (the same program under a second name). Every action the daemon
// offers, scriptable: --json writes one JSON document on standard output
// (job events as JSON lines), errors as JSON on standard error.
//
// Exit codes: 0 done; 1 failed; 2 bad usage; 3 nothing to do (already
// installed, no updates); 4 refused by policy or trust; 5 the daemon
// unreachable; 130 cancelled (Ctrl+C cancels the job, then exits).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/link"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	"goframework.io/cliflags"
)

// Version is the CLI's version; a release sets it with -ldflags
// "-X main.Version=...".
var Version = "0.1.0"

// program is the name the CLI was called by: appkatalog or appk.
var program = "appkatalog"

// Globals are the flags every command takes.
type Globals struct {
	JSON        bool   `flagName:"json" flagDescription:"Write one JSON document (job events as JSON lines)"`
	Daemon      string `flagName:"daemon" flagDescription:"The daemon's address (default: this user's, started when not running)"`
	TokenFile   string `flagName:"token-file" flagDescription:"A remote daemon's token file (with --daemon wss://host:port/clients)"`
	Fingerprint string `flagName:"fingerprint" flagDescription:"A remote daemon's certificate fingerprint, sha256:<hex> (appkatalog remote status shows it there)"`
	System      bool   `flagName:"system" flagDescription:"Act on the system daemon: system-wide installs, the fleet (an administrator)"`
}

// exitError ends the CLI with a code.
type exitError struct {
	code int
	err  error
}

func (thisRef *exitError) Error() string { return thisRef.err.Error() }
func (thisRef *exitError) Unwrap() error { return thisRef.err }

func exit(code int, format string, args ...any) error {
	return &exitError{code: code, err: fmt.Errorf(format, args...)}
}

func usage(format string, args ...any) error { return exit(2, format, args...) }

func main() {
	selfupdate.HandoffUser("appkatalog", Version)
	os.Exit(run(os.Args, os.Stdout, os.Stderr))
}

// session is one run's connection, output and flags.
type session struct {
	ctx     context.Context
	stdout  io.Writer
	stderr  io.Writer
	globals *Globals
	link    *link.Link
	jobs    chan akapi.JobsState
}

var current *session

// run runs the CLI with args (args[0] its name) and gives its exit code.
func run(args []string, stdout, stderr io.Writer) int {
	program = filepath.Base(args[0])
	if strings.EqualFold(filepath.Ext(program), ".exe") {
		program = program[:len(program)-4]
	}
	if program != "appk" {
		program = "appkatalog"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	current = &session{ctx: ctx, stdout: stdout, stderr: stderr, globals: &Globals{}}
	defer func() {
		if current.link != nil {
			current.link.Close()
		}
	}()
	if len(args) == 2 && (args[1] == "--version" || args[1] == "-version") {
		fmt.Fprintf(stdout, "%s %s\n", program, Version)
		return 0
	}
	invocation, err := cliflags.Parse(newCLI, args[1:])
	if err != nil {
		var cliError *cliflags.Error
		if errors.As(err, &cliError) && cliError.Kind == cliflags.MissingCommand {
			if help, helpErr := cliflags.Parse(newCLI, append(args[1:len(args):len(args)], "help")); helpErr == nil {
				help.WriteHelp(stderr, 0)
			}
		}
		return report(usage("%v", err))
	}
	if invocation.Help {
		invocation.WriteHelp(stdout, 0)
		return 0
	}
	if globals, ok := invocation.Globals.(*Globals); ok {
		current.globals = globals
	}
	if strings.HasPrefix(current.globals.Daemon, "wss://") && current.globals.TokenFile == "" {
		return report(usage("a remote daemon takes --token-file (appkatalog remote token on that machine)"))
	}
	if current.globals.System && current.globals.Daemon == "" {
		current.globals.Daemon = link.SystemAddress()
	}
	return report(invocation.Run())
}

// report writes err and gives its exit code.
func report(err error) int {
	if err == nil {
		return 0
	}
	code := 1
	var exited *exitError
	if errors.As(err, &exited) {
		code = exited.code
	} else if errors.Is(err, link.ErrUnreachable) {
		code = 5
	}
	if code == 0 || err.Error() == "" {
		return code
	}
	if current.globals.JSON {
		json.NewEncoder(current.stderr).Encode(map[string]any{"error": err.Error(), "code": code})
	} else {
		fmt.Fprintf(current.stderr, "%s: %v\n", program, err)
	}
	return code
}

// connect connects to the daemon once.
func (thisRef *session) connect() (*link.Link, error) {
	if thisRef.link != nil {
		return thisRef.link, nil
	}
	thisRef.jobs = make(chan akapi.JobsState, 1)
	token := ""
	if thisRef.globals.TokenFile != "" {
		data, err := os.ReadFile(thisRef.globals.TokenFile)
		if err != nil {
			return nil, err
		}
		token = strings.TrimSpace(string(data))
	}
	connection, err := link.Connect(thisRef.ctx, link.Options{Address: thisRef.globals.Daemon, Name: program, Version: Version,
		Token: token, Fingerprint: thisRef.globals.Fingerprint,
		Jobs: func(state akapi.JobsState) {
			select { // the newest only
			case <-thisRef.jobs:
			default:
			}
			thisRef.jobs <- state
		}})
	if err != nil {
		return nil, err
	}
	thisRef.link = connection
	return connection, nil
}

// lost is closed once the connection to the daemon is over (nil without
// one).
func (thisRef *session) lost() <-chan struct{} {
	if thisRef.link == nil {
		return nil
	}
	return thisRef.link.Done()
}

// katalog is the daemon's API.
func katalog() (akapi.Katalog, error) {
	connection, err := current.connect()
	if err != nil {
		return nil, err
	}
	return connection.Katalog, nil
}

// out writes a value: as JSON with --json, else text.
func out(value any, text func(io.Writer)) error {
	if current.globals.JSON {
		encoder := json.NewEncoder(current.stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}
	text(current.stdout)
	return nil
}

// appArg is an app argument: a full ID, or a bare name exactly one known
// app has; "@<version>" or "#<channel>" after it.
type appArg struct {
	ID, Version, Channel string
}

func parseApp(text string, resolve bool) (appArg, error) {
	var arg appArg
	name := text
	if cut := strings.LastIndexByte(name, '@'); cut > 0 {
		name, arg.Version = name[:cut], name[cut+1:]
	} else if cut := strings.LastIndexByte(name, '#'); cut > 0 {
		name, arg.Channel = name[:cut], name[cut+1:]
	}
	if name == "" {
		return arg, usage("an app: <publisher>/<name>[@version|#channel], or a name exactly one known app has")
	}
	arg.ID = name
	if !resolve {
		return arg, nil
	}
	api, err := katalog()
	if err != nil {
		return arg, err
	}
	found, err := api.Find(current.ctx, name)
	if err != nil {
		return arg, err
	}
	switch {
	case len(found) == 1:
		if found[0] != name {
			fmt.Fprintf(current.stderr, "%s: %s is %s\n", program, name, found[0])
		}
		arg.ID = found[0]
	case len(found) == 0 && strings.Contains(name, "/"):
		arg.ID = name // the daemon says what it knows of it
	case len(found) == 0:
		return arg, exit(1, "no known app is named %s (search: %s search %s)", name, program, name)
	default:
		return arg, usage("%s names several apps; give the full ID: %s", name, strings.Join(found, ", "))
	}
	return arg, nil
}
