package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"goframework.io/cliflags"
)

// TestPositionals: the operands are cliflags' positional arguments
// (goframework R144), interleaved with flags and globals GNU-style; run's
// arguments for the app follow "--".
func TestPositionals(t *testing.T) {
	for _, c := range []struct {
		args []string
		want any
	}{
		{[]string{"install", "codemodify.net/commander@1.0", "--use"}, &installFlags{App: "codemodify.net/commander@1.0", Use: true}},
		{[]string{"--daemon", "unix:///x", "use", "a", "1.0"}, &useFlags{App: "a", Version: "1.0"}},
		{[]string{"update", "a", "--json", "b"}, &updateFlags{Apps: []string{"a", "b"}}},
		{[]string{"search", "file", "manager"}, &searchFlags{Words: []string{"file", "manager"}}},
		{[]string{"registry", "add", "https://r.example/", "--key=-k"}, &registryAddFlags{URL: "https://r.example/", Key: "-k"}},
		{[]string{"registry", "remove", "acme"}, &registryIDFlags{ID: "acme"}},
		{[]string{"registry", "refresh"}, &registryRefreshFlags{}},
		{[]string{"run", "x/y", "--", "--flag", "z", "help"}, &runFlags{App: "x/y", Args: []string{"--flag", "z", "help"}}},
		{[]string{"pin", "a", "1.0", "/site"}, &pinFlags{App: "a", Version: "1.0", Dir: "/site"}},
		{[]string{"policy", "a", "hold"}, &policyFlags{App: "a", Policy: "hold"}},
		{[]string{"remote", "token", "laptop", "--role", "manage"}, &remoteTokenFlags{Name: "laptop", Role: "manage"}},
	} {
		inv, err := cliflags.Parse(newCLI, c.args)
		if err != nil || !reflect.DeepEqual(inv.Flags, c.want) {
			var got any
			if inv != nil {
				got = inv.Flags
			}
			t.Errorf("%q: %+v %v; want %+v", c.args, got, err, c.want)
		}
	}
	for _, args := range [][]string{{"use", "a", "1.0", "extra"}, {"use", "a"}, {"install"}, {"registry", "remove"}} {
		if _, err := cliflags.Parse(newCLI, args); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
	inv, err := cliflags.Parse(newCLI, []string{"pin", "a", "1.0", "help"})
	if err != nil || !inv.Help {
		t.Fatalf("pin a 1.0 help: %v", err)
	}
	var help bytes.Buffer
	inv.WriteHelp(&help, 100)
	for _, want := range []string{"<app> <version> [<dir>]", "Arguments"} {
		if !strings.Contains(help.String(), want) {
			t.Errorf("pin's help has no %q:\n%s", want, help.String())
		}
	}
}

func TestUsageAndNames(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run([]string{"/usr/bin/appk", "--version"}, &out, &errs); code != 0 || !strings.HasPrefix(out.String(), "appk ") {
		t.Fatalf("appk --version: %d %q", code, out.String())
	}
	out.Reset()
	if code := run([]string{"appkatalog", "install"}, &out, &errs); code == 0 {
		t.Fatal("install without an app")
	}
	if code := run([]string{"appkatalog", "nonsense"}, &out, &errs); code != 2 {
		t.Fatalf("an unknown command: %d", code)
	}
	t.Setenv("APPKATALOG_SYSTEM_SOCKET", "/nonexistent/system.sock")
	errs.Reset()
	if code := run([]string{"appkatalog", "--system", "list"}, &out, &errs); code != 5 || !strings.Contains(errs.String(), "/nonexistent/system.sock") {
		t.Fatalf("--system: the system daemon's socket: %d %s", code, errs.String())
	}
	errs.Reset()
	if code := run([]string{"appkatalog", "fleet", "join", "https://fleet.example", "--code", "X", "--key", "k"}, &out, &errs); code != 2 || !strings.Contains(errs.String(), "--system") {
		t.Fatalf("fleet join without --system: %d %s", code, errs.String())
	}
	errs.Reset()
	if code := run([]string{"appkatalog", "--daemon", "wss://host:7443/clients", "list"}, &out, &errs); code != 2 || !strings.Contains(errs.String(), "--token-file") {
		t.Fatalf("a remote daemon without a token: %d %s", code, errs.String())
	}
	errs.Reset()
	if code := run([]string{"appkatalog", "--daemon", "unix:///nonexistent/appkatalogd.sock", "list"}, &out, &errs); code != 5 {
		t.Fatalf("a daemon that does not answer: %d %s", code, errs.String())
	}
}
