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
| `cli/` | appkatalog (and appk): cliflags with an operand pass (cliflags has no positional arguments, goframework R144), terminal-progress-line, `--json` |
| `shim/` | appkatalog-shim: standard library only (internal/launch), exec on POSIX, a job object on Windows |
| `packager/`, `internal/pack/` | appkatalog-packager and its library (the e2e fixtures use the library) |
| `internal/format/` | every document of the registry format and the validation rules (spec 2.3) |
| `internal/sign/` | the signed bytes (spec 3.4), key IDs, key files (goframework R306 closed app-only) |
| `internal/registry/` | reading a static registry as a client: the index chain (spec 3.5), pinned files, approvals |
| `internal/service/` | the daemon's core: state, registries, trust, jobs, the install pipeline, shims, pins, remove, switch, policies, cache |
| `internal/launch/` | ~/.appkatalog's layout and the shim's resolution (owner, folder pin, active, commands.json); shared by the shim and `appkatalog run` |
| `internal/desktop/` | desktop entries on Linux and the BSDs (the R304 workaround) |
| `internal/link/` | the Go clients' connection (ensure starts the daemon on the default address) |
| `web/` | the page of the WUI and the GUI (TypeScript; `web/build.sh` with tsc and esbuild into `internal/page`; `node --test src/`); `src/akapi.ts` generated (`go generate ./akapi`) |
| `internal/page/`, `internal/pagesrv/` | the built page (embedded) and its loopback server: Hosts, Origins, CSP, Launch, `/clients` passed on to the daemon's pages socket, `/media/<sha256>.png`, `POST /open`; `Backend` (the server's own link, the daemon started) |
| `wui/` | appkatalog-wui (127.0.0.1:50140, sign-in on; `link`, `open`) |
| `tui/` | appkatalog-tui (terminal-ui, terminal-ui-widgets) |
| `gui/` | appkatalog-gui (desktop-web fat, `go build -tags fat ./gui`; frameless, PageTitleBar; the page's loopback server per window; tray: Open, Update all (N), Quit, the count on the icon (R308); notifications; start at login asked at the first start) |
| `registry/`, `internal/store/` | appkatalog-registry, the store service (spec 9): signed uploads, checks, the review page, takedowns, the static registry it serves |
| `fleet/`, `internal/fleet/`, `fleetapi/` | appkatalog-fleet (spec 10) and its contract with the machines and its admins |
| `internal/unpack/` | the install pipeline's unpacking, shared by appkatalogd and the store's checks |
| `e2e/smoke/testca/` | test tooling: a throwaway CA for the store's VM steps (never shipped) |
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
appkatalog-packager registry init reg --id test.example --url file://$PWD/reg/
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
    no system frame. appkatalog-tui's ProbeTimeout is 1 s (R328: a
    just-opened terminal answered late, Ctrl+Enter came as Enter).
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
  named flags only: machine --id, policy sign/push --policy,
  curator-token --name).
- **2026-11-19: M5's rest** (spec 1.2): OS packages (`appkatalog-packager
  os-package`, internal/ospkg: deb, rpm, FreeBSD pkg; checked with dpkg,
  rpm, pkg in the debian13 and fbsd VMs; R330 for the writers), self-update
  (internal/selfupdate, service/self.go, the hand-off in every program;
  e2e TestSelfUpdate), the edition's icons (internal/icons, brand build's
  OUT/icons; R331 for .ico/.icns codecs). Not built: MSI, macOS .pkg
  (R330).
- **2026-11-19: Windows 11 checked** (e2e/smoke/w11.py, by hand, not in
  the gate: `python3 e2e/smoke/w11.py`, under w11's lock, about 8 min):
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

## M5 decisions where the spec was silent (for the owner to confirm)
1. The brand's policy is a floor: SetSettings never makes a setting
   looser than it; the brand's approval_keys must be whole keys
   (<id>:ed25519:<key>); key IDs alone are ignored.
2. A brand's config_url may be file:// (tests, a company share).
3. brand build copies the source, bakes the brand and runs `go build`
   for the daemon, CLI, shim, TUI, WUI, packager (and the fat GUI with
   --gui); it writes OUT/icons from the logo.
4. The gate drives no branded build in the VM (the host's TestBrand
   builds the daemon with the brand and checks it is baked in).
5. Self-update: automatic unless held (by the person or the fleet),
   whatever the app's update policy; versions compared as n.n.n (a build
   whose version is not, "dev", never updates itself or hands off).
6. The self app's release names its commands after appkatalog's programs
   (only an edition's own app may; appkatalog-shim never); its shims in
   ~/.appkatalog/bin run the newest copy, and every program hands off to
   it at start (the OS package's /usr/bin ones too).
7. A branded edition updates itself only when brand.json names its
   `self_app`; the branded build includes appkatalog-packager so the
   company can build that app's releases.
8. A system daemon updates the machine's copy in its own root; its users'
   programs hand off to their own copies only.
9. OS packages (the agent's questions): prerelease versions refused;
   the maintainer `appkatalog <packages@appkatalog.com>` is made up;
   no dependencies declared (WebKitGTK/CEF libraries); chrome-sandbox
   ships 0755 (CEF wants 4755 or user namespaces); only the user unit, not
   enabled globally; no system unit for `appkatalogd --system`; a brand's
   package still installs the same paths (no Conflicts); everything in
   --programs that is not a known program is packed as GUI runtime.

## M4 decisions where the spec was silent (for the owner to confirm)
1. The fleet's policy gets `sources[]` (registries it adds with their
   root keys); the groups' `registries` (IDs) are kept but not enforced.
2. The fleet's certificate is pinned at enrolment on trust of the
   one-time code (the code is the secret; no CA check).
3. The system daemon's socket is the administrator's only (0600): users
   do not see system-wide apps in their lists yet; they run them through
   `<root>/bin` (put on PATH by the administrator).
4. The policy's `updates.window` is read but not enforced (auto updates
   run at each refresh).
5. Denied versions are removed by the system daemon at once (spec "filled
   in"); a user's denied app is refused but not removed.
6. Remote access: remote clients cannot enrol, leave, or change remote
   access; a wrong fingerprint or token ends with exit 5 (unreachable).
7. Desktop entries for system-wide installs are not written (R304).

## M3 decisions where the spec was silent (for the owner to confirm)
1. Curators sign in with tokens only; the challenge signed with a
   curator's key (spec 9.3 "filled in") is not built.
2. A store's files must be at https:// URLs; every URL of every file is
   fetched and checked at each upload.
3. `proofs` in the store's config: proof files the operator gives for
   publishers whose proof location the store cannot read (air-gapped).
4. `review_listen`: a second, loopback-only address without TLS for the
   review page (curators through ssh -L); the main one needs TLS off the
   loopback interface.
5. A removed publisher's next upload waits for a curator again.
6. A key the store pinned that changes without a signed rotation is
   refused (403); there is no curator action to accept it yet.
7. Rate limits are one bucket for the whole API (20/s, burst 60), not
   per publisher and per address.
8. The archive scan unpacks every platform's archive with a 16 GB cap.
9. The store serves no files (hosting later, 9.6) and writes to a disk
   folder only (no vfs-source-remote-s3 target yet).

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

## Decisions made in M1 where the spec was silent (for the owner to confirm)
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
5. **Absolute entry names** (`/x`) in a tar are read as relative by
   vfs-source-archive-tar (as GNU tar does) and land inside the version's
   folder; entries with `..` are refused (the readers' `Skipped`). The
   spec says absolute names are refused: that needs the raw names (a
   framework row, R318).
6. **Download failures with wrong bytes** (checksum, past the signed
   size) are refusals (exit 4), other download failures failures (exit 1).
7. The packager's provisional choices (its 24 items: seq from `--seq`,
   `--registry` or out/'s history; unknown members of
   appkatalog-app.json refused; `@file` texts; hosted URLs relative only
   in file:// registries; CHANGELOG headings with trailing text...) are
   in the packager's code comments; listed in the M1 report.
8. Proof files are re-read when a release is signed by a key the pin
   lacks; the daily re-read (spec 3.2) is not done yet (the index's
   revocations reach the client at each refresh).

## Framework modules used
app-as-service-w-plugins, app-spec (clienthost, protocol, transport),
app-plugin (client, ensure, ensure/userservice, stub), cliflags,
terminal-progress-line/-spec, networking-http-client (Get, Download),
vfs, vfs-source-disk (UserPlaces, Single, WriteFile, Usage, pathenv),
vfs-source-archive-tar/-zip (open with MaxEntries/MaxUnpacked, Skipped;
writers for the packager), vfs-operations (Copy, ConfineLinks,
SafeModes), codecs-compress-xz, codecs-image-webp, graphics-svg,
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
- M2: R328 (terminal-ui probe decides once; ProbeTimeout 1 s kept); R319 (Checkbox.SetTitle), R320 (RadioGroup.SetOptions), R321 (the
  Markdown view's raw HTML), terminal-ui-widgets; ledger f2db404.
- R304 desktop entries (workaround internal/desktop, Linux/BSD), R308 (built and adopted: desktop-web b73bc21),
  R309 (M2) as before.
- R317: the tar and zip writers can't make reproducible links and
  folders (Mkdir takes no Modified, Symlink no options, zip no Link).
- R318: the archive readers clean absolute names silently.

## Next steps
1. The owner tries M1/M2 (CLI, TUI, WUI) and answers the decisions above.
2. tools/footprint-apps.json: add appkatalog's four programs (the
   framework's tool; its baseline file had someone else's edits).
3. MSI and the macOS .pkg once R330 has them; the Mac check of desktop
   entries (the Mac was unreachable 2026-11-19); adopt R333 (window
   placement) when it lands; code signing (open question 18).
