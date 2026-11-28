package service

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/sign"
)

// DefaultRegistry is an edition's own registry (Options.Default): its base
// URL and root key, added with its directory followed (spec 2.4).
type DefaultRegistry struct {
	URL, Root string
}

// followLocked follows registry's directory when it is followed (spec
// 2.4): every registry it lists and this daemon has not (nor the user
// declined) is added, enabled, its root the directory's, Via the
// directory; those it added and the directory no longer lists are removed.
// It returns the IDs added, to refresh (refreshListed). Under the lock.
func (thisRef *Service) followLocked(state *registryState, loaded *loadedRegistry) []string {
	if !state.Follow || loaded == nil {
		return nil
	}
	listed := map[string]bool{}
	var added []string
	for _, entry := range loaded.verified.Body.Directory {
		listed[entry.ID] = true
		if slices.Contains(thisRef.registries.Declined, entry.ID) {
			continue
		}
		known := false
		for _, existing := range thisRef.registries.Registries {
			if existing.ID == entry.ID || existing.URL == entry.URL {
				known = true
				break
			}
		}
		if known {
			continue
		}
		if config := thisRef.brandConfig; config != nil && !config.UserRegistries && thisRef.brandRegistry("", entry.URL) == nil {
			continue // the brand allows only its own registries (brandAllowsAdding, under the lock)
		}
		if rules := thisRef.machineRules(); rules != nil && !rules.RegistryAllowed(entry.ID) {
			continue
		}
		if _, err := sign.ParseIDPublic(entry.Root); err != nil {
			continue
		}
		thisRef.registries.Registries = append(thisRef.registries.Registries,
			&registryState{ID: entry.ID, URL: entry.URL, Enabled: true, Root: entry.Root, Via: state.ID})
		added = append(added, entry.ID)
		thisRef.options.Log("info", fmt.Sprintf("registry %s: added, listed by %s's directory", entry.ID, state.ID))
	}
	before := len(thisRef.registries.Registries)
	thisRef.registries.Registries = slices.DeleteFunc(thisRef.registries.Registries, func(other *registryState) bool {
		if other.Via != state.ID || listed[other.ID] {
			return false
		}
		delete(thisRef.loaded, other.ID)
		thisRef.options.Log("info", fmt.Sprintf("registry %s: removed, %s's directory lists it no more", other.ID, state.ID))
		return true
	})
	if len(added) > 0 || len(thisRef.registries.Registries) != before {
		thisRef.save("registries.json")
	}
	return added
}

// refreshListed reads the registries a directory just added, each on its
// own goroutine (callers hold the lock).
func (thisRef *Service) refreshListed(ids []string) {
	for _, id := range ids {
		go thisRef.refresh(thisRef.jobs.ctx, id)
	}
}

// addDefault adds the edition's own registry once, its directory followed
// (spec 2.4); until it can be read it is tried at each refresh. One the
// user added already counts; removed after, it is not added again.
func (thisRef *Service) addDefault(ctx context.Context) {
	thisRef.lock.Lock()
	wanted := thisRef.options.Default.URL != "" && !thisRef.registries.DefaultAdded && !thisRef.options.System
	thisRef.lock.Unlock()
	if !wanted {
		return
	}
	_, err := thisRef.AddRegistry(ctx, akapi.AddRegistryRequest{URL: thisRef.options.Default.URL, Key: thisRef.options.Default.Root, Follow: true})
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	switch {
	case err == nil, isRefusal(err):
	case strings.Contains(err.Error(), "is added already"):
		// added by hand already: followed from now on
		for _, state := range thisRef.registries.Registries {
			if state.URL == strings.TrimSuffix(thisRef.options.Default.URL, "/")+"/" {
				state.Follow = true
			}
		}
	default:
		thisRef.options.Log("warning", fmt.Sprintf("the edition's registry %s: not added yet: %v", thisRef.options.Default.URL, err))
		return
	}
	thisRef.registries.DefaultAdded = true
	thisRef.save("registries.json")
}
