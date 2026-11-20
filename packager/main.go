// Command appkatalog-packager packages an app for appkatalog (spec 8):
// init, check, build, sign and verify a release; make keys, proof files
// and rotation statements; keep a company's own static registry folder
// (add, approve, yank, revoke, build the signed index, check it as a
// client does); release does check, build, sign and, with --to, a
// self-hosted one-app registry in one non-interactive step for any CI.
//
// It never asks a question: missing data fails naming the field. Exit
// status 0 done, 1 failed, 2 bad usage; errors go to standard error, one
// line each.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/codemodify/appkatalog/internal/brand"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/selfupdate"
	"goframework.io/cliflags"
)

// version is the packager's version, set at build time
// (-ldflags "-X main.version=...").
var version = "dev"

const name = "appkatalog-packager"

func main() {
	// a branded edition's packager builds its self_app's releases (spec 1.1)
	format.AllowOwnApp(selfupdate.App(brand.Baked()))
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// usageError is bad usage: exit status 2.
type usageError struct{ text string }

func (thisRef *usageError) Error() string { return thisRef.text }

func usage(text string, args ...any) error { return &usageError{text: fmt.Sprintf(text, args...)} }

// run runs the packager with args, and gives its exit status.
func run(args []string, stdout, stderr io.Writer) int {
	report := func(err error, status int) int {
		for line := range strings.SplitSeq(strings.TrimRight(err.Error(), "\n"), "\n") {
			fmt.Fprintf(stderr, "%s: %s\n", name, line)
		}
		return status
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-version") {
		fmt.Fprintf(stdout, "%s %s\n", name, version)
		return 0
	}
	normalised := joinLists(args)
	build := func() (*cliflags.Command, error) { return newCLI(stdout) }
	invocation, err := cliflags.Parse(build, normalised)
	if err != nil {
		var cliError *cliflags.Error
		if errors.As(err, &cliError) && cliError.Kind == cliflags.MissingCommand {
			if help, helpErr := cliflags.Parse(build, append(normalised, "help")); helpErr == nil {
				help.WriteHelp(stderr, 0)
			}
		}
		return report(err, 2)
	}
	if invocation.Help {
		if err := invocation.WriteHelp(stdout, 0); err != nil {
			return report(err, 1)
		}
		return 0
	}
	if err := invocation.Run(); err != nil {
		var bad *usageError
		if errors.As(err, &bad) {
			return report(err, 2)
		}
		return report(err, 1)
	}
	return 0
}

// joinLists gives a command line with each list flag of its command
// (lists) given once, its values a line apart, where it was first given:
// cliflags' flags are scalar, a repeated one its last value. The rest is
// cliflags' own, positional arguments included (goframework R144); the
// pass ends at "--".
func joinLists(args []string) []string {
	path := 0
	for path < len(args) && path < 2 && !strings.HasPrefix(args[path], "-") {
		path++
		if !parents[args[0]] {
			break
		}
	}
	listed := lists[strings.Join(args[:path], " ")]
	if len(listed) == 0 {
		return args
	}
	result := append([]string{}, args[:path]...)
	at := map[string]int{}
	for i := path; i < len(args); i++ {
		token := args[i]
		if token == "--" {
			return append(result, args[i:]...)
		}
		flag, value, hasValue := strings.Cut(strings.TrimLeft(token, "-"), "=")
		if !strings.HasPrefix(token, "-") || !slices.Contains(listed, flag) {
			result = append(result, token)
			continue
		}
		if !hasValue {
			if i+1 == len(args) {
				result = append(result, token) // cliflags says the value is missing
				continue
			}
			i++
			value = args[i]
		}
		if k, seen := at[flag]; seen {
			result[k] += "\n" + value
			continue
		}
		at[flag] = len(result)
		result = append(result, "--"+flag+"="+value)
	}
	return result
}

// splitList is a list flag's values: one a line, or comma-separated.
func splitList(value string, commas bool) []string {
	var result []string
	for line := range strings.SplitSeq(value, "\n") {
		parts := []string{line}
		if commas {
			parts = strings.Split(line, ",")
		}
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				result = append(result, part)
			}
		}
	}
	return result
}
