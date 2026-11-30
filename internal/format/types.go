// Package format is appkatalog's registry format (spec 2, 3): the index,
// the listing, the manifest with its publisher-signed app and release
// records, approvals, the registry's keyring, the publisher's proof file
// and rotation statements; how each is read, and the rules every string
// from a registry is checked against before any use (spec 2.3,
// "Validation rules"). Strict means refused, never cleaned up.
//
// Signed members are kept as the bytes received (json.RawMessage): they
// are verified as received and then decoded from those same bytes, never
// re-serialised (spec 3.4). Decoding is encoding/json/v2's: member names
// matched exactly, duplicates and invalid UTF-8 refused, unknown members
// ignored (forward compatible).
package format

import (
	"encoding/json/jsontext"

	"github.com/codemodify/appkatalog/internal/sign"
)

// The kinds of document.
const (
	KindIndex    = "appkatalog/index"
	KindListing  = "appkatalog/listing"
	KindManifest = "appkatalog/manifest"
	KindApp      = "appkatalog/app-record"
	KindRelease  = "appkatalog/release"
	KindApproval = "appkatalog/approval"
	KindKeyring  = "appkatalog/registry-keys"
	KindProof    = "appkatalog/publisher"
	KindRotation = "appkatalog/rotation"
	KindSource   = "appkatalog/source"
)

// Schema is the one schema version this program reads.
const Schema = 1

// Raw is a JSON value kept as received.
type Raw = jsontext.Value

// Text is a text by language code, English always present.
type Text map[string]string

// In is the text in lang, else English.
func (thisRef Text) In(lang string) string {
	if text, ok := thisRef[lang]; ok && lang != "" {
		return text
	}
	return thisRef["en"]
}

// FileRef is a file the index pins by its hash: listing.json, a manifest.
type FileRef struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Latest is a channel's latest version.
type Latest struct {
	Version string `json:"version"`
	Seq     int64  `json:"seq"`
}

// Index is index.json as received.
type Index struct {
	Signed     Raw              `json:"signed"`
	Keyring    Keyring          `json:"keyring"`
	Signatures []sign.Signature `json:"signatures"`
}

// IndexBody is the index's signed member.
type IndexBody struct {
	Kind       string           `json:"kind"`
	Schema     int              `json:"schema"`
	Registry   RegistryInfo     `json:"registry"`
	Serial     int64            `json:"serial"`
	Issued     string           `json:"issued"`
	Expires    string           `json:"expires"`
	Expiry     string           `json:"expiry,omitempty"`
	Listing    FileRef          `json:"listing"`
	Apps       []IndexApp       `json:"apps"`
	Publishers []IndexPublisher `json:"publishers"`
	Yanked     []Yank           `json:"yanked"`
	Revoked    Revoked          `json:"revoked"`
	// Directory are the registries this one lists (spec 2.4): a client
	// following it adds them.
	Directory []DirectoryEntry `json:"directory,omitempty"`
}

// DirectoryEntry is a registry a directory lists (spec 2.4): its ID (a
// domain), name, base URL and root key (<id>:ed25519:<public>), and when
// the directory last checked it against the domain's proof file.
type DirectoryEntry struct {
	ID      string `json:"id"`
	Name    Text   `json:"name,omitempty"`
	URL     string `json:"url"`
	Root    string `json:"root"`
	Checked string `json:"checked"`
}

// RegistryInfo is who a registry is.
type RegistryInfo struct {
	ID   string `json:"id"`
	Name Text   `json:"name"`
	URL  string `json:"url"`
	Home string `json:"home,omitempty"`
}

// IndexApp is an app the index lists.
type IndexApp struct {
	ID       string            `json:"id"`
	Manifest FileRef           `json:"manifest"`
	Latest   map[string]Latest `json:"latest"`
}

// IndexPublisher is a publisher whose keys the registry checked at its
// proof location, and vouches for (owner, after M1): the public keys
// themselves and the publisher's signed rotations, so a client that
// cannot read the proof location (air-gapped) still verifies.
type IndexPublisher struct {
	ID        string      `json:"id"`
	Keys      []ProofKey  `json:"keys"`
	Rotations []SignedDoc `json:"rotations,omitempty"`
	Proof     string      `json:"proof"`
	Checked   string      `json:"checked"`
}

// Yank is a version hidden from new installs.
type Yank struct {
	App     string `json:"app"`
	Version string `json:"version"`
	At      string `json:"at"`
	Reason  Text   `json:"reason"`
}

// Revoked are the keys and versions marked dangerous.
type Revoked struct {
	Keys     []RevokedKey     `json:"keys"`
	Versions []RevokedVersion `json:"versions"`
}

// RevokedKey is a publisher key reported compromised.
type RevokedKey struct {
	Publisher        string `json:"publisher"`
	Key              string `json:"key"`
	CompromisedSince string `json:"compromised_since"`
	Reason           Text   `json:"reason"`
}

// RevokedVersion is a version marked dangerous.
type RevokedVersion struct {
	App     string `json:"app"`
	Version string `json:"version"`
	At      string `json:"at"`
	Advice  string `json:"advice"`
	Reason  Text   `json:"reason"`
}

// Keyring is the registry's keys, signed by its root key.
type Keyring struct {
	Signed     Raw              `json:"signed"`
	Signatures []sign.Signature `json:"signatures"`
}

// KeyringBody is the keyring's signed member.
type KeyringBody struct {
	Kind     string   `json:"kind"`
	Registry string   `json:"registry"`
	Root     KeyRef   `json:"root"`
	Index    []KeyRef `json:"index"`
	Approval []KeyRef `json:"approval"`
	Issued   string   `json:"issued"`
	Expires  string   `json:"expires"`
}

// KeyRef is a public key with its ID.
type KeyRef struct {
	ID     string `json:"id"`
	Public string `json:"public"`
}

// Listing is listing.json.
type Listing struct {
	Kind     string       `json:"kind"`
	Schema   int          `json:"schema"`
	Registry string       `json:"registry"`
	Serial   int64        `json:"serial"`
	Apps     []ListingApp `json:"apps"`
}

// ListingApp is what the list page draws of an app.
type ListingApp struct {
	ID        string                      `json:"id"`
	Publisher ListingPublisher            `json:"publisher"`
	Title     Text                        `json:"title"`
	Summary   Text                        `json:"summary"`
	Tags      []string                    `json:"tags,omitempty"`
	Icon      *Image                      `json:"icon,omitempty"`
	IconURLs  []string                    `json:"icon_urls,omitempty"`
	Latest    map[string]Latest           `json:"latest"`
	Sizes     map[string]map[string]int64 `json:"sizes"`
	Approved  map[string]bool             `json:"approved"`
}

// ListingPublisher is a publisher in the listing.
type ListingPublisher struct {
	ID   string `json:"id"`
	Name Text   `json:"name"`
}

// Manifest is apps/<publisher>/<name>.json as received.
type Manifest struct {
	Kind     string    `json:"kind"`
	Schema   int       `json:"schema"`
	App      SignedDoc `json:"app"`
	Versions []Version `json:"versions"`
}

// SignedDoc is a signed member and its one signature.
type SignedDoc struct {
	Signed    Raw            `json:"signed"`
	Signature sign.Signature `json:"signature"`
}

// Version is a version in a manifest.
type Version struct {
	Release   Raw                 `json:"release"`
	Signature sign.Signature      `json:"signature"`
	Approvals []SignedDoc         `json:"approvals"`
	URLs      map[string][]string `json:"urls"`
	Registry  VersionRegistry     `json:"registry"`
}

// VersionRegistry is what the registry says of a version.
type VersionRegistry struct {
	Seen string `json:"seen"`
}

// AppRecord is the publisher-signed app record.
type AppRecord struct {
	Kind        string            `json:"kind"`
	ID          string            `json:"id"`
	Publisher   Publisher         `json:"publisher"`
	Title       Text              `json:"title"`
	Summary     Text              `json:"summary"`
	Description Text              `json:"description,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	License     *License          `json:"license,omitempty"`
	Links       map[string]string `json:"links,omitempty"`
	Channels    []string          `json:"channels"`
}

// Publisher is who publishes an app.
type Publisher struct {
	ID   string `json:"id"`
	Name Text   `json:"name"`
	URL  string `json:"url,omitempty"`
}

// License is an app's licence.
type License struct {
	SPDX string `json:"spdx,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Release is the publisher-signed release record: every field of a
// version but its download URLs.
type Release struct {
	Kind        string              `json:"kind"`
	App         string              `json:"app"`
	Version     string              `json:"version"`
	Seq         int64               `json:"seq"`
	Channels    []string            `json:"channels"`
	Published   string              `json:"published"`
	Notes       Text                `json:"notes,omitempty"`
	Platforms   map[string]Platform `json:"platforms"`
	Commands    []Command           `json:"commands"`
	Media       Media               `json:"media"`
	Permissions []string            `json:"permissions,omitempty"`
	Data        map[string][]string `json:"data,omitempty"`
	// SystemLibraries are the system's libraries the release needs and
	// does not carry, per OS or platform ("linux", "linux/amd64"; a
	// platform's list in place of its OS's): appkatalog checks for them
	// before an install and shows the command that installs them (spec
	// 2.3, 5.1), never installing them itself.
	SystemLibraries map[string][]Library `json:"system_libraries,omitempty"`
	// Requires are the runtimes the release needs (spec 2.5), per OS or
	// platform as SystemLibraries: installed first when missing.
	Requires map[string][]Requirement `json:"requires,omitempty"`
	// Runtime makes the release a runtime (spec 2.5): no commands, no
	// data, no requires; nil for an app.
	Runtime *Runtime `json:"runtime,omitempty"`
}

// Requirement is a runtime a release needs: its ID and the range of its
// versions that serve (VersionRange's syntax; "" any).
type Requirement struct {
	App      string `json:"app"`
	Versions string `json:"versions,omitempty"`
}

// Runtime is what makes a release a runtime: Link, per OS or platform
// (the platform's first), is the path below the library place
// (~/.local/lib, /usr/local/lib) the active version's folder is shown at.
type Runtime struct {
	Link map[string]string `json:"link,omitempty"`
}

// RequiresFor is the runtimes the release needs on goos/goarch: the
// platform's list first, then the OS's.
func (thisRef Release) RequiresFor(goos, goarch string) []Requirement {
	if requires, ok := thisRef.Requires[goos+"/"+goarch]; ok {
		return requires
	}
	return thisRef.Requires[goos]
}

// LinkFor is a runtime's link on goos/goarch, "" when it has none there
// (or the release is no runtime).
func (thisRef Release) LinkFor(goos, goarch string) string {
	if thisRef.Runtime == nil {
		return ""
	}
	if link, ok := thisRef.Runtime.Link[goos+"/"+goarch]; ok {
		return link
	}
	return thisRef.Runtime.Link[goos]
}

// LibrariesFor is the system libraries the release needs on goos/goarch:
// the platform's list first, then the OS's.
func (thisRef Release) LibrariesFor(goos, goarch string) []Library {
	if libraries, ok := thisRef.SystemLibraries[goos+"/"+goarch]; ok {
		return libraries
	}
	return thisRef.SystemLibraries[goos]
}

// Library is one system library a release needs.
type Library struct {
	// Name is the library in words, as people know it: "libmpv",
	// "WebKitGTK 4.1".
	Name string `json:"name"`
	// File is the library's file as the system's loader finds it: a
	// soname on Linux and the BSDs ("libmpv.so.2"), a dylib on macOS
	// ("libmpv.2.dylib"), a DLL on Windows ("libmpv-2.dll"). A file
	// named File or File followed by "." and more ("libmpv.so" finds
	// libmpv.so.2) in the system's library folders is the library.
	File string `json:"file"`
	// Packages are the package that brings it, per package manager: apt,
	// dnf, pacman, apk, zypper, pkg (FreeBSD), pkg_add (OpenBSD), pkgin
	// (NetBSD), brew, port (MacPorts), winget, choco.
	Packages map[string]string `json:"packages,omitempty"`
	// Folders are more folders File may be in, beside the system's
	// library folders: where a package that puts it on no loader's path
	// keeps it (Windows' mpv.net: %LOCALAPPDATA%\Programs\mpv.net). At
	// most 8, each with environment variables, %NAME% on Windows, $NAME
	// or ${NAME} elsewhere; a folder is looked in only when each of its
	// variables is set and it is absolute once they are filled in (never
	// a relative folder, never the current one). No ".." in them.
	Folders []string `json:"folders,omitempty"`
}

// The package managers a Library's Packages name.
var PackageManagers = []string{"apt", "dnf", "pacman", "apk", "zypper", "pkg", "pkg_add", "pkgin", "brew", "port", "winget", "choco"}

// Platform is a release's build for one os/arch.
type Platform struct {
	File  File   `json:"file"`
	MinOS string `json:"min_os,omitempty"`
}

// File is a release's archive.
type File struct {
	Name     string `json:"name"`
	Format   string `json:"format"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Unpacked int64  `json:"unpacked"`
}

// The archive formats (portable archives only).
const (
	TarXz = "tar.xz"
	Zip   = "zip"
)

// Command is a command a release puts on PATH.
type Command struct {
	Name string `json:"name"`
	Main bool   `json:"main,omitempty"`
	// UI says the command is one of the app's user interfaces, and how
	// the UIs' Run starts it (spec 2.3, 6.2): UIGUI, UITUI, UIWUI; ""
	// is no UI (a daemon, a CLI), never in Run's menu.
	UI        string            `json:"ui,omitempty"`
	Path      map[string]string `json:"path"`
	Menu      *Menu             `json:"menu,omitempty"`
	Opens     *Opens            `json:"opens,omitempty"`
	Autostart *Autostart        `json:"autostart,omitempty"`
}

// The UIs a command can be.
const (
	// UIGUI is a desktop window: Run starts the command.
	UIGUI = "gui"
	// UITUI is a terminal UI: Run starts it in a terminal window
	// (system-open's Terminal).
	UITUI = "tui"
	// UIWUI is a web UI: Run starts "<command> open", which starts the
	// WUI's server when none answers and opens its signed launch link in
	// the browser (the suite's WUIs' standard, spec 2.3).
	UIWUI = "wui"
)

// UIs are the command UIs in Run's menu order.
var UIs = []string{UIGUI, UITUI, UIWUI}

// PathFor is the command's path on goos/goarch: per platform first, then
// per OS; "" when it has none there.
func (thisRef Command) PathFor(goos, goarch string) string {
	if path, ok := thisRef.Path[goos+"/"+goarch]; ok {
		return path
	}
	return thisRef.Path[goos]
}

// Menu is a desktop menu entry.
type Menu struct {
	Title      Text     `json:"title"`
	Comment    Text     `json:"comment,omitempty"`
	Icon       string   `json:"icon,omitempty"`
	Categories []string `json:"categories,omitempty"`
	Terminal   bool     `json:"terminal,omitempty"`
}

// Opens are the file types and URL schemes a command opens.
type Opens struct {
	FileTypes  []FileType  `json:"file_types,omitempty"`
	URLSchemes []URLScheme `json:"url_schemes,omitempty"`
}

// FileType is a file type a command opens.
type FileType struct {
	MIME        string   `json:"mime"`
	Extensions  []string `json:"extensions"`
	Description Text     `json:"description,omitempty"`
	Default     string   `json:"default,omitempty"`
}

// URLScheme is a URL scheme a command handles.
type URLScheme struct {
	Scheme  string `json:"scheme"`
	Default string `json:"default,omitempty"`
}

// Autostart starts a command at login, always asked first.
type Autostart struct {
	Args []string `json:"args,omitempty"`
	Ask  bool     `json:"ask"`
}

// Media are a release's pictures.
type Media struct {
	Icon        *Image       `json:"icon,omitempty"`
	Screenshots []Screenshot `json:"screenshots,omitempty"`
}

// Image is a picture file.
type Image struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Screenshot is a screenshot and its caption.
type Screenshot struct {
	File    Image `json:"file"`
	Caption Text  `json:"caption,omitempty"`
}

// ApprovalBody is an approval's signed member.
type ApprovalBody struct {
	Kind          string `json:"kind"`
	Registry      string `json:"registry"`
	App           string `json:"app"`
	Version       string `json:"version"`
	ReleaseSHA256 string `json:"release_sha256"`
	At            string `json:"at"`
}

// Proof is a publisher's proof file, appkatalog.json at its proof
// location.
type Proof struct {
	Kind      string       `json:"kind"`
	Schema    int          `json:"schema"`
	Publisher string       `json:"publisher"`
	Name      Text         `json:"name,omitempty"`
	URL       string       `json:"url,omitempty"`
	Keys      []ProofKey   `json:"keys"`
	Rotations []SignedDoc  `json:"rotations"`
	Revoked   []RevokedOwn `json:"revoked"`
	// Registries are the registries the domain owns (spec 2.4): a
	// directory lists one only when it is named here with its root key.
	Registries []ProofRegistry `json:"registries,omitempty"`
	// Also are further places that serve the same proof file, each a
	// domain or a forge account (spec 3.2a): a place counts when its proof
	// file names this publisher and its keys.
	Also []string `json:"also,omitempty"`
}

// ProofRegistry is a registry a proof file's domain owns: its ID, base
// URL and root key (<id>:ed25519:<public>).
type ProofRegistry struct {
	ID   string `json:"id"`
	URL  string `json:"url"`
	Root string `json:"root"`
}

// ProofKey is a publisher key: valid for new releases without Retired,
// and for releases first seen before Retired with it.
type ProofKey struct {
	ID      string `json:"id"`
	Public  string `json:"public"`
	Added   string `json:"added,omitempty"`
	Retired string `json:"retired,omitempty"`
}

// RevokedOwn is a key the publisher itself revoked.
type RevokedOwn struct {
	ID               string `json:"id"`
	Public           string `json:"public,omitempty"`
	CompromisedSince string `json:"compromised_since"`
	Reason           Text   `json:"reason,omitempty"`
}

// RotationBody is a rotation statement's signed member, signed by From.
type RotationBody struct {
	Kind      string `json:"kind"`
	Publisher string `json:"publisher"`
	From      string `json:"from"`
	To        string `json:"to"`
	ToPublic  string `json:"to_public"`
	At        string `json:"at"`
}
