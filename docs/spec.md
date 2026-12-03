# appkatalog: the design spec

Status: **draft for the owner's review**, 2026-11-18, revised the same day
with the owner's answers to its open questions (decisions.md, "Spec open
questions, the owner's answers"). Two stay open: 12 (the GUI's chrome,
pending a desktop-web embedding investigation) and 18 (code signing,
decided later). No code is written until the owner approves the spec.

Sources, in order of authority:
1. [decisions.md](decisions.md): every owner decision of 2026-11-17/18,
   including the answers to this spec's questions. This spec follows each
   one. [Section 13](#13-questions-for-the-owner-answered-and-open) keeps a
   short record of each question and its answer, and the two still open.
2. The suite rules (`../../CLAUDE.md`, `suite-handover.md`) and goframework's
   rules.
3. [agoratool-review.md](agoratool-review.md) (what agoratool did, its
   bugs, its rebuild map) and the UX comparison of agoratool and JetBrains
   Toolbox (2026-11-18, screenshots in the coordinator's scratchpad).

Everything this spec adds beyond decisions.md is marked **(filled in)**
where it first appears, so the owner can tell a decision from a proposal.
The examples in [registry-examples/](registry-examples/) are real JSON
with real Ed25519 signatures over the bytes section 3 defines, made with
throwaway keys that were never written down (the digests of the archives
and pictures are made up: those files don't exist).

Contents
1. [Overview and the programs](#1-overview-and-the-programs)
2. [Registry layout](#2-registry-layout-static-files)
3. [Identity and trust](#3-identity-and-trust)
4. [The daemon](#4-the-daemon-appkatalogd)
5. [Install, update, remove](#5-install-update-remove)
6. [The UIs](#6-the-uis)
7. [The CLI](#7-the-cli-appkatalog)
8. [The packager](#8-the-packager-appkatalog-packager)
9. [The store service](#9-the-store-service-appkatalog-registry)
10. [Fleet](#10-fleet-appkatalog-fleet)
11. [Framework use and gaps](#11-framework-use-and-gaps)
12. [Milestones](#12-milestones)
13. [Questions for the owner: answered and open](#13-questions-for-the-owner-answered-and-open)

---

## 1. Overview and the programs

appkatalog is a general, cross-platform, white-label app market: people
find, install, update and switch versions of apps listed in signed
registries; publishers package and sign their apps; stores and companies
run registries; companies run fleets. It replaces agoratool (frozen at
a29d0c3). One repository, `github.com/codemodify/appkatalog`, branch
`dev`, built entirely on goframework (standard library only).

```
 publisher                        registry (static files)              user's machine
 ---------                        -----------------------              --------------
 appkatalog-packager  --publish-> appkatalog-registry (store) --+
   init/build/sign                  or packager "registry"      |
   (own key)                        commands (company, offline) |
                                    writes: index.json,         |   appkatalogd (daemon, owns state)
 files on the publisher's           listing.json, apps/*.json --+-->  ^  ^  ^  ^          ^
 host or the registry's  ------------------------------------------>  |  |  |  |          |
                                                                     CLI GUI TUI WUI   appkatalog-fleet
                                                                     appkatalog-shim (runs apps; no daemon)
```

| program | job | in | out | goframework modules (section 11 has the detail) |
|---|---|---|---|---|
| **appkatalogd** | the daemon: owns all state, refreshes registries, runs jobs (install, update, remove, switch), desktop integration, update policy, notices for the UIs, remote access (opt-in), fleet client mode | registries (HTTPS or `file://`), the publishers' proof locations, files from mirrors; calls from the UIs and the CLI | `~/.appkatalog/` (or the system places), shims, desktop entries; events | app-as-service-w-plugins, app-spec (kit/clienthost, protocol, transport, transport/tls, transport/websocket), app-plugin, networking-http-client, vfs, vfs-source-disk, vfs-source-archive-tar, vfs-source-archive-zip, vfs-operations, vfs-statefile, codecs-compress-xz, flow, events, resilience, logging-config, config-json, codecs-text-markdown, graphics-svg, codecs-image-webp, system-service-all, system-info-all (OS version), xtend-strings |
| **appkatalog** (also `appk`) | the CLI: every action, scriptable (`--json`); `appk` is the same program under a second name (decision) | arguments; the daemon over its socket (or a remote daemon) | text or JSON; exit codes | cliflags, app-plugin/client (+ ensure, ensure/userservice), terminal-progress-line, terminal-colors |
| **appkatalog-gui** | the desktop window: the shared page in a desktop-web window, plus tray, notifications, native dialogs | the daemon | a window, a tray icon | desktop-web (thin), app-plugin/client, networking-http-server (the page's local server, see 6.1), networking-websocket, system-process-all (Open starts an app from the GUI, never the daemon), graphics-fonts/webfonts |
| **appkatalog-tui** | the terminal UI | the daemon | a terminal | terminal-ui, terminal-ui-widgets (list, table, markdown, dialog, owntheme), app-plugin/client |
| **appkatalog-wui** | serves the same page to a browser on the loopback, passes its WebSocket to the daemon | the daemon | a page at `http://127.0.0.1:<port>/` | networking-http-server (Page, Hosts, Origins, SecurityHeaders, Launch), networking-websocket, app-client-typescript (in the page) |
| **appkatalog-shim** | one tiny program, copied or hard-linked under each command's name; finds the version to run (folder pin or active) and runs it | its own name, the working folder, `~/.appkatalog` files | the app's process (exec on POSIX, a child it waits for on Windows) | **standard library only** (no goframework module: it must start in about a millisecond and stay under 2 MB) |
| **appkatalog-packager** | the publisher's and the company's tool: init, build, sign, publish, key new, registry add/approve/build/check, brand | `appkatalog-app.json`, `dist/<os>-<arch>/` folders, a key file | archives, a manifest, signed records, a static registry, a brand | cliflags, vfs-source-disk, vfs-source-archive-tar (writing, `tar.Xz`), vfs-source-archive-zip (writing), vfs-operations, codecs-compress-xz, graphics-svg (icons rasterised), codecs-image-webp, networking-http-client, networking-http-signatures, codecs-text-markdown (notes checked) |
| **appkatalog-registry** | the store operator's service (appkatalog.net): signed uploads, the curators' review queue and page, takedowns; writes the same static files | signed uploads; curators' decisions | static registry files (to disk or any vfs target) | app-as-service, networking-http-server, networking-acme, networking-http-signatures, networking-http-client, vfs-statefile, vfs-source-disk, vfs-source-remote-s3 (optional target), dsa-algorithms-diff (the review diff), codecs-text-markdown, logging-config |
| **appkatalog-fleet** | a company's control server: signed policy, enrolment, machines' reports | the admin's policy file, machines' connections | signed policy, reports | app-as-service, app-spec kit/clienthost (wss:// with TLS), networking-acme, vfs-statefile, cliflags |

Rules every program keeps:
- **The daemon owns state.** UIs and the CLI only draw what the daemon
  describes and ask it to act (suite shape). The packager, the store and
  the fleet server touch no user state.
- **Apps never run as the daemon's children** (decision): the shim
  starts them, in the user's own session and environment.
- **No publisher code runs at install time** (decision): declarative only.
- One build of each program per OS/arch, for the six suite systems
  (linux, freebsd, openbsd, netbsd, darwin, windows) on amd64 and arm64.
  appkatalog-gui needs a web engine: WebKitGTK on Linux and the BSDs,
  WebView2 on Windows, WKWebView on macOS (desktop-web thin).

### 1.1 Installing appkatalog itself (decision)
- Signed per-OS downloads on **appkatalog.com**: an archive per OS/arch,
  its SHA-256, and an Ed25519 signature by appkatalog's own publisher key,
  over HTTPS. The site shows the verify command
  (`appkatalog-packager verify <file>`; the signature is a release
  record, section 3.4). Never `curl -k`.
- OS packages: deb, rpm, FreeBSD pkg, MSI, macOS .pkg, and the future
  distribution's own package. They put the programs in the system place
  (section 4.1), install appkatalogd as a user service template, and add
  `~/.appkatalog/bin` to PATH for new sessions.
- **Self-update through its own registry**: appkatalog is an app in
  the appkatalog.net registry with the ID **`codemodify.net/appkatalog`**
  (the owner, 2026-11-29, replacing `appkatalog.net/appkatalog`: App
  Katalog is published by codemodify.net, like the suite apps, its proof
  file at `https://codemodify.net/.well-known/appkatalog.json`;
  appkatalog.net is not a publisher: it lists and hosts publishers'
  registries, the directory and marketplace, 2.4). The daemon
  updates it like any app, then restarts itself through the service
  manager. A branded
  edition updates from its brand's registry (section 8.5).
- First run (`appkatalog setup`, also run by the OS packages and the GUI's
  first start): creates `~/.appkatalog`, installs the user service
  (system-service-all, user scope), adds `~/.appkatalog/bin` to PATH
  (section 4.1), asks about autostart of the tray (asked, off until
  answered).

### 1.1a Packaging and distributing appkatalog itself (decision: the owner, 2026-11-25 and 2026-11-26)

Two scenarios, nothing else:

1. **A user's first install**, from the edition's downloads site
   (appkatalog's: **https://appkatalog.net/**; a brand's: its own, e.g.
   https://downloads.example.com/), one of two ways:
   - **a. An OS package**, at fixed names, the latest version always at
     `NAME-<os>-<arch>.<ext>` (a plain copy: any static host serves it),
     its dated copy `NAME-<version>-<os>-<arch>.<ext>` beside it; NAME is
     `appkatalog`, a brand's ID (`examplestore-windows-amd64.msi`); `macos`,
     not darwin, in the names:
     `NAME-windows-{amd64,arm64}.msi` (per user, as built),
     `NAME-macos-{amd64,arm64}.pkg` (as built; not checked without a Mac),
     `NAME-linux-{amd64,arm64}.deb` and `.rpm`,
     `NAME-linux-{amd64,arm64}.pkg.tar.zst` (Arch: goframework's
     packaging-pacman, R403; its dependencies under Arch's names: the thin
     GUI webkit2gtk-4.1, the fat GUI CEF's libraries, nss, at-spi2-core,
     alsa-lib and the rest),
     `NAME-freebsd-{amd64,arm64}.pkg`. deb, rpm and pkg install
     **system-wide** (`/usr/bin`, FreeBSD and macOS `/usr/local/bin`; a
     brand's beside appkatalog's, its programs in `/usr/lib/<brand>`, its CLI
     `/usr/bin/<brand>`): a package manager can't write into each user's
     home. After a self-update the user's newer copy lives in
     `~/.appkatalog/apps/<publisher>/<name>/<version>/`, and every program the
     package installed **hands off** to it at start (internal/selfupdate:
     the installed copy newer than the program running, the program becomes
     the copy's program of its name, the same arguments). The package is
     never changed by a self-update.
   - **b. An install script** that installs that package:
     `curl -fsSL https://appkatalog.net/appkatalog.sh | sh` (Linux, FreeBSD,
     macOS; POSIX sh, no bashisms) and
     `irm https://appkatalog.net/appkatalog.ps1 | iex` (Windows PowerShell
     5.1+); a brand's `NAME.sh` and `NAME.ps1` from its site. The script
     finds the system and processor (amd64, arm64) and, on Linux, the
     distribution's family from /etc/os-release (ID, then ID_LIKE):
     **.deb through apt** (else dpkg) for Debian, Ubuntu and their kin,
     **.rpm through dnf** (else rpm) for Fedora, RHEL, SUSE and theirs,
     **.pkg.tar.zst through pacman** (`pacman -U`) for Arch and its kin; **FreeBSD's .pkg through pkg**; **macOS `installer
     -pkg`**; these install for the whole system, so the script uses
     **sudo** when it is not root and says so; **Windows the per-user MSI
     through msiexec** (no administrator). **OpenBSD and NetBSD** have no
     package of their own: the script says so and stops. It downloads over
     HTTPS (curl, wget or FreeBSD's fetch; never without checking the
     certificate; http:// only to 127.0.0.1 or localhost, file:// for local
     folders), checks the package's **SHA-256 and its Ed25519 signature**
     against the publisher key written into the script, before anything is
     installed (the SHA-256 comes from the same server: integrity only; the
     pinned key is what proves the file is the publisher's). The Windows
     script checks the signature in PowerShell itself (RFC 8032 with
     System.Numerics.BigInteger and .NET's SHA-512: Windows PowerShell's
     .NET has no Ed25519; tested on RFC 8032's vectors), so a signature that
     is not the publisher's stops it on every Windows. The sh script checks
     it with openssl, which it first checks on RFC 8032's test 2: OpenSSL
     1.1.1 and later can (current Linux distributions, FreeBSD 12 and later
     in base); OpenSSL 1.1.0 and older, and LibreSSL's pkeyutl (macOS's
     /usr/bin/openssl) cannot. **macOS** (the owner, 2026-11-26): Homebrew's
     OpenSSL is used when present (its usual places first, whatever PATH
     says); without one, HTTPS and **macOS's own check of the package's
     signature**, `pkgutil --check-signature`: it must report a valid
     signature and, when the release names one (`self-release.sh
     --mac-team ID`, the script's MAC_TEAM), the expected Developer ID team;
     it refuses only when neither check is there or passes. Elsewhere, with
     no OpenSSL that can, it **refuses by default**, saying how to get one.
     `APPKATALOG_ALLOW_UNVERIFIED=1` stays the explicit override: an install
     checked by the SHA-256 alone (said). (No Ed25519 in pure
     sh: not worth its size and speed where a newer openssl is one install
     away.) Then, as the user, `NAME setup` (the user's service, PATH; on
     Windows the MSI's own `bin` on Path too) and, for appkatalog's own
     edition, its registry added with its root key pinned (a brand's
     edition has its registry baked in and locked: users can't add others),
     and the publisher's key pinned (`trust accept`). Any error stops it; a
     setup that fails after the package went in takes the package out again
     when it was not there before. Run again, it upgrades or repairs.
     Variables for tests and mirrors: `APPKATALOG_BASE` (the downloads site
     or folder: the files at its root, the registry at `registry/`),
     `APPKATALOG_REGISTRY`, `APPKATALOG_FORMAT` (deb, rpm or pacman),
     `APPKATALOG_ALLOW_UNVERIFIED` (above),
     `APPKATALOG_NO_DEPS` (pacman without its dependencies, `-dd`: a machine
     that has them another way, or an offline test),
     `APPKATALOG_NO_SERVICE`, `APPKATALOG_NO_PATH`.
2. **Already installed: the edition checks for its own updates
   automatically**: the self-update below from its own app
   (`codemodify.net/appkatalog`, a brand's `self_app`), automatic unless
   held, at every refresh (the loop's and, since 2026-11-25, one asked
   for: `appkatalog registry refresh`, the UIs' refresh).

**The download signature** (purpose `download`, section 3.4): each file
has `NAME.sha256` (`<hex>  <name>`, as sha256sum writes it) and
`NAME.ed25519` (not `.sig`: pacman reads a package's `.sig` as its OpenPGP
signature), the publisher key's Ed25519 signature in standard base64 over
`"appkatalog/download/v1\n"` and the canonical record
`{"name":NAME,"sha256":HEX,"size":BYTES}`, which a script rebuilds with
printf and checks with `openssl pkeyutl -verify -rawin`.
`appkatalog-packager download-sign` writes them, `download-verify` checks
them, `key pem` prints the public key as openssl reads it.

**The pipeline** (`scripts/self-release.sh --version V --keys DIR
[--brand DIR --base-url URL]`; the company builds a brand's with it and
uploads the result): it builds every program for the 12 platforms with
the version baked in (a brand's from `appkatalog-packager brand bake`'s
source: the brand baked in; the brand's own packager then, which allows its
self_app the names appkatalog and appk), the GUI on every platform (Linux
fat with CEF's runtime given by `--cef` for linux/amd64, its wrapper and
helper given RUNPATH `$ORIGIN`; linux/arm64 and Linux without --cef the
thin one: an app's command is on every platform or none; Windows and macOS
thin; the BSDs thin, WebKitGTK from the system), makes the edition's own
app's release with the packager (build, sign, verify), adds it to the
edition's registry (appkatalog.net's; a brand's: its signed config's first
registry, its root key checked against the keys'), `--from` an earlier
staging continuing it, and writes `OUT/<version>/`: `downloads/` (the
packages at their fixed and dated names; the scripts with the version,
URLs and keys written in; each with .sha256 and .ed25519), `registry/`
(BASE/registry/: the self-update's archives, at their versioned names),
`well-known/appkatalog.json` (the publisher's proof file: codemodify.net's
for appkatalog's own edition), README.txt. **It is not a
release**: no tag, no upload, no push; the owner decides releases and puts
the folder online. Keys: `--keys` the registry's (root, index, approval),
`--publisher-keys` the publisher's (publisher key and proof file; default
`--keys`): for appkatalog's own edition scripts/make-real-keys.sh's
appkatalog.net/ and codemodify.net/ folders (the owner, 2026-11-29);
throwaway ones (`--new-keys`) until the owner makes the real ones
(README.txt has the commands; no secret is ever printed).

**Versions**: the owner's dated form, YYYY.MM.DD and YYYY.MM.DD.N, as
for the suite. The self-update's comparison (selfupdate.Newer) took
n.n.n only: it now takes up to four numbers (a missing one 0). An MSI's
ProductVersion holds at most 255.255.65535: a dated version goes in as
YYYY-2000.MM.DD*1000+N (2026.11.25.1 is 26.11.25001), in the same order.

### 1.1b App Katalog's own GUI and the shared CEF (decision: the owner, 2026-11-30)

The Linux GUI is desktop-web fat (CEF) and **ships without CEF**: CEF is
the runtime `codemodify.net/cef` in codemodify.net's registry (2.5),
installed once per user into `~/.appkatalog/apps/codemodify.net/cef/<version>/`
and shown at `~/.local/lib/desktop-web/cef/<API>`, where every fat app finds
it (goframework desktop-web, "A shared CEF"). The OS packages hold App
Katalog's programs only (the .deb 189 MB with CEF before, a few MB now);
they still depend on the system libraries CEF needs (nss, at-spi, cups,
gbm...: read from the runtime's files at packaging, `os-package
--shared-runtime`), so the runtime runs once fetched.

**The bootstrap** (a fresh machine gets a working GUI, nothing by hand):
the daemon knows what its GUI needs (`main.GUIRuntime`, baked in by
self-release.sh where the GUI is fat) and installs it, marked for App
Katalog, as soon as a registry lists it (its default registry, the
directory, is followed at its first start). Three doors lead there, so
whichever a person uses works:
- `appkatalog setup` (the install scripts run it: `curl | sh`, `irm |
  iex`) asks the daemon (`EnsureEdition`) and follows the install with its
  progress line before it ends: the GUI starts at once afterwards;
- the GUI's own start without CEF (an OS package installed by root, then
  App Katalog from the menu: setup has not run) asks the daemon the same,
  says so on its standard error ("getting its web engine (CEF), once for
  every app needing it"), waits, and opens its window then;
- the daemon itself, after each refresh, in the background.

Why not an OS package of CEF the App Katalog package depends on: a
`.deb` installed by `dpkg -i` or `apt install ./file.deb` cannot fetch a
dependency from a site that is no package repository, so a person who
downloaded the one package would have a broken GUI; and two installers
(the system's and App Katalog's) would each think they own CEF, with no
one counting the apps that need it. Through App Katalog it is one copy,
updated and removed like any app, counted by the apps needing it, removed
with the last (App Katalog's own uninstall included). Several people on one
machine each get their own copy (per-user installs); the system daemon's
installs (fleet) share one in /opt/appkatalog with `/usr/local/lib`'s link.
The TUI, WUI and CLI need no CEF and never wait for it.

### 1.2 As built (M5, 2026-11-19)
- **OS packages**: `appkatalog-packager os-package --format
  deb|rpm|freebsd --programs DIR [--runtime DIR] --version V --arch
  amd64|arm64 --out DIR [--brand DIR] [--icons DIR] [--name]
  [--maintainer]` (internal/ospkg lays the package out; goframework's
  packaging-deb, packaging-rpm and packaging-freebsd-pkg write it, R330;
  `--format msi` and `--format macos` with packaging-msi and
  packaging-macos-pkg, R380: below). --programs holds appkatalogd, appkatalog,
  appkatalog-shim, appkatalog-tui, appkatalog-wui, optionally
  appkatalog-gui (and brand build's appk and icons/), nothing else (an
  unknown file is an error); the fat GUI's runtime comes with --runtime
  (Linux only). Linux: the programs in /usr/bin (appk a hard link), a fat
  GUI with its runtime in /usr/lib/appkatalog (/usr/bin/appkatalog-gui a
  link); the user unit /usr/lib/systemd/user/appkatalogd.service (not
  enabled: each user's `appkatalog setup` enables it) and the system unit
  appkatalogd-system.service for `appkatalogd --system` (not enabled:
  `systemctl enable --now appkatalogd-system`); /etc/profile.d/appkatalog.sh
  (PATH); the menu entry and hicolor icons with a GUI. FreeBSD: the same
  under /usr/local, with no user unit and the rc.d script appkatalogd
  (`sysrc appkatalogd_enable=YES`). No package scripts. Dependencies only
  with a GUI: thin WebKitGTK 4.1 (deb libwebkit2gtk-4.1-0, rpm
  libwebkit2gtk-4.1.so.0()(64bit), pkg webkit2-gtk_41); fat the libraries
  its ELF files need (rpm sonames, deb packages from internal/ospkg's
  table, the t64 names as alternatives); the fat GUI is Linux only. A
  prerelease sorts before its release: 1.0-rc1 is 1.0~rc1 in a deb and an
  rpm, 1.0.rc1 in a pkg. A brand's edition (--brand: its ID the package's
  name, its name the menu's title) installs beside appkatalog's: its
  programs in /usr/lib/<name>/ under appkatalog's names, /usr/bin/<name>
  its CLI, <name>.desktop, <name>.png icons, <name>.sh, the system unit
  <name>-system (rc.d <name>), no user unit. Maintainer `appkatalog
  <packages@appkatalog.com>`. Reproducible (SOURCE_DATE_EPOCH, else
  2026-01-01). Checked with dpkg, rpm 4.20 and pkg 15.1 in the VMs (the rpm
  dependencies' names not resolved on Fedora or RHEL: no VM). MSI and the
  macOS .pkg (R380): Windows, an MSI installed per user, no elevation, in
  %LocalAppData%\Programs\<name>\bin (appk.exe a copy), the thin GUI's
  Start menu shortcut, an UpgradeCode from the package's name (a newer
  version replaces an older); macOS, an unsigned flat package into
  /usr/local/bin (a brand's edition in /usr/local/lib/<name>), the thin
  GUI a program beside the others (no app bundle, no launchd plist yet;
  not checked on a Mac). Nothing runs at install on either: `appkatalog
  setup` or the GUI's first start does the rest.
- **Self-update** (internal/selfupdate, internal/service/self.go): the
  edition's own app is `codemodify.net/appkatalog`, a brand's `self_app`
  (brand.json; none: the edition does not update itself, never to
  appkatalog's own edition). Its release's commands are appkatalog's
  programs (appkatalog the main one, appkatalogd, appkatalog-tui,
  appkatalog-wui, appkatalog-gui); only an edition's own app may take the
  names appk and appkatalog* (format.AllowOwnApp; appkatalog-shim never).
  At each refresh the daemon installs or updates it when its latest
  version is newer than the daemon's (n.n.n), automatically unless held
  (by the person, or the machine's fleet); once no job runs it stops and
  becomes the copy's appkatalogd (the same process on Unix; exit 75 for
  the service manager when it can't). Every program starts with the same
  hand-off: when the installed copy is newer than itself it becomes the
  copy's program of its name (the OS package's /usr/bin programs run the
  newest copy). e2e TestSelfUpdate: a 0.1.0 daemon updates to a real
  0.2.0 daemon in place, and the 0.1.0 CLI hands off.
- **Icons**: `brand build` writes OUT/icons: appkatalog.ico (16 to 256),
  appkatalog.icns (16 to 1024) and hicolor/<n>x<n>/apps/appkatalog.png
  from the brand's logo (internal/icons, PNG entries; R331 asks for the
  codecs); the branded GUI's tray and window icon is the logo.

---

## 2. Registry layout (static files)

A registry is **static files** at a base URL (decision): a web server, a
CDN, S3, a file share (`file://`), a folder on a USB stick. Clients only
ever read. Three kinds of file:

```
<base>/
  index.json                              signed by the registry: what exists, latest versions, yanks, revocations
  listing.json                            (filled in) one file the list page draws from; pinned by the index's hash
  apps/<publisher id>/<name>.json         one manifest per app; pinned by the index's hash
  files/...                               optional: archives and pictures when the registry hosts them
```

`<publisher id>` keeps its slashes as folders:
`apps/github.com/codemodify/commander.json`,
`apps/codemodify.net/commander.json`.

**(filled in) Hash-named files.** `appkatalog-packager registry build` and
the store write `listing.<sha256[:16]>.json` and
`apps/<id>/<name>.<sha256[:16]>.json` by default and keep the previous
names for one expiry period, so a CDN can never serve an index next to a
manifest of another generation. The index names the path, so either
naming works; the examples use plain names for reading.

### 2.1 index.json

The index is small (decision): per app its ID, the latest version on each
channel and its manifest's path, SHA-256 and size; plus the registry's
own data, the yanks and the revocations. Its layout:

| member | is |
|---|---|
| `signed` | the content, signed (section 3.5) |
| `signed.kind` | `"appkatalog/index"` |
| `signed.schema` | `1`. A client refuses a schema it doesn't know; it ignores members it doesn't know (forward compatible, unlike agoratool's `DisallowUnknownFields`) |
| `signed.registry` | `id` (a domain-like slug, the registry's name in the UI), `name` (text by language), `url` (its base), `home` (a web page, optional) |
| `signed.serial` | an integer that grows with every index; a client refuses an index whose serial is lower than one it accepted (rollback) **(filled in)** |
| `signed.issued`, `signed.expires` | RFC 3339 UTC. A client refuses an expired index (decision): no installs and no updates from it; installed apps keep running and are shown with "registry expired" |
| `signed.expiry` | the period this registry declares (decision: per registry, default 7 days, `"168h"`); informational, `expires` is the rule |
| `signed.listing` | `{path, sha256, size}` of listing.json |
| `signed.apps[]` | `{id, manifest: {path, sha256, size}, latest: {<channel>: {version, seq}}}` |
| `signed.publishers[]` | `{id, keys[], rotations[], proof, checked}`: the publisher keys the registry checked at the proof location, and when; the registry **vouches** for them (decision, the owner after M1): `keys[]` are the proof file's `{id, public, added, retired?}` themselves, not only their IDs, and `rotations[]` its signed rotation statements, so a client that cannot read the proof location (an air-gapped registry) still verifies (section 3.2). Each key's ID must be the one its public key gives |
| `signed.yanked[]` | `{app, version, at, reason}` (decision: hidden from new installs; existing installs kept, shown as withdrawn) |
| `signed.revoked.keys[]` | `{publisher, key, compromised_since, reason}` (decision: revocation listed in the signed index) |
| `signed.revoked.versions[]` | `{app, version, at, reason, advice: "remove"}` (decision: revoke with warning) |
| `keyring` | the registry's keys, signed by its root key (section 3.5) |
| `signatures[]` | `{key, sig}` by an index key of the keyring |

The example (registry-examples/index.json):

```json
{
  "signed": {
    "kind": "appkatalog/index",
    "schema": 1,
    "registry": {
      "id": "appkatalog.net",
      "name": {
        "en": "appkatalog.net"
      },
      "url": "https://appkatalog.net/registry/",
      "home": "https://appkatalog.net"
    },
    "serial": 18342,
    "issued": "2026-11-18T10:00:00Z",
    "expires": "2026-11-25T10:00:00Z",
    "expiry": "168h",
    "listing": {
      "path": "listing.json",
      "sha256": "e659dd5034bad2bac6554041ab79c9bbe5cf893dc5cc82f23934714c8e5c58e3",
      "size": 2637
    },
    "apps": [
      {
        "id": "codemodify.net/commander",
        "manifest": {
          "path": "apps/codemodify.net/commander.json",
          "sha256": "0655700082efd41313c05e5da996a6df92a77ea58bf8cd52cda76d25d615565d",
          "size": 16061
        },
        "latest": {
          "stable": {
            "version": "2026.11.01",
            "seq": 1
          },
          "beta": {
            "version": "2026.11.18",
            "seq": 2
          }
        }
      },
      {
        "id": "github.com/acme/cli-search",
        "manifest": {
          "path": "apps/github.com/acme/cli-search.json",
          "sha256": "69a8fc5cf9fa0174e3dfe74b1c9c1f5f4f64710afa362419883f19c6b42ee422",
          "size": 9811
        },
        "latest": {
          "stable": {
            "version": "1.4.0",
            "seq": 9
          }
        }
      }
    ],
    "publishers": [
      {
        "id": "codemodify.net",
        "keys": [
          {
            "id": "f875f772645903f7",
            "public": "ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU",
            "added": "2026-11-10T00:00:00Z"
          },
          {
            "id": "1eadc5140447a19f",
            "public": "ed25519:f2ccV_xf2wfM7xO6wEWF4XF2oPbU1h8kW3ayLZentj8",
            "added": "2026-10-01T00:00:00Z",
            "retired": "2026-11-10T00:00:00Z"
          }
        ],
        "rotations": [
          {
            "signed": {
              "kind": "appkatalog/rotation",
              "publisher": "codemodify.net",
              "from": "1eadc5140447a19f",
              "to": "f875f772645903f7",
              "to_public": "ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU",
              "at": "2026-11-10T00:00:00Z"
            },
            "signature": {
              "key": "1eadc5140447a19f",
              "sig": "INPIiFrqHAqD9VPkkNAK73BiK2dCLsorQyw5rHfpT415Dah5vBoiI7NyIFBlkmiEh6aJ2OA7bvq8wsuHiXk1Bg=="
            }
          }
        ],
        "proof": "https://codemodify.net/.well-known/appkatalog.json",
        "checked": "2026-11-18T09:55:00Z"
      },
      {
        "id": "github.com/acme",
        "keys": [
          {
            "id": "1c18a70586c907a8",
            "public": "ed25519:Jwl14v_OfBV9014pK8kVSPcPl0HI2fp1V7lR4-jfydo",
            "added": "2026-10-30T00:00:00Z"
          }
        ],
        "proof": "https://raw.githubusercontent.com/acme/wellknown/HEAD/appkatalog.json",
        "checked": "2026-11-18T09:55:03Z"
      }
    ],
    "yanked": [
      {
        "app": "github.com/acme/cli-search",
        "version": "1.3.1",
        "at": "2026-11-10T12:00:00Z",
        "reason": {
          "en": "Crashes on start on Windows; use 1.4.0."
        }
      }
    ],
    "revoked": {
      "keys": [
        {
          "publisher": "github.com/acme",
          "key": "5be1c0de44a1f2e9",
          "compromised_since": "2026-10-30T00:00:00Z",
          "reason": {
            "en": "The publisher reported the key stolen."
          }
        }
      ],
      "versions": [
        {
          "app": "github.com/acme/cli-search",
          "version": "1.2.0",
          "at": "2026-11-05T16:20:00Z",
          "advice": "remove",
          "reason": {
            "en": "Uploads search queries to a third party."
          }
        }
      ]
    }
  },
  "keyring": {
    "signed": {
      "kind": "appkatalog/registry-keys",
      "registry": "appkatalog.net",
      "root": {
        "id": "bfef5bcdaa843c8b",
        "public": "ed25519:hwIVJNk3NFMfm2sJ9wUY4yOzUIlc9YBN7HeffbmpnxM"
      },
      "index": [
        {
          "id": "16f4c20be821049d",
          "public": "ed25519:cOI11mG6YCghprutXHGNiahJXHjVub8kxbMemJIR7N4"
        }
      ],
      "approval": [
        {
          "id": "9d01798378d0f311",
          "public": "ed25519:5uSARLwEsM1OfSJVA9JwtoW1wDcen02VypGftGfTyuo"
        }
      ],
      "issued": "2026-11-01T00:00:00Z",
      "expires": "2027-11-01T00:00:00Z"
    },
    "signatures": [
      {
        "key": "bfef5bcdaa843c8b",
        "sig": "WAuMjwnUl1j0jLOZPa19ps7QFJTn50dVc6p+yE1lvzZPYGbwCBNyG6C1igGUZXHXyZOHze5ShLXnglyMPvz0Bw=="
      }
    ]
  },
  "signatures": [
    {
      "key": "16f4c20be821049d",
      "sig": "zI/cdSjP87oY3rvkJYy280+GTl41IjhOAdYr15FWVDykFvEDzsU/IZxNFDyVoD3wk3B2VILeqbuVQvYUL5cgCw=="
    }
  ]
}
```

### 2.2 listing.json **(filled in)**

The list page needs every app's title, summary, icon and download size.
Fetching every manifest for that would cost one request per app on each
refresh (thousands for appkatalog.net). listing.json is one file with just
that, pinned by the index's hash, so it needs no signature of its own.
(The titles and summaries in it are copies of the publisher-signed app
records; the client checks them against the manifest when it opens an
app's details and shows the manifest's when they differ.)

| member | is |
|---|---|
| `apps[].id`, `publisher {id, name}`, `title`, `summary`, `tags` | copies from the app record |
| `apps[].icon`, `icon_urls` | the latest version's icon file object (section 2.4) and where to fetch it |
| `apps[].latest` | as in the index |
| `apps[].sizes` | per channel, per platform: the archive's size, shown before installing (decision, from Toolbox) |
| `apps[].approved` | per channel: whether the latest version carries an approval from this registry (the badge) |

```json
{
  "kind": "appkatalog/listing",
  "schema": 1,
  "registry": "appkatalog.net",
  "serial": 18342,
  "apps": [
    {
      "id": "codemodify.net/commander",
      "publisher": {
        "id": "codemodify.net",
        "name": {
          "en": "codemodify"
        }
      },
      "title": {
        "en": "Commander",
        "de": "Commander",
        "ro": "Commander"
      },
      "summary": {
        "en": "A two-pane file manager with terminal tabs",
        "de": "Ein Dateimanager mit zwei Bereichen und Terminal-Tabs",
        "ro": "Un manager de fișiere cu două panouri și file de terminal"
      },
      "tags": [
        "files",
        "file-manager",
        "terminal"
      ],
      "icon": {
        "name": "icon-256.png",
        "size": 18211,
        "sha256": "275e3b30bcb78ab754ce5eb8557c5f9e3fcd45d890238875e4424e92b5a8e196",
        "type": "image/png",
        "width": 256,
        "height": 256
      },
      "icon_urls": [
        "https://dl.codemodify.net/commander/2026.11.18/icon-256.png"
      ],
      "latest": {
        "stable": {
          "version": "2026.11.01",
          "seq": 1
        },
        "beta": {
          "version": "2026.11.18",
          "seq": 2
        }
      },
      "sizes": {
        "stable": {
          "linux/amd64": 24121344,
          "darwin/arm64": 22024192,
          "windows/amd64": 23072768
        },
        "beta": {
          "linux/amd64": 24125440,
          "darwin/arm64": 22028288,
          "windows/amd64": 23076864
        }
      },
      "approved": {
        "stable": true,
        "beta": false
      }
    },
    {
      "id": "github.com/acme/cli-search",
      "publisher": {
        "id": "github.com/acme",
        "name": {
          "en": "Acme Tools"
        }
      },
      "title": {
        "en": "Search CLI"
      },
      "summary": {
        "en": "Search files from the terminal"
      },
      "tags": [
        "search",
        "cli"
      ],
      "icon": {
        "name": "cli-search-icon-128.png",
        "size": 6120,
        "sha256": "cb0e49de29b1cfaad7cde4bfb9fb4b20aaf94401471c3f2142e4c08e3d4760cd",
        "type": "image/png",
        "width": 128,
        "height": 128
      },
      "icon_urls": [
        "https://acme.example.com/cli-search/icon-128.png"
      ],
      "latest": {
        "stable": {
          "version": "1.4.0",
          "seq": 9
        }
      },
      "sizes": {
        "stable": {
          "linux/amd64": 3145728,
          "linux/arm64": 2936012,
          "windows/amd64": 3250585
        }
      },
      "approved": {
        "stable": false
      }
    }
  ]
}
```

### 2.3 The manifest: apps/<publisher>/<name>.json

One file per app (decision), holding the publisher-signed **app record**
(app-level fields), and the versions in **release sequence** (decision:
order from a release sequence, never text sorting), each with its
publisher-signed **release record** (version-level fields).

| member | signed by | is |
|---|---|---|
| `kind`, `schema` | (the index's hash) | `"appkatalog/manifest"`, `1` |
| `app.signed` | the publisher | the app record |
| `app.signature` | | `{key, sig}` |
| `versions[]` | | oldest first, by `seq` |
| `versions[].release` | the publisher | the release record |
| `versions[].signature` | | `{key, sig}` |
| `versions[].approvals[]` | a registry's approval key | `{signed: {registry, app, version, release_sha256, at}, signature}` |
| `versions[].urls` | nobody (the checksums make any URL safe, decision) | file name: `[url, mirror, ...]`, tried in order |
| `versions[].registry.seen` | (the index's hash) | when this registry first listed the version (used against `compromised_since`, section 3.3) |

**What the publisher signs (decision, the owner's answer 5):** the
release record covers **every field of a version except its download
URLs**: the version and the checksum of every file, the platforms,
screenshots, commands and their paths, menu entries, file types, URL
handlers, autostart, permissions, data folders, the minimum OS, channels
and the release order (`seq`). Otherwise a registry or a mirror operator
could add an autostart entry or a `mailto:` handler to a signed release.
App-level fields (texts) are in a separate signed **app record**. Only
URLs stay unsigned.

#### App record (`app.signed`)

| field | rule |
|---|---|
| `kind` | `"appkatalog/app-record"` |
| `id` | `<publisher id>/<name>`; must equal the manifest's place |
| `publisher.id` | a publisher ID (section 3.1) |
| `publisher.name` | text by language (the vendor's display name) |
| `publisher.url` | `https://` URL |
| `title`, `summary` | text by language; `en` required; title 1-64 characters, summary 1-160, one line each |
| `description` | markdown by language, at most 64 KiB each; shown through codecs-text-markdown's safe HTML (no raw HTML, no `javascript:` links) |
| `tags` | at most 16, each a slug `^[a-z0-9][a-z0-9-]{0,31}$` |
| `license` | `{spdx, url}`: an SPDX expression and/or an `https://` URL |
| `links` | `home`, `support`, `source`, `privacy` (any of them): `https://` URLs |
| `channels` | the app's channels, **most stable first** (decision, answer 20): `["stable", "beta", "nightly"]`; each a slug |

#### Release record (`versions[].release`)

| field | rule |
|---|---|
| `kind` | `"appkatalog/release"` |
| `app` | the app's ID |
| `version` | the publisher's string (decision: any string), validated as a **safe folder name** (filled in): `^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`, not ending in `.`, no `..`, not a Windows reserved name (`CON`, `NUL`, `COM1`...) whatever the case, unique within the app **without case** (so it is safe on case-insensitive disks) |
| `seq` | an integer > 0, unique in the app, growing with each release: the release sequence. Newer = higher `seq`. The packager assigns it |
| `channels` | the channels this version is in (each in the app's list) |
| `published` | RFC 3339 UTC |
| `notes` | release notes, markdown by language (decision) |
| `platforms` | `"<goos>/<goarch>": {file, min_os}`, Go's names (decision) |
| `platforms.*.file` | `{name, format, size, sha256, unpacked}`: `name` a safe file name, `format` `tar.xz` or `zip` (decision: portable archives only), `size` in bytes (the download is refused past it), `sha256` lowercase hex, `unpacked` the total size of its files (extraction is refused past it) |
| `platforms.*.min_os` | the oldest OS version it runs on (decision), compared part by part as numbers (section 5.1): Windows `10.0.<build>`, macOS `13.0`, Linux the kernel `5.10`, FreeBSD `14.0`, OpenBSD `7.6`, NetBSD `10.0` |
| `commands[]` | (decision) each `{name, main?, ui?, path, menu?, opens?, autostart?}` |
| `commands[].name` | the shim's name on PATH: `^[a-z0-9][a-z0-9._-]{0,63}$`, not ending in `.`, not a Windows reserved name; never the name of a shim another app owns (section 5.4); never `appk` or a name starting with `appkatalog` (filled in: appkatalog's own commands) |
| `commands[].main` | exactly one command is the main one (the one Run starts when the release declares no `ui`) |
| `commands[].ui` | (the owner, 2026-11-26) the command is one of the app's user interfaces, and how Run starts it (6.2): `gui` (a desktop window: started as it is), `tui` (a terminal UI: started in a terminal window, system-open's `Terminal`: Linux and the BSDs xdg-terminal-exec, `$TERMINAL`, x-terminal-emulator, the desktop's own, then the known ones; macOS `$TERMINAL`, iTerm, Ghostty, WezTerm, kitty, Alacritty, else Terminal.app; Windows Terminal (wt.exe), else a console window (conhost) with cmd), `wui` (a web UI: Run starts `<command> open`, below); at most one command per value; no `ui` (a daemon, a CLI) is never in Run's menu |
| `commands[].path` | the program inside the archive, per OS (`linux`, `windows`...) or per platform (`linux/arm64` wins over `linux`): a **safe relative path** (below) |
| `commands[].menu` | a desktop menu entry (decision): `title`, `comment` (text by language), `icon` (`"icon"`: the version's icon), `categories` (freedesktop main categories, mapped per OS), `terminal` (true: opened in a terminal) |
| `commands[].opens.file_types[]` | `{mime, extensions[], description, default}`: the file types the command opens; `default: "ask"` asks the user whether to make it the default (never silently) |
| `commands[].opens.url_schemes[]` | `{scheme, default}`: URL handlers; schemes allowed below |
| `commands[].autostart` | `{args[], ask: true}`: started at login, always asked first (decision); `ask` must be `true` |
| `media.icon` | an image file object (below), square, 64 to 1024 pixels |
| `media.screenshots[]` | `{file, caption}`: at most 10 |
| `permissions` | from the fixed list below (decision: informational until sandboxing) |
| `data` | the app's data folders (decision) per OS or `"*"`: paths starting with `{home}/` (below) |
| `requires` | (the owner, 2026-11-30) the runtimes the release needs (2.5), per OS or platform (a platform's list in place of its OS's), 1 to 8 each: `{app, versions}`, `app` another entry's ID, `versions` a range (`>=156.0.28`, `>=156 <200`; empty: any) |
| `runtime` | (the owner, 2026-11-30) the release is a runtime (2.5): `{link}`, `link` per OS or platform the path below the library place its active version is shown at (1 to 4 elements `^[a-z0-9][a-z0-9._-]{0,63}$`); then no `commands`, `data` or `requires` |
| `system_libraries` | (the owner, 2026-11-26) the system's libraries the release needs and does not carry, per OS or platform (`linux`, `linux/arm64`: a platform's list in place of its OS's), 1 to 32 each (16 until 2026-12-01, when the CEF runtime's 22 came): `{name, file, packages, folders}`. `name` the library in words (`libmpv`, `WebKitGTK 4.1`, at most 64); `file` the file the system's loader finds (`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`: a soname `libmpv.so.2`, a dylib `libmpv.2.dylib`, a DLL `libmpv-2.dll`; a file named so, or so followed by `.` and more, in the system's library folders is the library); `packages` the package bringing it per package manager, among `apt`, `dnf`, `pacman`, `apk`, `zypper`, `pkg` (FreeBSD), `pkg_add` (OpenBSD), `pkgin` (NetBSD), `brew`, `port` (MacPorts, 2026-11-27), `winget`, `choco` (`^[A-Za-z0-9][A-Za-z0-9._+@/:-]{0,127}$`); `folders` (optional, 2026-11-27) at most 8 more folders the file may be in, for a package that puts it on no loader's path (Windows' mpv.net: `%LOCALAPPDATA%\Programs\mpv.net`), each absolute or starting with an environment variable (`%NAME%` on Windows, `$NAME` or `${NAME}` elsewhere), at most 260, no `..` element; looked in only when every variable in it is set and it is absolute once they are filled in, never a relative or the current folder. Checked before an install (5.1); appkatalog never installs them |

**The WUI standard** (the owner, 2026-11-26; every suite WUI): a `ui:
"wui"` command takes `open`: it starts the WUI's server, detached, when
nothing answers at its listen address (waiting up to 10 s for it), then
opens a new signed launch link (networking-http-server's `LaunchLink`)
in the default browser through a 0600 page in the runtime folder, so the
link is never on a command line; it exits 0 once the browser was asked,
else non-zero with its reason on stderr, which Run shows. `link` prints
the link instead (for a terminal). No other argument form is part of
the standard.

**Example** (media-player-video):

```json
"commands": [
  {"name": "media-player-video", "main": true, "ui": "gui", "path": {"linux": "bin/media-player-video-gui"}, "menu": {...}},
  {"name": "media-player-video-tui", "ui": "tui", "path": {"linux": "bin/media-player-video-tui"}},
  {"name": "media-player-video-wui", "ui": "wui", "path": {"linux": "bin/media-player-video-wui"}},
  {"name": "media-player-videod", "path": {"linux": "bin/media-player-videod"}}
],
"system_libraries": {
  "linux": [{"name": "libmpv", "file": "libmpv.so.2", "packages": {"apt": "libmpv2", "dnf": "mpv-libs", "pacman": "mpv", "apk": "mpv-libs", "zypper": "libmpv2"}}],
  "freebsd": [{"name": "libmpv", "file": "libmpv.so.2", "packages": {"pkg": "mpv"}}],
  "darwin/amd64": [{"name": "libmpv", "file": "libmpv.2.dylib", "packages": {"port": "mpv"}}],
  "darwin/arm64": [{"name": "libmpv", "file": "libmpv.2.dylib", "packages": {"brew": "mpv"}}],
  "windows": [{"name": "libmpv", "file": "libmpv-2.dll", "packages": {"winget": "mpv.net", "choco": "mpv.net"},
    "folders": ["%LOCALAPPDATA%\\Programs\\mpv.net", "%ProgramFiles%\\mpv.net", "%ChocolateyInstall%\\lib\\mpvnet.portable\\tools"]}]
}
```

**Image file objects:** `{name, type, size, sha256, width, height}`.
Types `image/png`, `image/jpeg`, `image/webp` (decision; SVG is
rasterised by the packager, never served raw). At most 1 MiB for an icon,
8 MiB for a screenshot, 4096 by 4096 pixels. (filled in) The daemon
decodes each picture with Go's decoders (image/png, image/jpeg,
codecs-image-webp with `MaxPixels`) and hands the UIs **a PNG it encoded
itself**, so no web engine ever parses publisher bytes.

**Permissions (filled in vocabulary):** `network`, `files-home`,
`files-all`, `camera`, `microphone`, `location`, `screen` (capture),
`notifications`, `autostart`, `devices` (USB, serial), `system`
(changes system settings), `admin` (asks for administrator rights).
Unknown words are refused by the packager and shown as "other" by clients.

#### Validation rules (every client, the packager, the store)
- **Slugs.** Publisher IDs (section 3.1), app names
  `^[a-z0-9][a-z0-9-]{0,63}$` (no `_` or `.`, so a name never collides
  with a hash-named file), command names and versions as above. Strict
  means refused, never cleaned up.
- **Safe relative paths** (command paths, file names, data folders after
  `{home}/`): `/`-separated, each element 1-255 bytes of UTF-8, no `.` or
  `..` element, no leading `/` or `\`, no `\`, no `:` (drive letters and
  Windows streams), no NUL or control characters, no trailing `.` or space
  in an element, no Windows reserved name, at most 1024 bytes in all.
  Joined only through vfs-source-disk, which refuses an escape again
  (`ErrEscapes`).
- **Data folders**: `{home}/` plus at least one element, never one of the
  user's own folders (`Desktop`, `Documents`, `Downloads`, `Pictures`,
  `Music`, `Videos`, `Public`, `Templates`, as vfs-source-disk's
  UserPlaces names them, or their parents), never `{home}/.appkatalog`.
- **URL schemes in manifests:** `https://` everywhere; `http://` only for
  mirrors and only when the user or brand allows it ("http mirrors", off
  by default; the checksum still decides); `file://` and relative URLs only
  when the registry itself is a `file://` registry, and then only inside
  its own folder. Anything else (`javascript:`, `data:`, `ftp:`...) is
  refused. Links shown in descriptions follow codecs-text-markdown's
  `SafeURL`.
- **URL handler schemes an app may claim:** `^[a-z][a-z0-9+.-]{1,31}$`,
  never `http`, `https`, `file`, `about`, `blob`, `data`, `javascript`,
  `ms-*`, `appkatalog`; `mailto`, `tel`, `sms`, `webcal`, `magnet` and the
  like are allowed but always asked (default: "ask").
- **Text:** valid UTF-8, no control characters except `\n` in markdown;
  language codes BCP 47 (`en`, `de`, `pt-BR`); `en` always present
  (decision: English fallback).
- **Sizes:** the index at most 4 MiB, listing.json 32 MiB, a manifest
  4 MiB (networking-http-client `Get` with a limit; agoratool read bodies
  without one).
- **Signed documents** hold only strings, integers (|n| < 2^53),
  booleans, arrays, objects and null; no floating-point numbers (so the
  canonical bytes of section 3.5 are unambiguous).

#### The full example manifest
The app `codemodify.net/commander`: 2 versions (2026.11.01 on `stable`,
2026.11.18 on `beta`), 3 platforms, 3 commands (one with a menu entry,
a file type, a URL handler and autostart; one terminal menu entry; one
without), media, translations (en, de, ro), release notes, mirrors,
minimum OS, permissions and data folders. Version 2026.11.01 is signed by
the publisher's first key (rotated away since, section 3.3) and approved
by appkatalog.net; 2026.11.18 is signed by the current key, not yet
approved.

```json
{
  "kind": "appkatalog/manifest",
  "schema": 1,
  "app": {
    "signed": {
      "kind": "appkatalog/app-record",
      "id": "codemodify.net/commander",
      "publisher": {
        "id": "codemodify.net",
        "name": {
          "en": "codemodify"
        },
        "url": "https://codemodify.net"
      },
      "title": {
        "en": "Commander",
        "de": "Commander",
        "ro": "Commander"
      },
      "summary": {
        "en": "A two-pane file manager with terminal tabs",
        "de": "Ein Dateimanager mit zwei Bereichen und Terminal-Tabs",
        "ro": "Un manager de fișiere cu două panouri și file de terminal"
      },
      "description": {
        "en": "# Commander\n\nTwo panes, **terminal tabs** (local and SSH), a quick viewer and plugins.\n\n- archives browsed as folders\n- remote folders over SFTP, WebDAV and S3\n",
        "de": "# Commander\n\nZwei Bereiche, **Terminal-Tabs** (lokal und SSH), eine Schnellansicht und Plugins.\n"
      },
      "tags": [
        "files",
        "file-manager",
        "terminal"
      ],
      "license": {
        "spdx": "Apache-2.0",
        "url": "https://codemodify.net/commander/license"
      },
      "links": {
        "home": "https://codemodify.net/commander",
        "support": "https://codemodify.net/commander/support",
        "source": "https://github.com/codemodify/commander"
      },
      "channels": [
        "stable",
        "beta"
      ]
    },
    "signature": {
      "key": "f875f772645903f7",
      "sig": "wgmIHqTZa2vmllqVzyrh0UymqGRhqYBnlgNZdpYEoccgwH4axNUeMjei8Ullu+2qeLKmpatxUKpzmBpltvh7Cg=="
    }
  },
  "versions": [
    {
      "release": {
        "kind": "appkatalog/release",
        "app": "codemodify.net/commander",
        "version": "2026.11.01",
        "seq": 1,
        "channels": [
          "stable"
        ],
        "published": "2026-11-01T09:00:00Z",
        "notes": {
          "en": "First release on appkatalog.\n\n- two panes\n- terminal tabs",
          "de": "Erste Version auf appkatalog."
        },
        "platforms": {
          "linux/amd64": {
            "file": {
              "name": "commander-2026.11.01-linux-amd64.tar.xz",
              "size": 24121344,
              "sha256": "9473e4377e132167e506ff0ef0f436e332b73098578acdc0216c05228a3a26cf",
              "format": "tar.xz",
              "unpacked": 71311360
            },
            "min_os": "5.10"
          },
          "darwin/arm64": {
            "file": {
              "name": "commander-2026.11.01-darwin-arm64.tar.xz",
              "size": 22024192,
              "sha256": "8b66e1c04c5b18f6d3f5f4c0f70b4485b3669493b91597278f572f68f2db054b",
              "format": "tar.xz",
              "unpacked": 66068480
            },
            "min_os": "13.0"
          },
          "windows/amd64": {
            "file": {
              "name": "commander-2026.11.01-windows-amd64.zip",
              "size": 23072768,
              "sha256": "c5345687fa926edd79964eee881443a5386daffe611c0673b89102f83f7c2efe",
              "format": "zip",
              "unpacked": 69214208
            },
            "min_os": "10.0.19041"
          }
        },
        "commands": [
          {
            "name": "commander",
            "main": true,
            "path": {
              "linux": "bin/commander-gui",
              "darwin": "bin/commander-gui",
              "windows": "bin/commander-gui.exe"
            },
            "menu": {
              "title": {
                "en": "Commander",
                "de": "Commander",
                "ro": "Commander"
              },
              "comment": {
                "en": "Manage files and folders",
                "de": "Dateien und Ordner verwalten",
                "ro": "Gestionează fișiere și dosare"
              },
              "icon": "icon",
              "categories": [
                "System",
                "FileManager"
              ]
            },
            "opens": {
              "file_types": [
                {
                  "mime": "application/x-commander-session",
                  "extensions": [
                    "cmdsession"
                  ],
                  "description": {
                    "en": "Commander session",
                    "de": "Commander-Sitzung"
                  },
                  "default": "ask"
                }
              ],
              "url_schemes": [
                {
                  "scheme": "commander",
                  "default": "ask"
                }
              ]
            },
            "autostart": {
              "args": [
                "--tray"
              ],
              "ask": true
            }
          },
          {
            "name": "commanderd",
            "path": {
              "linux": "bin/commanderd",
              "darwin": "bin/commanderd",
              "windows": "bin/commanderd.exe"
            }
          },
          {
            "name": "commander-tui",
            "path": {
              "linux": "bin/commander-tui",
              "darwin": "bin/commander-tui",
              "windows": "bin/commander-tui.exe"
            },
            "menu": {
              "title": {
                "en": "Commander (terminal)",
                "de": "Commander (Terminal)"
              },
              "icon": "icon",
              "terminal": true,
              "categories": [
                "System",
                "FileManager"
              ]
            }
          }
        ],
        "media": {
          "icon": {
            "name": "icon-256.png",
            "size": 18211,
            "sha256": "275e3b30bcb78ab754ce5eb8557c5f9e3fcd45d890238875e4424e92b5a8e196",
            "type": "image/png",
            "width": 256,
            "height": 256
          },
          "screenshots": [
            {
              "file": {
                "name": "screenshot-2026.11.01-1.webp",
                "size": 141022,
                "sha256": "2d888f439eaa30873f627310d228719f4a8cd08a5f9c55cc48fa4ec83f2b7a89",
                "type": "image/webp",
                "width": 1200,
                "height": 700
              },
              "caption": {
                "en": "Two panes and the quick viewer",
                "de": "Zwei Bereiche und die Schnellansicht"
              }
            },
            {
              "file": {
                "name": "screenshot-2026.11.01-2.png",
                "size": 201377,
                "sha256": "86ad842f9e79b441e9d7692698053068ee076c5b50259e95395d7ffbd0d9170c",
                "type": "image/png",
                "width": 1200,
                "height": 700
              },
              "caption": {
                "en": "Terminal tabs"
              }
            }
          ]
        },
        "permissions": [
          "network",
          "files-all",
          "notifications",
          "autostart"
        ],
        "data": {
          "*": [
            "{home}/.config/commander",
            "{home}/.data/commander"
          ]
        }
      },
      "signature": {
        "key": "1eadc5140447a19f",
        "sig": "F1QofjDDP7wAOn0TyTCICCw35msmGCnn9u48zNuoQaeiPCM5qZQDJAeUzfYdiECxhHTpaOCzrXGdmCw6R4xdAg=="
      },
      "approvals": [
        {
          "signed": {
            "kind": "appkatalog/approval",
            "registry": "appkatalog.net",
            "app": "codemodify.net/commander",
            "version": "2026.11.01",
            "release_sha256": "087b3dc0fa6593c5957512391bba94019742dce2a007bfc158f3b755bcb5537b",
            "at": "2026-11-02T08:00:00Z"
          },
          "signature": {
            "key": "9d01798378d0f311",
            "sig": "CIUpQw7ijWKkareJUCX35x3LbW4NnbQsYxoLkoZf8tZfYQLLlTrZRdOj72WqV2gAKvQExJj74aW1kDYGdUDpDA=="
          }
        }
      ],
      "urls": {
        "commander-2026.11.01-linux-amd64.tar.xz": [
          "https://dl.codemodify.net/commander/2026.11.01/commander-2026.11.01-linux-amd64.tar.xz",
          "https://mirror.example.org/codemodify/commander/commander-2026.11.01-linux-amd64.tar.xz"
        ],
        "commander-2026.11.01-darwin-arm64.tar.xz": [
          "https://dl.codemodify.net/commander/2026.11.01/commander-2026.11.01-darwin-arm64.tar.xz",
          "https://mirror.example.org/codemodify/commander/commander-2026.11.01-darwin-arm64.tar.xz"
        ],
        "commander-2026.11.01-windows-amd64.zip": [
          "https://dl.codemodify.net/commander/2026.11.01/commander-2026.11.01-windows-amd64.zip",
          "https://mirror.example.org/codemodify/commander/commander-2026.11.01-windows-amd64.zip"
        ],
        "icon-256.png": [
          "https://dl.codemodify.net/commander/2026.11.01/icon-256.png"
        ],
        "screenshot-2026.11.01-1.webp": [
          "https://dl.codemodify.net/commander/2026.11.01/screenshot-2026.11.01-1.webp"
        ],
        "screenshot-2026.11.01-2.png": [
          "https://dl.codemodify.net/commander/2026.11.01/screenshot-2026.11.01-2.png"
        ]
      },
      "registry": {
        "seen": "2026-11-01T09:04:12Z"
      }
    },
    {
      "release": {
        "kind": "appkatalog/release",
        "app": "codemodify.net/commander",
        "version": "2026.11.18",
        "seq": 2,
        "channels": [
          "beta"
        ],
        "published": "2026-11-18T09:30:00Z",
        "notes": {
          "en": "- the quick viewer formats JSON for reading\n- SSH tabs keep the host name",
          "de": "- die Schnellansicht formatiert JSON"
        },
        "platforms": {
          "linux/amd64": {
            "file": {
              "name": "commander-2026.11.18-linux-amd64.tar.xz",
              "size": 24125440,
              "sha256": "59b1e5c4d81ad9ea069d9f0ba72cab572c5f515c1c1840ee2b25faa622808198",
              "format": "tar.xz",
              "unpacked": 71319552
            },
            "min_os": "5.10"
          },
          "darwin/arm64": {
            "file": {
              "name": "commander-2026.11.18-darwin-arm64.tar.xz",
              "size": 22028288,
              "sha256": "7329c6930ec95903e1d9b4de01989bf4c541f5cbf6ac0013fb9b8c20e137ad52",
              "format": "tar.xz",
              "unpacked": 66076672
            },
            "min_os": "13.0"
          },
          "windows/amd64": {
            "file": {
              "name": "commander-2026.11.18-windows-amd64.zip",
              "size": 23076864,
              "sha256": "fcbaf721c84a8f50fe6b8701a08878a3d96b8d4ed9b8fe12e7751a940b14b58d",
              "format": "zip",
              "unpacked": 69222400
            },
            "min_os": "10.0.19041"
          }
        },
        "commands": [
          {
            "name": "commander",
            "main": true,
            "path": {
              "linux": "bin/commander-gui",
              "darwin": "bin/commander-gui",
              "windows": "bin/commander-gui.exe"
            },
            "menu": {
              "title": {
                "en": "Commander",
                "de": "Commander",
                "ro": "Commander"
              },
              "comment": {
                "en": "Manage files and folders",
                "de": "Dateien und Ordner verwalten",
                "ro": "Gestionează fișiere și dosare"
              },
              "icon": "icon",
              "categories": [
                "System",
                "FileManager"
              ]
            },
            "opens": {
              "file_types": [
                {
                  "mime": "application/x-commander-session",
                  "extensions": [
                    "cmdsession"
                  ],
                  "description": {
                    "en": "Commander session",
                    "de": "Commander-Sitzung"
                  },
                  "default": "ask"
                }
              ],
              "url_schemes": [
                {
                  "scheme": "commander",
                  "default": "ask"
                }
              ]
            },
            "autostart": {
              "args": [
                "--tray"
              ],
              "ask": true
            }
          },
          {
            "name": "commanderd",
            "path": {
              "linux": "bin/commanderd",
              "darwin": "bin/commanderd",
              "windows": "bin/commanderd.exe"
            }
          },
          {
            "name": "commander-tui",
            "path": {
              "linux": "bin/commander-tui",
              "darwin": "bin/commander-tui",
              "windows": "bin/commander-tui.exe"
            },
            "menu": {
              "title": {
                "en": "Commander (terminal)",
                "de": "Commander (Terminal)"
              },
              "icon": "icon",
              "terminal": true,
              "categories": [
                "System",
                "FileManager"
              ]
            }
          }
        ],
        "media": {
          "icon": {
            "name": "icon-256.png",
            "size": 18211,
            "sha256": "275e3b30bcb78ab754ce5eb8557c5f9e3fcd45d890238875e4424e92b5a8e196",
            "type": "image/png",
            "width": 256,
            "height": 256
          },
          "screenshots": [
            {
              "file": {
                "name": "screenshot-2026.11.18-1.webp",
                "size": 141022,
                "sha256": "c8913cccdf52aec91e76afb07e82d84918c6f39055dc39e334a45c023b7fdefa",
                "type": "image/webp",
                "width": 1200,
                "height": 700
              },
              "caption": {
                "en": "Two panes and the quick viewer",
                "de": "Zwei Bereiche und die Schnellansicht"
              }
            },
            {
              "file": {
                "name": "screenshot-2026.11.18-2.png",
                "size": 201377,
                "sha256": "8dff89737696a94faa7b89b3dbd7eeb1fb200de32aa205da2ab6840639b42023",
                "type": "image/png",
                "width": 1200,
                "height": 700
              },
              "caption": {
                "en": "Terminal tabs"
              }
            }
          ]
        },
        "permissions": [
          "network",
          "files-all",
          "notifications",
          "autostart"
        ],
        "data": {
          "*": [
            "{home}/.config/commander",
            "{home}/.data/commander"
          ]
        }
      },
      "signature": {
        "key": "f875f772645903f7",
        "sig": "Ifv0u3pxR/7l48z50Db7kSc9L0NRBQNRXczZfKRDPIxETnnzrWFQCUnH2QcJatFWXf7SVGSSHaemVen1t+xVCg=="
      },
      "approvals": [],
      "urls": {
        "commander-2026.11.18-linux-amd64.tar.xz": [
          "https://dl.codemodify.net/commander/2026.11.18/commander-2026.11.18-linux-amd64.tar.xz",
          "https://mirror.example.org/codemodify/commander/commander-2026.11.18-linux-amd64.tar.xz"
        ],
        "commander-2026.11.18-darwin-arm64.tar.xz": [
          "https://dl.codemodify.net/commander/2026.11.18/commander-2026.11.18-darwin-arm64.tar.xz",
          "https://mirror.example.org/codemodify/commander/commander-2026.11.18-darwin-arm64.tar.xz"
        ],
        "commander-2026.11.18-windows-amd64.zip": [
          "https://dl.codemodify.net/commander/2026.11.18/commander-2026.11.18-windows-amd64.zip",
          "https://mirror.example.org/codemodify/commander/commander-2026.11.18-windows-amd64.zip"
        ],
        "icon-256.png": [
          "https://dl.codemodify.net/commander/2026.11.18/icon-256.png"
        ],
        "screenshot-2026.11.18-1.webp": [
          "https://dl.codemodify.net/commander/2026.11.18/screenshot-2026.11.18-1.webp"
        ],
        "screenshot-2026.11.18-2.png": [
          "https://dl.codemodify.net/commander/2026.11.18/screenshot-2026.11.18-2.png"
        ]
      },
      "registry": {
        "seen": "2026-11-18T09:31:40Z"
      }
    }
  ]
}
```

---

### 2.4 The directory: registries a registry lists (decision: the owner, 2026-11-28)

appkatalog.net is one registry among others, and also a **directory**: its
index lists other registries, and a plain App Katalog searches
appkatalog.net and every registry listed there, merged (6.3). A
publisher hosts its own registry (codemodify.net's) and asks to be listed;
nothing of its apps moves to appkatalog.net.

- **In the index:** `signed.directory[]`, each `{id, name, url, root,
  checked}`: the listed registry's ID, its name, its base URL, its root key
  (`<id>:ed25519:<public>`), and when the directory last checked it. Signed
  with the rest of the index by an index key, so a client trusts a listed
  registry's root because the directory vouches for it.
- **The domain check** (a listing is "checked by keys and domain"): a
  registry's ID is a domain; the proof file at that domain
  (`https://<id>/.well-known/appkatalog.json`, the publisher's, 3.2) names
  the registry in `registries[]`: `{id, url, root}`. The directory lists a
  registry only when that entry matches what the registry serves: the
  index at `url` verifies with `root` (3.5), its `registry.id` is `id`.
  Anyone can host the files; only the domain's owner can say which root
  key is that registry's.
- **Listing:** `appkatalog-packager registry submit <url> [--store
  https://appkatalog.net/]` asks a store to list it (`POST
  /api/v1/directory`); the store runs the check and, when it passes, adds
  the entry and signs a new index. A directory kept without a store:
  `appkatalog-packager registry directory-add DIR URL [--proof FILE]` (the
  same check; `--proof` gives the proof file where the domain cannot be
  read, an air-gapped or a test registry) and `registry directory-remove
  DIR ID`; `registry build` signs them in. A publisher writes its proof
  file's entry with `appkatalog-packager registry proof DIR --proof FILE`.
- **Following:** a registry added with `follow` (`appkatalog registry add
  URL --key K --follow`; the plain edition's own registry, appkatalog.net,
  is added so at the daemon's first start, from the URL and root baked in
  by self-release.sh) has its directory followed: after each accepted
  index, every listed registry not added yet is added, enabled, its root
  the directory's, marked "listed by <id>"; one the directory dropped is
  removed again (only those it added). A registry the user added by hand
  is never touched. Removed by the user, a listed registry is not added
  again (it is remembered as declined). A brand with `user_registries:
  false` and a fleet's registry rules apply as to any added registry.

### 2.5 Runtimes and dependencies (decision: the owner, 2026-11-30)

A **runtime** is a registry entry that apps depend on and nobody runs:
CEF, the Chromium engine desktop-web's fat apps draw with, is the first.
It is installed once on the machine (once per user, or once for everyone
by the system daemon), shared by every app that needs it, installed with
the first of them and removed with the last. A fat app ships without CEF
(its archive about 190 MB smaller) and names the runtime it needs.

- **A runtime's release** carries `runtime: {link}` (2.3) and nothing a
  person runs: no `commands`, no `data`, no `requires`; its archive is the
  runtime's folder. Every release of a manifest is a runtime, or none.
  `link` says, per OS or platform (`linux/amd64` wins over `linux`), where
  the active version's folder is shown below the machine's **library
  place**, for the programs that look for it there: 1 to 4 `/`-separated
  elements, each `^[a-z0-9][a-z0-9._-]{0,63}$`, no `.` or `..`. The
  library place is the user's `~/.local/lib` (beside `~/.local/bin`, the
  same name on every system: `%USERPROFILE%\.local\lib` on Windows), and
  for the system daemon `/usr/local/lib` (`%ProgramFiles%\lib`). CEF's
  link is `desktop-web/cef/<API>`, the place desktop-web looks in
  (goframework desktop-web, guide.md "A shared CEF"; `<API>` is the CEF
  wrapper's API version, the contract between desktop-web and the
  runtime: 6 today), so `~/.local/lib/desktop-web/cef/6` points at
  `~/.appkatalog/apps/codemodify.net/cef/156.0.28/`.
- **An app's release** names what it needs in `requires`, per OS or
  platform like `system_libraries` (a platform's list in place of its
  OS's), 1 to 8 each: `{app, versions}`, `app` a runtime's ID, `versions`
  a range: one or two comparisons (`>=`, `>`, `<=`, `<`, `=`) separated by
  a space, each with a version (`>=156.0.28`, `>=156 <200`), or empty for
  any. Versions compare part by part between dots, numbers as numbers,
  other parts as text, a missing part as 0. Example:
  `"requires": {"linux/amd64": [{"app": "codemodify.net/cef", "versions": ">=156.0.28"}]}`.
- **Install** (5.1, before the download): each requirement for this
  platform is met when the runtime is installed and its active version is
  in the range. Otherwise the runtime is installed first, as a job of its
  own ("for <app>"), and the app's job waits for it: the newest version of
  the runtime, in any enabled registry listing it (the app's own first),
  that is in this app's range and in every other installed app's range; it
  becomes the active one. None: the install is refused, naming the ranges.
  A runtime installed so is marked **for others**: it goes when nothing
  needs it.
- **The link:** made when a runtime's version becomes active (install,
  update, switch), moved to the new version on an update (atomically: a
  new link renamed over the old), taken away with the runtime. A running
  program keeps the folder it started with. App Katalog never replaces
  anything at a link's place but a link of its own (into its apps folder),
  and two installed runtimes never share a link.
- **Remove an app:** afterwards, every runtime marked for others that no
  installed app (any version) and App Katalog itself needs any more is
  removed in the same job, said in its notes. **Remove a runtime:**
  refused while an installed app needs it (the reason names them) or App
  Katalog's own desktop UI does (`appkatalog uninstall` takes it then,
  with App Katalog). A runtime installed by the person (`appkatalog
  install codemodify.net/cef`) stays until they remove it.
- **Update:** a runtime updates only to the newest version every
  installed app's range allows (an update a range forbids is not offered);
  an app whose new version needs a newer runtime updates it first (as
  Install). Switching an app to a version whose need the active runtime
  does not meet is refused, saying what it needs.
- **App Katalog's own need** (its edition's): its desktop UI is fat on
  linux/amd64 and ships without CEF; the daemon knows the runtime its GUI
  needs (`main.GUIRuntime`, baked in by self-release.sh: `codemodify.net/cef
  >=156.0.28`) and installs it, marked for others, as soon as a registry
  lists it, so the person never installs it by hand. `EnsureEdition`
  (4.2) starts that job, or gives the running one; `appkatalog setup` and
  the GUI's first start ask for it and wait (the GUI then starts).
- **The UIs:** a runtime is never in Run's menu and has no Open; the list
  shows an installed runtime with the badges "Runtime" and "Needed by
  <apps>" (Remove is not offered while anything needs it), and hides
  runtimes not installed unless searched for; an app's details say what it
  needs ("Needs CEF 156.0.28 or later, installed with it"). The CLI's
  `list` and `info` say the same in words.
- **The packager:** `appkatalog-packager runtime cef --cef DIR --version
  V OUT` makes a CEF runtime's source folder from CEF's Release
  distribution and fat-native's wrapper and helper (stripped, RUNPATH
  `$ORIGIN`, CEF's LICENSE.txt and CREDITS.html in it), ready for `build`;
  `build --no-cef` leaves CEF's files out of a fat app's archive (the
  "slim" fat app) and refuses a source that does not require a runtime on
  the platforms it left them out of.

## 3. Identity and trust

Three layers (decision): **checksums always; publisher signatures; optional
curator approvals**. Each user or brand sets which keys it trusts.

### 3.1 Publisher IDs are proof locations (decision)

A publisher ID says where its key is published, as a Go module path says
where its code is. There are two kinds of proof location (decision, the
owner's answer 4): a domain's HTTPS `.well-known` file and a code host's
repository. DNS TXT records are not used.

| publisher ID | key published at | app ID example |
|---|---|---|
| a domain, `codemodify.net` | `https://codemodify.net/.well-known/appkatalog.json` | `codemodify.net/commander` |
| a forge account, `github.com/codemodify` | the file `appkatalog.json` in the repository `github.com/codemodify/wellknown`, read at the default branch: `https://raw.githubusercontent.com/codemodify/wellknown/HEAD/appkatalog.json` | `github.com/codemodify/commander` |
| `gitlab.com/<group>[/<subgroup>...]` | `https://gitlab.com/<group path>/wellknown/-/raw/HEAD/appkatalog.json` | `gitlab.com/acme/tools/grep2` |
| `codeberg.org/<user>` | `https://codeberg.org/<user>/wellknown/raw/branch/HEAD/appkatalog.json` (filled in: Forgejo's default-branch form, to be checked) | `codeberg.org/ana/notes` |

(The owner, 2026-11-29: a forge account's repository is `wellknown`, the
`.well-known` of a domain, on every forge; it was `appkatalog` before,
never released.)

- Rules (filled in): a domain ID is a lowercase DNS name of at least two
  labels (IDNs in punycode), no port, no path; a forge ID is a known forge
  host plus the account path. **Known forges** are a built-in table
  (github.com, gitlab.com, codeberg.org) that a brand can extend with its
  own (a company GitLab: `git.acme.example` with its raw-file URL
  template). Any other host with a path is refused.
- The **app ID** is `<publisher id>/<name>` (decision: publisher/name).
  **Full IDs are always shown** (decision, the owner's answer 1):
  `codemodify.net/commander`, `github.com/codemodify/commander`. There is
  no short form anywhere: not in the UIs, the pin files, the CLI's output
  or its examples. (The CLI still accepts a bare name such as `commander`
  as input when exactly one known app has it, section 7; it prints the
  full ID it chose.)
- A registry never decides who a publisher is: the client checks the
  proof location itself at first install (3.2), and the store checks it
  at each upload (section 9).

### 3.2 The proof file

The same format at every proof location
(registry-examples/proofs/codemodify.net/.well-known/appkatalog.json):

```json
{
  "kind": "appkatalog/publisher",
  "schema": 1,
  "publisher": "codemodify.net",
  "name": {
    "en": "codemodify"
  },
  "url": "https://codemodify.net",
  "keys": [
    {
      "id": "f875f772645903f7",
      "public": "ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU",
      "added": "2026-11-10T00:00:00Z"
    },
    {
      "id": "1eadc5140447a19f",
      "public": "ed25519:f2ccV_xf2wfM7xO6wEWF4XF2oPbU1h8kW3ayLZentj8",
      "added": "2026-10-01T00:00:00Z",
      "retired": "2026-11-10T00:00:00Z"
    }
  ],
  "rotations": [
    {
      "signed": {
        "kind": "appkatalog/rotation",
        "publisher": "codemodify.net",
        "from": "1eadc5140447a19f",
        "to": "f875f772645903f7",
        "to_public": "ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU",
        "at": "2026-11-10T00:00:00Z"
      },
      "signature": {
        "key": "1eadc5140447a19f",
        "sig": "INPIiFrqHAqD9VPkkNAK73BiK2dCLsorQyw5rHfpT415Dah5vBoiI7NyIFBlkmiEh6aJ2OA7bvq8wsuHiXk1Bg=="
      }
    }
  ],
  "revoked": []
}
```

| member | is |
|---|---|
| `kind` | `"appkatalog/publisher"` (the proof file keeps the name `appkatalog.json`; the developer's authoring file is `appkatalog-app.json`, kind `appkatalog/source`: decision, the owner's answer 3) |
| `publisher` | must equal the ID its location gives |
| `name`, `url` | display name, home page |
| `keys[]` | `{id, public, added, retired?}`: the keys valid for new releases (without `retired`) and the retired ones, still valid for releases first seen before `retired` |
| `rotations[]` | rotation statements (3.3), each signed by the old key |
| `revoked[]` | `{id, public, compromised_since, reason}` |
| `registries[]` | (optional) the registries the domain owns, `{id, url, root}` (2.4) |
| `also[]` | (optional) further places serving the same file, each a domain, a forge account or a forge account's repository (3.2a) |

**Key format (filled in):** `public` is `ed25519:` + the 32 raw bytes in
unpadded base64url. The key ID is the first 16 hex digits of the SHA-256
of the 32 raw bytes (`mIf1...` style IDs are avoided: an ID never starts
with `-`, so the CLI can take it as an argument).

**Where clients use it:**
- At **first install** from a publisher (no pin yet), the daemon fetches
  the proof file over HTTPS (networking-http-client, 1 MiB limit,
  certificate checked), and requires the release's signing key to be in
  `keys`. It **pins** the publisher's keys (decision: pin at first
  install), recorded in `state/trust.json`.
- On later installs and updates the pin decides; the daemon re-reads the
  proof at most daily to learn rotations and revocations, and the
  registry's `publishers[]` and `revoked.keys[]` tell it sooner. (As
  built, 2026-11-29: the details read it again in the background a day
  after its last try, recording whether it still proves the pinned keys
  and reading its further places, 3.2a; rotations and revocations are
  learned when a release is signed by a key the pin lacks, and from the
  index.)
- **The registry vouches** (decision, the owner after M1): when the proof
  location cannot be read (an air-gapped registry, a machine without
  internet), the keys and rotations the index lists for the publisher
  (`publishers[]`, signed with the index) take the proof file's place:
  the daemon pins them at first install, notes "the keys the registry
  <id> vouches for are used" in the job, and records which registry
  vouched (`appkatalog trust list` shows "vouched by <id>"). The proof
  location, when it answers, always comes first. A brand's or a fleet's
  policy may switch vouching off (`vouched: off`, 3.6; the owner, M2). Rotations the index
  carries are followed as the proof's are (each is signed by the old
  key); a key the index vouches for that no rotation reaches is a key
  change (3.3), as from the proof. Revocations reach the client through
  the index's `revoked.keys[]`.
- **Manual pinning stays an extra**: `appkatalog trust accept
  <publisher> <id>:ed25519:<key>` pins a key by hand (the key's ID is
  checked against the key), for a registry that vouches for no keys of a
  publisher or before a first install.

### 3.2a Further places and levels (decision: the owner, 2026-11-29)

A publisher may prove itself in several places, all serving the **same
publisher key**. No one grants this: a developer needs no gatekeeper, only
places it controls.

- **The list:** the proof file at the proof location (3.1) lists the
  further places in `also[]`, at most 16. Each is a domain (its proof file
  at `https://<domain>/.well-known/appkatalog.json`) or a forge account
  (`github.com/<user>`, `gitlab.com/<group path>`, `codeberg.org/<user>`:
  `appkatalog.json` in its repository `wellknown`, as 3.1), or a
  repository of a forge account (the owner, 2026-12-03:
  `github.com/<user>/<repo>`, `codeberg.org/<user>/<repo>`: the file
  `wellknown/appkatalog.json` in that repository at its default branch,
  `https://raw.githubusercontent.com/<user>/<repo>/HEAD/wellknown/appkatalog.json`,
  `https://codeberg.org/<user>/<repo>/raw/branch/HEAD/wellknown/appkatalog.json`;
  not on GitLab, whose group paths have no fixed depth, so a repository is
  not told from a subgroup). A repository counts as its account's
  controller (`github.com/codemodify/appkatalog` is `github.com/codemodify`),
  so one account serving two publishers' files (codemodify.net's in
  `codemodify/wellknown`, appkatalog.net's in `codemodify/appkatalog`)
  raises each of them once. Refused: an entry that is no domain, forge
  account or forge repository (a URL, a path on a domain, a bare forge,
  deeper paths), the publisher itself, an entry twice. A repository is
  never a publisher ID.

  ```json
  {
    "kind": "appkatalog/publisher",
    "schema": 1,
    "publisher": "codemodify.net",
    "name": {"en": "codemodify"},
    "url": "https://codemodify.net",
    "keys": [{"id": "f875f772645903f7", "public": "ed25519:Lzg_yLrsAh3cX9XHnVP0YaSN6PMdhRAqgDUTw8xzfuU", "added": "2026-11-10T00:00:00Z"}],
    "rotations": [],
    "revoked": [],
    "also": ["codemodify.com", "github.com/codemodify", "codeberg.org/codemodify"]
  }
  ```

  The publisher publishes **the same file** at every place (its `also[]`
  and `registries[]` are read only at the proof location).
- **What counts:** a place counts only when it serves a valid proof file
  naming the same publisher ID (`publisher` is the proof location's ID,
  not the place's) and listing each current key (not retired) of the
  proof location's file with the same public key. Its other keys are not
  read.
- **Count by controller:** the proof location counts as 1. A proven place
  adds 1 when its owner was not counted yet: subdomains of one
  registrable domain count once (`docs.codemodify.net` with
  `codemodify.net`), each forge account once (a GitLab group path by its
  top group; a forge's pages domain, `<user>.github.io`,
  `<user>.gitlab.io`, `<user>.codeberg.page`, is that account). Until
  goframework has a public suffix list (R419), a domain's owner is its
  last two labels: it can count too few (`a.co.uk` and `b.co.uk` once),
  never too many.
- **Only places the publisher controls** (the owner, 2026-11-29): its
  domains and forge accounts, one role per place. A registry's or a
  directory's listing (appkatalog.net's namespace for a hosted publisher)
  is never a place: places come only from the proof location's `also[]`,
  a path under a domain is refused there, and appkatalog.net is no
  publisher at all (no publisher key, no proof file: it lists and hosts),
  so it can be no one's place. The owner's setup: codemodify.net with
  github.com/codemodify, gold. A place lists every current key (strict),
  and no level is shown unless the proof location proves the keys.
- **Levels:** 1 owner **green**, 2 **gold**, 3 or more **platinum**. Only a
  publisher whose proof location proves its pinned keys (the details'
  "proven": read, a pinned key listed, no change waiting, none revoked) has
  a level. A listed place that fails (missing, unreachable, not a proof
  file, another publisher, a different key) adds nothing and is named
  with its reason in the details. **Levels never block an install:** a
  green publisher installs exactly as before.
- **Fetching (the daemon):** after each read of the proof location (the
  first install, a release by a key the pin lacks, and the details'
  background read), the places are read in the background with the proof
  location's limits (HTTPS with its certificate checked, 1 MiB, a minute),
  all at once; their results are kept with the pin in `state/trust.json`
  (`places[]`: `{place, checked, problem}`; a publisher not pinned yet: in
  memory). The proof location is tried again when the details are asked
  for a day after its last try (`tried`), and its places with it. The
  details never wait on the network.
- **The API:** `akapi.Publisher` carries `level` ("green", "gold",
  "platinum", or none), `proven` (owners counted) and `places[]`: `{place,
  url, state, same_as, problem, checked}`, state "proven", "same owner"
  (counted once, with `same_as`), "failed" (with `problem`) or "not
  checked".
- **The packager:** `appkatalog-packager key new --publisher ID --also
  PLACE` (repeated) writes `also[]`; `appkatalog-packager key proof FILE
  --also PLACE --drop PLACE` changes it in place; both (and `registry
  proof`, which takes `--also` too) print every location to publish the
  same file at. Registries, the store and directories read proof files as
  before (`also[]` passes their checks and is not used by them).
- **The UIs:** the details' Status line carries the level as a badge
  (Green, Gold, Platinum; its tip "Proven in N places"), and an "Also at"
  line per place gives its name, its open button and what it gave in plain
  words ("proven, read <date>", "proven, the same owner as <x>: counted
  once", "does not count: <why>", "not checked yet"). The CLI's `info`
  prints the level and the places; `trust list` a LEVEL column.

### 3.3 Pinning, rotation, revocation

- **Rotation** (decision: the new key signed by the old): the publisher
  adds a rotation statement `{kind: "appkatalog/rotation", publisher,
  from, to, to_public, at}` signed by `from`, marks the old key
  `retired`, and signs new releases with the new key. A client holding a
  pin on `from` follows the chain to `to` silently.
- **A change without a rotation** (the proof shows a key the pin can't
  reach by signed rotations): the daemon warns loudly (decision): a
  notification, a red strip in the app's row and details ("The
  publisher's key changed without a signed rotation. This can mean the
  publisher lost its key, or that someone else took over its proof
  location."), and **updates from that publisher stop** until the user
  accepts the new key in the details window (or `appkatalog trust accept
  <publisher> <key>`). Installed versions keep running. A brand may forbid
  accepting (`key_change: "refuse"`). (Decision, the owner's answer 6.)
- **Revocation** (decision: listed in the signed index): the publisher
  lists the key under `revoked` with `compromised_since`; the registry
  copies it into its index. A release signed by a revoked key is refused
  when the registry **first saw** it (`registry.seen`) at or after
  `compromised_since` (filled in: a thief can choose any `published` date,
  but not when the registry first saw the upload). Installed versions so
  affected are flagged like revoked versions (below).
- **Revoked versions** (decision: "a version or publisher key marked
  dangerous; clients warn and offer removal"): the row turns red with the
  reason and a "Remove" button; never removed without the user's say. A
  fleet may make removal automatic.

### 3.4 What is signed: the bytes

Every signed object in appkatalog is signed the same way (filled in):

```
message   = "appkatalog/" + purpose + "/v1\n" + canonical(signed)
signature = Ed25519(private key, message)              (crypto/ed25519)
stored as {"key": "<key id>", "sig": "<64 bytes, standard base64>"}
```

- `canonical` is **RFC 8785 (JSON Canonicalization Scheme)**: members
  sorted, no spaces, minimal string escapes, UTF-8. Go 1.27 has it as
  `encoding/json/v2`'s `jsontext.Value.Canonicalize`; signed documents
  have no floating-point numbers, so every writer agrees byte for byte.
- `purpose` keeps a signature for one thing from being replayed as
  another: `app`, `release`, `approval`, `index`, `registry-keys`,
  `rotation`, `brand-config`, `fleet-policy`, `upload`, `download` (a
  file of appkatalog's own on appkatalog.com/dl, section 1.1a).
- **One signature per release** (decision): over the release record.
  The app record has its own (app-level texts can be fixed without
  re-signing every version).
- Readers verify the `signed` member as received, then decode that same
  member: nothing outside it is trusted, and nothing is re-serialised from
  structs before verifying.

Worked example, from registry-examples/: version 2026.11.18's message is
`"appkatalog/release/v1\n"` followed by the canonical form of
`versions[1].release`; its signature `versions[1].signature` verifies with
the key `keys[0]` of the proof file. The scratch generator that made the
examples verifies every signature in them.

### 3.5 Registry keys, the index signature, approvals

**A registry has an offline root key and online keys** (decision, the
owner's answer 7):
- the **root key** is the registry's identity: given when a user adds the
  registry (`appkatalog registry add <url> --key <id>:<public>`), baked
  into a brand, or pinned at first use with a warning (TOFU) when neither
  is given. It is kept offline and signs only the **keyring**;
- the keyring (`{kind: "appkatalog/registry-keys", registry, root,
  index[], approval[], issued, expires}`, a year) names the **index keys**
  (sign `index.json`, online on the store server or the company's build
  machine) and the **approval keys** (sign approvals);
- a stolen index key is replaced by a new keyring without changing what
  users trust: a store-server compromise is recovered without every user
  re-trusting appkatalog.net.

**The index signature** (decision: signed with a timestamp and an
expiry): `signatures[]` over `signed` with purpose `index`, by a key of
the keyring. A client checks, in order: the keyring's signature by the
pinned root; the keyring not expired; the index signature by an index key;
`expires` in the future; `serial` not lower than the last accepted;
`registry.id` the one configured. Any failure keeps the last good copy
and marks the registry "not refreshed: <why>".

**Approvals** (decision: optional curator approval signatures; approval
adds the store's signature): `{signed: {kind: "appkatalog/approval",
registry, app, version, release_sha256, at}, signature}` with purpose
`approval`, by an approval key of that registry's keyring.
`release_sha256` is the SHA-256 of the release record's canonical bytes,
so an approval covers exactly what the publisher signed.

### 3.6 Policy: which keys a user or a brand trusts

The **install policy** (decision: each user or brand sets which keys it
trusts; the default for appkatalog.net: any validly signed version
installs, approval shown as a badge):

| setting | values | appkatalog.net edition default |
|---|---|---|
| `install` | `signed`: a valid publisher signature is enough; `approved`: also an approval by a trusted approval key | `signed` |
| `approval_keys` | approval keys trusted beyond each registry's own (a company's curators) | none |
| `user_registries` | may the user add registries | yes |
| `key_change` | `ask` (the user may accept a key change) or `refuse` | `ask` |
| `vouched` | `fallback`: when a publisher's proof location cannot be read, the keys the registry vouches for are used (3.2); `off`: never (a brand's or a fleet's choice; the owner, M2) | `fallback` |
| `http_mirrors` | allow `http://` mirrors | no |
| `yanked` | `refuse` or `allow-explicit`: installable only when asked for explicitly, from the CLI only (`appkatalog install <app>@<v> --allow-yanked`; decision, the owner's answer 19); the GUI, the TUI and the WUI never offer a yanked version | `allow-explicit` |
| `max_unpacked` | a cap on any one archive's unpacked size (`max_unpacked_mb` in the user's settings; MB, the owner M2) | 16 GB |

Precedence (filled in): fleet policy, then the brand's signed config,
then the user's settings; a lower level can only make it stricter.

### 3.7 Threats and answers

Every hole of agoratool's review (its section 3.6) and the main others:

| # | threat | answer |
|---|---|---|
| 1 | agoratool: the daemon's token in every HTML page; DNS rebinding reads it | no token in any page (decision); the daemon has no TCP port by default (unix socket / named pipe + user-only token file, app-spec transport); the WUI's server checks `Hosts` and `Origins`, signs in with `Launch` (a one-time link exchanged for an HttpOnly SameSite=Strict cookie) and passes the WebSocket on to the daemon's socket |
| 2 | agoratool: SVG screenshots run on the daemon's origin | pictures are decoded and re-encoded to PNG by the daemon; SVG is rasterised (graphics-svg), never served (decision); the page has a strict CSP (`PagePolicy`: no inline script, `img-src 'self'`) |
| 3 | agoratool: path traversal from `version`, `shim`, `launcher_per_os` | strict slugs and safe paths (2.3), checked by the daemon on every registry-supplied string, before any use; vfs-source-disk refuses escapes again; shims are a copied program, never generated scripts, so nothing from a manifest is ever pasted into code |
| 4 | agoratool: archive symlinks escaping, no size limit (bombs) | extraction through vfs into a disk FS rooted at the staging folder (os.Root: nothing written leaves it); links only relative and resolving inside the version folder; `MaxUnpacked` = the signed `unpacked` size (and the policy cap), `MaxEntries` 200 000, the download capped at the signed `size` (5.2) |
| 5 | agoratool: no integrity: checksums dropped, `http://`, `file://` from a remote registry | SHA-256 and size of every file, always (decision), checked before anything is unpacked; publisher signatures; `file://` only for local registries (2.3) |
| 6 | agoratool: `curl -k` bootstrap | signed downloads over HTTPS, OS packages (1.1) |
| 7 | agoratool: registry tokens in plain text, 0644; name squatting | the store has no developer tokens: the signature is the login (decision); curator tokens stored as SHA-256 digests, 0600 (vfs-statefile), compared in constant time; names are per publisher ID, which is proved, so nobody can squat another's namespace |
| 8 | agoratool: XSS through a registry URL in the page | registry names come from the signed index and are rendered as text; the page builds DOM with `textContent`, never HTML strings; markdown goes through codecs-text-markdown's safe HTML, inserted under the CSP |
| 9 | agoratool: silent name shadowing between registries | identity is the full app ID; the same ID from two registries is one app (6.3); different publishers can't share an ID |
| 10 | a registry serves an old index (rollback, freeze) | `serial` never goes down; `expires` (default 7 days) |
| 11 | a mirror or CDN serves a different file | SHA-256 and size from the signed release record |
| 12 | a registry alters a release (adds autostart, a URL handler, another command path) | everything but URLs is in the publisher-signed record (2.3) |
| 13 | a registry invents a publisher | the client checks the proof location itself at first install (3.2); only when the proof location cannot be read does it take the keys the registry vouches for (the owner's decision after M1: an air-gapped registry is trusted for its publishers, as its root key was given), and the pin records which registry vouched |
| 14 | a publisher's key is stolen | revocation with `compromised_since` against the registry's `seen` time; the key-change warning |
| 15 | a proof location is taken over (expired domain, deleted GitHub account re-registered) | the pinned key: a new key without a rotation signed by the old one stops updates until the user accepts, and warns (3.3); new users of that publisher are not protected (a limit of proof locations) |
| 16 | a malicious app (signed by its real publisher) | out of scope for signatures; curator approval (`install: approved`) for brands that need it; revoke with warning; the permissions shown before install; no install scripts (decision) |
| 17 | a desktop entry hijacks a common file type or scheme | `default: "ask"` only; http/https/file and the like can't be claimed (2.3) |
| 18 | one app's shim replaces another's or a system command | shims live only in appkatalog's own bin folder; a command name owned by another installed app is refused (5.4) |
| 19 | a remote attacker on the network reaches the daemon | no port unless remote access is turned on (4.4): then TLS, tokens, and the client pins the certificate |
| 20 | a user swaps a branded edition's registry | the brand's registries and keys are baked in or in a config signed by the brand key (decision) |
| 21 | a malicious picture or archive attacks a parser | Go decoders with pixel and size limits (codecs-image-webp `MaxPixels`, the archive limits), fuzzed in the framework |
| 22 | denial of service by a slow or dead registry | each registry refreshed on its own goroutine with timeouts (`AttemptTimeout`, `Timeout`); the UI reads the daemon's cached state, never waits on the network (agoratool held a mutex for 30 s) |
| 23 | a stale or truncated download reused | the cache is named by SHA-256 and verified before use; `Download` writes `.part` and renames only when whole and checked |

---

## 4. The daemon (appkatalogd)

### 4.1 State on disk

Per user (decision: the same on every OS, and the same for **every
edition, brands included** (the owner's answer 8): one machine, one set
of apps; a brand's name shows only in the UI). The suite's one layout
(the owner, 2026-11-26): `~/.appkatalog` keeps only what must stay at a
stable path, the state and the cache are in the suite's data folder,
the config files in `~/.config/appkatalog`:

```
~/.appkatalog/                         (%USERPROFILE%\.appkatalog on Windows): the stable paths
  bin/                                 the shims (+ appkatalog-shim itself); on PATH
  apps/<publisher id>/<name>/          the paths the shims, desktop entries and launches name
      <version>/                       exactly the archive's content (decision)
      .appkatalog/                     appkatalog's own files for this app (a version can't start with ".")
          active                       one line: the active version
          commands.json                {"<version>": {"<command>": "<path for this OS>"}}
  shims/<command>                      one line: the app ID owning that command (read by the shim, 5.4,
                                       with the standard library alone, beside bin/: no other place to find)
  staging/<job id>/                    unpacking; removed on success, failure and at start (beside apps/:
                                       an unpacked version is renamed into apps/, one file system)
~/.data/appkatalog/                    (vfs-source-disk UserPlaces("appkatalog").Data)
  state/
      installed.json                   apps, versions, active, owners of command names, policies, desktop entries made
      registries.json                  the user's registries, order, on/off, pinned root keys, last serials
      trust.json                       pinned publisher keys, accepted key changes
      settings.json                    the user's settings
      pins.json                        folders known to hold pin files (for the UI, 4.6)
      remote/, fleet.json, brand-config  the remote's certificate and key, the fleet's, the brand's config
      jobs/                            journals of unfinished jobs (resumed at start)
      log/                             the daemon's log (logging-config, rolling file)
  cache/
      registries/<registry id>/        index.json, listing.json, manifests (validators kept, Conditional)
      downloads/<sha256>.<ext>         archives by content; .part while downloading
      media/<sha256>.png               re-encoded pictures
~/.data/appkatalog-gui/                the GUI's desktop-web folder (profile, desktop-web-window.json);
                                       a brand's ~/.data/appkatalog-gui-<brand id>
~/.config/appkatalog/                  config files (appkatalog-gui.json, ...)
```

- **The move (2026-11-26)**: appkatalogd, at its start and before
  anything reads them, moves the folders of the layout before (all in
  `~/.appkatalog`): `state/shims` to `shims`, `state` to the data
  folder's `state`, `cache` to its `cache`; appkatalog-gui moves
  desktop-web's folder for its origin (`~/.data/desktop-web/
  appkatalog.invalid`) to `~/.data/appkatalog-gui`. Each folder moves only
  when its new place does not exist (never overwritten), by a rename,
  else a copy keeping the permissions and the old folder removed after;
  one log line names what moved. Until the daemon has run, the shim
  still reads `state/shims`. `appkatalog doctor` lists the folders and
  an old one left beside a moved one.

- Every state file goes through **vfs-statefile** (atomic, fsynced; a
  corrupt file moved aside). Files 0600, folders 0700 (agoratool forced
  0644).
- **The socket and the token file** live in the session's runtime folder
  (vfs-source-disk `UserPlaces("appkatalog").Runtime`: `$XDG_RUNTIME_DIR/
  appkatalog` on Linux and the BSDs, the temp folder elsewhere), as every
  suite daemon's (filled in: decisions.md says one folder for "apps, cache,
  state, bin", and a socket can't live in a synced or network home).
  `~/.appkatalog` is the owner's decision (answer 8) for the apps and
  their shims; since 2026-11-26 appkatalog's own state and cache follow
  the suite's `~/.config/<app>` + `~/.data/<app>` standard.
- `bin` on PATH (decision: by appkatalog's own setup): Linux and the BSDs
  `~/.config/environment.d/appkatalog.conf` (systemd sessions) and a
  marked block in `~/.profile`; macOS `~/.zprofile` and `~/.profile`;
  fish `~/.config/fish/conf.d/appkatalog.fish`; Windows the user's `Path`
  in `HKCU\Environment` (read and written as a list, never through
  `setx`, which cuts at 1024 characters), with `WM_SETTINGCHANGE`
  broadcast. `appkatalog doctor` says whether the current shell sees it.
  (Gap R305, section 11.)

**System-wide** (decision: administrators only, every user sees and runs
them; OS standard places):

| OS | apps | shims |
|---|---|---|
| Linux, BSDs | `/opt/appkatalog/` (same layout) | `/usr/local/bin` (filled in: each shim a hard link or copy, owned by the installed-app record, refused if a file of that name exists that appkatalog didn't make) |
| macOS | `/Library/appkatalog/` | `/usr/local/bin` |
| Windows | `%ProgramFiles%\appkatalog\` | `%ProgramFiles%\appkatalog\bin`, added to the machine `Path` |

The state and the cache (the same split, 2026-11-26) in the machine's
data and cache folders, vfs-source-disk `SystemPlaces("appkatalog")`:
`/var/lib/appkatalog/state` and `/var/cache/appkatalog` on Linux,
`/var/db/appkatalog/state` and its cache on the BSDs, `/Library/
Application Support/appkatalog` on macOS, `%ProgramData%\appkatalog`
(its `state`, its `Cache`) on Windows; the data folder 0755 (every
user's daemon reads `state/everyone.json`). A root given (`--root`,
`APPKATALOG_SYSTEM_ROOT`: tests, an image) keeps them under it, unless
`APPKATALOG_SYSTEM_DATA` names the data folder.

The system daemon (`appkatalogd --system`, a system service) owns these;
its socket admits administrators only (app-spec clienthost `Admit` with
the peer's credentials: uid 0 or the `wheel`/`sudo`/`admin` group;
Windows the Administrators group). Every user's daemon reads the system
state (read only) and lists system installs as "installed for everyone".

### 4.2 The API

Transport (decision): goframework's app service. The daemon is an
`app-as-service-w-plugins` program; its clients connect through app-spec
kit/clienthost at `unix://<runtime>/appkatalogd.sock` (a named pipe on
Windows), let in by `LocalSockets`, the token file 0600 for the cases
the protocol needs one. Clients start it with app-plugin's `ensure` (+
`ensure/userservice`). The CLI, the TUI and the GUI/WUI servers are Go
clients; the page uses app-client-typescript through its server (6.1).

The API is one Go interface, `akapi.Katalog` (filled in), with stubs made
by app-plugin's `stub` (Go and TypeScript) and a drift test, as
office-calculator's calcapi. Calls:

| call | does |
|---|---|
| `Catalogue(filter)` | the merged list (6.3): rows with ID, title, summary, publisher, icon URL (daemon-served PNG), registries listing it, latest per subscribed channel, installed versions, active version, update available, approved, yanked/revoked marks, download size for this platform, current job |
| `App(id)` | the details: app record (texts in the user's language with English fallback), versions (state each: active, installed, available, yanked, revoked; channel; date; size; approved; notes as safe HTML and as markdown for the TUI), policy, channel, source registry, publisher key state, data folders and their size, pins known |
| `Install(id, version or channel, scope)` | a job; version empty = the subscribed channel's latest |
| `Update(id)`, `UpdateAll()` | jobs; skip held apps |
| `Remove(id, version, deleteData)` | a job; version empty = the whole app |
| `SetActive(id, version)` | switch instantly (no download) |
| `SetPolicy(id, mode, holdVersion)` | `notify` (default), `auto`, `hold` (decision) |
| `SetChannel(id, channel)`, `SetSource(id, registry)` | channel subscription; which registry updates follow |
| `Registries()`, `AddRegistry(url, rootKey)`, `RemoveRegistry`, `EnableRegistry(id, on)`, `MoveRegistry(id, position)`, `Refresh(id?)` | registries |
| `Settings()`, `SetSettings(...)` | the user's settings (4.5) |
| `Jobs()`, `Cancel(job)` | jobs and their state |
| `Trust()`, `AcceptKey(publisher, key)`, `ForgetPublisher(publisher)` | pinned keys |
| `Pins()`, `Pin(dir, id, version)`, `Unpin(dir, id)` | folder pins (4.6) |
| `Storage()`, `ClearCache()` | sizes, the download and picture cache |
| `Doctor()` | checks: PATH, service, registries, disk space, clock |
| `EnsureEdition()` | (2026-11-30) starts the installs of what App Katalog's own desktop UI needs here and has not (its runtime, 2.5, 1.1b), or gives the ones running; none when nothing is missing. Rows carry `runtime`, `needed_by`, `requires`; `Install` takes `for` (a runtime installed for an app), `Remove` takes `leaving` (`appkatalog uninstall`) |
| `Remote...`, `Fleet...` | 4.4, 4.7 |

**Events** (app-spec notifications; the newest-state channel for
progress, so a slow UI gets the latest state, not a backlog):

| event | carries |
|---|---|
| `job` | `{id, app, version, kind, phase, done, total, error}`; phases (decision, from agoratool): `queued`, `resolve`, `download`, `verify`, `unpack`, `link`, `done`, `failed`, `cancelled` |
| `catalogue` | the rows that changed (never a full reload: the UIs patch rows in place, decision "no page reloads") |
| `updates` | the number of apps with an update (the toggle's count, the title-bar button, the tray badge) |
| `notice` | something to tell the user: updates available, installed, failed, key changed, revoked |
| `registry` | a registry's state: refreshed, failed (why), expired |

**Jobs** run under **flow** (structured concurrency, cancel through the
context): one job at a time per app (later jobs for it queue), at most 3
downloads at once (decision, answer 20). A job's journal in `state/jobs/`
lets a download resume after a restart; staging is always started again.

### 4.3 Refreshing and updates

- Registries are refreshed at start, then every 6 hours (decision,
  answer 20; Settings changes it), and on demand. Each refresh: index (Conditional
  validators), then only the manifests whose hash changed, then
  listing.json if changed. Each registry on its own goroutine; one dead
  registry delays nothing (threat 22).
- Per app (decision): **notify** (default): the row shows the update, the
  count grows, the tray badge and a notification; **auto**: the daemon
  installs it, switches, and notifies "installed"; **hold**: nothing
  newer is offered until the hold is lifted.
- (filled in, from Toolbox) Making an older version active asks "Keep
  using 2026.11.01? Updates won't be offered until you change it" and, on
  yes, sets `hold`; the details window shows it with one button to undo.
- **Old versions are kept until the user removes them** (decision). The
  details window's Versions tab shows each with its size; the storage
  footer (6.2) shows the total.
- An app whose registry is off, gone or expired stays installed and
  listed ("source unavailable: no updates"), never hidden (agoratool
  glitch).

### 4.4 Remote access (decision: opt-in, TLS, authenticated, off by default)

- `appkatalog remote enable --listen 0.0.0.0:7443` adds a `wss://`
  listener (app-spec transport/websocket, TLS from transport/tls). The
  certificate: files given, ACME (networking-acme) when the machine has a
  public name, or (filled in) a self-signed one the daemon makes, whose
  SHA-256 fingerprint the user is shown to give to the other side.
- Each remote client has its own token (`remote token new --name laptop
  --role manage|view`), shown once, stored as a SHA-256 digest. Roles
  (filled in): `view` reads; `manage` also installs, updates, removes.
- The other side (decision, the owner's answer 16): first the CLI and the
  TUI, `appkatalog --daemon wss://host:7443 --token-file f --fingerprint
  sha256:...` (`appkatalog-tui` takes the same flags). The GUI gets a
  "Connect to..." entry in its Settings later; until then it manages the
  local machine only.
- Remote clients never get pages or files: the API only.

### 4.5 Settings (the user's, `state/settings.json`)
Language, theme (Light/Dark), check interval, default policy for new
installs, default channel, notifications on/off per kind, http mirrors
(when the brand allows), tray at login (asked), parallel downloads, the
cache size cap (decision, answer 20: 2 GiB; filled in: oldest archives
first).

### 4.6 Folder pins (decision: a small file in a folder picks the version the shim runs there)

The file **`.appkatalog-pins`** (decision, the owner's answer 9), UTF-8
text, one `<app> <version>` per line:

```
# app ID                          version
codemodify.net/commander          2026.11.01
github.com/acme/cli-search        1.4.0
```

- One pin per line: the full app ID (no short form, 3.1), spaces or
  tabs, a version. `#` starts a comment. At most 64 KiB. The name is the
  same in every edition, brands included (8.5).
- **How the shim resolves** a command `X` started in folder `D`:
  1. `bin/X` reads its own name (`X`, `X.exe` -> `X`); it finds the app
     owning `X` in `shims/X` (one line: the app ID; `state/shims/X` before
     the move, 4.1);
  2. it walks up from `D` to the root (stopping at 64 levels) reading
     `.appkatalog-pins`; the first file naming the app wins;
  3. without a pin: `apps/<id>/.appkatalog/active`;
  4. it reads `apps/<id>/.appkatalog/commands.json` for that version's
     path of `X`, and runs it with the same arguments, environment and
     working folder. POSIX: `syscall.Exec`. Windows: a child in the same
     console, the shim waiting, Ctrl+C left to the child, the child's exit
     code returned, the child in a job object so it ends with the shim
     (filled in).
  5. A pinned version that isn't installed: exit 127 and
     `commander: version 2026.11.01 is pinned in /home/me/site/.appkatalog-pins
     but not installed. Install it: appkatalog install codemodify.net/commander@2026.11.01`.
     The shim never touches the network or the daemon, and nothing
     downloads a pinned version by itself (decision): the user runs the
     install command.
- `APPKATALOG_PINS=off` in the environment skips step 2 (for scripts).
- `appkatalog pin <app> <version> [<dir>]` writes the file and records
  the folder in `state/pins.json`, so the details window can list "pinned
  to 2026.11.01 in ~/site" and removing a pinned version warns. Pin files
  written by hand work the same, the UI just doesn't know them.

### 4.7 Client mode (fleet)

A daemon enrolled in a fleet (section 10) keeps one outgoing `wss://`
connection to the fleet server (it works behind NAT; filled in), fetches
the signed policy, applies it (required installs, pins, allowed lists,
update windows), and reports what is installed and what failed. The UIs
show "Managed by ACME IT" in Settings and mark what the policy decides
("required by your organisation", greyed Remove). **Only the system
daemon enrols** (decision, the owner's answer 15): an administrator
enrols the machine; a per-user daemon refuses `fleet join` and (filled
in) applies the machine's policy (`user_installs`, allow, deny), which it
reads from the system state (4.1).

---

## 5. Install, update, remove

### 5.1 The pipeline (decision), step by step

```
resolve -> download -> verify -> unpack (staging) -> move -> link -> switch & record
```

1. **resolve** (`phase: resolve`)
   - Take the app's manifest from the cached registry (refresh first when
     the index is older than 10 minutes, filled in). Check the index chain
     (3.5): keyring, signature, expiry, serial. Check the manifest's
     SHA-256 against the index.
   - Pick the version: the one asked, or the subscribed channel's highest
     `seq` (a channel includes every more stable channel, decision) that
     isn't yanked or revoked, isn't held back, and runs here:
     `runtime.GOOS/GOARCH` present and `min_os` met. `min_os` is compared
     with the running OS's version (system-info-all's `OS()`) element by
     element as numbers (xtend-strings' `NaturalCompare` does this).
   - Policy: fleet allow/deny; the brand's and user's `install` rule.
   - Validate every string of the release record (2.3).
   - **System libraries** (the owner, 2026-11-26): each of the release's
     `system_libraries` for this platform is looked for in the system's
     library folders (Linux: `LD_LIBRARY_PATH`, `/etc/ld.so.conf` and its
     includes, musl's `/etc/ld-musl-*.path`, the multiarch folders,
     `/lib64`, `/usr/lib64`, `/lib`, `/usr/lib`, `/usr/local/lib`; FreeBSD
     those and the ports' ldconfig folders; OpenBSD `/usr/X11R6/lib`;
     NetBSD `/usr/pkg/lib`; macOS `DYLD_LIBRARY_PATH`, Homebrew's,
     MacPorts', `/usr/lib`; Windows System32 and `PATH`), then in the
     library's own `folders` (2.3), their variables filled in, each
     absolute or left out. One missing:
     the install is **refused**, saying which and the exact command for
     this system's package manager (Linux by `/etc/os-release`'s `ID` and
     `ID_LIKE`, then the managers on `PATH`; the BSDs' own; macOS
     MacPorts (`/opt/local/bin/port`, `sudo port install`) first on an
     Intel Mac, where Homebrew has no bottles any more, Homebrew
     (`/opt/homebrew/bin/brew`, `/usr/local/bin/brew`) first on Apple
     silicon, the architecture's own shown when neither is found;
     Windows winget, else Chocolatey): "Video needs libmpv
     (libmpv.so.2), which this system does not have. Install it with:
     sudo apt install libmpv2, then Retry." (without a package for this
     manager: "Install it with the system's package manager, then
     Retry."). appkatalog never runs it and never asks for sudo. The
     rows carry the same (`Row.Needs`, looked for at most once a
     minute); the job's Retry, or the details window's Retry, installs
     again, looking again.
   - Already installed and complete (the version folder and its record)?
     Skip to **switch**.
2. **download** (`phase: download`, `done`/`total` bytes)
   - The cache first: `cache/downloads/<sha256>.<ext>` present and its
     SHA-256 verified: use it.
   - Else the URLs in order (decision: mirrors in order), through
     networking-http-client `Download(..., MaxBytes(size),
     Checksum(sha256.New(), sum), Progress(...), Resume(...))`: resumes,
     refuses a body past `size`, renames only when whole and matching. A
     mirror that fails or gives the wrong bytes: the next one. All failed:
     the job fails, naming each URL and why.
3. **verify** (`phase: verify`) (decision: nothing unpacked before)
   - the release record's signature by a key the publisher pin (or, at
     first install, the proof location) accepts; not revoked (3.3);
   - the approvals the policy asks for;
   - the archive's SHA-256 and size (again, from the cache file);
   - the app record's signature (texts shown come from it).
4. **unpack** (`phase: unpack`)
   - Into `staging/<job>/` through vfs: the archive opened with
     vfs-source-archive-tar (xz told from the bytes, codecs-compress-xz)
     or vfs-source-archive-zip with `MaxEntries(200000)` and
     `MaxUnpacked(unpacked)` (the signed size, never above the policy
     cap); copied by vfs-operations `Copy` into vfs-source-disk opened at
     the staging folder (os.Root: nothing written leaves it).
   - **Links**: hard links inside the archive kept; symlinks kept only
     when relative and resolving inside the version folder, otherwise the
     job fails (a filter today, gap R307). Devices, FIFOs, sockets: refused.
   - **Modes**: files 0644 or 0755 (executable bit kept), folders 0755;
     setuid, setgid and sticky dropped (gap R307).
   - **Names**: refused when not a safe path (2.3), when two names differ
     only by case, or (on Windows) reserved.
   - (filled in) **One top folder is stripped** when the archive holds
     exactly one folder and nothing else (agoratool's packages have
     `<name>/`); otherwise taken as is.
   - Every command path of the release exists in the staging tree and is
     a regular file (executable on POSIX), or the job fails ("the
     archive has no bin/commander-gui": agoratool's dead-shim case).
   - Free disk space is checked first: `unpacked` plus 10 %.
5. **move**: one rename of the staging tree to `apps/<pub>/<name>/<version>/`
   (same file system, atomic). A version folder already there with no
   record (a crash) is moved aside and removed first.
6. **link** (`phase: link`)
   - shims (5.4), `commands.json` entry;
   - desktop entries (5.5) for the commands that have them, only for the
     active version (they point at the shim, so they follow switches);
   - file types and URL handlers registered; defaults only when the user
     said yes in the install dialog;
   - autostart only when the user said yes (decision: asked first).
7. **switch & record**: write `active` (atomic), then `installed.json`.
   An install of a not-newest version doesn't switch unless asked (CLI
   `--use`, the Versions tab's "Install and make active").

**Failure handling** (decision: any failure removes staging and leaves
the previous state intact):

| failure at | what is undone | state after |
|---|---|---|
| resolve | nothing to undo | as before; the error says why (no build for this platform; OS too old: "needs Windows 10.0.19041, this is 10.0.17763"; not allowed by policy) |
| download | `.part` kept for resume unless the checksum failed (then removed) | as before |
| verify | the cached archive removed if its hash is wrong | as before; signature failures are notices (they may be attacks) |
| unpack | staging removed | as before |
| move | staging removed | as before |
| link | the shims and entries this job made removed, the version folder removed | as before |
| switch/record | the previous `active` written back | as before |
| crash anywhere | at start: staging removed, half-made version folders (no record) removed, journals resumed (downloads only) | as before the job |
| cancel | as the phase's failure | as before |

### 5.2 Limits (filled in values; the 16 GiB cap confirmed by the owner, answer 20)
| limit | value |
|---|---|
| download | the signed `size`, exactly |
| unpacked | the signed `unpacked`; never above the policy cap (16 GiB default) |
| entries | 200 000 per archive |
| path | 1024 bytes; 255 per element; depth 64 |
| index / listing / manifest | 4 MiB / 32 MiB / 4 MiB |
| picture | 1 MiB icon, 8 MiB screenshot, 4096x4096 |
| proof file | 1 MiB |

### 5.3 Update, switch, remove
- **Update** = install the newer version beside the old, then switch
  (decision: versions side by side). A running app keeps its files; the
  next start runs the new version.
- **Switch** (`SetActive`): writes `active`, rewrites desktop entries if
  menu titles or icons differ between versions. No download.
- **Remove a version**: refused while it is active and others are
  installed until the user picks the next active one (the UI asks; the
  CLI picks the highest `seq` installed and says so). Its folder is
  removed; shims stay while any version remains.
- **Remove the app**: every version, shims, desktop entries, file type
  and URL registrations, autostart, `apps/<pub>/<name>/`. **Data**
  (decision): the dialog offers "Also delete its data (240 MB:
  ~/.config/commander, ~/.data/commander)", off by default; the sizes are
  measured when the dialog opens.
- A version running while removed: POSIX removes it anyway (the process
  keeps its files); Windows can't delete running executables: the daemon
  moves the folder to `staging/trash-<id>` and deletes it at next start
  (filled in).

### 5.4 Shims (decision)
- One program, `appkatalog-shim`, placed in `bin/` once. Each command is a
  **hard link** to it (`bin/commander`, `bin/commander.exe` on Windows), or
  a copy where hard links fail (another volume, FAT).
- `shims/<command>` holds the owning app's ID (one line), read by the
  shim (4.6).
- A command name is owned by one app. Installing an app whose command
  another installed app owns is refused, naming both, unless the user
  chooses "let codemodify.net/commander take `commander`" (the other app
  loses that shim). A file in `bin/` appkatalog didn't make is never
  overwritten.
- Updating appkatalog-shim itself replaces `bin/appkatalog-shim` and
  relinks every command (Windows: rename the old aside first, since a
  running exe can be renamed but not overwritten).

### 5.5 Desktop integration per OS (decision: menu, icons, file types, URL handlers, autostart, all declared)

Every entry is named `appkatalog-<publisher-slug>-<name>-<command>` (the
publisher ID with `/` and `.` as `-`), so it's unique and appkatalog can
always find and remove its own. Each points at the **shim**, so a switch
needs no rewrite.

| | Linux and the BSDs | Windows | macOS |
|---|---|---|---|
| menu entry | `~/.local/share/applications/<id>.desktop` (`Exec=<shim> %U`, `Icon=<id>`, `Categories`, `Terminal`, `Comment`, translations as `Name[de]=`) | Start menu shortcut `%APPDATA%\Microsoft\Windows\Start Menu\Programs\<brand>\<title>.lnk` (system: `%ProgramData%\...`), icon from a generated `.ico` (codecs-image-ico) | a small `.app` bundle in `~/Applications/<brand>/<title>.app` (system: `/Applications/<brand>/`), its executable a hard link to the shim (a symbolic link where a hard link fails; a small script where the command runs in Terminal) with the command name in `Info.plist`, an `.icns` icon; an entry with no menu entry (only file types, URL schemes or autostart) has its bundle hidden in `~/Library/Application Support/<id>/` (system: `/Library/Application Support/`) |
| icon | `~/.local/share/icons/hicolor/<size>/apps/<id>.png` (16 to 512 from the release icon) | `<id>.ico` in `%LOCALAPPDATA%` (system: `%ProgramData%`), as system-desktop-entries keeps it | `.icns` in the bundle |
| file types | a shared-mime-info package `~/.local/share/mime/packages/<id>.xml`, `MimeType=` in the entry, `update-mime-database` and `update-desktop-database` when present; defaults in `~/.config/mimeapps.list` only when the user said yes | `HKCU\Software\Classes\.<ext>\OpenWithProgids` + a ProgID `appkatalog.<id>`; RegisteredApplications/Capabilities so it shows in Default apps (Windows asks the user for defaults itself) | `CFBundleDocumentTypes` in the bundle's Info.plist, registered with LaunchServices (`lsregister`) |
| URL handlers | `x-scheme-handler/<scheme>` in the entry; default only when said yes | `HKCU\Software\Classes\<scheme>` with `URL Protocol` | `CFBundleURLTypes` |
| autostart | `~/.config/autostart/<id>.desktop` | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` | a LaunchAgent in `~/Library/LaunchAgents/<id>.plist` |
| system scope | `/usr/local/share/applications`, `/usr/local/share/icons`, `/etc/xdg/autostart` | `HKLM`, `%ProgramData%` Start menu | `/Applications`, `/Library/LaunchAgents` |

All of it is goframework's system-desktop-entries (R304, built
2026-11-19): appkatalog's `internal/desktop` makes one entry per command
with a menu entry, file types, URL schemes or an autostart (its ID the
name above, `Exec` the shim, the edition's name as the Start menu's and
Applications' group), calls `SetDefault` only for the types and schemes
the person said yes to, and removes by ID. Where the system leaves
defaults to the person (Windows' file types, macOS) the install's job
says so (a note the UIs show). The entries list an earlier appkatalog
kept (its files' paths) is removed once, file by file.

macOS notes: files downloaded by Go carry no quarantine attribute, so
Gatekeeper does not stop unsigned apps launched through the shim; the
store's review and the permissions shown are the protection there (open
question 18).

---

## 6. The UIs

### 6.1 One page for the GUI and the WUI (decision)

- One web page (TypeScript, its own build, embedded in both programs) is
  the whole UI. **appkatalog-gui** shows it in a desktop-web window (thin
  renderer: the system's web engine, about 9 MB) with the tray,
  notifications and native dialogs (decision). **appkatalog-wui** serves
  it to a browser.
- The page talks to the daemon with app-client-typescript over a
  WebSocket to **its program's own loopback server**, which passes it to
  the daemon's **pages socket** (built in M2): `appkatalogd-web.sock`
  beside `appkatalogd.sock` in the runtime folder, an HTTP server on a
  Unix socket taking WebSockets (app-spec's `Clients.Handler`,
  `LocalHandler`), so the daemon still opens no TCP port. The page's
  server checks Hosts, Origins and the session first, then passes the
  WebSocket on without the browser's Origin and cookie (the daemon takes
  it as a local, non-browser client). The server also serves
  `/media/<sha256>.png` (the daemon's `Media`) and `POST /open` (the UI's
  process starts the app's shim, never the daemon). Code:
  `internal/pagesrv`, the page `web/` built into `internal/page`. The server: networking-http-server `Page` (the embedded files),
  `Hosts(LoopbackNames)`, `Origins`, `SecurityHeaders(PagePolicy)`,
  `Launch` (sign-in by the program's one-time link, then a cookie).
  - The **GUI** uses none of this server. Decision (the owner's answer 11), built 2026-11-19 with R309 and
    R338: the GUI has no loopback server and no port. desktop-web serves
    the page's files itself at the app's origin
    (`https://appkatalog.invalid`; `desktop-web://appkatalog.invalid` on
    WebKit) from gui/files.go: the page, the web fonts, the mark, the
    brand's logo and the daemon's pictures (`media/<sha256>.png`, asked of
    the daemon with a 5 s timeout); the page reaches the daemon through
    the relay (`Relay("daemon")` dials appkatalogd.sock; the page's
    `connect({ link: () => desktopWeb.relay("daemon") })`); Open and the
    start at login are bound calls (`desktopWeb.invoke("open", id)`,
    `startup`, `setStartup`). No other local user can reach any of it
    (the desk smoke checks the GUI listens on no port).
  - The **WUI** is the server above: its port is fixed per user (decision, answer 20:
    `50140`), sign-in on by default (`appkatalog-wui link` prints the
    link, `open` opens it).
- The page never holds a token (decision), never builds HTML from data
  (text nodes only; markdown arrives as the daemon's safe HTML), and has a
  strict CSP. Every picture comes from the daemon as PNG through the
  server (`/media/<sha256>.png`).
- **Themes**: Light (default) and Dark (the suite's rule for pages);
  the GUI's chrome and theme wait on open question 12.

### 6.2 The one list page (decision: agoratool's layout, glitches fixed)

```
+--------------------------------------------------------------------------------------+
| [K] appkatalog                       [Update all (2)] [Refresh] [Settings] [-][o][x] |  <- title bar (6.6)
+--------------------------------------------------------------------------------------+
| [ Search apps                    ]  [x] Installed only (2)       Registries: [All v] |
+--------------------------------------------------------------------------------------+
| [ic] Commander                       (cloud) 2026.11.18 -> (pc) 2026.11.01  [Update] |
|      codemodify.net/commander                               appkatalog.net  Approved |
|      A two-pane file manager                                               [Details] |
|--------------------------------------------------------------------------------------|
| [ic] Search CLI                         (cloud) 1.4.0  not installed  [Install 3 MB] |
|      github.com/acme/cli-search                                    appkatalog.net +1 |
|      Search files from the terminal                                        [Details] |
|--------------------------------------------------------------------------------------|
| [ic] Pixel Editor                   Downloading  8.1 of 24 MB  ======-----  [Cancel] |
|      acme.example/pixel-editor                                         ACME internal |
|      Paint and edit pictures                                               [Details] |
|--------------------------------------------------------------------------------------|
| [ic] Lambda Runtime                              (cloud) 0.5.2 -> (pc) 0.5.2  [Run]  |
|      github.com/lambda-lab/runtime                                    appkatalog.net |
|      A small runtime                                                       [Details] |
|--------------------------------------------------------------------------------------|
| [ic] Old Tool                                (pc) 2.1.0  Withdrawn by appkatalog.net |
|      github.com/acme/old-tool                                     source unavailable |
|      No longer listed: no updates                                          [Details] |
+--------------------------------------------------------------------------------------+
| Apps 1.4 GB (old versions 310 MB) . Cache 412 MB                       [Clear cache] |  <- storage footer (decision)
+--------------------------------------------------------------------------------------+
```

**Row anatomy** (decision, agoratool's row kept, fixed):
- icon (the daemon's PNG; a letter tile while loading or when none), the
  **title**, then the **full app ID** (decision, the owner's answer 1: no
  short form; the publisher's display name in the tooltip), the summary,
  and the **registry chip(s)**: the
  registry's name from its signed index, never its URL (decision:
  registries shown as names; "+1" when more list it, the list in the
  tooltip).
- The **version pair** at the right: `(cloud) <registry latest> -> (pc)
  <installed active>`, each icon with a tooltip ("Latest in appkatalog.net
  on stable", "Installed and active"). The installed version **in red**
  when an update waits (decision), with a labelled **Update** button.
- **"not installed"** as plain text (decision; no `x.x.x`), with
  **Install** showing the **download size** for this machine (decision,
  from Toolbox: "Install 3 MB"; the tooltip "Install Search CLI 1.4.0,
  download 3.1 MB, 9.4 MB on disk").
- **Live progress** (decision): the version pair and buttons give way to
  the phase in words ("Resolving", "Downloading 8.1 of 24 MB", "Checking",
  "Unpacking", "Linking"), a bar that moves, and **Cancel**. On success the
  row becomes the new state in place; on failure a red line under the row
  ("Download failed: every mirror refused. Details") with **Retry**. No page
  reload, no closing of what is open (decision).
- **Badges** (text, not colour alone): Approved (an approval by a key the
  user trusts), Withdrawn (yanked), Dangerous (revoked, red, with
  Remove), Key changed (red), Held at 2026.11.01, Required by your
  organisation.
- Every button has a **text label** (decision: no unlabelled icons). Main
  actions per state: not installed: Install; installed, no update: Run
  (through the command's shim, from the UI's process, never the
  daemon's; the GUI with system-process-all); update: Update; running
  job: Cancel. Always: Details.
- **Run** (the owner, 2026-11-26): an app whose release declares several
  UIs (`commands[].ui`, 2.3) gets a menu under the Run button, in this
  order and these words: **Desktop** (`gui`), **Terminal** (`tui`),
  **Web** (`wui`) (the owner, 2026-12-03; were Window, Terminal, Browser); Up and Down move, Enter or a click runs, the
  underlined letter runs that one, Escape closes. One UI runs at once;
  none runs the main command (as Open did before the ui roles). The
  same menu in the GUI, the WUI and the TUI (a popup under the row);
  Ctrl+Enter on the row opens it. The daemon (a command without `ui`)
  is never offered. Each is started as 2.3 says: a GUI as it is, a TUI
  in a terminal window, a WUI by `<command> open`.
- **Installed apps never vanish** because their registry is off or gone
  (decision): "source unavailable" with no update offered.

**The top**:
- **Search** filters as you type by title, summary, publisher, tags and ID
  (the daemon matches, case-folded; the page asks on each keystroke after
  80 ms).
- **Installed only** toggle (decision) with the **update count** on it:
  "Installed only (2)" where 2 apps have updates.
- **Registries** filter (decision: a filter per registry): "All" or one
  registry; installed apps from removed registries show under "All".
- **Update all** sits in the title bar **only while updates wait**
  (decision), with the count.
- **The storage footer** (decision, the owner's answer 13: agoratool's
  footer kept, an owner-approved exception to the suite's no-status-bar
  rule): the apps' size (with the old versions' share), the cache's size
  and **Clear cache**. It shows nothing else; problems stay in their
  strip (6.6).

Sizes (the owner, M2): powers of 1000 everywhere, the CLI included:
"3 MB", "8.1 MB", "1.4 GB" (one decimal under 10); limits in this spec
keep their binary units.

Sorting (the owner, 2026-12-03): by title (then ID), while searching by
match quality first; an app's state never moves it, so the order stays the
same across install, update and remove (the badges and the actions show
the state).

### 6.3 The merged catalogue (decision: one merged catalogue, each app showing which registry lists it)
- An app is its **ID**. The same ID from two registries is **one row**,
  chips for both. Its versions are the union; a version listed by both
  with different signed bytes is a conflict: the details window warns,
  and only the source registry's (below) is installable.
- **Source** (filled in): updates follow one registry per app, by default
  the first in the user's registry order that lists it, shown in the
  details window ("Updates from appkatalog.net", changeable).
- Two apps with the same name from different publishers are two rows,
  told apart by the publisher (agoratool shadowed one silently).

### 6.4 The details window (decision: agoratool's, fixed)

A window over the list (in the page; it fits 1366x768 with a margin:
at most 1100x660), with **a title bar holding the app's icon and title**
(decision), and two tabs, Overview and Versions.

```
+-- [ic] Commander -------------------------------------------- [x] --+
|  codemodify (codemodify.net, key verified)   appkatalog.net  Approved|
|  [Update to 2026.11.18]  [Run]  [Remove...]                           |
|  [Overview]  Versions                                                 |
|----------------------------------------------------------------------|
|  A two-pane file manager with terminal tabs                           |
|                                                                       |
|  # Commander                                                          |
|  Two panes, terminal tabs (local and SSH), a quick viewer...          |
|                                                                       |
|  [shot 1] [shot 2] [shot 3]  >      <- a strip of thumbnails (decision)|
|                                                                       |
|  Asks for: network, all your files, notifications, start at login    |
|  Data: ~/.config/commander, ~/.data/commander (12 MB)                 |
|  Licence Apache-2.0 . Home . Support . Source                         |
|  App ID codemodify.net/commander  [Copy install command]              |
+----------------------------------------------------------------------+
```

- **Overview**: summary, description (markdown), **screenshots as a strip**
  of thumbnails (decision); a click opens the picture large inside the
  window (never a raw file in a new tab, agoratool's SVG hole), with its
  caption and Left/Right; permissions in words; data folders and size;
  links; the app ID; **Copy install command** (agoratool's per-row CLI
  hint, moved here, filled in); the publisher's key state ("key verified
  at codemodify.net, pinned 2026-11-01"; or the key-changed warning with
  **Accept new key** and **Keep blocking**). A system library missing
  for the version an install (or the update) takes (5.1; the owner,
  2026-11-26): a box at the top with the same words as the refusal, the
  command (selectable, with Copy) and **Retry**, which installs (or
  updates) again, looking again; the TUI the same lines and Retry.
- **Versions**:

```
|  Channel [stable v]   Updates from [appkatalog.net v]                 |
|  Updates: (o) Tell me   ( ) Install automatically   ( ) Hold at 2026.11.01 |
|----------------------------------------------------------------------|
|  2026.11.18  beta    2026-11-18  24 MB             [Install]          |
|     - the quick viewer formats JSON for reading       (notes, folded) |
|  2026.11.01  stable  2026-11-01  23 MB  Active  Approved   [Remove]   |
|     pinned in ~/site                                                  |
|  2026.10.20  stable  2026-10-20  23 MB  Installed  [Make active] [Remove] |
|  2026.10.02  stable  2026-10-02  22 MB  Withdrawn                     |
```

  - every version of the subscribed channel and the more stable ones
    (a "Show all channels" switch for the rest), newest first by `seq`;
  - state in words: **Active**, **Installed**, available (no word),
    **Withdrawn**, **Dangerous**; never "Install" for a version on disk
    (Toolbox's glitch);
  - **Make active** (decision: switch instantly), Install, Remove;
  - the **channel** selector and the per-app **update policy** (decision:
    notify / auto / hold);
  - release notes folded under each version;
  - known folder pins under their version.
- Progress of a job on this app shows here too (decision), with Cancel.
- **Remove...** opens a dialog: which versions (all by default), "Also
  delete its data (12 MB)" off by default (decision).
- **Install dialog** (first install only, filled in): shows the
  permissions, and asks the questions the manifest makes askable: "Open
  .cmdsession files with Commander by default?", "Handle commander: links?",
  "Start Commander at login?". Each defaults to No. (Built in M2, the owner:
  the daemon gives `Row.Asks`: the file types and URL schemes whose
  `default` is `ask`, and an autostart that asks; the GUI, the WUI and
  the TUI show one dialog, its boxes unticked, Cancel installs nothing;
  `InstallRequest.Defaults` (file types), `Handlers` (URL schemes),
  `Autostart`; the answers kept, `Row.Answers`. The CLI asks nothing:
  `--defaults` says yes to file types and URL schemes, `--autostart` to
  starting at login.)

### 6.5 Settings (decision: agoratool's Settings kept)

A dialog with sections in one scroll (filled in):
- **Appearance**: Light / Dark; language.
- **Registries**: the ordered list (order = priority for an app's source):
  name, URL, root key ID, on/off, status ("refreshed 10 min ago, index
  valid until 25 Nov", or "could not be refreshed: <why>; showing the
  copy of 2 days ago"), apps listed / installed from it, Refresh, Remove,
  Move up/down. **Add registry**: URL and root key (the key may be left
  empty: then a TOFU warning). A brand's locked registries carry a lock
  and say why they can't be removed (decision: brand decides whether users
  may add others).
- **Updates**: check every (6 h), default for new installs (Tell me),
  notifications.
- **Startup**: start minimised in the tray at login (asked at first run,
  decision).
- **Storage**: the cache size cap (2 GB; `cache_mb`: MB, powers of 1000, the owner M2; an earlier `cache_mib` is read once as MB). The totals and Clear cache are
  in the storage footer (6.2); each app's sizes in its details window.
- **Trust**: publishers pinned (ID, key, since), key changes waiting.
- **Remote access**: off; Enable (listen address, certificate, tokens).
- **Organisation** (only when enrolled): the fleet, policy serial, last
  contact.
- **About**: the brand's name, logo, version, About text, "powered by
  appkatalog" unless the brand removed it (decision).

### 6.6 Suite chrome rules applied
From the suite's standing rules (CLAUDE.md, suite-handover.md):
- No menus, no menu bar; actions where the thing is; no window system-menu
  button.
- Controls in the title bar: Update all (while updates wait), Refresh,
  Settings just before minimise. How the GUI gets them is **open question
  12** (pending): the owner expected desktop-web's renderers to draw
  inside a desktop-ui frame (which would give the suite's own title bar);
  today each renderer has its own native window, whose system title bar
  would push these controls to the right end of the page's top bar. An
  investigation (prototypes in the VMs) decides it. The WUI and the TUI
  place them at the right of their top bar.
- The first window fits 1366x768 with a border: 1200x700; the details
  window and dialogs fit inside it; no horizontal scroll at 1024 wide (the
  page also works narrow, for the WUI).
- Icon buttons only with text labels or tooltips; here, text labels on
  every row action (decision).
- Problems as a strip while they last (registry failures, key changes).
  No status bar, with one owner-approved exception: the storage footer
  (6.2; the owner's answer 13).

### 6.7 Tray and notifications (decision)
- Tray icon (desktop-web `Config.Tray`) with an **update badge** and a
  menu: **Open**, **Update all (2)**, **Quit**. A left click opens the
  window. Built (M2) on desktop-web's `SetTrayMenu`, `SetTrayTooltip` and
  `SetTrayBadge` (R308, desktop-web b73bc21: the count drawn on the icon).
- Notifications (desktop-web `Notify`): "2 updates available", "Commander
  2026.11.18 installed" (auto updates), "Update of Pixel Editor failed",
  "A publisher's key changed", "A version you have was marked dangerous".
  Each opens the window at the app.
- The GUI may run without a window (`--start-to-tray`), at login when the
  user said yes (desktop-web's flags; autostart through gap R304).
- Close hides to the tray when the tray is on (desktop-web's
  `--close-to-tray`), quits otherwise.

### 6.8 Keys (decision: approved by the owner, 2026-11-18, answer 21)
The suite's rules apply: the TUI and WUI use exactly the GUI's keys; the
WUI captures what a browser tab allows (no Ctrl+N/T/W/Tab); old terminals
get Alt+ the same key.

| key | action |
|---|---|
| Ctrl+F | focus Search |
| Escape | clear Search; close the details window or a dialog; cancel nothing |
| Up / Down, Page Up / Page Down, Home / End | move in the list |
| Enter | open Details of the selected app |
| Ctrl+Enter | the selected row's main action (Install / Update / Run: its menu when the app has several UIs) |
| Ctrl+I | Installed only on/off |
| Ctrl+Shift+U | Update all |
| F5 | refresh registries (the browser's reload is taken over in the WUI) |
| Ctrl+, (comma) | Settings |
| Delete | Remove... (asks) |
| Ctrl+. (period) | Cancel the selected row's job |
| Left / Right | in the details window: switch Overview / Versions when the tab strip has focus; in the large picture: previous / next |
| Alt+X | quit the TUI |

There is **no Ctrl+Q** (decision). The GUI quits from the tray's Quit, or
by closing the window when the tray is off (6.7); the WUI is a browser
tab.

### 6.9 The TUI (appkatalog-tui)

The same page in terminal-ui: one list, the details as a dialog with two
tabs, Settings as a dialog. Light and Dark only (suite rule).

```
 appkatalog                                    Update all (2)   Refresh   Settings
 Search: [comm_____________]   [x] Installed only (2)              Registries: All
 ---------------------------------------------------------------------------------
 > Commander     codemodify.net/commander     2026.11.18 -> 2026.11.01  Update
   Search CLI    github.com/acme/cli-search   1.4.0  not installed    Install 3M
   Pixel Editor  acme.example/pixel-editor    Downloading 8.1/24 MB [##---] Cancel
 ---------------------------------------------------------------------------------
 Apps 1.4 GB (old versions 310 MB) . Cache 412 MB                      Clear cache
```

- The update (red) is also marked with a word ("Update") for terminals
  without colour; progress with terminal-ui-widgets' bar. Each row shows
  the full app ID (no short form); the registry chips and the summary are
  in the details. The storage footer as in 6.2.
- Details: a dialog with the same tabs; markdown through
  terminal-ui-widgets' markdown; **screenshots as terminal pictures**
  where the terminal can show them (its picture protocol, through
  terminal-ui), drawn in half blocks elsewhere (decision, the owner's
  answer 14).
- Buttons are terminal-ui buttons with their labels; every action reachable
  by Tab and Enter; the keys of 6.8 (Alt+X quits).
- `--daemon`, `--token-file`, `--fingerprint` manage a remote daemon, as
  in the CLI (4.4).

---

## 7. The CLI (appkatalog)

**`appk`** is a second name for the CLI (decision, the owner's answer
17): the same program, installed beside `appkatalog` as a hard link (a
copy where links fail) by `appkatalog setup` and the OS packages, so
`appk install ...` is `appkatalog install ...`. Help and errors name the
program as it was called. No app may take either name (2.3).

cliflags: commands, global flags, `--version`, completion, and the
operands as its positional arguments (`<app>`, `[<dir>]`, `<words>...`;
GNU-style: flags before, between or after them; a value starting with
`-` as `--flag=-value`; goframework R144). Every command
takes `--json` (one JSON document on stdout; errors as JSON on stderr)
and `--daemon <address>` (default: the local daemon, started with
`ensure` when not running), `--token-file`, `--fingerprint` for remote
daemons, and `--system` (act on the system daemon; needs admin).

App arguments are a full app ID, or a bare name (`commander`) when
exactly one known app has it; otherwise the CLI lists the full IDs and
asks for one. There is no `<owner>/<name>` short form (3.1). Output always
shows full IDs. `@<version>` or `#<channel>` after it.

| command | does |
|---|---|
| `appkatalog search <words>` | search the catalogue |
| `appkatalog list [--installed] [--updates] [--registry R]` | the list page as a table |
| `appkatalog info <app>` | details; `--versions` the Versions tab |
| `appkatalog install <app>[@v\|#channel] [--use] [--yes] [--allow-yanked] [--defaults] [--autostart]` | install; questions asked on a terminal, refused with `--yes` unless their flags say yes; `--allow-yanked` only with an explicit `@v` (the only way to install a yanked version, 3.6) |
| `appkatalog update [<app>...] [--all]` | update |
| `appkatalog remove <app>[@v] [--data] [--yes]` | remove a version or the app; `--data` also its data folders |
| `appkatalog use <app> <version>` | make a version active (switch) |
| `appkatalog policy <app> notify\|auto\|hold [<version>]` | update policy |
| `appkatalog channel <app> <channel>`, `appkatalog source <app> <registry>` | subscription, source |
| `appkatalog pin <app> <version> [<dir>]`, `appkatalog unpin <app> [<dir>]`, `appkatalog pins` | folder pins; `<dir>` the current folder by default |
| `appkatalog run <app>[@v] [-- <args>...]` | run a command directly (its arguments after `--`), as the shim would (in this process: exec), without a PATH lookup |
| `appkatalog registry list\|add <url> [--key K]\|remove\|enable\|disable\|move <id> <pos>\|refresh [<id>]\|info <id>` | registries |
| `appkatalog trust list\|accept <publisher> <key>\|forget <publisher>` | pinned publisher keys |
| `appkatalog jobs [--follow]`, `appkatalog cancel <job>` | jobs |
| `appkatalog cache status\|clear` | the cache |
| `appkatalog doctor` | PATH, service, socket, registries, disk, clock skew against the index |
| `appkatalog setup [--no-path] [--no-service]` | first-run setup (1.1) |
| `appkatalog uninstall [--data]` | the reverse for this user (2026-11-27, the first-time-user gate): every app installed for the user removed (their data kept unless --data: a vault is never lost unasked), the user service, the tray's start at login, PATH's entries, App Katalog's running programs and its folders (~/.appkatalog, ~/.data/appkatalog, ~/.config/appkatalog, ~/.data/appkatalog-gui); prints the OS package's removal command |
| `appkatalog remote enable --listen A [--cert F --key F\|--acme NAME]\|disable\|token new --name N --role R\|token list\|token revoke <name>` | remote access |
| `appkatalog --system fleet join <url> --code C --key K\|leave\|status` | fleet client mode: the system daemon only (4.7) |
| `appkatalog daemon status\|start\|stop\|install\|uninstall` | the service (system-service-all) |

Progress on a terminal: terminal-progress-line, one line per job with
the phase and bytes; `--json` prints the `job` events as JSON lines.

Exit codes (filled in): 0 done; 1 failed; 2 bad usage; 3 nothing to do
(already installed, no updates; scripts may treat it as success); 4 refused
by policy or trust; 5 the daemon unreachable; 130 cancelled (Ctrl+C
cancels the job, then exits).

Examples:

```sh
appkatalog install commander                    # the stable channel's latest
appkatalog install codemodify.net/commander@2026.11.01 --use
appk install codemodify.net/commander#beta     # appk: the same CLI
appkatalog list --updates --json | jq -r '.apps[].id'
appkatalog update --all
appkatalog use commander 2026.10.20             # instant rollback
appkatalog pin commander 2026.11.01 ~/site
appkatalog remove commander --data --yes
appkatalog registry add https://apps.acme.example/registry/ --key a9c3e7f01b22d846:ed25519:...
sudo appkatalog --system install codemodify.net/commander
appkatalog --daemon wss://build-01.example:7443 --token-file ~/.ak-build-01 list --installed
```

---

## 8. The packager (appkatalog-packager)

### 8.1 appkatalog-app.json: the authoring file in the developer's repository (decision)

The file is named **`appkatalog-app.json`** (decision, the owner's answer
3), so it never shares a name or a path with a publisher's proof file
`appkatalog.json` (3.2), even in a forge account's repository `wellknown`.
The example: registry-examples/authoring/appkatalog-app.json.

The packager reads it, validates it, and makes the manifest's records
from it. Authoring-only members (`dist`, `format`, `urls`, `media_urls`,
`notes.from`, `@file` references) are expanded and never published
(decision: URL templates `{app} {version} {os} {arch}` kept, stripped at
publish; filled in: `{file}` too).

```json
{
  "kind": "appkatalog/source",
  "schema": 1,
  "app": "codemodify.net/commander",
  "publisher": {
    "name": {
      "en": "codemodify"
    },
    "url": "https://codemodify.net"
  },
  "title": {
    "en": "Commander",
    "de": "Commander",
    "ro": "Commander"
  },
  "summary": {
    "en": "A two-pane file manager with terminal tabs",
    "de": "Ein Dateimanager mit zwei Bereichen und Terminal-Tabs",
    "ro": "Un manager de fișiere cu două panouri și file de terminal"
  },
  "description": {
    "en": "@docs/store-description.md",
    "de": "@docs/store-description.de.md"
  },
  "tags": [
    "files",
    "file-manager",
    "terminal"
  ],
  "license": {
    "spdx": "Apache-2.0",
    "url": "https://codemodify.net/commander/license"
  },
  "links": {
    "home": "https://codemodify.net/commander",
    "support": "https://codemodify.net/commander/support",
    "source": "https://github.com/codemodify/commander"
  },
  "channels": [
    "stable",
    "beta"
  ],
  "platforms": [
    "linux/amd64",
    "linux/arm64",
    "darwin/amd64",
    "darwin/arm64",
    "windows/amd64",
    "windows/arm64"
  ],
  "dist": "dist/{os}-{arch}",
  "format": {
    "*": "tar.xz",
    "windows": "zip"
  },
  "urls": [
    "https://dl.codemodify.net/commander/{version}/{file}",
    "https://github.com/codemodify/commander/releases/download/v{version}/{file}"
  ],
  "media_urls": [
    "https://dl.codemodify.net/commander/{version}/{file}"
  ],
  "notes": {
    "from": "CHANGELOG.md"
  },
  "min_os": {
    "linux": "5.10",
    "darwin": "13.0",
    "windows": "10.0.19041",
    "freebsd": "14.0"
  },
  "commands": [
    {
      "name": "commander",
      "main": true,
      "path": {
        "linux": "bin/commander-gui",
        "darwin": "bin/commander-gui",
        "windows": "bin/commander-gui.exe"
      },
      "menu": {
        "title": {
          "en": "Commander",
          "de": "Commander",
          "ro": "Commander"
        },
        "comment": {
          "en": "Manage files and folders",
          "de": "Dateien und Ordner verwalten",
          "ro": "Gestionează fișiere și dosare"
        },
        "icon": "icon",
        "categories": [
          "System",
          "FileManager"
        ]
      },
      "opens": {
        "file_types": [
          {
            "mime": "application/x-commander-session",
            "extensions": [
              "cmdsession"
            ],
            "description": {
              "en": "Commander session",
              "de": "Commander-Sitzung"
            },
            "default": "ask"
          }
        ],
        "url_schemes": [
          {
            "scheme": "commander",
            "default": "ask"
          }
        ]
      },
      "autostart": {
        "args": [
          "--tray"
        ],
        "ask": true
      }
    },
    {
      "name": "commanderd",
      "path": {
        "linux": "bin/commanderd",
        "darwin": "bin/commanderd",
        "windows": "bin/commanderd.exe"
      }
    },
    {
      "name": "commander-tui",
      "path": {
        "linux": "bin/commander-tui",
        "darwin": "bin/commander-tui",
        "windows": "bin/commander-tui.exe"
      },
      "menu": {
        "title": {
          "en": "Commander (terminal)",
          "de": "Commander (Terminal)"
        },
        "icon": "icon",
        "terminal": true,
        "categories": [
          "System",
          "FileManager"
        ]
      }
    }
  ],
  "media": {
    "icon": "art/commander.svg",
    "screenshots": [
      {
        "file": "art/screens/two-panes.png",
        "caption": {
          "en": "Two panes and the quick viewer"
        }
      },
      {
        "file": "art/screens/terminal.png",
        "caption": {
          "en": "Terminal tabs"
        }
      }
    ]
  },
  "permissions": [
    "network",
    "files-all",
    "notifications",
    "autostart"
  ],
  "data": {
    "*": [
      "{home}/.config/commander",
      "{home}/.data/commander"
    ]
  }
}
```

- `kind: "appkatalog/source"`; the packager refuses any other kind (so a
  proof file given by mistake is refused by name).
- `dist` is the folder per platform (decision: `dist/linux-amd64/`...,
  as agoratool); `platforms` the ones to build (the six suite systems on
  two architectures by default, from `init`).
- `"@docs/store-description.md"`: a text taken from a file.
- `notes.from`: the release notes from `CHANGELOG.md` (the section whose
  heading is the version: `## 2026.11.18` or `## [2026.11.18]`), or a
  notes file per version (`notes/<version>.<lang>.md`) (decision).
- `commands` (with their `ui` roles), `permissions`, `data`, `min_os`,
  `system_libraries` as in the release record (2.3), checked by the same
  rules at `check` and `build` (a `ui` not known or twice, a package
  manager not known, a library file or package name that is not one:
  refused, naming the field); the command paths are checked in each
  `dist` folder at build.
- `media.icon` may be SVG: rasterised at build to 256x256 PNG
  (graphics-svg); screenshots PNG/JPEG/WebP, checked for size.

### 8.2 Commands (decision)

| command | does |
|---|---|
| `init [<dir>] [--app ID] [--platforms ...]` | writes a starter `appkatalog-app.json` and the `dist/<os>-<arch>/` folders (decision: platform list) |
| `check [<dir>]` | validates appkatalog-app.json and the dist folders, as the store will (filled in) |
| `build [<dir>] --version V [--channel C] [--out out/]` | archives each platform folder (tar.xz, zip for Windows by default) reproducibly (sorted names, fixed times and owners), checksums, sizes, unpacked sizes; media; the release and app records; writes `out/<version>/`: archives, pictures, `release.json`, `app.json`, `urls.json`. Never reuses an archive it didn't verify (agoratool reused half-written ones). Symlinks are packed as links with their real targets (agoratool packed empty ones), refused when absolute or escaping |
| `sign --key FILE \| --key-env NAME [out/<version>/]` | signs the release record and the app record (decision: the key the developer provides); writes `release.sig.json`, `app.sig.json` |
| `publish --store URL [--key ...]` | uploads the signed records (and files, once the store hosts them) to an appkatalog-registry, signing the upload (section 9) |
| `publish --to DIR\|S3 URL` | writes files for self-hosting: the archives and pictures laid out as the `urls` say, for the developer to upload |
| `key new [--out FILE]` | makes an Ed25519 key pair (decision: optional); the secret file 0600, and prints the public key and the proof file to publish (`.well-known/appkatalog.json` on the domain, or `appkatalog.json` in the code host's `wellknown` repository); `--also PLACE`, repeated, lists further places (3.2a) and prints each location |
| `key proof FILE [--also PLACE] [--drop PLACE]` | lists or takes out further places in a proof file, in place, and prints every location to publish it at (3.2a) |
| `key rotate --old FILE --new FILE` | writes the rotation statement for the proof file (filled in) |
| `key revoke --key FILE --since TIME` | writes the revocation entry for the proof file (filled in) |
| `verify <archive or out dir>` | checks signatures and checksums (also how users check appkatalog's own downloads) |
| `registry add <DIR> <out/version or signed upload>` | adds a signed release to a company's static registry folder (decision) |
| `registry approve <DIR> <app>@<v> --key FILE` | adds an approval signature (decision) |
| `registry yank\|revoke <DIR> <app>@<v> --reason TEXT` | the takedowns in the company's own registry (filled in): hidden from new installs (yank), or marked dangerous (revoke) |
| `registry remove <DIR> <app>@<v> [--force]` | drops the version (the owner, 2026-11-23): its manifest entry, the registry's own copies of its files (`files/<publisher>/<name>/<v>/`, what `add --host` put there) and any yank or revocation record of it; the next `registry build` publishes the index with its serial one higher, as after `add`. Not a yank and not a revocation: the version is simply gone; a client holding it keeps it (shown from its own records, no Withdrawn mark) and is offered the newest seq left. Refuses the only release left in one of its channels unless `--force`; the app's last release with `--force` removes its manifest (the app is no longer listed). Nothing in the format depends on a release, so nothing else refuses |
| `registry build <DIR> --index-key FILE [--expiry 168h]` | writes index.json, listing.json and hash-named manifests; signs the index; to be run again before `expires` (a cron job; filled in: `--keyring FILE` takes the root-signed keyring) |
| `registry init <DIR> <ID> --url URL` | makes the registry folder: registry.json |
| `runtime cef OUT --cef DIR --api N [--app ID] [--platform P] [--no-strip]` | (2026-11-30, 2.5) makes the CEF runtime's source folder from CEF's Release files and fat-native's wrapper and helper: copied (links followed, the headers and build files left out), the wrapper's and helper's RUNPATH `$ORIGIN`, the libraries stripped (`strip --strip-unneeded`), CEF's LICENSE.txt and CREDITS.html in it; its release a runtime linked at `desktop-web/cef/<N>`. Then `build`, `sign`, `registry add` as any app |
| `build --no-cef` | (2026-11-30, 2.5) a fat app shipped slim: CEF's files beside the program (the folder holding libcef: `cefFiles`, its `locales/`) left out of the archives; refused where the source requires no runtime |
| `os-package --shared-runtime DIR` | (2026-11-30, 1.1b) App Katalog's own Linux packages: the fat GUI without CEF, the packages depending on what CEF's files need of the system |
| `registry keyring <DIR> --root FILE --index PUB --approval PUB` | makes the keyring (filled in) |
| `registry check <DIR or URL>` | verifies a registry as a client would, every manifest and signature, optionally every file's checksum (`--files`) |
| `brand init\|build\|sign-config` | 8.5 |

**Key files (filled in):** text, 0600, refused when group- or
world-readable on POSIX:

```
appkatalog secret key v1
id 9f2c41d07ab3e815
ed25519 <64 bytes: seed and public key, standard base64>
```

`--key-env NAME` reads the same text from an environment variable (a CI
secret), so the key never touches the disk in CI.

### 8.3 One command for any CI (decision)

`appkatalog-packager release --version V --key-env AK_KEY --store URL`
= check, build, sign, publish (or `--to DIR` for self-hosting) in one
step, non-interactive (no questions ever on a CI: missing data fails with
the field's name; agoratool asked on the terminal).

**GitHub Actions** (sketch):

```yaml
name: release
on:
  push:
    tags: ["v*"]
jobs:
  release:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: "1.27" }
      - name: build every platform
        run: ./build-all.sh           # the app's own; fills dist/<os>-<arch>/
      - name: get the packager
        run: |
          curl -fsSLO https://appkatalog.com/dl/appkatalog-packager-linux-amd64.tar.xz
          curl -fsSLO https://appkatalog.com/dl/appkatalog-packager-linux-amd64.tar.xz.sha256
          sha256sum -c appkatalog-packager-linux-amd64.tar.xz.sha256
          tar -xJf appkatalog-packager-linux-amd64.tar.xz
      - name: package, sign, publish
        env:
          AK_KEY: ${{ secrets.APPKATALOG_KEY }}
        run: |
          ./appkatalog-packager release --version "${GITHUB_REF_NAME#v}" \
            --key-env AK_KEY --store https://appkatalog.net \
            --upload-files gh-release     # (filled in) attach archives to the GitHub release first
```

**GitLab CI** (sketch):

```yaml
release:
  image: golang:1.27
  rules:
    - if: $CI_COMMIT_TAG
  script:
    - ./build-all.sh
    - curl -fsSLO https://appkatalog.com/dl/appkatalog-packager-linux-amd64.tar.xz
    - curl -fsSLO https://appkatalog.com/dl/appkatalog-packager-linux-amd64.tar.xz.sha256
    - sha256sum -c appkatalog-packager-linux-amd64.tar.xz.sha256
    - tar -xJf appkatalog-packager-linux-amd64.tar.xz
    - ./appkatalog-packager release --version "${CI_COMMIT_TAG#v}" --key-env AK_KEY --store https://appkatalog.net
  variables:
    AK_KEY: $APPKATALOG_KEY   # a masked, protected CI variable
```

(The packager's own download is checked by its SHA-256 here; once
appkatalog is installed on runners, `appkatalog install
codemodify.net/appkatalog-packager` verifies the signature too.)

### 8.4 Self-hosting without a store
A developer with no store: `release --to dist-site/` writes the archives,
pictures and a one-app static registry (`registry build`), ready for any
web host. Users add it with `appkatalog registry add <url> --key <root>`.

### 8.5 Brands (decision: build-time plus signed config)

`appkatalog-packager brand` makes a branded appkatalog edition.

**What a brand can set** (decision): name, logo, colours, About text;
default registries and trusted keys, and whether users may add others;
the install policy; whether the "powered by appkatalog" credit shows.

Two parts (filled in):
1. **Build-time** (`brand build`): a brand file baked into every program
   of the edition through a generated, embedded file and `go build`
   (the packager drives the Go toolchain on the appkatalog source of a
   released version): name, logo (SVG rasterised to every size the GUI,
   tray, `.ico` and `.icns` need), colours, About, the **brand key**
   (public), the config URL, and a first signed config.
2. **The signed config** (`brand sign-config`): registries (with their
   root keys, locked or not), `user_registries`, the policy; signed by the
   brand key (purpose `brand-config`), with a serial. The daemon fetches
   it from `config_url` at refresh and accepts only a newer serial signed
   by the baked key, so a company changes policy without rebuilding, and
   **a user can't swap registries** (decision: enforced by trust keys)
   since an unsigned or wrongly signed config is ignored.

```json
{
  "kind": "appkatalog/brand",
  "schema": 1,
  "id": "acme-apps",
  "name": {
    "en": "ACME Apps",
    "de": "ACME-Apps"
  },
  "logo": "brand/acme-apps.svg",
  "colours": {
    "accent": "#1d5fbf",
    "accent_dark": "#6aa1f0"
  },
  "about": {
    "en": "ACME Corp's approved apps. Questions: the IT desk."
  },
  "powered_by": false,
  "brand_key": {
    "id": "37ac88798b8de2da",
    "public": "ed25519:2tS5wJ8PdJJQQ29J9rrbEZukEAl3kLeKNLDJOzUtgBY"
  },
  "config_url": "https://apps.acme.example/brand-config.json",
  "config": {
    "signed": {
      "kind": "appkatalog/brand-config",
      "brand": "acme-apps",
      "serial": 3,
      "issued": "2026-11-18T00:00:00Z",
      "registries": [
        {
          "id": "apps.acme.example",
          "url": "https://apps.acme.example/registry/",
          "root": {
            "id": "c6078f6cd4e07f9c",
            "public": "ed25519:AiFm3PNbK3gD-1GoOMKLPgHbxRu_tKUH-w4i7r-tYJg"
          },
          "locked": true
        },
        {
          "id": "appkatalog.net",
          "url": "https://appkatalog.net/registry/",
          "root": {
            "id": "bfef5bcdaa843c8b",
            "public": "ed25519:hwIVJNk3NFMfm2sJ9wUY4yOzUIlc9YBN7HeffbmpnxM"
          },
          "locked": false,
          "enabled": false
        }
      ],
      "user_registries": false,
      "policy": {
        "install": "approved",
        "approval_keys": [
          "0c4d9e1f7a3b5c62"
        ],
        "key_change": "refuse",
        "vouched": "off",
        "http_mirrors": false,
        "max_unpacked": "16GiB",
        "yanked": "refuse"
      }
    },
    "signature": {
      "key": "37ac88798b8de2da",
      "sig": "FbyDRS/5ovs/m+gAnqx7hhVDDTiS87bb9XGGATI1UPLVDcpuHA8CFRB1f8qzbmfMBmAgmz8NhvOsFe2Bb6gPBw=="
    }
  }
}
```

What a brand can't change: the trust rules of section 3 (filled in: a
brand can only add keys and make policy stricter than "any signed"); the
**program names** (`appkatalog*`, `appk`), the pin-file name and the
folder `~/.appkatalog` (decision, the owner's answers 8 and 10: scripts
and docs keep working, one machine has one set of apps). A brand changes
only what people see: its name, logo, colours and About text in the UI.

### 8.6 Brands as built (M5, 2026-11-19)
- `internal/brand` bakes `edition/brand.json` (and `logo.png`) into every
  program; appkatalog's own edition bakes `{}`. `appkatalog-packager brand
  init DIR ID --name --key` (brand.json, config.json), `brand
  sign-config DIR --key` (config.signed.json, purpose brand-config),
  `brand build DIR --source SRC --out OUT [--no-gui]` (the GUI, fat, built by default; the owner 2026-11-19) (the source copied,
  the brand baked in, the logo rasterised from SVG or taken as PNG, every
  program built with the Go toolchain).
- The daemon: the baked config, or a newer one (higher serial, the brand
  key's signature) fetched from `config_url` at each refresh and kept;
  its registries added (locked ones never removed or turned off; one may
  start off), users adding none unless `user_registries`; its policy a
  floor under the user's settings (install approved, key_change refuse,
  vouched off, yanked refuse, no http mirrors, max_unpacked, approval
  keys given whole as <id>:ed25519:<key>; IDs alone are ignored).
- The UIs (`Katalog.Brand`): the brand's name in the title bar and the
  window's title, its logo (`/brand-logo.png`), its accent colours, its
  About and the credit unless `powered_by: false`, Locked registries, no
  Add registry when users may add none.
- The VM gate runs a branded edition (the owner, 2026-11-19): the
  `brandtest` build tag bakes e2e/smoke/brand (ACME Test Apps, test keys
  only) into acme-appkatalogd, -appkatalog, -wui and -gui; vm_brand.py
  checks its locked registry, its refusals, the WUI's name, accent, About
  and Locked, and the fat GUI's logo and name.
- Built since (1.2): OS packages (deb, rpm, FreeBSD pkg), self-update,
  the edition's icons; `self_app` in brand.json; the branded build adds
  appkatalog-packager (it allows the self_app's names). Not built yet:
  MSI and the macOS .pkg (R330), Windows and macOS desktop integration
  (goframework R304); the code signing of appkatalog's own downloads waits on the
  owner's open question 18.

---

## 9. The store service (appkatalog-registry)

The service the store operator runs (decision: appkatalog.net). It
writes the same static files a company makes with the packager.

### 9.1 Publishing: the signature is the login (decision)

No developer accounts, no developer tokens.

```
packager                                        appkatalog-registry
--------                                        -------------------
POST /api/v1/uploads                            1. HTTP message signature (RFC 9421, networking-http-signatures,
  Signature: by the publisher key                  ed25519, covering @method @authority @path content-digest
  body: {upload: {signed: {kind:"appkatalog/       and created; at most 5 minutes old; nonce never seen)
         upload", publisher, app record,        2. upload.signed checked (purpose "upload"), its key is the
         release record}, signature}}              one signing the HTTP request
                                                3. the publisher's proof location fetched: the key is listed
                                                   (or reached by a signed rotation from the one the store pinned)
                                                4. checks (9.2); then:
                                                   - known publisher: the version goes live at the next
                                                     index build (minutes)
                                                   - a new publisher's first publish: waits for a curator's OK
                                                     (decision)
<- 202 {upload id, state: live|waiting, checks}  5. the store downloads each file once from every one of its
GET /api/v1/uploads/<id>  (signed the same way)     https urls and checks size and SHA-256 (it never hosts them)
```

- Yanks by the publisher (filled in): `POST /api/v1/yank` signed the same
  way, for their own versions.
- Rate limits per publisher and per address (the owner, 2026-11-19;
  built: a token bucket per address on the whole API, 5 a second, 30 at
  once, and per publisher on what it signs, one each 5 seconds, 20 at
  once; store.json's `limits`; 429 with Retry-After), `BodyLimit` 1 MiB:
  records only.

### 9.2 Checks run on every upload
Schema and every validation rule of 2.3; signatures; `seq` higher than any
earlier version; version not already published with other bytes (a
version's bytes are immutable once live; filled in); every URL answers and
every file matches its size and SHA-256; each archive opened with the
client's limits and scanned: safe names, no escaping links, every command
path present and executable; pictures decode within the limits; the
description renders; the permissions are known words. The results go into
the review item.

### 9.3 The review page (decision)

A web page served by the registry for **curators** (tokens only for
curators, decision):
- sign in with a curator token (stored as a SHA-256 digest, 0600) or (filled
  in) by signing a challenge with the curator's Ed25519 key (`appkatalog-
  packager curator login`); a session cookie (HttpOnly, SameSite=Strict,
  Secure), `Origins` checked on every change;
- **the queue**: new publishers waiting, versions waiting for approval
  (only when a curator wants to badge them: appkatalog.net's policy is
  "any signed installs", decision), reports from users (later);
- an item: publisher and proof, **the diff of manifest changes** against
  the version before (texts, commands, desktop entries, permissions, data
  folders: dsa-algorithms-diff), the checks and their results, the files'
  listings;
- **approve** (adds the store's approval signature, decision) or **reject
  with a reason** (sent back in the upload's state).

### 9.4 Takedown (decision)
- **Yank**: hidden from new installs; installed copies kept and shown as
  Withdrawn.
- **Revoke with warning**: a version or a publisher key marked dangerous;
  clients warn and offer removal.
- **Remove publisher**: dropped from the index with all their apps; their
  installed apps show "no longer listed".
- **Remove a version** (the packager's `registry remove`, 8.2; the owner,
  2026-11-23): the version is gone from the manifest and its hosted files;
  neither a yank nor a revocation, so clients show nothing of it but an
  installed copy, from their own records.
- **Accept a new key** (the owner, 2026-11-19): a publisher who lost their
  key cannot sign a rotation, so the store refuses their uploads (403)
  and lists the new key under "New keys refused"; a curator checks the
  proof location (and the publisher, by other means) and accepts it,
  saying how it was checked: the store takes the proof file as it is now,
  the index's keys change, users see the key change as usual (accepted in
  the app's details, or refused by a brand).
Each takes a reason (shown to users) and is logged with the curator's
name.

### 9.5 Outputs
The service writes the static registry (index, listing, manifests;
hash-named) into a folder or (filled in) any vfs target (vfs-source-disk,
vfs-source-remote-s3), signs the index with the online index key, and
re-signs it before half the expiry has passed even when nothing changed.
It serves those files itself too (networking-http-server `Page`-like
static serving, ETags), behind ACME TLS (networking-acme).

### 9.5a As built (M3, 2026-11-19)
- `internal/store` with `registry/` (appkatalog-registry): the store keeps
  the same registry folder the packager makes (`internal/pack`: Add,
  Approve, Yank, RevokeVersion, RevokeKey, RemovePublisher, BuildIndex)
  and its own state (`state.json` by vfs-statefile: the uploads, the
  publishers let in, the nonces seen, the log); a waiting upload is kept as
  a signed build in `state/uploads/<id>/`.
- The upload (`format.Upload`, kind `appkatalog/upload`, purpose
  `upload`): the app and release records as the publisher signed them and
  the files' URLs; at most 1 MiB. The request's RFC 9421 signature
  (networking-http-signatures, ed25519) covers `@method`, `@authority`,
  `@path`, `content-digest`, with `created` (5 minutes at most) and a
  nonce never seen; the key is the publisher's (proof location, or the
  operator's `proofs` for an air-gapped store), and continues the key the
  store pinned (or a signed rotation from it; otherwise 403).
- Checks (9.2): the records, the sequence and a version never published
  before, every URL of every file (https only) fetched and checked against
  the signed size and SHA-256, each archive unpacked as the daemon does
  (`internal/unpack`, shared with appkatalogd), the pictures decoded, the
  description rendered, the permissions known; the first failure is the
  rejection's reason. The diff (dsa-algorithms-diff) is the release
  record's against the version before.
- The review page: server-made HTML (html/template), no script, the
  strict CSP; curators sign in with a token (SHA-256 in the config,
  compared in constant time; `appkatalog-registry curator-token --name NAME`), a
  session cookie (HttpOnly, SameSite=Strict, Secure over TLS), every
  change checked by Origins. Pages: the queue, an item (approve, reject
  with a reason), takedowns and badges (approve with the store's approval
  key, yank, revoke a version, revoke a key, remove a publisher, accept a
  new key refused for want of a rotation), the log.
- The publishers' API: `POST /api/v1/uploads`, `GET /api/v1/uploads/<id>`,
  `POST /api/v1/yank`; the packager's `publish`, `store status`, `store
  yank`. Static files under `/registry/`: the index, the hash-named
  listing and manifests (never the folder's working files).
- TLS: certificate files, or ACME (networking-acme, Let's Encrypt by
  default, HTTP-01 on `tls.acme.http`), or none on the loopback interface;
  `review_listen` adds a loopback address without TLS for curators
  through a tunnel. The index is re-signed before half its expiry.

### 9.6 Files (decision, the owner 2026-11-19: never hosted)
The store never hosts files, now or later. Publishers give URLs already
hosted elsewhere (S3, GitHub releases, a web server), each downloadable
over https; the store checks every one at every upload. Its own output is
its signed registry files (index, listing, manifests).

---

## 10. Fleet (appkatalog-fleet)

A company's control server (decision): machines' daemons in client mode
take its policy and report back.

### 10.1 Enrolment (filled in)
- `appkatalog-fleet enrol new --group build-servers` prints a one-time code
  and the fleet's policy key ID.
- On the machine (admin; only the system daemon enrols, decision, 4.7):
  `appkatalog --system fleet join https://fleet.acme.example --code
  K7Q-4MD-PX2 --key b2d03c1776d275c2:ed25519:...`.
  The daemon pins the fleet's TLS certificate and its policy key, gets a
  machine token (0600 in its state), and opens its connection.
- A brand may bake the fleet URL and key in, so `join` takes only the code.

### 10.2 The policy (decision: signed; allowed, required, pinned)

```json
{
  "signed": {
    "kind": "appkatalog/fleet-policy",
    "fleet": "acme-it",
    "serial": 12,
    "issued": "2026-11-18T08:00:00Z",
    "expires": "2026-12-18T08:00:00Z",
    "groups": {
      "*": {
        "registries": [
          "apps.acme.example"
        ],
        "allow": {
          "publishers": [
            "codemodify.net",
            "github.com/acme"
          ],
          "apps": []
        },
        "deny": {
          "apps": [
            "github.com/acme/cli-search@1.2.0"
          ]
        },
        "required": [
          {
            "app": "codemodify.net/commander",
            "channel": "stable",
            "scope": "system"
          }
        ],
        "pinned": [],
        "user_installs": "allowed-only",
        "vouched": "off",
        "updates": {
          "mode": "auto",
          "window": "02:00-05:00",
          "local_time": true
        }
      },
      "build-servers": {
        "required": [
          {
            "app": "github.com/acme/cli-search",
            "channel": "stable",
            "scope": "system"
          }
        ],
        "pinned": [
          {
            "app": "codemodify.net/commander",
            "version": "2026.11.01"
          }
        ],
        "user_installs": "none"
      }
    },
    "report_every": "6h"
  },
  "signatures": [
    {
      "key": "89853434b4f39a05",
      "sig": "cj/8UYPHL2WSzAo4TL2EML3tTABGbhvbamNZSfiKDIvoL/F18otRE/OSR/HZABrGI+5GST0objv4XkV1UE6LCA=="
    }
  ]
}
```

| member | is |
|---|---|
| `serial`, `issued`, `expires` | as the index; an expired policy keeps the last rules but stops required installs until renewed |
| `groups` | rules per machine group; `"*"` for all; a machine's groups come from its enrolment; a group's member replaces `"*"`'s |
| `registries` | registry IDs the machines use (the registries themselves come from the brand or are added by the fleet with their root keys) |
| `allow.publishers`, `allow.apps` | what may be installed (decision: allowed apps/publishers); empty = anything the policy allows |
| `deny.apps` | IDs or `ID@version` never installed (and removed when installed: filled in, `"remove"` advice) |
| `required[]` | `{app, channel, scope}`: installed and kept updated (decision) |
| `pinned[]` | `{app, version}`: exactly that version, active, no updates (decision) |
| `user_installs` | `allowed`, `allowed-only` (only from `allow`), `none` |
| `vouched` | `off` takes no registry's word for a publisher's keys on the group's machines (3.6); omitted: the brand's or the user's |
| `updates` | `{mode: notify\|auto, window, local_time}`: when auto updates run |
| `report_every` | how often machines report |

Signed with purpose `fleet-policy` by the fleet key pinned at enrolment
(the example's key: `b2d03c1776d275c2`).

### 10.3 Reports API (decision: machines report what's installed and failures)

Over the machine's connection (app-spec, `wss://` with TLS and the machine
token), the daemon calls:

| call | carries |
|---|---|
| `Report(inventory)` | machine ID (random, made at enrolment, never the host name), OS, version, arch, appkatalog version, policy serial applied, every installed app `{id, versions, active, scope, policy}` |
| `Failed(job)` | `{app, version, phase, error, at}` as they happen |
| `Policy()` | the newest signed policy (also served as a static file) |

The server tells the daemon "policy changed" on the same connection, so
changes apply within seconds; otherwise daemons fetch every
`report_every`.

Admins: `appkatalog-fleet machines [--group G] [--failing]`,
`appkatalog-fleet machine ID`, `appkatalog-fleet policy sign --key FILE
--policy policy.json`, `appkatalog-fleet policy push --policy signed.json`. A web view is later (filled
in).

### 10.4 As built (M4, 2026-11-19)
- `fleetapi` (Fleet: Report, Failed, the policy as the state
  `fleet.policy`; Admin: NewCode, Machines, Machine, Push), `internal/fleet`
  and `fleet/` (appkatalog-fleet: `serve`, `enrol new --group`, `machines
  [--group] [--failing]`, `machine ID`, `policy sign --key --policy` (offline),
  `policy push --policy`; cliflags, the machine's ID a positional argument); its administration on a Unix socket in its state folder.
  TLS is required (machines pin the certificate at enrolment).
- The policy (`format.FleetPolicy`) adds `sources[]` `{id, url, root}`:
  registries the fleet adds to its machines. A machine's rules: the `"*"`
  group, each member its groups give replacing it.
- (the owner, 2026-11-19) A group's `registries` are enforced: its
  machines see, refresh and install from only those (the system daemon's
  and its users' daemons alike); others stay listed with the problem "not
  for this machine", and adding one is refused; the sources the group may
  use are added by the system daemon and by each user's daemon.
- `updates.window` ("HH:MM-HH:MM", UTC unless `local_time`; across
  midnight allowed) holds automatic updates, appkatalog's own included,
  until it opens (the refresh wakes when it does); manual updates work at
  any time.
- System-wide installs get desktop entries for every user
  (system-desktop-entries' System scope: /usr/local/share and /etc/xdg on
  Linux and the BSDs, HKLM and %ProgramData% on Windows, /Applications on
  macOS); `APPKATALOG_SYSTEM_DESKTOP_ROOT` puts them under another root
  (tests, an image).
- Users see the apps installed for everyone in their lists, read-only:
  the system daemon keeps `state/everyone.json` in its data folder (4.1; 0644: id, active,
  versions, main command, the app record); a user's daemon merges it
  (rows marked `system`, no update offered); removing, switching or
  changing the policy of such an app is refused ("only an administrator
  changes it"); the UIs show "Installed for everyone", no Remove and no
  policy; the CLI's list says "(for everyone)"; the GUI's Open runs it
  through the system's shims. A user may still install their own copy.
- The system daemon needs no HOME (a service manager starts it without
  one): it has no data folders.
- The system daemon: `appkatalogd --system [--root DIR] [--socket PATH]`
  (by default /opt/appkatalog and /run/appkatalog/appkatalogd.sock,
  /Library/appkatalog and /var/run/appkatalog on macOS, %ProgramFiles% and
  %ProgramData% on Windows; `APPKATALOG_SYSTEM_ROOT`,
  `APPKATALOG_SYSTEM_SOCKET`); its folders and versions readable by every
  user, its shims in `<root>/bin`. It alone enrols (`appkatalog --system
  fleet join URL --code C --key K`): the code over HTTPS, the certificate
  pinned, a machine token kept (state/fleet.json, 0600); one wss://
  connection; the policy verified with the pinned key (serial never
  lower), applied: sources added, pinned versions installed, active and
  held, required apps installed (auto updates when the policy says so;
  none while it is expired), denied versions removed; reports at each
  connection, after each change and every report_every; failures as they
  happen. The machine's rules are written to `<root>/policy.json` (0644).
- A user's daemon reads `<root>/policy.json`: registries, deny, allow,
  `user_installs`, pinned versions and `vouched: off` apply to its
  installs; required and pinned apps cannot be removed; rows carry
  `required` and `org-pinned`; the UIs show "Required by your
  organisation", "Pinned by your organisation at v" and Settings'
  Organisation part.
- Remote access (4.4): `appkatalog remote enable --listen H:P [--cert F
  --key F]` (else a certificate the daemon makes), `remote token NAME
  --role view|manage` (shown once, kept as SHA-256), `remote revoke`,
  `remote status` (the fingerprint), `remote disable`; a second listener
  of the daemon on wss://, every call's role checked (view reads; manage
  also installs, updates, removes; remote access and the fleet only on
  the machine itself). The CLI and the TUI: `--daemon wss://H:P/clients
  --token-file F --fingerprint sha256:...`.

---

## 11. Framework use and gaps

### 11.1 Modules per program
Section 1's table names them. The main choices:

| need | module | instead of (agoratool) |
|---|---|---|
| daemon runtime, service, readiness | app-as-service-w-plugins, system-service-all | pidfile, `daemon start/stop` |
| API, events, clients, remote | app-spec (kit/clienthost, protocol, transport/tls, transport/websocket), app-plugin (client, ensure, stub), app-client-typescript | chi + Bearer + SSE hub |
| GUI | desktop-web (thin; tray, Notify, native dialogs) | Fyne |
| TUI | terminal-ui, terminal-ui-widgets | bubbletea |
| WUI and the GUI's page server | networking-http-server (Page, Hosts, Origins, SecurityHeaders, Launch), networking-websocket | html/template + token in pages |
| CLI | cliflags, terminal-progress-line, terminal-colors | cobra |
| HTTP | networking-http-client (Get with limits, Conditional, Download with Resume/MaxBytes/Checksum/Progress, AttemptTimeout, retries) | net/http without limits |
| archives | vfs-source-archive-tar, vfs-source-archive-zip (MaxEntries, MaxUnpacked), codecs-compress-xz, vfs-operations, vfs-source-disk | ulikunitz/xz, lexical safeJoin |
| state | vfs-statefile, vfs-source-disk (UserPlaces Runtime) | store.File (0644) |
| jobs | flow, events | jobs runner without cancel |
| markdown | codecs-text-markdown (safe HTML), terminal-ui-widgets' markdown | goldmark |
| pictures | graphics-svg (rasterise), codecs-image-webp, codecs-image-ico, image/png, image/jpeg (stdlib) | screenshots tarballs, raw SVG |
| signing | crypto/ed25519, crypto/sha256, encoding/json/v2 jsontext Canonicalize (stdlib); networking-http-signatures (uploads) | none |
| OS version | system-info-all `OS()`, xtend-strings `NaturalCompare` | none |
| store TLS | networking-acme | none |
| logging | logging-config | fmt/log |

### 11.2 Gaps: rows added to app-requests.md

Each passes the boundary test (another kind of app needs the same shape)
or says why it may not. Rows R304 to R310 in app-requests.md (2026-11-18):

| row | module | ask | boundary | workaround meanwhile |
|---|---|---|---|---|
| **R304** | new `system-desktop-entries` (name the framework's) | install and remove an app's desktop integration per OS and scope: menu entry with icon and translations, file types (MIME package / ProgIDs / document types), URL handlers, autostart at login; Linux and the BSDs (.desktop, hicolor icons, shared-mime-info, mimeapps.list, xdg autostart), Windows (.lnk writer, HKCU/HKLM Classes, RegisteredApplications, Run key), macOS (.app wrapper with Info.plist, .icns, LaunchServices, LaunchAgent) | passes: every suite app once the distribution or another OS packages it; any self-installing app; desktop-web's RegisterSchemes is one slice of it | appkatalog's own `internal/desktop` (std lib) |
| **R305** | vfs-source-disk Places + a small PATH helper | the user's (and system's) executables folder in `Places` (`Bin`), and `PathHas(dir)`, `AddToPath(dir, scope)`, `RemoveFromPath` per OS (environment.d and shell profiles; HKCU/HKLM Environment as a list, WM_SETTINGCHANGE; never setx) | passes: any app installing a command (the suite's CLIs, an editor's launcher); appkatalog itself keeps `~/.appkatalog/bin` (decision) and needs the PATH part | appkatalog's own setup code |
| **R306** | new small `cryptography-sign` (or a documented recipe) | a detached Ed25519 signature format for release files: key files (text, 0600 checked), key IDs, sign/verify with a purpose prefix over bytes and over canonical JSON (jsontext Canonicalize) | probably passes: every suite app's self-update, goframework's release script; may be judged app-only (the framework decides) | appkatalog's `internal/sign` |
| **R307** | vfs-operations | `ConfineLinks()`: a symlink is copied only when its target, resolved from where it lands, stays inside `toName` (else an error naming it); `Modes(func)` or `SafeModes()`: setuid/setgid/sticky and group/other write dropped while copying | passes: commander's extraction, any updater or installer, mail attachments | a `Filter` that refuses such entries and a pass over modes after the copy |
| **R308** | desktop-web | the tray from the app: `SetTrayMenu(items)` (text, enabled, checked, on click), `SetTrayBadge(n)` or `SetTrayIcon(png)` + `SetTrayTooltip(text)`; today the menu is fixed to Show and Quit | passes: mail (unread), chat (mentions), podcast (downloads) on desktop-web | Show/Quit only; the badge in the window title |
| **R309** | desktop-web | app-spec's protocol (notifications, streams) over the page bridge, so a page in a desktop-web window talks to a daemon without a loopback port (`desktopWeb.caller` carries unary calls only today) | passes: any suite GUI built on desktop-web over a daemon | a loopback server per GUI window with `Launch` (6.1) |
| **R310** | networking-http-client | `Download`'s `Checksum` hashing as the bytes arrive (re-reading from disk only what an earlier run left), saving a second read of large files | passes: every downloader (podcasts, updates); small | the hash from disk after the download (today's behaviour) |

**Not gaps** (checked):
- **Version ordering**: app versions are ordered by the signed release
  sequence (decision), never by comparing strings; `min_os` needs only a
  numeric part-by-part compare, which xtend-strings' `NaturalCompare`
  gives. No row.
- **Extraction limits**: vfs-source-archive-tar/zip already have
  `MaxEntries` and `MaxUnpacked` (R96), and vfs-source-disk refuses writes
  escaping its root; only the link and mode parts remain (R307).
- **Canonical JSON**: `jsontext.Value.Canonicalize` (stdlib, as
  xtend-json's readme says).
- **Download resume, size cap, checksum**: networking-http-client
  `Download` has them.
- tray, notifications, deep links, single instance: desktop-web (besides
  R308).

---

## 12. Milestones

Each milestone ends with the pre-try gate passing
(`python3 ~/go/src/goframework.io/tools/pretry.py appkatalog`): the race
suite (e2e and the smoke's host part), the programs built as `build.sh`
builds them, and `e2e/smoke/vm.py` in desk with fresh homes. The smoke
starts a **local static registry** (the packager's `registry build` output
served by a tiny file server program in the smoke folder, or `file://`)
and fixture apps (small archives with a shell or Go program, built by the
smoke's host part), so nothing reaches the internet. Every step below is
a named smoke step.

| milestone | builds | testable by | gate covers |
|---|---|---|---|
| **M1: format, packager, static registry, CLI, daemon install** | the record types, validation, canonical signing; packager `init`, `check`, `build`, `sign`, `key new`, `verify`, `registry add/approve/build/check/keyring`; appkatalogd (state, refresh, trust, the pipeline, shims, pins, remove, switch, policies, cache); appkatalog-shim; the CLI; desktop entries on Linux | unit tests and fuzzing of every parser (manifest, index, proof, pin file, archives' names); e2e: packager -> registry -> daemon -> install, update, switch, pin, remove; every threat of 3.7 as a test (a tampered manifest, an expired index, a rolled-back serial, a bomb, an escaping link, a revoked key, a key change, a wrong mirror) | host: TestSmoke drives the CLI; VM: install a fixture app, run it through its shim, a folder pin picks another version, the menu entry appears (the .desktop file and its icon), remove with data |
| **M2: the UIs** | the page (list, details, settings), appkatalog-wui, appkatalog-gui (desktop-web, tray, notifications), appkatalog-tui | the page's own tests (node), terminal-ui tests headless, e2e | VM: GUI at its first size within 1366x768, a row's Install shows live progress and becomes the version pair without a reload, the Update button and Update all, details tabs, screenshot strip, Settings registries; TUI in a real terminal the same tasks; WUI in Chromium by its launch link. The GUI's controls get accessible names (the gate drives by them) |
| **M3: the store service** (built 2026-11-19, 9.5a) | appkatalog-registry: signed uploads, checks, queue, review page, takedowns, static output, ACME | e2e: packager `publish` to a local registry service, a first publisher waiting, a curator approving in the page, yank/revoke reaching a daemon | VM: the service with a test CA, publish, approve in Chromium, the daemon sees the badge, then a yank |
| **M4: fleet** (built 2026-11-19, 10.4) | appkatalog-fleet, the daemon's client mode, system-wide installs | e2e: enrol (the system daemon; a user's daemon refuses `fleet join`), required install, pinned version, deny, `user_installs` applied to a user's daemon, reports, failures reported | VM: the system daemon enrolled; a required system-wide install (as root in the VM) seen by a user |
| **M5: brands, other OSes, packages** (brands, OS packages deb/rpm/pkg, self-update and icons built 2026-11-19, 8.6 and 1.2; MSI, macOS .pkg and R304 not yet) | packager `brand`; Windows and macOS desktop integration; OS packages; self-update | e2e: a branded build with a locked registry refusing a swapped config; self-update from a local registry | VM: the branded GUI shows the brand's name and colours; w11 VM: Start menu entry and file type (vm-tests.py) |

Before M1 starts: the owner's approval of this spec (section 13's
answers are folded in), and the ledger rows R304 to R310 dispatched (M1
can start with the workarounds). Open question 12 (the GUI's chrome) is
needed before M2's GUI; open question 18 (code signing) before M5's
packages.

---

## 13. Questions for the owner: answered and open

The owner answered on 2026-11-18 (decisions.md, "Spec open questions, the
owner's answers"); the spec above follows each answer. A short record:

| # | question | answer | where |
|---|---|---|---|
| 1 | app ID and a short form | full IDs always shown (`codemodify.net/commander`); no short form | 3.1, 4.6, 6.2, 6.9, 7 |
| 2 | appkatalog's own publisher ID | `codemodify.net/appkatalog` (2026-11-29; was `appkatalog.net/appkatalog`: appkatalog.net publishes nothing) | 1.1 |
| 3 | two files called appkatalog.json | the authoring file is `appkatalog-app.json`; the proof file stays `appkatalog.json` | 3.2, 8.1, 8.2 |
| 4 | DNS TXT proofs | dropped: only the HTTPS `.well-known` file and the code host's repository | 3.1, 3.2 |
| 5 | what the publisher signs | every field of a version except its download URLs, plus a signed app record | 2.3 |
| 6 | a key change without a rotation | blocks that app's updates until the user accepts (Accept in the details window); brands may forbid accepting | 3.3 |
| 7 | registry keys | an offline root key signs separate online keys (index, approvals) | 3.5 |
| 8 | folders | `~/.appkatalog` for every edition, brands included; brand names only in the UI | 4.1, 8.5 |
| 9 | the pin file | `.appkatalog-pins`, one `<app> <version>` per line; a pinned version not installed makes the shim fail with the install command, never a download | 4.6 |
| 10 | brands and program names | programs keep the `appkatalog*` names; a brand changes only what people see | 8.5 |
| 11 | the GUI's link to the daemon | a loopback server now (the WUI's code); desktop-web's bridge (R309) later | 6.1 |
| 13 | agoratool's storage footer | kept (apps and cache size, Clear cache): an owner-approved exception to the no-status-bar rule | 6.2, 6.5, 6.6 |
| 14 | screenshots in the TUI | terminal pictures where the terminal can show them, half blocks elsewhere | 6.9 |
| 15 | fleet enrolment | the system daemon only (an admin enrols the machine) | 4.7, 10.1 |
| 16 | managing another machine | CLI and TUI `--daemon` first; a "Connect to..." entry in the GUI's Settings later | 4.4, 6.9 |
| 17 | a short command name | `appk`, a second name for the CLI | 7 |
| 19 | yanked versions | installable only explicitly, from the CLI only (`install <app>@<v> --allow-yanked`) | 3.6, 7 |
| 20 | the defaults | confirmed: index expiry 7 days; refresh every 6 h; 3 parallel downloads; 2 GiB cache cap; 16 GiB unpacked cap per package; WUI port 50140; a channel includes the more stable ones | 2.1, 4.2, 4.3, 4.5, 5.2, 6.1 |
| 21 | the keys | approved as proposed, with Alt+X quitting the TUI and no Ctrl+Q | 6.8 |

**Still open:**

12. **The GUI's chrome and theme** (pending). The suite's GUI rules
    (title-bar controls, Breeze light, a theme picker) are desktop-ui's;
    this GUI is a page in desktop-web (decision). The owner expected
    desktop-web's thin and fat renderers to draw inside a desktop-ui
    frame; today each has its own native window (the thin one keeps the
    system's title bar, so "Update all in the title bar" would become the
    page's top bar under it; a frameless window needs the fat renderer,
    CEF, 1.5 GB). An investigation (prototypes in the VMs) comes before
    the decision. Themes until then: Light (default) and Dark, as the
    pages.
18. **Code signing of appkatalog's own Windows and macOS downloads**
    (decided later). Its programs would need Authenticode and Apple
    notarisation for a smooth install (SmartScreen, Gatekeeper). Apps
    installed through appkatalog are not quarantined, so they run
    unsigned (5.5).
