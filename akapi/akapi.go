// Package akapi is the contract between appkatalogd, which owns every
// piece of appkatalog's state (the registries, what is installed, the
// trusted keys, the jobs), and its clients: the CLI now, the GUI, TUI and
// WUI later (spec 4.2). Clients only draw what the daemon describes and
// ask it to act.
//
// The stubs are generated:
//
//	go generate ./akapi
package akapi

import (
	"context"

	"goframework.io/app-spec/protocol"
)

//go:generate go run goframework.io/app-plugin/stub Katalog
//go:generate go run goframework.io/app-plugin/stub -typescript ../web/src/akapi.ts -client app-client-typescript -states Katalog=KatalogStates Katalog

// Version is the API's version.
const Version = "0.1.0"

// SocketName is the daemon's Unix socket (a named pipe on Windows) in
// the user's runtime folder (vfs-source-disk's UserPlaces("appkatalog")).
const SocketName = "appkatalogd.sock"

// WebSocketName is the daemon's second Unix socket, an HTTP server taking
// the pages' WebSockets (app-spec's Clients.Handler, LocalHandler): the
// GUI's and the WUI's page servers pass their page's WebSocket on to it,
// so the daemon opens no TCP port (spec 6.1).
const WebSocketName = "appkatalogd-web.sock"

// Katalog is offered by appkatalogd to its clients.
type Katalog interface {
	// Catalogue is the merged list of every enabled registry's apps and
	// every installed app (spec 6.3).
	Catalogue(ctx context.Context, filter Filter) ([]Row, error)
	// Find is the full IDs of the known apps a bare name names: a full ID
	// is itself when known; "commander" every known */commander.
	Find(ctx context.Context, name string) ([]string, error)
	// App is an app's details.
	App(ctx context.Context, id string) (Details, error)
	// Install starts an install job.
	Install(ctx context.Context, request InstallRequest) (Job, error)
	// Update starts an update job for each app asked (all with All) that
	// has an update and is not held.
	Update(ctx context.Context, request UpdateRequest) ([]Job, error)
	// Remove starts a job removing a version, or the whole app.
	Remove(ctx context.Context, request RemoveRequest) (Job, error)
	// SetActive switches the app's active version, at once.
	SetActive(ctx context.Context, request SetActiveRequest) (SetActiveResult, error)
	// SetPolicy sets how the app's updates are handled.
	SetPolicy(ctx context.Context, request PolicyRequest) (Row, error)
	// SetChannel subscribes the app to a channel.
	SetChannel(ctx context.Context, request ChannelRequest) (Row, error)
	// SetSource sets the registry the app's updates follow.
	SetSource(ctx context.Context, request SourceRequest) (Row, error)
	// Registries are the user's registries, in order.
	Registries(ctx context.Context) ([]Registry, error)
	// AddRegistry adds a registry, reading its index first.
	AddRegistry(ctx context.Context, request AddRegistryRequest) (Registry, error)
	// RemoveRegistry removes a registry (installed apps stay).
	RemoveRegistry(ctx context.Context, id string) ([]Registry, error)
	// EnableRegistry turns a registry on or off.
	EnableRegistry(ctx context.Context, request EnableRequest) ([]Registry, error)
	// MoveRegistry moves a registry to a position in the order.
	MoveRegistry(ctx context.Context, request MoveRequest) ([]Registry, error)
	// Refresh reads a registry again ("" every one) and waits for it.
	Refresh(ctx context.Context, id string) ([]Registry, error)
	// Settings are the user's settings.
	Settings(ctx context.Context) (Settings, error)
	// SetSettings changes the user's settings.
	SetSettings(ctx context.Context, settings Settings) (Settings, error)
	// Jobs are the jobs running, queued and recently ended.
	Jobs(ctx context.Context) ([]Job, error)
	// Cancel cancels a job.
	Cancel(ctx context.Context, id string) (Job, error)
	// Trust is the pinned publisher keys.
	Trust(ctx context.Context) ([]Publisher, error)
	// AcceptKey accepts a publisher's key: one a key change showed (by
	// its ID), or one given whole ("<id>:ed25519:<key>"), pinned at once.
	AcceptKey(ctx context.Context, request AcceptRequest) (Publisher, error)
	// ForgetPublisher forgets a publisher's pinned keys.
	ForgetPublisher(ctx context.Context, publisher string) ([]Publisher, error)
	// Pins are the folder pins appkatalog wrote.
	Pins(ctx context.Context) ([]Pin, error)
	// Pin pins an app's version in a folder (its .appkatalog-pins).
	Pin(ctx context.Context, request PinRequest) (Pin, error)
	// Unpin takes an app's pin out of a folder.
	Unpin(ctx context.Context, request UnpinRequest) ([]Pin, error)
	// Storage is the sizes of the apps and the cache.
	Storage(ctx context.Context) (Storage, error)
	// EnsureEdition starts the installs of what App Katalog itself needs
	// here and has not (its desktop UI's runtime, spec 2.5), or gives the
	// ones running; none when nothing is missing.
	EnsureEdition(ctx context.Context) ([]Job, error)
	// Self is App Katalog itself: its version, its update, the runtimes.
	Self(ctx context.Context) (SelfInfo, error)
	// UpdateSelf updates App Katalog now when its registry has a newer
	// version (a held update too: the person asked), then restarts it.
	UpdateSelf(ctx context.Context) (SelfInfo, error)
	// ClearCache empties the download and picture cache.
	ClearCache(ctx context.Context) (Storage, error)
	// Doctor checks the daemon's side of things.
	Doctor(ctx context.Context) (Doctor, error)
	// Media is a picture (an icon, a screenshot) as a PNG the daemon
	// made, by its source's SHA-256 (Row.Icon, Picture.Media).
	Media(ctx context.Context, id string) ([]byte, error)
	// Fleet is the machine's fleet: enrolled (the system daemon), or
	// managed by the machine's policy (a user's daemon), or neither.
	Fleet(ctx context.Context) (FleetStatus, error)
	// FleetJoin enrols the machine in a fleet (spec 10.1): the system
	// daemon only.
	FleetJoin(ctx context.Context, request FleetJoinRequest) (FleetStatus, error)
	// FleetLeave leaves the fleet (the policy's rules end).
	FleetLeave(ctx context.Context) (FleetStatus, error)
	// Remote is remote access's state (spec 4.4).
	Remote(ctx context.Context) (RemoteStatus, error)
	// RemoteEnable turns remote access on: a wss:// listener, TLS from the
	// certificate files given or one the daemon makes.
	RemoteEnable(ctx context.Context, request RemoteEnableRequest) (RemoteStatus, error)
	// RemoteDisable turns it off.
	RemoteDisable(ctx context.Context) (RemoteStatus, error)
	// RemoteToken makes a remote client's token, shown once.
	RemoteToken(ctx context.Context, request RemoteTokenRequest) (RemoteToken, error)
	// RemoteRevoke forgets a remote client's token.
	RemoteRevoke(ctx context.Context, name string) (RemoteStatus, error)
	// Brand is the edition's brand (spec 8.5): what the UIs show.
	Brand(ctx context.Context) (BrandInfo, error)
}

// BrandInfo is the edition's brand: appkatalog's own when ID is "".
type BrandInfo struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	About      string `json:"about,omitempty"`
	PoweredBy  bool   `json:"powered_by"`
	Accent     string `json:"accent,omitempty"`
	AccentDark string `json:"accent_dark,omitempty"`
	// Logo says the edition has a logo (the page's /brand-logo.png).
	Logo bool `json:"logo,omitempty"`
	// Serial is its config's; Locked its registries users keep;
	// UserRegistries whether users may add others.
	Serial         int64    `json:"serial,omitempty"`
	Locked         []string `json:"locked,omitempty"`
	UserRegistries bool     `json:"user_registries"`
}

// FleetStatus is the machine's fleet.
type FleetStatus struct {
	// Enrolled: this daemon is in a fleet; Managed: a fleet's rules apply
	// here (a user's daemon on an enrolled machine too).
	Enrolled bool     `json:"enrolled"`
	Managed  bool     `json:"managed"`
	Fleet    string   `json:"fleet,omitempty"`
	URL      string   `json:"url,omitempty"`
	Machine  string   `json:"machine,omitempty"`
	Groups   []string `json:"groups,omitempty"`
	Serial   int64    `json:"serial,omitempty"`
	Expired  bool     `json:"expired,omitempty"`
	Contact  string   `json:"contact,omitempty"`
	Problem  string   `json:"problem,omitempty"`
	// System says this daemon is the machine's system daemon.
	System bool `json:"system,omitempty"`
}

// FleetJoinRequest enrols the machine.
type FleetJoinRequest struct {
	URL  string `json:"url"`
	Code string `json:"code"`
	// Key is the fleet's policy key, <id>:ed25519:<key>.
	Key string `json:"key"`
}

// RemoteStatus is remote access's state.
type RemoteStatus struct {
	On     bool   `json:"on"`
	Listen string `json:"listen,omitempty"`
	// Fingerprint is the certificate's SHA-256, sha256:<hex>, for the
	// other side's --fingerprint.
	Fingerprint string         `json:"fingerprint,omitempty"`
	Tokens      []RemoteClient `json:"tokens"`
}

// RemoteClient is a remote client's token, without its secret.
type RemoteClient struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Created string `json:"created"`
}

// RemoteEnableRequest turns remote access on.
type RemoteEnableRequest struct {
	// Listen is host:port, "0.0.0.0:7443".
	Listen string `json:"listen"`
	// Cert and Key are PEM files; empty: a certificate the daemon makes.
	Cert string `json:"cert,omitempty"`
	Key  string `json:"key,omitempty"`
}

// RemoteTokenRequest asks for a remote client's token.
type RemoteTokenRequest struct {
	Name string `json:"name"`
	// Role: "view" reads; "manage" also installs, updates, removes.
	Role string `json:"role"`
}

// RemoteToken is a new token, shown once.
type RemoteToken struct {
	RemoteClient
	Token string `json:"token"`
}

// JobsEvent is the jobs' state (app-spec's states): every client is given
// the newest list at each connection, then each newer one.
const JobsEvent = "katalog.jobs"

// JobsState is JobsEvent's state.
type JobsState struct {
	Jobs []Job `json:"jobs"`
}

// CatalogueEvent is the catalogue's state (app-spec's states): its
// Revision grows at each change (an install ended, a registry refreshed,
// a policy set), and the UIs ask Catalogue again and patch their rows in
// place (spec 6.2: no reloads); Updates is the apps with an update (the
// toggle's count, Update all, the tray's badge); Problems are what the
// UIs show in their strip while they last.
const CatalogueEvent = "katalog.catalogue"

// CatalogueState is CatalogueEvent's state.
type CatalogueState struct {
	Revision int64     `json:"revision"`
	Updates  int       `json:"updates"`
	Problems []Problem `json:"problems"`
}

// Problem is something wrong for the UIs' strip.
type Problem struct {
	// Kind: "registry" (not refreshed), "key-changed", "revoked".
	Kind string `json:"kind"`
	// Subject is the registry's, the publisher's or the app's ID.
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// KatalogStates are the states the daemon keeps.
var KatalogStates = protocol.States{JobsEvent: JobsState{}, CatalogueEvent: CatalogueState{}}

// Filter narrows the catalogue.
type Filter struct {
	// Words are matched in IDs, titles, summaries and tags.
	Words string `json:"words,omitempty"`
	// Installed keeps installed apps only.
	Installed bool `json:"installed,omitempty"`
	// Updates keeps apps with an update only.
	Updates bool `json:"updates,omitempty"`
	// Registry keeps one registry's apps.
	Registry string `json:"registry,omitempty"`
}

// Row is an app in the catalogue.
type Row struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	Publisher string   `json:"publisher"`
	Tags      []string `json:"tags,omitempty"`
	// Registries are the registries listing it.
	Registries []string `json:"registries,omitempty"`
	// Latest is the newest version on the subscribed channel, for this
	// platform; "" when none runs here.
	Latest string `json:"latest,omitempty"`
	// Installed are the installed versions, oldest first.
	Installed []string `json:"installed,omitempty"`
	Active    string   `json:"active,omitempty"`
	Update    bool     `json:"update,omitempty"`
	Approved  bool     `json:"approved,omitempty"`
	Channel   string   `json:"channel,omitempty"`
	Policy    string   `json:"policy,omitempty"`
	Hold      string   `json:"hold,omitempty"`
	Source    string   `json:"source,omitempty"`
	// Size is the latest version's download size for this platform.
	Size int64 `json:"size,omitempty"`
	// Marks: "revoked", "yanked", "key-changed", "source-unavailable",
	// "registry-expired", "required" (by the machine's fleet policy),
	// "org-pinned" (held by it at Hold).
	Marks []string `json:"marks,omitempty"`
	// Job is the app's current job's ID.
	Job string `json:"job,omitempty"`
	// Icon is the app's icon (Media's ID), "" when it has none.
	Icon string `json:"icon,omitempty"`
	// Unpacked is the latest version's size on disk for this platform.
	Unpacked int64 `json:"unpacked,omitempty"`
	// Command is the main command's name; Menu says it has a menu entry
	// (a desktop app the UIs can Open).
	Command string `json:"command,omitempty"`
	Menu    bool   `json:"menu,omitempty"`
	// UIs are the app's user interfaces (the commands with a ui role,
	// spec 2.3) in Run's order, gui, tui, wui: Run starts the one, or
	// offers a menu of them; none is the main command (Open, as before).
	UIs []UI `json:"uis,omitempty"`
	// Needs is the system libraries the version an install takes needs
	// and this machine has not (spec 5.1), nil when none.
	Needs *Needs `json:"needs,omitempty"`
	// PublisherName is the publisher's display name.
	PublisherName string `json:"publisher_name,omitempty"`
	// Asks is what a first install of the latest version asks (spec
	// 6.4), nil when nothing or when installed.
	Asks *Asks `json:"asks,omitempty"`
	// Answers are what the person said at the first install, when
	// installed.
	Answers *Answers `json:"answers,omitempty"`
	// Runtime says the entry is a runtime (spec 2.5): apps need it,
	// nobody runs it.
	Runtime bool `json:"runtime,omitempty"`
	// NeededBy are, for a runtime, the installed apps that need it (their
	// titles; "App Katalog" for its own desktop UI): it is not removed
	// while any is there.
	NeededBy []string `json:"needed_by,omitempty"`
	// Requires are, for an app, the runtimes its active version (else
	// the latest) needs here, in words: "CEF 156.0.28 or later".
	Requires []string `json:"requires,omitempty"`
}

// UI is one of an app's user interfaces.
type UI struct {
	// Kind is "gui", "tui" or "wui".
	Kind string `json:"kind"`
	// Command is its command's name.
	Command string `json:"command"`
}

// Needs is the system libraries missing for an app, and how to install
// them: appkatalog never does (no sudo of its own); the person runs
// Command, then Retry checks again.
type Needs struct {
	// Libraries are the missing libraries' names ("libmpv").
	Libraries []string `json:"libraries"`
	// Files are their files ("libmpv.so.2").
	Files []string `json:"files"`
	// Command is the command installing them with this system's package
	// manager ("sudo apt install libmpv2"), "" when the manifest names
	// no package for it.
	Command string `json:"command,omitempty"`
	// Text is it in words, the same in every UI.
	Text string `json:"text"`
}

// Asks are the first install's questions, from the manifest: the file
// types and URL schemes whose default is "ask", and an autostart.
type Asks struct {
	// FileTypes are the types in words: "Commander sessions (.cmdsession)".
	FileTypes []string `json:"file_types,omitempty"`
	// Schemes are the URL schemes: "commander".
	Schemes   []string `json:"schemes,omitempty"`
	Autostart bool     `json:"autostart,omitempty"`
}

// Answers are the first install's answers, kept.
type Answers struct {
	Defaults  bool `json:"defaults"`
	Handlers  bool `json:"handlers"`
	Autostart bool `json:"autostart"`
}

// Details is an app's details.
type Details struct {
	Row
	Description string `json:"description,omitempty"`
	// License is the SPDX expression, LicenseURL the licence text's URL
	// (the manifest's license.spdx and license.url).
	License    string            `json:"license,omitempty"`
	LicenseURL string            `json:"license_url,omitempty"`
	Links      map[string]string `json:"links,omitempty"`
	Channels   []string          `json:"channels,omitempty"`
	Versions   []VersionInfo     `json:"versions"`
	// Key is the publisher key's state: "pinned", "first-install",
	// "changed" (updates stop until accepted).
	Key string `json:"key,omitempty"`
	// Data are its data folders, as paths on this machine.
	Data []string `json:"data,omitempty"`
	Pins []Pin    `json:"pins,omitempty"`
	// DescriptionHTML is Description as safe HTML (no raw HTML, links to
	// http and https only).
	DescriptionHTML string `json:"description_html,omitempty"`
	// Screenshots are the latest version's, in order.
	Screenshots []Picture `json:"screenshots,omitempty"`
	// Permissions are what the latest version declares.
	Permissions []string `json:"permissions,omitempty"`
	// DataSize is the size of its data folders that exist.
	DataSize int64 `json:"data_size,omitempty"`
	// Trust is the publisher's pinned keys (ID "" when none are pinned
	// yet).
	Trust Publisher `json:"trust"`
}

// Picture is a screenshot.
type Picture struct {
	// Media is the picture's ID for Media.
	Media   string `json:"media"`
	Caption string `json:"caption,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

// VersionInfo is a version of an app.
type VersionInfo struct {
	Version   string   `json:"version"`
	Seq       int64    `json:"seq"`
	Channels  []string `json:"channels,omitempty"`
	Published string   `json:"published,omitempty"`
	// State: "active", "installed", "available".
	State    string `json:"state"`
	Yanked   bool   `json:"yanked,omitempty"`
	Revoked  string `json:"revoked,omitempty"`
	Approved bool   `json:"approved,omitempty"`
	Size     int64  `json:"size,omitempty"`
	// Runs is whether it has a build for this platform and this OS is new
	// enough.
	Runs bool `json:"runs"`
	// Notes are the version's changelog (the signed release's optional
	// notes, which the packager takes from the developer's CHANGELOG
	// section or notes folder), "" when it has none.
	Notes string `json:"notes,omitempty"`
	// NotesHTML is Notes as safe HTML.
	NotesHTML string `json:"notes_html,omitempty"`
	// Folder is where an installed version is, on the daemon's machine;
	// "" when it is not installed.
	Folder string `json:"folder,omitempty"`
}

// InstallRequest asks for an install.
type InstallRequest struct {
	ID string `json:"id"`
	// Version is a version, or "" for Channel's (or the subscribed
	// channel's) latest.
	Version string `json:"version,omitempty"`
	Channel string `json:"channel,omitempty"`
	// Use makes it active even when it is not the newest installed.
	Use bool `json:"use,omitempty"`
	// AllowYanked installs a yanked version asked for explicitly (CLI
	// only, spec 3.6).
	AllowYanked bool `json:"allow_yanked,omitempty"`
	// The first install's answers (spec 6.4; Row.Asks says what the app
	// asks): Defaults makes it the default for the file types it asks to
	// open, Handlers for the URL schemes it asks to handle, Autostart
	// starts it at login. Each is no unless the person said yes.
	Defaults  bool `json:"defaults,omitempty"`
	Handlers  bool `json:"handlers,omitempty"`
	Autostart bool `json:"autostart,omitempty"`
	// TakeCommands lets the app take command names another app owns.
	TakeCommands bool `json:"take_commands,omitempty"`
	// For is the app a runtime is installed for (spec 2.5): it is then
	// removed with the last app needing it. "" is the person's own
	// install, kept until they remove it.
	For string `json:"for,omitempty"`
}

// UpdateRequest asks for updates.
type UpdateRequest struct {
	IDs []string `json:"ids,omitempty"`
	All bool     `json:"all,omitempty"`
}

// RemoveRequest asks to remove a version or an app.
type RemoveRequest struct {
	ID string `json:"id"`
	// Version is "" for the whole app.
	Version string `json:"version,omitempty"`
	// Data also removes the app's data folders.
	Data bool `json:"data,omitempty"`
	// Leaving says App Katalog itself is being taken away (appkatalog
	// uninstall): a runtime only App Katalog's own UI needs is removed.
	Leaving bool `json:"leaving,omitempty"`
}

// SetActiveRequest switches the active version.
type SetActiveRequest struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// SetActiveResult says what the switch did.
type SetActiveResult struct {
	Row Row `json:"row"`
	// Held is set when an older version was made active: updates are
	// held at it until the policy changes.
	Held bool `json:"held,omitempty"`
}

// The update policies.
const (
	PolicyNotify = "notify"
	PolicyAuto   = "auto"
	PolicyHold   = "hold"
)

// PolicyRequest sets an app's update policy.
type PolicyRequest struct {
	ID     string `json:"id"`
	Policy string `json:"policy"`
	// Hold is the version held at (Policy hold); "" the active one.
	Hold string `json:"hold,omitempty"`
}

// ChannelRequest subscribes an app to a channel.
type ChannelRequest struct {
	ID      string `json:"id"`
	Channel string `json:"channel"`
}

// SourceRequest sets the registry an app's updates follow.
type SourceRequest struct {
	ID       string `json:"id"`
	Registry string `json:"registry"`
}

// Registry is a registry as the daemon knows it.
type Registry struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
	// Root is the pinned root key, "<id>:ed25519:<key>".
	Root string `json:"root,omitempty"`
	// FirstUse says the root was pinned at first use, not given.
	FirstUse  bool   `json:"first_use,omitempty"`
	Serial    int64  `json:"serial,omitempty"`
	Refreshed string `json:"refreshed,omitempty"`
	Expires   string `json:"expires,omitempty"`
	// Problem is why the last refresh failed ("" when it did not).
	Problem string `json:"problem,omitempty"`
	Apps    int    `json:"apps"`
	// Follow says its directory's registries are added (spec 2.4); Via
	// names the registry whose directory listed this one.
	Follow bool   `json:"follow,omitempty"`
	Via    string `json:"via,omitempty"`
	// BuiltIn is the edition's own registry, baked into appkatalogd (the
	// directory, appkatalog.net: the platform, not a publisher; the owner
	// 2026-12-03): never removed, turned off or moved, and not listed with
	// the user's registries (the UIs leave it out; the CLI's --all shows it).
	BuiltIn bool `json:"built_in,omitempty"`
}

// SelfInfo is App Katalog itself (Settings' About, the CLI's self): never
// an app of its own list (the owner, 2026-12-03).
type SelfInfo struct {
	// App is its own app's ID; Version the running daemon's.
	App     string `json:"app"`
	Version string `json:"version"`
	// Latest is the newest version its registry offers ("" none known);
	// Update says it is newer than Version; Held that updates wait (the
	// person's hold, the organisation's pin or update window).
	Latest string `json:"latest,omitempty"`
	Update bool   `json:"update,omitempty"`
	Held   bool   `json:"held,omitempty"`
	// Job is a self-update running ("" none).
	Job string `json:"job,omitempty"`
	// Runtimes are the runtimes installed (spec 2.5), with what needs each.
	Runtimes []SelfRuntime `json:"runtimes"`
}

// SelfRuntime is a runtime installed, and what needs it.
type SelfRuntime struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Version  string   `json:"version"`
	NeededBy []string `json:"needed_by"`
}

// AddRegistryRequest adds a registry.
type AddRegistryRequest struct {
	URL string `json:"url"`
	// Key is its root key, "<id>:ed25519:<key>"; "" pins the one it shows
	// (trust on first use, with a warning).
	Key string `json:"key,omitempty"`
	// Follow adds the registries its directory lists (spec 2.4).
	Follow bool `json:"follow,omitempty"`
}

// EnableRequest turns a registry on or off.
type EnableRequest struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// MoveRequest moves a registry.
type MoveRequest struct {
	ID       string `json:"id"`
	Position int    `json:"position"`
}

// Settings are the user's settings (spec 4.5).
type Settings struct {
	Language string `json:"language,omitempty"`
	// CheckHours is how often registries are refreshed.
	CheckHours int `json:"check_hours,omitempty"`
	// Policy is a new install's update policy; Channel its channel ("" its
	// app's most stable).
	Policy  string `json:"policy,omitempty"`
	Channel string `json:"channel,omitempty"`
	// Install is "signed" (a valid publisher signature is enough) or
	// "approved" (also a registry's approval).
	Install string `json:"install,omitempty"`
	// Yanked is "allow-explicit" or "refuse".
	Yanked string `json:"yanked,omitempty"`
	// KeyChange is "ask" or "refuse".
	KeyChange string `json:"key_change,omitempty"`
	// Vouched is "fallback" (the keys a registry vouches for are used when
	// a publisher's proof location cannot be read) or "off" (never: a
	// brand's or a fleet's policy may say so; the owner, M2).
	Vouched     string `json:"vouched,omitempty"`
	HTTPMirrors bool   `json:"http_mirrors,omitempty"`
	Downloads   int    `json:"downloads,omitempty"`
	// CacheMB is the cache's cap, in MB (powers of 1000, the owner, M2).
	CacheMB int64 `json:"cache_mb,omitempty"`
	// MaxUnpackedMB caps any one archive's unpacked size, in MB.
	MaxUnpackedMB int64 `json:"max_unpacked_mb,omitempty"`
	// ApprovalKeys are approval keys trusted beyond each registry's own.
	ApprovalKeys []string `json:"approval_keys,omitempty"`
}

// The job phases (spec 4.2).
const (
	PhaseQueued    = "queued"
	PhaseResolve   = "resolve"
	PhaseDownload  = "download"
	PhaseVerify    = "verify"
	PhaseUnpack    = "unpack"
	PhaseLink      = "link"
	PhaseDone      = "done"
	PhaseFailed    = "failed"
	PhaseCancelled = "cancelled"
)

// Job is an install, update or remove.
type Job struct {
	ID      string `json:"id"`
	App     string `json:"app"`
	Version string `json:"version,omitempty"`
	// Kind: "install", "update", "remove".
	Kind  string `json:"kind"`
	Phase string `json:"phase"`
	Done  int64  `json:"done,omitempty"`
	Total int64  `json:"total,omitempty"`
	Error string `json:"error,omitempty"`
	// Refused says the error is a refusal by policy or trust.
	Refused bool `json:"refused,omitempty"`
	// Nothing says there was nothing to do (already installed).
	Nothing bool `json:"nothing,omitempty"`
	// Notes are what the job wants the user told (a key pinned at first
	// install, a hold set).
	Notes   []string `json:"notes,omitempty"`
	Started string   `json:"started,omitempty"`
	Ended   string   `json:"ended,omitempty"`
}

// Over is whether the job has ended.
func (thisRef Job) Over() bool {
	return thisRef.Phase == PhaseDone || thisRef.Phase == PhaseFailed || thisRef.Phase == PhaseCancelled
}

// Publisher is a publisher's pinned keys.
type Publisher struct {
	ID     string `json:"id"`
	Keys   []Key  `json:"keys"`
	Pinned string `json:"pinned,omitempty"`
	// Vouched is the registry that vouched for the keys pinned first,
	// when the proof location could not be read.
	Vouched string `json:"vouched,omitempty"`
	// Changed is a key the proof location shows that no signed rotation
	// reaches: updates stop until it is accepted.
	Changed *Key `json:"changed,omitempty"`
	// Proof is the publisher's proof location (spec 3.1), the URL its ID
	// names; Checked is when it was last read, ProofError why it could not
	// be read the last time it was tried ("" when it was read).
	Proof      string `json:"proof,omitempty"`
	Checked    string `json:"checked,omitempty"`
	ProofError string `json:"proof_error,omitempty"`
	// VouchedChecked is when the registry that vouched (Vouched) checked
	// the keys at the proof location, as its index says.
	VouchedChecked string `json:"vouched_checked,omitempty"`
	// KeyMissing: the proof location, last read, lists none of the pinned
	// keys.
	KeyMissing bool `json:"key_missing,omitempty"`
	// Level is how widely the publisher is proven (spec 3.2a): "green"
	// (its proof location), "gold" (two places of different owners),
	// "platinum" (three or more); "" while its proof location does not
	// prove its pinned keys. Proven is how many owners' places count. A
	// level never blocks an install.
	Level  string `json:"level,omitempty"`
	Proven int    `json:"proven,omitempty"`
	// Places are the further places its proof file lists, as last
	// checked, in its order.
	Places []Place `json:"places,omitempty"`
}

// Place is a further place that serves the publisher's proof file
// (spec 3.2a): a domain or a forge account.
type Place struct {
	// Place is the domain or the forge account: "example.org",
	// "github.com/ana"; URL is where its proof file is read.
	Place string `json:"place"`
	URL   string `json:"url"`
	// State is "proven" (counted), "same owner" (proven, but its owner is
	// SameAs's: counted once), "failed" (Problem says why: missing,
	// unreachable, another key) or "not checked" (not read yet).
	State   string `json:"state"`
	SameAs  string `json:"same_as,omitempty"`
	Problem string `json:"problem,omitempty"`
	// Checked is when it was last read and proven.
	Checked string `json:"checked,omitempty"`
}

// Key is a publisher key.
type Key struct {
	ID      string `json:"id"`
	Public  string `json:"public"`
	Retired string `json:"retired,omitempty"`
	Revoked string `json:"revoked,omitempty"`
}

// AcceptRequest accepts a publisher key.
type AcceptRequest struct {
	Publisher string `json:"publisher"`
	Key       string `json:"key"`
}

// Pin is an app's version pinned in a folder.
type Pin struct {
	Dir     string `json:"dir"`
	App     string `json:"app"`
	Version string `json:"version"`
	// Installed is whether that version is installed.
	Installed bool `json:"installed"`
}

// PinRequest pins a version in a folder.
type PinRequest struct {
	Dir     string `json:"dir"`
	App     string `json:"app"`
	Version string `json:"version"`
}

// UnpinRequest takes a pin out of a folder.
type UnpinRequest struct {
	Dir string `json:"dir"`
	App string `json:"app"`
}

// Storage is what appkatalog keeps on disk.
type Storage struct {
	Apps  int64 `json:"apps"`
	Cache int64 `json:"cache"`
	// Old is the share of Apps the versions not active take.
	Old int64 `json:"old"`
}

// Doctor is the daemon's checks.
type Doctor struct {
	Root   string        `json:"root"`
	Checks []DoctorCheck `json:"checks"`
}

// DoctorCheck is one check.
type DoctorCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Text string `json:"text"`
}
