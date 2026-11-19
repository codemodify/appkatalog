package e2e

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/fleetapi"
	"github.com/codemodify/appkatalog/internal/desktop"
	fleetcore "github.com/codemodify/appkatalog/internal/fleet"
	"github.com/codemodify/appkatalog/internal/launch"
	"github.com/codemodify/appkatalog/internal/service"
	"github.com/codemodify/appkatalog/internal/sign"
	appservice "goframework.io/app-as-service-w-plugins"
)

// policyOf signs a fleet policy body.
func policyOf(t *testing.T, key sign.Secret, body map[string]any) []byte {
	t.Helper()
	data, _ := json.Marshal(body)
	signed, err := fleetcore.SignPolicy(data, key)
	must(t, err)
	return signed
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not within 60 s: %s", what)
}

// TestFleet is spec 10 and 4.7 end to end, in process: a fleet over TLS,
// a machine's system daemon enrolled with a one-time code (a user's
// daemon refuses to enrol), the fleet's registry added, a required app
// installed at the version its group pins, held there, reported to the
// fleet; a failure reported; a user's daemon applying the machine's rules
// (denied, not allowed, vouching off); a new policy pushed and applied in
// seconds; a required app not removable.
func TestFleet(t *testing.T) {
	w := newWorld(t)
	w.publish(w.release(app{name: "hello", version: "1.0", seq: 1, menu: true}), w.release(app{name: "greet", version: "1.0", seq: 1}))
	w.now = w.now.Add(time.Minute)
	w.publish(w.release(app{name: "hello", version: "2.0", seq: 2, menu: true}))
	// another registry, which the machine's group may not use
	elsewhere := newWorldWith(t, "other.example", "elsewhere.example")
	elsewhere.publish(elsewhere.release(app{name: "tool", version: "1.0", seq: 1}))

	// the fleet
	policyKey, _ := sign.Generate()
	ctx, cancel := context.WithCancel(background)
	t.Cleanup(cancel)
	fleet, err := fleetcore.New(ctx, fleetcore.Config{State: filepath.Join(t.TempDir(), "fleet"), Key: policyKey.Public().String()})
	must(t, err)
	t.Cleanup(func() { fleet.Close(background) })
	machines := fleet.Clients()
	server := httptest.NewUnstartedServer(nil)
	handler, err := fleet.Handler(server.Listener.Addr().String(), nil, machines) // the machines' Handler made before Start
	must(t, err)
	server.Config.Handler = handler
	must(t, machines.Start(ctx, appservice.Info{Name: "appkatalog-fleet", Version: "test"}, nil))
	t.Cleanup(func() { machines.Stop(background) })
	server.StartTLS()
	t.Cleanup(server.Close)
	admin := fleetcore.Admin{Fleet: fleet}
	expires := w.now.Add(30 * 24 * time.Hour).Format(time.RFC3339)
	first := map[string]any{"fleet": "acme-it", "serial": 1, "issued": w.now.Format(time.RFC3339), "expires": expires,
		"sources": []any{map[string]any{"id": w.registryID, "url": w.url, "root": w.rootKey()}},
		"groups": map[string]any{
			"*":     map[string]any{"registries": []string{w.registryID}, "required": []any{map[string]any{"app": "example.com/hello", "scope": "system"}}, "deny": map[string]any{"apps": []string{"example.com/greet"}}, "user_installs": "allowed-only", "allow": map[string]any{"publishers": []string{}, "apps": []string{"example.com/hello"}}, "vouched": "off"},
			"build": map[string]any{"pinned": []any{map[string]any{"app": "example.com/hello", "version": "1.0"}}},
		}}
	_, err = admin.Push(background, policyOf(t, policyKey, first))
	must(t, err)
	code, err := admin.NewCode(background, fleetapi.CodeRequest{Groups: []string{"build"}})
	must(t, err)

	// the machine's system daemon
	root := filepath.Join(t.TempDir(), "system")
	policyFile := filepath.Join(root, "policy.json")
	home := t.TempDir()
	everyoneDesktop := t.TempDir()
	system, err := service.New(service.Options{System: true, Layout: launch.Layout{Root: root}, PolicyFile: policyFile, Home: home,
		Shim: writeShim(t), HTTP: noNetwork, Downloads: noNetwork, GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" },
		Desktop: desktop.ForSystemRoot(everyoneDesktop), Version: "test"})
	must(t, err)
	t.Cleanup(system.Close)
	go system.FleetLoop(ctx)
	// offline: the publisher's key pinned by hand (the policy turns
	// vouching off)
	_, err = system.AcceptKey(background, akapi.AcceptRequest{Publisher: w.publisherID, Key: w.publisherKey()})
	must(t, err)

	// a user's daemon may not enrol; the code is good once
	user := newDaemon(t, nil)
	if _, err := user.s.FleetJoin(background, akapi.FleetJoinRequest{URL: server.URL, Code: code.Code, Key: code.Key}); err == nil || !strings.Contains(err.Error(), "system daemon") {
		t.Fatalf("a user's daemon enrolled: %v", err)
	}
	if _, err := system.FleetJoin(background, akapi.FleetJoinRequest{URL: server.URL, Code: "AAA-BBB-CCC", Key: code.Key}); err == nil {
		t.Fatal("an unknown code enrolled")
	}
	status, err := system.FleetJoin(background, akapi.FleetJoinRequest{URL: server.URL, Code: code.Code, Key: code.Key})
	if err != nil || !status.Enrolled || status.Fleet != "acme-it" || strings.Join(status.Groups, ",") != "build" {
		t.Fatalf("enrolled: %+v %v", status, err)
	}

	// the registry added, hello installed at 1.0 (pinned for build), held
	waitFor(t, "hello 1.0 installed and active", func() bool {
		rows, _ := system.Catalogue(background, akapi.Filter{Installed: true})
		return len(rows) == 1 && rows[0].Active == "1.0" && strings.Contains(strings.Join(rows[0].Marks, " "), "org-pinned")
	})
	rows, _ := system.Catalogue(background, akapi.Filter{Installed: true})
	if !strings.Contains(strings.Join(rows[0].Marks, " "), "required") || rows[0].Update {
		t.Fatalf("the required, pinned row: %+v", rows[0])
	}
	if _, err := system.Remove(background, akapi.RemoveRequest{ID: "example.com/hello"}); err == nil {
		t.Fatal("a required app removed")
	}
	if _, err := os.Stat(filepath.Join(root, "bin", "hello")); err != nil {
		t.Fatalf("the system's shim: %v", err)
	}
	if info, err := os.Stat(filepath.Join(root, "apps", "example.com", "hello", "1.0")); err != nil || info.Mode().Perm()&0o005 != 0o005 {
		t.Fatalf("the version open to every user: %v %v", err, info.Mode())
	}
	// its menu entry is every user's (system-desktop-entries' System scope)
	entry, err := os.ReadFile(filepath.Join(everyoneDesktop, "usr", "local", "share", "applications", desktop.EntryID("example.com/hello", "hello")+".desktop"))
	if err != nil || !strings.Contains(string(entry), filepath.Join(root, "bin", "hello")) {
		t.Fatalf("the system-wide menu entry: %v\n%s", err, entry)
	}

	// the fleet hears the report, then a failure
	waitFor(t, "the report", func() bool {
		list, _ := admin.Machines(background, fleetapi.MachineFilter{Group: "build"})
		return len(list) == 1 && len(list[0].Inventory.Apps) == 1 && list[0].Inventory.Apps[0].Active == "1.0" && list[0].Inventory.Serial == 1
	})
	job, err := system.Install(background, akapi.InstallRequest{ID: "example.com/hello", Version: "9.9"})
	must(t, err)
	_ = job
	waitFor(t, "the failure reported", func() bool {
		list, _ := admin.Machines(background, fleetapi.MachineFilter{Failing: true})
		return len(list) == 1 && list[0].Failures[0].App == "example.com/hello"
	})

	// a user's daemon on the machine applies its rules
	userRules := service.MachineRules(policyFile)
	other, err := service.New(service.Options{Layout: launch.Layout{Root: filepath.Join(user.home, ".appkatalog2")}, Home: user.home, Shim: writeShim(t),
		HTTP: noNetwork, Downloads: noNetwork, GOOS: "linux", GOARCH: "amd64", OSVersion: func() string { return "6.12.1" },
		Desktop: desktop.ForHome(user.home), MachineRules: userRules, SystemApps: service.SystemApps(filepath.Join(root, "state", service.EveryoneFile))})
	must(t, err)
	t.Cleanup(other.Close)
	// the group's registries only: the fleet's source added for the user,
	// another registry refused
	go other.RefreshLoop(ctx)
	waitFor(t, "the fleet's registry added for the user", func() bool {
		registries, _ := other.Registries(background)
		return len(registries) == 1 && registries[0].ID == w.registryID
	})
	if _, err := other.AddRegistry(background, akapi.AddRegistryRequest{URL: elsewhere.url, Key: elsewhere.rootKey()}); err == nil || !strings.Contains(err.Error(), "only the registries "+w.registryID) {
		t.Fatalf("a registry the group may not use added: %v", err)
	}
	// the app installed for everyone: in the user's list, read-only
	rows, _ = other.Catalogue(background, akapi.Filter{Installed: true})
	if len(rows) != 1 || rows[0].ID != "example.com/hello" || rows[0].Active != "1.0" || !strings.Contains(strings.Join(rows[0].Marks, " "), "system") || rows[0].Update {
		t.Fatalf("the app installed for everyone, as the user sees it: %+v", rows)
	}
	if _, err := other.Remove(background, akapi.RemoveRequest{ID: "example.com/hello"}); err == nil || !strings.Contains(err.Error(), "installed for everyone") {
		t.Fatalf("a user removed an app installed for everyone: %v", err)
	}
	if _, err := other.SetPolicy(background, akapi.PolicyRequest{ID: "example.com/hello", Policy: akapi.PolicyAuto}); err == nil || !strings.Contains(err.Error(), "installed for everyone") {
		t.Fatalf("a user changed the policy of an app installed for everyone: %v", err)
	}
	if status, _ := other.Fleet(background); !status.Managed || status.Enrolled || status.Fleet != "acme-it" {
		t.Fatalf("the user's daemon's fleet: %+v", status)
	}
	wait := func(s *service.Service, request akapi.InstallRequest) akapi.Job {
		job, err := s.Install(background, request)
		must(t, err)
		var ended akapi.Job
		waitFor(t, "the job", func() bool {
			jobs, _ := s.Jobs(background)
			for _, each := range jobs {
				if each.ID == job.ID && each.Over() {
					ended = each
					return true
				}
			}
			return false
		})
		return ended
	}
	refusedWith(t, wait(other, akapi.InstallRequest{ID: "example.com/greet"}), "denies example.com/greet")
	refusedWith(t, wait(other, akapi.InstallRequest{ID: "example.com/hello"}), "pinned at 1.0 by your organisation")
	refusedWith(t, wait(other, akapi.InstallRequest{ID: "example.com/hello", Version: "1.0"}), "vouched: off")

	// a new policy: no pin, auto updates; applied within seconds
	second := first
	second["serial"] = 2
	second["groups"] = map[string]any{"*": map[string]any{"required": []any{map[string]any{"app": "example.com/hello", "scope": "system"}},
		"updates": map[string]any{"mode": "auto"}}}
	pushed, err := admin.Push(background, policyOf(t, policyKey, second))
	if err != nil || pushed.Serial != 2 {
		t.Fatalf("pushed: %+v %v", pushed, err)
	}
	if _, err := admin.Push(background, policyOf(t, policyKey, first)); err == nil {
		t.Fatal("an older serial pushed")
	}
	waitFor(t, "policy 2 applied", func() bool {
		status, _ := system.Fleet(background)
		rows, _ := system.Catalogue(background, akapi.Filter{Installed: true})
		return status.Serial == 2 && len(rows) == 1 && rows[0].Policy == akapi.PolicyAuto && rows[0].Update
	})
	if data, _ := os.ReadFile(policyFile); strings.Contains(string(data), "user_installs") {
		t.Fatalf("the users' rules after policy 2: %s", data)
	}
}

// writeShim is a stand-in shim program.
func writeShim(t *testing.T) string {
	shim := filepath.Join(t.TempDir(), "appkatalog-shim")
	must(t, os.WriteFile(shim, []byte("#!/bin/sh\nexit 0\n"), 0o755))
	return shim
}
