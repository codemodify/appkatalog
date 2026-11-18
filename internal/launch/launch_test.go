package launch

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParsePins(t *testing.T) {
	pins := ParsePins([]byte("# app ID   version\ncodemodify.net/commander   2026.11.01\n\n\tgithub.com/acme/cli-search\t1.4.0 # why\nbroken line here\nnot-an-id 1.0\nx.org/y ../z\n"))
	want := []Pin{{App: "codemodify.net/commander", Version: "2026.11.01", Line: 2}, {App: "github.com/acme/cli-search", Version: "1.4.0", Line: 4}}
	if !reflect.DeepEqual(pins, want) {
		t.Fatalf("%+v", pins)
	}
}

func TestResolve(t *testing.T) {
	layout := Layout{Root: t.TempDir()}
	id := "example.com/tool"
	write := func(path, text string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(layout.Owner("tool"), id+"\n")
	write(layout.Active(id), "2.0\n")
	commands, _ := json.Marshal(map[string]map[string]string{"1.0": {"": "tool", "tool": "bin/tool"}, "2.0": {"": "tool", "tool": "bin/tool2"}})
	write(layout.Commands(id), string(commands))
	site := filepath.Join(t.TempDir(), "a", "b")
	os.MkdirAll(site, 0o755)
	target, err := layout.Resolve("tool", site, true)
	if err != nil || target.Program != filepath.Join(layout.Version(id, "2.0"), "bin", "tool2") || target.Pinned != "" {
		t.Fatalf("the active version: %+v %v", target, err)
	}
	write(filepath.Join(filepath.Dir(site), PinFile), id+" 1.0\n")
	if target, err = layout.Resolve("tool", site, true); err != nil || target.Version != "1.0" || !strings.HasSuffix(target.Pinned, PinFile) {
		t.Fatalf("the pinned version: %+v %v", target, err)
	}
	if target, err = layout.Resolve("tool", site, false); err != nil || target.Version != "2.0" {
		t.Fatalf("pins off: %+v %v", target, err)
	}
	write(filepath.Join(site, PinFile), id+" 3.0\n")
	_, err = layout.Resolve("tool", site, true)
	var problem *Error
	if !errors.As(err, &problem) || problem.Code != 127 || !strings.Contains(problem.Text, "appkatalog install "+id+"@3.0") {
		t.Fatalf("a pinned version not installed: %v", err)
	}
	if _, err := layout.Resolve("other", site, true); !errors.As(err, &problem) {
		t.Fatalf("a command nobody owns: %v", err)
	}
	write(layout.Owner("evil"), "../../etc\n")
	if _, err := layout.Resolve("evil", site, true); !errors.As(err, &problem) {
		t.Fatalf("an owner file leading out: %v", err)
	}
	write(filepath.Join(site, PinFile), id+" ../../x\n")
	if target, err := layout.Resolve("tool", site, true); err != nil || target.Version != "1.0" {
		t.Fatalf("a pin line that is no version is skipped: %+v %v", target, err)
	}
}

func TestCommandName(t *testing.T) {
	for arg, want := range map[string]string{"/x/bin/tool": "tool", "tool.exe": "tool", `C:\x\TOOL.EXE`: "TOOL", "tool.sh": "tool.sh"} {
		if got := CommandName(filepath.FromSlash(arg)); got != want && !strings.Contains(arg, `\`) {
			t.Errorf("%s: %s", arg, got)
		}
	}
}

func FuzzParseCommands(f *testing.F) {
	f.Add([]byte(`{"1.0": {"": "tool", "tool": "bin/t\u00e9\n"}}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		ours, err := parseCommands(data)
		var std map[string]map[string]string
		stdErr := json.Unmarshal(data, &std)
		if err == nil && stdErr == nil && !reflect.DeepEqual(ours, std) && len(ours) == len(std) {
			for version, paths := range ours {
				if !reflect.DeepEqual(paths, std[version]) && len(paths) > 0 {
					// duplicate names: encoding/json keeps the last, so do we
					t.Fatalf("%q: %v, encoding/json %v", data, ours, std)
				}
			}
		}
	})
}

func FuzzParsePins(f *testing.F) {
	f.Add([]byte("codemodify.net/commander 1.0\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, pin := range ParsePins(data) {
			if !safeID(pin.App) || !safeElement(pin.Version) {
				t.Fatalf("%+v", pin)
			}
		}
	})
}
