package main

import (
	"reflect"
	"strings"
)

// command is a command as the operand pass knows it: its flags' type, the
// flags its operands stand for, in order, and the flag the operands past
// those go to (a line apart), for commands taking any number.
type command struct {
	flags    any
	operands []string
	rest     string
}

// rewrite turns a command line into cliflags' named flags (cliflags takes
// no positional arguments, goframework R144): each operand after the
// command's name becomes its named flag; flags are written as
// --name=value so a value starting with "-" stays a value. What follows
// "--" is kept apart (run's arguments for the app).
func rewrite(args []string) (rewritten, passed []string, err error) {
	if cut := indexOf(args, "--"); cut >= 0 {
		args, passed = args[:cut], args[cut+1:]
	}
	globalBools := boolFlags(&Globals{})
	var path, before []string
	i := 0
	// global flags may come before the command
	for i < len(args) && strings.HasPrefix(args[i], "-") {
		flag, _, hasValue := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		before = append(before, args[i])
		i++
		if !hasValue && !globalBools[flag] && i < len(args) && flag != "help" && flag != "h" && flag != "version" {
			before = append(before, args[i])
			i++
		}
	}
	for i < len(args) {
		next := strings.Join(append(path[:len(path):len(path)], args[i]), " ")
		if _, ok := commands[next]; !ok && !parents[next] {
			break
		}
		path = append(path, args[i])
		i++
	}
	spec, ok := commands[strings.Join(path, " ")]
	if !ok {
		return args, passed, nil // a parent alone, or the root: cliflags says what is missing
	}
	bools := boolFlags(spec.flags)
	for name := range globalBools {
		bools[name] = true
	}
	result := append(append([]string{}, path...), before...)
	var given []string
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
		result = append(result, "--"+flag+"="+value)
	}
	if len(given) > len(spec.operands) && spec.rest == "" {
		return nil, nil, usage("%s: an unexpected argument %q (see %s %s help)", strings.Join(path, " "), given[len(spec.operands)], program, strings.Join(path, " "))
	}
	for k, value := range given {
		if k < len(spec.operands) {
			result = append(result, "--"+spec.operands[k]+"="+value)
		}
	}
	if len(given) > len(spec.operands) {
		result = append(result, "--"+spec.rest+"="+strings.Join(given[len(spec.operands):], "\n"))
	}
	if help {
		result = append(result, "help")
	}
	return result, passed, nil
}

func indexOf(list []string, value string) int {
	for i, each := range list {
		if each == value {
			return i
		}
	}
	return -1
}

// boolFlags are the names of a flags struct's boolean flags.
func boolFlags(flags any) map[string]bool {
	result := map[string]bool{}
	if flags == nil {
		return result
	}
	kind := reflect.TypeOf(flags)
	for kind.Kind() == reflect.Pointer {
		kind = kind.Elem()
	}
	for i := range kind.NumField() {
		if field := kind.Field(i); field.Type.Kind() == reflect.Bool {
			result[field.Tag.Get("flagName")] = true
			if short := field.Tag.Get("flagShortName"); short != "" {
				result[short] = true
			}
		}
	}
	return result
}

// lines splits a flag's value given a line apart.
func lines(value string) []string {
	var result []string
	for _, line := range strings.Split(value, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			result = append(result, line)
		}
	}
	return result
}
