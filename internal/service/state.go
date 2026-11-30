package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/sign"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// The state files (spec 4.1), each written whole and atomically (a
// temporary file synced and renamed over the old), 0600 in folders 0700.

// installedState is state/installed.json.
type installedState struct {
	Apps map[string]*installedApp `json:"apps"`
}

type installedApp struct {
	ID string `json:"id"`
	// Source is the registry the app's updates follow.
	Source  string `json:"source,omitempty"`
	Channel string `json:"channel,omitempty"`
	Policy  string `json:"policy,omitempty"`
	Hold    string `json:"hold,omitempty"`
	Active  string `json:"active"`
	// App is the app record as verified at the last install, for an app
	// whose registry is gone.
	App json.RawMessage `json:"app,omitempty"`
	// Versions installed, by version.
	Versions map[string]*installedVersion `json:"versions"`
	// Desktop are the files the active version's desktop integration made.
	Desktop []string `json:"desktop,omitempty"`
	// Defaults and Autostart: what the user said yes to.
	Defaults  bool `json:"defaults,omitempty"`
	Handlers  bool `json:"handlers,omitempty"`
	Autostart bool `json:"autostart,omitempty"`
	// Auto: a runtime installed for an app (or App Katalog), removed when
	// nothing needs it (spec 2.5); Links are the links its active version
	// is shown at.
	Auto  bool     `json:"auto,omitempty"`
	Links []string `json:"links,omitempty"`
}

type installedVersion struct {
	Seq       int64  `json:"seq"`
	Installed string `json:"installed"`
	Registry  string `json:"registry,omitempty"`
	Size      int64  `json:"size"`
	// Release is the release record as verified, and its signature.
	Release   json.RawMessage `json:"release"`
	Signature sign.Signature  `json:"signature"`
	// Icon is the PNG the daemon made of the release's icon, in the cache
	// (its SHA-256), "" when it has none.
	Icon string `json:"icon,omitempty"`
}

// registriesState is state/registries.json.
type registriesState struct {
	Registries []*registryState `json:"registries"`
	// Declined are listed registries the user removed: a directory does
	// not add them again (spec 2.4).
	Declined []string `json:"declined,omitempty"`
	// DefaultAdded says the edition's default registry (Options.Default)
	// was added once: removed by the user, it is not added again.
	DefaultAdded bool `json:"default_added,omitempty"`
}

type registryState struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	Root      string `json:"root"`
	FirstUse  bool   `json:"first_use,omitempty"`
	Serial    int64  `json:"serial,omitempty"`
	Refreshed string `json:"refreshed,omitempty"`
	Problem   string `json:"problem,omitempty"`
	// Follow says its directory is followed (spec 2.4): the registries it
	// lists are added; Via is the registry whose directory added this one.
	Follow bool   `json:"follow,omitempty"`
	Via    string `json:"via,omitempty"`
}

// trustState is state/trust.json.
type trustState struct {
	Publishers map[string]*pinnedPublisher `json:"publishers"`
}

type pinnedPublisher struct {
	Keys   []format.ProofKey `json:"keys"`
	Pinned string            `json:"pinned"`
	// Vouched is the registry whose index vouched for the keys pinned
	// first (the proof location could not be read); empty: the proof
	// location, or the user.
	Vouched string `json:"vouched,omitempty"`
	// Checked is when the proof location was last read.
	Checked string `json:"checked,omitempty"`
	// ProofError is why the proof location could not be read the last
	// time it was tried ("" when it was read).
	ProofError string `json:"proof_error,omitempty"`
	// VouchedChecked is when the vouching registry checked the keys at the
	// proof location (its index's word).
	VouchedChecked string `json:"vouched_checked,omitempty"`
	// KeyMissing: the proof location, last read, lists none of the pinned
	// keys.
	KeyMissing bool `json:"key_missing,omitempty"`
	// Revoked are keys the publisher revoked.
	Revoked []format.RevokedOwn `json:"revoked,omitempty"`
	// Changed is a key the proof shows that no signed rotation reaches.
	Changed *format.ProofKey `json:"changed,omitempty"`
	// Tried is when the proof location was last tried, read or not: it is
	// tried again a day later (spec 3.2).
	Tried string `json:"tried,omitempty"`
	// Places are the further places the proof file listed when last read,
	// as last checked (spec 3.2a).
	Places []placeCheck `json:"places,omitempty"`
}

// placeCheck is a further place's last check: Checked when it proved the
// publisher, Problem why not; neither: not checked yet.
type placeCheck struct {
	Place   string `json:"place"`
	Checked string `json:"checked,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// pinsState is state/pins.json.
type pinsState struct {
	Pins []pinRecord `json:"pins"`
}

type pinRecord struct {
	Dir     string `json:"dir"`
	App     string `json:"app"`
	Version string `json:"version"`
}

// readState reads a state file into value; a missing file leaves value
// as it is; a file that does not read is moved aside (as vfs-statefile
// does) and value is left as it is.
func readState(path string, value any) (problem error, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, value); err != nil {
		aside := path + ".damaged-" + time.Now().UTC().Format("20060102T150405Z")
		if renameErr := os.Rename(path, aside); renameErr != nil {
			return nil, fmt.Errorf("%s does not read (%v) and could not be moved aside: %w", path, err, renameErr)
		}
		return fmt.Errorf("%s did not read (%v): moved to %s, starting anew", path, err, aside), nil
	}
	return nil, nil
}

// writeState writes value to path whole, atomically, 0600.
func writeState(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return disk.WriteFile(path, append(data, '\n'), vfs.Mode(0o600))
}

// writeFile writes data to path whole, atomically, with mode.
func writeFile(path string, data []byte, mode fs.FileMode) error {
	folders := fs.FileMode(0o700)
	if mode&0o044 != 0 { // a file others may read: folders they may enter
		folders = 0o755
	}
	if err := os.MkdirAll(filepath.Dir(path), folders); err != nil {
		return err
	}
	return disk.WriteFile(path, data, vfs.Mode(mode))
}
