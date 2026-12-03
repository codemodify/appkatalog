#!/usr/bin/env python3
"""The live dry run of the release (the owner, 2026-11-29): App Katalog and
every suite app published to the owner's real server, then installed by a
first-time user on every system from the live URLs; what breaks is fixed,
the files replaced at the same version, and the run repeated until clean.

    python3 e2e/live/live.py build     [--cef DIR] [--no-app-build] [--native] [--ak-version V] [--app-version V]
                                       [--published] [--registry-keys DIR --publisher-keys DIR --directory-keys DIR [--proof-name-registry]]
                                       [--with-site]
    python3 e2e/live/live.py upload    --appkatalog-net-root PATH --codemodify-net-root PATH [--dry-run] [--yes] [--local]
    python3 e2e/live/live.py unpublish [--appkatalog-net-root PATH --codemodify-net-root PATH] [--dry-run] [--yes] [--local]
    python3 e2e/live/live.py check     [--systems desk,arch,fbsd,w11] [--methods package,script] [--apps a,b] [--local-https]

--out (default $LIVE_OUT, else out/live in this repository; a scratch
folder, never committed) holds: keys/ (THROWAWAY keys, 0600: the real ones
come for the final build; never printed; kept across builds, and with them
the proof file the owner publishes: only --new-keys makes new ones, the old
moved aside to keys.old-<time>), work/ (self-release.sh's staging,
the suite registry, the apps' builds), site/appkatalog.net/ and
site/codemodify.net/ (what each web root serves), manifest.json and
manifest.txt (every file: site, path, size, sha256), site-apps.json (the apps
and platforms published), published.json (the manifest last uploaded, with
its roots), build/ (logs), results/ and shots/ (check's, gate.py's).

build: from the tested workspace code (go.work, GOPROXY=off; the owner,
2026-11-29), or with --published from the published goframework (GOWORK=off,
the proxy on: every app's build-all.sh, build-native.py, self-release.sh
--published, the packager and the gate's helper), through gate.py's and
self-release.sh's own code paths.

The real keys (the release; the owner, 2026-12-01): --registry-keys
(codemodify.net's registry: root, index, approval), --publisher-keys
(codemodify.net's publisher.key, .pub, proof.json) and --directory-keys
(appkatalog.net's directory registry), make-real-keys.sh's folders, all
three together and only with --published. They are read in place, by path:
never copied, printed or logged, and no throwaway key is made or used (OUT
has no keys/; --new-keys is refused). The proof published is the publisher
folder's proof.json, byte for byte; it must name codemodify.net's registry
(spec 2.4: the directory checks it). Where it does not yet, the build stops
and says so; --proof-name-registry then names it in that file in place
(appkatalog-packager registry proof, as make-real-keys.sh says; nothing
else in the file changes; the file before kept as OUT/proof.before.json).
The scan for secret key text then covers the sites and every build log.

  - the suite apps: gate.py's build (each app's build-all.sh for the seven
    platforms; --no-app-build keeps their dist/ as built) and the gate's
    helper ftu-run;
  The layout (the owner, 2026-11-30): appkatalog.net hosts nothing, it is
  only the discovery index of the publishers; everything App Katalog ships
  is its publisher's, codemodify.net's.
    https://appkatalog.net/                       App Katalog's downloads (the owner,
                                                  2026-12-03): the OS packages (latest and
                                                  dated names), appkatalog.sh, appkatalog.ps1,
                                                  each with .sha256 and .ed25519 (index.html
                                                  stays the owner's)
    https://appkatalog.net/registry/              the directory registry alone:
                                                  its keyring, index, listing of
                                                  codemodify.net's registry; no app
    https://codemodify.net/appkatalog/registry/   codemodify.net's registry: App
                                                  Katalog (its self-update's) and
                                                  every suite app
    https://codemodify.net/.well-known/appkatalog.json   the one publisher proof
  - codemodify.net's registry made first, its proof file finished (naming
    the registry, listing the further place github.com/codemodify), and the
    copy for the repository codemodify/wellknown in
    OUT/github-codemodify-wellknown/appkatalog.json (the owner pushes it);
  - App Katalog: scripts/self-release.sh for every platform, --from that
    registry (App Katalog codemodify.net/appkatalog added to it, signed by
    the codemodify.net publisher key), --base-url the downloads,
    --directory-keys/--directory-url appkatalog.net's directory baked into
    appkatalogd and added by the scripts (CEF's libraries stripped);
    --self-release-flag passes further flags on;
  - every suite app at --app-version (default today's date yyyy.mm.dd, the gate's V1,
    set into every program's version by build-all.sh's VERSION) added to
    codemodify.net's registry, on the platforms its manifest lists and its
    dist/ holds;
  - appkatalog.net's directory registry made with no app, listing
    codemodify.net's (spec 2.4).
  Then: no file:// anywhere in the sites, no secret key's text in any file.

upload: rsync over SSH to the host alias appkatalog-live (~/.ssh/config, the
owner's; this tool never reads or prints the host behind it). Each site is
mirrored into its web root, deleting only inside what the dry run owns
(appkatalog.net: /registry/; codemodify.net: /appkatalog/,
/.well-known/appkatalog.json): anything else
in a root is never changed or deleted. The changes are listed first (rsync
--dry-run); --dry-run stops there; a terminal is asked before going on
(--yes does not ask). codemodify.net goes first (the directory names it),
each site's new files put in place together (--delay-updates), deletions
after. --local takes the roots as folders on this machine (the test).

--with-site (the owner, 2026-12-03: appkatalog.net is the store's site): the
store's pages are made from the two web roots just built (appkatalog-registry
site, internal/site: the directory and each registry it lists checked as App
Katalog does, codemodify.net's proof and its further place read from the
roots and the wellknown copy) and laid at appkatalog.net's root: index.html,
/publishers/, /apps/, /store/ (styles, script, pictures) and a folder per
publisher (/codemodify.net/). The manifest records them (store_paths), and
upload then owns them too; the first upload that replaces the owner's
index.html keeps its copy in OUT/owner-files/ first. Without it nothing
changes: index.html stays the owner's.

upload-site --site DIR (the owner, 2026-12-03: "go live"): only the store's
pages, appkatalog-registry site's folder, to appkatalog.net's root, nothing of
a release rebuilt or re-signed. Its top-level names (index.html, publishers,
apps, categories, store, a folder per publisher) are the only rsync filters;
a name the release owns (registry, appkatalog.sh, appkatalog.ps1,
appkatalog-*) is refused. The owner's index.html it replaces is kept first in
OUT/owner-files/; the dry run must list nothing outside those names; every
other file on both roots is hashed on the server (sha256sum over ssh) before
and after and must be unchanged; OUT/site-published.json records it.

unpublish: removes from the server exactly the files published.json lists
(the last upload's), then the folders that are left empty; nothing else.

check: gate.py run against the live URLs (--site-url
https://appkatalog.net/ --suite-url
https://codemodify.net/appkatalog/registry/): the VMs online, each install
from appkatalog.sh / appkatalog.ps1 or the OS package downloaded from
https://codemodify.net/appkatalog/; the Mac by gate.py's Mac path (--systems mac --methods
pkg reads sudo's password from stdin). --local-https runs the same against
this machine instead, before the upload works: the sites served by a local
HTTPS server with a throwaway CA (out/testca), the VM offline, the CA
trusted inside it, appkatalog.net and codemodify.net mapped to 127.0.0.1
there and its port 443 tunnelled to the server over the VM's SSH (gate.py's
FTU_SITE_HOOK runs `live.py tunnel`); the snapshot gate.py restores takes
all of it away again. Not for the Mac (the owner's machine).

Nothing here prints key material, host names, user names or addresses.
"""

import argparse
import hashlib
import http.server
import importlib.util
import json
import os
import re
import shlex
import shutil
import ssl
import subprocess
import sys
import threading
import time
import urllib.parse
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
sys.path.insert(0, str(HERE.parent / "ftu"))
import gate  # noqa: E402  (e2e/ftu/gate.py: its build, keys, packager and run)

HOST = "appkatalog-live"  # the SSH alias (the owner's ~/.ssh/config)
AK_SITE, SUITE_SITE = "appkatalog.net", "codemodify.net"
# the owner, 2026-11-30: appkatalog.net hosts nothing, it is only the discovery index of the
# publishers (its directory registry); everything App Katalog ships is its publisher's,
# codemodify.net's: the downloads beside codemodify.net's registry, App Katalog's app in it
DIRECTORY_URL = f"https://{AK_SITE}/registry/"
SITE_URL = f"https://{AK_SITE}/"  # App Katalog's downloads, the installers and the scripts (the owner, 2026-12-03)
SUITE_URL = f"https://{SUITE_SITE}/appkatalog/registry/"  # codemodify.net's registry: App Katalog and the suite
AK_VERSION = time.strftime("%Y.%m.%d")  # every version is the release's date (the owner, 2026-12-02)
APP_VERSION = gate.V1
# what the dry run owns in each web root: rsync filters, in order; only these are changed or deleted
OWNED = {
    # the directory and App Katalog's downloads at the root (the owner, 2026-12-03); nothing else
    # (index.html stays the owner's; no proof: appkatalog.net publishes nothing)
    AK_SITE: ["/registry/***", "/.well-known/", "/.well-known/appkatalog.json", "/appkatalog.sh", "/appkatalog.sh.*", "/appkatalog.ps1", "/appkatalog.ps1.*", "/appkatalog-*"],
    SUITE_SITE: ["/.well-known/", "/.well-known/appkatalog.json", "/appkatalog/***"],
}
ORDER = [SUITE_SITE, AK_SITE]  # the directory's target first
FILE_URL = re.compile(rb"file:///?[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+")
ALSO = "github.com/codemodify"  # the proof's further place (the repository codemodify/wellknown)
LOCAL_ONLY = shutil.ignore_patterns("registry.lock")  # the packager's lock: never served
# the content types (the handover's web server notes, and the local HTTPS test's server)
CONTENT_TYPES = {
    ".msi": "application/x-msi",
    ".pkg": "application/octet-stream",
    ".deb": "application/vnd.debian.binary-package",
    ".rpm": "application/x-rpm",
    ".zst": "application/zstd",
    ".xz": "application/x-xz",
    ".zip": "application/zip",
    ".sh": "text/plain; charset=utf-8",
    ".ps1": "text/plain; charset=utf-8",
    ".json": "application/json",
    ".sha256": "text/plain; charset=utf-8",
    ".ed25519": "text/plain; charset=utf-8",
    ".png": "image/png",
    ".svg": "image/svg+xml",
}


def say(text):
    print(f"live: {text}", flush=True)


def fail(text):
    print(f"live: error: {text}", file=sys.stderr, flush=True)
    sys.exit(1)


def sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def ask(question, yes):
    if yes or not sys.stdin.isatty():
        return yes
    return input(f"live: {question} [y/N] ").strip().lower() in ("y", "yes")


# ---- build ------------------------------------------------------------------

def build(out, args):
    report = []
    (out / "build").mkdir(parents=True, exist_ok=True)
    # the suite apps (gate.py's build: each app's build-all.sh) and the gate's helper
    real = real_keys(args)
    if args.published:
        gate.use_published()
        say("the published goframework (GOWORK=off, the proxy on): go.mod's versions, no go.work")
    if args.no_app_build:
        say("the apps' dist/ kept as built (--no-app-build); the gate's helper built")
        report += gate.build_tools(out, gate.RUN_PLATFORMS)
    else:
        gate.build(out, gate.PLATFORMS, args.native, args.app_version)
        report += (out / "build.txt").read_text().splitlines()
    # the packager from this tree, every build (gate.py keeps the one it made)
    (out / "tools/host/appkatalog-packager").unlink(missing_ok=True)
    packager = gate.packager_bin(out)
    keys = out / "keys"
    if real:
        # the owner's keys, read in place by path: nothing made, copied or printed
        suite_keys, publisher, dir_keys = real
        report.append("ok   the real keys (the given folders, read in place; no throwaway key made or used)")
    else:
        if args.new_keys and keys.exists():
            aside = out / f"keys.old-{time.strftime('%Y%m%d-%H%M%S')}"
            keys.rename(aside)
            say(f"--new-keys: the old throwaway keys moved aside to {aside.name}; new ones made")
        # codemodify.net: the one publisher (App Katalog's and the suite's) and its registry;
        # appkatalog.net: only its directory registry's keys, no publisher
        gate.make_keys(packager, keys / "suite", SUITE_SITE, "codemodify")
        gate.make_keys(packager, keys / "appkatalog", AK_SITE, "App Katalog")  # appkatalog.net publishes App Katalog
        suite_keys = keys / "suite"
        publisher = keys / "publisher"  # self-release.sh's --publisher-keys
        dir_keys = keys / "appkatalog"
    work = out / "work"
    work.mkdir(exist_ok=True)

    # codemodify.net: the suite's publisher, its registry (the suite's apps alone since 2026-12-03:
    # App Katalog and CEF are appkatalog.net's); its proof names the registry and lists the
    # further place github.com/codemodify
    suite_pre = work / "suite-pre"
    builds = work / "builds"
    for folder in (suite_pre, builds):
        shutil.rmtree(folder, ignore_errors=True)
    if args.apps_from:
        # the suite's apps as published (their files byte for byte): that registry, without what
        # was App Katalog's there before (codemodify.net/appkatalog, codemodify.net/cef)
        shutil.copytree(Path(args.apps_from), suite_pre / "registry", ignore=LOCAL_ONLY)
        for name in ("appkatalog", "cef"):
            path = suite_pre / "registry/apps" / SUITE_SITE / f"{name}.json"
            if path.exists():
                for version in json.loads(path.read_text()).get("versions", []):
                    gate.pk(packager, "registry", "remove", suite_pre / "registry", f"{SUITE_SITE}/{name}@{version['release']['version']}", "--force")
        report.append(f"ok   the suite's apps from {args.apps_from} (as published); codemodify.net/appkatalog and codemodify.net/cef taken out")
    else:
        gate.pk(packager, "registry", "init", suite_pre / "registry", SUITE_SITE, "--url", SUITE_URL, "--name", "codemodify", "--home", f"https://{SUITE_SITE}")
        gate.pk(packager, "registry", "keyring", suite_pre / "registry", "--root", suite_keys / "root.key", "--index",
                (suite_keys / "index.pub").read_text().strip(), "--approval", (suite_keys / "approval.pub").read_text().strip())
    proof = proof_step(out, work, packager, publisher, suite_pre / "registry", [ALSO], SUITE_SITE, real, args, report,
                       None if real else suite_keys)

    # every suite app at the version, each on the platforms it is built for
    registry = suite_pre / "registry"
    published = {}
    for app in gate.APPS if not args.apps_from else []:
        if not (gate.SUITE / app / "build-all.sh").exists():
            report.append(f"notrun {app}: no build-all.sh (parked)")
            continue
        listed = [p for p in gate.manifest(app)["platforms"] if p in gate.PLATFORMS]
        platforms = [p for p in listed if not gate.missing_files(app, p)]
        for p in listed:
            if p not in platforms:
                report.append(f"FAIL {app} {p}: its dist/ lacks {' '.join(gate.missing_files(app, p))}: left out")
        if not platforms:
            continue
        say(f"{app} {args.app_version}: {','.join(platforms)}")
        try:
            gate.pk(packager, "build", "--version", args.app_version, "--seq", 1, "--out", builds / app, "--platforms", ",".join(platforms), gate.SUITE / app)
            gate.pk(packager, "sign", "--key", publisher / "publisher.key", builds / app / args.app_version)
            gate.pk(packager, "registry", "add", registry, builds / app / args.app_version, "--proof", proof, "--host")
        except RuntimeError as error:
            report.append(f"FAIL {app}: {error}")
            continue
        for p in platforms:
            published.setdefault(p, []).append(app)
        report.append(f"ok   {app} {args.app_version}: {' '.join(platforms)}")
    if args.apps_from:  # the apps as published: their platforms from their manifests
        for app in gate.APPS:
            path = registry / "apps" / SUITE_SITE / f"{app}.json"
            if not path.exists():
                continue
            for version in json.loads(path.read_text())["versions"]:
                if version["release"]["version"] == args.app_version:
                    for platform in version["release"]["platforms"]:
                        published.setdefault(platform, []).append(app)
        published = {p: published[p] for p in gate.PLATFORMS if p in published}
    gate.pk(packager, "registry", "build", registry, "--index-key", suite_keys / "index.key")
    gate.pk(packager, "registry", "check", registry, "--root", (suite_keys / "root.pub").read_text().strip())
    # the apps it lists: each app's manifest <name>.json (the hash-named copies are earlier indexes', kept a while)
    others = sorted(p.relative_to(registry / "apps").as_posix() for p in (registry / "apps").glob("*/*.json")
                    if p.name.count(".") == 1 and (not p.relative_to(registry / "apps").as_posix().startswith(SUITE_SITE + "/")
                                                   or p.name.split(".")[0] in ("appkatalog", "cef")))
    if others:
        fail(f"codemodify.net's registry lists apps not the suite's: {' '.join(others)}")
    report.append(f"ok   codemodify.net's registry: the suite's apps alone ({len(set(a for l in published.values() for a in l))} apps)")

    # appkatalog.net: App Katalog's and CEF's publisher (the owner, 2026-12-03); its registry is the
    # directory (a listed registry's ID is its domain, and a directory cannot list its own ID):
    # App Katalog and its runtime in it, and its listing of codemodify.net's registry
    ak_pre = work / "ak-pre"
    shutil.rmtree(ak_pre, ignore_errors=True)
    gate.pk(packager, "registry", "init", ak_pre / "registry", AK_SITE, "--url", DIRECTORY_URL, "--name", "App Katalog", "--home", f"https://{AK_SITE}")
    gate.pk(packager, "registry", "keyring", ak_pre / "registry", "--root", dir_keys / "root.key", "--index",
            (dir_keys / "index.pub").read_text().strip(), "--approval", (dir_keys / "approval.pub").read_text().strip())
    ak_proof = proof_step(out, work, packager, dir_keys, ak_pre / "registry", args.ak_also, AK_SITE, real, args, report, None)

    # App Katalog: self-release.sh for every platform into appkatalog.net's registry (--from the
    # one just made), its downloads for https://appkatalog.net/, that registry baked into
    # appkatalogd and added by the scripts
    ak = work / "ak"
    shutil.rmtree(ak / args.ak_version, ignore_errors=True)
    command = ["sh", str(REPO / "scripts/self-release.sh"), "--version", args.ak_version, "--keys", str(dir_keys),
               "--publisher-keys", str(dir_keys), "--from", str(ak_pre), "--out", str(ak), "--base-url", SITE_URL,
               "--registry-url", DIRECTORY_URL, "--directory-keys", str(dir_keys), "--directory-url", DIRECTORY_URL,
               *(["--published"] if args.published else []), *args.self_release_flag]
    if args.cef:
        command += ["--cef", str(Path(args.cef).resolve())]
    say(f"self-release.sh {args.ak_version} for every platform{' (the fat GUI on linux/amd64)' if args.cef else ' (no --cef: the thin GUI on linux)'}")
    done = gate.run(command, timeout=14400, cwd=str(REPO))
    (out / "build/self-release.log").write_text(done.stdout + done.stderr)
    if done.returncode != 0:
        fail(f"self-release.sh failed (build/self-release.log): {(done.stdout + done.stderr).strip()[-400:]}")
    release = ak / args.ak_version
    if (release / "well-known/appkatalog.json").read_bytes() != ak_proof.read_bytes():
        fail("self-release.sh's proof file is not appkatalog.net's")
    report.append(f"ok   appkatalog {args.ak_version}: {len(list((release / 'downloads').iterdir()))} downloads, appkatalog.net/appkatalog and appkatalog.net/cef in appkatalog.net's registry")

    # the directory: appkatalog.net's registry, listing codemodify.net's (spec 2.4)
    directory = work / "directory"
    shutil.rmtree(directory, ignore_errors=True)
    shutil.copytree(release / "registry", directory, ignore=LOCAL_ONLY)
    gate.pk(packager, "registry", "directory-add", directory, SUITE_URL, "--proof", proof, "--from", f"file://{registry}/")
    gate.pk(packager, "registry", "build", directory, "--index-key", dir_keys / "index.key")
    gate.pk(packager, "registry", "check", directory, "--root", (dir_keys / "root.pub").read_text().strip())
    report.append("ok   appkatalog.net's registry: App Katalog and its CEF runtime, and the directory listing codemodify.net's")

    # the two web roots: appkatalog.net its registry (the directory), App Katalog's downloads at its
    # root, its proof; codemodify.net its registry (the suite), its proof
    site = out / "site"
    shutil.rmtree(site, ignore_errors=True)
    ak_root, suite_root = site / AK_SITE, site / SUITE_SITE
    shutil.copytree(directory, ak_root / "registry", ignore=LOCAL_ONLY)
    shutil.copytree(release / "downloads", ak_root, dirs_exist_ok=True)
    (ak_root / ".well-known").mkdir()
    shutil.copy(ak_proof, ak_root / ".well-known/appkatalog.json")
    shutil.copytree(registry, suite_root / "appkatalog" / "registry", ignore=LOCAL_ONLY)
    (suite_root / ".well-known").mkdir()
    shutil.copy(proof, suite_root / ".well-known/appkatalog.json")

    # the same proofs for their further places (the owner pushes them): codemodify.net's in the
    # repository codemodify/wellknown, appkatalog.net's in codemodify/appkatalog's wellknown/
    wellknown = out / "github-codemodify-wellknown"
    shutil.rmtree(wellknown, ignore_errors=True)
    wellknown.mkdir()
    shutil.copy(proof, wellknown / "appkatalog.json")
    report.append(f"ok   the proof for {ALSO} (the repository codemodify/wellknown): {wellknown}/appkatalog.json")
    ak_wellknown = out / "github-codemodify-appkatalog-wellknown"
    shutil.rmtree(ak_wellknown, ignore_errors=True)
    ak_wellknown.mkdir()
    shutil.copy(ak_proof, ak_wellknown / "appkatalog.json")
    report.append(f"ok   appkatalog.net's proof for its further places ({' '.join(args.ak_also) or 'none yet'}): {ak_wellknown}/appkatalog.json")
    store_paths = build_site(out, ak_root, suite_root, wellknown, dir_keys, report) if args.with_site else []

    # nothing local, nothing secret (the secret files' text and their secret part, in memory only)
    secrets = secret_texts([suite_keys, publisher, dir_keys] if real else [keys])
    places = [str(p).encode() for p in (out, REPO, Path.home())]
    if real:  # every log of the build too: none may echo a key
        logs = [p for p in (out / "build").rglob("*") if p.is_file()] + list((ak / args.ak_version).glob("*.log"))
        for f in logs:
            if any(s in f.read_bytes() for s in secrets):
                fail(f"{f.relative_to(out)} holds a secret key's text")
        report.append(f"ok   no secret key's text in the {len(logs)} build logs")
    for f in sorted(p for p in site.rglob("*") if p.is_file()):
        if f.stat().st_size > 8 << 20:
            continue
        data = f.read_bytes()
        if FILE_URL.search(data):  # a staged folder's URL (the scripts' own file:// support is no URL)
            fail(f"{f.relative_to(site)} names a file:// URL")
        if any(p in data for p in places):
            fail(f"{f.relative_to(site)} names a folder of this machine")
        if any(s in data for s in secrets):
            fail(f"{f.relative_to(site)} holds a secret key's text")
    for name, wants in (("appkatalog.sh", [f"BASE_DEFAULT='{SITE_URL}'", f"REGISTRY_DEFAULT='{DIRECTORY_URL}'"]),
                        ("appkatalog.ps1", [f"$BaseDefault = '{SITE_URL}'", f"$RegistryDefault = '{DIRECTORY_URL}'"])):
        for want in wants:
            if want not in (ak_root / name).read_text():
                fail(f"{name} does not have {want}")
    report.append(f"ok   no file:// URL and no secret key in the sites; the scripts download from {SITE_URL} and add {DIRECTORY_URL}")

    # the shared CEF runtime (codemodify.net/cef) where the build carries one: the gate's CEF steps then
    cef = (directory / "apps" / AK_SITE / "cef.json").exists()
    (out / "site-apps.json").write_text(json.dumps({"version": args.app_version, "ak_version": args.ak_version,
                                                     "platforms": published, "cef": cef,
                                                     "suite_root": (suite_keys / "root.pub").read_text().strip()}, indent=2) + "\n")
    manifest = write_manifest(out, args, store_paths)
    (out / "live-build.txt").write_text("\n".join(report) + "\n")
    print("\n".join(report))
    for name in ORDER[::-1]:
        files = [f for f in manifest["files"] if f["site"] == name]
        say(f"site/{name}/: {len(files)} files, {sum(f['size'] for f in files) / 1e6:.1f} MB")
    say(f"manifest: {out / 'manifest.json'} and manifest.txt")


KEY_FILES = {"registry": ("root.key", "root.pub", "index.key", "index.pub", "approval.pub"),
             "publisher": ("publisher.key", "publisher.pub", "proof.json"),
             "directory": ("root.pub", "index.key", "index.pub", "root.key", "publisher.key", "publisher.pub", "proof.json")}


def proof_step(out, work, packager, folder, registry_folder, also, site, real, args, report, throwaway_source):
    """A publisher's proof file, naming its registry (registry proof) and listing
    its further places (key proof --also): the folder's proof.json byte for byte
    where it does already; else named in it in place with --proof-name-registry
    (the file before kept in OUT/proof.before-<site>.json), or, with throwaway
    keys, made once from throwaway_source's and kept. Its path."""
    fresh = work / f"proof-fresh-{site}"
    shutil.rmtree(fresh, ignore_errors=True)
    fresh.mkdir(mode=0o700)
    source = throwaway_source if throwaway_source and not (folder / "proof.json").exists() else folder
    shutil.copy2(source / "proof.json", fresh / "proof.json")
    if also:
        gate.pk(packager, "key", "proof", fresh / "proof.json", *[a for place in also for a in ("--also", place)])
    gate.pk(packager, "registry", "proof", registry_folder, "--proof", fresh / "proof.json")
    kept = folder / "proof.json"
    made = fresh.joinpath("proof.json").read_bytes()
    if kept.exists() and kept.read_bytes() == made:
        report.append(f"ok   {site}'s proof file: the folder's proof.json, byte for byte (it names its registry)")
    elif real and not args.proof_name_registry:
        fail(f"{site}'s proof.json does not name its registry and further places ({' '.join(also) or 'none'}) as this build "
             "would: give --proof-name-registry to write them in it in place")
    elif real:
        shutil.copyfile(kept, out / f"proof.before-{site}.json")
        kept.write_bytes(made)  # in place: the file's mode (0600) kept
        report.append(f"ok   {site}'s proof file: its registry and further places named in the folder's proof.json, in place "
                      f"(the file before: proof.before-{site}.json); publish this one at every place")
    elif not kept.exists() or b'"registries"' not in kept.read_bytes():  # throwaway keys: made once
        folder.mkdir(mode=0o700, exist_ok=True)
        for name in ("publisher.key", "publisher.pub"):
            if not (folder / name).exists():
                shutil.copy2(throwaway_source / name, folder / name)
        kept.write_bytes(made)
        report.append(f"ok   {site}'s proof file made (kept from now on; --new-keys makes another)")
    else:
        fail(f"{site}'s proof file this build would make differs from the kept one: the registry's URL or root changed? --new-keys")
    shutil.rmtree(fresh)
    return kept


def real_keys(args):
    """The owner's key folders (--registry-keys, --publisher-keys,
    --directory-keys), checked by name only (nothing read here): None
    without them (the throwaway keys)."""
    given = [args.registry_keys, args.publisher_keys, args.directory_keys]
    if not any(given):
        return None
    if not all(given):
        fail("the real keys: give --registry-keys, --publisher-keys and --directory-keys together")
    if not args.published:
        fail("the real keys build a release: give --published (the published goframework, never the workspace)")
    if args.new_keys:
        fail("--new-keys makes throwaway keys: not with the real ones")
    folders = []
    for kind, folder in zip(("registry", "publisher", "directory"), given):
        folder = Path(folder).expanduser().resolve()
        for name in KEY_FILES[kind]:
            if not (folder / name).is_file():
                fail(f"--{kind}-keys: no {name} in the folder")
            if name.endswith(".key") and (folder / name).stat().st_mode & 0o077:
                fail(f"--{kind}-keys: {name} is readable by others (it must be 0600)")
        folders.append(folder)
    if (out_keys := Path(args.out).resolve() / "keys").exists():
        fail(f"{out_keys} is there: a real-key build uses a new OUT with no throwaway keys")
    return folders


def secret_texts(folders):
    """Each secret key file's text and its secret part (in memory, never shown)."""
    found = []
    for folder in folders:
        for f in Path(folder).rglob("*.key"):
            text = f.read_bytes().strip()
            found.append(text)
            found += [line.split(None, 1)[1].strip() for line in text.splitlines() if line.startswith(b"ed25519 ")]
    return [s for s in found if len(s) >= 16]


def registry_keys(packager, folder):
    """A registry's throwaway keys only (root, index, approval: appkatalog.net
    publishes nothing); the secret files 0600, nothing printed."""
    if (folder / "root.key").exists():
        return
    folder.mkdir(parents=True, exist_ok=True)
    os.chmod(folder, 0o700)
    for each in ("root", "index", "approval"):
        made = gate.pk(packager, "key", "new", "--out", f"{each}.key", cwd=folder)
        (folder / f"{each}.pub").write_text(made.splitlines()[0] + "\n")


def build_site(out, ak_root, suite_root, wellknown, dir_keys, report):
    """The store's pages (--with-site) from the web roots as built, laid at
    appkatalog.net's root beside the directory and the downloads (no file
    of theirs replaced); their top-level paths, as rsync filters."""
    tool = out / "tools" / "host" / "appkatalog-registry"
    tool.parent.mkdir(parents=True, exist_ok=True)
    done = gate.run([str(gate.CAPPED), *gate.go_env(), "go", "build", "-o", str(tool), "./registry"], cwd=str(REPO), timeout=1800)
    if done.returncode != 0:
        fail(f"appkatalog-registry: {done.stderr[-400:]}")
    pages = out / "work" / "store-site"
    shutil.rmtree(pages, ignore_errors=True)
    froms = {f"https://{AK_SITE}/": ak_root, f"https://{SUITE_SITE}/": suite_root,
             "https://raw.githubusercontent.com/codemodify/wellknown/HEAD/": wellknown}  # ALSO's proof, as the owner pushes it
    done = gate.run([str(tool), "site", str(pages), "--directory", DIRECTORY_URL, "--key", (dir_keys / "root.pub").read_text().strip(),
                     "--downloads", SITE_URL, "--from", ",".join(f"{k}={v}" for k, v in froms.items())], timeout=1800)
    if done.returncode != 0:
        fail(f"appkatalog-registry site: {(done.stdout + done.stderr).strip()[-600:]}")
    for f in pages.rglob("*"):
        if f.is_file() and (ak_root / f.relative_to(pages)).exists():
            fail(f"the store's pages would replace appkatalog.net's {f.relative_to(pages)}")
    shutil.copytree(pages, ak_root, dirs_exist_ok=True)
    paths = [f"/{p.name}" if p.is_file() else f"/{p.name}/***" for p in sorted(pages.iterdir())]
    warnings = [line for line in done.stderr.splitlines() if line.startswith("warning:")]
    report.append(f"ok   the store's pages: {done.stdout.splitlines()[0].split(': ', 1)[-1]} at {' '.join(paths)}"
                  + (f"; {len(warnings)} warnings (live-build.txt)" if warnings else ""))
    report.extend(f"note site {line}" for line in warnings)
    return paths


def write_manifest(out, args, store_paths=()):
    files = []
    for name in ORDER[::-1]:
        root = out / "site" / name
        for f in sorted(p for p in root.rglob("*") if p.is_file()):
            files.append({"site": name, "path": f.relative_to(root).as_posix(), "size": f.stat().st_size, "sha256": sha256(f)})
    manifest = {"made": time.strftime("%Y-%m-%dT%H:%M:%S%z"), "ak_version": args.ak_version, "app_version": args.app_version,
                "urls": {"directory": DIRECTORY_URL, "downloads": SITE_URL, "registry": SUITE_URL}, "files": files,
                "store_paths": list(store_paths)}
    (out / "manifest.json").write_text(json.dumps(manifest, indent=1) + "\n")
    (out / "manifest.txt").write_text("".join(f"{f['sha256']}  {f['size']:>11}  {f['site']}/{f['path']}\n" for f in files))
    return manifest


# ---- upload, unpublish --------------------------------------------------------

ROOT_RULE = re.compile(r"^/[A-Za-z0-9._@+/-]*[A-Za-z0-9._@+-]$")


def roots_of(args, recorded=None):
    roots = {AK_SITE: args.appkatalog_net_root, SUITE_SITE: args.codemodify_net_root}
    for name in roots:
        roots[name] = roots[name] or (recorded or {}).get(name)
        root = roots[name]
        if not root:
            fail(f"give --{name.replace('.', '-')}-root, the web root of {name}")
        root = str(Path(root).resolve()) if args.local else root
        if not ROOT_RULE.match(root) or ".." in root.split("/") or root.rstrip("/") in ("", "/"):
            fail(f"{name}'s root {root!r}: an absolute path, not /, with no .. (letters, digits, ._@+-/)")
        roots[name] = root.rstrip("/")
    if roots[AK_SITE] == roots[SUITE_SITE]:
        fail("the two sites have one root: give each its own")
    return roots


def ssh_command(host):
    # -q: ssh's own messages (which would name the host behind the alias) not printed
    return ["ssh", "-q", "-o", "BatchMode=yes", host]


def rsync(src, dest, name, host, extra, owned=()):
    filters = [f"--include={p}" for p in [*OWNED[name], *owned]] + ["--exclude=*"]
    command = ["rsync", "-rlt", "--omit-dir-times", "--delete", "--delete-delay", "--delay-updates", "--chmod=D755,F644", "--itemize-changes",
               *filters, *extra, f"{src}/", f"{dest}/"]
    if host:
        command[1:1] = ["-e", " ".join(ssh_command(host)[:-1])]
    done = subprocess.run(command, capture_output=True, text=True, errors="replace")
    errors = [line for line in done.stderr.splitlines() if line.startswith("rsync") and "ssh" not in line]
    if host and done.returncode == 255:
        errors.insert(0, f"no SSH connection to {host} (is the alias in ~/.ssh/config, its key loaded?):")
    return done.returncode, [line for line in done.stdout.splitlines() if line.strip()], errors


def upload(out, args):
    manifest = json.loads((out / "manifest.json").read_text())
    roots = roots_of(args)
    host = "" if args.local else args.host
    say("checking site/ against manifest.json")
    for f in manifest["files"]:
        path = out / "site" / f["site"] / f["path"]
        if not path.is_file() or path.stat().st_size != f["size"] or sha256(path) != f["sha256"]:
            fail(f"{f['site']}/{f['path']} is not the manifest's: build again")
    listed = {(f["site"], f["path"]) for f in manifest["files"]}
    for name in ORDER:
        local = {p.relative_to(out / "site" / name).as_posix() for p in (out / "site" / name).rglob("*") if p.is_file()}
        if local != {p for s, p in listed if s == name}:
            fail(f"site/{name}/ holds files the manifest does not list: build again")
    changes = {}
    owned = {AK_SITE: manifest.get("store_paths", [])}  # the store's pages, built --with-site
    for name in ORDER:
        dest = f"{host}:{roots[name]}" if host else roots[name]
        if "/index.html" in owned.get(name, []):
            # the owner's index.html, replaced by the store's: its copy kept first, once
            local = out / "owner-files" / name / "index.html"
            if not local.exists():
                local.parent.mkdir(parents=True, exist_ok=True)
                command = ["rsync", "-t", f"{dest}/index.html", str(local)]
                if host:
                    command[1:1] = ["-e", " ".join(ssh_command(host)[:-1])]
                kept = subprocess.run(command, capture_output=True, text=True).returncode == 0
                say(f"{name}/index.html: the copy before " + (f"kept in owner-files/{name}/index.html" if kept else "not fetched (none there?)"))
        code, lines, errors = rsync(out / "site" / name, dest, name, host, ["--dry-run"], owned.get(name, []))
        if code != 0:
            fail(f"rsync --dry-run to {name}'s root (exit {code}): {' '.join(errors)[-400:] or 'no message (ssh?)'}")
        changes[name] = lines
        sends = [line for line in lines if line[:2] in ("<f", ">f")]
        deletes = [line for line in lines if line.startswith("*deleting")]
        say(f"{name} ({'' if not host else host + ':'}{roots[name]}): {len(sends)} files to send, {len(deletes)} to delete")
        for line in lines:
            print(f"  {name}: {line}")
    if args.dry_run:
        say("--dry-run: nothing changed")
        return
    if not any(changes.values()):
        say("the server has every file already: nothing to send")
    elif not ask("send these changes?", args.yes):
        say("not sent")
        return
    for name in ORDER:
        dest = f"{host}:{roots[name]}" if host else roots[name]
        code, lines, errors = rsync(out / "site" / name, dest, name, host, [], owned.get(name, []))
        if code != 0:
            fail(f"rsync to {name}'s root (exit {code}): {' '.join(errors)[-400:] or 'no message (ssh?)'}")
        say(f"{name}: sent ({len(lines)} changes)")
    published = dict(manifest, uploaded=time.strftime("%Y-%m-%dT%H:%M:%S%z"), host=host or "(local)", roots=roots)
    (out / "published.json").write_text(json.dumps(published, indent=1) + "\n")
    say(f"published; published.json records it (unpublish removes exactly its {len(manifest['files'])} files)")


SITE_KEEP = re.compile(r"^(registry|appkatalog\.sh.*|appkatalog\.ps1.*|appkatalog-.*)$")


def remote(host, command, timeout=1800):
    """A command in a POSIX shell on the host (or here, without a host)."""
    full = ssh_command(host) + [command] if host else ["sh", "-c", command]
    return subprocess.run(full, capture_output=True, text=True, errors="replace", timeout=timeout)


def root_hashes(host, root, skip):
    """Every file under root but those under the top-level names skip: path -> sha256 (on the host)."""
    done = remote(host, f"cd {shlex.quote(root)} && find . -type f -print0 | xargs -0 -r sha256sum")
    if done.returncode != 0:
        fail(f"hashing {root} on the server (exit {done.returncode}): {done.stderr.strip()[-300:]}")
    hashes = {}
    for line in done.stdout.splitlines():
        digest, _, path = line.partition("  ")
        path = path.removeprefix("./")
        if path.split("/", 1)[0] not in skip:
            hashes[path] = digest
    return hashes


def upload_site(out, args):
    if not args.site:
        fail("upload-site: give --site, the folder appkatalog-registry site wrote")
    site = Path(args.site).resolve()
    if not (site / "store" / "site.txt").is_file():
        fail(f"{site}: no store/site.txt: not a folder appkatalog-registry site wrote")
    tops = sorted(p.name for p in site.iterdir())
    for name in tops:
        if SITE_KEEP.match(name) or name.startswith("."):
            fail(f"{site}/{name}: a name the release owns on {AK_SITE}: refused")
    filters = [f"--include=/{n}" if (site / n).is_file() else f"--include=/{n}/***" for n in tops] + ["--exclude=*"]
    roots = roots_of(args)
    host = "" if args.local else args.host
    root = roots[AK_SITE]
    dest = f"{host}:{root}" if host else root

    # the owner's index.html, kept before it is replaced
    kept = out / "owner-files" / AK_SITE / "index.html"
    if "index.html" in tops and not kept.exists():
        kept.parent.mkdir(parents=True, exist_ok=True)
        command = ["rsync", "-t", f"{dest}/index.html", str(kept)]
        if host:
            command[1:1] = ["-e", " ".join(ssh_command(host)[:-1])]
        fetched = subprocess.run(command, capture_output=True, text=True)
        say(f"{AK_SITE}/index.html: the owner's copy " + (f"kept in {kept}" if fetched.returncode == 0 else "not fetched (none there?)"))

    say("hashing both roots on the server (all but the store's names)")
    before = {name: root_hashes(host, roots[name], tops if name == AK_SITE else []) for name in ORDER}
    rsync_base = ["rsync", "-rlt", "--omit-dir-times", "--delete", "--delete-delay", "--delay-updates", "--chmod=D755,F644", "--itemize-changes", *filters]
    if host:
        rsync_base[1:1] = ["-e", " ".join(ssh_command(host)[:-1])]

    def send(extra):
        done = subprocess.run(rsync_base + extra + [f"{site}/", f"{dest}/"], capture_output=True, text=True, errors="replace")
        if done.returncode != 0:
            fail(f"rsync to {AK_SITE}'s root (exit {done.returncode}): {done.stderr.strip()[-400:]}")
        return [line for line in done.stdout.splitlines() if line.strip()]

    lines = send(["--dry-run"])
    outside = []
    for line in lines:
        path = line.split(None, 1)[1] if len(line.split(None, 1)) > 1 else line  # rsync pads "*deleting" with spaces
        if path in ("./", ".") or path.split("/", 1)[0] in tops:
            continue
        outside.append(line)
    sends = [l for l in lines if l[:2] in ("<f", ">f")]
    deletes = [l for l in lines if l.startswith("*deleting")]
    say(f"{AK_SITE}: {len(sends)} files to send, {len(deletes)} to delete, all under {' '.join(tops)}")
    for line in lines:
        print(f"  {AK_SITE}: {line}")
    if outside:
        fail("the dry run lists changes outside the store's names: " + "; ".join(outside[:5]))
    if args.dry_run:
        say("--dry-run: nothing changed")
        return
    if not ask(f"send the store's pages to {AK_SITE}?", args.yes):
        say("not sent")
        return
    lines = send([])
    after = {name: root_hashes(host, roots[name], tops if name == AK_SITE else []) for name in ORDER}
    for name in ORDER:
        if before[name] != after[name]:
            changed = sorted(set(before[name].items()) ^ set(after[name].items()))
            fail(f"{name}: files outside the store's changed: {changed[:5]}")
    say(f"sent ({len(lines)} changes); every other file on {' and '.join(ORDER)} unchanged ({sum(len(h) for h in after.values())} files, by sha256)")
    files = [{"path": p.relative_to(site).as_posix(), "size": p.stat().st_size, "sha256": sha256(p)} for p in sorted(site.rglob("*")) if p.is_file()]
    (out / "site-published.json").write_text(json.dumps({"uploaded": time.strftime("%Y-%m-%dT%H:%M:%S%z"), "host": host or "(local)",
                                                          "root": root, "paths": tops, "owner_index": str(kept), "files": files}, indent=1) + "\n")
    say(f"published; {out / 'site-published.json'} records it")


def unpublish(out, args):
    path = Path(args.manifest) if args.manifest else out / "published.json"
    if not path.exists():
        fail(f"{path}: nothing published by this tool (or give --manifest)")
    published = json.loads(path.read_text())
    if args.local != (published.get("host") == "(local)"):
        fail("published.json's upload was " + ("local: give --local" if not args.local else "to the server: no --local"))
    roots = roots_of(args, published.get("roots"))
    host = "" if args.local else args.host
    script = ["set -u", "n=0 d=0"]
    for name in ORDER:
        files = sorted(f["path"] for f in published["files"] if f["site"] == name)
        say(f"{name} ({'' if not host else host + ':'}{roots[name]}): {len(files)} files to remove")
        for f in files:
            print(f"  {name}: remove {f}")
            target = shlex.quote(f"{roots[name]}/{f}")
            script.append(f"if [ -f {target} ] || [ -L {target} ]; then rm -f -- {target} && n=$((n + 1)); fi")
        folders = sorted({str(Path(f).parent) for f in files} - {"."}, key=lambda d: -d.count("/"))
        expanded = []
        for folder in folders:  # every folder up to the root, deepest first
            while folder not in (".", "") and folder not in expanded:
                expanded.append(folder)
                folder = str(Path(folder).parent)
        for folder in sorted(expanded, key=lambda d: -d.count("/")):
            target = shlex.quote(f"{roots[name]}/{folder}")
            script.append(f"rmdir -- {target} 2>/dev/null && d=$((d + 1))")
    script.append('echo "removed $n files, $d empty folders"')
    if args.dry_run:
        say("--dry-run: nothing removed")
        return
    if not ask("remove these files?", args.yes):
        say("not removed")
        return
    command = ssh_command(host) + ["sh -s"] if host else ["sh", "-s"]
    done = subprocess.run(command, input="\n".join(script) + "\n", capture_output=True, text=True, errors="replace")
    if done.returncode != 0:
        fail(f"the removal failed (exit {done.returncode}){': ' + done.stderr.strip()[-300:] if not host else ''}")
    say(done.stdout.strip())
    path.rename(path.with_suffix(".removed.json"))


# ---- check --------------------------------------------------------------------

def check(out, args):
    if not (out / "site-apps.json").exists():
        fail("no build here: run build first")
    command = [sys.executable, str(HERE.parent / "ftu/gate.py"), "run", "--out", str(out), "--site-url", SITE_URL,
               "--suite-url", SUITE_URL, "--systems", args.systems, "--methods", args.methods]
    if args.apps:
        command += ["--apps", args.apps]
    env = dict(os.environ)
    server = None
    if args.local_https:
        if "mac" in args.systems.split(","):
            fail("--local-https: not on the Mac (the owner's machine); run the Mac against the live site")
        ca = test_ca(out)
        server = serve(out, ca)
        port = server.server_address[1]
        env["FTU_SITE_HOOK"] = f"{shlex.quote(sys.executable)} {shlex.quote(str(Path(__file__).resolve()))} tunnel --out {shlex.quote(str(out))} --port {port}"
        say("the sites served by this machine (127.0.0.1, a throwaway CA), tunnelled into each VM as appkatalog.net:443 and codemodify.net:443")
    try:
        done = subprocess.run(command, env=env)  # stdin passed on: the Mac's sudo password (gate.py)
    finally:
        if server:
            server.shutdown()
    sys.exit(done.returncode)


def test_ca(out):
    """A throwaway CA and the two sites' certificate (out/testca, never shipped)."""
    folder = out / "testca"
    if (folder / "cert.pem").exists():
        return folder
    folder.mkdir(parents=True, exist_ok=True)
    os.chmod(folder, 0o700)
    names = ",".join(f"DNS:{n}" for n in (AK_SITE, SUITE_SITE))
    steps = [
        ["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-days", "30",
         "-subj", "/CN=appkatalog live dry run test CA", "-keyout", "ca.key", "-out", "ca.pem",
         "-addext", "basicConstraints=critical,CA:TRUE", "-addext", "keyUsage=critical,keyCertSign,cRLSign"],
        ["openssl", "req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-subj", f"/CN={AK_SITE}",
         "-keyout", "key.pem", "-out", "cert.csr"],
        ["openssl", "x509", "-req", "-in", "cert.csr", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial", "-days", "30",
         "-out", "cert.pem", "-extfile", "ext.cnf"],
    ]
    (folder / "ext.cnf").write_text(f"subjectAltName={names}\nextendedKeyUsage=serverAuth\nkeyUsage=critical,digitalSignature\n"
                                    "basicConstraints=critical,CA:FALSE\n")
    for step in steps:
        done = subprocess.run(step, cwd=folder, capture_output=True, text=True)
        if done.returncode != 0:
            fail(f"openssl {step[1]}: {done.stderr.strip()[-300:]}")
    for f in folder.iterdir():
        os.chmod(f, 0o600)
    return folder


class SiteHandler(http.server.SimpleHTTPRequestHandler):
    """The two sites by their Host, files only (no folder listings), the
    handover's content types."""
    sites = {}
    log = None

    def translate_path(self, path):
        root = self.sites.get(self.headers.get("Host", "").split(":")[0].lower())
        if root is None:
            return "/nonexistent/no-such-site"
        parts = [p for p in urllib.parse.unquote(urllib.parse.urlsplit(path).path).split("/") if p not in ("", ".", "..")]
        return str(root.joinpath(*parts))

    def list_directory(self, path):
        self.send_error(404)
        return None

    def guess_type(self, path):
        return CONTENT_TYPES.get(Path(path).suffix.lower(), "application/octet-stream")

    def log_message(self, format, *args):
        if self.log:
            host = self.headers.get("Host", "") if getattr(self, "headers", None) else ""
            self.log.write(f"{time.strftime('%H:%M:%S')} {host} {format % args}\n")
            self.log.flush()


def serve(out, ca, port=0):
    SiteHandler.sites = {name: out / "site" / name for name in (AK_SITE, SUITE_SITE)}
    SiteHandler.log = open(out / "build" / "https-server.log", "a")
    server = http.server.ThreadingHTTPServer(("127.0.0.1", port), SiteHandler)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(ca / "cert.pem", ca / "key.pem")
    server.socket = context.wrap_socket(server.socket, server_side=True)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server


def load_vm():
    loader = importlib.util.spec_from_file_location("gfvm", gate.VMPY)
    module = importlib.util.module_from_spec(loader)
    loader.loader.exec_module(module)
    return module


TRUST_UNIX = """set -e
C=/var/tmp/ak-live-ca.pem
if command -v update-ca-certificates >/dev/null 2>&1 && [ -d /usr/local/share/ca-certificates ]; then
	cp $C /usr/local/share/ca-certificates/ak-live-test.crt && update-ca-certificates >/dev/null 2>&1
elif command -v update-ca-trust >/dev/null 2>&1; then
	d=/etc/ca-certificates/trust-source/anchors; [ -d $d ] || d=/etc/pki/ca-trust/source/anchors
	cp $C $d/ak-live-test.crt && update-ca-trust
elif [ "$(uname)" = FreeBSD ]; then
	# curl reads the hashed folder /etc/ssl/certs only; Go and fetch the bundle cert.pem
	h=$(openssl x509 -hash -noout -in $C) && cp $C /etc/ssl/certs/$h.0
	for f in /etc/ssl/cert.pem /usr/local/etc/ssl/cert.pem; do [ ! -e $f ] || cat $C >>"$(realpath $f)"; done
fi
printf '127.0.0.1 %s %s\\n' appkatalog.net codemodify.net >>/etc/hosts
"""
PROBE_UNIX = ("u=https://appkatalog.net/registry/index.json; v=https://appkatalog.net/appkatalog.sh; "
              "if command -v curl >/dev/null 2>&1; then curl -fsS -o /dev/null $u && curl -fsS -o /dev/null $v; "
              "else fetch -q -o /dev/null $u && fetch -q -o /dev/null $v; fi")
TRUST_WINDOWS = ("Import-Certificate -FilePath C:\\ak-live-ca.cer -CertStoreLocation Cert:\\LocalMachine\\Root | Out-Null; "
                 "Add-Content -Path C:\\Windows\\System32\\drivers\\etc\\hosts -Value \"`r`n127.0.0.1 appkatalog.net`r`n127.0.0.1 codemodify.net\"; "
                 "ipconfig /flushdns | Out-Null; 'trusted'")
PROBE_WINDOWS = ("$ProgressPreference = 'SilentlyContinue'; foreach ($u in 'https://appkatalog.net/registry/index.json', "
                 "'https://codemodify.net/.well-known/appkatalog.json') { Invoke-WebRequest -UseBasicParsing -Uri $u | Out-Null }; 'probed'")


def tunnel(out, port, system):
    """FTU_SITE_HOOK's command: the VM trusts the test CA and finds both sites
    at 127.0.0.1, whose port 443 goes to this machine's server over SSH; ready
    once a fetch from both sites works inside the VM; then held."""
    gfvm = load_vm()
    state = gfvm.load(system)
    windows = not gate.SYSTEMS[system]["unix"]
    ca = out / "testca" / "ca.pem"
    pushed = gate.vm("push", system, str(ca), "C:/ak-live-ca.cer" if windows else "/var/tmp/ak-live-ca.pem", timeout=300)
    if pushed.returncode != 0:
        fail(f"pushing the test CA: {pushed.stderr.strip()[-200:]}")
    done = gate.powershell(system, TRUST_WINDOWS) if windows else gate.vm_sh(system, "sh -c " + shlex.quote(TRUST_UNIX), timeout=300)
    if done.returncode != 0:
        fail(f"trusting the test CA in {system}: {(done.stdout + done.stderr).strip()[-300:]}")
    ssh = subprocess.Popen(["ssh", *gfvm.ssh_args(system, state), "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30",
                            "-N", "-R", f"127.0.0.1:443:127.0.0.1:{port}", "-p", str(state["port"]), f"{state['user']}@127.0.0.1"],
                           stdin=subprocess.DEVNULL)
    try:
        for _ in range(30):
            time.sleep(2)
            if ssh.poll() is not None:
                fail(f"the tunnel into {system} ended (exit {ssh.returncode})")
            probe = gate.powershell(system, PROBE_WINDOWS, timeout=120) if windows else gate.vm_sh(system, "sh -c " + shlex.quote(PROBE_UNIX), timeout=120)
            if probe.returncode == 0:
                break
        else:
            fail(f"{system} does not reach the sites through the tunnel: {(probe.stdout + probe.stderr).strip()[-300:]}")
        print("ready", flush=True)
        import signal
        signal.signal(signal.SIGTERM, lambda *_: sys.exit(0))
        ssh.wait()
    finally:
        if ssh.poll() is None:
            ssh.terminate()
            ssh.wait(timeout=30)


def serve_command(out, args):
    """The local HTTPS server alone (a look by hand: curl --cacert out/testca/ca.pem
    --resolve appkatalog.net:PORT:127.0.0.1 https://appkatalog.net:PORT/appkatalog.sh)."""
    ca = test_ca(out)
    server = serve(out, ca, args.port)
    say(f"serving site/ on 127.0.0.1:{server.server_address[1]} (ctrl-c ends)")
    try:
        while True:
            time.sleep(3600)
    except KeyboardInterrupt:
        server.shutdown()


# ---- main -----------------------------------------------------------------------

def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("what", choices=["build", "upload", "upload-site", "unpublish", "check", "serve", "tunnel"])
    parser.add_argument("system", nargs="?", help=argparse.SUPPRESS)  # tunnel's (gate.py's FTU_SITE_HOOK)
    parser.add_argument("--out", default=os.environ.get("LIVE_OUT", str(REPO / "out" / "live")))
    parser.add_argument("--cef", help="build: the fat GUI's relocatable runtime for linux/amd64 (self-release.sh --cef)")
    parser.add_argument("--no-app-build", action="store_true", help="build: keep the suite apps' dist/ as built")
    parser.add_argument("--native", action="store_true", help="build: media-player-video's daemon on each system (gate.py --native)")
    parser.add_argument("--new-keys", action="store_true", help="build: new throwaway keys (the old ones moved aside): a new proof to publish")
    parser.add_argument("--published", action="store_true", help="build: against the published goframework (GOWORK=off, the proxy on)")
    parser.add_argument("--registry-keys", help="build: the real keys: codemodify.net's registry's folder (read in place)")
    parser.add_argument("--publisher-keys", help="build: the real keys: codemodify.net's publisher's folder (publisher.key, proof.json)")
    parser.add_argument("--directory-keys", help="build: the real keys: appkatalog.net's directory registry's folder")
    parser.add_argument("--with-site", action="store_true",
                        help="build: appkatalog.net's store pages (appkatalog-registry site) at its root: index.html, /publishers/, /apps/, /store/, each publisher's folder; upload then owns them")
    parser.add_argument("--ak-also", action="append", default=[],
                        help="build: a further place of appkatalog.net's proof (key proof --also), repeated: github.com/codemodify/appkatalog")
    parser.add_argument("--apps-from", help="build: the suite's apps as published, this registry folder (their files kept byte for byte); App Katalog made again")
    parser.add_argument("--proof-name-registry", action="store_true",
                        help="build, real keys: name codemodify.net's registry in the publisher folder's proof.json, in place")
    parser.add_argument("--ak-version", default=AK_VERSION)
    parser.add_argument("--app-version", default=APP_VERSION)
    parser.add_argument("--self-release-flag", action="append", default=[], help="build: passed on to self-release.sh (repeated)")
    parser.add_argument("--host", default=HOST, help="upload, unpublish: the SSH alias (default appkatalog-live)")
    parser.add_argument("--appkatalog-net-root", help="upload, unpublish: appkatalog.net's web root on the host")
    parser.add_argument("--codemodify-net-root", help="upload, unpublish: codemodify.net's web root on the host")
    parser.add_argument("--local", action="store_true", help="upload, unpublish: the roots are folders on this machine (a test)")
    parser.add_argument("--site", help="upload-site: the folder appkatalog-registry site wrote")
    parser.add_argument("--dry-run", action="store_true", help="upload, unpublish: list the changes only")
    parser.add_argument("--yes", action="store_true", help="upload, unpublish: do not ask")
    parser.add_argument("--manifest", help="unpublish: the manifest of what is on the server (default out/published.json)")
    parser.add_argument("--systems", default="desk,arch,fbsd,w11")
    parser.add_argument("--methods", default="package,script")
    parser.add_argument("--apps", default="")
    parser.add_argument("--local-https", action="store_true", help="check: against this machine's HTTPS server, not the live site")
    parser.add_argument("--port", type=int, default=0, help="serve, tunnel: the local HTTPS server's port")
    args = parser.parse_args()
    out = Path(args.out).resolve()
    out.mkdir(parents=True, exist_ok=True)
    os.chmod(out, 0o700)
    if args.what == "build":
        build(out, args)
    elif args.what == "upload":
        upload(out, args)
    elif args.what == "upload-site":
        upload_site(out, args)
    elif args.what == "unpublish":
        unpublish(out, args)
    elif args.what == "check":
        check(out, args)
    elif args.what == "serve":
        serve_command(out, args)
    elif args.what == "tunnel":
        tunnel(out, args.port, args.system)


if __name__ == "__main__":
    main()
