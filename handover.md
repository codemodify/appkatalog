# appkatalog: handover

## What it is
A general, white-label, cross-platform app market, the rebuild of
agoratool (frozen at its commit a29d0c3) on goframework. The owner owns
appkatalog.com and appkatalog.net. docs/spec.md is the design (approved
by the owner's "build everything agreed", 2026-11-18), docs/decisions.md
every owner decision.

Programs (spec 1): appkatalogd (daemon, owns state), appkatalog (CLI,
also `appk`), appkatalog-shim, appkatalog-packager: **built (M1)**;
appkatalog-tui, appkatalog-wui and appkatalog-gui (desktop-web fat,
PageTitleBar): **built (M2)**; appkatalog-registry (the store
service): **built (M3)**; appkatalog-fleet, the system daemon and
remote access: **built (M4)**.

## Layout
| folder | is |
|---|---|
| `akapi/` | the daemon's API, `akapi.Katalog` (stub generated: `go generate ./akapi`; drift test) and the jobs state event |
| `daemon/` | appkatalogd: app-as-service-w-plugins, clients on a Unix socket only (LocalSockets), `install`/`uninstall` the user service |
| `cli/` | appkatalog (and appk): cliflags, the operands its positional arguments (goframework R144), terminal-progress-line, `--json` |
| `shim/` | appkatalog-shim: standard library only (internal/launch), exec on POSIX, a job object on Windows |
| `packager/`, `internal/pack/` | appkatalog-packager and its library (the e2e fixtures use the library) |
| `internal/format/` | every document of the registry format and the validation rules (spec 2.3) |
| `internal/sign/` | the signed bytes (spec 3.4), key IDs, key files (goframework R306 closed app-only) |
| `internal/registry/` | reading a static registry as a client: the index chain (spec 3.5), pinned files, approvals |
| `internal/service/` | the daemon's core: state, registries, trust, jobs, the install pipeline, shims, pins, remove, switch, policies, cache |
| `internal/launch/` | appkatalog's layout (~/.appkatalog: bin, apps, shims, staging; ~/.data/appkatalog: state, cache) and the shim's resolution (owner, folder pin, active, commands.json); shared by the shim and `appkatalog run` |
| `internal/desktop/` | desktop entries on Linux and the BSDs (the R304 workaround) |
| `internal/link/` | the Go clients' connection (ensure starts the daemon on the default address) |
| `web/` | the page of the WUI and the GUI (TypeScript; `web/build.sh` with tsc and esbuild into `internal/page`; `node --test src/`); `src/akapi.ts` generated (`go generate ./akapi`) |
| `internal/page/`, `internal/pagesrv/` | the built page (embedded) and its loopback server: Hosts, Origins, CSP, Launch, `/clients` passed on to the daemon's pages socket, `/media/<sha256>.png`, `POST /open`; `Backend` (the server's own link, the daemon started) |
| `wui/` | appkatalog-wui (127.0.0.1:50140, sign-in on; `link`, `open`) |
| `tui/` | appkatalog-tui (terminal-ui, terminal-ui-widgets) |
| `gui/` | appkatalog-gui (desktop-web fat, `go build -tags fat ./gui`; frameless, PageTitleBar; the page served by desktop-web from gui/files.go at https://appkatalog.invalid, no port (R338); Open and the start at login bound calls; tray: Open, Update all (N), Quit, the count on the icon (R308); notifications; start at login asked at the first start) |
| `registry/`, `internal/store/` | appkatalog-registry, the store service (spec 9): signed uploads, checks, the review page, takedowns, the static registry it serves |
| `fleet/`, `internal/fleet/`, `fleetapi/` | appkatalog-fleet (spec 10) and its contract with the machines and its admins |
| `internal/unpack/` | the install pipeline's unpacking, shared by appkatalogd and the store's checks |
| `e2e/smoke/testca/` | test tooling: a throwaway CA for the store's VM steps (never shipped) |
| `internal/layoutmove/` | the one-time move to the suite's layout (2026-11-26): the daemon's state, cache and owners, the GUI's desktop-web folder |
| `internal/open/` | Open: an installed app's shim started detached from the UI's process |
| `e2e/` | the threats of spec 3.7 as tests (in process), TestSmoke (the built programs), `e2e/smoke/` the pre-try gate's entry |

## The owner's rules
- docs/decisions.md holds every design decision (2026-11-17/18). Follow it.
- The suite rules: ../CLAUDE.md (framework first, std lib only, the loop,
  capped.sh, GOPROXY=off, commit locally only, no attribution).
- Keys (when the UIs come): only the approved ones (decisions.md 21).

## Build, test, run (checked 2026-11-18, M2)
```sh
B=/some/bin
capped.sh env -i HOME=$HOME PATH=$PATH GOPROXY=off GOMEMLIMIT=2GiB GOFLAGS=-p=4 DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent \
  sh -c "go build -o $B/appkatalogd ./daemon && go build -o $B/appkatalog ./cli && go build -o $B/appkatalog-shim ./shim && go build -o $B/appkatalog-packager ./packager"
(cd web && ./build.sh && node --test src/)                     # the page, after any change to web/ (commit internal/page too)
capped.sh env -i ... go test -race ./...                       # e2e included (about 50 s: TestTUI, TestWUI too)
capped.sh env -i ... GOOS=windows go vet ./...                 # linux, windows, darwin, freebsd: clean
python3 ~/go/src/goframework.io/tools/pretry.py appkatalog     # the pre-try gate
```
A try by hand (a temp home; the runtime folder short: a socket path has at
most 107 bytes):
```sh
appkatalog-packager key new --out pub.key --publisher example.com > pub.out   # 1st line: id:ed25519:key; then the proof file
appkatalog-packager key new --out root.key; ... index.key; ... approval.key
appkatalog-packager init --app example.com/hello --platforms linux/amd64 app/   # fill app/dist/linux-amd64/, edit appkatalog-app.json
appkatalog-packager build --version 1.0 --seq 1 app/ && appkatalog-packager sign --key pub.key app/out/1.0
appkatalog-packager registry init reg test.example --url file://$PWD/reg/
appkatalog-packager registry keyring reg --root root.key --index <index pub> --approval <approval pub>
appkatalog-packager registry add reg app/out/1.0 --proof proof.json --host && appkatalog-packager registry build reg --index-key index.key
HOME=... XDG_RUNTIME_DIR=... appkatalogd &
appkatalog registry add file://$PWD/reg/ --key <root pub>
appkatalog install hello && ~/.appkatalog/bin/hello     # offline: the keys the registry vouches for are pinned
appkatalog-tui                                           # Alt+X quits
appkatalog-wui & appkatalog-wui open                     # the page in the browser, signed in by a one-time link
```

## Where it stands
- 2026-11-18: repository created, design decided, docs/spec.md written and
  revised with the owner's answers (see git log for the docs commits).
- **2026-11-18: M1 built** (the owner: "build everything agreed"):
  - goframework first: R305 (vfs-source-disk 06f50cc: Places.Bin and
    `pathenv`; system-native-windows 18ad20c), R307 (vfs-operations
    4dbeb66 ConfineLinks/SafeModes, vfs-tests 5d5a9bf), R310
    (networking-http-client eb3be2b, hashing while downloading), R306
    closed app-only; ledger goframework 2cc79d4.
  - appkatalog b76a210 (format, sign, registry), d11a028 (packager),
    7d37940 (gofmt), d23a1f2 (daemon, CLI, shim), ed7c9ff (e2e, smoke).
  - `go test -race ./...` passes; vet clean on linux, windows, darwin,
    freebsd. **Pre-try gate 2026-11-18: PASS** (tests 39 s, build 2 s,
    VM 9/9 steps in desk: fixtures by the packager, daemon, registry by
    root key, install and shim, menu entry and icons, update and switch,
    folder pin, attacks refused, remove with data).
  - TestHTTPSRegistry: a registry over TLS, a cut download resumed, other
    bytes refused (R310 checked in real use); ledger goframework e9f2e58
    (R305/R307/R310 closed, R317/R318 filed).
- What M1 does not do yet (later milestones, the CLI says so): remote
  daemons (`--daemon wss://`, `remote`), `--system` and fleet, the UIs,
  the store service, brands, Windows/macOS desktop entries (the shim and
  the pipeline build and vet for every OS; Windows' shim and job object
  are untested in a VM).

- **2026-11-18: after M1, the index vouches for publishers' keys**
  (owner): 3d00eb8 (format, packager, check, daemon fallback, tests,
  spec 2.1/3.2/3.7, examples re-signed with new throwaway keys).
- **2026-11-18: M2 (the UIs), all but the GUI's wiring**:
  8366c30 (akapi: the catalogue state, Media, rows/details for the UIs;
  the daemon's pages socket appkatalogd-web.sock), b3bb989 (TUI),
  4dc5dbc (page, pagesrv, WUI, TestWUI), c95f270 (VM smoke of TUI and
  WUI), and the commit after it (handover, TUI smoke fix). **Pre-try
  gate 2026-11-18 19:36: PASS** (tests 50 s with the page's node tests,
  build 4 s, VM 76 s: CLI, TUI and WUI steps, the GUI not yet); vet
  clean on linux, windows, darwin, freebsd.
  - **The GUI (2026-11-18 night)**: desktop-web 52e1f12 (PageTitleBar,
    another agent) and b73bc21 (R308, the tray from the program: this
    session); the fat wrapper rebuilt in desk (API 3, desktop-web-fat.py
    setup and build under desk's lock: /var/tmp/gfdwfat/run, which
    vm_gui.py lays the GUI beside); smoke.json builds appkatalog-gui with
    -tags fat; vm_gui.py drives it by its keys and reads it by its
    pictures (Chromium's page is not on AT-SPI here): the first start's
    question, Ctrl+Enter update (the shim), details, Versions, Settings,
    no system frame. appkatalog-tui takes a terminal's late answers to
    the start's probe (R328 closed, 3f53d20: OnCapabilities binds the
    page's keys again; the 1 s ProbeTimeout gone).
    Rebuild the wrapper whenever fat-native changes.

- **2026-11-19: M3, the store service**: caps in MB (ddbee78); the store
  (see the commit after it): `internal/store` and appkatalog-registry
  over `internal/pack`'s registry folder; `internal/unpack` shared with
  the daemon; the packager's `publish`, `store status`, `store yank`;
  e2e TestStore (publish, a new publisher waiting, the curator's sign-in
  and approve, the daemon installing, a known publisher live at once, the
  badge, the publisher's yank, the revoke, the removal, a replay, another
  key, a taken-over proof location, a corrupt file, the folder's private
  files); the VM's store steps (vm_store.py: a test CA, the store over
  TLS, publish, approve in Chromium, install, badge, yank). Gate PASS.
  Try: try/build.sh appkatalog, try/appkatalog-test-registry.sh,
  try/appkatalog-TRY.txt (nothing launched).

- **2026-11-19: M4, the fleet, the system daemon, remote access** (see
  the commit after dd61861): spec 10.4 says what was built. e2e TestFleet
  (in process: enrol, the code once, a user's daemon refused, the
  registry added, a required app pinned and held, reports, a failure,
  the users' rules, a new policy, an older serial refused) and TestRemote
  (the built programs: wss://, tokens and roles, fingerprints, revoke);
  the VM: vm_fleet.py (the fleet over TLS, the system daemon enrolled by
  the CLI, the required app installed from the store system-wide and run,
  the inventory, a user's daemon managed, a new policy).

- **2026-11-18: M5, brands** (the commit after 91400ed; spec 8.6):
  internal/brand (the edition baked in), format.Brand and the signed
  config, the daemon's brand (its registries locked, users' registries,
  the policy as a floor, newer configs from config_url), the packager's
  brand init, sign-config, build; the page and the TUI show the brand.
  e2e TestBrand (in process, and the edition's daemon built with the
  brand baked in) (3aa24ad).
- **2026-11-19: cliflags for appkatalog-fleet and -registry** (9b06156;
  policy sign/push --policy, curator-token --name; machine's ID a
  positional since R144).
- **2026-11-19: M5's rest** (spec 1.2): OS packages (`appkatalog-packager
  os-package`, internal/ospkg: deb, rpm, FreeBSD pkg; checked with dpkg,
  rpm, pkg in the debian13 and fbsd VMs; the writers goframework's
  packaging-deb, -rpm and -freebsd-pkg since R330), self-update
  (internal/selfupdate, service/self.go, the hand-off in every program;
  e2e TestSelfUpdate), the edition's icons (internal/icons, brand build's
  OUT/icons; R331 for .ico/.icns codecs). Not built: MSI, macOS .pkg
  (R330).
- **2026-11-19: R338 adopted** (desktop-web embedded files): the GUI has
  no loopback server and no port: gui/files.go gives desktop-web the
  page, fonts, mark, logo and the daemon's pictures (5 s timeout); Open
  and the start at login are bound calls; fat-native rebuilt for wrapper
  API 4 in desk. Checked: the desk gate's GUI and brand steps (a new one:
  the GUI listens on no port) and w11's thin GUI (e2e/smoke/w11.py PASS).
- **2026-11-19: the owner's answers built** (docs/decisions.md "M3, M4,
  M5 and the OS packages"), each step gated: bae075f (decisions, the
  store never hosts files, brand build makes the GUI unless --no-gui),
  6f73b79 (store: accept a new key after a lost one; rate limits per
  address and per publisher; since 3f53d20 resilience.KeyedLimiter and
  httpserver.RateLimitBy, R337 closed),
  af1bcf1 (OS packages: prereleases, dependencies, a disabled system
  unit, brand editions side by side, --runtime), 34120ef (fleet: the
  groups' registries, the update window, apps installed for everyone in
  users' lists read-only, system-wide desktop entries; the system daemon
  runs without HOME), and the branded edition in the VM gate (the
  brandtest tag bakes e2e/smoke/brand, test keys only; vm_brand.py: its
  locked registry, the WUI and the fat GUI showing the brand). Not
  checked: the rpm dependencies on Fedora/RHEL (no VM).
- **2026-11-20: the Windows 11 smoke is in the pre-try gate**:
  `python3 ~/go/src/goframework.io/tools/pretry.py appkatalog --steps w11`
  (or `--steps all`; the default stays tests, build, vm). smoke.json's
  "w11" entry builds appkatalogd, appkatalog, appkatalog-shim and the
  thin appkatalog-gui for windows/amd64; e2e/smoke/w11.py is now only
  appkatalog's own steps on the gate's Windows Smoke (pretry_w11.py: the
  VM, the lock, the build, an agent in the desktop session for UI
  Automation, keys, clicks, pictures). The fixtures use the gate's Linux
  appkatalog-packager (s.host_bins). appkatalog runs in the desktop
  user's own profile (the shell's Start menu, file types and schemes read
  it); ~\.appkatalog is removed before and after. Before the move the
  old script passed (R333's steps run for the first time: PASS), after it
  the gate passes too (w11 part about 65 s, about 5 min with the VM's
  boot); its results go into <out>/appkatalog/w11/.
- **2026-11-19: Windows 11 checked** (e2e/smoke/w11.py, by hand then, not in
  the gate):
  a menu app installed through appkatalog in the w11 VM: the Start menu
  shortcut (appkatalog\AK Note.lnk to the shim), the file type
  (OpenWithProgids, ProgID), the URL scheme taken (said yes) and a link
  starting the app, RegisteredApplications, the job's note that Windows
  leaves the file type's default to the person, the shim, the thin GUI
  (WebView2) showing the daemon's list over the relay (UI Automation and
  a screenshot), remove taking all of it away: PASS. Fixed on the way:
  defaults are set at once and only probed one by one where the system
  refuses some. Found: the GUI window cascades off a 1280x800 screen
  (desktop-web, R333). The Mac: unreachable, skipped.
- **2026-11-19: R304, R309, R331 adopted**: internal/desktop is a thin
  adapter over system-desktop-entries (one entry per command, SetDefault
  only for what was said yes to, ErrNotSupported as a job note, Remove by
  ID, an earlier files list removed once); brand build's .ico/.icns from
  codecs-image-ico Encode and codecs-image-icns; the GUI's page reaches
  the daemon through desktop-web's relay to appkatalogd.sock (pagesrv
  without /clients for it, GET /link tells the page). Spec 5.5, 6.1.
- **2026-11-20: R144 and R211 adopted.** R144 (cliflags 3fb1c07, 3bfb916):
  the operands are cliflags' positional arguments; the CLI's `rewrite`
  and the packager's `operands` passes are gone (the packager keeps
  joinLists for its repeated list flags). New command lines: `registry
  init DIR ID --url U`, `brand init DIR ID --name N --key K`,
  `appkatalog-fleet machine ID`, `appkatalog pin <app> <version>
  [<dir>]`, `unpin <app> [<dir>]`, `run <app> -- <args>...`. The old
  `--app/--id/--dir...` forms are not kept; a value starting with `-` is
  `--flag=-value`. R211 (terminal-ui-widgets e300f05, 7f06b9a): the
  page's Remove... (GUI and WUI) focuses Cancel; the TUI's Remove...
  has Cancel as its Enter default (Remove still drawn as the main
  action), Remove registry DefaultButton(1); the gate's WUI step checks
  it (gate PASS 2026-11-20, 339 s). Not a confirm today: the page's Settings' registry Remove acts at
  once (the TUI asks): a parity question for the owner.
- **2026-11-20 (later): R330, R317, R318, R319, R320, R321 adopted, the
  page's registry Remove asks (R211 parity).** 7270ec9 (the page's
  Settings: Remove registry asks, Cancel focused; the gate checks it),
  e2d4757 (R318: tar.NoAbsolute, absolute entries refused), eaa67a7
  (R317: tar.Times/zip.Times, every folder and link at the published
  time), dd96f37 (R319: Installed only (N) through Checkbox.SetTitle),
  be9a580 (R320: RadioGroup.SetOptions for Hold at), 1fb8a06 (R321:
  checked, raw HTML left out), 215820d (R330: internal/ospkg writes with
  packaging-deb/-rpm/-freebsd-pkg; its writers gone; deb and rpm read back
  with ar and bsdtar), 0b314d1 (a data race in the store's snapshot, found
  by the gate). Gate PASS 2026-11-20 (1491 s). go.mod requires no
  goframework module (the workspace provides them all, the new four too).
  **R333 checked 2026-11-20** in w11: the window opens centred in the work
  area, inside it, every Details button on the screen (PASS, the old
  script and the gate's w11 part).
- **2026-11-20 (night): R363 adopted** (terminal-ui-widgets 69f182c,
  68c608b): Remove registry's confirm takes PrimaryButton(0) beside
  DefaultButton(1): Remove keeps the accent, Cancel the focus and Enter;
  the Remove... dialog already did (SetPrimary, SetDefault). No "Replace
  it?" question in appkatalog. The gate's TUI Versions step retries Right
  after a dropped key. Gate PASS on desk and w11 (854 s).

- **2026-11-21: the suite in a local registry** (the owner: publish the
  suite to a local appkatalog registry and browse and install it). Each app
  has its release manifest, appkatalog-app.json with art/appkatalog/ (icon,
  screenshots from its gates), committed in its own repository: publisher
  codemodify.net, IDs codemodify.net/<app>, commander one app (in the
  commander repo), linux/amd64, no version (the owner decides releases).
  try/appkatalog-suite-registry.sh builds every app from its repository,
  packages it (a draft version, 0.0.0-local, seq 1, channel stable: the
  owner's to set, kept in the script, not a release), signs with throwaway keys and
  makes the file:// registry suite.local in try/appkatalog-suite-*/, with a
  throwaway home (see try/appkatalog-TRY.txt). Checked in desk
  (scratchpad suite/deskapps/suite-check, pretry with GOFRAMEWORK_APPS and
  --bins: desk3 PASS 2764 s for 13 apps, desk4 for office-present): every app listed, icons and screenshots, each
  details page in the fat GUI, each installed with --defaults (menu
  entries, file types in mimeapps.list), each main program started through
  its shim. The office apps added once their new icons landed (office-present last;
  checked in desk alone, desk4 PASS). All 14 apps in suite.local
  (try/appkatalog-suite-khNesR, commander with its vector logo). Not packaged:
  appkatalog itself (its command names are reserved for it), office-shared
  (a library). try/appkatalog-test-registry.sh fixed for R144's command line.

- **2026-11-21: R384 checked** (desktop-web 08f5756, the fat GUI dying at
  its start on KDE Plasma's Wayland): d3dce03, a gate step under KWin's
  virtual Wayland with Xwayland and Plasma's variables, no
  CWV_OZONE_PLATFORM (appkatalog never set it): the GUI built against the
  workspace runs after 25 s, no X error, its window an X client 1200x700
  with _MOTIF_WM_HINTS decorations 0 (no frame of KWin's). Gate PASS on
  desk and w11 (781 s, gate6). The owner's try on Plasma is next (try/ is
  the coordinator's to rebuild).

- **2026-11-22: the owner's tweaks** (161b03d, 49b67ef):
  - Rows (page: GUI and WUI): the icon centred on three lines, "Title
    (summary)", the app ID, a terminal glyph and `appk install <id>` in
    monospace; the actions as icons in four fixed places: run (an
    installed app with a menu entry), download, or the update arrow in
    red while an update waits, copy (exactly that line; a check and
    "copied" for 1.2 s, and a toast), info. **Choice:** when installed and
    current the download icon is shown **disabled** (not hidden), so the
    icons keep their columns from row to row; run is disabled the same
    way before an install or for a command-line app (its tip says why).
    The version pair and the registry chip stay, under the icons.
  - Title bar: Update all as an icon with a red count badge (only while
    updates wait), refresh (spins while it refreshes), gear.
  - No icon: two initials on a gradient picked from the app ID
    (agoratool's palette and dark inset; FNV-1a of the ID).
  - Details: run, install/update, remove (trash) and close (x) icons in
    the title bar (**choice:** install/update kept there too, between run
    and remove, as on the row: the owner named run and remove; without it
    the details had no install), the install line and copy under the
    title; Versions: check (make active), trash, download, info (the
    version's changelog, opened inline; no info icon without one), each
    installed version's folder under its number (akapi
    `VersionInfo.Folder`, the daemon's layout).
  - **Changelog:** no new field: the signed release already has an
    optional `notes` (the authoring file's `notes.from`: a CHANGELOG's
    section or a notes folder, spec 2), shown per version.
  - TUI (what translates): rows of three lines (the version pair and
    action on the title line; ID and badges; `$ appk install <id>` with
    a Copy button), the details' install line and Copy under the title
    (in place of the ID's own line, which kept Versions' rows above the
    fold in the gate's 80x25 terminal; f54ab6f).
    No new keys (decisions.md 21): Copy is a button.
  - The name: **App Katalog** in the GUI window title, the page's title
    and title bar, the TUI header, the tray tooltip, the Linux menu
    entry's Name, the MSI's Start menu shortcut and product name, the
    autostart entry, Settings' About and credit. Program names, the CLI
    and `appk` unchanged; the Start menu folder of installed apps stays
    "appkatalog".
  - **The blurry tray icon:** desktop-web resamples every tray icon to 32
    px and puts one under 60% visible (the old 64 px mark: 52%) on a light
    32 px tile at 24 px, which the tray scales again (one IconPixmap).
    Now gui/icon.go draws the mark from an SVG at exactly 32 px,
    pixel-aligned, 70% visible: desktop-web keeps it untouched
    (TestTrayIconSharp). **2026-11-28 (the owner): drawn at build time,
    not at run time** (graphics-svg cost the GUI about 1 MB):
    internal/trayicon embeds the mark as PNGs at 16, 20, 22, 24, 32, 40,
    48 and 64 px, written by `go generate ./internal/trayicon` (its gen
    draws internal/trayicon/render's SVG with graphics-svg, a dev tool);
    the GUI takes the size nearest 32 (trayicon.PNG). Change the mark in
    render.Mark and run go generate: TestEmbeddedMatchesTheVectors fails
    until the PNGs match the vectors pixel for pixel. graphics-svg is no
    longer linked into appkatalog-gui (12.61 to 11.63 MB stripped). Before/after as a 22 px tray draws them:
    scratchpad tray/before-22.png and tray/after-22.png. Framework rows
    for the next release: **R394** (several pixmap sizes, the Windows
    tray's size per DPI, no tile for a program's own icon) and **R395**
    (the Windows tray never makes an HICON from the icon: w11 shows the
    generic application icon; no app-side fix possible).
  - Checked: `go test -race ./...`, vet on linux, windows, darwin,
    freebsd clean; `node --test src/`; **pretry.py appkatalog --steps all
    PASS on desk and w11** (scratchpad ak-tweaks2, 388 s; the first run,
    ak-tweaks1, failed the TUI's Versions fold, fixed in f54ab6f). The
    desk KWin step now reads the tray's IconPixmap off the bus (32x32,
    clear corner; gui-tray-pixmap.png, gui-tray-22.png). Sway's tray is
    off in the gate (GOFRAMEWORK_DESKTOP_UI_TRAY=off) and desk has no
    plasmashell: no picture of a real tray panel; w11's tray shows the
    generic icon (R395). try/appkatalog rebuilt.
- **2026-11-22, the owner's second round** (60766ec, 2d64632):
  - Rows (GUI, WUI, TUI): the title alone on the first line (no summary)
    and no registry anywhere on the row (the chip under the icons gone;
    the cloud's tip "Latest on <channel>"); the details keep the
    registries. Still three lines, the icon centred.
  - **Decision (the owner, 2026-11-22), GUI and WUI:** Settings in
    agoratool's look: "Settings" and an x, groups with a title bar (UI:
    Theme, Corners, Language; Registries: + add row, refresh/up/down/trash
    icons per entry; Updates; Startup; Storage; Trust; Organisation;
    About), credit left in the footer, Close and Save. Staged: the theme
    and corners preview live; Save keeps (look per browser in
    localStorage appkatalog-theme/appkatalog-rounded, daemon settings,
    start at login); Close/x/Escape revert. Theme: agoratool's four, Light
    (= Breeze light, default), Light HC, Dark (= Breeze dark), Dark HC
    (agoratool's colours); Corners: Square (default) or Rounded (14/10 px,
    agoratool's), across every control. Pickers preview their option in
    agoratool's colours, the picked one ringed blue; arrows move in a
    picker (the GUI gate drives it so). **Choices:** a registry's own
    buttons still act at once (not staged); the default corners are
    Square, per the owner's later word (the earlier "current corners" were
    4-8 px). The TUI keeps Light/Dark, its Settings now in the same groups
    (a title bar each). web/src/appearance.ts holds the look.
  - Checked: race tests, vet linux/windows/darwin/freebsd, node tests;
    **gate PASS desk and w11** (scratchpad ak-rows3, 371 s; ak-rows1 failed
    only w11's list step, which waited for the registry on the row, fixed;
    ak-rows2 failed the GUI's corners step, the change under 1% of the
    picture, fixed). Screenshots: vm/{gui,wui}-settings-<theme>-<corners>.png.
    try/appkatalog rebuilt.
- **2026-11-22, the owner's third round** (e15152d):
  - Rows (GUI, WUI, TUI): title / install line / versions; no ID line
    (the install line holds it); the version pair and badges are the third
    line, actions at the right, icon centred. Not installed: agoratool's
    three crosses in red (its U+26CC between middle dots; **choice:** drawn
    as SVG lines in the page, as neither GoFramework font has U+26CC;
    `×·×·×` in the TUI); none published: the same, muted.
  - Settings: no "powered by" footer (the TUI keeps its About credit: it
    has no footer); groups and contents tighter to the dialog's sides.
  - Details (GUI, WUI): header icon, title, "by" publisher, install/update
    and close; **run and remove left the header:** run is the row's icon
    (and Ctrl+Enter), removing is each version's trash in Versions (and
    Delete), where agoratool has them. Overview in agoratool's panels
    (summary+description; facts grid: publisher, app ID, licence, links,
    asks for, data, key; registry; screenshots). Versions: settings panels,
    then a striped table: number (latest)/(active)/(installed) and folder,
    "released:", channels and size, then check, trash/download, changelog
    in fixed places. TUI: head is title, "by" publisher, install line with
    Install/Update at the right (Open and Remove… gone), publisher and
    registries in Overview, versions "2.0 (latest) (active)  released: ...".
  - Checked: race tests, vet ×4, node tests; **gate PASS desk and w11**
    (scratchpad ak-r3d, 378 s). Earlier tries: ak-r3a (the GUI update step's
    picture changes under 1% now: fixed), ak-r3c (infra: the WUI's port
    50140 was taken in desk, left by the run I stopped; passed next run).
    try/appkatalog rebuilt.
- **2026-11-22, the owner's fourth round: the details** (af37ee9):
  - No `appk install` line in the details (the row has it).
  - URLs: text, then a grey icon-only external-link button. GUI/WUI: an
    `<a target=_blank>`; the WUI's browser opens a tab, the GUI's
    desktop-web hands a new-window navigation outside its origin to the
    system's browser (Permissions.External = ExternalBrowser,
    platform.OpenURI): the framework's way, nothing hand-rolled. TUI: the
    URL and an Open button through system-open (sysopen.URI, https/http
    only; file:// registry URLs get no button).
  - Publisher: status icon (green check: proven by the proof location,
    i.e. pinned from it, read, no change, no revoked key; amber warning
    otherwise), name, then Proof (URL, open, "read <date>" /
    "unreachable: <why>"), Vouched by (registry, URL, checked date; only
    when vouching was used), Key (short ID, full in tooltip, pinned date).
    The daemon now keeps the proof's last error and the vouching index's
    checked time in trust.json and sends Proof/Checked/ProofError/
    VouchedChecked in akapi.Publisher.
  - App "Hello (example.com/hello)"; Licence: LicenseRef-* as words, SPDX
    as is, the manifest's `license.url` (the format has it) with open;
    links and registries with their URLs.
  - Gate PASS desk and w11 (scratchpad ak-r4c, 414 s). The gate shows only
    the vouched (warning) case: the VM has no network, so no proof
    location is ever read (a proven case needs an HTTPS proof server the
    daemon trusts; not in the gate). try/appkatalog rebuilt.
- **2026-11-22, the owner's fifth round** (6b29ae3):
  - Rows: lines 2 and 3 smaller (12/11.5 px) in GUI/WUI; Muted in the TUI.
  - Publisher Status line with a technical reason (proven / proof file
    missing (HTTP 404) / proof file: HTTP n / proof file invalid / proof
    host unreachable: x / proof not checked yet / key not in proof / key
    changed, no signed rotation / key revoked / key not pinned yet). The
    daemon classifies proof errors and re-reads, in the background, a
    proof never read (old trust.json pins, unpinned publishers) when the
    details are asked for; App never waits. e2e TestProofReasons.
  - Why the owner saw no reason and no licence button: the suite
    packages DO carry license.url (all 14 manifests:
    https://licenseplanet.net/the-free-license; the registry's apps/*.json
    have it), and af37ee9's daemon sends it; their pins predate the
    recorded proof errors. Most likely the owner's appkatalogd was still
    the older binary (the GUI connects to a running daemon): quit the GUI
    from its tray and stop appkatalogd so the rebuilt one starts. **No
    registry rebuild is needed.**
  - Licence button fallback: license.url, else spdx.org/licenses/<ID>.html
    for a single SPDX-listed ID; a LicenseRef-* without a URL gets none
    (the format has no licence file field).
  - Checked against the suite registry read-only in a scratch home
    (scratchpad suitecheck/, the TUI view on the real service): commander
    shows "proof file missing (HTTP 404)" (codemodify.net serves no
    /.well-known/appkatalog.json) and its licence URL with Open.
  - Gate PASS desk and w11 (scratchpad ak-r5a, 408 s). try/appkatalog rebuilt.
- **2026-11-23, the owner's sixth round: the main window** (c31126f):
  rows' lines under the title much smaller (10.5 px vs 14 px, muted), the
  versions block back under the action icons, right-aligned (TUI: line 3
  right-aligned); toolbar Registries, Installed (N), Sort, search filling
  the rest; sort by app name (default) or package name (app ID), kept per
  UI (localStorage appkatalog-sort; TUI appkatalog-tui.json beside its
  theme); **Ctrl+Shift+S** switches it in all three UIs (proposed, the
  owner approves keys). The state grouping (updates first) is gone: a
  name sort is a name sort. Gate PASS desk and w11 (ak-r6b, 470 s; ak-r6a
  failed the GUI's Ctrl+Enter step, which relied on hello being first).
  try/appkatalog rebuilt.
- **2026-11-23, the owner's narrow main window** (bda77e3): GUI opens at
  440x640, then at the size the person left it (gui/window.go,
  appkatalog-gui-window.json, clamped 320x400..1366x768; the page reports
  its size through the bound windowSize call because desktop-web neither
  tells nor keeps a window's size: a framework gap, told to the
  coordinator, not filed by this session). Rows never wrap (fixed 128 px
  right column, ellipses with tooltips; < 360 px the primary action alone
  until hover/selection). Toolbar two lines < 760 px (TUI < 110 cols).
  Gate PASS desk and w11 (ak-r7b, 1785 s, most of it w11's lock wait).
  **Item 4 (the window beside the tray) waits on desktop-web:** R396's
  `ui.Window.PlaceBesideStatusItem` is desktop-ui's; appkatalog-gui is a
  desktop-web program whose tray (internal/host/tray.go, OnClick
  showMain) and windows the app cannot reach (no tray-click hook, no
  Visible/focus query, no placement). The coordinator has the framework
  agent adding a desktop-web option; adopt it when it lands.
- **2026-11-23, R396 and R397 adopted** (bb839b2): appkatalog-gui sets
  desktop-web 274f4d4's `TrayClick: desktopweb.TrayToggleBeside` (a tray
  click hides the window in use, else shows it beside the icon; Wayland:
  where the desktop puts it) and `RememberWindow: true` (size and, on
  Windows/X11, place kept in `~/.data/desktop-web/appkatalog.invalid/
  desktop-web-window.json` (since 2026-11-26 `~/.data/appkatalog-gui/`), held to the work area; the tray's place never
  kept); 440x640 is the first start's size. gui/window.go, the windowSize
  binding and the page's report are gone; an old
  appkatalog-gui-window.json is ignored. appkatalog's own bounds
  (320x400..1366x768) cannot be set: desktop-web has no min/max. desk's fat
  wrapper rebuilt (`vm.py lock --wait 1800 desk -- python3
  tools/desktop-web-fat.py build`; try/ rebuilds its own when stale). Gate
  PASS desk and w11 (ak-r8a, 511 s): w11 the toggle beside the icon in the
  overflow flyout and the memory (the tray's place not kept); desk under
  KWin the toggle by the tray's Activate. No 0xC0000005 seen. Ledger: R396
  and R397 closed (goframework 1b5359c). The w11 tray GUI showed the first
  start's question again (gui-tray-tray-beside.png): its answer from the
  first GUI of the round was not kept there; fixed in b1e4120 (below).
- **2026-11-23, the start-at-login question came back on Windows**
  (b1e4120): startupSetting.change returned the autostart entry's error
  (R304: no entry on Windows/macOS yet) before writing gui.json, so "No"
  was never kept there. The answer is now always kept (a "yes" where no
  entry can be made: kept as asked, the error returned). gui.json is the
  only copy (the daemon holds none). TestStartupAnswerKept (Linux and
  Windows, answer then restart); the w11 gate's later GUI starts check
  the question is not asked. Gate PASS desk and w11 (ak-r9a, 2071 s, most
  of it waiting for w11's lock). try/appkatalog rebuilt.
- **2026-11-26, the Mac's checks** (macOS 15.8.1, Intel; the screen
  locked, clicks posted into the program, scratch HOME): appkatalog-gui
  (built -tags thin there) shows its blue mark in the menu bar at 18
  points (18 and 36 px bitmaps), a left click shows the window under the
  icon (after goframework desktop-web 535eccb; before, where it was), a
  right or control-click opens Open / Update all / Quit; the hide on the
  next click not seen (locked). Start at login: the LaunchAgent of
  EnableAutostart, bootstrapped, started appkatalog-gui --start-to-tray in
  the session. `appkatalogd install`/`uninstall`: the agent written, run,
  removed. The .pkg built there by os-package: pkgutil, lsbom (after
  goframework packaging-macos-pkg c0428d0) and installer -pkginfo read it;
  appkatalog.sh's checks run for real (Homebrew's OpenSSL, the unsigned
  package refused without it, the override, a changed package refused),
  with a sudo that runs nothing: **installer -pkg not run, the package
  installs system-wide only (/usr/local/bin): the owner's call.** Fixed:
  the script's undo on macOS (3a0333b). Ledger R304, R339, R404 updated.
  **Later the same day, the screen unlocked:** with real clicks the tray
  toggle shows, hides and shows again (real screenshots); the .pkg really
  installed by appkatalog.sh (installer: successful; receipt and lsbom
  right; appkatalog 0.1.0; the daemon answering from a scratch HOME) and
  removed again (files, pkgutil --forget): the Mac as before. Open, the
  owner's call: the tray item's title shows as a clipped sliver right of
  the icon (goframework R404's row).
- **2026-11-26, start at login on Windows and macOS (R304, 42f6415)**:
  gui/startup.go uses system-desktop-entries' EnableAutostart,
  DisableAutostart and AutostartEnabled (goframework c120321): the Run
  value appkatalog-gui on Windows, a LaunchAgent on macOS, the same
  autostart file on Linux (the old unmarked one read as on, replaced at
  the next change). The b1e4120 error is gone. The w11 smoke answers
  Start at login, checks the Run value, and last logs off and on again (a
  reboot: w11's autologon does not log on after a logoff); appkatalog-gui
  --start-to-tray found in the desktop session. w11 gate offline PASS
  22/22 (ak-r304c). macOS: built, not run on a Mac. The macOS tray click
  (R404, goframework desktop-ui-platform-appkit 9fb77c4) is built, not
  run on a Mac: check TrayToggleBeside there when one is reachable.
- **2026-11-23, R398 adopted** (a169665): `MinWidth 320, MinHeight 400,
  MaxWidth 1366, MaxHeight 768` (desktop-web 7f45f56, the page's size);
  no clamp of the app's own. desk's fat wrapper rebuilt again (fat-native
  changed). Gate PASS desk and w11 (ak-r10b, 891 s; ak-r10a: desk's new
  step shot through a helper named for "gui" (fixed), w11 an scp
  "Connection closed", infra). w11: resizes to 200x200 and 1500x950 held
  at 320x400 and 1366x768, a remembered 120x150 opened at 320x400; desk:
  remembered 150x120 and 2000x1400 opened at 320x400 and 1365x767. Ledger
  R398 closed (goframework e553bce). No 0xC0000005 (R399) seen.
- **2026-11-23, the owner's main-window revision** (c90efac): the sort
  withdrawn (control, Ctrl+Shift+S, the kept choice; an
  appkatalog-tui.json or appkatalog-sort left by it is ignored), the order
  back to updates, installed, the rest, by name. Toolbar one line at every
  width (registries combo, "installed" without a count, the search); rows:
  line 1 title + versions + badges, icons at the right; line 2 the install
  line full width under the icons; TUI two-line rows. Gate PASS desk and
  w11 (ak-r11b, 472 s; ak-r11a passed too, the combo's label then cut at
  440 and 320 px, widened).
- **2026-11-23, the installed toggle** (aa25a34): the "installed"
  checkbox became an icon-only toggle (the pc icon, aria-pressed, accent
  when on) in the title bar after Refresh; the TUI's "[ ] installed" in
  its title line; Ctrl+I as before; the filter per session as before.
  Gate PASS desk and w11 (ak-r12a).
- **2026-11-23/24, rows and the details' header** (c198cec): the versions
  back under the icons, right-aligned on line 2, the install line ending
  before them (the TUI the same, Copy at the right); no Install/Update in
  the details' header (the row's icon, Versions', Ctrl+Enter). R399
  adopted: desk's, w11's and the host's fat wrappers rebuilt with
  desktop-web 886c571; a fresh w11 build's first launch ran desktop-web's
  e2e 23 of 24 with no access violation; ledger R399 closed (goframework
  ffdb5fd). Gate PASS desk and w11 (ak-r13a, 1009 s). try/ rebuilt (its
  wrapper too).
- **2026-11-24, `appkatalog-packager registry remove`** (9685c76):
  pack.RemoveVersion drops a release (manifest entry, hosted files under
  files/<publisher>/<name>/<v>/, its yank/revoke record); `registry build`
  then publishes it with a higher serial. Refuses the only release left in
  a channel without --force (the app's last release with --force: its
  manifest goes). Not a yank or a revoke: clients holding it keep it (no
  Withdrawn mark) and are offered the newest seq. Tests: packager CLI
  round, e2e TestRemoveVersion (serial, rollback, the client); run with no
  network (`unshare -rn`, loopback up). Spec 8.2/9.4, decisions.md.
  **The owner's suite registry** (try/appkatalog-suite-khNesR): 0.0.0-local
  and 0.0.0-local.202611240033 removed from all 14 apps (each only 0.0.0,
  seq 3), index rebuilt with its index.key (serial 3 -> 4), `registry
  check --root root.pub --files` ok; verified in a throwaway home under
  `unshare -rn` (14 apps, latest 0.0.0, office-calculator installed),
  the daemon stopped by its pid. The backup registry-backup-khNesR-
  202611240033 left as it was. The owner runs `appkatalog registry
  refresh` (or waits for the next check).
- **2026-11-24, the update icon** (2254815): update draws install's down
  arrow (agoratool's download) in red, install grey, Update all's badge
  arrow points down; the tip "Update to <v>". Gate PASS (ak-r14b; ak-r14a
  failed a TUI Tab/Right step, passed on rerun).
- **2026-11-24, the details' screenshots one under the other** (c48cb8e):
  each the dialog's width, aspect kept, in the page's scroll; the TUI's
  thumbnails stacked, 8 lines. Gate PASS (ak-r15c; ak-r15a failed the
  TUI strip check, fixed; ak-r15b a fleet step unrelated, passed on
  rerun).
- **2026-11-24, the suite registry dated**: `appkatalog-suite-registry.sh
  --update` republished all 14 apps as **2026.11.23** (seq 4), then
  `registry remove ...@0.0.0` for each: every app lists only 2026.11.23;
  index serial 6, `registry check --root --files` ok. Two offline clients
  (unshare -rn): one holding 0.0.0, one holding 0.0.0-local (installed
  from a copy of the backup registry, the copy removed after) were both
  offered 2026.11.23 and updated to it. The owner runs `appkatalog
  registry refresh`.
- **2026-11-24, the GUI's details in a window of their own** (f3f90dd):
  gui/details.go opens desktop-web's NewWindow of /?details=<id>
  (720x640, "<App>, App Katalog", its own relay and Open, one at a time);
  the page shows the details alone there and closeDetails closes it. The
  WUI's dialog 720x640. **Waiting on desktop-web:** modality (owner,
  parent disabled), placement over the main window, a secondary window's
  size remembered and bounded: proposed to the coordinator as
  WindowOptions.Modal/Owner, CenterOnOwner, RememberAs, Min/Max*. Gate PASS
  desk and w11 (ak-r16c; ak-r16a: the window's title was the page's,
  fixed; ak-r16b passed, Versions' icons then wrapped, fixed).
- **2026-11-24, R400 adopted** (7948e0f): the details window owned by the
  main one, modal, in its middle, its size kept as "details", held to
  480x400..1366x768. desk's and w11's fat wrappers rebuilt (API 6), try/
  its own. Gate PASS: desk (ak-r17a: main keys ignored, focus back, size
  kept) and w11 (ak-r17b: main disabled, click and keys ignored, centred,
  800x600 kept across a restart). Ledger R400 closed (goframework
  793b89e).
- **2026-11-24, one title bar component** (see git log): web/src/titlebar.ts
  (icon, title, tools, controls, drag region, dim when inactive); the main
  window mounts it (unchanged look, gate ak-r18a PASS); the details page
  draws it with &frameless=1 (close alone, the app's icon and title).
- **2026-11-24, R401 adopted** (desktop-web 24c0576/07400d7): the details
  window is frameless (`Border: BorderFrameless, PageTitleBar: true`,
  &frameless=1) with the page's title bar (the app's icon, "<app>, App
  Katalog", one close control calling desktopWeb.close()); both title bars
  (main and details) dim on `:root[data-desktop-web-active="false"]`
  (class dim-inactive; focus/blur gone). Fat wrappers rebuilt on desk and
  w11; try/ rebuilt. Gate PASS (scratchpad gate-r401b): w11 frameless (no
  caption band), dims (1216 px of the bar), drag moves, corner resizes,
  close control closes, main disabled, 620x580 kept across a restart,
  Escape closes; desk KWin Xwayland (kwin_details: wlpointer, xwininfo,
  xwd) Motif hints + transient, owner ignores a click, drag, corner,
  close; sway: page title bar, Escape, owner blocked. Open in R401 (not
  ours): CEF on Wayland (compositor frame, sway tiles the child, KWin
  Wayland presses after a resize). Sway Xwayland drops the first press
  into a just-shown window (a focusing click first; not a gap).
- **2026-11-24, w11 gate offline:** the w11 VM's QEMU user NIC reaches the
  internet, and the daemon fetched the real example.com proof (a 404). The
  daemon and CLI now get HTTPS_PROXY/HTTP_PROXY=127.0.0.1:9 (OFFLINE in
  e2e/smoke/w11.py), as on desk; the proof now reads "unreachable"
  (gate-r401c PASS).
- **2026-11-25, the details as the owner asked:** the title "App Katalog -
  <app> - <publisher>" (words.ts/words.go detailsTitle) in the GUI window's
  title, its page title bar (with the app's icon), the WUI dialog's head
  line and the TUI dialog's title; the big header (icon, name, by) gone,
  the tabs right under the title, the job's notes under the tabs;
  screenshots at their own size (an image pixel a CSS pixel, max-width
  100%, left-aligned, stacked; the TUI's at their size in cells, caption
  under), a click opens nothing (the viewer and the TUI's openShot gone);
  an empty status bar at the bottom (main footer's 40 px plus its line;
  TUI: an empty bottom line when 24+ rows). The tab panel is focusable
  (keys scroll it). Gate offline (pretry --offline, the owner's rule).
- **2026-11-25, the owner's border and screenshots:** the frameless
  window's border is desktop-web's (fat: fat-native's root box
  inside_border_insets in DIP, chromium_webview.cpp:355/827, coloured by the
  page's --window-border via chrome.go:59), not the page's. At a
  fractional device scale its right/bottom insets come out thinner or gone
  (KWin Xwayland, CWV_DEVICE_SCALE_FACTOR: details@1.25 right 1 of 3,
  bottom 0; @1.5 right/bottom 1 of 3; 1 and 2 even): reported to the
  coordinator for the framework, not hand-rolled. The gate now checks all
  four edges at scale 1 and notes 1.25/1.5/2 (kwin_details). w11 at 100%:
  1 px on all four edges. The screenshots: centred on a black block.
- **2026-11-25, R402 adopted** (desktop-web f72d3c9, 4301bf3): fat wrappers
  rebuilt (host via try/, desk, w11); the KWin step's edge checks are hard
  at 1, 1.25, 1.5 and 2 (each edge >= 2 DIP, right/bottom = left/top or +1,
  no #80a5d6). Gate offline PASS (gate-r404): 2/3/3/4 px all round, details
  @1.5 right/bottom 4 for 3. R402 closed (goframework 6f0072e).
- **2026-11-25, screenshots with a soft shadow** (the owner, F-Droid's look):
  no black block; each screenshot centred at natural size with
  --shot-shadow per theme (Light soft; Dark stronger plus a faint light
  edge; the HC themes a 1 px outline plus shadow), no frame, radius 6 px
  when Rounded (--radius-shot), 18 px gaps and padding so no shadow is
  cut. The GUI gate saves Light/Dark x square/rounded through Settings
  (Save clicked) and shoots the details window in each; the WUI the same
  by the root's data-theme/data-rounded. The KWin edge check takes the
  frame's colour from its corner (the kept theme's --window-border).
- **2026-11-25, row icons reordered** (the owner): run, info, copy,
  install/update, left to right, the Tab order the same (GUI and WUI; the
  TUI row has one action button and Copy, unchanged); versions still
  right-aligned under them; under 360 px the primary action alone. The
  WUI gate checks the names, positions and Tab order.
- **2026-11-25, the details window forgotten on close:** closeDetails drops
  the GUI's reference before closing, so the next open makes a new window
  (the new desk step's fourth opening sometimes got no window, 2 of 4
  runs, the main window left blocked; with the change the gate passed).
- **2026-11-26, the suite's one layout** (the owner; spec 4.1, decisions.md):
  ~/.appkatalog keeps bin/ (PATH), apps/ (the shims', desktop entries' and
  launches' paths), shims/ (was state/shims: the stdlib-only shim reads
  it beside bin/) and staging/ (beside apps/ for the rename). The state
  moved to ~/.data/appkatalog/state, the cache to ~/.data/appkatalog/cache,
  the GUI's desktop-web folder (profile, desktop-web-window.json) from
  ~/.data/desktop-web/appkatalog.invalid to ~/.data/appkatalog-gui (a
  brand's -<brand id>; Config.DataFolder, no framework gap). --system:
  SystemPlaces' data and cache folders (link.SystemLayout), bin/apps/
  shims/staging in the system root. internal/layoutmove moves the old
  folders once at the daemon's start (never over a folder, permissions
  kept, one log line "moved to the suite's layout: ..."); the GUI moves
  its own; the shim still reads state/shims until then; doctor lists the
  folders and an old one left beside. The install scripts' fresh-install
  undo takes ~/.data/appkatalog too.
- **2026-11-26, Run's menu, ui roles, system libraries** (the owner; spec
  2.3, 5.1, 6.2, 6.4, 8.1; decisions.md): `commands[].ui` gui|tui|wui
  (format, packager check); `system_libraries` per OS/platform
  `{name, file, packages{apt,dnf,pacman,apk,zypper,pkg,pkg_add,pkgin,
  brew,winget,choco}}`. internal/syslib looks for the files and picks the
  manager (os-release); the daemon refuses an install whose library is
  missing with the exact command, Row.Needs carries it (looked for at most
  once a minute; an install looks again). Row.UIs; internal/open's
  Choose/UI/Installed (gui detached, tui system-open Terminal, wui
  `<cmd> open`). The page's Run menu (web/src/run.ts: Window, Terminal,
  Browser), the details' needs box with Copy and Retry; the TUI's Run
  (was Open) with widgets.ShowMenu, its details' needs line and Retry.
  appkatalog-wui `open` now starts the server when nothing answers (the
  suite's WUI standard; the other WUIs adopt it).

- **2026-11-29, proof levels (the owner; spec 3.2a, decisions.md):** a
  publisher proves itself in several places serving the same key. The
  proof file's optional `also[]` lists domains and forge accounts (at most
  16); a place counts when its proof file names the same publisher and
  each current key of the main one (format.CheckPlace); owners count once
  (format.Controller: a domain's last two labels until goframework
  **R419**, a public suffix list (filed 2026-11-29, not committed in the
  goframework repo by this session); GitLab by its top group;
  <user>.github.io/.gitlab.io/.codeberg.page are the account); levels 1
  green, 2 gold, 3+ platinum, only when proven; never blocking. **A forge
  account's proof file moved to its repository `wellknown`** (all three
  forges). The daemon (internal/service/places.go) reads the places in
  the background after every read of the proof location, keeps them with
  the pin (trust.json `places[]`, `tried`), and the details read the proof
  location again a day after its last try (the spec's daily re-read, as
  far as it goes: rotations still only on a new key). akapi.Publisher
  Level/Proven/Places. Packager: `key new --also P`, `key proof FILE
  --also P --drop P`, `registry proof --also P`, each printing every
  location to publish the same file at. UIs: the Status line's badge
  (Green/Gold/Platinum chip in --level-* colours, the TUI's [Gold]), an
  "Also at" line per place; CLI `info` level and places, `trust list`
  LEVEL. Registry examples re-signed (new throwaway root, index and brand
  keys). Commits 33234fd (format), a8baac4 (daemon, e2e TestProofPlaces
  over a local HTTPS server for five hosts), 85880c7 (packager), 47f2ce5
  (UIs, CLI), 3d92a1e (spec, readme, guide, examples). Checked: race
  tests, vet linux/windows/darwin/freebsd, node tests. Not gated in a VM
  (the gate has no network: no proof location is ever read there).
  **The owner's answers (2026-11-29), no code change:** one role per
  place as built (his setup: codemodify.net + github.com/codemodify =
  gold; an appkatalog.net listing is never a place, only places the
  publisher controls count); strict, every current key; no badge unless
  the main proof is proven. Checked: places come only from the main
  proof's `also[]` (service/places.go); the directory and listing code
  never touch them, and `appkatalog.net/<x>` is refused as a place.

- **2026-11-29, appkatalog.net is not a publisher (the owner):** it lists
  and hosts (the directory, the marketplace) and has registry keys only.
  App Katalog's app ID is now **codemodify.net/appkatalog**
  (selfupdate.ID, format's ownApps, the CLI's isSelf, e2e/release's
  check.py); the install scripts' default publisher codemodify.net;
  self-release.sh's plain edition: APP codemodify.net/appkatalog, the
  registry appkatalog.net (home https://appkatalog.net), and a new
  **`--publisher-keys DIR`** (publisher.key, publisher.pub, proof.json;
  default `--keys`, which now means the registry's root/index/approval).
  make-real-keys.sh: codemodify.net/ holds the one publisher key (its
  proof file listing github.com/codemodify: gold) and its registry's keys;
  appkatalog.net/ only root, index, approval (no proof file: the
  directory's check reads the listed registry's domain, never
  appkatalog.net's). appkatalog.net, with no publisher key or proof file,
  can be no one's proof place. Tests: e2e TestSelfUpdate under
  codemodify.net, the directory world publishes nothing, the install
  script pins codemodify.net. The MSI upgrade code's seed string
  ("appkatalog.net/msi-upgrade-code/<name>") is kept: a namespace, not a
  publisher. Not yet adjusted (the dry-run agent's): e2e/ftu/gate.py and
  e2e/live/ (their own APP and key folders).

## appkatalog's own packaging and distribution (2026-11-25/26; spec 1.1a)
- **Pipeline**: `sh scripts/self-release.sh --version V --keys KEYS [--new-keys]
  [--brand DIR --base-url URL] [--cef DIR] [--from PREV] [--platforms ...]`
  writes OUT/<V>/{downloads,registry,well-known,programs,README.txt}: the
  OS packages at fixed names `NAME-<os>-<arch>.<ext>` plus dated copies
  `NAME-<V>-<os>-<arch>.<ext>` (deb, rpm, pkg.tar.zst, FreeBSD and macOS
  pkg, MSI), the scripts NAME.sh / NAME.ps1, each with .sha256 and
  .ed25519 (purpose "download"; not .sig: pacman reads .sig); NAME is
  appkatalog or the brand's ID. Never a release: no tag, upload or push.
  `--cef` wants a relocatable fat runtime: CEF's files with desk's
  (Debian-built) libchromium_webview.so and cwv_helper (the pipeline sets
  their RUNPATH to $ORIGIN).
- **Scripts** install the matching OS package (apt/dpkg, dnf/rpm, pacman,
  FreeBSD pkg, macOS installer: sudo when not root; Windows the per-user
  MSI), then `setup` as the user and, unbranded, the registry and the
  publisher's key. The signature: appkatalog.ps1 checks Ed25519 itself in
  PowerShell (RFC 8032, BigInteger); appkatalog.sh with openssl, checked
  first on RFC 8032's test 2, refusing where it can't unless
  APPKATALOG_ALLOW_UNVERIFIED=1. OpenBSD/NetBSD: no package, said.
- **Code**: selfupdate.Newer dated; pack/download.go (download-sign,
  download-verify, key pem); ospkg: msiDated, the pacman format (R403)
  with Arch's dependency names; brand bake; a refresh asked for applies
  the auto and self updates; setup puts the Windows MSI's bin on Path; a
  branded GUI's window takes the brand's name.
- **Check**: `python3 e2e/release/check.py --vms desk,arch,w11,fbsd
  --editions plain,brand --cef DIR` (offline VMs; vm-unix.sh,
  vm-windows.ps1, ed25519-test.ps1): install by the script, the bad
  downloads refused, self-update A to B with the package's programs
  handing off, removal, a direct package install. Script unit tests:
  e2e/install_script_test.go.
- **Checked (2026-11-26, offline)**: desk, arch, w11, fbsd, appkatalog's
  edition and the test brand, all pass (scratchpad relcheck9..15): arch
  installs with -dd (no GUI libraries offline) and starts no GUI (no Xvfb);
  fbsd runs as root (no sudo offline). w11's PowerShell Ed25519 passes RFC
  8032 tests 1-3 and refuses every changed case. The desk brand GUI's
  failure after appkatalog's edition was the check's: a reused test user
  (now one per edition) — and it found the shared app ID (fixed).
- **Open for the owner**: the real keys (README.txt's commands), hosting
  (appkatalog.net's downloads and registry), code signing (MSI, macOS pkg),
  macOS not checked (no Mac), the appkatalog.net registry directory (spec
  design first, next).

## M3, M4, M5 and the packages: the owner answered (2026-11-19)
Every question is answered in docs/decisions.md "M3, M4, M5 and the OS
packages". Built or changed since: see "Where it stands"; what remains,
"Next steps". No question waits on the owner.

## M2 decisions (the owner answered, 2026-11-18; docs/decisions.md "M2")
Built after the answers (d509834, 86f0bb6; gate PASS 20:17): vouched keys
are a fallback only, and the policy setting `vouched: off` (brand config,
fleet policy, Settings) switches them off; Open only for apps with a
menu entry; the first install's questions in the WUI/GUI page and the TUI
(Row.Asks, InstallRequest.Defaults/Handlers/Autostart, Row.Answers kept;
the CLI asks nothing); sizes in powers of 1000 everywhere (internal/size,
CLI included); WUI sign-in on; GUI notifications as built. Still open
from M2's own choices: the theme per UI (page per browser, TUI its own
file), Settings without Remote access and Organisation until M4.

## Decisions made in M1 where the spec was silent (settled: accepted with the M1 report)
1. **Offline/air-gapped publisher trust**: decided by the owner after M1
   and built (see "Where it stands"): the index's `publishers[]` carry
   the public keys and the signed rotations (the registry vouches);
   `appkatalog trust accept <publisher> <id>:ed25519:<key>` stays as an
   extra.
2. **One top folder** is stripped only when the commands are under it and
   not at the archive's root (an archive holding only `bin/` keeps it).
3. **An older version made active** sets the hold at once (the "Keep
   using?" question answered yes); the CLI prints how to lift it.
4. **The CLI asks nothing** in M1: defaults and autostart only with
   `--defaults`/`--autostart`; `remove` asks nothing (data only with
   `--data`); `--yes` is accepted.
5. **Absolute entry names** (`/x`, `//x`) are refused, as the spec says,
   with `..` names (the readers' `Skipped`; tar opened with
   `NoAbsolute()` since R318).
6. **Download failures with wrong bytes** (checksum, past the signed
   size) are refusals (exit 4), other download failures failures (exit 1).
7. The packager's provisional choices (its 24 items: seq from `--seq`,
   `--registry` or out/'s history; unknown members of
   appkatalog-app.json refused; `@file` texts; hosted URLs relative only
   in file:// registries; CHANGELOG headings with trailing text...) are
   in the packager's code comments; listed in the M1 report.
8. Proof files are re-read when a release is signed by a key the pin
   lacks; since 2026-11-29 the details also read the proof location (and
   its further places) again a day after its last try, recording only
   whether it proves the pinned keys (rotations and revocations from it
   still only on a new key; the index's revocations reach the client at
   each refresh).

## Framework modules used
app-as-service-w-plugins, app-spec (clienthost, protocol, transport),
app-plugin (client, ensure, ensure/userservice, stub), cliflags,
terminal-progress-line/-spec, networking-http-client (Get, Download),
vfs, vfs-source-disk (UserPlaces, Single, WriteFile, Usage, pathenv),
vfs-source-archive-tar/-zip (open with MaxEntries/MaxUnpacked, Skipped;
writers for the packager), vfs-operations (Copy, ConfineLinks,
SafeModes), codecs-compress-xz, codecs-image-webp, graphics-svg (the
packager and registry; the tray mark's generator only, never the GUI),
system-info-all (OS version), system-service-all (the user service),
logging-config, flow (not yet: jobs are plain goroutines with contexts).
M2: codecs-text-markdown (safe HTML), networking-http-server (Page,
Hosts, Origins, SecurityHeaders, Launch, Mux, Server), graphics-fonts
webfonts, app-client-typescript (the page), config-json,
config-source-file, app-as-service (the WUI), system-open,
system-process-all (Open), terminal-ui, terminal-ui-widgets,
terminal-colors (TUI), desktop-web (GUI).
Could use: networking-http-client Conditional for the registry refresh,
flow for the jobs, xtend-strings NaturalCompare (min_os is compared by
the daemon's own numeric parts today).

## Gaps filed (goframework app-requests.md)
- M2: R328 (closed 2026-11-19, 3f53d20: late probe answers taken, the 1 s ProbeTimeout gone); R319 (Checkbox.SetTitle), R320 (RadioGroup.SetOptions), R321 (the
  Markdown view's raw HTML), terminal-ui-widgets; ledger f2db404.
- R304 desktop entries (workaround internal/desktop, Linux/BSD), R308 (built and adopted: desktop-web b73bc21),
  R309 (M2) as before.
- R317: closed in the app (tar.Times/zip.Times, 2026-11-20): every
  folder and link is written at the published time; a zip holds hard
  links as copies.
- R318: closed in the app (tar.NoAbsolute, 2026-11-20).
- R419 (2026-11-29): a public suffix list (registrable domains) for the
  proof levels' owner count; workaround internal/format/rules.go
  Controller (the last two labels; counts too few, never too many);
  secretvault carries its own list today.
- R394 (tray icon sizes; app side: the 32 px vector mark, gui/icon.go) and
  R395 (the Windows tray shows no program icon), 2026-11-22, next release.

## The first-time-user gate (release plan phase 6; 2026-11-27)
- **Tool:** `e2e/ftu/gate.py build|stage|run|summary` (its docstring is the
  manual): each suite app's build-all.sh (media-player-video's cgo daemon
  by its build-native.py), the suite registry from each app's own
  appkatalog-app.json and dist/ at 0.0.1 and 0.0.2 signed with throwaway
  keys (out/keys, never committed), App Katalog's downloads by
  self-release.sh for each system's site (file://); then per system and
  method (package: the OS package by root, then its first start; script:
  appkatalog.sh / .ps1 pointed at the local site) in the VM offline, its
  qcow2 overlay snapshotted before and restored after (`qemu-img snapshot`,
  under the VM's lock): install each app, Run's Window (its window by pid,
  its daemon), Terminal and Browser (e2e/ftu/fturun: the UIs' own Run code,
  open.Choose + open.Installed), libmpv refused with the command then
  installed from the package cache and Retry, update to 0.0.2, remove
  --data, `appkatalog uninstall`, the package removed, leftovers against a
  baseline. ftu-unix.sh (desk, arch, fbsd), ftu-windows.ps1 (w11, in the
  desktop session), ftu-mac.sh (the Mac, a scratch home, no sudo). Results
  `OUT/results/<system>-<method>.txt`, `OUT/summary.txt`, pictures and the
  apps' logs in `OUT/shots/`.
- Run: `FTU_OUT=<scratch> python3 e2e/ftu/gate.py all --cef <relocatable CEF>`
  (one VM at a time; the Mac independent).
- **Fixed by it:** f9f1593 (remove stops the app's running programs
  first: every suite daemon kept running from its deleted folder),
  b9cf26a (`appkatalog uninstall`: nothing undid setup; the package's
  removal cannot reach a home), 422dae6 (macOS /private/tmp), 017fb1b
  (secretvaultd is not dumpable: known by its command line), a0ba136
  (Run starts the app attached where a job refuses a detached start),
  5c790f8 (Windows shim: its job allows breakaway, so a WUI's server or a
  GUI's daemon outlives the shim), c66f43e (`uninstall` keeps the apps'
  data unless --data: a vault is never lost unasked); secretvault 35443e0
  (its Windows socket folder is data). Framework: R412 (the MIME database
  left; fixed 1e919bc, b3739c8), R413 (Windows: empty .<ext> keys left in
  HKCU\Software\Classes; filed), R418 (FreeBSD: mimeinfo.cache left;
  filed); R412 closed (desk: ~/.local/share/mime gone).
- **secretvault (the owner's first real user):** the gate makes a vault
  with an item before the update and reads it with the new version after;
  removal as the UIs offer it ("Also delete its data" off) keeps
  ~/.data/secretvault (vault) and ~/.config/secretvault; the CLI's
  `remove` asks nothing and keeps data unless --data; `uninstall` the same.
- **commander's sources:** fixed in commander (242ea3d, 9588dcf: commanderd
  starts the one commander-plugins by name, no links); the gate checks the
  sources run after Run (zip among them).
- **The appkatalog.net directory (the owner, 2026-11-28; spec 2.4):** built
  (cf926d8, 33fc4dd): index signed.directory[], listing checked by keys and
  domain (the domain's proof file names the registry and its root),
  packager registry submit / directory-add [--from] / directory-remove /
  proof, the store's POST /api/v1/directory, the daemon following a
  registry's directory (registry add --follow), the plain edition's own
  registry baked into appkatalogd by self-release.sh and followed from the
  first start. The gate stages appkatalog's registry listing codemodify.net's
  and checks a fresh App Katalog gets it with nothing added by hand.
  be405e6: the same registry under the same root added twice (the install
  script, then the edition's default) is no error; 7837694: added again
  with follow, its directory is followed at once, and a search or an
  install reads a just-listed registry before answering (desk by script:
  every install had failed "no enabled registry lists it").
- **The Mac's .pkg (the owner's approval, 2026-11-28):** `gate.py run
  --systems mac --methods pkg` installs it with sudo (the password on
  sudo -S's stdin only, read from gate.py's stdin), runs the checks, removes
  its files and receipt.
- **Results (2026-11-28, builds at 7837694, offline, test keys; FAIL counts
  before the gate-only fixes after them):** desk package 218 ok / 0 FAIL;
  desk script 216 / 1 (office-calculator's TUI terminal did not show once;
  passed in the package run and every earlier one); arch package 178 / 0,
  script 177 / 0 (no display there: GUI steps run in the TUI/WUI form;
  libmpv's after-install step notrun, pacman's cache lacks it offline);
  fbsd package 191 / 0 (with 42efd0b), script 189 / 1 (commander's sources,
  the gate's FreeBSD pgrep -a; fixed 42efd0b); w11 package 189 / 1 (the
  item read after the update compared with the helper's "(exit 0)": the
  item read back exactly; fixed 1b20142), w11 script 184 / 3 (secretvault
  steps, before 16c4e7c: the gate's helper `Sv` was PowerShell's alias of
  Set-Variable, init never ran); Mac .pkg with sudo 138 / 0 (Browser
  notrun: macOS' open would show the owner's browser). secretvault on
  every system: vault made, item kept across the update, `remove`
  (the UIs' default) keeps ~/.data/secretvault and ~/.config/secretvault,
  only `remove --data` / `uninstall --data` delete them.
- **Reruns (2026-11-28/29):** w11 package 190 ok / 0 FAIL, script
  188 / 0 (with 16c4e7c, 1b20142 and the framework's 747d371). desk, after
  restaging App Katalog as codemodify.net's (39feb87; 372bfd5): script
  217 / 0, package 218 / 0.
- **The desk "TUI flake", found (2026-11-29):** Run's Terminal on desk is
  gnome-terminal (x-terminal-emulator), whose server the session bus starts
  through the user's systemd. The gate never told that systemd the display
  (an X session does: Debian's Xsession.d/95dbus_update-activation-env), so
  gnome-terminal-server died at once ("Cannot open display", status 10),
  dbus-daemon kept the activation pending 120 s, and **no TUI ever ran on
  desk**: the check matched the waiting `gnome-terminal --wait -- .../<tui>`
  client, and failed only when a Run fell at the end of a pending
  activation. Seen with e2e/ftu's FTU_PROCWATCH (a process-events watcher
  outside the tree, scratch procwatch) and the journal. Fixed in the gate
  (655652e: the display told with dbus-update-activation-environment
  --systemd; a program known by its command line's first word only); all
  13 TUIs run in gnome-terminal since, no activation failure. Not App
  Katalog's nor the framework's: a session without that import fails
  gnome-terminal for every program. The same runs found: appkatalog.sh's
  apt-get failing on dpkg's lock held by unattended-upgrades after a boot
  (c018f85: DPkg::Lock::Timeout=300), the gate's dpkg waiting likewise
  (3a0190d).
- **SmartScreen, seen (w11 online, the .msi with ZoneId=3):** "Windows
  protected your PC", "Microsoft Defender SmartScreen prevented an
  unrecognized app from starting...", only "Don't run"; after "More info":
  App appkatalog-windows-amd64.msi, Publisher Unknown publisher, "Run
  anyway" (readme/guide e0a9db0). Offline it shows nothing. Gatekeeper's
  dialog could not be read over SSH (spctl: "rejected, no usable
  signature"); the docs give Apple's macOS 15 wording, not seen on screen.
- **Windows' runs:** the gate runs App Katalog's Run through Explorer (a
  scheduled task's job forbids detaching); the shim's job lets the
  program's children leave (84c1718); system libraries: on Windows and
  macOS only the exact name is a library (fcc2abc).

## The live dry run (the owner, 2026-11-29)
App Katalog and every suite app published to the owner's real server, then
installed by a first-time user on every system from the live URLs; fix what
breaks, replace the files at the same version, run again, until clean.
Decided: the dry runs build from the workspace (go.work, GOPROXY=off), not
a published framework; THROWAWAY keys (OUT/keys, 0600, never committed or
printed; the real ones come for the final build). **The layout (the
owner, 2026-11-30):** appkatalog.net hosts nothing; it is only the
discovery index of the publishers (its directory registry). Everything App
Katalog ships is its publisher's, codemodify.net's: the installers, the
install scripts, App Katalog's own app in codemodify.net's registry beside
the suite's apps (it updates itself from there, found through the
directory), and the one proof file.
- **Tool:** `e2e/live/live.py build|upload|unpublish|check` (its docstring
  is the manual), on gate.py's and self-release.sh's code paths (gate.py
  imported: its build, keys, packager, pk; self-release.sh run as is).
  OUT: `--out` or `$LIVE_OUT` (a scratch folder), else out/live.
- **The URLs** (readme.md; self-release.sh's defaults):
  - `https://appkatalog.net/registry/`: the directory registry alone
    (keyring, index, registry.json, publishers/, its listing of
    codemodify.net's registry; no app, no files/). Baked into appkatalogd
    (`--directory-keys`, `--directory-url`) and added by the install scripts.
  - `https://codemodify.net/appkatalog/`: App Katalog's downloads,
    `appkatalog-<os>-<arch>.<ext>` and the dated copies, `appkatalog.sh`,
    `appkatalog.ps1`, each with `.sha256` and `.ed25519`:
    `curl -fsSL https://codemodify.net/appkatalog/appkatalog.sh | sh`,
    `irm https://codemodify.net/appkatalog/appkatalog.ps1 | iex`.
  - `https://codemodify.net/appkatalog/registry/`: codemodify.net's
    registry: App Katalog (codemodify.net/appkatalog, its self-update's) and
    every suite app.
  - `https://codemodify.net/.well-known/appkatalog.json`: the one proof
    (the publisher key, the registry named, the further place
    github.com/codemodify); its copy for the repository codemodify/wellknown
    in OUT/github-codemodify-wellknown/appkatalog.json (the owner pushes it).
  The downloads sit beside the registry (one folder, /appkatalog/, owned
  by App Katalog on codemodify.net: one place to serve and to mirror),
  self-release.sh's own layout (downloads at BASE, the registry at
  BASE/registry/).
- **Keys:** OUT/keys/suite (the codemodify.net publisher key and its
  registry's root, index, approval: self-release.sh's `--keys`),
  OUT/keys/appkatalog (the directory registry's root, index, approval only:
  `--directory-keys`), OUT/keys/publisher (`--publisher-keys`: the publisher
  key and the finished proof file). The real ones: make-real-keys.sh's
  codemodify.net/ and appkatalog.net/.
- **Versions:** App Katalog `--ak-version` (default 2026.11.29, dated as
  always); every suite app `--app-version` (default 0.0.1: the gate's V1,
  and each app's own `Version` in its code). One version per app is
  published: check's update steps find nothing newer (said in a note).
- **Commands, as used:**
  ```sh
  export LIVE_OUT=<scratch>/live
  python3 e2e/live/live.py build --cef <relocatable CEF>        # apps' build-all.sh (7 platforms), self-release.sh (12), registries, sites, manifest
  python3 e2e/live/live.py upload --appkatalog-net-root /srv/www/appkatalog.net --codemodify-net-root /srv/www/codemodify.net --dry-run
  python3 e2e/live/live.py upload --appkatalog-net-root ... --codemodify-net-root ...   # lists, asks, sends (--yes: no question)
  python3 e2e/live/live.py check --systems desk,arch,fbsd,w11 --methods package,script
  python3 e2e/live/live.py check --systems mac --methods pkg     # sudo's password on stdin (gate.py's Mac path)
  python3 e2e/live/live.py unpublish                              # exactly published.json's files, then empty folders
  python3 e2e/live/live.py check --local-https --systems arch     # before the server: the same check against this machine
  ```
  OUT then holds site/appkatalog.net/ and site/codemodify.net/ (upload-ready),
  manifest.json and manifest.txt (every file: site, path, size, sha256),
  site-apps.json (the apps and platforms published), live-build.txt.
- **upload** mirrors with delete into the two roots, but only inside what
  the dry run owns there: appkatalog.net `/registry/` (nothing else);
  codemodify.net `/appkatalog/`,
  `/.well-known/appkatalog.json`. Anything else in a root (a home page,
  `.well-known/acme-challenge/`) is never changed or deleted. rsync over
  `ssh -q -o BatchMode=yes appkatalog-live` (ssh's own messages, which would
  name the host, are not printed); codemodify.net first, `--delay-updates`,
  `--delete-delay`, files 644, folders 755. It checks site/ against the
  manifest first, then lists rsync's changes (`--dry-run` stops there).
- **gate.py's part (e2e/ftu, kept small and separate):** `--site-url URL
  --suite-url URL` for `run`: the bundle has no site, `live.txt` instead
  (the site's URL, the suite registry's, the OS package's name); the
  systems download the package and the script from the URL (curl, FreeBSD's
  fetch, Invoke-WebRequest) and install the way the readme says (`curl -fsSL
  https://appkatalog.net/appkatalog.sh | sh`, `irm .../appkatalog.ps1 |
  iex`, the package by root / msiexec / installer); the VM online; the apps
  from OUT/site-apps.json. `FTU_SITE_HOOK`: a command run once the VM is
  up, kept for the gate (the VM then offline). build's ftu-run step is
  `build_tools()`. ftu-unix.sh, ftu-windows.ps1, ftu-mac.sh: the live.txt
  block, the download, the script line, the fallback registry URL, the
  update's registry swap skipped. Without --site-url nothing changes.
- **The local HTTPS test** (`check --local-https`): the sites served by
  live.py on 127.0.0.1 (a random port; certificate for appkatalog.net and
  codemodify.net from a throwaway CA in OUT/testca, made by openssl);
  `live.py tunnel` (the hook): the CA trusted in the VM (Debian
  update-ca-certificates, Arch update-ca-trust, FreeBSD certctl and
  cert.pem, Windows LocalMachine\Root), both names at 127.0.0.1 in hosts,
  the VM's 127.0.0.1:443 tunnelled to the server by `ssh -R` over the VM's
  SSH, ready once both proof files fetch inside the VM; the VM offline, so
  nothing reaches the real sites; the snapshot gate.py restores undoes it.
- **Checked (2026-11-29; builds at 39feb87 + the workspace, throwaway keys):**
  build: every suite app 0.0.1 on all seven platforms (comms-pbx parked),
  App Katalog 2026.11.29 for the twelve (78 downloads), site/appkatalog.net
  98 files 3.4 GB, site/codemodify.net 183 files 2.5 GB, no file:// URL, no
  folder of this machine, no secret key in any file; the scripts pin
  https://appkatalog.net/ and PUBLISHER_ID codemodify.net; no
  appkatalog.net/.well-known. upload/unpublish against local folders with
  an owner's index.html, .well-known/security.txt and acme-challenge in the
  roots: --dry-run lists, a non-terminal without --yes sends nothing, the
  upload matches the manifest byte for byte, a second upload sends nothing,
  stale files inside the owned paths deleted, the owner's files untouched;
  unpublish removed exactly the 8 listed files and the 4 folders left
  empty. The SSH path: only an alias that is not configured yet (rsync exit
  255, said, no host printed). check --local-https: arch script (2 apps)
  46 ok, arch package 179 ok, fbsd script 191 ok, w11 script 189 ok, w11
  package 191 ok; every install from https (the download, `curl | sh`,
  `irm | iex`, the package), the directory found, every app installed,
  Run, update steps, removal, nothing left. FAILs, none of the live path:
  secretvault's Run (Browser) on every system: its WUI's open now hands the
  browser a local file (`$XDG_RUNTIME_DIR/secretvault/secretvault-wui-open.html`,
  `/tmp/secretvault-0/...` on FreeBSD), not a loopback http link; the
  gate expects the link, and on w11 no browser opened in 15 s (the .html's
  handler): secretvault's change or the gate's to follow (told to the
  coordinator). w11 package once stalled after the media-player-music zip
  was served (3 hours, run beside fbsd's), not seen again in the rerun.
  Fixed by it: 8839517 (FreeBSD's curl reads only /etc/ssl/certs: the test
  CA by its hash). Not run: desk (the install-gate agent's), the Mac (no
  local HTTPS there: against the live site only), the live site itself.
- **The full local HTTPS pass (2026-11-29/30, all apps, both methods):** a
  clean `live.py build` (OUT live2) at appkatalog 588099d's code (with
  26bbf4d, 0ad3142, c96ad9f) and the workspace with R420 (system-open
  752be57, app-plugin 1182866, vfs-source-disk 563d57c) and system-open
  72d33ce (the D-Bus autolaunch); w11 from the pass before, at 909de50 (the
  fixes since are Unix-only). The table: see "Final table" below.
  Fixed on the way (gate only): b244e95 (the stand-in is the person's web
  browser: R420's WebPage runs the x-scheme-handler/https entry, else
  $BROWSER, never xdg-open; dpkg's lock waited for around libmpv on desk),
  588099d (Arch's `pacman -Sw mpv` failed online: the image's sync
  databases are of 11-14/15 and the mirrors no longer have those files:
  `-Syw` in the snapshot; packages compared by name and version; the
  person's packages' install hooks outside the home a note; the stand-in's
  entry in /usr/local/share/applications, as its mimeinfo.cache stayed in
  the person's folder on fbsd). Found for the framework: fbsd's
  ~/.dbus/session-bus/<id>-61 after secretvault's open page (xdg-utils'
  dbus-send autolaunching a bus: system-open 72d33ce, checked here: gone);
  R421 (arch: ~/.local/share/applications/intent.cache stays,
  system-desktop-entries/freedesktop.go:282 removed mimeinfo.cache only;
  filed b217b9f, fixed 20a6a7e, closed f0c283f). The fbsd prepare (`pkg fetch mpv`) did not
  time out in this pass (three runs, "yes" each time).
  The Mac: reachable again (macOS 15.8.1) but not run: its .pkg method
  needs sudo's password (the owner's, on stdin), and a local HTTPS run there
  would trust a test CA in the System keychain and change /etc/hosts on the
  owner's Mac (Go verifies through the keychain there; no per-process way):
  the Mac is checked against the live site.
  **Final table** (OUT live2/summary.txt holds only this pass):

  | system | method | ok | FAIL | notrun |
  |---|---|---|---|---|
  | desk | package | 223 | 0 | 0 |
  | desk | script | 222 | 0 | 0 |
  | arch | package | 197 | 0 | 0 |
  | arch | script | 196 | 0 | 0 |
  | fbsd | package | 196 | 0 | 0 |
  | fbsd | script | 195 | 0 | 0 |
  | w11 | package | 216 | 0 | 0 |
  | w11 | script | 218 | 0 | 0 |
  | mac | pkg | not run (sudo's password; no local HTTPS on the owner's Mac) | | |

  arch rerun 2026-11-30 after R421's fix (system-desktop-entries 20a6a7e;
  live2 rebuilt, every app and App Katalog): before it, 196 / 1 and 195 / 1,
  ~/.local/share/applications/intent.cache left; R421 closed (goframework
  f0c283f).
  Not run, said in the summary: linux/arm64, windows/arm64, darwin/arm64
  (no machine), Fedora's .rpm (no VM).
- **The new layout's pass (2026-11-30; appkatalog.net only the directory,
  everything App Katalog ships on codemodify.net; CEF stripped):** a full
  `live.py build` (OUT live2) at a6c8b66 + f05d747 and this commit, every
  app and App Katalog rebuilt; then check --local-https, every app, both
  methods (the run killed by the 16:42 crash undone first: desk, arch and
  fbsd stopped under their locks, their ftu-gate snapshots restored and
  dropped; w11's stale one of 11-29 dropped, not restored).

  | system | method | ok | FAIL | notrun |
  |---|---|---|---|---|
  | desk | package | 223 | 0 | 0 |
  | desk | script | 222 | 0 | 0 |
  | arch | package | 197 | 0 | 0 |
  | arch | script | 196 | 0 | 0 |
  | fbsd | package | 196 | 0 | 0 |
  | fbsd | script | 195 | 0 | 0 |
  | w11 | package | 220 | 0 | 0 |
  | w11 | script | 218 | 0 | 0 |

  Every install from https://codemodify.net/appkatalog/ (the package, `curl
  | sh`, `irm | iex`), the directory found at https://appkatalog.net/registry/
  listing codemodify.net's registry (14 apps: App Katalog and 13 of the
  suite), desk's fat GUI (stripped CEF) started at the first start.
  The sites: site/appkatalog.net 4 files, 3.3 KB (registry/: index.json,
  keyring.json, registry.json, a listing; no apps, no files);
  site/codemodify.net 276 files, 4.45 GB (appkatalog/: 78 downloads;
  appkatalog/registry/: 2.7 GB, App Katalog's own 397 MB of it;
  .well-known/appkatalog.json). Packages with CEF (linux/amd64), before ->
  after stripping: .deb 411.2 -> 188.6 MB, .rpm 411.3 -> 188.7 MB,
  .pkg.tar.zst 356.4 -> 169.9 MB; every other package unchanged (no CEF).
- **2026-11-30, after the layout:** CEF's notices ship with it (79aa1ef:
  `os-package --notices`, self-release.sh takes LICENSE.txt and
  CREDITS.html from `--cef`'s folder, which must hold them: the
  cef_binary_156.0.28 linux64 minimal distribution's): the .deb, .rpm and
  .pkg.tar.zst carry /usr/share/doc/appkatalog/cef/{LICENSE.txt,CREDITS.html}
  (checked in the rebuilt packages; .deb 189.3 MB, .rpm 189.3, .pkg.tar.zst
  170.1). live.py keeps the throwaway keys and the finished proof across
  builds (0171070: a build that would make another proof stops; only
  `--new-keys` makes new keys, the old moved aside); two rebuilds kept
  OUT/github-codemodify-wellknown/appkatalog.json byte for byte (the copy
  the owner pushed to codemodify/wellknown). e2e/release/check.py in the
  new layout (b0d29b5: keys-plain codemodify.net's, keys-directory
  appkatalog.net's registry keys only, site/directory/ the directory baked
  in): desk, fbsd, w11, plain and brand, install, self-update A to B,
  remove: 162 ok, 0 FAIL (the plain daemon updated itself through the
  directory on each).
- **The server (the coordinator, 2026-11-30):** the SSH alias is
  `www-static` (`--host www-static`), the roots /var/www/sites/codemodify.net
  and /var/www/sites/appkatalog.net; both hold the owner's own files
  (index.html, codemodify.net's archive/), outside the paths upload owns.
  rsync is being installed there; the coordinator starts `upload --dry-run`
  after checking with the owner.
- **The first live runs (2026-12-01, the real server):** the coordinator
  uploaded live2 (`--host www-static`, roots /var/www/sites/codemodify.net
  and /var/www/sites/appkatalog.net) and ran desk and w11: desk 224/12 and
  224/11 FAIL, w11 12/31 and 11/30. Found and fixed:
  - w11, every app refused ("no enabled registry lists it"): Administrator's
    profile held e2e/release/check.py's App Katalog (its registries
    file:///C:/ak-release/plain/site/...; Run value, Path entries,
    C:\ak-release): check.py ran outside any snapshot. 833ef89: check.py runs
    each VM inside a qemu-img snapshot; ftu-windows.ps1 takes an earlier App
    Katalog out of the person's profile before its baseline (a note). Its
    leftovers removed once by hand from w11, fbsd (root's crontab line,
    /var/tmp/ak-release) and desk (its test users ak-appkatalog,
    ak-acme-release, akbad, akrel, their linger and sudoers entries).
  - w11 by script, `irm | iex` FAIL with no detail: the leftover state; the
    server's `application/x-powershell` is fine (irm gives the text, it
    parses). The gate now prints the script's output when it fails.
  - w11 by package, a truly first-time user: nothing ran setup, so neither
    appkatalog.exe nor ~/.appkatalog/bin was on Path (the earlier passes
    had check.py's Path entries). 9866917: the GUI's first start runs
    `appkatalog setup` (the CLI beside it, no console window) when
    ~/.appkatalog is not there yet; `appkatalog uninstall` stops the GUI's
    browser engine (WebView2's msedgewebview2, CEF's helpers: their command
    lines name its folders) and retries a folder's removal for 10 s
    (~/.data/appkatalog-gui's DashTrackerDatabase was held).
  - desk, the shared CEF's steps with a build without it: the live bundle
    has them only when codemodify.net's registry carries codemodify.net/cef
    (site-apps.json's "cef"); ~/.local/share/pki/nssdb (the person's NSS
    certificate database, shared by every NSS program) is not App
    Katalog's to delete: a note. /var/tmp/gfdwfat and /opt/gfcef: the
    shared-CEF agent's 6df1ada already leaves them out.
  - arch: CEF's system libraries are not there (pacman -dd, no display):
    afa260d checks the refusal names `sudo pacman -S ...`, the rest notrun.
  - upload: `--omit-dir-times` (d8940cc): the roots' own folders untouched.
  live3 (the shared-CEF agent's) was made with other throwaway keys: its
  proof is not the published one (the owner's codemodify/wellknown), so it
  was not uploaded. live4: HEAD's build (the shared CEF, the fixes) with
  live2's keys (the proof byte for byte the published one), checked by
  local HTTPS on desk and w11 (236/235, 220/218, no FAIL), uploaded over
  live2 (dry run first: 16 stale registry files deleted, all in
  /appkatalog/registry/, nothing else touched; the owner's index.html and
  archive/ still answer), then checked against the real site:

  | system | method | ok | FAIL | notrun |
  |---|---|---|---|---|
  | desk | package | 236 | 0 | 0 |
  | desk | script | 235 | 0 | 0 |
  | arch | package | 200 | 0 | 1 |
  | arch | script | 199 | 0 | 1 |
  | fbsd | package | 196 | 0 | 0 |
  | fbsd | script | 195 | 0 | 0 |
  | w11 | package | 220 | 0 | 0 |
  | w11 | script | 218 | 0 | 0 |

  (arch's notrun: the shared CEF's steps, its libraries absent; arch's
  first run before afa260d: 201/200 ok, 7 FAIL each.) The Mac is not run
  (sudo's password). Note: e2e/ftu/__pycache__/gate.cpython-314.pyc is
  tracked in git (6df1ada); it changes whenever gate.py is compiled.
- **Waiting on the owner:** the SSH alias `appkatalog-live` in
  ~/.ssh/config (key-based, BatchMode), rsync on the server, the two web
  roots (passed as arguments until given), HTTPS for appkatalog.net and
  codemodify.net (valid certificates, no redirect from https to http; the
  owner's simple-http-router and simple-http-fileserver, see the web
  server notes); the proof's copy
  (OUT/github-codemodify-wellknown/appkatalog.json) pushed to
  codemodify/wellknown. Then: upload --dry-run, upload, check (desk, arch,
  fbsd, w11; the Mac by --systems mac --methods pkg).
- **Mind:** a registry's index expires (pack.DefaultExpiry, 7 days): build
  and upload again within a week, or the clients refuse the registries.

### Web server notes (for the owner)
Serve exactly site/appkatalog.net/ at https://appkatalog.net/ (only
registry/: the directory, a few small JSON files) and site/codemodify.net/
at https://codemodify.net/ (appkatalog/: App Katalog's downloads and, in
appkatalog/registry/, codemodify.net's registry; .well-known/appkatalog.json)
(static files; no folder listings needed; no rewriting). HTTPS only for the clients: the install
scripts, App Katalog and its registries fetch https:// and nothing may
redirect from https to http (an http-to-https redirect for browsers is
fine). The content types the local test serves (for reference only;
nothing checks them):

| files | Content-Type |
|---|---|
| `.msi` | `application/x-msi` |
| `.pkg` (macOS, FreeBSD) | `application/octet-stream` |
| `.deb` | `application/vnd.debian.binary-package` |
| `.rpm` | `application/x-rpm` |
| `.pkg.tar.zst` | `application/zstd` |
| `.sh`, `.ps1` | `text/plain; charset=utf-8` (`irm ... | iex` wants text) |
| `.sha256`, `.ed25519` | `text/plain; charset=utf-8` (both are short text) |
| `.json` (registries, `/.well-known/appkatalog.json`) | `application/json` |
| `.tar.xz`, `.zip`, `.png` (the registries' archives, pictures) | `application/x-xz`, `application/zip`, `image/png` |

`/.well-known/appkatalog.json` on codemodify.net only (appkatalog.net is no
publisher and serves none): a plain file, served as it is (App Katalog and
the packager read it: the publisher key, the registry, the further place). Caching: the
fixed names, appkatalog.net's `registry/` and codemodify.net's `appkatalog/`
change on every upload: send `Cache-Control: no-cache` there (the dated
copies may be cached). Check with
`curl -sSI https://codemodify.net/appkatalog/appkatalog.sh` (200, the type).

The owner's server runs simple-http-router (TLS, :80 redirect-to-https,
which is fine) in front of simple-http-fileserver (Go's http.FileServer;
no folder listings by default; a missing file answers 404). No extra
configuration is needed: App Katalog, its install scripts and its
registries check no Content-Type. Go picks the types by extension (the
server's /etc/mime.types, then sniffing): .json and .png as above, the
.sh/.ps1/.sha256/.ed25519 files sniff as text/plain (what `irm | iex`
wants), the packages as application/octet-stream or their system type,
all fine. The router's `compress` gzips only text and JSON, which every
client decodes. Optional: a per-site `response-headers`
`{"set": {"Cache-Control": "no-cache"}}` so browsers re-check after each
upload (the clients don't cache). After the first upload check with
`curl -sSI` that each kind answers 200 over https.

- **The w11 3-hour hang (2026-11-29), found and fixed:** the CLI's `follow` (cli/jobs.go) polled a dead daemon connection forever, ignoring errors, when the link to appkatalogd ended mid-job (daemon restart or crash, or 10 s of missed pings, likely a VM stall under host load). 26bbf4d: follow reconnects (3 tries), follows a job still running to its end, else exits 1 with the reason; each poll capped at 30 s; setup/uninstall's daemon calls capped at 2 min; `link.Done/Err`. Reproduced deterministically by e2e/follow_unix_test.go (FIFO-held download, daemon SIGSTOP 12 s or killed); both pass with the fix. 0ad3142: gate.py's Windows watchdog saves jobs, processes and logs to shots/<system>-<method>/stall/ after 30 min with no step ended. w11 package x2 with the fix: 215 ok, 1 FAIL (R420, secretvault's Browser).
- **secretvault Run (Browser) (2026-11-29):** framework R420 (webui opens its sign-in page by the .html association, not the browser; w11 shows "Open with" once office-documents registers .html; BSD /tmp runtime folder unchecked). Gate checks the local page strictly (c96ad9f). Being fixed in the framework.

## The release build with the real keys (2026-12-02; goframework v0.0.6 published)
The live dry run's throwaway build replaced on the owner's server by the
release build: the owner's real keys, the published goframework v0.0.6.
- **Tools (commits 35ff25e; media-player-video 60fcce8):** `live.py build
  --published` (GOWORK=off, the proxy on, for every app's build-all.sh,
  build-native.py, the packager, ftu-run and `self-release.sh --published`;
  gate.py clears each app's dist/ first) and `--registry-keys DIR
  --publisher-keys DIR --directory-keys DIR` (the real key folders, read in
  place by path; only with --published; no OUT/keys, no throwaway key made;
  `--proof-name-registry` names codemodify.net's registry in the publisher
  folder's proof.json in place; every build log scanned for the keys' secret
  text). site-apps.json carries `suite_root`; the gate's fat.test keys are in
  OUT/fattest/keys. self-release.sh: gob's `$5` unbound under `set -u` since
  2f5ea62 (every run stopped at the packager's build). build-native.py, a
  release (GOWORK=off): the archive carries the module proxy's files of the
  build list (from the module cache, go.sum-checked), each system builds with
  GOWORK=off GOPROXY=file://... GOSUMDB=off -modcacherw. ftu-mac.sh starts
  App Katalog's own GUI in the scratch home (running after 10 s, ended).
- **Command, as run** (OUT = scratchpad live-release):
  `live.py build --published --native --cef <cefrel> --ak-version 2026.12.02
  --registry-keys ~/appkatalog-keys/codemodify.net --publisher-keys
  ~/appkatalog-keys/codemodify.net --directory-keys ~/appkatalog-keys/appkatalog.net
  --proof-name-registry` (the first run; the build was then finished with
  `--no-app-build` after the two fixes above), `upload --host www-static
  --codemodify-net-root /var/www/sites/codemodify.net --appkatalog-net-root
  /var/www/sites/appkatalog.net` (--dry-run first), `check`.
- **The proof:** the owner's proof.json named no registry (the directory
  refuses a listing without it, spec 2.4): the build named
  https://codemodify.net/appkatalog/registry/ and its root key
  2db7856382dbc38f in it, in place (only `registries` added; the file before
  in OUT/proof.before.json; still 0600). The served
  /.well-known/appkatalog.json, OUT/github-codemodify-wellknown/appkatalog.json
  and ~/appkatalog-keys/codemodify.net/proof.json are byte for byte one file.
  **The owner pushes it to github.com/codemodify/wellknown** (2026-12-02:
  raw.githubusercontent.com answers 404 for it): until then the publisher
  shows the one-place level.
- **Build:** App Katalog 2026.12.02 (12 platforms, 78 downloads: .deb 25.7 MB,
  .rpm 25.7, .pkg.tar.zst 24.0, .msi 31.0, macOS .pkg 29.2, FreeBSD .pkg 25.2
  on amd64), codemodify.net/cef 156.0.28 (stripped, LICENSE/CREDITS), 13 suite
  apps 0.0.1 on all seven platforms (comms-pbx parked); media-player-videod
  built natively on all six others (deb, w11, fbsd, the Mac); every binary's
  goframework modules at v0.0.6 (go version -m). site/codemodify.net 279
  files, 3.5 GB; site/appkatalog.net 4 files.
- **Upload:** codemodify.net 279 sent, 66 deleted (the throwaway 2026.11.29
  downloads and stale registry files, all in /appkatalog/), appkatalog.net
  4 sent; nothing else touched (index.html on both answer 200). Checked by
  curl: every kind 200, the .deb identical to the build, the scripts name
  2026.12.02, the directory's root key and the real publisher key.
- **Live check (the real site):**

  | system | method | ok | FAIL | notrun |
  |---|---|---|---|---|
  | desk | package | 236 | 0 | 0 |
  | desk | script | 235 | 0 | 0 |
  | arch | package | 200 | 0 | 1 |
  | arch | script | 199 | 0 | 1 |
  | fbsd | package | 196 | 0 | 0 |
  | fbsd | script | 195 | 0 | 0 |
  | w11 | package | 220 | 0 | 0 |
  | w11 | script | 218 | 0 | 0 |
  | mac | package (payload, no sudo) | 136 | 0 | 16 |
  | mac | pkg (installer, sudo) | not run: needs the owner's sudo password | | |

  arch's notrun: the shared CEF's steps (its libraries absent, as before).
  The Mac's notrun: the installer and the script (sudo), Run (Browser) x13,
  libmpv's absent case. App Katalog's GUI ran on the Mac in the scratch home.
- **Next:** the owner pushes the proof to codemodify/wellknown; the Mac's
  pkg method with sudo (`LIVE_OUT=... python3 e2e/live/live.py check
  --systems mac --methods pkg`, the password on stdin); rebuild and upload
  within 7 days (the index expires); then tag (the owner's call).

### The date versions (the owner, 2026-12-02): every app at 2026.12.02
Every app's version is its release's date (yyyy.mm.dd), App Katalog's too.
- **Apps:** each build-all.sh takes `VERSION` (default "dev") and sets it by
  `-ldflags -X` into every program's version variable (main.Version and the
  apps' package-level ones), the one place; the Go defaults are "dev"
  (commits: commander 06e88f0, commander-gui 5c93f93, -tui 35b0ce2, -wui
  dc3977a, comms-chat-lan e278daf, comms-chat-team e1f4944, comms-mail
  5feb72b, media-player-image ec2c4d2, -music 0ab362c, -podcast 2a15073,
  -video 59c5f63 (build-native.py too: -X main.Version, addresses hidden in
  its ssh and scp messages), office-calculator 6035de6, -documents 1407f0d,
  -present e11b323, -sheets e7e187f, secretvault 2b6215e). Left as they are,
  being protocol or API versions rather than the app's: every *api.Version
  const (commanderapi 1.1.0, podcastapi "0.0.1", ...), chatwire's
  ProtocolVersion, comms-mail's APIVersion, MCP's ProtocolVersion; and
  commander-wui's page (web/src/main.ts `Version = "0.0.1"`, in the built
  app.js): the browser client's own label in its hello to commanderd.
- **Gate (f497a52):** V1 today's date, V2 yyyy.mm.dd.1; each app built with
  VERSION; after each install the daemon's, TUI's and GUI's `--version` must
  name the version installed (v1.txt in the bundle).
- **Live (live-release, real keys, published v0.0.6):** 13 apps and App
  Katalog at 2026.12.02 on every platform (media-player-video's darwin
  daemons built once the Mac answered again), uploaded (the 0.0.1 files
  deleted, only /appkatalog/ and appkatalog.net /registry/). The proof is byte
  for byte the key folder's at codemodify.net and in github.com/codemodify/wellknown
  (the publisher shows gold). The final site's check:

  | system | method | ok | FAIL | notrun | --version ok |
  |---|---|---|---|---|---|
  | desk | package | 275 | 0 | 0 | 39 |
  | desk | script | 274 | 0 | 0 | 39 |
  | arch | package | 239 | 0 | 1 | 39 |
  | arch | script | 238 | 0 | 1 | 39 |
  | w11 | package | 259 | 0 | 0 | 39 |
  | w11 | script | 257 | 0 | 0 | 39 |
  | mac | payload | 175 | 0 | 16 | 39 |
  | mac | pkg (the owner, sudo) | 180 | 0 | 14 | 39 |

  fbsd: not run. Three times, the gate's online preparation (`pkg fetch mpv`)
  timed out at 30 min because FreeBSD's pkg mirror crawls from the VM (about 60 KB/s;
  the mirror answers the host at once). Its 63 FreeBSD binaries were run
  in fbsd by hand instead: all print 2026.12.02. Rerun fbsd when the mirror
  is fast again. Linux: 63 binaries' --version on the host, all 2026.12.02. On the way: appkatalog.net's HTTPS failed for about 4
  minutes (a TLS handshake EOF from an address other than codemodify.net's;
  the owner's side), and the run in that window had downloads time out
  (desk/arch package, a w11 stall); FreeBSD's pkg mirror is very slow from
  the fbsd VM, so the gate's online `pkg fetch mpv` preparation timed out
  (30 min) twice.

### The owner's laptop round (2026-12-03): four fixes, downloads on appkatalog.net
Still 2026.12.02 (the owner: no new version; the files replaced). Only App
Katalog was rebuilt: every suite app's files, the CEF runtime and the proof
stay byte for byte as published (live.py build --apps-from: the published
registry, fetched back and checked against published.json's sha256s, with
App Katalog's 2026.12.02 removed (--force) and made again).
- **List order** (8e5fa8f): by title (then ID), a search's best match first;
  install, update and remove never move a row (web/src/words.ts sortRows for
  the GUI and the WUI, tui/words.go); spec 6.2.
- **PATH in a new terminal** (8e5fa8f): setup also writes a guarded block in
  ~/.bashrc and ~/.zshrc (where the file is there or that shell is $SHELL;
  never a new ~/.bash_profile), uninstall takes it out (cli/rcfiles.go);
  goframework R429 asks pathenv for it (3883601). Gate: `bash -i` (non-login)
  as the person must find ~/.appkatalog/bin.
- **Run's words** (8e5fa8f): Desktop, Terminal, Web (open.Word, the page, the
  TUI, guide, spec, decisions, readme, the gate's step names).
- **Start at login on uninstall** (8e5fa8f): every entry starting
  appkatalog-gui goes, whatever folder it names and whoever wrote it
  (freedesktop autostart, ~/Library/LaunchAgents, the Run key:
  cli/startatlogin*.go), then on Linux `systemctl --user daemon-reload` so systemd
  forgets the app-appkatalog\x2dgui@autostart.service its xdg-autostart generator
  made (desk's gate found it listed). Gate: before uninstall `ftu-run startup` turns it on
  as the GUI's Startup does, and an older build's entry is added; none left.
- **Downloads on appkatalog.net** (7cae386): https://appkatalog.net/ serves
  appkatalog.sh, appkatalog.ps1 and the installers (latest and dated names,
  .sha256, .ed25519); App Katalog's app stays in codemodify.net's registry.
  live.py owns on appkatalog.net only /registry/, /appkatalog.sh*,
  /appkatalog.ps1*, /appkatalog-*; index.html stays the owner's.
- **The publishers page:** written, then parked (95faeef, reverted in
  b98046e): appkatalog.net becomes a store site of its own generator.
- comms-chat-lan's no-server message: dropped by the owner (unchanged).

### appkatalog.net publishes App Katalog; the platform, not a publisher (2026-12-03)
Still 2026.12.02; the 13 suite apps byte for byte (their 151 archives).
- **Publisher** (933afe3): App Katalog and CEF are appkatalog.net/appkatalog
  and appkatalog.net/cef 156.0.28, signed by appkatalog.net's publisher key
  (~/appkatalog-keys/appkatalog.net/publisher.key, the owner's), in
  **appkatalog.net's registry, which is the directory**
  (https://appkatalog.net/registry/): a listed registry's ID is its domain
  and a directory cannot list its own ID, so a second registry of ID
  appkatalog.net could not be listed (and would clash in clients, keyed by
  ID). Same root/index/approval keys. codemodify.net's registry
  (https://codemodify.net/appkatalog/registry/) holds the 13 suite apps
  alone. appkatalog.net's proof names that registry and lists
  github.com/codemodify/appkatalog; it is served at
  https://appkatalog.net/.well-known/appkatalog.json (owned by upload) and
  committed byte for byte as wellknown/appkatalog.json in this repository
  (fb689b3); once dev is pushed and is the default branch,
  https://raw.githubusercontent.com/codemodify/appkatalog/HEAD/wellknown/appkatalog.json
  makes appkatalog.net gold (green until then).
- **Repository places** (bf59f17): github.com/<user>/<repo> and
  codeberg.org/<user>/<repo> as further places (wellknown/appkatalog.json
  at the default branch), counted as their account; not GitLab. Spec 3.2a.
- **The platform** (84900be): the built-in registry is marked
  (Registry.BuiltIn), never removed, turned off or moved, and left out of
  every UI's registries (CLI `registry list --all` shows it "built in"); App
  Katalog's own app and runtimes are never rows of any list or count; Self
  and UpdateSelf (daemon), Settings' About (page, TUI: "App Katalog
  2026.12.02: up to date", Update to X, "Runtimes: CEF 156.0.28, used by App
  Katalog"), the CLI's `appkatalog self` and `self update`. Trust hides App
  Katalog's publisher unless its key needs the person. The store
  (internal/site) shows no appkatalog.net page (its home keeps Get App
  Katalog); the old /appkatalog.net/ store pages were removed by hand
  (upload-site owns only the current names: a store without a page it had
  leaves that folder; for the store agent).
- live.py: `--ak-also` (appkatalog.net's further places), `--apps-from`
  takes codemodify.net/appkatalog and /cef out of the suite's registry,
  proof_step for both publishers; upload-site's rsync parsing fixed (f371003).
- Uninstall removes the runtimes too (616e7f2: they are no rows of the list
  since 84900be; desk found ~/.local/lib/desktop-web/cef/6 left).
- **Live (final, the platform round):** desk package 286 ok / 1 FAIL (the fat
  test app's window came a moment after the 60 s wait: "window 1, its CEF
  shared" at the report), desk script 286 / 0, arch package 248 / 0 / 1
  notrun (CEF's libraries absent), w11 package 267 / 0 (and before the
  uninstall fix: w11 script 265 / 0), the Mac payload 181 / 0, the owner's
  Mac pkg 186 / 0. appkatalog.net gold where its key is pinned (desk: the
  GitHub place served), codemodify.net gold.
- **Not updated:** e2e/ftu/gate.py's offline gate staging (stage) still
  builds the old layout (App Katalog in codemodify.net's registry); the live
  path is current. To do before the next offline gate.

## The shared CEF (the owner, 2026-11-30: CEF an independent package through App Katalog)
Design: docs/spec.md 2.5 (runtimes and dependencies) and 1.1b (App
Katalog's own GUI, the bootstrap); framework: goframework R422
(desktop-web 7e5e3af, f10b8a0: guide.md "A shared CEF").
- **Places** (desktop-web looks there when a fat program carries no CEF
  and says nothing of its own): `<library place>/desktop-web/cef/<API>`,
  `<API>` the wrapper's API version (6), the user's `~/.local/lib` first
  (`%USERPROFILE%\.local\lib`), then `/usr/local/lib`, `/usr/lib`
  (`%ProgramFiles%\lib`). App Katalog installs a runtime like an app into
  `~/.appkatalog/apps/codemodify.net/cef/<version>/` and links the active
  version there (the system daemon: /opt/appkatalog and /usr/local/lib).
- **Format:** release `runtime: {link: {<os|platform>: path}}` (no
  commands, data or requires; a manifest all runtimes or none); release
  `requires: {<os|platform>: [{app, versions}]}`, ranges `>=156.0.28`,
  `>=1 <2` (internal/format/versions.go). Daemon: internal/service/runtimes.go
  (install first as a job of its own, auto-marked; removed with the last
  app needing it; refused while needed; updates only within every range;
  the link renamed over atomically, never over anything not ours);
  `EnsureEdition` and main.GUIRuntime (`codemodify.net/cef@>=156.0.28`,
  self-release.sh); Row `runtime`, `needed_by`, `requires`; InstallRequest
  `for`, RemoveRequest `leaving` (uninstall). UIs: badges "Runtime",
  "Needed by ..." (page, TUI), Remove not offered while needed, runtimes not
  installed listed only when searched for, details "Needs CEF 156.0.28 or
  later, installed with it ...". CLI list/info say the same.
- **Packager:** `runtime cef OUT --cef DIR --api 6` (stripped, RUNPATH
  $ORIGIN, LICENSE.txt and CREDITS.html in it), `build --no-cef`,
  `os-package --shared-runtime DIR` (the packages depend on CEF's system
  libraries, carry none of it). self-release.sh `--cef DIR [--cef-version
  156.0.28] [--cef-api 6]`: the GUI slim, `codemodify.net/cef` built and
  added to the edition's registry once per version, App Katalog's release
  requiring it on linux/amd64, the daemon baked with GUIRuntime.
- **Bootstrap:** setup (the install scripts) waits for the runtime; the
  GUI's start without CEF asks the daemon and waits (standard error says
  so); the daemon fetches it after each refresh. Why not an OS package of
  CEF: spec 1.1b.
- **Gate:** e2e/ftu `1b. the shared CEF` (Linux amd64 systems): the
  runtime installed for App Katalog with nothing by hand, its link, one
  libcef.so on the machine, App Katalog's GUI mapping it, a second fat app
  (e2e/ftu/fathello, `fat.test/fat-hello` from the gate's own registry
  fat.test, built `--no-cef`) installed with no second copy, its window on
  the same CEF, removed with the runtime kept (App Katalog needs it),
  removing the runtime by hand refused; after `appkatalog uninstall` no
  libcef.so and no ~/.local/lib/desktop-web.
- **Sizes (live3 build, 2026-11-30):** App Katalog's packages before ->
  after: .deb 188.6 -> 25.6 MB, .rpm 188.7 -> 25.6 MB, .pkg.tar.zst 169.9 ->
  24.0 MB (the deb still Depends on CEF's system libraries: libnss3,
  libgbm1, libcups2...); App Katalog's linux/amd64 archive in the registry
  154.5 -> 24.5 MB; the CEF runtime codemodify.net/cef 156.0.28 once,
  130.2 MB tar.xz (364 MB unpacked, stripped); fat.test/fat-hello 3.2 MB
  (built --no-cef).
- **Local HTTPS gate (live.py check --local-https, OUT scratchpad live3,
  with the gate's fixes 23fbb5a, 6df1ada, 13f5bf2):** desk package 236 ok /
  0 FAIL, script 235 / 0 (every CEF step: the runtime installed for App
  Katalog with nothing by hand, its link, the GUI's window on it, fat-hello's
  window on the same libcef.so with no second copy, the runtime kept after
  it, its removal refused, gone after uninstall); arch package 208 / 0 / 2
  notrun, script 207 / 0 / 2 (no display: the windows); fbsd 196 / 0, 195 /
  0 (thin, no CEF); w11 script 218 / 0, package 214 / 7: the 7 the
  first-time-user bug the live-track agent found the same day (no setup
  after the per-user MSI: nothing on Path, then secretvault not found, a
  stall), fixed in 9866917 after live3 was built; not this work's (no CEF
  on Windows). In w11 too: TestJunction and the e2e TestRuntime* PASS
  (4b05222). live3's site-apps.json was given "cef": true by hand
  (the live-track agent's gate.py now runs the CEF steps only where the
  build says its site carries the runtime; live3 predates the key). R422
  closed (goframework 82df005).
- **Since (2026-12-01):** the CEF runtime declares its system libraries
  (1c45331: 22, one per Debian package, apt/dnf/pacman names; the format's
  limit 16 -> 32 per list), so a fat app on a system without them is
  refused with the install command; Windows' runtime link is a junction
  where a symbolic link is refused (12216e8; goframework R423 asks
  vfs-source-disk for it). live3's site predates both: a new live build
  carries them (the live-track agent's).

## appkatalog.net's store pages (the owner, 2026-12-03)
`appkatalog-registry site OUT --key <directory root>` (internal/site)
makes appkatalog.net's static site from https://appkatalog.net/registry/ and
every registry it lists, each checked as App Katalog does (index chain,
pinned manifests, app and release signatures by the proof location's keys,
else the vouched ones; the proof level as the daemon works it out).
The first look (aa5e4bd, a text list) was rejected by the owner; the
second is an app market (the commit after a700e61): a sticky top bar with
search (/store/search.json), Discover, Publishers, Categories, Apps and
Get App Katalog; `/` (hero, featured publishers, new and updated, categories,
how it works, Get App Katalog per system with the visitor's system marked),
`/publishers/`, `/<publisher>/` (the header band with its level and places,
"Add to App Katalog" as a dialog opened by `#add`, in App Katalog or the
terminal), `/<publisher>/<app>/` (Install steps, screenshots with a
lightbox, the information panel), `/categories/`, `/categories/<slug>/`,
`/apps/`. Runtimes are in no grid (the publisher page's note, the needing
apps' links). Display titles: App Katalog's own app "App Katalog",
"secretvault" "Secret Vault" (DisplayTitle). The publisher card and the
publishers' page keep their own template and publishers.css. Release-owned
paths are never written (Reserved). `live.py build --with-site` (8671f00)
lays the pages at appkatalog.net's root; off by default, nothing uploaded.
Checked: e2e TestSite; the live registries (26 pages, 0 broken links;
headless Chromium shots light, dark and phone); on desk (with the first
look's page, same URL box), a fresh App Katalog with no directory,
`appkatalog registry add https://codemodify.net/appkatalog/registry/`, then
`list`: the 15 apps.
Regenerate:
```sh
go build -o /tmp/r ./registry && /tmp/r site OUT --key 5f30ab544685222d:ed25519:3xSe5TY8qB8TtKwHQ2f-EjNQs0-RRreECu7cXSY_RTU
```
**Live since 2026-12-03 (the owner: "go live")**: `live.py upload-site
--site <the site folder> --host www-static --appkatalog-net-root ...
--codemodify-net-root ...` sends only the store's names (index.html,
publishers, apps, categories, store, codemodify.net) to appkatalog.net's root;
no release rebuilt or re-signed. The dry run listed 90 new files and
index.html, nothing else; the server's sha256 of the 488 other files on both
roots were the same after; over https the 82 release files on appkatalog.net
were byte-identical (by sha256 or length and ETag), the pages and every
install, registry and download link answered 200. The owner's "coming soon"
index.html was kept in that run's OUT/owner-files/appkatalog.net/. To
update the pages: regenerate, then upload-site again (it replaces only
those names). Waiting on the owner: the publishers' browsing pattern (being
sent), the categories.

## Next steps
0. For the next release (the owner, 2026-11-21): system requirements
   declared in the manifest (media-player-video's daemon needs libmpv on
   the system; today only its description says so): a format field, the
   packager, the install refusing or warning when one is missing.
   commander's icon: its vector logo landed (commander a32bd4a writes
   art/appkatalog/icon.png at 256), the registry re-made with it;
   comms-pbx's icon comes with pbx's next release.
1. The owner tries M1/M2 (CLI, TUI, WUI) and answers the decisions above.
2. Footprint: appkatalog's nine release programs (appkatalogd, appkatalog,
   -shim, -tui, -wui, -gui (tags fat), -packager, -registry, -fleet; dev
   ./e2e/smoke/testca) are listed in goframework's
   tools/footprint-apps.json (2026-11-21, staged there, not committed).
   Their baselines are not recorded: the baseline is of go1.27.3 and the
   host's Go is 1.27.4, and footprint-apps.py refuses a partial --update
   across a toolchain change; the next full --update (the framework's)
   records them. Sizes on 1.27.4: appkatalogd 12.89 MB, appkatalog 9.20,
   -shim 1.51, -tui 10.58, -wui 10.94, -gui 11.36, -packager 11.24,
   -registry 13.95, -fleet 10.28.
3. MSI and the macOS .pkg: adopted (R380, 2026-11-22): os-package
   --format msi|macos (internal/ospkg/windows_macos.go); the MSI checked
   in w11 by the gate (2453b68, gate7 PASS: msiexec /i 0, the programs
   and appk.exe there, appkatalog 0.1.0 runs, appkatalog.lnk, /x 0, nothing
   left). The .pkg is not
   checked on a Mac (none reachable; R380 closed, ledger 4228f7f): its first
   check there is packaging-macos-pkg's `go test -tags integration`
   (pkgutil, lsbom), then appkatalog's .pkg by `installer -pkg` by hand; an
   app bundle for the GUI and a launchd plist are not made yet.
4. R179 (the fonts): appkatalog has no goldens of its own (its screenshots
   are the gate's, not kept in the repository): nothing to re-record.
5. Next release: adopt R394 (give the tray every size it takes, from
   trayMark) and R395 (check the icon in w11's tray), then drop the
   32 px-only drawing's comment.
6. Waiting on the owner: the Mac check of desktop entries (the Mac
   unreachable since 2026-11-19), code signing (open question 18).

## Start at login, 2026-11-26 (the owner: every daemon)

- `appkatalogd install` aligned with the suite's standard (daemon/install.go: restart only where the manager has both RestartOnFailure and RestartPreventExitStatus, so none on launchd; systemd Extras and the retry gone): system-service-all/manage at user scope (systemd user unit, launchd agent, Run key, cron @reboot), started now unless one answers. `appkatalogd --help` lists it. Checked: vet linux/windows/darwin/freebsd, `go test -race` of the package; desk offline (systemd user unit written, enabled, active; removed on uninstall), w11 offline (HKCU Run value written, StartupApproved enabled, the daemon started; value gone and the daemon stopped on uninstall).
