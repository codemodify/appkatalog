package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestRewrite(t *testing.T) {
	for _, c := range []struct {
		args, want, passed []string
	}{
		{[]string{"install", "codemodify.net/commander@1.0", "--use"}, []string{"install", "--use", "--app=codemodify.net/commander@1.0"}, nil},
		{[]string{"--json", "list", "--installed"}, []string{"list", "--json", "--installed"}, nil},
		{[]string{"--daemon", "unix:///x", "use", "a", "1.0"}, []string{"use", "--daemon", "unix:///x", "--app=a", "--version-to-use=1.0"}, nil},
		{[]string{"update", "a", "b", "--json"}, []string{"update", "--json", "--apps=a\nb"}, nil},
		{[]string{"registry", "add", "https://r.example/", "--key", "-k"}, []string{"registry", "add", "--key=-k", "--url=https://r.example/"}, nil},
		{[]string{"run", "x/y", "--", "--flag", "z"}, []string{"run", "--app=x/y"}, []string{"--flag", "z"}},
		{[]string{"pin", "a", "1.0", "help"}, []string{"pin", "--app=a", "--pin-version=1.0", "help"}, nil},
	} {
		got, passed, err := rewrite(c.args)
		if err != nil || !reflect.DeepEqual(got, c.want) || !reflect.DeepEqual(passed, c.passed) {
			t.Errorf("%q: %q %q %v; want %q %q", c.args, got, passed, err, c.want, c.passed)
		}
	}
	if _, _, err := rewrite([]string{"use", "a", "1.0", "extra"}); err == nil {
		t.Error("an extra argument passed")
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
