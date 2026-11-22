package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/akapi"
	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	httpclient "goframework.io/networking-http-client"
)

// A branded edition (spec 8.5): its brand baked into the programs
// (Options.Brand), its signed config (the first one baked, newer ones
// fetched from config_url, accepted only when signed by the baked brand
// key with a higher serial): the brand's registries (locked ones never
// removed or turned off), whether users may add others, and a policy the
// user's settings are made at least as strict as. What people see (name,
// logo, colours, About, the credit) the UIs take from Brand.

func (thisRef *Service) brandConfigFile() string {
	return filepath.Join(thisRef.layout.State(), "brand-config.json")
}

// loadBrand takes the newest valid config: the one fetched before, else
// the baked one; under no lock (at start).
func (thisRef *Service) loadBrand() {
	brand := thisRef.options.Brand
	if brand == nil {
		return
	}
	var best *format.BrandConfigBody
	if brand.Config != nil {
		if body, err := format.ParseBrandConfig(*brand.Config, *brand); err == nil {
			best = &body
		} else {
			thisRef.options.Log("warning", "the brand's baked config: "+err.Error())
		}
	}
	if data, err := os.ReadFile(thisRef.brandConfigFile()); err == nil {
		var doc format.SignedDoc
		if json.Unmarshal(data, &doc) == nil {
			if body, err := format.ParseBrandConfig(doc, *brand); err == nil && (best == nil || body.Serial > best.Serial) {
				best = &body
			}
		}
	}
	thisRef.brandConfig = best
	thisRef.settings = thisRef.clamp(thisRef.settings)
}

// clamp makes settings at least as strict as the brand's policy.
func (thisRef *Service) clamp(settings akapi.Settings) akapi.Settings {
	if thisRef.brandConfig == nil {
		return settings
	}
	policy := thisRef.brandConfig.Policy
	if policy.Install == "approved" {
		settings.Install = "approved"
	}
	if policy.KeyChange == "refuse" {
		settings.KeyChange = "refuse"
	}
	if policy.Vouched == "off" {
		settings.Vouched = "off"
	}
	if policy.Yanked == "refuse" {
		settings.Yanked = "refuse"
	}
	if !policy.HTTPMirrors {
		settings.HTTPMirrors = false
	}
	if policy.MaxUnpacked != "" {
		if cap, err := format.MegaBytes(policy.MaxUnpacked); err == nil && (settings.MaxUnpackedMB <= 0 || settings.MaxUnpackedMB > cap) {
			settings.MaxUnpackedMB = cap
		}
	}
	for _, key := range policy.ApprovalKeys {
		if strings.Contains(key, ":") && !slices.Contains(settings.ApprovalKeys, key) {
			settings.ApprovalKeys = append(settings.ApprovalKeys, key)
		}
	}
	return settings
}

// brandRegistry is the brand's registry at url, nil when none.
func (thisRef *Service) brandRegistry(id, at string) *format.BrandRegistry {
	if thisRef.brandConfig == nil {
		return nil
	}
	for i, each := range thisRef.brandConfig.Registries {
		if id != "" && each.ID == id || at != "" && strings.TrimSuffix(each.URL, "/") == strings.TrimSuffix(at, "/") {
			return &thisRef.brandConfig.Registries[i]
		}
	}
	return nil
}

// brandAllowsAdding says why the brand refuses a registry the user adds,
// "" when it does not.
func (thisRef *Service) brandAllowsAdding(at string) string {
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	if thisRef.brandConfig == nil || thisRef.brandConfig.UserRegistries || thisRef.brandRegistry("", at) != nil {
		return ""
	}
	return "this edition's brand allows only its own registries"
}

// brandLocked says why the brand refuses removing or turning off a
// registry, "" when it does not; under the lock.
func (thisRef *Service) brandLocked(id string) string {
	if found := thisRef.brandRegistry(id, ""); found != nil && found.Locked {
		return "the registry " + id + " is this edition's brand's own: it stays"
	}
	return ""
}

// applyBrand adds the brand's registries the user lacks (turned off when
// the brand says so).
func (thisRef *Service) applyBrand(ctx context.Context) {
	thisRef.lock.Lock()
	config := thisRef.brandConfig
	have := map[string]bool{}
	for _, state := range thisRef.registries.Registries {
		have[state.ID] = true
	}
	thisRef.lock.Unlock()
	if config == nil {
		return
	}
	for _, each := range config.Registries {
		if have[each.ID] {
			continue
		}
		if _, err := thisRef.AddRegistry(ctx, akapi.AddRegistryRequest{URL: each.URL, Key: each.Root.ID + ":" + each.Root.Public}); err != nil {
			thisRef.options.Log("warning", fmt.Sprintf("the brand's registry %s: %v", each.ID, err))
			continue
		}
		if each.Enabled != nil && !*each.Enabled {
			thisRef.EnableRegistry(ctx, akapi.EnableRequest{ID: each.ID, Enabled: false})
		}
	}
}

// fetchBrandConfig reads the brand's config_url and takes a newer config
// signed by the brand key.
func (thisRef *Service) fetchBrandConfig(ctx context.Context) {
	brand := thisRef.options.Brand
	if brand == nil || brand.ConfigURL == "" {
		return
	}
	var data []byte
	location, err := url.Parse(brand.ConfigURL)
	if err == nil && location.Scheme == "file" {
		data, err = os.ReadFile(registry.LocalPath(location))
	} else if err == nil {
		fetch, cancel := context.WithTimeout(ctx, time.Minute)
		data, _, err = httpclient.Get(fetch, thisRef.options.HTTP, brand.ConfigURL, format.MaxPolicy)
		cancel()
	}
	if err != nil {
		thisRef.options.Log("warning", "the brand's config: "+err.Error())
		return
	}
	var doc format.SignedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		thisRef.options.Log("warning", "the brand's config: "+err.Error())
		return
	}
	body, err := format.ParseBrandConfig(doc, *brand)
	if err != nil {
		thisRef.options.Log("warning", "the brand's config refused: "+err.Error())
		return
	}
	thisRef.lock.Lock()
	if thisRef.brandConfig != nil && body.Serial <= thisRef.brandConfig.Serial {
		thisRef.lock.Unlock()
		return
	}
	thisRef.brandConfig = &body
	thisRef.settings = thisRef.clamp(thisRef.settings)
	thisRef.save("settings.json")
	thisRef.lock.Unlock()
	writeFile(thisRef.brandConfigFile(), data, 0o600)
	thisRef.options.Log("info", fmt.Sprintf("the brand's config %d", body.Serial))
	thisRef.applyBrand(ctx)
}

// Brand is the edition's brand, for the UIs.
func (thisRef *Service) Brand(context.Context) (akapi.BrandInfo, error) {
	brand := thisRef.options.Brand
	if brand == nil {
		return akapi.BrandInfo{Name: "App Katalog", PoweredBy: true, UserRegistries: true}, nil
	}
	thisRef.lock.Lock()
	defer thisRef.lock.Unlock()
	lang := thisRef.settings.Language
	info := akapi.BrandInfo{ID: brand.ID, Name: brand.Name.In(lang), About: brand.About.In(lang), PoweredBy: brand.PoweredBy == nil || *brand.PoweredBy,
		UserRegistries: true, Logo: thisRef.options.BrandLogo}
	if brand.Colours != nil {
		info.Accent, info.AccentDark = brand.Colours.Accent, brand.Colours.AccentDark
	}
	if config := thisRef.brandConfig; config != nil {
		info.Serial, info.UserRegistries = config.Serial, config.UserRegistries
		for _, each := range config.Registries {
			if each.Locked {
				info.Locked = append(info.Locked, each.ID)
			}
		}
	}
	return info, nil
}
