package format

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/codemodify/appkatalog/internal/sign"
)

// The size limits (spec 2.3, 5.2).
const (
	MaxIndex      = 4 << 20
	MaxListing    = 32 << 20
	MaxManifest   = 4 << 20
	MaxProof      = 1 << 20
	MaxIcon       = 1 << 20
	MaxScreenshot = 8 << 20
	MaxPixels     = 4096
	MaxEntries    = 200_000
	MaxDepth      = 64
)

// Decode reads a JSON document into value: names matched exactly,
// duplicates and invalid UTF-8 refused, unknown members ignored.
func Decode(field string, data []byte, value any) error {
	if err := json.Unmarshal(data, value); err != nil {
		return invalid(field, "%v", err)
	}
	return nil
}

// Encode writes a value as JSON, members in a fixed order, indented with
// tabs, for the files appkatalog writes.
func Encode(value any) ([]byte, error) {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	indented := jsontext.Value(data)
	if err := indented.Indent(jsontext.WithIndent("\t")); err != nil {
		return nil, err
	}
	return append(indented, '\n'), nil
}

// signedMember checks a signed member's JSON and decodes it.
func signedMember(field string, raw Raw, value any) error {
	if len(raw) == 0 {
		return invalid(field, "missing")
	}
	if err := CheckPlain(field, raw); err != nil {
		return err
	}
	return Decode(field, raw, value)
}

// ParseIndex reads index.json and checks its signed member's rules; the
// signatures are the caller's (the registry package's chain).
func ParseIndex(data []byte) (Index, IndexBody, error) {
	var index Index
	var body IndexBody
	if len(data) > MaxIndex {
		return index, body, invalid("index", "larger than %d bytes", MaxIndex)
	}
	if err := Decode("index", data, &index); err != nil {
		return index, body, err
	}
	if err := signedMember("index.signed", index.Signed, &body); err != nil {
		return index, body, err
	}
	return index, body, CheckIndexBody(body)
}

// CheckIndexBody checks an index's signed member.
func CheckIndexBody(body IndexBody) error {
	if body.Kind != KindIndex {
		return invalid("index.kind", "%q, not %q", body.Kind, KindIndex)
	}
	if body.Schema != Schema {
		return invalid("index.schema", "%d: this program reads schema %d", body.Schema, Schema)
	}
	if err := CheckRegistryID("index.registry.id", body.Registry.ID); err != nil {
		return err
	}
	if err := CheckText("index.registry.name", body.Registry.Name, 64, false); err != nil {
		return err
	}
	if body.Serial < 1 {
		return invalid("index.serial", "%d: a serial is 1 or more", body.Serial)
	}
	issued, err := ParseTime("index.issued", body.Issued)
	if err != nil {
		return err
	}
	expires, err := ParseTime("index.expires", body.Expires)
	if err != nil {
		return err
	}
	if !expires.After(issued) {
		return invalid("index.expires", "not after issued")
	}
	if err := checkRef("index.listing", body.Listing); err != nil {
		return err
	}
	seen := map[string]bool{}
	for i, app := range body.Apps {
		field := fmt.Sprintf("index.apps[%d]", i)
		if err := CheckAppID(app.ID); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if seen[app.ID] {
			return invalid(field, "%s listed twice", app.ID)
		}
		seen[app.ID] = true
		if err := checkRef(field+".manifest", app.Manifest); err != nil {
			return err
		}
		for channel, latest := range app.Latest {
			if err := CheckSlug(field+".latest", channel); err != nil {
				return err
			}
			if err := CheckVersion(latest.Version); err != nil || latest.Seq < 1 {
				return invalid(field+".latest."+channel, "%q (seq %d) is not a version", latest.Version, latest.Seq)
			}
		}
	}
	for i, publisher := range body.Publishers {
		field := fmt.Sprintf("index.publishers[%d]", i)
		if err := CheckPublisherID(publisher.ID); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if len(publisher.Keys) == 0 {
			return invalid(field+".keys", "no keys")
		}
		for j, key := range publisher.Keys {
			if err := checkProofKey(fmt.Sprintf("%s.keys[%d]", field, j), key); err != nil {
				return err
			}
		}
		for j, rotation := range publisher.Rotations {
			if _, err := ParseRotation(rotation, publisher.ID); err != nil {
				return fmt.Errorf("%s.rotations[%d]: %w", field, j, err)
			}
		}
		if _, err := ParseTime(field+".checked", publisher.Checked); err != nil {
			return err
		}
	}
	listed := map[string]bool{}
	for i, entry := range body.Directory {
		field := fmt.Sprintf("index.directory[%d]", i)
		if !validDomain(entry.ID) {
			return invalid(field+".id", "%q is not a domain: a listed registry's ID is its domain (spec 2.4)", entry.ID)
		}
		if entry.ID == body.Registry.ID || listed[entry.ID] {
			return invalid(field+".id", "%s listed twice, or the directory itself", entry.ID)
		}
		listed[entry.ID] = true
		if !strings.HasPrefix(entry.URL, "https://") && !strings.HasPrefix(entry.URL, "file://") {
			return invalid(field+".url", "%q: https:// (file:// for a local directory)", entry.URL)
		}
		if _, err := sign.ParseIDPublic(entry.Root); err != nil {
			return fmt.Errorf("%s.root: %w", field, err)
		}
		if err := CheckText(field+".name", entry.Name, 64, false); err != nil {
			return err
		}
		if _, err := ParseTime(field+".checked", entry.Checked); err != nil {
			return err
		}
	}
	for i, yank := range body.Yanked {
		field := fmt.Sprintf("index.yanked[%d]", i)
		if err := CheckAppID(yank.App); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if err := CheckVersion(yank.Version); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if err := CheckText(field+".reason", yank.Reason, 500, false); err != nil {
			return err
		}
	}
	for i, key := range body.Revoked.Keys {
		field := fmt.Sprintf("index.revoked.keys[%d]", i)
		if err := CheckPublisherID(key.Publisher); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if err := CheckKeyID(field+".key", key.Key); err != nil {
			return err
		}
		if _, err := ParseTime(field+".compromised_since", key.CompromisedSince); err != nil {
			return err
		}
		if err := CheckText(field+".reason", key.Reason, 500, false); err != nil {
			return err
		}
	}
	for i, version := range body.Revoked.Versions {
		field := fmt.Sprintf("index.revoked.versions[%d]", i)
		if err := CheckAppID(version.App); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if err := CheckVersion(version.Version); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if err := CheckText(field+".reason", version.Reason, 500, false); err != nil {
			return err
		}
	}
	return nil
}

// CheckRegistryID checks a registry's ID: a domain-like slug.
func CheckRegistryID(field, id string) error {
	if !validDomain(id) && !slugRule.MatchString(id) {
		return invalid(field, "%q is not a registry ID (a domain or a slug)", id)
	}
	return nil
}

// checkRef checks a {path, sha256, size}: the path safe, relative.
func checkRef(field string, ref FileRef) error {
	if err := CheckSafePath(field+".path", ref.Path); err != nil {
		return err
	}
	if err := CheckSHA256(field+".sha256", ref.SHA256); err != nil {
		return err
	}
	if ref.Size < 1 {
		return invalid(field+".size", "%d", ref.Size)
	}
	return nil
}

// ParseKeyring reads a keyring's signed member and checks it; the root's
// signature is the caller's.
func ParseKeyring(keyring Keyring) (KeyringBody, error) {
	var body KeyringBody
	if err := signedMember("keyring.signed", keyring.Signed, &body); err != nil {
		return body, err
	}
	if body.Kind != KindKeyring {
		return body, invalid("keyring.kind", "%q, not %q", body.Kind, KindKeyring)
	}
	if err := CheckRegistryID("keyring.registry", body.Registry); err != nil {
		return body, err
	}
	for _, ref := range append(append([]KeyRef{body.Root}, body.Index...), body.Approval...) {
		if _, err := sign.ParseIDPublic(ref.ID + ":" + ref.Public); err != nil {
			return body, invalid("keyring", "the key %q: %v", ref.ID, err)
		}
	}
	if len(body.Index) == 0 {
		return body, invalid("keyring.index", "no index key")
	}
	if _, err := ParseTime("keyring.issued", body.Issued); err != nil {
		return body, err
	}
	if _, err := ParseTime("keyring.expires", body.Expires); err != nil {
		return body, err
	}
	return body, nil
}

// ParseListing reads listing.json.
func ParseListing(data []byte) (Listing, error) {
	var listing Listing
	if len(data) > MaxListing {
		return listing, invalid("listing", "larger than %d bytes", MaxListing)
	}
	if err := Decode("listing", data, &listing); err != nil {
		return listing, err
	}
	if listing.Kind != KindListing || listing.Schema != Schema {
		return listing, invalid("listing.kind", "%q schema %d", listing.Kind, listing.Schema)
	}
	for i, app := range listing.Apps {
		field := fmt.Sprintf("listing.apps[%d]", i)
		if err := CheckAppID(app.ID); err != nil {
			return listing, fmt.Errorf("%s: %w", field, err)
		}
		if err := CheckText(field+".title", app.Title, 64, true); err != nil {
			return listing, err
		}
		if err := CheckText(field+".summary", app.Summary, 160, true); err != nil {
			return listing, err
		}
		if app.Icon != nil {
			if err := CheckImage(field+".icon", *app.Icon, MaxIcon); err != nil {
				return listing, err
			}
		}
	}
	return listing, nil
}

// Parsed is a manifest read and checked: its app record and each
// version's release record, decoded from the signed bytes.
type Parsed struct {
	Manifest Manifest
	App      AppRecord
	Releases []Release
}

// ParseManifest reads a manifest and checks every rule: the app record,
// each release record, the release sequence, unique versions without
// case, the approvals' shape and the URLs' keys. Signatures are the
// caller's. id is the app the manifest's place names.
func ParseManifest(data []byte, id string) (Parsed, error) {
	var parsed Parsed
	if len(data) > MaxManifest {
		return parsed, invalid("manifest", "larger than %d bytes", MaxManifest)
	}
	if err := Decode("manifest", data, &parsed.Manifest); err != nil {
		return parsed, err
	}
	manifest := parsed.Manifest
	if manifest.Kind != KindManifest {
		return parsed, invalid("manifest.kind", "%q, not %q", manifest.Kind, KindManifest)
	}
	if manifest.Schema != Schema {
		return parsed, invalid("manifest.schema", "%d: this program reads schema %d", manifest.Schema, Schema)
	}
	app, err := ParseAppRecord(manifest.App.Signed)
	if err != nil {
		return parsed, err
	}
	if app.ID != id {
		return parsed, invalid("app.id", "%q in the manifest of %q", app.ID, id)
	}
	parsed.App = app
	versions := map[string]bool{}
	var lastSeq int64
	for i, version := range manifest.Versions {
		field := fmt.Sprintf("versions[%d]", i)
		release, err := ParseRelease(version.Release, app)
		if err != nil {
			return parsed, fmt.Errorf("%s: %w", field, err)
		}
		if release.Seq <= lastSeq {
			return parsed, invalid(field+".seq", "%d after %d: versions oldest first, each seq higher", release.Seq, lastSeq)
		}
		lastSeq = release.Seq
		folded := strings.ToLower(release.Version)
		if versions[folded] {
			return parsed, invalid(field+".version", "%q twice (without case)", release.Version)
		}
		versions[folded] = true
		files := release.FileNames()
		for name := range version.URLs {
			if !slices.Contains(files, name) {
				return parsed, invalid(field+".urls", "%q is not a file of the release", name)
			}
		}
		if version.Registry.Seen != "" {
			if _, err := ParseTime(field+".registry.seen", version.Registry.Seen); err != nil {
				return parsed, err
			}
		}
		if len(parsed.Releases) > 0 && (parsed.Releases[0].Runtime == nil) != (release.Runtime == nil) {
			return parsed, invalid(field+".runtime", "every release of a manifest is a runtime, or none")
		}
		parsed.Releases = append(parsed.Releases, release)
	}
	return parsed, nil
}

// ParseAppRecord decodes and checks an app record.
func ParseAppRecord(raw Raw) (AppRecord, error) {
	var app AppRecord
	if err := signedMember("app.signed", raw, &app); err != nil {
		return app, err
	}
	return app, CheckAppRecord(app)
}

// CheckAppRecord checks an app record's rules.
func CheckAppRecord(app AppRecord) error {
	if app.Kind != KindApp {
		return invalid("app.kind", "%q, not %q", app.Kind, KindApp)
	}
	publisher, _, err := SplitAppID(app.ID)
	if err != nil {
		return err
	}
	if app.Publisher.ID != publisher {
		return invalid("app.publisher.id", "%q for the app %q", app.Publisher.ID, app.ID)
	}
	if err := CheckText("app.publisher.name", app.Publisher.Name, 64, true); err != nil {
		return err
	}
	if app.Publisher.URL != "" {
		if _, err := ResolveURL("app.publisher.url", app.Publisher.URL, URLContext{}, false); err != nil {
			return err
		}
	}
	if err := CheckText("app.title", app.Title, 64, true); err != nil {
		return err
	}
	if err := CheckText("app.summary", app.Summary, 160, true); err != nil {
		return err
	}
	if err := CheckMarkdownText("app.description", app.Description, 64<<10, false); err != nil {
		return err
	}
	if len(app.Tags) > 16 {
		return invalid("app.tags", "%d tags, at most 16", len(app.Tags))
	}
	for _, tag := range app.Tags {
		if err := CheckSlug("app.tags", tag); err != nil {
			return err
		}
	}
	if app.License != nil {
		if app.License.SPDX == "" && app.License.URL == "" {
			return invalid("app.license", "an SPDX expression or a URL")
		}
		if app.License.SPDX != "" {
			if err := checkLine("app.license.spdx", app.License.SPDX, 200); err != nil {
				return err
			}
		}
		if app.License.URL != "" {
			if _, err := ResolveURL("app.license.url", app.License.URL, URLContext{}, false); err != nil {
				return err
			}
		}
	}
	for name, link := range app.Links {
		switch name {
		case "home", "support", "source", "privacy":
		default:
			return invalid("app.links", "%q is not home, support, source or privacy", name)
		}
		if _, err := ResolveURL("app.links."+name, link, URLContext{}, false); err != nil {
			return err
		}
	}
	if len(app.Channels) == 0 {
		return invalid("app.channels", "none")
	}
	for i, channel := range app.Channels {
		if err := CheckSlug("app.channels", channel); err != nil {
			return err
		}
		if slices.Contains(app.Channels[:i], channel) {
			return invalid("app.channels", "%q twice", channel)
		}
	}
	return nil
}

// ParseRelease decodes and checks a release record of app.
func ParseRelease(raw Raw, app AppRecord) (Release, error) {
	var release Release
	if err := signedMember("release", raw, &release); err != nil {
		return release, err
	}
	return release, CheckRelease(release, app)
}

// FileNames are the names of the release's files: archives and pictures.
func (thisRef Release) FileNames() []string {
	var names []string
	for _, platform := range thisRef.Platforms {
		names = append(names, platform.File.Name)
	}
	if thisRef.Media.Icon != nil {
		names = append(names, thisRef.Media.Icon.Name)
	}
	for _, shot := range thisRef.Media.Screenshots {
		names = append(names, shot.File.Name)
	}
	return names
}

// MainCommand is the release's main command.
func (thisRef Release) MainCommand() Command {
	for _, command := range thisRef.Commands {
		if command.Main {
			return command
		}
	}
	return Command{}
}

// CheckRelease checks a release record's rules (spec 2.3).
func CheckRelease(release Release, app AppRecord) error {
	if release.Kind != KindRelease {
		return invalid("release.kind", "%q, not %q", release.Kind, KindRelease)
	}
	if release.App != app.ID {
		return invalid("release.app", "%q in the manifest of %q", release.App, app.ID)
	}
	if err := CheckVersion(release.Version); err != nil {
		return err
	}
	if release.Seq < 1 || release.Seq >= maxSafeInteger {
		return invalid("release.seq", "%d: an integer of 1 or more", release.Seq)
	}
	if len(release.Channels) == 0 {
		return invalid("release.channels", "none")
	}
	for _, channel := range release.Channels {
		if !slices.Contains(app.Channels, channel) {
			return invalid("release.channels", "%q is not one of the app's channels", channel)
		}
	}
	if _, err := ParseTime("release.published", release.Published); err != nil {
		return err
	}
	if err := CheckMarkdownText("release.notes", release.Notes, 64<<10, false); err != nil {
		return err
	}
	if len(release.Platforms) == 0 {
		return invalid("release.platforms", "none")
	}
	names := map[string]string{}
	for platform, build := range release.Platforms {
		field := "release.platforms." + platform
		if err := CheckPlatform(field, platform); err != nil {
			return err
		}
		if err := CheckFile(field+".file", build.File); err != nil {
			return err
		}
		if other, ok := names[strings.ToLower(build.File.Name)]; ok {
			return invalid(field+".file.name", "%q is also %s's", build.File.Name, other)
		}
		names[strings.ToLower(build.File.Name)] = platform
		if build.MinOS != "" && !minOSRule.MatchString(build.MinOS) {
			return invalid(field+".min_os", "%q is not numbers and dots", build.MinOS)
		}
	}
	if release.Runtime != nil {
		if err := checkRuntime(release); err != nil {
			return err
		}
	} else if err := checkCommands(release); err != nil {
		return err
	}
	if err := checkLibraries(release); err != nil {
		return err
	}
	if err := checkRequires(release); err != nil {
		return err
	}
	if release.Media.Icon != nil {
		image := *release.Media.Icon
		if err := CheckImage("release.media.icon", image, MaxIcon); err != nil {
			return err
		}
		if image.Width != image.Height || image.Width < 64 || image.Width > 1024 {
			return invalid("release.media.icon", "square, 64 to 1024 pixels, not %dx%d", image.Width, image.Height)
		}
	}
	if len(release.Media.Screenshots) > 10 {
		return invalid("release.media.screenshots", "%d, at most 10", len(release.Media.Screenshots))
	}
	for i, shot := range release.Media.Screenshots {
		field := fmt.Sprintf("release.media.screenshots[%d]", i)
		if err := CheckImage(field, shot.File, MaxScreenshot); err != nil {
			return err
		}
		if err := CheckText(field+".caption", shot.Caption, 200, false); err != nil {
			return err
		}
	}
	for _, image := range release.images() {
		if _, ok := names[strings.ToLower(image.Name)]; ok {
			return invalid("release.media", "%q is also another file's name", image.Name)
		}
		names[strings.ToLower(image.Name)] = "media"
	}
	for _, permission := range release.Permissions {
		if !KnownPermission(permission) && CheckSlug("release.permissions", permission) != nil {
			return invalid("release.permissions", "%q", permission)
		}
	}
	for system, folders := range release.Data {
		if system != "*" && !known(GOOSes, system) {
			return invalid("release.data", "%q is not an OS or *", system)
		}
		for _, folder := range folders {
			if err := CheckDataFolder("release.data."+system, folder); err != nil {
				return err
			}
		}
	}
	return nil
}

func (thisRef Release) images() []Image {
	var images []Image
	if thisRef.Media.Icon != nil {
		images = append(images, *thisRef.Media.Icon)
	}
	for _, shot := range thisRef.Media.Screenshots {
		images = append(images, shot.File)
	}
	return images
}

func checkCommands(release Release) error {
	if len(release.Commands) == 0 {
		return invalid("release.commands", "none")
	}
	mains := 0
	seen := map[string]bool{}
	uis := map[string]string{}
	for i, command := range release.Commands {
		field := fmt.Sprintf("release.commands[%d]", i)
		if err := checkAppCommand(release.App, command.Name); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
		if command.UI != "" {
			if !known(UIs, command.UI) {
				return invalid(field+".ui", "%q: gui, tui, wui or nothing", command.UI)
			}
			if other, ok := uis[command.UI]; ok {
				return invalid(field+".ui", "%q is also %s's: one command per UI", command.UI, other)
			}
			uis[command.UI] = command.Name
		}
		if seen[command.Name] {
			return invalid(field, "%q twice", command.Name)
		}
		seen[command.Name] = true
		if command.Main {
			mains++
		}
		for where, path := range command.Path {
			if !known(GOOSes, where) && CheckPlatform(field, where) != nil {
				return invalid(field+".path", "%q is not an OS or a platform", where)
			}
			if err := CheckSafePath(field+".path."+where, path); err != nil {
				return err
			}
		}
		for platform := range release.Platforms {
			goos, goarch, _ := strings.Cut(platform, "/")
			if command.PathFor(goos, goarch) == "" {
				return invalid(field+".path", "no path for %s", platform)
			}
		}
		if menu := command.Menu; menu != nil {
			if err := CheckText(field+".menu.title", menu.Title, 64, true); err != nil {
				return err
			}
			if err := CheckText(field+".menu.comment", menu.Comment, 160, false); err != nil {
				return err
			}
			if menu.Icon != "" && menu.Icon != "icon" {
				return invalid(field+".menu.icon", "%q: \"icon\" (the version's icon) or nothing", menu.Icon)
			}
			for _, category := range menu.Categories {
				if !knownCategory(category) {
					return invalid(field+".menu.categories", "%q is not a freedesktop category", category)
				}
			}
		}
		if opens := command.Opens; opens != nil {
			for j, kind := range opens.FileTypes {
				kindField := fmt.Sprintf("%s.opens.file_types[%d]", field, j)
				if !mimeRule.MatchString(kind.MIME) {
					return invalid(kindField+".mime", "%q is not a MIME type", kind.MIME)
				}
				if len(kind.Extensions) == 0 || len(kind.Extensions) > 16 {
					return invalid(kindField+".extensions", "1 to 16")
				}
				for _, extension := range kind.Extensions {
					if !extRule.MatchString(extension) {
						return invalid(kindField+".extensions", "%q is not an extension (no dot)", extension)
					}
				}
				if err := CheckText(kindField+".description", kind.Description, 100, false); err != nil {
					return err
				}
				if kind.Default != "" && kind.Default != "ask" {
					return invalid(kindField+".default", "%q: only \"ask\" (never silently)", kind.Default)
				}
			}
			for j, scheme := range opens.URLSchemes {
				schemeField := fmt.Sprintf("%s.opens.url_schemes[%d]", field, j)
				if err := CheckSchemeClaim(schemeField+".scheme", scheme.Scheme); err != nil {
					return err
				}
				if scheme.Default != "" && scheme.Default != "ask" {
					return invalid(schemeField+".default", "%q: only \"ask\" (never silently)", scheme.Default)
				}
			}
		}
		if autostart := command.Autostart; autostart != nil {
			if !autostart.Ask {
				return invalid(field+".autostart.ask", "must be true: autostart is always asked first")
			}
			if len(autostart.Args) > 32 {
				return invalid(field+".autostart.args", "at most 32")
			}
			for _, arg := range autostart.Args {
				if err := checkLine(field+".autostart.args", arg, 256); err != nil {
					return err
				}
			}
		}
	}
	if mains != 1 {
		return invalid("release.commands", "%d main commands: exactly one", mains)
	}
	return nil
}

// checkLibraries checks a release's system libraries: per OS or
// platform, at most 16 each, a name, a library file's name, and packages
// by known package managers.
// hasDotDot is whether a folder has a ".." element.
func hasDotDot(folder string) bool {
	for _, element := range strings.FieldsFunc(folder, func(r rune) bool { return r == '/' || r == '\\' }) {
		if element == ".." {
			return true
		}
	}
	return false
}

func checkLibraries(release Release) error {
	for where, libraries := range release.SystemLibraries {
		field := "release.system_libraries." + where
		if !known(GOOSes, where) && CheckPlatform(field, where) != nil {
			return invalid(field, "%q is not an OS or a platform", where)
		}
		if len(libraries) == 0 || len(libraries) > 32 {
			return invalid(field, "1 to 32 libraries")
		}
		for i, library := range libraries {
			libraryField := fmt.Sprintf("%s[%d]", field, i)
			if library.Name == "" {
				return invalid(libraryField+".name", "none")
			}
			if err := checkLine(libraryField+".name", library.Name, 64); err != nil {
				return err
			}
			if !libraryRule.MatchString(library.File) {
				return invalid(libraryField+".file", "%q is not a library's file name", library.File)
			}
			if len(library.Folders) > 8 {
				return invalid(libraryField+".folders", "at most 8 folders")
			}
			for j, folder := range library.Folders {
				if !folderRule.MatchString(folder) || len(folder) > 260 || hasDotDot(folder) {
					return invalid(fmt.Sprintf("%s.folders[%d]", libraryField, j), "%q is not an absolute folder or one from a variable (%%NAME%%, $NAME), without ..", folder)
				}
			}
			for manager, name := range library.Packages {
				if !known(PackageManagers, manager) {
					return invalid(libraryField+".packages", "%q is not a package manager appkatalog knows (%s)", manager, strings.Join(PackageManagers, ", "))
				}
				if !packageRule.MatchString(name) {
					return invalid(libraryField+".packages."+manager, "%q is not a package's name", name)
				}
			}
		}
	}
	return nil
}

// checkRuntime checks a runtime's release (spec 2.5): its links, and
// nothing a person runs.
func checkRuntime(release Release) error {
	if len(release.Commands) > 0 {
		return invalid("release.commands", "a runtime has none")
	}
	if len(release.Data) > 0 {
		return invalid("release.data", "a runtime has none")
	}
	if len(release.Requires) > 0 {
		return invalid("release.requires", "a runtime needs no other")
	}
	for where, link := range release.Runtime.Link {
		field := "release.runtime.link." + where
		if !known(GOOSes, where) && CheckPlatform(field, where) != nil {
			return invalid(field, "%q is not an OS or a platform", where)
		}
		if err := CheckLink(field, link); err != nil {
			return err
		}
	}
	return nil
}

// CheckLink checks a runtime's link: 1 to 4 "/"-separated elements, each
// ^[a-z0-9][a-z0-9._-]{0,63}$, none "." or "..".
func CheckLink(field, link string) error {
	elements := strings.Split(link, "/")
	if link == "" || len(elements) > 4 {
		return invalid(field, "%q: 1 to 4 elements separated by /", link)
	}
	for _, element := range elements {
		if !linkRule.MatchString(element) || strings.Trim(element, ".") == "" || strings.Contains(element, "..") {
			return invalid(field, "%q: each element ^[a-z0-9][a-z0-9._-]{0,63}$, no .. in it", link)
		}
	}
	return nil
}

var linkRule = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// checkRequires checks a release's requirements: per OS or platform, 1
// to 8 each, another entry's ID and a version range.
func checkRequires(release Release) error {
	for where, requires := range release.Requires {
		field := "release.requires." + where
		if !known(GOOSes, where) && CheckPlatform(field, where) != nil {
			return invalid(field, "%q is not an OS or a platform", where)
		}
		if len(requires) == 0 || len(requires) > 8 {
			return invalid(field, "1 to 8 requirements")
		}
		seen := map[string]bool{}
		for i, requirement := range requires {
			each := fmt.Sprintf("%s[%d]", field, i)
			if err := CheckAppID(requirement.App); err != nil {
				return fmt.Errorf("%s.app: %w", each, err)
			}
			if requirement.App == release.App {
				return invalid(each+".app", "the release's own app")
			}
			if seen[requirement.App] {
				return invalid(each+".app", "%q twice", requirement.App)
			}
			seen[requirement.App] = true
			if _, err := ParseRange(requirement.Versions); err != nil {
				return fmt.Errorf("%s.versions: %w", each, err)
			}
		}
	}
	return nil
}

// CheckFile checks an archive's file object.
func CheckFile(field string, file File) error {
	if err := CheckFileName(field+".name", file.Name); err != nil {
		return err
	}
	switch file.Format {
	case TarXz:
		if !strings.HasSuffix(file.Name, ".tar.xz") {
			return invalid(field+".name", "%q: a tar.xz is named *.tar.xz", file.Name)
		}
	case Zip:
		if !strings.HasSuffix(file.Name, ".zip") {
			return invalid(field+".name", "%q: a zip is named *.zip", file.Name)
		}
	default:
		return invalid(field+".format", "%q: tar.xz or zip", file.Format)
	}
	if file.Size < 1 {
		return invalid(field+".size", "%d", file.Size)
	}
	if file.Unpacked < 0 {
		return invalid(field+".unpacked", "%d", file.Unpacked)
	}
	return CheckSHA256(field+".sha256", file.SHA256)
}

// CheckImage checks a picture's file object.
func CheckImage(field string, image Image, most int64) error {
	if err := CheckFileName(field+".name", image.Name); err != nil {
		return err
	}
	switch image.Type {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return invalid(field+".type", "%q: image/png, image/jpeg or image/webp", image.Type)
	}
	if image.Size < 1 || image.Size > most {
		return invalid(field+".size", "%d: 1 to %d bytes", image.Size, most)
	}
	if image.Width < 1 || image.Height < 1 || image.Width > MaxPixels || image.Height > MaxPixels {
		return invalid(field, "%dx%d: at most %dx%d", image.Width, image.Height, MaxPixels, MaxPixels)
	}
	return CheckSHA256(field+".sha256", image.SHA256)
}

// ParseApproval decodes and checks an approval's signed member.
func ParseApproval(doc SignedDoc) (ApprovalBody, error) {
	var body ApprovalBody
	if err := signedMember("approval", doc.Signed, &body); err != nil {
		return body, err
	}
	if body.Kind != KindApproval {
		return body, invalid("approval.kind", "%q", body.Kind)
	}
	if err := CheckRegistryID("approval.registry", body.Registry); err != nil {
		return body, err
	}
	if err := CheckAppID(body.App); err != nil {
		return body, err
	}
	if err := CheckVersion(body.Version); err != nil {
		return body, err
	}
	if err := CheckSHA256("approval.release_sha256", body.ReleaseSHA256); err != nil {
		return body, err
	}
	_, err := ParseTime("approval.at", body.At)
	return body, err
}

// ParseProof reads a proof file found at publisher's proof location.
func ParseProof(data []byte, publisher string) (Proof, error) {
	var proof Proof
	if len(data) > MaxProof {
		return proof, invalid("proof", "larger than %d bytes", MaxProof)
	}
	if err := Decode("proof", data, &proof); err != nil {
		return proof, err
	}
	if proof.Kind != KindProof || proof.Schema != Schema {
		return proof, invalid("proof.kind", "%q schema %d, not a proof file (%s)", proof.Kind, proof.Schema, KindProof)
	}
	if proof.Publisher != publisher {
		return proof, invalid("proof.publisher", "%q at the proof location of %q", proof.Publisher, publisher)
	}
	for i, key := range proof.Keys {
		if err := checkProofKey(fmt.Sprintf("proof.keys[%d]", i), key); err != nil {
			return proof, err
		}
	}
	for i, owned := range proof.Registries {
		field := fmt.Sprintf("proof.registries[%d]", i)
		if !validDomain(owned.ID) || (owned.ID != publisher && !strings.HasSuffix(owned.ID, "."+publisher)) {
			return proof, invalid(field+".id", "%q: a proof file names only registries of its own domain, %s", owned.ID, publisher)
		}
		if owned.URL == "" {
			return proof, invalid(field+".url", "empty")
		}
		if _, err := sign.ParseIDPublic(owned.Root); err != nil {
			return proof, fmt.Errorf("%s.root: %w", field, err)
		}
	}
	if len(proof.Also) > MaxAlso {
		return proof, invalid("proof.also", "%d places, at most %d", len(proof.Also), MaxAlso)
	}
	listed := map[string]bool{publisher: true}
	for i, place := range proof.Also {
		field := fmt.Sprintf("proof.also[%d]", i)
		if err := CheckPlaceName(place); err != nil {
			return proof, fmt.Errorf("%s: %w (a place is a domain, a forge account, or a forge account's repository)", field, err)
		}
		if listed[place] {
			return proof, invalid(field, "%q is listed twice, or is the publisher itself", place)
		}
		listed[place] = true
	}
	for i, key := range proof.Revoked {
		field := fmt.Sprintf("proof.revoked[%d]", i)
		if err := CheckKeyID(field+".id", key.ID); err != nil {
			return proof, err
		}
		if _, err := ParseTime(field+".compromised_since", key.CompromisedSince); err != nil {
			return proof, err
		}
	}
	return proof, nil
}

// checkProofKey checks a publisher key: its ID the one its public key
// gives, its retirement a time.
func checkProofKey(field string, key ProofKey) error {
	if _, err := sign.ParseIDPublic(key.ID + ":" + key.Public); err != nil {
		return invalid(field, "%v", err)
	}
	if key.Retired != "" {
		if _, err := ParseTime(field+".retired", key.Retired); err != nil {
			return err
		}
	}
	return nil
}

// ParseRotation decodes and checks a rotation statement's signed member;
// its signature (by From) is the caller's.
func ParseRotation(doc SignedDoc, publisher string) (RotationBody, error) {
	var body RotationBody
	if err := signedMember("rotation", doc.Signed, &body); err != nil {
		return body, err
	}
	if body.Kind != KindRotation || body.Publisher != publisher {
		return body, invalid("rotation", "%q for %q", body.Kind, body.Publisher)
	}
	if err := CheckKeyID("rotation.from", body.From); err != nil {
		return body, err
	}
	public, err := sign.ParsePublic(body.ToPublic)
	if err != nil || sign.KeyID(public) != body.To {
		return body, invalid("rotation.to", "the key %q is not %q", body.ToPublic, body.To)
	}
	_, err = ParseTime("rotation.at", body.At)
	return body, err
}

// Now is the clock; tests move it.
var Now = time.Now

// ErrPlacePublisher and ErrPlaceKey are why a further place's proof file
// does not count (CheckPlace).
var (
	ErrPlacePublisher = errors.New("names another publisher")
	ErrPlaceKey       = errors.New("a different key")
)

// CheckPlace checks the proof file a further place serves (spec 3.2a)
// against the publisher's own, main: a valid proof file naming the same
// publisher, listing each of main's current keys (not retired) with the
// same public key. Its own also and registries are not read.
func CheckPlace(data []byte, main Proof) error {
	var head struct {
		Publisher string `json:"publisher"`
	}
	if len(data) <= MaxProof && json.Unmarshal(data, &head) == nil && head.Publisher != "" && head.Publisher != main.Publisher {
		return fmt.Errorf("%w (%s)", ErrPlacePublisher, head.Publisher)
	}
	place, err := ParseProof(data, main.Publisher)
	if err != nil {
		return err
	}
	current := 0
	for _, key := range main.Keys {
		if key.Retired != "" {
			continue
		}
		current++
		found := false
		for _, listed := range place.Keys {
			if listed.ID == key.ID && listed.Public == key.Public {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%w (no %s)", ErrPlaceKey, key.ID)
		}
	}
	if current == 0 {
		return fmt.Errorf("%w (the publisher lists no current key)", ErrPlaceKey)
	}
	return nil
}
