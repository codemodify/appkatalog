package pack

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/format"
	"github.com/codemodify/appkatalog/internal/registry"
	"github.com/codemodify/appkatalog/internal/sign"
	"goframework.io/vfs"
	disk "goframework.io/vfs-source-disk"
)

// The files of a registry folder.
const (
	RegistryFile = "registry.json"
	KeyringFile  = "keyring.json"
	IndexFile    = "index.json"
	lockFile     = "registry.lock"
)

// KindRegistrySource is registry.json's kind: the registry's own source
// data, which the packager's registry commands keep.
const KindRegistrySource = "appkatalog/registry-source"

// DefaultExpiry is an index's validity when the registry names none (spec
// 2.1, the owner's answer 20).
const DefaultExpiry = 168 * time.Hour

// DefaultKeyringValidity is a keyring's validity when none is given (spec
// 3.5: a year).
const DefaultKeyringValidity = 8760 * time.Hour

// RegistryInfo is who a registry is.
type RegistryInfo struct {
	ID     string
	Name   format.Text
	URL    string
	Home   string
	Expiry time.Duration
}

// registrySource is registry.json.
type registrySource struct {
	Kind   string      `json:"kind"`
	Schema int         `json:"schema"`
	ID     string      `json:"id"`
	Name   format.Text `json:"name"`
	URL    string      `json:"url"`
	Home   string      `json:"home,omitempty"`
	Expiry string      `json:"expiry"`
	// Serial is the last index's.
	Serial int64 `json:"serial"`
	// Publishers are the publishers whose proof file is kept in
	// publishers/, and when it was checked.
	Publishers map[string]string `json:"publishers"`
	Yanked     []format.Yank     `json:"yanked"`
	Revoked    format.Revoked    `json:"revoked"`
	// Named are the hash-named files an index named, and when the last
	// index naming each was issued: removed one expiry period after.
	Named map[string]string `json:"named"`
	// Directory are the registries this one lists (spec 2.4).
	Directory []format.DirectoryEntry `json:"directory,omitempty"`
}

func (thisRef registrySource) expiry() time.Duration {
	if parsed, err := time.ParseDuration(thisRef.Expiry); err == nil && parsed > 0 {
		return parsed
	}
	return DefaultExpiry
}

// formatDuration writes a duration as the index does: "168h".
func formatDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

func stamp(when time.Time) string { return when.UTC().Truncate(time.Second).Format(time.RFC3339) }

func nowOr(when time.Time) time.Time {
	if when.IsZero() {
		when = time.Now()
	}
	return when.UTC().Truncate(time.Second)
}

// folder is a registry folder open, locked against the packager's other
// registry commands.
type folder struct {
	ctx    context.Context
	fsys   *disk.FS
	lock   vfs.Lock
	source registrySource
}

// openFolder opens and locks a registry folder and reads registry.json.
func openFolder(ctx context.Context, dir string) (*folder, error) {
	fsys, err := disk.Open(dir)
	if err != nil {
		return nil, err
	}
	lock, err := fsys.Lock(ctx, lockFile, vfs.Wait())
	if err != nil {
		fsys.Close()
		return nil, err
	}
	result := &folder{ctx: ctx, fsys: fsys, lock: lock}
	data, err := vfs.ReadFile(ctx, fsys, RegistryFile, vfs.Limit(format.MaxIndex))
	if err != nil {
		result.Close()
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%s: not a registry folder (no %s: appkatalog-packager registry init)", dir, RegistryFile)
		}
		return nil, err
	}
	if err := format.Decode(RegistryFile, data, &result.source); err != nil {
		result.Close()
		return nil, err
	}
	if result.source.Kind != KindRegistrySource {
		result.Close()
		return nil, refuse(RegistryFile+".kind", "%q, not %q", result.source.Kind, KindRegistrySource)
	}
	if result.source.Publishers == nil {
		result.source.Publishers = map[string]string{}
	}
	if result.source.Named == nil {
		result.source.Named = map[string]string{}
	}
	return result, nil
}

func (thisRef *folder) Close() error {
	thisRef.lock.Unlock()
	return thisRef.fsys.Close()
}

func (thisRef *folder) write(name string, value any) error {
	data, err := format.Encode(value)
	if err != nil {
		return err
	}
	return vfs.WriteFile(thisRef.ctx, thisRef.fsys, name, data, vfs.Mode(0o644))
}

func (thisRef *folder) saveSource() error { return thisRef.write(RegistryFile, thisRef.source) }

// manifestPath is an app's working manifest.
func manifestPath(app string) string { return "apps/" + app + ".json" }

// proofPath is a publisher's proof file's copy.
func proofPath(publisher string) string { return "publishers/" + publisher + ".json" }

// manifest reads an app's working manifest; ok false when there is none.
func (thisRef *folder) manifest(app string) (format.Parsed, bool, error) {
	if err := format.CheckAppID(app); err != nil {
		return format.Parsed{}, false, err
	}
	data, err := vfs.ReadFile(thisRef.ctx, thisRef.fsys, manifestPath(app), vfs.Limit(format.MaxManifest))
	if errors.Is(err, fs.ErrNotExist) {
		return format.Parsed{}, false, nil
	}
	if err != nil {
		return format.Parsed{}, false, err
	}
	parsed, err := format.ParseManifest(data, app)
	if err != nil {
		return parsed, false, fmt.Errorf("%s: %w", manifestPath(app), err)
	}
	return parsed, true, nil
}

// saveManifest writes an app's working manifest, checked first.
func (thisRef *folder) saveManifest(app string, manifest format.Manifest) error {
	data, err := format.Encode(manifest)
	if err != nil {
		return err
	}
	if _, err := format.ParseManifest(data, app); err != nil {
		return err
	}
	return vfs.WriteFile(thisRef.ctx, thisRef.fsys, manifestPath(app), data, vfs.Mode(0o644))
}

// keyring reads keyring.json, its root's signature checked.
func (thisRef *folder) keyring() (format.Keyring, format.KeyringBody, error) {
	var keyring format.Keyring
	data, err := vfs.ReadFile(thisRef.ctx, thisRef.fsys, KeyringFile, vfs.Limit(format.MaxProof))
	if errors.Is(err, fs.ErrNotExist) {
		return keyring, format.KeyringBody{}, fmt.Errorf("no %s: appkatalog-packager registry keyring", KeyringFile)
	}
	if err != nil {
		return keyring, format.KeyringBody{}, err
	}
	if err := format.Decode(KeyringFile, data, &keyring); err != nil {
		return keyring, format.KeyringBody{}, err
	}
	body, err := format.ParseKeyring(keyring)
	if err != nil {
		return keyring, body, err
	}
	root, err := sign.ParseIDPublic(body.Root.ID + ":" + body.Root.Public)
	if err != nil {
		return keyring, body, err
	}
	if !signedBy(root, sign.RegistryKeys, keyring.Signed, keyring.Signatures) {
		return keyring, body, fmt.Errorf("%s: %w: not signed by its root %s", KeyringFile, sign.ErrSignature, root.ID)
	}
	if body.Registry != thisRef.source.ID {
		return keyring, body, fmt.Errorf("%s: the keyring of %s in the registry %s", KeyringFile, body.Registry, thisRef.source.ID)
	}
	return keyring, body, nil
}

func signedBy(key sign.Public, purpose string, signed []byte, signatures []sign.Signature) bool {
	for _, signature := range signatures {
		if signature.Key == key.ID && sign.Verify(key, purpose, signed, signature) == nil {
			return true
		}
	}
	return false
}

// keyIn is whether the secret key's public key is one of refs.
func keyIn(secret sign.Secret, refs []format.KeyRef) bool {
	public := sign.FormatPublic(secret.Public().Key)
	for _, ref := range refs {
		if ref.ID == secret.ID && ref.Public == public {
			return true
		}
	}
	return false
}

// checkRegistryURL checks a registry's base URL: https:// or file://, a
// folder (a trailing slash is added).
func checkRegistryURL(raw string) (string, error) {
	fetcher, err := registry.Open(raw, nil)
	if err != nil {
		return "", err
	}
	return fetcher.Base().String(), nil
}

// InitRegistry makes a registry folder: dir/registry.json, the registry's
// own source data (id, name, url, home, expiry; later its yanks and
// revocations), never over an existing one. The name defaults to the ID,
// the expiry to 168h.
func InitRegistry(dir string, info RegistryInfo) error {
	if err := format.CheckRegistryID("--id", info.ID); err != nil {
		return err
	}
	base, err := checkRegistryURL(info.URL)
	if err != nil {
		return fmt.Errorf("--url: %w", err)
	}
	if len(info.Name) == 0 {
		info.Name = format.Text{"en": info.ID}
	}
	if err := format.CheckText("--name", info.Name, 64, true); err != nil {
		return err
	}
	if info.Home != "" {
		if _, err := format.ResolveURL("--home", info.Home, format.URLContext{}, false); err != nil {
			return err
		}
	}
	if info.Expiry == 0 {
		info.Expiry = DefaultExpiry
	}
	if info.Expiry < time.Hour {
		return refuse("--expiry", "%s: an index is valid an hour at least", info.Expiry)
	}
	fsys, err := disk.Create(dir, 0o755)
	if err != nil {
		return err
	}
	defer fsys.Close()
	ctx := context.Background()
	source := registrySource{Kind: KindRegistrySource, Schema: format.Schema, ID: info.ID, Name: info.Name, URL: base, Home: info.Home,
		Expiry: formatDuration(info.Expiry), Publishers: map[string]string{}, Named: map[string]string{}}
	data, err := format.Encode(source)
	if err != nil {
		return err
	}
	if err := vfs.WriteFile(ctx, fsys, RegistryFile, data, vfs.Mode(0o644), vfs.Exclusive()); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s: a registry is there already", dir)
		}
		return err
	}
	return nil
}

// Keyring writes dir/keyring.json: the registry's index and approval
// keys, signed by its root key (purpose registry-keys), valid from issued
// for valid (0: a year).
func Keyring(dir string, root sign.Secret, index, approval []sign.Public, issued time.Time, valid time.Duration) error {
	ctx := context.Background()
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	if len(index) == 0 {
		return refuse("--index", "a keyring names an index key at least")
	}
	if valid == 0 {
		valid = DefaultKeyringValidity
	}
	if valid < 0 {
		return refuse("--valid", "%s", valid)
	}
	issued = nowOr(issued)
	refs := func(keys []sign.Public) []format.KeyRef {
		result := []format.KeyRef{}
		for _, key := range keys {
			result = append(result, format.KeyRef{ID: key.ID, Public: sign.FormatPublic(key.Key)})
		}
		return result
	}
	rootPublic := root.Public()
	body := format.KeyringBody{Kind: format.KindKeyring, Registry: registryFolder.source.ID,
		Root:  format.KeyRef{ID: rootPublic.ID, Public: sign.FormatPublic(rootPublic.Key)},
		Index: refs(index), Approval: refs(approval), Issued: stamp(issued), Expires: stamp(issued.Add(valid))}
	signed, err := format.Encode(body)
	if err != nil {
		return err
	}
	signature, err := sign.Sign(root, sign.RegistryKeys, signed)
	if err != nil {
		return err
	}
	keyring := format.Keyring{Signed: signed, Signatures: []sign.Signature{signature}}
	if _, err := format.ParseKeyring(keyring); err != nil {
		return err
	}
	return registryFolder.write(KeyringFile, keyring)
}

// AddOptions are Add's.
type AddOptions struct {
	// Proof is the publisher's proof file: required the first time a
	// publisher's release is added, kept in publishers/; given again, it
	// replaces the one kept.
	Proof []byte
	// Host copies the files into the registry (files/<app>/<version>/),
	// their registry URL first in each file's list.
	Host bool
	// Now is the time the registry first sees the version.
	Now time.Time
}

// keyStatus says why a publisher key may not sign a new release: not in
// the proof, retired, revoked by the publisher or by this registry; nil
// when it may.
func keyStatus(proof format.Proof, revoked []format.RevokedKey, key string) error {
	for _, own := range proof.Revoked {
		if own.ID == key {
			return fmt.Errorf("the key %s is revoked by its publisher (compromised since %s)", key, own.CompromisedSince)
		}
	}
	for _, listed := range revoked {
		if listed.Publisher == proof.Publisher && listed.Key == key {
			return fmt.Errorf("the key %s is revoked in this registry (compromised since %s)", key, listed.CompromisedSince)
		}
	}
	for _, known := range proof.Keys {
		if known.ID == key {
			if known.Retired != "" {
				return fmt.Errorf("the key %s was retired at %s: new releases are signed with the publisher's current key", key, known.Retired)
			}
			return nil
		}
	}
	return fmt.Errorf("the key %s is not in %s's proof file", key, proof.Publisher)
}

// publicOf is a proof key's public key.
func publicOf(proof format.Proof, id string) (sign.Public, bool) {
	for _, key := range proof.Keys {
		if key.ID == id {
			public, err := sign.ParseIDPublic(key.ID + ":" + key.Public)
			return public, err == nil
		}
	}
	return sign.Public{}, false
}

// Add adds a signed build (out/<version>) to the registry folder dir: both
// signatures verified with the publisher's proof keys (options.Proof the
// first time, kept; the release signed by a key of the proof neither
// retired nor revoked), every file's size and SHA-256 checked; the
// version appended to the app's working manifest (its seq higher than
// every version there, its version new without case), the app record
// replaced when the build's differs, urls from urls.json (the registry's
// copy first with Host), registry.seen now, no approvals.
func Add(dir, built string, options AddOptions) error {
	ctx := context.Background()
	now := nowOr(options.Now)
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	buildFS, err := disk.Open(built)
	if err != nil {
		return err
	}
	defer buildFS.Close()
	build, err := readBuilt(ctx, buildFS)
	if err != nil {
		return err
	}
	app := build.app.ID
	publisher := build.app.Publisher.ID

	proofData := options.Proof
	if proofData == nil {
		proofData, err = vfs.ReadFile(ctx, registryFolder.fsys, proofPath(publisher), vfs.Limit(format.MaxProof))
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("the publisher %s is new to this registry: give its proof file (--proof)", publisher)
		}
		if err != nil {
			return err
		}
	}
	proof, err := format.ParseProof(proofData, publisher)
	if err != nil {
		return err
	}
	for _, each := range []struct {
		name, purpose string
		data          []byte
		signature     sign.Signature
	}{
		{ReleaseFile, sign.Release, build.releaseData, build.releaseSignature},
		{AppFile, sign.App, build.appData, build.appSignature},
	} {
		if err := keyStatus(proof, registryFolder.source.Revoked.Keys, each.signature.Key); err != nil {
			return fmt.Errorf("%s: %w", each.name, err)
		}
		public, _ := publicOf(proof, each.signature.Key)
		if err := sign.Verify(public, each.purpose, each.data, each.signature); err != nil {
			return fmt.Errorf("%s: %w", each.name, err)
		}
	}
	if err := checkFiles(ctx, buildFS, build.release); err != nil {
		return err
	}
	urls := map[string][]string{}
	if data, err := vfs.ReadFile(ctx, buildFS, URLsFile, vfs.Limit(format.MaxManifest)); err == nil {
		if err := format.Decode(URLsFile, data, &urls); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	files := releaseFiles(build.release)
	for name := range urls {
		if _, ok := files[name]; !ok {
			return fmt.Errorf("%s: %q is not a file of the release", URLsFile, name)
		}
	}

	parsed, found, err := registryFolder.manifest(app)
	if err != nil {
		return err
	}
	manifest := format.Manifest{Kind: format.KindManifest, Schema: format.Schema,
		App: format.SignedDoc{Signed: build.appData, Signature: build.appSignature}}
	if found {
		manifest = parsed.Manifest
		for _, release := range parsed.Releases {
			if strings.EqualFold(release.Version, build.release.Version) {
				return fmt.Errorf("%s %s is in the registry already (seq %d)", app, release.Version, release.Seq)
			}
			if release.Seq >= build.release.Seq {
				return fmt.Errorf("%s %s has seq %d, not higher than %s's %d: build it with a higher --seq (or --registry)", app, build.release.Version, build.release.Seq, release.Version, release.Seq)
			}
		}
		if !sameJSON(manifest.App.Signed, build.appData) || manifest.App.Signature != build.appSignature {
			manifest.App = format.SignedDoc{Signed: build.appData, Signature: build.appSignature}
		}
	}

	if options.Host {
		_, name, _ := format.SplitAppID(app)
		base, _ := url.Parse(registryFolder.source.URL)
		for _, file := range slices.Sorted(maps.Keys(files)) {
			hosted := path.Join("files", publisher, name, build.release.Version, file)
			if err := vfs.CopyFile(ctx, buildFS, file, registryFolder.fsys, hosted, vfs.Mode(0o644)); err != nil {
				return err
			}
			location := hosted
			if base.Scheme != "file" {
				location = base.ResolveReference(&url.URL{Path: hosted}).String()
			}
			urls[file] = append([]string{location}, slices.DeleteFunc(urls[file], func(each string) bool { return each == location })...)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(files)) {
		if len(urls[file]) == 0 {
			return fmt.Errorf("%s: no URL (give urls or media_urls in %s, or add with --host)", file, SourceFile)
		}
	}
	manifest.Versions = append(manifest.Versions, format.Version{
		Release:   build.releaseData,
		Signature: build.releaseSignature,
		Approvals: []format.SignedDoc{},
		URLs:      urls,
		Registry:  format.VersionRegistry{Seen: stamp(now)},
	})
	if err := registryFolder.saveManifest(app, manifest); err != nil {
		return err
	}
	if options.Proof != nil {
		if err := vfs.WriteFile(ctx, registryFolder.fsys, proofPath(publisher), proofData, vfs.Mode(0o644)); err != nil {
			return err
		}
		registryFolder.source.Publishers[publisher] = stamp(now)
	}
	return registryFolder.saveSource()
}

// sameJSON is whether two JSON values have the same canonical bytes.
func sameJSON(a, b []byte) bool {
	ca, errA := sign.Canonical(a)
	cb, errB := sign.Canonical(b)
	return errA == nil && errB == nil && string(ca) == string(cb)
}

// findVersion finds a version of an app's manifest, without case.
func findVersion(parsed format.Parsed, version string) (int, bool) {
	for i, release := range parsed.Releases {
		if strings.EqualFold(release.Version, version) {
			return i, true
		}
	}
	return 0, false
}

// Approve adds the registry's approval of app's version to its manifest,
// signed by key (purpose approval), which must be one of the keyring's
// approval keys. An earlier approval by the same key is replaced.
func Approve(dir, app, version string, key sign.Secret, now time.Time) error {
	ctx := context.Background()
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	_, keyring, err := registryFolder.keyring()
	if err != nil {
		return err
	}
	if !keyIn(key, keyring.Approval) {
		return fmt.Errorf("the key %s is not one of the registry's approval keys (%s)", key.ID, KeyringFile)
	}
	parsed, found, err := registryFolder.manifest(app)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("%s is not in this registry", app)
	}
	i, ok := findVersion(parsed, version)
	if !ok {
		return fmt.Errorf("%s has no version %s here", app, version)
	}
	manifest := parsed.Manifest
	digest, err := sign.Digest(manifest.Versions[i].Release)
	if err != nil {
		return err
	}
	body := format.ApprovalBody{Kind: format.KindApproval, Registry: registryFolder.source.ID, App: app,
		Version: parsed.Releases[i].Version, ReleaseSHA256: digest, At: stamp(nowOr(now))}
	signed, signature, err := sign.SignValue(key, sign.Approval, body)
	if err != nil {
		return err
	}
	approvals := slices.DeleteFunc(slices.Clone(manifest.Versions[i].Approvals), func(each format.SignedDoc) bool { return each.Signature.Key == key.ID })
	manifest.Versions[i].Approvals = append(approvals, format.SignedDoc{Signed: signed, Signature: signature})
	return registryFolder.saveManifest(app, manifest)
}

// takedown checks the app's version is in the registry and the reason a
// text with English; it gives the version as the manifest writes it.
func (thisRef *folder) takedown(app, version string, reason format.Text) (string, error) {
	if err := format.CheckText("--reason", reason, 500, true); err != nil {
		return "", err
	}
	parsed, found, err := thisRef.manifest(app)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("%s is not in this registry", app)
	}
	i, ok := findVersion(parsed, version)
	if !ok {
		return "", fmt.Errorf("%s has no version %s here", app, version)
	}
	return parsed.Releases[i].Version, nil
}

// Yank hides app's version from new installs (existing installs keep it,
// shown as withdrawn): recorded in registry.json, copied into the next
// index by BuildIndex.
func Yank(dir, app, version string, reason format.Text, now time.Time) error {
	ctx := context.Background()
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	version, err = registryFolder.takedown(app, version, reason)
	if err != nil {
		return err
	}
	yanked := slices.DeleteFunc(registryFolder.source.Yanked, func(each format.Yank) bool { return each.App == app && each.Version == version })
	registryFolder.source.Yanked = append(yanked, format.Yank{App: app, Version: version, At: stamp(nowOr(now)), Reason: reason})
	return registryFolder.saveSource()
}

// RemoveOptions are RemoveVersion's.
type RemoveOptions struct {
	// Force removes the only release left in one of its channels too (and
	// the app's last release: its manifest goes, the app is no longer
	// listed).
	Force bool
}

// Removed is what RemoveVersion took away.
type Removed struct {
	// Version is the version as the manifest wrote it.
	Version string
	// Files are the registry's own copies of the release's files removed
	// (files/<publisher>/<name>/<version>/...), as paths in the folder.
	Files []string
	// AppGone: it was the app's last release, its manifest removed.
	AppGone bool
}

// RemoveVersion drops app's version from the registry (the owner,
// 2026-11-23): its entry in the app's working manifest and the registry's
// own copies of its files (what add --host put under files/); its yank or
// revocation record goes with it. A removed version is gone: not a yank
// (clients show nothing of it; an installed copy stays, from the client's
// own records) and not a revocation. It refuses the only release left in
// one of its channels unless Force. Nothing in the format depends on a
// release (no release names another), so nothing else refuses. The next
// BuildIndex publishes it, its serial one higher, as after Add.
func RemoveVersion(dir, app, version string, options RemoveOptions) (Removed, error) {
	ctx := context.Background()
	var removed Removed
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return removed, err
	}
	defer registryFolder.Close()
	parsed, found, err := registryFolder.manifest(app)
	if err != nil {
		return removed, err
	}
	if !found {
		return removed, fmt.Errorf("%s is not in this registry", app)
	}
	i, ok := findVersion(parsed, version)
	if !ok {
		return removed, fmt.Errorf("%s has no version %s here", app, version)
	}
	release := parsed.Releases[i]
	removed.Version = release.Version
	if !options.Force {
		for _, channel := range release.Channels {
			others := 0
			for j, other := range parsed.Releases {
				if j != i && slices.Contains(other.Channels, channel) {
					others++
				}
			}
			if others == 0 {
				return removed, fmt.Errorf("%s %s is the only release left in the channel %s: give --force to remove it all the same", app, release.Version, channel)
			}
		}
	}

	// the registry's own copies of its files, where add --host put them
	_, name, _ := format.SplitAppID(app)
	hosted := path.Join("files", parsed.App.Publisher.ID, name, release.Version)
	for entry, err := range vfs.Walk(ctx, registryFolder.fsys, hosted) {
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return removed, err
		}
		if entry.Kind == vfs.FileKind {
			removed.Files = append(removed.Files, entry.Path)
		}
	}
	slices.Sort(removed.Files)

	manifest := parsed.Manifest
	manifest.Versions = slices.Delete(slices.Clone(manifest.Versions), i, i+1)
	if len(manifest.Versions) == 0 {
		if err := registryFolder.fsys.Remove(ctx, manifestPath(app)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
		removed.AppGone = true
	} else if err := registryFolder.saveManifest(app, manifest); err != nil {
		return removed, err
	}
	for _, file := range removed.Files {
		if err := registryFolder.fsys.Remove(ctx, file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
	}
	if len(removed.Files) > 0 {
		_ = registryFolder.fsys.Remove(ctx, hosted) // the version's folder, now empty
	}
	gone := func(app2, version2 string) bool { return app2 == app && strings.EqualFold(version2, release.Version) }
	registryFolder.source.Yanked = slices.DeleteFunc(registryFolder.source.Yanked, func(each format.Yank) bool { return gone(each.App, each.Version) })
	registryFolder.source.Revoked.Versions = slices.DeleteFunc(registryFolder.source.Revoked.Versions, func(each format.RevokedVersion) bool { return gone(each.App, each.Version) })
	return removed, registryFolder.saveSource()
}

// RevokeVersion marks app's version dangerous (clients warn and offer
// its removal): recorded in registry.json, copied into the next index.
func RevokeVersion(dir, app, version string, reason format.Text, now time.Time) error {
	ctx := context.Background()
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	version, err = registryFolder.takedown(app, version, reason)
	if err != nil {
		return err
	}
	revoked := slices.DeleteFunc(registryFolder.source.Revoked.Versions, func(each format.RevokedVersion) bool { return each.App == app && each.Version == version })
	registryFolder.source.Revoked.Versions = append(revoked, format.RevokedVersion{App: app, Version: version, At: stamp(nowOr(now)), Advice: "remove", Reason: reason})
	return registryFolder.saveSource()
}

// RevokeKey marks a publisher's key compromised since a time: releases
// the registry first saw at or after it are refused by clients; Add
// refuses new ones signed by it. Recorded in registry.json, copied into
// the next index.
func RevokeKey(dir, publisher, key string, since time.Time, reason format.Text) error {
	ctx := context.Background()
	if err := format.CheckPublisherID(publisher); err != nil {
		return err
	}
	if err := format.CheckKeyID("key", key); err != nil {
		return err
	}
	if since.IsZero() {
		return refuse("--since", "missing: the time the key is compromised since")
	}
	if err := format.CheckText("--reason", reason, 500, true); err != nil {
		return err
	}
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	revoked := slices.DeleteFunc(registryFolder.source.Revoked.Keys, func(each format.RevokedKey) bool { return each.Publisher == publisher && each.Key == key })
	registryFolder.source.Revoked.Keys = append(revoked, format.RevokedKey{Publisher: publisher, Key: key, CompromisedSince: stamp(since), Reason: reason})
	return registryFolder.saveSource()
}

// IndexOptions are BuildIndex's.
type IndexOptions struct {
	// Expiry 0 is registry.json's, by default 168h.
	Expiry time.Duration
	// Now is the index's issued time; zero is now.
	Now time.Time
}

// hashName is a file's hash-named name: name.<sha256[:16]>.json.
func hashName(name string, data []byte) (string, format.FileRef) {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	named := strings.TrimSuffix(name, ".json") + "." + digest[:16] + ".json"
	return named, format.FileRef{Path: named, SHA256: digest, Size: int64(len(data))}
}

// revokedSince is when a publisher's key was compromised, if it was.
func revokedSince(revoked []format.RevokedKey, publisher, key string) (time.Time, bool) {
	for _, each := range revoked {
		if each.Publisher == publisher && each.Key == key {
			since, err := format.ParseTime("compromised_since", each.CompromisedSince)
			return since, err == nil
		}
	}
	return time.Time{}, false
}

// BuildIndex writes the registry's published files: each manifest and
// the listing hash-named (apps/<id>.<sha256[:16]>.json,
// listing.<sha256[:16]>.json), then index.json naming them, signed by
// indexKey (an index key of the keyring), the keyring embedded; serial
// the previous index's + 1, issued now, expiring now + the expiry; the
// yanks and revocations of registry.json. Each channel's latest version
// is its highest seq neither yanked nor revoked (nor signed by a key
// revoked when the registry first saw it). Hash-named files no index of
// the last expiry period names are removed. The index is checked as a
// client checks it before it is written.
func BuildIndex(dir string, indexKey sign.Secret, options IndexOptions) error {
	ctx := context.Background()
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	source := &registryFolder.source
	keyringDoc, keyring, err := registryFolder.keyring()
	if err != nil {
		return err
	}
	if !keyIn(indexKey, keyring.Index) {
		return fmt.Errorf("the key %s is not one of the registry's index keys (%s)", indexKey.ID, KeyringFile)
	}
	now := nowOr(options.Now)
	expiry := options.Expiry
	if expiry == 0 {
		expiry = source.expiry()
	}
	if expiry < 0 {
		return refuse("--expiry", "%s", expiry)
	}
	serial := source.Serial
	if data, err := vfs.ReadFile(ctx, registryFolder.fsys, IndexFile, vfs.Limit(format.MaxIndex)); err == nil {
		if _, previous, err := format.ParseIndex(data); err == nil {
			serial = max(serial, previous.Serial)
		}
	}
	serial++

	approvalKeys := registry.ApprovalKeys(keyring)
	yanked, revoked := map[string]bool{}, map[string]bool{}
	for _, each := range source.Yanked {
		yanked[each.App+"@"+each.Version] = true
	}
	for _, each := range source.Revoked.Versions {
		revoked[each.App+"@"+each.Version] = true
	}
	var apps []string
	for entry, err := range vfs.Walk(ctx, registryFolder.fsys, "apps") {
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		id, ok := strings.CutSuffix(strings.TrimPrefix(entry.Path, "apps/"), ".json")
		if entry.Kind != vfs.FileKind || !ok || strings.Contains(path.Base(id), ".") {
			continue
		}
		if format.CheckAppID(id) == nil {
			apps = append(apps, id)
		}
	}
	slices.Sort(apps)
	named := map[string]bool{}
	writeNamed := func(name string, data []byte) (format.FileRef, error) {
		hashed, ref := hashName(name, data)
		if err := vfs.WriteFile(ctx, registryFolder.fsys, hashed, data, vfs.Mode(0o644)); err != nil {
			return ref, err
		}
		named[hashed] = true
		return ref, nil
	}
	listing := format.Listing{Kind: format.KindListing, Schema: format.Schema, Registry: source.ID, Serial: serial, Apps: []format.ListingApp{}}
	body := format.IndexBody{Kind: format.KindIndex, Schema: format.Schema,
		Registry: format.RegistryInfo{ID: source.ID, Name: source.Name, URL: source.URL, Home: source.Home},
		Serial:   serial, Issued: stamp(now), Expires: stamp(now.Add(expiry)), Expiry: formatDuration(expiry),
		Apps: []format.IndexApp{}, Publishers: []format.IndexPublisher{}, Yanked: source.Yanked, Revoked: source.Revoked,
		Directory: source.Directory}
	if body.Yanked == nil {
		body.Yanked = []format.Yank{}
	}
	if body.Revoked.Keys == nil {
		body.Revoked.Keys = []format.RevokedKey{}
	}
	if body.Revoked.Versions == nil {
		body.Revoked.Versions = []format.RevokedVersion{}
	}
	for _, id := range apps {
		data, err := vfs.ReadFile(ctx, registryFolder.fsys, manifestPath(id), vfs.Limit(format.MaxManifest))
		if err != nil {
			return err
		}
		parsed, err := format.ParseManifest(data, id)
		if err != nil {
			return fmt.Errorf("%s: %w", manifestPath(id), err)
		}
		ref, err := writeNamed(manifestPath(id), data)
		if err != nil {
			return err
		}
		entry := format.IndexApp{ID: id, Manifest: ref, Latest: map[string]format.Latest{}}
		item := format.ListingApp{ID: id, Publisher: format.ListingPublisher{ID: parsed.App.Publisher.ID, Name: parsed.App.Publisher.Name},
			Title: parsed.App.Title, Summary: parsed.App.Summary, Tags: parsed.App.Tags,
			Latest: entry.Latest, Sizes: map[string]map[string]int64{}, Approved: map[string]bool{}}
		eligible := func(i int) bool {
			release, version := parsed.Releases[i], parsed.Manifest.Versions[i]
			if yanked[id+"@"+release.Version] || revoked[id+"@"+release.Version] {
				return false
			}
			if since, ok := revokedSince(source.Revoked.Keys, parsed.App.Publisher.ID, version.Signature.Key); ok {
				seen, err := format.ParseTime("seen", version.Registry.Seen)
				if err != nil || !seen.Before(since) {
					return false
				}
			}
			return true
		}
		for _, channel := range parsed.App.Channels {
			best := -1
			for i, release := range parsed.Releases {
				if slices.Contains(release.Channels, channel) && eligible(i) && (best < 0 || release.Seq > parsed.Releases[best].Seq) {
					best = i
				}
			}
			if best < 0 {
				continue
			}
			release := parsed.Releases[best]
			entry.Latest[channel] = format.Latest{Version: release.Version, Seq: release.Seq}
			sizes := map[string]int64{}
			for platform, build := range release.Platforms {
				sizes[platform] = build.File.Size
			}
			item.Sizes[channel] = sizes
			item.Approved[channel] = registry.Approved(parsed.Manifest.Versions[best], release, source.ID, approvalKeys)
		}
		for i := len(parsed.Releases) - 1; i >= 0; i-- {
			if icon := parsed.Releases[i].Media.Icon; icon != nil {
				item.Icon = icon
				item.IconURLs = parsed.Manifest.Versions[i].URLs[icon.Name]
				break
			}
		}
		body.Apps = append(body.Apps, entry)
		listing.Apps = append(listing.Apps, item)
	}
	for _, publisher := range slices.Sorted(maps.Keys(source.Publishers)) {
		data, err := vfs.ReadFile(ctx, registryFolder.fsys, proofPath(publisher), vfs.Limit(format.MaxProof))
		if err != nil {
			return err
		}
		proof, err := format.ParseProof(data, publisher)
		if err != nil {
			return fmt.Errorf("%s: %w", proofPath(publisher), err)
		}
		location, err := format.ProofURL(publisher)
		if err != nil {
			return err
		}
		// The registry vouches for the keys it checked (owner, after M1):
		// the public keys and the signed rotations go into the index.
		body.Publishers = append(body.Publishers, format.IndexPublisher{ID: publisher, Keys: proof.Keys, Rotations: proof.Rotations, Proof: location, Checked: source.Publishers[publisher]})
	}
	listingData, err := format.Encode(listing)
	if err != nil {
		return err
	}
	if body.Listing, err = writeNamed("listing.json", listingData); err != nil {
		return err
	}
	signed, err := format.Encode(body)
	if err != nil {
		return err
	}
	signature, err := sign.Sign(indexKey, sign.Index, signed)
	if err != nil {
		return err
	}
	indexData, err := format.Encode(format.Index{Signed: signed, Keyring: keyringDoc, Signatures: []sign.Signature{signature}})
	if err != nil {
		return err
	}
	root, err := sign.ParseIDPublic(keyring.Root.ID + ":" + keyring.Root.Public)
	if err != nil {
		return err
	}
	if _, err := registry.VerifyIndex(indexData, registry.Expect{ID: source.ID, Root: root, Now: now}); err != nil {
		return fmt.Errorf("the index made does not verify: %w", err)
	}
	if err := vfs.WriteFile(ctx, registryFolder.fsys, IndexFile, indexData, vfs.Mode(0o644)); err != nil {
		return err
	}
	// what earlier indexes named, kept one expiry period after the last
	// naming it
	for name := range named {
		source.Named[name] = stamp(now)
	}
	for name, last := range source.Named {
		if named[name] {
			continue
		}
		when, err := format.ParseTime("named", last)
		if err == nil && now.Sub(when) < expiry {
			continue
		}
		if err := registryFolder.fsys.Remove(ctx, name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		delete(source.Named, name)
	}
	source.Serial = serial
	return registryFolder.saveSource()
}

// RemovePublisher drops a publisher from the registry (spec 9.4): every
// app of theirs (their working manifests) and their proof file's copy;
// the next index lists none of them, so their installed apps show "no
// longer listed". It returns the apps removed.
func RemovePublisher(dir, publisher string) ([]string, error) {
	ctx := context.Background()
	if err := format.CheckPublisherID(publisher); err != nil {
		return nil, err
	}
	registryFolder, err := openFolder(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer registryFolder.Close()
	var removed []string
	for entry, err := range vfs.Walk(ctx, registryFolder.fsys, "apps") {
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return removed, err
		}
		id, ok := strings.CutSuffix(strings.TrimPrefix(entry.Path, "apps/"), ".json")
		if entry.Kind != vfs.FileKind || !ok || strings.Contains(path.Base(id), ".") || format.CheckAppID(id) != nil {
			continue
		}
		if owner, _, err := format.SplitAppID(id); err != nil || owner != publisher {
			continue
		}
		removed = append(removed, id)
	}
	for _, id := range removed {
		if err := registryFolder.fsys.Remove(ctx, manifestPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return removed, err
		}
	}
	if err := registryFolder.fsys.Remove(ctx, proofPath(publisher)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return removed, err
	}
	delete(registryFolder.source.Publishers, publisher)
	return removed, registryFolder.saveSource()
}

// Manifest is an app's working manifest in the registry folder dir; ok
// false when the registry has none.
func Manifest(dir, app string) (format.Parsed, bool, error) {
	registryFolder, err := openFolder(context.Background(), dir)
	if err != nil {
		return format.Parsed{}, false, err
	}
	defer registryFolder.Close()
	return registryFolder.manifest(app)
}

// ReplaceProof puts a publisher's proof file, as read from its location
// now, in place of the copy the registry folder keeps (a curator accepting
// a new key the publisher could not rotate to: spec 9.4); checked is when.
func ReplaceProof(dir, publisher string, data []byte, checked time.Time) error {
	if _, err := format.ParseProof(data, publisher); err != nil {
		return err
	}
	registryFolder, err := openFolder(context.Background(), dir)
	if err != nil {
		return err
	}
	defer registryFolder.Close()
	if _, ok := registryFolder.source.Publishers[publisher]; !ok {
		return fmt.Errorf("%s publishes nothing here", publisher)
	}
	if err := vfs.WriteFile(registryFolder.ctx, registryFolder.fsys, proofPath(publisher), data, vfs.Mode(0o644)); err != nil {
		return err
	}
	registryFolder.source.Publishers[publisher] = stamp(checked)
	return registryFolder.saveSource()
}

// Proof is the copy of a publisher's proof file the registry folder keeps,
// nil when it keeps none.
func Proof(dir, publisher string) ([]byte, error) {
	registryFolder, err := openFolder(context.Background(), dir)
	if err != nil {
		return nil, err
	}
	defer registryFolder.Close()
	data, err := vfs.ReadFile(registryFolder.ctx, registryFolder.fsys, proofPath(publisher), vfs.Limit(format.MaxProof))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}
