package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"

	"github.com/codemodify/appkatalog/akapi"
)

// fakeKatalog is appkatalogd as the view tests need it: rows and details
// kept in memory, every call written down; the methods the TUI does not
// call are the embedded interface's (nil: a call panics, and fails the
// test).
type fakeKatalog struct {
	akapi.Katalog
	lock       sync.Mutex
	rows       []akapi.Row
	details    map[string]akapi.Details
	registries []akapi.Registry
	settings   akapi.Settings
	publishers []akapi.Publisher
	calls      []string
	filters    []akapi.Filter
	fleet      akapi.FleetStatus
	brand      akapi.BrandInfo
}

func newFake() *fakeKatalog {
	return &fakeKatalog{
		rows: []akapi.Row{
			{ID: "example.com/zeta", Title: "Zeta", Summary: "Searches files", Latest: "1.4.0", Size: 3_100_000, Registries: []string{"test.example"}},
			{ID: "codemodify.net/commander", Title: "Commander", Latest: "2026.11.18", Installed: []string{"2026.11.01"}, Active: "2026.11.01",
				Update: true, Approved: true, Registries: []string{"test.example"}, Command: "commander", Menu: true, Icon: "icon1"},
			{ID: "example.com/hello", Title: "Hello", Publisher: "example.com", PublisherName: "Example", Latest: "2.0", Installed: []string{"1.0", "2.0"}, Active: "2.0", Registries: []string{"test.example"},
				Command: "hello", Menu: true, Channel: "stable", Policy: akapi.PolicyNotify, Source: "test.example"},
			{ID: "example.com/old", Title: "Old Tool", Installed: []string{"2.1.0"}, Active: "2.1.0", Marks: []string{"yanked", "source-unavailable"}},
		},
		details: map[string]akapi.Details{
			"example.com/hello": {
				Description: "# Hello\n\nSays **hello**.\n\n<script>alert(1)</script>\n\nAnd <b>goodbye</b>.", License: "MIT", Links: map[string]string{"home": "https://example.com"},
				Channels: []string{"stable", "beta"}, Key: "pinned", Data: []string{"~/.config/hello"}, DataSize: 12_000_000,
				Screenshots: []akapi.Picture{{Media: "shot1", Caption: "Screen 1"}, {Media: "shot2", Caption: "Screen 2"}},
				Permissions: []string{"network", "files-home"},
				Trust: akapi.Publisher{ID: "example.com", Pinned: "2026-11-01T10:00:00Z", Vouched: "test.example", Keys: []akapi.Key{{ID: "c381b7bf54214131"}},
					Proof: "https://example.com/.well-known/appkatalog.json", ProofError: "proof host unreachable: no such host", VouchedChecked: "2026-10-30T09:00:00Z",
					Places: []akapi.Place{{Place: "github.com/example", URL: "https://raw.githubusercontent.com/example/wellknown/HEAD/appkatalog.json", State: "failed", Problem: "different key"}}},
				Versions: []akapi.VersionInfo{
					{Version: "1.0", Seq: 1, Channels: []string{"stable"}, State: "installed", Runs: true, Size: 1000, Notes: "the first"},
					{Version: "2.0", Seq: 2, Channels: []string{"stable"}, State: "active", Runs: true, Size: 2000},
					{Version: "3.0-beta", Seq: 3, Channels: []string{"beta"}, State: "available", Runs: true, Size: 3000},
				},
			},
		},
		registries: []akapi.Registry{{ID: "test.example", Name: "Test", URL: "file:///registry/", Enabled: true, Root: "abc123:ed25519:xyz", Apps: 4,
			Refreshed: "2026-11-18T10:00:00Z", Expires: "2026-11-25T10:00:00Z"}},
		brand:      akapi.BrandInfo{Name: "appkatalog", PoweredBy: true, UserRegistries: true},
		settings:   akapi.Settings{Language: "en", CheckHours: 6, Policy: akapi.PolicyNotify, CacheMB: 2048},
		publishers: []akapi.Publisher{{ID: "example.com", Keys: []akapi.Key{{ID: "k1"}}, Pinned: "2026-11-01T10:00:00Z", Vouched: "test.example"}},
	}
}

func (thisRef *fakeKatalog) note(format string, args ...any) {
	thisRef.calls = append(thisRef.calls, fmt.Sprintf(format, args...))
}

// called says a call was made (its words, as note wrote them).
func (thisRef *fakeKatalog) called(call string) bool {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return slices.Contains(thisRef.calls, call)
}

func (thisRef *fakeKatalog) setRow(id string, change func(*akapi.Row)) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for index := range thisRef.rows {
		if thisRef.rows[index].ID == id {
			change(&thisRef.rows[index])
		}
	}
}

func (thisRef *fakeKatalog) Catalogue(_ context.Context, filter akapi.Filter) ([]akapi.Row, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.filters = append(thisRef.filters, filter)
	var rows []akapi.Row
	for _, row := range thisRef.rows {
		text := strings.ToLower(row.ID + " " + row.Title)
		if filter.Installed && len(row.Installed) == 0 || filter.Words != "" && !strings.Contains(text, strings.ToLower(filter.Words)) ||
			filter.Registry != "" && !slices.Contains(row.Registries, filter.Registry) {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (thisRef *fakeKatalog) App(_ context.Context, id string) (akapi.Details, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for _, row := range thisRef.rows {
		if row.ID == id {
			details := thisRef.details[id]
			details.Row = row
			if details.Versions == nil {
				details.Versions = []akapi.VersionInfo{}
			}
			return details, nil
		}
	}
	return akapi.Details{}, errors.New("no app " + id)
}

func (thisRef *fakeKatalog) Install(_ context.Context, request akapi.InstallRequest) (akapi.Job, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("install %s %s", request.ID, request.Version)
	thisRef.note("answers defaults=%v handlers=%v autostart=%v", request.Defaults, request.Handlers, request.Autostart)
	return akapi.Job{ID: "j-install", App: request.ID, Kind: "install", Phase: akapi.PhaseQueued}, nil
}

func (thisRef *fakeKatalog) Update(_ context.Context, request akapi.UpdateRequest) ([]akapi.Job, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if request.All {
		thisRef.note("update all")
	} else {
		thisRef.note("update %s", strings.Join(request.IDs, ","))
	}
	return nil, nil
}

func (thisRef *fakeKatalog) Remove(_ context.Context, request akapi.RemoveRequest) (akapi.Job, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("remove %s %s data=%v", request.ID, request.Version, request.Data)
	return akapi.Job{}, nil
}

func (thisRef *fakeKatalog) SetActive(_ context.Context, request akapi.SetActiveRequest) (akapi.SetActiveResult, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("active %s %s", request.ID, request.Version)
	return akapi.SetActiveResult{Held: true}, nil
}

func (thisRef *fakeKatalog) SetPolicy(_ context.Context, request akapi.PolicyRequest) (akapi.Row, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("policy %s %s %s", request.ID, request.Policy, request.Hold)
	return akapi.Row{}, nil
}

func (thisRef *fakeKatalog) SetChannel(_ context.Context, request akapi.ChannelRequest) (akapi.Row, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("channel %s %s", request.ID, request.Channel)
	return akapi.Row{}, nil
}

func (thisRef *fakeKatalog) Registries(context.Context) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return slices.Clone(thisRef.registries), nil
}

func (thisRef *fakeKatalog) AddRegistry(_ context.Context, request akapi.AddRegistryRequest) (akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("add %s key=%s", request.URL, request.Key)
	registry := akapi.Registry{ID: "second.example", Name: "Second", URL: request.URL, Enabled: true}
	thisRef.registries = append(thisRef.registries, registry)
	return registry, nil
}

func (thisRef *fakeKatalog) EnableRegistry(_ context.Context, request akapi.EnableRequest) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("enable %s %v", request.ID, request.Enabled)
	for index := range thisRef.registries {
		if thisRef.registries[index].ID == request.ID {
			thisRef.registries[index].Enabled = request.Enabled
		}
	}
	return slices.Clone(thisRef.registries), nil
}

func (thisRef *fakeKatalog) RemoveRegistry(_ context.Context, id string) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("remove registry %s", id)
	return slices.Clone(thisRef.registries), nil
}

func (thisRef *fakeKatalog) Refresh(_ context.Context, id string) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("refresh %s", id)
	return slices.Clone(thisRef.registries), nil
}

func (thisRef *fakeKatalog) Settings(context.Context) (akapi.Settings, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.settings, nil
}

func (thisRef *fakeKatalog) SetSettings(_ context.Context, settings akapi.Settings) (akapi.Settings, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("settings check=%d cache=%d policy=%s", settings.CheckHours, settings.CacheMB, settings.Policy)
	thisRef.settings = settings
	return settings, nil
}

func (thisRef *fakeKatalog) Cancel(_ context.Context, id string) (akapi.Job, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("cancel %s", id)
	return akapi.Job{}, nil
}

func (thisRef *fakeKatalog) Trust(context.Context) ([]akapi.Publisher, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return slices.Clone(thisRef.publishers), nil
}

func (thisRef *fakeKatalog) AcceptKey(_ context.Context, request akapi.AcceptRequest) (akapi.Publisher, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("accept %s %s", request.Publisher, request.Key)
	return akapi.Publisher{}, nil
}

func (thisRef *fakeKatalog) Storage(context.Context) (akapi.Storage, error) {
	return akapi.Storage{Apps: 1_400_000_000, Old: 310_000_000, Cache: 412_000_000}, nil
}

func (thisRef *fakeKatalog) EnsureEdition(context.Context) ([]akapi.Job, error) {
	return nil, nil
}
func (thisRef *fakeKatalog) ClearCache(context.Context) (akapi.Storage, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	thisRef.note("clear cache")
	return akapi.Storage{Apps: 1_400_000_000, Old: 310_000_000}, nil
}

func (thisRef *fakeKatalog) Media(_ context.Context, id string) ([]byte, error) {
	picture := image.NewNRGBA(image.Rect(0, 0, 64, 40))
	for y := range 40 {
		for x := range 64 {
			picture.SetNRGBA(x, y, color.NRGBA{R: uint8(len(id) * 20), G: 120, B: 200, A: 255})
		}
	}
	var out bytes.Buffer
	png.Encode(&out, picture)
	return out.Bytes(), nil
}

func (thisRef *fakeKatalog) Fleet(context.Context) (akapi.FleetStatus, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.fleet, nil
}

func (thisRef *fakeKatalog) Brand(context.Context) (akapi.BrandInfo, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.brand, nil
}

func (thisRef *fakeKatalog) Self(context.Context) (akapi.SelfInfo, error) {
	return akapi.SelfInfo{App: "appkatalog.net/appkatalog", Version: "2026.12.02", Latest: "2026.12.02", Runtimes: []akapi.SelfRuntime{}}, nil
}
