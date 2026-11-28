package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
)

// TestEntries: one entry per command, defaults only for what was asked
// and said yes to, autostart, Remove by ID; an earlier list of files.
func TestEntries(t *testing.T) {
	home := t.TempDir()
	integration := ForHome(home)
	app := App{ID: "example.com/tool", Title: format.Text{"en": "Tool"}, Language: "en", Group: "appkatalog", Defaults: true, Handlers: true, Autostart: true,
		Commands: []Command{{Name: "tool", Shim: "/home/a b/.appkatalog/bin/tool",
			Menu:      &format.Menu{Title: format.Text{"en": "Tool", "pt-BR": "Ferramenta"}, Categories: []string{"Utility"}, Terminal: true},
			Opens:     &format.Opens{FileTypes: []format.FileType{{MIME: "application/x-tool", Extensions: []string{"tl"}, Default: "ask"}}, URLSchemes: []format.URLScheme{{Scheme: "tool"}, {Scheme: "tool-ask", Default: "ask"}}},
			Autostart: &format.Autostart{Args: []string{"--tray"}, Ask: true}},
			{Name: "tool-helper", Shim: "/x/helper"}}} // nothing to show: no entry
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	list := filepath.Join(home, ".config", "mimeapps.list")
	must(os.MkdirAll(filepath.Dir(list), 0o755))
	must(os.WriteFile(list, []byte("[Default Applications]\ntext/plain=gedit.desktop\n"), 0o644))
	ids, notes, err := integration.Install(app)
	must(err)
	if strings.Join(ids, ",") != "appkatalog-example-com-tool-tool" || len(notes) != 0 {
		t.Fatalf("ids %v notes %v", ids, notes)
	}
	entry, err := os.ReadFile(filepath.Join(home, ".local/share/applications/appkatalog-example-com-tool-tool.desktop"))
	must(err)
	for _, want := range []string{"Name=Tool", "Name[pt_BR]=Ferramenta", "Terminal=true", "Categories=Utility;", "x-scheme-handler/tool-ask"} {
		if !strings.Contains(string(entry), want) {
			t.Errorf("the entry lacks %q:\n%s", want, entry)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".config/autostart/appkatalog-example-com-tool-tool.desktop")); err != nil {
		t.Errorf("no autostart: %v", err)
	}
	defaults, _ := os.ReadFile(list)
	if !strings.Contains(string(defaults), "application/x-tool=appkatalog-example-com-tool-tool.desktop") || !strings.Contains(string(defaults), "x-scheme-handler/tool-ask=") ||
		strings.Contains(string(defaults), "x-scheme-handler/tool=") || !strings.Contains(string(defaults), "text/plain=gedit.desktop") {
		t.Errorf("mimeapps.list:\n%s", defaults)
	}
	integration.Remove(ids)
	defaults, _ = os.ReadFile(list)
	if strings.Contains(string(defaults), "appkatalog-") || !strings.Contains(string(defaults), "text/plain=gedit.desktop") {
		t.Errorf("mimeapps.list after Remove:\n%s", defaults)
	}
	if _, err := os.Stat(filepath.Join(home, ".local/share/applications/appkatalog-example-com-tool-tool.desktop")); !os.IsNotExist(err) {
		t.Error("the entry stays")
	}
	// a list an earlier appkatalog kept: its own files' paths
	old := filepath.Join(home, ".local/share/applications/appkatalog-example-com-old-old.desktop")
	other := filepath.Join(home, ".local/share/applications/someone-else.desktop")
	must(os.MkdirAll(filepath.Dir(old), 0o755)) // the last Remove may take the empty folder away (goframework R418)
	must(os.WriteFile(old, []byte("[Desktop Entry]\n"), 0o644))
	must(os.WriteFile(other, []byte("[Desktop Entry]\n"), 0o644))
	integration.Remove([]string{old, other, "mimeapps.list:" + list + "\x00x=y"})
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("the earlier file stays")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("another program's file removed")
	}
}
