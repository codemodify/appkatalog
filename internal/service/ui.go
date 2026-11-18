package service

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	markdown "goframework.io/codecs-text-markdown"
)

// What the UIs need beyond the CLI's (spec 6): the catalogue's state (a
// revision that grows at each change, the updates waiting, the problems),
// the pictures as PNGs the daemon made, the markdown as safe HTML.

// changed tells the clients that the catalogue changed: at most every 100
// ms, the state computed after the change; safe under the lock.
func (thisRef *Service) changed() {
	select {
	case thisRef.dirty <- struct{}{}:
	default:
	}
}

// publishCatalogue runs until the service closes: each change becomes a
// new catalogue state.
func (thisRef *Service) publishCatalogue(done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-thisRef.dirty:
		}
		select {
		case <-done:
			return
		case <-time.After(100 * time.Millisecond):
		}
		state := thisRef.catalogueState()
		if tell := thisRef.options.Catalogue; tell != nil {
			tell(state)
		}
	}
}

// revision counts the catalogue's changes.
var revision atomic.Int64

// CatalogueState is the catalogue's state now.
func (thisRef *Service) CatalogueState() akapi.CatalogueState { return thisRef.catalogueState() }

func (thisRef *Service) catalogueState() akapi.CatalogueState {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	state := akapi.CatalogueState{Revision: revision.Add(1), Problems: []akapi.Problem{}}
	for _, id := range thisRef.knownIDs() {
		if row, ok := thisRef.row(id); ok {
			if row.Update {
				state.Updates++
			}
			for _, mark := range row.Marks {
				if mark == "revoked" {
					state.Problems = append(state.Problems, akapi.Problem{Kind: "revoked", Subject: id,
						Text: row.Title + ": a version you have was marked dangerous by its registry. Remove it in its details."})
				}
			}
		}
	}
	for _, registry := range thisRef.registries.Registries {
		if registry.Enabled && registry.Problem != "" {
			name := registry.ID
			if loaded, ok := thisRef.loaded[registry.ID]; ok {
				if text := loaded.verified.Body.Registry.Name.In(thisRef.settings.Language); text != "" {
					name = text
				}
			}
			state.Problems = append(state.Problems, akapi.Problem{Kind: "registry", Subject: registry.ID,
				Text: name + " could not be refreshed: " + strings.TrimPrefix(registry.Problem, "not refreshed: ") + "; showing the last good copy."})
		}
	}
	for _, id := range sortedKeys(thisRef.trust.Publishers) {
		if pin := thisRef.trust.Publishers[id]; pin.Changed != nil {
			state.Problems = append(state.Problems, akapi.Problem{Kind: "key-changed", Subject: id, Text: id + ": " + keyChanged + " Updates from it stop until you accept the new key in an app's details."})
		}
	}
	return state
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// picture is where a picture a registry lists comes from.
type picture struct {
	image format.Image
	urls  []string
	base  format.URLContext
}

// findPicture finds the picture whose SHA-256 is id in the registries'
// manifests (icons and screenshots, publisher-signed) and listings;
// under the lock.
func (thisRef *Service) findPicture(id string) (picture, bool) {
	for _, state := range thisRef.registries.Registries {
		loaded, ok := thisRef.loaded[state.ID]
		if !ok {
			continue
		}
		base, err := thisRef.urlContext(loaded)
		if err != nil {
			continue
		}
		for _, parsed := range loaded.manifests {
			for i := len(parsed.Releases) - 1; i >= 0; i-- {
				media := parsed.Releases[i].Media
				images := []format.Image{}
				if media.Icon != nil {
					images = append(images, *media.Icon)
				}
				for _, shot := range media.Screenshots {
					images = append(images, shot.File)
				}
				for _, image := range images {
					if image.SHA256 == id {
						return picture{image: image, urls: parsed.Manifest.Versions[i].URLs[image.Name], base: base}, true
					}
				}
			}
		}
		for _, app := range loaded.listing.Apps {
			if app.Icon != nil && app.Icon.SHA256 == id {
				return picture{image: *app.Icon, urls: app.IconURLs, base: base}, true
			}
		}
	}
	return picture{}, false
}

// Media is a picture as a PNG the daemon made of it (spec 2.3: no web
// engine or terminal ever parses publisher bytes), by its source's
// SHA-256: from the cache, else fetched from its URLs, checked against
// its signed size and SHA-256, decoded within limits and encoded again.
func (thisRef *Service) Media(ctx context.Context, id string) ([]byte, error) {
	if raw, err := hex.DecodeString(id); err != nil || len(raw) != 32 || strings.ToLower(id) != id {
		return nil, fmt.Errorf("%q is not a picture's SHA-256", id)
	}
	if data, err := os.ReadFile(thisRef.mediaFile(id)); err == nil {
		return data, nil
	}
	thisRef.lock.Lock()
	found, ok := thisRef.findPicture(id)
	thisRef.lock.Unlock()
	if !ok {
		return nil, fmt.Errorf("no picture %s in the registries", id)
	}
	if err := thisRef.fetchPicture(ctx, found); err != nil {
		return nil, err
	}
	return os.ReadFile(thisRef.mediaFile(id))
}

// fetchPicture fetches a picture from its URLs in order and keeps it.
func (thisRef *Service) fetchPicture(ctx context.Context, found picture) error {
	var problems []error
	for i, raw := range found.urls {
		location, err := format.ResolveURL("url", raw, found.base, i > 0)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		data, err := thisRef.readPicture(ctx, location, found.image.Size)
		if err == nil {
			err = thisRef.keepPicture(data, found.image)
		}
		if err == nil {
			return nil
		}
		problems = append(problems, fmt.Errorf("%s: %w", location.Redacted(), err))
	}
	if len(problems) == 0 {
		return fmt.Errorf("the picture %s has no URL", found.image.Name)
	}
	return errors.Join(problems...)
}

// pictureHTML is markdown as safe HTML (codecs-text-markdown's: no raw
// HTML, links only to http and https); the page inserts it under its CSP,
// which shows no picture from elsewhere.
func pictureHTML(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return markdown.HTML(text, markdown.GFM, markdown.HTMLOptions{AllowURL: func(destination string) bool {
		lower := strings.ToLower(destination)
		return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "#")
	}})
}

// oldVersions is the size of the installed versions that are not active.
func (thisRef *Service) oldVersions() int64 {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	var size int64
	for id, app := range thisRef.installed.Apps {
		for version := range app.Versions {
			if version == app.Active {
				continue
			}
			if n, err := folderSize(thisRef.layout.Version(id, version)); err == nil {
				size += n
			}
		}
	}
	return size
}

// dataSize is the size of an app's data folders that exist.
func (thisRef *Service) dataSize(folders []string) int64 {
	var size int64
	for _, folder := range folders {
		if expanded := thisRef.expandData(folder); expanded != "" {
			if n, err := folderSize(expanded); err == nil {
				size += n
			}
		}
	}
	return size
}

// expandData is a data folder's path on this machine, "" when it cannot
// be placed.
func (thisRef *Service) expandData(folder string) string {
	if format.CheckDataFolder("data", folder) != nil {
		return ""
	}
	return filepath.Join(thisRef.options.Home, filepath.FromSlash(strings.TrimPrefix(folder, "{home}/")))
}
