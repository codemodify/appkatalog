# appkatalog: handover

## What it is
A general, white-label, cross-platform app market, the rebuild of
agoratool (frozen at its commit a29d0c3) on goframework. The owner owns
appkatalog.com and appkatalog.net. docs/spec.md is the design (approved
by the owner's "build everything agreed", 2026-11-18), docs/decisions.md
every owner decision.

Programs (spec 1): appkatalogd (daemon, owns state), appkatalog (CLI,
also `appk`), appkatalog-shim, appkatalog-packager: **built (M1)**;
appkatalog-tui and appkatalog-wui: **built (M2)**; appkatalog-gui
(desktop-web fat): written (gui/, uncommitted), waiting on desktop-web's
page-titlebar flag (see "Where it stands"); appkatalog-registry (the
store service, M3), appkatalog-fleet (M4): not yet.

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
| `gui/` | appkatalog-gui (desktop-web fat, frameless, PageTitleBar; tray, notifications, start at login): not committed yet |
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
  - **The GUI is not wired**: desktop-web's page-titlebar flag
    (`Config.PageTitleBar`, fat wrapper API v3) is still uncommitted in
    desktop-web's tree (another agent). gui/ (main.go, notices.go,
    startup.go, icon.go) and e2e/smoke/vm_gui.py are written against it
    and vet clean with -tags fat on the working tree, left uncommitted on
    purpose. When the flag lands: rebuild the fat wrapper in desk
    (tools/desktop-web-fat.py setup, build), add appkatalog-gui
    (tags fat) to smoke.json, call vm_gui.smoke_gui from vm.py after the
    WUI, run the gate, commit.
  - R308 (tray menu with Update all, badge) is not built: desktop-web is
    the other agent's tree right now. The GUI's tray is desktop-web's
    (Open/Quit); the update count is in the window title meanwhile.

## Decisions made in M2 where the spec was silent (for the owner to confirm)
1. The vouched keys are used only when the proof location cannot be
   read; the proof always comes first (spec 3.2 now says so).
2. The daemon's second socket for pages (spec 6.1 now says so); the
   page server drops the browser's Origin after its own check.
3. Open is offered only for an app whose main command has a menu entry
   (a desktop app); command-line apps show no Open (Copy install
   command in details).
4. The first-install questions dialog (spec 6.4: file types, URL
   handlers, autostart) is not built in any UI: akapi does not yet say
   what an app would ask. Installs say no to all three.
5. Sizes in the UIs are powers of 1000 (KB, MB, GB); the CLI keeps MiB.
6. GUI notifications: updates available (when the count grows), an
   update installed, a failed job, a key changed, a version marked
   dangerous; installs the person started are not announced.
7. The theme is per UI (the page's per browser, the TUI's in its own
   file); the language is the daemon's setting.
8. Remote access and Organisation parts of Settings are not shown (M4).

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
- M2: R319 (Checkbox.SetTitle), R320 (RadioGroup.SetOptions), R321 (the
  Markdown view's raw HTML), terminal-ui-widgets; ledger f2db404.
- R304 desktop entries (workaround internal/desktop, Linux/BSD), R308,
  R309 (M2) as before.
- R317: the tar and zip writers can't make reproducible links and
  folders (Mkdir takes no Modified, Symlink no options, zip no Link).
- R318: the archive readers clean absolute names silently.

## Next steps
0. Wire the GUI once desktop-web's page-titlebar flag lands (above), then
   R308 in desktop-web under its rules, and the gate with the GUI.
1. The owner tries M1/M2 (CLI, TUI, WUI) and answers the decisions above.
2. tools/footprint-apps.json: add appkatalog's four programs (the
   framework's tool; its baseline file had someone else's edits).
3. M3 store, M4 fleet, M5 brands/other OSes/packages.
