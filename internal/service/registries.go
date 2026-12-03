package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
)

// loadedRegistry is a registry's last good copy: its verified index, its
// listing and its manifests, each checked against the index's hash.
type loadedRegistry struct {
	state     *registryState
	verified  registry.Verified
	listing   format.Listing
	manifests map[string]format.Parsed
	refreshed time.Time
}

// expired is whether the index has expired (no installs, no updates from
// it; installed apps keep running).
func (thisRef *loadedRegistry) expired(now time.Time) bool {
	expires, err := format.ParseTime("expires", thisRef.verified.Body.Expires)
	return err != nil || !now.Before(expires)
}

// cacheDir is a registry's cache folder.
func (thisRef *Service) cacheDir(id string) string {
	return filepath.Join(thisRef.layout.Cache(), "registries", id)
}

// loadCached reads a registry's cached copy, verified again (signatures,
// hashes; not expiry, so an expired registry still shows its apps).
func (thisRef *Service) loadCached(state *registryState) (*loadedRegistry, error) {
	if state.ID == "" || state.Root == "" {
		return nil, errors.New("not read yet")
	}
	root, err := sign.ParseIDPublic(state.Root)
	if err != nil {
		return nil, err
	}
	folder := thisRef.cacheDir(state.ID)
	data, err := os.ReadFile(filepath.Join(folder, "index.json"))
	if err != nil {
		return nil, err
	}
	verified, err := registry.VerifyIndex(data, registry.Expect{ID: state.ID, Root: root, Now: time.Unix(0, 0)})
	if err != nil {
		return nil, err
	}
	loaded := &loadedRegistry{state: state, verified: verified, manifests: map[string]format.Parsed{}}
	if listing, err := os.ReadFile(filepath.Join(folder, "listing.json")); err == nil && registry.CheckPinned(listing, verified.Body.Listing) == nil {
		loaded.listing, _ = format.ParseListing(listing)
	}
	for _, app := range verified.Body.Apps {
		data, err := os.ReadFile(filepath.Join(folder, "apps", filepath.FromSlash(app.ID)+".json"))
		if err != nil || registry.CheckPinned(data, app.Manifest) != nil {
			continue
		}
		if parsed, err := format.ParseManifest(data, app.ID); err == nil {
			loaded.manifests[app.ID] = parsed
		}
	}
	if refreshed, err := time.Parse(time.RFC3339, state.Refreshed); err == nil {
		loaded.refreshed = refreshed
	}
	return loaded, nil
}

// fetcher is a registry's fetcher.
func (thisRef *Service) fetcher(url string) (registry.Fetcher, error) {
	return registry.Open(url, thisRef.options.HTTP)
}

// fetchRegistry reads a registry: the index and its chain, then the
// listing and every manifest whose hash changed since the last copy.
func (thisRef *Service) fetchRegistry(ctx context.Context, state registryState, previous *loadedRegistry) (*loadedRegistry, error) {
	fetcher, err := thisRef.fetcher(state.URL)
	if err != nil {
		return nil, err
	}
	data, err := fetcher.Fetch(ctx, "index.json", format.MaxIndex)
	if err != nil {
		return nil, fmt.Errorf("index.json: %w", err)
	}
	expect := registry.Expect{ID: state.ID, Serial: state.Serial, Now: thisRef.now()}
	if state.Root != "" {
		if expect.Root, err = sign.ParseIDPublic(state.Root); err != nil {
			return nil, err
		}
	}
	verified, err := registry.VerifyIndex(data, expect)
	if err != nil {
		return nil, err
	}
	loaded := &loadedRegistry{verified: verified, manifests: map[string]format.Parsed{}, refreshed: thisRef.now()}
	listing, err := registry.FetchPinned(ctx, fetcher, verified.Body.Listing, format.MaxListing)
	if err != nil {
		return nil, fmt.Errorf("listing: %w", err)
	}
	if loaded.listing, err = format.ParseListing(listing); err != nil {
		return nil, err
	}
	manifests := map[string][]byte{}
	for _, app := range verified.Body.Apps {
		if previous != nil {
			if old, ok := previous.manifests[app.ID]; ok && previous.manifestRef(app.ID) == app.Manifest {
				loaded.manifests[app.ID] = old
				continue
			}
		}
		data, err := registry.FetchPinned(ctx, fetcher, app.Manifest, format.MaxManifest)
		if err != nil {
			return nil, fmt.Errorf("the manifest of %s: %w", app.ID, err)
		}
		parsed, err := format.ParseManifest(data, app.ID)
		if err != nil {
			return nil, fmt.Errorf("the manifest of %s: %w", app.ID, err)
		}
		loaded.manifests[app.ID] = parsed
		manifests[app.ID] = data
	}
	// the copy: written only once the whole is good
	folder := thisRef.cacheDir(verified.Body.Registry.ID)
	for id, data := range manifests {
		if err := writeFile(filepath.Join(folder, "apps", filepath.FromSlash(id)+".json"), data, 0o600); err != nil {
			return nil, err
		}
	}
	if err := writeFile(filepath.Join(folder, "listing.json"), listing, 0o600); err != nil {
		return nil, err
	}
	if err := writeFile(filepath.Join(folder, "index.json"), data, 0o600); err != nil {
		return nil, err
	}
	return loaded, nil
}

// manifestRef is the index's reference of an app's manifest.
func (thisRef *loadedRegistry) manifestRef(id string) format.FileRef {
	for _, app := range thisRef.verified.Body.Apps {
		if app.ID == id {
			return app.Manifest
		}
	}
	return format.FileRef{}
}

// AddRegistry adds a registry: its index read and its chain checked
// first; a registry already added (by URL or ID) is refused.
func (thisRef *Service) AddRegistry(ctx context.Context, request akapi.AddRegistryRequest) (akapi.Registry, error) {
	url := strings.TrimSpace(request.URL)
	if url != "" && !strings.HasSuffix(url, "/") {
		url += "/"
	}
	if why := thisRef.brandAllowsAdding(url); why != "" {
		return akapi.Registry{}, refused("%s", why)
	}
	state := registryState{URL: url, Enabled: true, Follow: request.Follow}
	if request.Key != "" {
		root, err := sign.ParseIDPublic(request.Key)
		if err != nil {
			return akapi.Registry{}, err
		}
		state.Root = root.String()
	}
	loaded, err := thisRef.fetchRegistry(ctx, state, nil)
	if err != nil {
		return akapi.Registry{}, err
	}
	state.ID = loaded.verified.Body.Registry.ID
	if rules := thisRef.machineRules(); rules != nil && !rules.RegistryAllowed(state.ID) {
		return akapi.Registry{}, refused("your organisation's fleet lets this machine use only the registries %s, not %s", strings.Join(rules.Registries, ", "), state.ID)
	}
	state.Root = loaded.verified.Root.String()
	state.FirstUse = loaded.verified.FirstUse
	state.Serial = loaded.verified.Body.Serial
	state.Refreshed = thisRef.stamp()
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	for _, existing := range thisRef.registries.Registries {
		if existing.ID == state.ID || existing.URL == state.URL {
			if existing.ID == state.ID && existing.URL == state.URL && existing.Root == state.Root {
				// the same registry under the same root: added already (by the
				// edition's default, an install script, the user), so done; asked
				// to follow, it follows from now on
				if request.Follow && !existing.Follow {
					existing.Follow = true
					thisRef.save("registries.json")
					if thisRef.loaded[existing.ID] == nil {
						loaded.state = existing
						thisRef.loaded[existing.ID] = loaded
					}
					thisRef.refreshListed(thisRef.followLocked(existing, thisRef.loaded[existing.ID]))
				}
				return thisRef.registryRow(existing), nil
			}
			return akapi.Registry{}, fmt.Errorf("the registry %s (%s) is added already", existing.ID, existing.URL)
		}
	}
	added := &state
	thisRef.registries.Registries = append(thisRef.registries.Registries, added)
	loaded.state = added
	thisRef.loaded[added.ID] = loaded
	if err := thisRef.save("registries.json"); err != nil {
		return akapi.Registry{}, err
	}
	if state.FirstUse {
		thisRef.options.Log("warning", fmt.Sprintf("registry %s: its root key %s was pinned at first use (no key was given)", state.ID, loaded.verified.Root.ID))
	}
	thisRef.registries.Declined = slices.DeleteFunc(thisRef.registries.Declined, func(id string) bool { return id == added.ID })
	listed := thisRef.followLocked(added, loaded)
	thisRef.refreshListed(listed)
	return thisRef.registryRow(added), nil
}

// registryRow is a registry as the API shows it; under the lock.
func (thisRef *Service) registryRow(state *registryState) akapi.Registry {
	row := akapi.Registry{ID: state.ID, URL: state.URL, Enabled: state.Enabled, Root: state.Root, FirstUse: state.FirstUse,
		Serial: state.Serial, Refreshed: state.Refreshed, Problem: state.Problem, Follow: state.Follow, Via: state.Via,
		BuiltIn: thisRef.builtIn(state)}
	if rules := thisRef.machineRules(); rules != nil && !rules.RegistryAllowed(state.ID) {
		row.Problem = "not for this machine: your organisation's fleet does not let its group use it"
	}
	if loaded, ok := thisRef.loaded[state.ID]; ok {
		row.Name = loaded.verified.Body.Registry.Name.In(thisRef.settings.Language)
		row.Expires = loaded.verified.Body.Expires
		row.Apps = len(loaded.verified.Body.Apps)
		if loaded.expired(thisRef.now()) && row.Problem == "" {
			row.Problem = "expired: no installs or updates from it until it is refreshed"
		}
	}
	return row
}

// builtIn is whether a registry is the edition's own, baked in (Options.Default).
func (thisRef *Service) builtIn(state *registryState) bool {
	defaults := thisRef.options.Default
	return defaults.URL != "" && state.URL == defaults.URL && (defaults.Root == "" || state.Root == defaults.Root)
}

// builtInLocked is why a registry cannot be removed, turned off or moved:
// the edition's own ("" when it can).
func (thisRef *Service) builtInLocked(id string) string {
	for _, state := range thisRef.registries.Registries {
		if state.ID == id && thisRef.builtIn(state) {
			return "the registry " + id + " is App Katalog's own, built in: it stays"
		}
	}
	return ""
}

// Registries are the registries, in order.
func (thisRef *Service) Registries(context.Context) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.registryRows(), nil
}

func (thisRef *Service) registryRows() []akapi.Registry {
	rows := []akapi.Registry{}
	for _, state := range thisRef.registries.Registries {
		rows = append(rows, thisRef.registryRow(state))
	}
	return rows
}

func (thisRef *Service) findRegistry(id string) (int, error) {
	for i, state := range thisRef.registries.Registries {
		if state.ID == id {
			return i, nil
		}
	}
	return -1, fmt.Errorf("no registry %q", id)
}

// RemoveRegistry removes a registry; installed apps stay ("source
// unavailable: no updates").
func (thisRef *Service) RemoveRegistry(_ context.Context, id string) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	i, err := thisRef.findRegistry(id)
	if err != nil {
		return nil, err
	}
	if why := thisRef.brandLocked(id) + thisRef.builtInLocked(id); why != "" {
		return nil, refused("%s", why)
	}
	if thisRef.registries.Registries[i].Via != "" && !slices.Contains(thisRef.registries.Declined, id) {
		thisRef.registries.Declined = append(thisRef.registries.Declined, id)
	}
	thisRef.registries.Registries = slices.Delete(thisRef.registries.Registries, i, i+1)
	delete(thisRef.loaded, id)
	os.RemoveAll(thisRef.cacheDir(id))
	return thisRef.registryRows(), thisRef.save("registries.json")
}

// EnableRegistry turns a registry on or off.
func (thisRef *Service) EnableRegistry(_ context.Context, request akapi.EnableRequest) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	i, err := thisRef.findRegistry(request.ID)
	if err != nil {
		return nil, err
	}
	if why := thisRef.brandLocked(request.ID) + thisRef.builtInLocked(request.ID); why != "" && !request.Enabled {
		return nil, refused("%s", why)
	}
	thisRef.registries.Registries[i].Enabled = request.Enabled
	return thisRef.registryRows(), thisRef.save("registries.json")
}

// MoveRegistry moves a registry in the order (an app listed by two
// registries follows the first, unless its source is set).
func (thisRef *Service) MoveRegistry(_ context.Context, request akapi.MoveRequest) ([]akapi.Registry, error) {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	i, err := thisRef.findRegistry(request.ID)
	if err != nil {
		return nil, err
	}
	if why := thisRef.builtInLocked(request.ID); why != "" {
		return nil, refused("%s", why)
	}
	moving := thisRef.registries.Registries[i]
	list := slices.Delete(thisRef.registries.Registries, i, i+1)
	position := min(max(request.Position, 0), len(list))
	thisRef.registries.Registries = slices.Insert(list, position, moving)
	return thisRef.registryRows(), thisRef.save("registries.json")
}

// Refresh reads a registry again ("" every enabled one) and waits.
func (thisRef *Service) Refresh(ctx context.Context, id string) ([]akapi.Registry, error) {
	if id == "" {
		thisRef.refreshAll(ctx)
	} else {
		thisRef.lock.Lock()
		_, err := thisRef.findRegistry(id)
		thisRef.lock.Unlock()
		if err != nil {
			return nil, err
		}
		if err := thisRef.refresh(ctx, id); err != nil {
			thisRef.lock.Lock()
			defer thisRef.lock.Unlock()
			return thisRef.registryRows(), err
		}
	}
	// what the refresh brought is applied as after the loop's (spec 4.3:
	// each refresh, on demand too): the apps on auto, appkatalog itself
	go thisRef.applyUpdates(thisRef.jobs.ctx)
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	return thisRef.registryRows(), nil
}

// applyUpdates installs the updates of the apps on auto and appkatalog's
// own, unless the refresh loop is at it already.
func (thisRef *Service) applyUpdates(ctx context.Context) {
	if !thisRef.updating.TryLock() {
		return
	}
	defer thisRef.updating.Unlock()
	thisRef.autoUpdate(ctx)
	thisRef.selfUpdate(ctx)
}

// refreshAll refreshes every enabled registry, each on its own goroutine:
// one dead registry delays nothing.
func (thisRef *Service) refreshAll(ctx context.Context) {
	thisRef.lock.Lock()
	var ids []string
	for _, state := range thisRef.registries.Registries {
		if thisRef.registryVisible(state) {
			ids = append(ids, state.ID)
		}
	}
	thisRef.lock.Unlock()
	var group sync.WaitGroup
	for _, id := range ids {
		group.Go(func() { thisRef.refresh(ctx, id) })
	}
	group.Wait()
}

// refresh reads a registry; a failure keeps the last good copy and marks
// the registry "not refreshed: <why>".
func (thisRef *Service) refresh(ctx context.Context, id string) error {
	busy, _ := thisRef.refreshing.LoadOrStore(id, &sync.Mutex{})
	busy.(*sync.Mutex).Lock()
	defer busy.(*sync.Mutex).Unlock()
	thisRef.lock.Lock()
	i, err := thisRef.findRegistry(id)
	if err != nil {
		thisRef.lock.Unlock()
		return err
	}
	state := *thisRef.registries.Registries[i]
	previous := thisRef.loaded[id]
	thisRef.lock.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	loaded, err := thisRef.fetchRegistry(ctx, state, previous)
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	i, findErr := thisRef.findRegistry(id)
	if findErr != nil {
		return findErr // removed meanwhile
	}
	current := thisRef.registries.Registries[i]
	if err != nil {
		current.Problem = "not refreshed: " + err.Error()
		thisRef.save("registries.json")
		thisRef.options.Log("warning", fmt.Sprintf("registry %s: %s", id, current.Problem))
		return err
	}
	current.Problem = ""
	current.Serial = loaded.verified.Body.Serial
	current.Refreshed = thisRef.stamp()
	loaded.state = current
	thisRef.loaded[id] = loaded
	listed := thisRef.followLocked(current, loaded)
	defer thisRef.refreshListed(listed)
	return thisRef.save("registries.json")
}

// loadNew reads the visible registries never read yet and with no problem
// (one a directory just listed, its first read still on its way), so an
// install or a search right after finds their apps; at most 30 s.
func (thisRef *Service) loadNew(ctx context.Context) {
	thisRef.lock.Lock()
	var ids []string
	for _, state := range thisRef.registries.Registries {
		if thisRef.registryVisible(state) && thisRef.loaded[state.ID] == nil && state.Problem == "" {
			ids = append(ids, state.ID)
		}
	}
	thisRef.lock.Unlock()
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var group sync.WaitGroup
	for _, id := range ids {
		group.Go(func() { thisRef.fresh(ctx, id) })
	}
	group.Wait()
}

// fresh refreshes a registry whose copy is older than ten minutes (spec
// 5.1, resolve); a failure leaves the last good copy to decide.
func (thisRef *Service) fresh(ctx context.Context, id string) {
	thisRef.lock.Lock()
	loaded := thisRef.loaded[id]
	stale := loaded == nil || thisRef.now().Sub(loaded.refreshed) > 10*time.Minute
	thisRef.lock.Unlock()
	if stale {
		thisRef.refresh(ctx, id)
	}
}

// registryVisible is whether a registry's apps are seen and refreshed: on,
// and allowed by the machine's fleet (the owner, 2026-11-19: a group sees
// only its registries); under the lock or not.
func (thisRef *Service) registryVisible(state *registryState) bool {
	if !state.Enabled {
		return false
	}
	rules := thisRef.machineRules()
	return rules == nil || rules.RegistryAllowed(state.ID)
}
