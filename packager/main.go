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
	"reflect"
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
	normalised, err := operands(args)
	if err != nil {
		return report(err, 2)
	}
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

// spec is a command as the operand pass knows it: its flags' type, the
// flags its operands stand for, in order, and the flags that may be
// repeated.
type spec struct {
	flags    any
	operands []string
	lists    []string
}

// operands rewrites a command line for cliflags, which takes named flags
// only (goframework R144: no positional arguments): each operand after
// the command's name becomes its named flag (--dir=..., --build=...), and
// a list flag given several times becomes one flag of its values, a line
// apart. Flags are written as --name=value, so a value starting with "-"
// stays a value.
func operands(args []string) ([]string, error) {
	var path []string
	i := 0
	for i < len(args) {
		next := strings.Join(append(path[:len(path):len(path)], args[i]), " ")
		if _, ok := specs[next]; !ok && !parents[next] {
			break
		}
		path = append(path, args[i])
		i++
	}
	command, ok := specs[strings.Join(path, " ")]
	if !ok {
		return args, nil // a parent alone, or the root: cliflags says what is missing
	}
	bools := boolFlags(command.flags)
	result := append([]string{}, path...)
	var given []string
	lists := map[string][]string{}
	var listOrder []string
	help := false
	rest := args[i:]
	for j := 0; j < len(rest); j++ {
		token := rest[j]
		if token == "help" && j == len(rest)-1 {
			help = true
			continue
		}
		if !strings.HasPrefix(token, "-") || token == "-" {
			given = append(given, token)
			continue
		}
		flag, value, hasValue := strings.Cut(strings.TrimLeft(token, "-"), "=")
		if !hasValue && !bools[flag] && j+1 < len(rest) {
			value, hasValue = rest[j+1], true
			j++
		}
		if !hasValue {
			result = append(result, token)
			continue
		}
		if contains(command.lists, flag) {
			if _, seen := lists[flag]; !seen {
				listOrder = append(listOrder, flag)
			}
			lists[flag] = append(lists[flag], value)
			continue
		}
		result = append(result, "--"+flag+"="+value)
	}
	if len(given) > len(command.operands) {
		return nil, usage("%s: an unexpected argument %q (see %s %s help)", strings.Join(path, " "), given[len(command.operands)], name, strings.Join(path, " "))
	}
	for k, value := range given {
		result = append(result, "--"+command.operands[k]+"="+value)
	}
	for _, flag := range listOrder {
		result = append(result, "--"+flag+"="+strings.Join(lists[flag], "\n"))
	}
	if help {
		result = append(result, "help")
	}
	return result, nil
}

func contains(list []string, value string) bool {
	for _, each := range list {
		if each == value {
			return true
		}
	}
	return false
}

// boolFlags are the names of a flags struct's boolean flags, which take
// no value after them.
func boolFlags(flags any) map[string]bool {
	result := map[string]bool{}
	kind := reflect.TypeOf(flags)
	for kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	for i := range kind.NumField() {
		if field := kind.Field(i); field.Type.Kind() == reflect.Bool {
			result[field.Tag.Get("flagName")] = true
		}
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
