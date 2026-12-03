package main

import (
	"strings"
	"testing"

	"github.com/codemodify/appkatalog/akapi"
)

// A runtime (spec 2.5): its badges, not removable while needed; an app
// says what it needs.
func TestRuntimeWords(t *testing.T) {
	needed := akapi.Row{ID: "appkatalog.net/cef", Runtime: true, Installed: []string{"156.0.28"}, Active: "156.0.28", NeededBy: []string{"App Katalog"}}
	var texts []string
	for _, each := range badges(needed) {
		texts = append(texts, each.text)
	}
	if strings.Join(texts, "|") != "Runtime|Needed by App Katalog" {
		t.Fatalf("badges %q", texts)
	}
	if !required(needed) {
		t.Fatal("a needed runtime is offered for removal")
	}
	needed.NeededBy = nil
	if required(needed) {
		t.Fatal("a runtime nothing needs is not removable")
	}
	if got := requiresText(akapi.Row{Requires: []string{"CEF 156.0.28 or later"}}); !strings.HasPrefix(got, "Needs CEF 156.0.28 or later") {
		t.Fatalf("an app's needs: %q", got)
	}
	if requiresText(akapi.Row{}) != "" {
		t.Fatal("an app needing nothing says something")
	}
}
