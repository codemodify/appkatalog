# appkatalog: the owner's decisions

2026-11-17
- Scope: a general, cross-platform, white-label app market (not only the suite/distro catalogue).
- Registry format: designed from scratch; keep agoratool's good ideas (agoratool was inspired by the JetBrains Toolbox).
- App files: hosted by the publisher or by the registry, either; checksums and signatures make both safe.
- Trust ("approved"): all three layers. Checksums always; publisher signatures; optional curator approval signatures with a review queue on the registry server. Each user or company (brand) sets which keys it trusts.
- Built entirely on goframework, in the suite's shape (daemon + GUI + TUI + WUI, plus CLI, packager, registry server).
- Features kept: version swapping (versions side by side, switch instantly); per-folder version pins (a small file in a folder picks the version the shim runs there); central server mode (a company server pushes/allows installs to many machines); tray icon. Dropped: the Toolbox-style projects launcher.
- Install scope: both; per-user by default (no admin rights), system-wide when run with admin rights.
- Default registry: appkatalog.net, run and curated by the owner; brands can replace it.
- Branding: build-time plus signed config; a brand's build bakes in name, logo, default registry and trusted keys; users can't silently swap registries (enforced by trust keys).
- Layout: one repository, suite names: appkatalogd (daemon), appkatalog (CLI), appkatalog-gui, appkatalog-tui, appkatalog-wui, appkatalog-packager, appkatalog-registry.
- Installing appkatalog itself: signed per-OS downloads on appkatalog.com (checksums + signature, HTTPS, never curl -k); OS packages (deb/rpm/pkg, MSI, macOS .pkg, the future distro's package); self-update through its own registry.
- Old agoratool repo: commit the June work (without binaries, test payloads or tokens), then freeze it.
- Programs (2026-11-17): appkatalogd, appkatalog (CLI), appkatalog-gui, appkatalog-tui, appkatalog-wui, appkatalog-packager (incl. a brand command), appkatalog-registry, appkatalog-shim. **appkatalog-gui is built on goframework.io/desktop-web** (the page in a desktop window, tray included), not desktop-ui.
- Registry (2026-11-17): clients and daemons only ever read static files (a small signed index.json listing each app's latest version and manifest hash, plus one manifest per app), from any host: web server, CDN, S3, file share. A company hosting its own registry needs no server: it maintains the files with appkatalog-packager's offline registry commands (add, approve, build/sign, check). appkatalog-registry is the store operator's service (appkatalog.net): developer accounts and scoped tokens, publish/upload API, optional file hosting, curators' review queue (approval adds the store's signature); it writes the same static files.

## Manifest (2026-11-17)
- App identity: publisher/name ("codemodify/commander"), unique per publisher account.
- Commands: each version lists its commands (name, path per platform) that get a shim on PATH, and which get a desktop menu entry (title, icon); one is the main one.
- Versions: any string the publisher uses; order from a release sequence the manifest keeps (never text sorting); release channels (stable, beta, nightly...) users subscribe to.
- Packages: portable archives only (tar.xz, zip), unpacked into appkatalog's own folders; native installers out of scope.
- Kept from agoratool: app-level vs version-level fields; one archive per os/arch (Go's names); authoring URL templates ({app} {version} {os} {arch}) stripped at publish; vendor/publisher name and URL; strict slugs.
- Media: icon and each screenshot listed as its own file with URL, size and checksum (PNG/JPEG/WebP; SVG only rasterised, never served raw); clients fetch only what they show.
- Languages: every text field (title, summary, description, release notes) is a map by language code with an English fallback.
- Dependencies: none; every package is fully self-contained.
- Each version carries: release notes (markdown, per language), mirror URLs per file (tried in order; the checksum makes any mirror safe), minimum OS version per platform, declared permissions (network, files, camera...; shown to the user, informational until sandboxing).

## Keys and trust (2026-11-17)
- Ed25519 (standard library). A publisher signs a release record (version + checksum of every file, platform, screenshot): one signature per release.
- Registry signs the index with a timestamp and an expiry; the expiry is set per registry (declared in the index; default 7 days); clients refuse an expired index (installed apps keep running).
- Key rotation (new key signed by the old) and revocation (listed in the signed index).
- Publisher identity = proof location, like Go module paths: `codemodify.net/commander` -> key at https://codemodify.net/.well-known/appkatalog.json or a DNS TXT record on the domain; `github.com/codemodify/commander` -> appkatalog.json in the repository github.com/codemodify/appkatalog (same rule for GitLab, Codeberg...). The UI may show a short form. The client pins the key at first install and warns loudly on a change without a proper rotation.
- Private keys: the publisher's own business. The packager takes the key the developer provides (a key file or path given to it) and signs; appkatalog doesn't store or manage where it lives.
- Default policy for the appkatalog.net edition: any validly signed version installs; curator approval is shown as a badge. (Brands may set stricter policies.)

## Daemon and API (2026-11-17)
- Transport: goframework's app service (local socket / named pipe + user-only token file); the WUI program serves the page and talks to the daemon over it. No token in pages, no open port by default.
- Apps run directly through their shim, never as the daemon's children.
- Jobs and live progress events (resolve, download, verify, unpack, link, done), kept from agoratool.
- Updates: per app, notify (default) or auto-update, or hold at a version.
- System-wide installs: administrators only; every user sees and runs them.
- Remote management: opt-in remote access; a daemon can expose an authenticated, TLS-protected API to be managed from another machine; off by default.
- Old versions: kept until the user removes them (no automatic cleanup).

## Install pipeline (2026-11-17)
- Steps: resolve (manifest, channel, os/arch, policy) -> download (mirrors in order, resume, hash while downloading) -> verify (every checksum, the publisher's signature on the release record, the brand policy; nothing unpacked before) -> unpack into staging safely (no absolute or .. paths, links confined, size and file-count limits) -> atomic move to apps/<publisher>/<name>/<version>/ -> shims + desktop entries -> switch current, record state. Any failure removes staging and leaves the previous state intact. Registry-supplied names/paths always validated against strict rules.
- Shim: one tiny appkatalog-shim program, copied/hard-linked under each command's name, reads its own name, resolves the folder pin or current version, starts the app directly (all OSes, Windows included).
- Folders: one folder in the home, the same on every OS: ~/.appkatalog (apps, cache, state, bin with the shims; bin added to PATH by appkatalog's own setup). System-wide installs in the OS's system location (decided later). Superseded 2026-11-26 for the state and the cache (the suite's one layout, below).
- Desktop integration, all declared in the manifest and done by appkatalog: menu entries and icons (.desktop / Start menu / macOS Applications), file associations, URL handlers, autostart (asked first).
- No install/uninstall scripts: declarative only; no publisher code runs at install time.
- App data: the manifest may declare the app's data folders; on remove, appkatalog offers "also delete its data" (off by default) with its size.

## UIs (2026-11-18, in progress)
- GUI and WUI share one web page; the GUI is that page in a desktop-web window, plus tray, notifications and native dialogs.
- Tray: update badge + menu (open, update all, quit); desktop notifications (updates available/installed, failures); start minimised at login (asked first).
- Registries: one merged catalogue, each app showing which registry lists it, a filter per registry; check against how agoratool's UI does it.
- Navigation (2026-11-18): agoratool's layout, with its glitches fixed: one page with the app list (app details and Settings as agoratool opens them); no Discover/Library/Updates sections; an "installed only" toggle filters the list. From Toolbox: the download size shown before installing. Glitches to fix: unlabelled icons (text labels/tooltips), red crosses for 'not installed', a progress bar that never moves and no feedback on the install button, page reload after every action, unlinked projects page (projects dropped anyway), registries shown only as URLs, silently hidden name clashes (publisher/name identity fixes it), installed apps hidden when their registry is off.
- Rows, progress and updates (2026-11-18): agoratool's row kept: "☁ registry latest → 🖥 installed" version pair; "not installed" as plain text (no ×·×·×); red installed version = update available, with a labelled Update button; live progress (named phases, Cancel) both in the row and in the details window; no page reloads. Update count on the "installed only" toggle, an Update all button in the title bar while updates wait, the tray badge.
- UI details: agoratool's details window (Overview, Versions) and Settings kept, fixed: a title and icon in the details window, screenshots as a strip, not stacked full width.
- Rows (2026-11-22): the title alone on the first line (no summary), no registry anywhere on the row (the details show it); GUI, WUI and TUI.
- Rows, Settings, details (2026-11-22, round 3): rows are title / install line / versions (no ID line); not installed shows agoratool's three red crosses; no "powered by" footer in Settings; the details have agoratool's header (icon, title, by publisher) without run or remove (run on the row, remove per version in Versions), Overview in panels, Versions as agoratool's table.
- Details (2026-11-22, round 4): no install line; every URL as text with a grey external-link button (the system's browser through the framework); the publisher as a status icon (check: proven by the proof location; warning: vouched, changed, revoked, not proven) and label/value lines (Proof with its result, Vouched by, Key short ID and pinned date), no prose; App "Title (id)"; LicenseRef-* licences as words, with the licence URL.
- Rows and the publisher (2026-11-22, round 5): a row's install and versions lines smaller (fainter in the TUI); the publisher's status always says why in a few technical words (proven, proof file missing (HTTP 404), proof host unreachable, proof not checked yet, key not in proof, key changed, key revoked); a proof never read is read again in the background when the details are opened; a licence without a URL links the SPDX list's page for a listed ID.
- Main window (2026-11-23, revised the same day): rows' secondary lines clearly smaller; line 1 the title and the action icons at the right, line 2 the install line and, right-aligned under the icons, the versions; the toolbar one line at every width: the registries combo and the search filling the rest; the installed filter an icon toggle (the pc icon) in the title bar after Refresh (Ctrl+I); the details' header without Install or Update; no sort (the sort and its key were withdrawn): the order is by name, a search's best match first (2026-12-03, the owner: no longer updates and installed first: an install, update or remove never moves a row).
- Narrow window (2026-11-23): the GUI opens at about 440x640 and keeps the size the person gives it (within 1366x768); rows never wrap (icon, the title cut before the versions, the install line cut with an ellipsis, full text in tooltips; below 360 px the primary action alone until hovered or selected); the toolbar one line at every width; a tray click toggles the window beside the tray (desktop-web's TrayToggleBeside, adopted 2026-11-23) and the window's size and place are remembered (RememberWindow), held to 320x400..1366x768 (desktop-web's MinWidth..MaxHeight, R398).
- Removing a version (2026-11-23): `appkatalog-packager registry remove <DIR> <app>@<v> [--force]` drops the release from the registry (its manifest entry, its hosted files, any yank or revocation record of it); the next `registry build` publishes it with a higher serial. A removed version is simply gone: not a yank, not a revocation; clients holding it keep it, shown from their own records, and are offered the newest seq left. The only release left in a channel goes only with `--force`.
- The details window (2026-11-23): in the GUI an OS window of its own ("<App>, App Katalog", about 720x640), modal to the main window, in its middle, its size remembered and held to 480x400..1366x768 (desktop-web R400); the WUI keeps its in-page modal dialog (720x640 or the room there is); the TUI its full-screen details.
- Settings (2026-11-22), GUI and WUI: agoratool's dialog (Settings and an x; groups with a title bar: UI with Theme and Corners, Registries with a + add row and a trash per entry, then appkatalog's own groups; Close and Save). Changes are staged, previewed live, kept by Save, put back by Close, the x or Escape. Theme: agoratool's four (Light, Light HC, Dark, Dark HC), Corners: Square or Rounded, both segmented pickers whose buttons preview what they pick, the colours and radii applied across every control. Default Light and Square; kept per browser. The TUI keeps Light and Dark, its Settings in the same groups.

## Packager (2026-11-18)
- Commands: init (starter appkatalog.json, platform list), build (archive each platform folder as .tar.xz/.zip, checksums, sizes, commands, desktop entries, media), sign (with the key the developer provides), publish (upload to a store's appkatalog-registry with a token, or write files for self-hosting), key new (optional key pair), registry add|approve|build|check (a company's own static registry), brand (a branded appkatalog edition: name, logo, default registry, trusted keys).
- Input: a folder per platform (dist/linux-amd64/, dist/windows-arm64/...), as agoratool.
- CI: one command that works in any CI, plus documented GitHub Actions and GitLab CI recipes.
- Metadata: appkatalog.json in the developer's repo (validated by the packager); per-version notes from a CHANGELOG or a notes file. Authoring URL templates ({app} {version} {os} {arch}) kept, stripped at publish.

## Registry service, appkatalog-registry (2026-11-18)
- Developer auth: the signature is the login. No developer accounts: an upload is accepted when signed by the key at the publisher's proof location; a new publisher's first publish waits for a curator's OK. Tokens only for the store's curators.
- Review: a web page served by the registry: the queue, a diff of manifest changes, the checks run, approve/reject with a reason; curators log in with their token/key.
- Takedown: yank (hidden from new installs; existing installs kept, shown as withdrawn), revoke with warning (a version or publisher key marked dangerous; clients warn and offer removal), remove publisher (dropped from the index with all their apps).
- Files: the store never hosts them, not later either (the owner, 2026-11-19, supersedes "hosting later"): publishers give URLs already hosted elsewhere (S3, GitHub releases, a web server), downloadable over https; the store's own output is its signed registry files.

## Companies and brands (2026-11-18)
- Central server mode is a separate program, **appkatalog-fleet** (the program list grows to: appkatalogd, appkatalog, appkatalog-gui, -tui, -wui, -packager, -registry, -fleet, -shim). A company's fleet server tells machines (their daemons in client mode): allowed apps/publishers, required apps (installed and kept updated), pinned versions; machines report back what's installed and failures.
- System-wide installs: OS standard places: /opt/appkatalog (Linux/BSD), /Library/appkatalog (macOS), %ProgramFiles%\appkatalog (Windows); shims in /usr/local/bin or on the Windows PATH.
- A brand (appkatalog-packager brand) may change: name, logo, colours, About text; default registries and trusted keys, and whether users may add others; the install policy; and may remove the "powered by" credit.

## Spec open questions, the owner's answers (2026-11-18)
1. App ID: always show full IDs (codemodify.net/commander, github.com/codemodify/commander); no short form in the UI.
2. appkatalog's own publisher ID: appkatalog.net/appkatalog. (Superseded 2026-11-29: codemodify.net/appkatalog, below.)
3. The developer's authoring file is appkatalog-app.json; the publisher's proof file stays appkatalog.json.
4. DNS TXT proofs dropped (supersedes the earlier "also DNS TXT"): only the HTTPS .well-known file and the code-host repository.
5. The publisher signs every field of a version except its download URLs (commands, desktop entries, permissions, data folders, min OS, channels, release order), plus a signed app record (texts).
6. A publisher key change without a proper rotation blocks that app's updates until the user accepts (Accept in the details window); brands may forbid accepting.
7. Registry keys: an offline root key signs separate online keys (index, approvals) on the store server.
8. ~/.appkatalog for every edition, brands included (one machine, one set of apps); brand names only in the UI.
9. Folder pins: '.appkatalog-pins', one '<app> <version>' per line; a pinned version not installed makes the shim fail with the install command (never downloads by itself).
10. Brands keep the appkatalog* program names; the brand changes only what people see.
11. GUI <-> daemon: a loopback server now (the WUI's code), desktop-web's bridge (R309) later. (Built 2026-11-19: the relay; the page's files from desktop-web's embedded fs.FS when it lands, so no loopback port.)
12. GUI chrome (2026-11-18): desktop-web's model, like the original appkit-desktop-web: the page draws its own title bar (frameless). Fat (CEF) does it today; thin frameless is framework row R315. Linux thin uses WebKitGTK in its own window. Renderer choice for appkatalog-gui still to pick (thin or fat).
13. Storage: keep agoratool's footer (apps and cache size, Clear cache) — an owner-approved exception to the suite's no-status-bar rule.
14. TUI screenshots: terminal pictures where the terminal can show them (half blocks elsewhere).
15. Fleet enrolment: the system daemon only (an admin enrols the machine).
16. Remote management: CLI and TUI --daemon first; a "Connect to..." entry in the GUI's Settings later.
17. CLI alias: "appk" as a second name for the CLI.
19. Yanked versions: installable only explicitly, CLI only (install x@v --allow-yanked).
20. Defaults OK: index expiry 7 days; refresh every 6 h; 3 parallel downloads; 2 GiB cache cap; 16 GiB unpacked cap per package; WUI port 50140; a channel includes the more stable ones.
18. Code signing of appkatalog's own Windows/macOS downloads: decide later.
21. Keys approved: Ctrl+F search; Escape clear/close; Up/Down, PgUp/PgDn, Home/End move; Enter details; Ctrl+Enter the row's main action; Ctrl+I installed only; Ctrl+Shift+U update all; F5 refresh; Ctrl+, Settings; Delete remove (asks); Ctrl+. cancel the row's job; Left/Right tabs or pictures in details; Alt+X quits the TUI (no Ctrl+Q).

## After M1 (owner, 2026-11-18)
- The signed index carries each publisher's public keys (not only key IDs), so air-gapped registries work without the proof file (the registry vouches); manual pinning (trust accept) stays as an extra.
- R305's Windows registry key Software\goframework.io\pathenv (who added each PATH entry): approved.
- appkatalog-gui uses desktop-web **fat** (CEF), the page drawing its own title bar (the page-titlebar flag).
- The packager's 24 provisional choices (handover.md) accepted; revisit if one bites.

## M2 (owner, 2026-11-18)
- Vouched keys: used only when the publisher's proof location can't be reached; a brand or fleet policy can switch vouching off.
- Open button only for apps with a menu entry (command-line apps get none).
- First-install questions (file types, URL handlers, autostart): build now: the daemon declares what an app would ask; the UIs show one dialog at first install.
- Sizes: powers of 1000 (KB, MB, GB) everywhere, CLI included.
- WUI sign-in on by default.
- GUI notifications as built (new updates, update installed, failed job, key change, version marked dangerous; not installs the user started).

## M3, M4, M5 and the OS packages (owner, 2026-11-19)
Store (M3):
1. Curators sign in with tokens only, for now.
2. Files' URLs: https only; every mirror is checked at every upload (as built).
3. `proofs` (proof files the operator gives for air-gapped publishers) kept.
4. `review_listen` (a loopback address without TLS for curators through a tunnel) kept.
5. A removed publisher's next upload waits for a curator (as built).
6. A curator may accept a publisher's new key after a lost key (no signed rotation): the curator checks the proof location; the action is logged; users see the key change as usual.
7. Rate limits per address and per publisher.
8. The store never hosts files, now or later (see "Registry service").

Fleet (M4):
1. The groups' `registries` are enforced: machines in a group see only that group's registries; `sources[]` say where those registries are.
2. Enrolment pins the fleet's certificate on trust of the one-time code (as built).
3. Users see system-wide apps in their list, read-only ("installed for everyone"); only administrators change them.
4. The policy's `updates.window` is enforced for automatic updates; manual updates work at any time.
5. Denied apps: system copies removed; a user's copy blocked, not removed (as built).
6. Remote clients cannot enrol, leave or change remote access (as built).
7. System-wide installs get desktop entries (system-desktop-entries, System scope).

Brands and self-update (M5):
1. The brand's policy is a floor; approval keys only as whole keys (as built).
2. A brand's `config_url` may be file:// (as built).
3. `brand build` builds the GUI by default; `--no-gui` skips it.
4. The VM gate runs a branded edition.
5. Self-update automatic unless held (by the person or the fleet).
6. Only an edition's own app may take the names appk and appkatalog* (never appkatalog-shim).
7. A branded edition updates itself only when its brand.json names `self_app`.
8. The system's copy and the users' copies are separate (each hands off to its own).

OS packages:
- Maintainer `appkatalog <packages@appkatalog.com>` (the owner sets up the mailbox).
- Prerelease versions allowed, mapped to each format's ordering (deb and rpm `~`, FreeBSD's own) so upgrades sort right.
- Library dependencies declared per distribution family: WebKitGTK for the thin GUI, CEF's system libraries for the fat one.
- chrome-sandbox stays 0755: user namespaces.
- A disabled system unit for `appkatalogd --system` ships; the user unit stays opt-in.
- A brand's packages have their own package name, folders and menu title: editions install side by side.
- The GUI's runtime is named explicitly (`--runtime`); unknown files in the programs folder are an error.
- The packager's size is acceptable.

Framework (for appkatalog): the module names system-desktop-entries and codecs-image-icns kept; desktop-web serves an embedded fs.FS at the app's own origin, so the GUI needs no loopback port (appkatalog adopts it when it lands).

- 2026-11-24 (R401): the details window is frameless with the page's title bar, like the main window (the owner: a child window uses its parent's windowing). Both windows' title bars dim when inactive, by desktop-web's data-desktop-web-active (the main one too, so the two look alike).
- 2026-11-25 (the owner): the details' title is "App Katalog - <app> - <publisher>" everywhere (window, title bar, WUI dialog, TUI); no header under it; screenshots at their natural size (only made smaller to fit; no scale in the format, so an image pixel is a CSS pixel), stacked at the left, a click does nothing; an empty status bar at the bottom of the details. VM gates run offline from now on.
- 2026-11-25 (the owner): the details' screenshots centred on a black block. The frameless border's right/bottom loss at fractional scales is desktop-web's (fat-native's frame insets), fixed there, not in the page.
- 2026-11-25 (the owner): the details' screenshots on the page's own background with a soft drop shadow each (F-Droid's look), stronger in the dark themes, rounded with the Rounded corners; the black block is gone. The TUI keeps its screenshots as they are.
- 2026-11-25 (the owner): the row's icons run, info, copy, install/update, left to right.

## Packaging and distributing appkatalog itself (the owner, 2026-11-25 and 2026-11-26)
- Two scenarios: a first install, from an OS package or from an install script that installs that OS package; and an installed edition updating itself automatically from its own app (appkatalog.net/appkatalog, a brand's self_app) unless held. Spec 1.1a.
- The downloads (the owner, 2026-11-26): `appkatalog-<os>-<arch>.<ext>`, the latest version always at that fixed name (a plain copy, so any static host serves it), its dated copy `appkatalog-<version>-<os>-<arch>.<ext>` beside it: `.msi` (Windows, per user), `.pkg` (macOS, FreeBSD), `.deb`, `.rpm`, `.pkg.tar.zst` (Arch: goframework's packaging-pacman, R403, adopted 2026-11-26); `macos`, not darwin, in the names; the scripts `appkatalog.sh` and `appkatalog.ps1`; the default site https://appkatalog.net (not appkatalog.com).
- The scripts install the matching OS package (the owner, 2026-11-26): Linux by the distribution's family (/etc/os-release): .deb through apt or dpkg, .rpm through dnf or rpm, .pkg.tar.zst through pacman (`pacman -U`); FreeBSD's .pkg through pkg; macOS `sudo installer -pkg`; sudo when not root, said; Windows the per-user MSI through msiexec (no admin). Then `appkatalog setup` as the user, and for appkatalog's own edition its registry added with the root key and publisher key pinned. OpenBSD and NetBSD have no package: the script says so and stops. The SHA-256 always checked, the Ed25519 signature with openssl when it can (said when only the SHA-256 could be; Windows PowerShell has no Ed25519).
- Brands (the owner, 2026-11-26): a brand's files carry the brand's name (its ID: `examplestore-windows-amd64.msi`, `examplestore.sh`); the company builds them with the packager (scripts/self-release.sh --brand DIR --base-url URL) and uploads them; its registry is locked, users can't add others.
- scripts/self-release.sh builds a staging folder (downloads/, registry/, the proof file), never a release: no tag, upload or push; the owner decides releases. Throwaway keys until the owner makes the real ones.
- Versions dated (YYYY.MM.DD[.N]); the self-update's comparison takes them; an MSI holds them as YYYY-2000.MM.DD*1000+N.
- A refresh asked for (CLI, UIs) applies the updates it brings as the refresh loop does (the apps on auto, appkatalog itself): spec 4.3's "each refresh".
- Every platform has the GUI (an app's command is on every platform or none): Linux fat with CEF where its runtime is built (linux/amd64), else thin (WebKitGTK).
- On Windows, setup puts the per-user MSI's own bin on the user's Path too (appkatalog and appk by name); elsewhere the package's programs are in a folder already on PATH.
- The signature is what protects an install (2026-11-26): the SHA-256 comes from the same server. appkatalog.ps1 checks Ed25519 itself in PowerShell (RFC 8032, BigInteger and .NET's SHA-512), always; appkatalog.sh checks it with openssl after checking openssl on RFC 8032's test 1, and refuses where openssl can't (LibreSSL as macOS ships it, OpenSSL before 1.1.1) unless APPKATALOG_ALLOW_UNVERIFIED=1 asks for an install checked by the SHA-256 alone.
- macOS's install script (the owner, 2026-11-26): Homebrew's OpenSSL checks the Ed25519 signature when present; otherwise HTTPS plus macOS's own pkg signature check (pkgutil --check-signature: valid, and the release's Developer ID team when it names one); it refuses only when both are unavailable or fail; APPKATALOG_ALLOW_UNVERIFIED stays the override.

## The suite's one layout (the owner, 2026-11-26)
- ~/.appkatalog keeps only what must stay at a stable path: bin/ (on PATH), apps/ (the paths shims, desktop entries and launches name), shims/ (the commands' owners: the stdlib-only shim finds them beside its bin/) and staging/ (beside apps/, so an unpacked version is renamed into it on one file system).
- The state (installed, registries, trust, pins, settings, the remote's certificate and key, fleet, brand config) in ~/.data/appkatalog/state; the cache in ~/.data/appkatalog/cache; config files stay in ~/.config/appkatalog; the GUI's desktop-web folder (profile, window state) in ~/.data/appkatalog-gui (desktop-web's Config.DataFolder: no framework gap), a brand's ~/.data/appkatalog-gui-<brand id>.
- --system: the same split under SystemPlaces' data and cache folders (/var/lib/appkatalog, /var/cache/appkatalog on Linux; the OS's own elsewhere); bin, apps, shims and staging stay in the system root.
- The daemon moves the old folders once at its start (move only when the target doesn't exist, never overwrite, permissions kept, one log line); the GUI moves its own. The shim reads state/shims too until then.

## Run, the UI roles and system libraries (the owner, 2026-11-26)
- Run shows a menu of the app's UIs, in this order and these words: Desktop (gui), Terminal (tui), Web (wui) (the owner, 2026-12-03; were Window, Terminal, Browser); one UI runs directly; none runs the main command. The same in the GUI, the WUI and the TUI; Ctrl+Enter opens it. The daemon and CLIs are never offered.
- The manifest says which commands are UIs: `commands[].ui` = gui | tui | wui (at most one each), in the source file, the release record, the spec and the packager's checks. gui: started as it is; tui: in a terminal window through goframework's system-open Terminal (Linux/BSDs xdg-terminal-exec, $TERMINAL, the desktop's; macOS Terminal.app or the one set; Windows wt.exe, else conhost: no framework row needed); wui: `<command> open`.
- The suite's WUI standard: `<wui> open` starts the WUI's server detached when nothing answers at its listen address, then opens a new signed launch link in the browser (a 0600 page in the runtime folder); exit 0 once asked, else its reason on stderr. `link` prints the link. Every suite WUI has `open` and `link` today; the "start when nothing answers" part is appkatalog-wui's now and the other WUIs adopt it.
- `system_libraries` per OS or platform: `{name, file, packages: {apt|dnf|pacman|apk|zypper|pkg|pkg_add|pkgin|brew|winget|choco: name}}`. Before an install appkatalog looks for each file in the system's library folders; a missing one refuses the install with the exact command for this system's manager and Retry; the details window shows the same with Copy and Retry. appkatalog never runs it or sudo.

## Proof levels: a publisher proven in several places (the owner, 2026-11-29)
- The proof file at the publisher ID's location lists further places in an optional `also[]`: domains (`.well-known/appkatalog.json`) or forge accounts (github.com/<user>, gitlab.com/<user>, codeberg.org/<user>). A place counts only when it serves a valid proof naming the same publisher ID and the same key. Owners count once (subdomains of one registrable domain, each forge account); the main location is 1. Levels: 1 green, 2 gold, 3 or more platinum. A failing place lowers the level and is named in the trust details. Levels never block an install.
- A forge account's proof file moves from the repository `<user>/appkatalog` to `<user>/wellknown`, file `appkatalog.json`, on every forge (nothing released, no compatibility).
- The places are fetched in the background with the proof location's limits, cached with the pin in trust.json, and read again with the proof location (a day after its last try, when the details are asked for); the details never wait.
- Choices made in building it (2026-11-29, for the owner's review): the field is `also` (the packager's `--also`); the same file is published at every place (its `publisher` is the proof location's ID); "the same key" is every current key of the proof location's file; a domain's owner is its last two labels until goframework's public suffix list (R419), which counts too few, never too many; a forge's pages domain (<user>.github.io, .gitlab.io, .codeberg.page) is that account; a GitLab group path counts by its top group; at most 16 places; the badge only when the publisher is proven (no level otherwise); `appkatalog-packager key proof FILE --also/--drop` edits the list later.
- The owner's answers (2026-11-29): (1) one role per place, as built: a place serves one publisher's file. The owner's own setup is one publisher for codemodify.net with github.com/codemodify as its place, gold together. appkatalog.net is the directory of many publishers (corrected the same day: it is no publisher, below), each in its own namespace; a hosted publisher's listing on appkatalog.net is never a proof place for it: only places the publisher controls count (its domains and forge accounts). (2) Strict: a place lists every current key of the main proof file. (3) No badge unless the main proof is proven.

## appkatalog.net is not a publisher (the owner, 2026-11-29)
- appkatalog.net only hosts publishers' listings and is the discovery index and marketplace (the directory, spec 2.4). It has registry keys (root, index, approval) and no publisher key; it needs no proof file of its own (the directory's check reads the listed registry's domain, never appkatalog.net's).
- App Katalog itself is published by codemodify.net, like the suite apps: its app ID is codemodify.net/appkatalog; codemodify.net's one publisher key signs App Katalog's releases and downloads (.ed25519, purpose download) and the suite apps'. The install scripts pin codemodify.net's key. scripts/make-real-keys.sh makes codemodify.net's set (publisher key, proof file listing github.com/codemodify, its registry's keys) and appkatalog.net's (registry keys only); self-release.sh takes the registry's keys in --keys and the publisher's in --publisher-keys (default --keys).
- With no publisher key, appkatalog.net can be no one's proof place.
