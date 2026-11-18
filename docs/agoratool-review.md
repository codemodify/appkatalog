# agoratool review, for the appkatalog rebuild

Reviewed 2026-11-17, read-only. Old tree: `~/go/src/github.com/codemodify/agoratool`.
All references are `file:line` in the **working tree** (the latest state),
unless marked `HEAD`.

State of the repository:
- 2 commits (2026-05-03): `bfc97dd add first draft`, `0021bd6 update with more polished models and UI`.
- 41 uncommitted changes (late May to early June 2026, +1048/-1249): the
  schema rewrite (AppInfo/Versions/Assets/Source becomes App/Packages),
  `internal/sources` (GitHub-releases and URL-template version discovery)
  and `testdata/registry` deleted, and new untracked work: the
  registry server (`cmd/agoratool-registry`, `internal/registryserver`),
  the packager (`cmd/agoratool-packager`, `internal/packager`),
  `handlers/storage.go` (disk usage, cache clear), `cli/cache.go`,
  `webui/screenshots.go`, `registry-data/`, `tests/`, `buildall.sh`.
- Untracked and **not ignored** (there is no `.gitignore`): `tests/` is
  **3.7 GB** of commander binaries and their `.tar.xz` packages, and five
  built binaries at the root (`agoratool`, `agoratoold`,
  `agoratool-packager`, `agoratool-registry`, `main`, about 66 MB). A
  plain `git add .` would commit all of it.
- Size: 8.4k lines of Go (2.5k more in tests) plus 1.7k lines of
  templates and CSS.

---

## 1. WHY

**The problem** (readme "why"): every platform distributes apps its own
way, each store has its own agenda, and a publisher has to learn every
channel. That locks in both users and publishers. agoratool ("agora", the
market) is meant to be one neutral way to **publish, find, install, update
and swap versions** of apps on any OS, without a gatekeeper.

**The pitch**:
- A **registry** lists apps. The binaries live wherever the publisher
  wants them (S3, their own server, a CDN). The registry only holds
  metadata (`internal/registryserver/server.go:1-6`).
- A **daemon** installs, updates, removes and runs side-by-side versions,
  with shims on PATH and per-project pins (like JetBrains Toolbox, asdf
  or nix).
- It is a **white-label engine**: a company can rebrand it (name, logo,
  "powered by"), point it at its own registry, and lock out other
  registries (`internal/config/config.go:147-167`).
- Inspirations (readme): JetBrains Toolbox, KDE "Get New Stuff", the app
  stores, pacman, FreeBSD ports, flatpak/AppImage/snap, nix, Synaptic,
  F-Droid.

**Who it is for**:
- **End users**: browse a catalogue (web, GUI, TUI, CLI), install with
  one command, switch versions.
- **App publishers**: `agoratool-packager` turns a folder of per-platform
  builds into `.tar.xz` packages plus a manifest, then publishes the
  manifest to a registry with a scoped token.
- **Companies white-labelling it**: their own branding, their own
  registry, the public default registry hidden, users unable to add
  registries. Planned, not built: a central daemon pushing installs to
  client daemons (readme's `--server`/`--client`).

The new name's readme ("a library of approved apps", from *katalogos*)
adds **approval** (curation), which the old code has no notion of
(section 6, Q3).

---

## 2. WHAT: features as the code actually works

Legend: **works**, **partial**, **stub**, **readme-only**, **broken**.

### 2.1 Registry format (schema 1)
- **Index** `GET <registry>/index.json`: a bare JSON array of full `App`
  documents. The registry server builds it on the fly from
  `apps/*.json` (`registryserver/storage.go:726-758`). The daemon decodes
  it with `DisallowUnknownFields` and checks only that each entry has a
  name (`appinfo/appinfo.go:103-116`). **works**
- **App manifest** `GET <registry>/apps/<name>.json`
  (`registry/registry.go:141`). The doc comments still say `tools/`
  (`appinfo.go:5`, `cmd/agoratool-registry/main.go:2`, packager help).
  - App-level fields: `schema` (must be 1), `vendor{id,name,url}`, `id`
    (opaque, "FIXME signature check", unused), `name` (a slug matching
    `^[a-z0-9][a-z0-9_-]{0,63}$`), `title`, `summary`, `summary_long`
    (markdown), `license_url`, `page_url`, `support_url`, `tags[]`,
    `screenshots[]`, `shim`, `packages[]`.
  - Authoring-only fields, stripped by the packager:
    `download_url_template` (with `{app} {version} {os} {arch}`) and
    `launcher_per_os`.
  - Package (one per version, newest first):
    `version`, `published_on`, `launcher_per_os{goos: relpath}`,
    `package_urls{goos:{goarch:url}}`, `screenshots_url` (a `.tar.xz` of
    images).
  - Required: name, summary, summary_long, page/support/license URLs,
    vendor name and URL, at least one package, each with a version and at
    least one URL (`appinfo.go:118-182`).
  - **Not validated**: `version`, `shim` and `launcher_per_os` values (a
    security problem, see 3.6), and URL schemes (`file://` is accepted
    from a remote registry).
- **Artifacts**: `.tar.xz` from the packager. The installer also takes
  `.tar.gz`/`.tgz`, `.txz` and `.zip`. `.dmg` and `.exe` are rejected
  ("not yet supported", `installer/archive/archive.go:36`). A URL with no
  recognised extension is treated as tar.gz (`archive.go:28`).
- **Platforms**: Go's GOOS/GOARCH names, the matrix from
  `go tool dist list` (`cmd/agoratool-packager/init.go:44-65`).
- **Checksums**: the packager writes `<archive>.sha256` sidecars
  (`packager/bundle.go:124-131`), but **the manifest has no checksum
  field and the installer verifies nothing**. The uncommitted work
  deleted the HEAD verification step (`asset.SHA256URL`, see the HEAD diff
  of `installer.go`). `verifySHA256`, `fetchSHA256` and `hashFile`
  (`installer.go:328-427`) are now dead code. **readme-only/regressed**
- **Signatures**: none. `vendor.id` and `id` carry "FIXME: add signature
  check" (`appinfo.go:26, 36-39`). **stub**

### 2.2 Install, update, remove, pin, swap
- `install <name>[@version]`: queues a job and streams progress
  (`cmd/agoratool/cli/tools.go:111-130`). **broken for any version except
  the latest**: the installer always takes the URL and launcher of
  `Packages[0]` (`appinfo.go:193-218`, used at `installer.go:82` and
  `installer.go:90,157,167`), whatever version was asked for. So
  `install commander@1.0.0` downloads the 2026.05.22 archive into
  `apps/commander/1.0.0/`. The test (`installer_test.go:66`) uses a
  `{version}` URL template, which hides this. It is a leftover from the
  old schema, where one Version spec templated every version.
- `update <name>` / `update --all`: installs `Packages[0]` and moves
  `current` to it (`handlers/tools.go:158-195`). Old versions stay on
  disk; nothing cleans them up. **works** (within the bug above, the
  latest is right)
- `uninstall <name>@<version>`: removes the version folder; when it was
  the last, removes the shim and the app folder; when it was the active
  one, picks the **lexically** last remaining version
  (`installer.go:175-194`; `2026.05.9` sorts after `2026.05.10`). The
  readme says `remove`, which does not exist. **works / partial**
- `use <name> <version>`: switches the global `current` symlink (a text
  file on Windows when symlinks are refused, `versions/versions.go:22-39`).
  `--local` writes `.agoratool-version` (`<name> <version>` lines) in the
  current folder (`versions.go:116-138`). **works** on POSIX. On Windows
  the `.cmd` shim ignores pins, and the text-file fallback for `current`
  breaks the `.cmd` shim, which assumes a folder (`shims/shims.go:129-146`).
- `run <name> [args]`: the **daemon** starts the binary as its own child,
  with output going to the daemon's stdout (`handlers/tools.go:224-261`).
  An odd place for a CLI run: the child gets the daemon's environment.
  **works**
- Readme's `atool` short name: does not exist. The screenshots show
  `atool install`, which is from HEAD; the working tree says
  `agoratool install`.

### 2.3 Shims
A POSIX `sh` script per app in `~/.local/bin/<shim>`. It walks up from
`$PWD` looking for `.agoratool-version` (it needs `awk`), then falls back
to `<data>/<name>/current`. On Windows it writes a `<shim>.cmd` that only
uses `current` (`shims/shims.go:82-146`). `AGORATOOL_DATA` overrides the
data folder. **works (POSIX) / partial (Windows)**. It silently
overwrites any existing file with the same name in `~/.local/bin`, and
the shim name is not validated (see 3.6).

### 2.4 Projects (the JetBrains-Toolbox leftover)
`project add <path> --tool=<app>`, `list`, `remove`, `discover` (scans
VS Code's `storage.json` for `file://` strings), and `open <id|basename>`,
where the daemon runs `<launcher> <path>` (`handlers/projects.go`,
`projects/discovery/vscode.go`). Discovered projects get the tool
`vscode`, which only opens if a registry app named `vscode` is installed.
There is a web page (`templates/projects.html`); the GUI and TUI have
none. **partial**

### 2.5 Branding / white-label
`config.json` `branding{app_name, powered_by_text, powered_by_url, logo,
disable_user_registries}`, and `default_registry{url, disabled, hidden}`
(`config/config.go`):
- `hidden` means the default registry is never fetched or shown.
  `disable_user_registries` means user URLs are ignored and the add-URL
  field is hidden.
- The logo can be any image path, else `<config>/icon.svg`, else the
  embedded SVG (`branding/loader.go`).
- Applied in the web UI (title, favicon, footer) and in the Fyne window
  title and icon. **Not applied** in the Fyne header (hard-coded
  "agoratool", `cmd/agoratool-ui-fyne/main.go:115`), the TUI title
  (`tui/tui.go:401`), CLI texts, shim texts, binary names, the Fyne app
  ID (`io.agoratool.fyne`), the pin-file name or the env var names.
- It is configuration on the user's machine, not enforcement: anyone can
  edit `config.json`. There is no build-time branding.
- **partial**

### 2.6 Multiple registries
`config.Effective()` gives the default registry first, then the user's
(`config.go:205-214`). Names are merged first-wins
(`registry/registry.go:178-202`). A later registry is silently shadowed
on a name clash, and there is no vendor namespacing. Refresh reports
which registries failed (`handlers/registries.go:88-112`). `http(s)://`
and `file://` registries both work, and a `file://` folder without an
index is read as a "dir mode" registry (`registry.go:49-101`). **works**

### 2.7 Daemon modes and central distribution
- `agoratoold [--listen host:port]`, default `127.0.0.1:44001`
  (`cmd/agoratoold/main.go:25`). **works**
- The readme's `agoratoolD --server`, `--client --serverURL` and the UIs'
  `--serverURL`: **readme-only**. No such flags exist, and `client.New()`
  hard-codes `127.0.0.1:44001` (`client/client.go:43`).
- The readme's "cli without daemon, probes 1s": **readme-only**. The CLI
  always auto-spawns `agoratoold` (found on PATH or next to itself) and
  waits up to 5 s (`client/spawn.go:19-38`).
- `daemon status|start|stop`: `stop` uses SIGTERM on the PID file, and is
  "not yet implemented" on Windows (`cli/daemon.go:48-57`). **partial**

### 2.8 CLI (`agoratool`, cobra)
`registry list|add|remove|refresh`, `list`, `info`, `install`,
`uninstall`, `update [--all]`, `use [--local]`, `run`, `project
add|list|remove|discover`, `open`, `daemon status|start|stop`, `doctor`
(paths, PATH check, daemon, registries), `web` (opens the browser),
`cache status|clear`, and a global `--json`.

Bugs:
- Download progress never shows. The handlers pass job ID `""` to the
  installer (`handlers/tools.go:117,174`), and `streamJob` drops events
  whose `job_id` differs (`cli/cli.go:110`).
- `list` prints "no registries configured" and stops on **any** warning,
  even when one registry out of several failed (`cli/tools.go:31-36`).

**works / partial**

### 2.9 Web UI (served by the daemon itself, html/template)
- Catalogue (search filter, install button, copy command, cloud
  version against local version, in red when they differ).
- Details modal (`/apps/<name>?embed=1`) with Overview (markdown via
  goldmark, links, registry, screenshots) and Versions (install, use,
  uninstall per version).
- Settings (theme Light/Light HC/Dark/Dark HC, square/rounded corners,
  registries add/remove/toggle default), storage and cache-clear, and the
  projects page.
- Screenshots: the package's `screenshots_url` tarball is fetched,
  extracted to `cache/screenshots/<name>/<version>/` and served at
  `/screenshots/<name>/<version>/<file>` (`webui/screenshots.go`).
- Install progress is polled every 500 ms; the page does **not** use
  `/events`.
- `htmx.min.js` and `htmx-sse.js` (60 KB) are embedded but never used (no
  `hx-` attribute anywhere): dead assets.
- Screens 01-04 show this UI, from HEAD (port 44000, `atool install`,
  `testdata/` registry).

**works** (security issues in 3.6)

### 2.10 Fyne GUI (`agoratool-ui-fyne`)
A list of apps with an install dot and the active version; a detail pane
with Install latest, Update to latest, and Use/Uninstall per installed
version; a Registries dialog for user URLs. It listens to `/events` to
refresh and polls jobs.
- **No system tray**, though the readme promises one (`fyne.io/systray`
  is only an indirect dependency).
- No version picker for install, no projects, no settings, no
  `--serverURL`.
- The detail pane does HTTP on the UI thread (`main.go:152`).

**partial**

### 2.11 TUI (`agoratool-ui-terminal`, bubbletea)
A filterable list; `i` install latest, `u` update, `r` reload, `q`
quit; it polls jobs. No details, uninstall, version switch, registries
or branding. The readme calls it `agoratool-ui-tui`. Dead code:
`flash()` (`tui.go:595-599`), an unused ctx (`tui.go:571-573`).
**partial**

### 2.12 Packager (`agoratool-packager`)
- `init [dir] [--version 1.0.0] [--os ..] [--arch ..] [--force]` creates
  `<dir>/<version>/agoratool-app.json` (a sample),
  `<version>/<os>-<arch>/` for every platform matching the filters, and
  `<version>/screenshots/` (`cmd/agoratool-packager/init.go`).
- `package <version-dir> [--preview] [--clean] [--non-interactive]`
  (`packager/build.go`). The folder name is the version.
  - Asks on the terminal for any missing required field.
  - Discovers `<os>-<arch>/` folders.
  - Packs each as `<name>-<version>-<os>-<arch>.tar.xz` with a top-level
    `<name>/` prefix (the installer strips one level), plus a `.sha256`
    sidecar. Archive and sidecar are reused if both exist.
  - Packs `screenshots/` the same way.
  - Infers the launcher (`<name>`, `<name>.exe`, `bin/<name>`, or the only
    file), falling back to `launcher_per_os`.
  - Expands `download_url_template` into `package_urls`; `--preview`
    writes `file://` URLs instead.
  - Writes and round-trip validates `<parent>-dist/<version>/<name>.json`.
- `verify <version-dir>` is a dry run.
- `publish <dist-version-dir> --registry URL --token T` (or
  `AGORATOOL_TOKEN`) POSTs the one manifest as multipart to
  `/api/publish` (`packager/publish.go`). The archives must be uploaded
  by hand beforehand; the packager only prints a hint.

Issues:
- Symlinks in the input become tar symlink entries with an **empty
  target** (`bundle.go:96` passes `""` to `FileInfoHeader`; the comment at
  `bundle.go:26-28` says they become regular files). The installer then
  fails at `os.Symlink("", …)`.
- Reuse trusts any existing archive and sidecar without re-hashing, so a
  crash mid-write leaves a bad archive that gets reused.
- Help texts and the package doc describe an older layout
  (`agoratool-package.json`, tar.gz, `tools/<id>.json`, `--emit-registry`:
  `cmd/agoratool-packager/main.go:17-26`, `packager/config.go:5-23`).
- `DiscoverVersions` and `SelectVersion` are used only by tests.
- The screenshots URL is derived by replacing the literal `{os}-{arch}`
  in the template (`build.go:144`); any other template shape gives a
  wrong URL.
- The sample `tests/commander/*` declares launcher `commander`, but the
  archive holds `commanderd_<os>-<arch>`, `commander-tray_…` and so on,
  with no `commander` binary. Installing it would extract fine but leave a
  dead shim, and every install would re-extract, because
  `launchExists` is never true.

**works / partial**

### 2.13 Registry server (`agoratool-registry`)
- `serve --root ./registry-data [--listen 127.0.0.1:44000]`,
  `add-token --scope 'prefix*' --note …` (prints the token once),
  `list-tokens` (masked).
- Public routes: `GET /index.json` (built per request, sha256 ETag,
  gzip) and `GET /apps/{name}.json`.
- Bearer routes: `POST /api/publish` (multipart with one `manifest` part,
  at most 256 MiB, read whole into memory) and `DELETE /api/apps/{name}`
  (`registryserver/server.go:283-311`).
- Publishing merges by version: the same version replaces, the list is
  sorted newest first, and app-level fields come from the newest version
  (`storage.go:570-618`).
- Storage: `<root>/apps/<name>.json` and `<root>/tokens.json`. The doc
  comments still mention a `packages/` folder that no longer exists.

Issues:
- **Tokens stored in plain text and written mode 0644**: `store.Save`
  does a `chmod 0644` (`store/store.go:92`), and the live
  `registry-data/tokens.json` is `-rw-r--r--`.
  - Format (values not shown): `{"schema": int, "tokens": [{"token":
    32-hex string, "scope": glob string, "note": optional string}]}`.
    One token, scope `*`.
- Scopes are prefixes on app **names**, with no vendor binding, so names
  are first come, first served (squatting).
- No TLS (it expects a reverse proxy), no rate limit, no audit log, no
  per-version yank: delete removes the whole app.

**works**

`registry-data/apps/commander.json` mixes `example.com` URLs with
absolute `file://` paths into the developer's checkout. It installs only
on that machine.

### 2.14 Caching
- Registry documents: an on-disk cache keyed by sha256(URL), with
  ETag/Last-Modified revalidation, and the stale copy served on a network
  error or non-2xx (`registry/cache.go`). **works**
  - But there is **no TTL**: every `/api/apps`, every page render and
    every install revalidates every registry over the network, one after
    another, holding a per-registry mutex during the fetch
    (`registry.go:104-125`), with a 30 s timeout. One dead registry
    stalls the UI for 30 s on each request.
  - Bodies are read with no size limit (`cache.go:104`).
- Downloads: `cache/downloads/<name>-<version>-<basename>`. An existing
  non-empty file is reused forever (`installer.go:221-224`). Writes go
  straight to the final name, not a temp file, so a crash leaves a
  truncated file that is then reused. A republished archive at the same
  URL is never fetched again.
- Screenshots: extracted once per (name, version).
- `cache status|clear` (`handlers/storage.go`). **works**

### 2.15 Events and jobs
- Jobs: an in-memory runner with an 8-byte random ID; each tool's jobs
  run one at a time; states queued/running/ok/error
  (`server/jobs/runner.go`). There is no cancel (`context.Background()`
  is always passed), no persistence, no list endpoint, and finished jobs
  are never evicted (the map grows forever).
- Events: an SSE hub at `GET /events` (Bearer) with a 64-event buffer
  per subscriber, events dropped for slow subscribers, a 15 s ping
  (`server/events/hub.go`). Event types: `job.queued|running|ok|error`,
  `job.progress` (phase resolve/download/extract/shim/done, bytes/total;
  the `verify` phase is never emitted now), `app.installed`,
  `app.uninstalled`, `app.updated`, `app.active_changed`.
  `PublishWithTimeout` is unused.

**works**

---

## 3. HOW

### 3.1 Processes
| binary | role | talks to |
|---|---|---|
| `agoratoold` | daemon: owns config, installed state, registries cache, jobs; serves the JSON API, SSE and the web UI on one port | registries (HTTP/file), artifact hosts |
| `agoratool` | CLI; auto-spawns the daemon | daemon over HTTP + Bearer |
| `agoratool-ui-fyne` | desktop GUI | daemon (HTTP + SSE) |
| `agoratool-ui-terminal` | TUI | daemon (HTTP, polling) |
| `agoratool-packager` | publisher tool | the filesystem; the registry server (`/api/publish`) |
| `agoratool-registry` | registry server | the filesystem |

Auth between the local processes: a 48-hex token in `<config>/token`
(0600, `server/auth.go:15-31`), sent as `Authorization: Bearer`. The
browser gets it embedded in every HTML page (`webui.go:172`,
`layout.html:20`) or from `GET /auth`, which answers loopback peers only.

### 3.2 Daemon HTTP API (`handlers/handlers.go:15-37`)
Public:
- `GET /healthz` returns `{"status":"ok"}`.
- `GET /auth` returns `{"token"}` (loopback only).
- Web pages: `GET /`, `GET /projects`, `GET /apps/{name}[?embed=1]`,
  `GET /screenshots/{name}/{version}/{file}`, `GET /static/*`,
  `GET /icon[.svg|.png]`.

Bearer:
| method path | body | answer |
|---|---|---|
| GET /events | (none) | SSE stream (see 2.15) |
| GET /api/registries | (none) | `{default?:{url,disabled,hidden}, urls:[], allow_user_urls}` |
| PUT /api/registries | `{default?:{disabled}, urls?:[]}` | same shape |
| POST /api/registries/refresh | (none) | `{refreshed, registries:n, failed:[{url,error}]}`, 502 when all failed |
| GET /api/apps | (none) | `{apps:[App + registry_url, installed[], active, update_to(unused)], warning?}` |
| GET /api/apps/{name} | (none) | `{app_info, registry_url, installed:[InstalledApp], active, latest}` |
| POST /api/apps/{name}/install | `{version?}` | 202 `{job_id}` |
| POST /api/apps/{name}/uninstall | `{version}` | 202 `{job_id}` |
| POST /api/apps/{name}/update | (none) | 202 `{job_id}` |
| PUT /api/apps/{name}/active | `{version}` | `{name, active}` |
| POST /api/run | `{name, version?, args[]}` | `{pid, argv0}` |
| GET /api/jobs/{id} | (none) | Job `{id,kind,tool_id,version,status,error,started,completed}` |
| GET /api/storage | (none) | `{cache_bytes, apps_bytes, cache_path, apps_path}` |
| POST /api/cache/clear | (none) | `{bytes_freed, cache_path}` |
| GET/POST /api/projects | `{path, tool_id}` | Index / 201 Project |
| DELETE /api/projects/{id} | (none) | 204 |
| POST /api/projects/{id}/open | (none) | `{pid, argv0, path}` |
| POST /api/projects/discover | (none) | `{discovered, added}` |

The typed Go client is `internal/client/client.go`, and the SSE reader is
`client/events.go`.

### 3.3 Data on disk (`internal/paths/paths.go`)
The uncommitted work moved from per-OS XDG folders (HEAD) to one tree on
every OS. The readme still says `~/.config/agoratool/config.json`.
```
~/.agoratool/                 AGORA_TOOL_CONFIG
  config.json                 {schema, default_registry?, registries?, branding?}; written slim
  token                       daemon bearer token (0600)
  installed.json              {schema, apps:{name:[{name,version,installed_at,launch_rel,shim,source_archive}]}, active:{name:version}}
  projects.json               {schema, projects:[{id,path,tool_id,source}]}
  icon.svg                    optional brand icon
  agoratoold.pid
  apps/<name>/<version>/...   AGORA_TOOL_APPS; apps/<name>/current -> <version> (symlink, or a text file on Windows)
  cache/                      AGORA_TOOL_CACHE
    registry/<sha256>.body|.meta.json
    downloads/<name>-<version>-<file>
    screenshots/<name>/<version>/*.png
~/.local/bin/<shim>           (%LOCALAPPDATA%\agoratool\bin\<shim>.cmd on Windows)
```

`config.json` fields:
- `schema`: 1.
- `default_registry.url`: default `https://agoratool.net/registry`.
- `default_registry.disabled`: user-toggleable.
- `default_registry.hidden`: operator only.
- Legacy `default_registry.enabled`, migrated on read.
- `registries[]`: user URLs.
- `branding.app_name`, `powered_by_text`, `powered_by_url`, `logo`,
  `disable_user_registries`.
- Defaults: "Agora Tool", "Web 9.0", `https://web9dot0.net`.

`installed.json` and the `current` symlink both record the active
version, and nothing reconciles them: `recordInstalled` sets
`Active[name]` only when it is empty, while `finalize` sets `current`
only when it is empty.

### 3.4 Install pipeline, step by step (`installer/installer.go:70-118`)
1. Resolve: the URL for `runtime.GOOS/GOARCH` from **`Packages[0]`**
   (the bug in 2.2); `{version}` is replaced; the archive kind comes from
   the extension.
2. Already-installed check: if `<data>/<name>/<version>/<launcher>`
   exists, skip straight to step 6.
3. Download: a `file://` URL is copied into the cache. For HTTP(S) a
   non-empty cached file is reused; otherwise a GET with a 30-min client
   timeout writes straight to the final cache name, with progress events
   every 100 ms. Plain `http://` is accepted. No checksum, no
   signature, no size limit, no resume.
4. Verify: **removed** in the uncommitted work.
5. Extract to `<dest>.tmp` with strip=1, then `RemoveAll(<dest>)` and
   rename `<dest>.tmp` to `<dest>`.
   - tar(.gz/.xz) handles dirs, regular files (mode from the header) and
     symlinks. Hard links, devices and other entries are skipped
     silently.
   - zip handles files and dirs.
   - `safeJoin` rejects `..` in entry names, but checks lexically only
     (see 3.6).
6. Finalize: set `current` if none is set; write the shim from
   `Packages[0].LauncherPerOS`; record in `installed.json` (done by the
   handler).
7. Rollback: there is none beyond the tmp-then-rename. If the shim write
   fails after the rename, the version folder stays but is never recorded
   (an orphan). The previous version is never kept as a fallback for a
   reinstall: `RemoveAll(dest)` first.

### 3.5 Cross-platform handling
- **Linux/BSD**: `~/.local/bin` shims, symlinked `current`. There is no
  `.desktop` entry or icon install, so a GUI app installed this way never
  appears in the desktop's menus. That matters for a distribution's app
  catalogue.
- **macOS**: same as Linux. `.dmg` and `.app` bundles are unsupported,
  and nothing handles quarantine (Gatekeeper) or notarisation.
- **Windows**: `.cmd` shims in `%LOCALAPPDATA%\agoratool\bin` (not on
  PATH; `doctor` suggests `setx PATH "%PATH%;…"`, which truncates long
  PATHs at 1024 characters). Pins are ignored, the `current` text-file
  fallback breaks the shim, and `daemon stop` is not implemented. Detached
  spawn works.
- Tests run on Linux only. Nothing in the repository checks Windows or
  macOS.

### 3.6 Security (ordered by severity)
1. **The token is in every unauthenticated HTML page**
   (`webui.go:80-84,172`; `layout.html:20`).
   - With `--listen 0.0.0.0:…`, which the readme's server mode implies,
     anyone who can reach the port gets full control: install, uninstall,
     `/api/run` (start installed binaries), registry edits.
   - Even on loopback there is **no Host or Origin check**, so a DNS-
     rebinding page can read `/` and take the token.
   - No CSP or other security headers are set anywhere.
2. **SVG screenshots run on the daemon's origin**.
   - A publisher's screenshot tarball may contain `.svg`
     (`screenshots.go:23-30`), served with `http.ServeFile` from the
     daemon origin (`screenshots.go:160`).
   - The details page links each screenshot with `target=_blank`
     (`templates/tool.html:47`), so a click opens the SVG as a top-level
     same-origin document: its script can `fetch("/")`, read the token
     and drive the API.
   - Any app publisher can take over a user's daemon this way.
3. **Path traversal from registry data** (registries are unauthenticated
   and unsigned):
   - `version` is unvalidated, so `dest = <data>/<name>/<version>` can
     escape. `RemoveAll(dest)` (`installer.go:109`) and the screenshots
     `RemoveAll(dest)` (`screenshots.go:86`, reachable by an
     unauthenticated GET) can delete arbitrary folders. A version such as
     `../../..` resolves to the home folder.
   - `shim` is unvalidated: `filepath.Join(binDir, shim)`
     (`shims.go:45,58`) with `../.profile` overwrites shell start-up files
     with a script, and `git` replaces a binary on PATH.
   - `launcher_per_os` values are pasted unescaped inside double quotes
     into the `sh` and `.cmd` shims (`shims.go:86-126,132-146`): a
     launcher like `$(…)` runs a command when the shim runs.
   - API-side, `uninstall`/`active` with version `../..` reach
     `RemoveAll` and `Symlink` outside the app folder
     (`installer.go:177-178`, `handlers/tools.go:206`). This needs the
     token, which item 1 leaks.
4. **Archive extraction escapes through symlinks**. A tar symlink entry
   (`archive.go:107-114`) is created with any `Linkname`, absolute or
   `..`, and a later entry `link/x` passes the lexical `safeJoin`, then
   writes through the link outside the destination. There is also no
   size limit on decompression (xz or zip bombs fill the disk).
5. **No integrity anywhere**: checksum verification removed (2.1), no
   signatures, `http://` allowed, and `file://` URLs accepted from a
   remote manifest (the daemon will read and copy a local file named by
   a remote registry into its cache: `installer.go:209-213`,
   `cache.go:68-69`).
6. **`curl -LkO https://agoratool.net/install`** in the readme: `-k`
   turns off TLS verification for the bootstrap installer. That makes it
   trivially open to MITM, and it is the worst place for it.
7. Registry server: plain-text tokens readable by all users (0644; see
   2.13); name squatting; no TLS. `middleware.RealIP` without trusted
   proxies (`server.go:116`, `registryserver/server.go:285`): on the
   daemon it only breaks `/auth` behind a proxy (it sets RemoteAddr with
   no port, so `SplitHostPort` fails and answers 403); it is not a bypass.
8. Web UI stored XSS through a registry URL: `escapeAttr` escapes only
   `'` inside `onclick="…"` (`layout.html:340-348,419`), so a URL
   containing `"` breaks out of the attribute. The source is the user's or
   the operator's config. Markdown (goldmark defaults) and the
   html/template-rendered manifest fields are escaped properly.
9. `daemon.ListenAndServe` reports any `net.OpError` (permission denied,
   a bad address) as "already running" (`server.go:150-155`).

---

## 4. Quality

### 4.1 Tests
Run offline:
`capped.sh env -i HOME=… PATH=… GOPROXY=off GOFLAGS=-mod=mod GOMEMLIMIT=2GiB go test ./...`
- **All pass**: 15 packages ok, 14 with no test files. Every module was
  already in the local cache, nothing was fetched, and `go.mod`/`go.sum`
  are untouched (`go.mod` was already modified in the working tree:
  goldmark made direct).
- `go vet` passes on every package except the Fyne one (not vetted, to
  avoid cgo/GL).

Coverage:
- Good: appinfo, config, packager (16 tests), registryserver (10),
  registry cache (ETag, file://, first-wins), archive (traversal by
  name), store, versions, shims (POSIX), server (auth, SSE, bootstrap,
  port in use).
- Missing:
  - handlers (install/uninstall/update/active flows, multi-version
    installs: the `Packages[0]` bug is untested);
  - client, CLI, TUI, Fyne, jobs, events;
  - web UI rendering (`webui_test.go` only checks that files are
    embedded and carries unused variables);
  - symlink-escape and size limits in archives;
  - Windows shims;
  - path validation of version/shim/launcher.

### 4.2 Bugs and risks (beyond section 3.6)
- `installer.go:82,90,157,167` with `appinfo.go:193-218`: every install
  uses `Packages[0]`'s URL and launcher (2.2). **The main functional bug.**
- `handlers/tools.go:117,174`: job ID `""` given to the installer, so the
  CLI never shows download progress.
- `cli/tools.go:31-36`: any warning reads as "no registries".
- `installer.go:189-192`: lexical "next" version after uninstall; three
  other places use a numeric compare.
- `installer.go:221-224,243`: cache reuse by "size > 0", no temp file.
- `registry.go:104-125`: network on every call, no TTL, mutex held
  during the fetch.
- `appinfo.go:103-116`: the index is decoded with
  `DisallowUnknownFields`, so a registry that adds one field breaks every
  old client, which has no forward compatibility.
- `bundle.go:96`: symlinks packed with empty targets.
- `store.go:92`: every state file forced to 0644 (tokens included).
- `jobs/runner.go`: no eviction, no cancel.
- `server.go:150-155`: misleading "already running".
- `main.go:152` (Fyne): blocking HTTP on the UI thread.
- `projects`: discovered projects bind to a non-existent `vscode` app.

### 4.3 Dead or duplicated code
- Dead: `verifySHA256`, `fetchSHA256`, `hashFile`, `isHex`
  (`installer.go:328-427`); `Hub.PublishWithTimeout`; `Index.FindByName`;
  `packager.DiscoverVersions` and `SelectVersion` (tests only);
  `tui.flash`; `AppView.UpdateToVer` (never set); the htmx assets;
  `var _ = http.MethodGet` (`cli.go:165`); `_ = os.Getenv`
  (`spawn_unix.go:22`); `archive` kind `"none"` (never produced).
- Duplicated: `semverGreater` ×2 (`packager/discover.go:136`,
  `registryserver/storage.go:673`); `archiveKindFromURL` ×2
  (`installer.go:124`, `screenshots.go:412`); `atomicWrite` ×2 plus
  `store.Save`; `file://` host handling ×4.

### 4.4 Half-done in the uncommitted work
- Schema move to Packages done, but the installer still assumes one spec
  for all versions, and verification was dropped without a replacement.
- `internal/sources` (GitHub releases, URL templates) deleted: no version
  discovery outside a registry any more. That is probably intended, now
  that the registry server exists.
- The registry server and packager publish metadata only. Uploading
  artifacts is left to the author, with no tooling.
- Readme not updated: it still has the paths, `--server`/`--client`, the
  tray, `atool`/`remove`, `agoratool-ui-tui`, `curl -k`, and screens from
  HEAD.
- Doc comments still say `tools/`, `packages/`, tar.gz,
  `agoratool-package.json`.
- `buildall.sh` builds the registry twice and never builds the GUI or TUI.
- `registry-data/` and `tests/` hold machine-specific `file://` paths and
  3.7 GB of binaries, with no `.gitignore`.

---

## 5. Rebuild map onto goframework

Shape (suite rules):
- `appkatalogd` is the daemon (app-as-service), the only one touching
  state.
- `appkatalog-gui` (desktop-ui), `appkatalog-tui` (terminal-ui) and
  `appkatalog-wui` (a separate web program) only draw what the daemon
  describes.
- `appkatalog` is a CLI client, and possibly a one-shot mode.
- `appkatalog-packager` and `appkatalog-registry` (a server, also
  app-as-service).
- Each UI in its own repository, or one repository; the owner decides
  (Q10). commander and office-calculator are the models to copy.

### 5.1 Third-party dependencies
| old | goframework | notes |
|---|---|---|
| go-chi/chi (router, RealIP, Recoverer) | **networking-http-server** (`NewMux`, groups over `http.ServeMux`, `Recover`, `ClientAddress` with trusted proxies only, `Hosts`/`Origins` against DNS rebinding, `Page` from `embed.FS` with ETags and the page-isolation headers, `Gzip`, `BodyLimit`, `Shed`, graceful stop, `/livez` `/readyz`) | fixes 3.6 items 1 and 7 by construction |
| spf13/cobra | **cliflags** (commands, subcommands, aliases, global flags, `--version`, completion) | all 4 non-GUI binaries |
| ulikunitz/xz | **codecs-compress-xz**; reading archives: **vfs-source-archive-tar** (gzip/bzip2/xz/zstd told from the bytes), **vfs-source-archive-zip**; writing: `tar.Create(..., tar.Compress(tar.Xz))` | the packager becomes `operations.Copy(disk → tar writer)` |
| yuin/goldmark | **codecs-text-markdown** (CommonMark/GFM, safe HTML by default) for the WUI; **desktop-ui-widgets/markdown** and **terminal-ui-widgets/markdown** for the GUI and TUI | the GUI and TUI never had descriptions; now they can |
| fyne (+ systray) | **desktop-ui**, **desktop-ui-widgets**, **desktop-ui-platform-all**, **desktop-ui-themes-breeze** (suite chrome: Breeze light, no menus, fits 1366x768); tray from desktop-ui's tray model (StatusNotifierItem / Shell_NotifyIcon / NSStatusItem via `platform.RegisterStatusItems`) | the tray only if the owner wants it (Q8); icons via graphics-svg and codecs-image-* |
| bubbletea / bubbles / lipgloss | **terminal-ui**, **terminal-ui-widgets** (lists, tables, markdown, key hints) | |
| html/template web UI + htmx (unused) | a separate **-wui** program: an embedded page (any build) over **app-client-typescript** (WebSocket to the daemon), served via networking-http-server's `Forward` and `Launch` sign-in, as office-calculator-wui does | the token never goes into HTML; Host/Origin checked |

### 5.2 Hand-rolled pieces
| old piece | goframework |
|---|---|
| daemon HTTP API + Bearer token + SSE hub + typed client | **app-as-service** + **app-spec** protocol (JSON-RPC 2.0 frames over the user's unix socket and ws://, `transport.TokenFile` 0600 in the runtime folder, `LocalSockets`, the newest-state channel for job/progress/catalogue updates); the client side **app-plugin/client** with `ensure` (+ `ensure/userservice`) to start the daemon; **app-client-typescript** for the WUI |
| pidfile, `daemon start/stop`, spawn_unix/windows | **app-as-service**, **system-service-all** (`install`/`uninstall` in the user's scope, as office-calculatord does), `ensure` (exit 3 on a second daemon) |
| paths (`~/.agoratool`, env overrides) | **vfs-source-disk `UserPlaces("appkatalog")`**: `~/.config/appkatalog` (config), `~/.data/appkatalog` (installed apps, cache, state, logs), runtime folder for the socket and token |
| config.json slim marshal + Normalize | **config-json** (or **config-jsonc**) via **config-spec**; branding and registries as Go structs |
| store.File (installed.json, projects.json) | **vfs-statefile** (Load moves a corrupt file aside; atomic, fsynced saves) |
| registry ETag cache | **networking-http-client**: `Revalidate(NewCache)`, `Conditional` validators kept on disk, `Get` with a size limit, retries/breaker per host, `AttemptTimeout`; add a TTL in the app |
| installer download | **networking-http-client** `Download` (to a file, resumes), then hash with stdlib `crypto/sha256` before extracting |
| archive extraction + safeJoin | **vfs-source-archive-tar/zip** + **vfs-operations** `Copy` into a **vfs-source-disk** FS rooted at `<data>/<name>/.staging-<version>`, `WithLinks(SkipLinks or CopyLinks)`, so the root confines it (`ErrEscapes`); size and entry limits to confirm (gap G4) |
| jobs runner | **flow** (structured concurrency, cancel), per-app serialisation in the app; progress modelled on **terminal-progress-spec** and shown in the CLI with **terminal-progress-line** |
| events hub | protocol notifications (app-spec) between processes; **events** for in-process fan-out in the daemon |
| fmt/log | **logging-*** via app-spec's `Context.Log` (logging-config) |
| `/api/run`, project open | **system-process-all** `Start` (own process tree, no zombie); better still, run from the **client**, not the daemon, so the app gets the user's session environment |
| `agoratool web` (xdg-open/open/rundll32) | **system-open** |
| registry server TLS | **networking-acme** (Let's Encrypt) + networking-http-server |
| registry tokens | store a SHA-256 of each token, 0600, constant-time compare (stdlib); **auth-password** is only for human passwords |
| signatures (missing) | stdlib `crypto/ed25519` is enough for a detached signature over the manifest and the artifact digests. If a standard envelope is wanted: **cryptography-jose** (JWS, EdDSA) or **cryptography-openpgp**. **networking-http-signatures** for signed publish requests |
| icons (brand logo) | **graphics-svg**, codecs-image-* (ico, png via stdlib) |
| version compare (×3 copies) | nothing in the framework (gap G1) |
| shims, pins, `current` | app-only (the boundary test fails: only a version manager needs them) |
| packager matrix (`go tool dist list`) | app-only. Restrict it to the suite's 6 OS × amd64/arm64 by default |

### 5.3 Gaps: candidate app-requests rows
Each row passes the boundary test only if another kind of app needs the
same shape. Framework style: small, opt-in, standard library only.
1. **G1: version ordering** (`xtend-strings` or a tiny `xtend-version`):
   `Compare(a, b string) int` for dotted numeric versions with semver
   pre-release rules and a calver-friendly lexical fallback, plus
   `Parse`. *Who else*: app-spec's own API-version check ("same major"),
   any self-updater, the suite's release tooling, plugin compatibility in
   commander. Likely passes.
2. **G2: the user's executables folder** in `vfs-source-disk` `Places`
   (a `Bin` or `Executables` field: `~/.local/bin` on Linux/BSD/macOS,
   a per-user folder on Windows), plus a helper that says whether it is
   on PATH. *Who else*: any app that installs a CLI shim for itself (an
   editor's `code`-style command, commander's tools, the suite's
   installers). Passes, but it is a small one; the alternative is to keep
   it in the app.
3. **G3: desktop launchers** (a new `system-launchers`, or in
   `system-open`/`system-service`): install and remove a freedesktop
   `.desktop` entry with icon (hicolor), a Windows Start-menu shortcut
   (`.lnk`), and a macOS `.app` wrapper or Launchpad entry, and refresh
   the menu caches. *Who else*: **every suite app** once the Linux
   distribution packages them; any self-installing app. Passes clearly.
   Without it a catalogue installs GUI apps nobody can find.
4. **G4: safe extraction limits** in `vfs-operations` and the archive
   sources: a cap on total bytes, entry count and the expansion ratio
   (decompression bombs), and an explicit "links must stay inside the
   target" mode if `WithLinks` does not already guarantee it. *Who
   else*: commander (archive browsing and extraction), mail attachments,
   any updater. Probably passes. Ask the framework first whether this is
   covered.
5. **G5: verifying signed release artifacts**: a minimal detached
   signature format (Ed25519, the minisign/signify shape: a key ID, the
   signature over a digest, a trusted comment), sign and verify with a
   key file. Could live as a small `cryptography-sign` module, or be
   documented as "use cryptography-jose JWS". *Who else*: every suite
   app's own self-update, goframework's release script, appkatalog's
   approval stamp. Passes. The shape needs the owner's call (Q3, Q4).
6. **G6: streaming hash during download** (`networking-http-client`
   `Download` option: a `hash.Hash` fed as bytes arrive, and an expected
   digest that fails the download). *Who else*: any updater, the media
   apps' downloads, podcast enclosures. Passes, but is small; without it
   the app hashes the file after download.
7. Not gaps (exist already): router/middleware, CLI flags, xz/tar/zip,
   markdown (WUI, GUI, TUI), tray, service install, daemon ensure,
   statefile, HTTP cache and resume, ACME, process start, open URL.

---

## 6. Open questions for the owner
1. **Scope**: what does appkatalog do on day one? Install, update, remove
   and switch versions of the suite's own apps for the Linux
   distribution, or a general cross-platform app market as agoratool
   aimed? That decides Windows/macOS work (dmg, .app, Start menu) now or
   later.
2. **Registry format compatibility**: keep schema 1 (App/Packages) as is,
   so `registry-data/` and the packager's output still load, or design
   schema 2 freely? Proposed for schema 2:
   - a `sha256` (and `size`) per artifact;
   - validated `version`, `shim` and `launcher` fields;
   - `https` only (with `file://` local registries allowed only locally);
   - forward-compatible decoding (no `DisallowUnknownFields` on the
     index);
   - optional per-version `min_os` and `changelog`.
3. **"Approved apps"**: what does approval mean? A curated registry
   (only the operator publishes), a signature by the catalogue's key over
   each manifest (the client refuses unsigned ones), or a review state
   per version (pending/approved/yanked) on the registry server? This is
   the biggest new design point the name brings in.
4. **Signatures and keys**: whose keys? The publisher's (vendor key,
   tied to `vendor.id`), the catalogue's (the approval), or both? How
   are keys distributed and rotated? Must the client refuse unsigned or
   unhashed artifacts outright?
5. **Artifact hosting**: stay metadata-only (the publisher hosts the
   binaries), or let the registry server host the artifacts too
   (upload in `publish`)? The latter makes "approved" enforceable and
   self-contained on appkatalog.net.
6. **Keep or drop**:
   - projects (VS Code discovery, open-in-tool): suggest drop;
   - per-folder pins (`.agoratool-version` and shell shims);
   - `run` through the daemon;
   - screenshots as tarballs (or plain image URLs);
   - the dir-mode `file://` registry;
   - the cache UI.
7. **Server/client (central distribution)**: the readme's
   `--server`/`--client`, where a central daemon pushes installs to many
   machines, was never built. Build it (the fleet case for companies), or
   drop it? If kept: which transport and auth (app-spec over ws:// with
   tokens or mTLS)?
8. **Tray**: does the GUI get a tray icon (update notices)? The suite's
   chrome rules have no tray guidance.
9. **White-label scope**: config on the user's machine (as now, easy to
   undo), or build-time branding (ldflags or an embedded brand file) for
   companies? Must binary names, the data folder, the socket and the pin
   file follow the brand, or stay `appkatalog*`?
10. **Binary names and repositories**: `appkatalogd`, `appkatalog`
    (CLI), `appkatalog-gui`, `appkatalog-tui`, `appkatalog-wui`,
    `appkatalog-packager`, `appkatalog-registry`? One repository or
    several (commander splits its UIs)?
11. **Default registry and domains**: `https://appkatalog.net/registry`
    (and `.com` for the site)? Who runs it, and is the registry server
    the one that runs there?
12. **Install location and privileges**: per-user only (as now:
    `~/.data/appkatalog/apps`, shims in `~/.local/bin`), or system-wide
    installs for a distribution (root, `/opt`, packages shared by all
    users)? That changes the daemon (user service or system service).
13. **Bootstrap installer**: drop `curl -k`. Should appkatalog ship
    through the distribution itself, or through a signed install script?
14. **Old data migration**: do existing agoratool users (if any) need
    `~/.agoratool` imported, or is it a clean start? (The repository has
    only 2 commits and test data, so a clean start looks safe.)
15. **The old repository**: archive it as is, or first move `tests/`
    (3.7 GB) and the stray binaries out so it can be committed?
