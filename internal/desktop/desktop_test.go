package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/internal/format"
)

func TestFreedesktop(t *testing.T) {
	home := t.TempDir()
	integration := &Freedesktop{Home: home, NoTools: true}
	app := App{ID: "example.com/tool", Title: format.Text{"en": "Tool"}, Language: "en", Defaults: true, Handlers: true, Autostart: true,
		Commands: []Command{{Name: "tool", Shim: "/home/a b/.appkatalog/bin/tool",
			Menu:      &format.Menu{Title: format.Text{"en": "Tool", "pt-BR": "Ferramenta"}, Categories: []string{"Utility"}, Terminal: true},
			Opens:     &format.Opens{FileTypes: []format.FileType{{MIME: "application/x-tool", Extensions: []string{"tl"}, Default: "ask"}}, URLSchemes: []format.URLScheme{{Scheme: "tool"}, {Scheme: "tool-ask", Default: "ask"}}},
			Autostart: &format.Autostart{Args: []string{"--tray", "50%"}, Ask: true}}}}
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	list := filepath.Join(home, ".config", "mimeapps.list")
	must(os.MkdirAll(filepath.Dir(list), 0o755))
	must(os.WriteFile(list, []byte("[Default Applications]\ntext/plain=gedit.desktop\n[Added Associations]\nx=y\n"), 0o644))
	made, err := integration.Install(app)
	must(err)
	entry, err := os.ReadFile(filepath.Join(home, ".local/share/applications/appkatalog-example-com-tool-tool.desktop"))
	must(err)
	for _, want := range []string{`Exec="/home/a b/.appkatalog/bin/tool" %U`, "Name[pt_BR]=Ferramenta", "Terminal=true", "MimeType=application/x-tool;x-scheme-handler/tool;x-scheme-handler/tool-ask;", "Categories=Utility;"} {
		if !strings.Contains(string(entry), want) {
			t.Errorf("the entry lacks %q:\n%s", want, entry)
		}
	}
	autostart, err := os.ReadFile(filepath.Join(home, ".config/autostart/appkatalog-example-com-tool-tool.desktop"))
	must(err)
	if !strings.Contains(string(autostart), `Exec="/home/a b/.appkatalog/bin/tool" "--tray" "50%%"`) {
		t.Errorf("the autostart entry:\n%s", autostart)
	}
	defaults, _ := os.ReadFile(list)
	// the defaults asked for only: tool-ask's scheme, not tool's
	if !strings.Contains(string(defaults), "application/x-tool=appkatalog-example-com-tool-tool.desktop") || !strings.Contains(string(defaults), "text/plain=gedit.desktop") ||
		!strings.Contains(string(defaults), "x-scheme-handler/tool-ask=appkatalog-example-com-tool-tool.desktop") || strings.Contains(string(defaults), "x-scheme-handler/tool=") {
		t.Errorf("mimeapps.list:\n%s", defaults)
	}
	integration.Remove(made)
	defaults, _ = os.ReadFile(list)
	if string(defaults) != "[Default Applications]\ntext/plain=gedit.desktop\n[Added Associations]\nx=y\n" {
		t.Errorf("mimeapps.list after remove:\n%q", defaults)
	}
	for _, file := range made {
		if !strings.HasPrefix(file, defaultMark) {
			if _, err := os.Stat(file); !os.IsNotExist(err) {
				t.Errorf("%s stays", file)
			}
		}
	}
}
