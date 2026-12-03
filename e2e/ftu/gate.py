#!/usr/bin/env python3
"""The first-time-user gate of the suite's first release (release plan
phase 6, the owner 2026-11-26): someone who has never seen App Katalog
installs it, then every suite app through it, on each listed system, from
a local registry signed with throwaway test keys, the VM offline.

    python3 e2e/ftu/gate.py build   [--platforms linux/amd64,...]
    python3 e2e/ftu/gate.py stage   [--platforms ...]
    python3 e2e/ftu/gate.py run     [--systems desk,arch,fbsd,w11,mac] [--methods package,script] [--apps a,b]
    python3 e2e/ftu/gate.py summary
    python3 e2e/ftu/gate.py all     (build, stage, run, summary)

--out (default $FTU_OUT, else out/ftu in this repository) holds every
result: build/ (logs), keys/ (throwaway keys, 0600, never committed),
stage/<os>-<arch>/ (appkatalog's downloads from scripts/self-release.sh,
codemodify.net's registry with App Katalog and the suite's apps, suite-v1/
and suite-v2/, and appkatalog.net's directory, directory/: the live
layout of 2026-11-30),
results/<system>-<method>.txt (a line per check: "ok", "FAIL", "note" or
"notrun", step and app named), shots/<system>-<method>/ (screenshots) and
summary.txt.

build: each suite app's own build-all.sh (PLATFORMS, NATIVE=no) through
capped.sh, env -i, GOPROXY=off (or the published framework: GOWORK=off, the
proxy on; live.py build --published); media-player-video's daemon is cgo, built
on each system by its build-native.py (--native runs it here, one machine
at a time under vm.py's locks); what is missing from an app's dist/ for a
platform is said, and the app is left out of that platform's registry.

stage: per platform, every app packaged by appkatalog-packager from its
own appkatalog-app.json and dist/ (build, sign) at V1 (seq 1) and V2 (seq
2), the suite registry built with V1 only (suite-v1) and with both
(suite-v2); appkatalog's own downloads (OS packages, the scripts) by
scripts/self-release.sh for the system's site.

run, per system and method: the VM's overlay snapshotted first (qemu-img
snapshot, the VM stopped, under its lock) and restored after, so each
method starts from the same fresh system and the VM is left as found;
the VM offline (vm.py lock --offline). package: App Katalog's OS package
installed as root (dpkg, pacman, pkg; the MSI per user), then its first
start (the GUI's first start does setup; where there is no GUI, appkatalog
setup); script: appkatalog.sh | sh (appkatalog.ps1 on Windows) pointed at
the local site. Then, per app: install, Run (the GUI and its daemon), Run's
Terminal and Browser entries, the system libraries (media-player-video
without libmpv: refused with the package manager's command; after the
library is installed: passes), update to V2, uninstall. Last, App
Katalog's removal and the leftovers' check (files, autostart entries,
services, menu entries, shims, PATH).

--site-url URL --suite-url URL (run): the live site instead of the staged
one (e2e/live/live.py check): nothing of the site is pushed; the system
downloads App Katalog's OS package and install script from URL (https),
installs from there, and finds the apps through the registries URL's
registry lists (SUITE-URL the fallback); the VM online. The apps and their
version come from OUT/site-apps.json ({"version": V, "platforms":
{"linux/amd64": [app, ...]}}, live.py build's); the site holds that one
version, so the update steps find nothing newer and check V stays.
FTU_SITE_HOOK (with --site-url): a command run on this machine once the VM
is up for the gate, the system's name its last argument, kept running for
the gate and ended after; the gate waits for its "ready" line. With it the
VM stays offline (the hook stands in for the internet: live.py's local
HTTPS test).

Nothing here prints key material, host names or user names.
"""

import argparse
import base64
import fcntl
import json
import os
import shutil
import subprocess
import sys
import tarfile
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
SUITE = REPO.parent
TOOLS = Path.home() / "go/src/goframework.io/tools"
VMPY = TOOLS / "vm.py"
CAPPED = TOOLS / "capped.sh"
VM_CACHE = Path.home() / ".cache/goframework-vm"

# the suite's apps (CLAUDE.md's table); comms-pbx is parked (no build-all.sh)
APPS = ["commander", "comms-chat-lan", "comms-chat-team", "comms-mail", "comms-pbx", "media-player-image",
        "media-player-music", "media-player-podcast", "media-player-video", "office-calculator", "office-documents",
        "office-present", "office-sheets", "secretvault"]
PLATFORMS = ["linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64", "freebsd/amd64", "darwin/amd64", "darwin/arm64"]
RUN_PLATFORMS = ["linux/amd64", "windows/amd64", "freebsd/amd64", "darwin/amd64"]
# every app's version is its release's date, yyyy.mm.dd (the owner, 2026-12-02); the
# update's V2 the same day's next build, yyyy.mm.dd.1 (CompareVersions: a part more, newer)
V1 = time.strftime("%Y.%m.%d")
V2 = V1 + ".1"
AK_VERSION = "2026.11.27"

# the systems: the VM (or the Mac), its platform, where its site is, how it installs App Katalog
SYSTEMS = {
    "desk": {"platform": "linux/amd64", "root": "/var/tmp/ak-ftu", "unix": True, "package": "appkatalog-linux-amd64.deb"},
    "arch": {"platform": "linux/amd64", "root": "/var/tmp/ak-ftu", "unix": True, "package": "appkatalog-linux-amd64.pkg.tar.zst"},
    "fbsd": {"platform": "freebsd/amd64", "root": "/var/tmp/ak-ftu", "unix": True, "package": "appkatalog-freebsd-amd64.pkg"},
    "w11": {"platform": "windows/amd64", "root": "C:\\ak-ftu", "unix": False, "package": "appkatalog-windows-amd64.msi"},
    "mac": {"platform": "darwin/amd64", "root": "/tmp/ak-ftu-gate", "unix": True, "package": "appkatalog-macos-amd64.pkg"},
}
# systems with no machine here: said in the summary, never hidden
NOT_RUN = {
    "linux/arm64": "no arm64 Linux machine or VM here (vm.py has amd64 images only): built and staged, not run",
    "windows/arm64": "no arm64 Windows machine here: built and staged, not run",
    "darwin/arm64": "the test Mac is an Intel Mac: no Apple-silicon Mac to run on; built, not run",
    "fedora (rpm)": "no Fedora VM: the .rpm is built but not installed anywhere",
}


def say(text):
    print(f"ftu: {text}", flush=True)


def run(command, timeout=None, **kw):
    kw.setdefault("stdin", subprocess.DEVNULL)  # never this program's: ssh would read it (the Mac's sudo password)
    return subprocess.run(command, capture_output=True, text=True, errors="replace", timeout=timeout, **kw)


# the framework the builds use: the workspace (go.work, GOPROXY=off; the gates' and the dry
# runs'), or the published release (GOWORK=off, the proxy on: a release build, live.py
# build --published); the apps' build-all.sh and build-native.py follow GOWORK and GOPROXY
PUBLISHED = {"GOWORK": "off", "GOPROXY": "https://proxy.golang.org,direct"}
FRAMEWORK = {"GOPROXY": "off"}


def use_published():
    FRAMEWORK.clear()
    FRAMEWORK.update(PUBLISHED)


def go_env(extra=None):
    env = ["env", "-i", f"HOME={Path.home()}", f"PATH={os.environ.get('PATH', '/usr/bin:/bin')}",
           *[f"{k}={v}" for k, v in FRAMEWORK.items()],
           "GOMEMLIMIT=2GiB", "GOFLAGS=-p=4", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent"]
    return env + [f"{k}={v}" for k, v in (extra or {}).items()]


def manifest(app):
    return json.loads((SUITE / app / "appkatalog-app.json").read_text())


def wanted_files(app, platform):
    """The files an app's dist/ must hold for platform: its commands' paths."""
    data = manifest(app)
    os_name = platform.split("/")[0]
    files = []
    for command in data["commands"]:
        path = command.get("path", {})
        file = path.get(platform) or path.get(os_name) or path.get("*")
        if file:
            files.append(file)
    return files


def dist_of(app, platform):
    data = manifest(app)
    os_name, arch = platform.split("/")
    return SUITE / app / data["dist"].replace("{os}", os_name).replace("{arch}", arch)


def missing_files(app, platform):
    folder = dist_of(app, platform)
    return [f for f in wanted_files(app, platform) if not (folder / f).is_file()]


# ---- build ------------------------------------------------------------------

def build(out, platforms, native, version=None):
    logs = out / "build"
    logs.mkdir(parents=True, exist_ok=True)
    report = []
    for app in APPS:
        script = SUITE / app / "build-all.sh"
        if not script.exists():
            report.append(f"notrun build {app}: no build-all.sh (parked)")
            continue
        if FRAMEWORK == PUBLISHED and (SUITE / app / "dist").is_dir():
            # a release build: nothing in dist/ from an earlier (workspace) build may ship,
            # media-player-video's natively built daemons included (rebuilt by --native)
            shutil.rmtree(SUITE / app / "dist")
        say(f"building {app} for {' '.join(platforms)}")
        started = time.time()
        # the programs say the version they are published at (build-all.sh's VERSION)
        done = run([str(CAPPED), "-m", "10G", *go_env({"PLATFORMS": " ".join(platforms), "NATIVE": "no", "VERSION": version or V1}),
                    "sh", str(script)],
                   timeout=7200, cwd=str(SUITE / app))
        (logs / f"{app}.log").write_text(done.stdout + done.stderr)
        took = int(time.time() - started)
        for platform in platforms:
            missing = missing_files(app, platform)
            if not missing:
                report.append(f"ok   build {app} {platform} ({took} s for all)")
            elif app == "media-player-video" and missing == ["bin/media-player-videod" + (".exe" if platform.startswith("windows") else "")]:
                report.append(f"note build {app} {platform}: the cgo daemon is build-native.py's (--native)")
            else:
                report.append(f"FAIL build {app} {platform}: missing {' '.join(missing)} (build/{app}.log)")
    if native:
        targets = [p for p in platforms if p != "linux/amd64"]
        say(f"media-player-video's daemon natively: {' '.join(targets)}")
        done = run([str(CAPPED), "-m", "10G", sys.executable, str(SUITE / "media-player-video/build-native.py"), *targets],
                   timeout=14400, cwd=str(SUITE / "media-player-video"), env={**os.environ, **FRAMEWORK, "VERSION": version or V1})
        (logs / "media-player-video-native.log").write_text(done.stdout + done.stderr)
        report.append(("ok   " if done.returncode == 0 else "FAIL ") + f"build media-player-video native daemon {' '.join(targets)}"
                      + ("" if done.returncode == 0 else " (build/media-player-video-native.log)"))
    report += build_tools(out, platforms)
    (out / "build.txt").write_text("\n".join(report) + "\n")
    print("\n".join(report))


def build_tools(out, platforms):
    """The gate's own helper (e2e/ftu/fturun), per platform."""
    report = []
    for platform in platforms:
        os_name, arch = platform.split("/")
        name = "ftu-run" + (".exe" if os_name == "windows" else "")
        target = out / "tools" / f"{os_name}-{arch}" / name
        target.parent.mkdir(parents=True, exist_ok=True)
        done = run([str(CAPPED), *go_env({"GOOS": os_name, "GOARCH": arch, "CGO_ENABLED": "0"}), "go", "build", "-trimpath",
                    "-o", str(target), "./e2e/ftu/fturun"], cwd=str(REPO), timeout=1800)
        report.append(("ok   " if done.returncode == 0 else "FAIL ") + f"build ftu-run {platform}"
                      + ("" if done.returncode == 0 else f": {done.stderr.strip()[-300:]}"))
    return report


# ---- stage ------------------------------------------------------------------

def packager_bin(out):
    target = out / "tools" / "host" / "appkatalog-packager"
    if not target.exists():
        target.parent.mkdir(parents=True, exist_ok=True)
        done = run([str(CAPPED), *go_env(), "go", "build", "-o", str(target), "./packager"], cwd=str(REPO), timeout=1800)
        if done.returncode != 0:
            raise RuntimeError(f"appkatalog-packager: {done.stderr[-400:]}")
    return str(target)


def pk(packager, *args, cwd=None):
    done = run([packager, *[str(a) for a in args]], cwd=cwd, timeout=3600)
    if done.returncode != 0:
        raise RuntimeError(f"appkatalog-packager {args[0]} {args[1] if len(args) > 1 else ''}: {(done.stdout + done.stderr).strip()[-500:]}")
    return done.stdout


def make_keys(packager, keys, publisher, name):
    """Throwaway keys (the owner has not made the real ones): a publisher's
    and its proof file (publisher None: a registry that publishes nothing,
    appkatalog.net's), the registry's root, index and approval keys; the
    public parts in *.pub, the secret files 0600; nothing printed."""
    if (keys / "root.key").exists():
        return
    keys.mkdir(parents=True, exist_ok=True)
    os.chmod(keys, 0o700)
    if publisher:
        made = pk(packager, "key", "new", "--out", "publisher.key", "--publisher", publisher, "--name", name, "--url", f"https://{publisher}", cwd=keys)
        (keys / "publisher.pub").write_text(made.splitlines()[0] + "\n")
        (keys / "proof.json").write_text(made[made.index("{"):])
    for each in ("root", "index", "approval"):
        made = pk(packager, "key", "new", "--out", f"{each}.key", cwd=keys)
        (keys / f"{each}.pub").write_text(made.splitlines()[0] + "\n")


# the second fat app (spec 2.5): fat.test/fat-hello, desktop-web fat shipped
# without CEF (build --no-cef), needing appkatalog.net/cef (another publisher's runtime), in a registry of
# its own (fat.test, throwaway keys) the VM reads from ROOT/fattest/: test
# tooling, never on a site
FAT_APP, FAT_REGISTRY, CEF_APP, CEF_RANGE = "fat.test/fat-hello", "fat.test", "appkatalog.net/cef", ">=156.0.28"  # appkatalog.net publishes CEF (2026-12-03)
FAT_PLATFORM = "linux/amd64"


def fat_registry(out):
    """The fat test app's registry, made once (out/fattest/registry)."""
    target = out / "fattest" / "registry"
    (out / "fattest").mkdir(parents=True, exist_ok=True)
    with open(out / "fattest" / "make.lock", "w") as held:
        fcntl.flock(held, fcntl.LOCK_EX)  # gates run side by side (one per system) make it once
        if not (target / "index.json").exists():
            make_fat_registry(out, target)
    return target


def make_fat_registry(out, target):
    packager = packager_bin(out)
    keys = out / "fattest" / "keys"  # the test app's own throwaway keys, apart from the release's (OUT/keys or the real ones)
    make_keys(packager, keys, FAT_REGISTRY, "Fat test")
    src = out / "fattest" / "src"
    shutil.rmtree(src, ignore_errors=True)
    bin_dir = src / "dist" / "linux-amd64" / "bin"
    bin_dir.mkdir(parents=True)
    done = run([str(CAPPED), *go_env({"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "1"}), "go", "build", "-trimpath", "-tags", "fat",
                "-ldflags", "-s -w", "-o", str(bin_dir / "fat-hello"), "./e2e/ftu/fathello"], cwd=str(REPO), timeout=1800)
    if done.returncode != 0:
        raise RuntimeError(f"fat-hello: {done.stderr[-400:]}")
    # a fat build's CEF beside it, as a developer's dist/ has it: build --no-cef leaves it out
    (bin_dir / "libcef.so").write_bytes(b"not CEF: left out by build --no-cef\n")
    (bin_dir / "locales").mkdir()
    (bin_dir / "locales" / "en-US.pak").write_bytes(b"left out\n")
    source = {"kind": "appkatalog/source", "schema": 1, "app": FAT_APP,
              "publisher": {"name": {"en": "Fat test"}, "url": f"https://{FAT_REGISTRY}"},
              "title": {"en": "Fat Hello"}, "summary": {"en": "A fat desktop-web app needing the shared CEF (the gate's)"},
              "channels": ["stable"], "platforms": [FAT_PLATFORM], "dist": "dist/{os}-{arch}", "format": {"*": "tar.xz"},
              "commands": [{"name": "fat-hello", "main": True, "ui": "gui", "path": {"linux": "bin/fat-hello"}}],
              "data": {"*": ["{home}/.data/test.fat.hello"]},  # desktop-web's profile of its AppID
              "requires": {FAT_PLATFORM: [{"app": CEF_APP, "versions": CEF_RANGE}]}}
    (src / "appkatalog-app.json").write_text(json.dumps(source, indent=1))
    pk(packager, "build", "--version", V1, "--seq", 1, "--no-cef", src)
    pk(packager, "sign", "--key", keys / "publisher.key", src / "out" / V1)
    url = f"file://{SYSTEMS['desk']['root']}/fattest/"
    shutil.rmtree(target, ignore_errors=True)
    pk(packager, "registry", "init", target, FAT_REGISTRY, "--url", url, "--name", "Fat test")
    pk(packager, "registry", "keyring", target, "--root", keys / "root.key", "--index", (keys / "index.pub").read_text().strip(),
       "--approval", (keys / "approval.pub").read_text().strip())
    pk(packager, "registry", "add", target, src / "out" / V1, "--proof", keys / "proof.json", "--host")
    pk(packager, "registry", "build", target, "--index-key", keys / "index.key")


def fat_bundle(out, system, target):
    """The fat test registry into a Linux amd64 system's bundle."""
    if SYSTEMS[system]["platform"] != FAT_PLATFORM:
        return
    shutil.copytree(fat_registry(out), target / "fattest")
    (target / "fattest-root.pub").write_text((out / "fattest" / "keys" / "root.pub").read_text())
    (target / "fattest.txt").write_text(f"{FAT_APP}\n{CEF_APP}\n")


def site_url(system):
    spec = SYSTEMS[system]
    if spec["unix"]:
        return f"file://{spec['root']}/site/"
    return "file:///" + spec["root"].replace("\\", "/") + "/site/"


def stage_key(system):
    """The staging a system uses: its platform, and its site's folder (desk,
    arch and fbsd's /var/tmp/ak-ftu; w11's C:\\ak-ftu; the Mac's own)."""
    spec = SYSTEMS[system]
    return f"{spec['platform'].replace('/', '-')}" + ("-mac" if system == "mac" else "")


def stage(out, platforms, cef):
    packager = packager_bin(out)
    keys = out / "keys"
    make_keys(packager, keys / "suite", "codemodify.net", "codemodify")
    # appkatalog.net lists and hosts, it publishes nothing: its registry's keys only; App Katalog
    # (codemodify.net/appkatalog) is signed by codemodify.net's publisher key, the suite's (the owner, 2026-11-29)
    make_keys(packager, keys / "appkatalog-net", None, "")
    report = []
    done_keys = set()
    suite_keys = keys / "suite"
    dir_keys = keys / "appkatalog-net"
    # the layout (the owner, 2026-11-30), as the live site's: appkatalog.net is only the directory
    # (site/registry/: its listing of codemodify.net's registry, no app); App Katalog's downloads at
    # the site's root; codemodify.net's registry (site/suite/) holds App Katalog and the suite's apps
    for system, spec in SYSTEMS.items():
        if spec["platform"] not in platforms:
            continue
        key = stage_key(system)
        if key in done_keys:
            continue
        done_keys.add(key)
        folder = out / "stage" / key
        base = site_url(system)
        # kept when staged already: rm suite-v2 to make it again
        if (folder / "suite-v2").exists() and (folder / "directory").exists():
            report.append(f"ok   stage {key}: kept (staged before)")
            continue
        # codemodify.net's registry made first, its proof file naming it
        pre = folder / "pre"
        shutil.rmtree(pre, ignore_errors=True)
        pk(packager, "registry", "init", pre / "registry", "codemodify.net", "--url", base + "suite/", "--name", "codemodify (first-time-user gate)")
        pk(packager, "registry", "keyring", pre / "registry", "--root", suite_keys / "root.key", "--index",
           (suite_keys / "index.pub").read_text().strip(), "--approval", (suite_keys / "approval.pub").read_text().strip())
        proof = folder / "suite-proof.json"
        shutil.copy(suite_keys / "proof.json", proof)
        pk(packager, "registry", "proof", pre / "registry", "--proof", proof)
        # App Katalog into it: its downloads for the site's root, the directory baked in
        release = folder / "ak" / AK_VERSION
        shutil.rmtree(release, ignore_errors=True)
        command = ["sh", str(REPO / "scripts/self-release.sh"), "--version", AK_VERSION, "--keys", str(suite_keys),
                   "--from", str(pre), "--out", str(folder / "ak"), "--platforms", spec["platform"], "--base-url", base,
                   "--registry-url", base + "suite/", "--directory-keys", str(dir_keys), "--directory-url", base + "registry/"]
        if spec["platform"] == "linux/amd64" and cef:
            command += ["--cef", str(cef)]
        say(f"self-release.sh for {key}")
        # (self-release.sh runs each build through capped.sh itself: it needs the user's bus, so not under env -i)
        done = run(command, timeout=7200, cwd=str(REPO))
        (out / "build" / f"self-release-{key}.log").write_text(done.stdout + done.stderr)
        if done.returncode != 0:
            report.append(f"FAIL stage appkatalog {key}: self-release.sh failed (build/self-release-{key}.log)")
            shutil.rmtree(release, ignore_errors=True)
            continue
        report.append(f"ok   stage appkatalog {key} {AK_VERSION}")
        # the suite's apps beside it, V1 then V1+V2
        registry = folder / "registry"
        shutil.rmtree(registry, ignore_errors=True)
        shutil.copytree(release / "registry", registry)
        builds = folder / "builds"
        staged = []
        for app in APPS:
            if not (SUITE / app / "build-all.sh").exists():
                continue
            if spec["platform"] not in manifest(app)["platforms"]:
                report.append(f"notrun stage {app} {key}: not in its manifest's platforms")
                continue
            missing = missing_files(app, spec["platform"])
            if missing:
                report.append(f"FAIL stage {app} {key}: its dist/ lacks {' '.join(missing)}")
                continue
            try:
                for seq, version in ((1, V1), (2, V2)):
                    target = builds / app
                    if not (target / version).exists():
                        pk(packager, "build", "--version", version, "--seq", seq, "--out", target, "--platforms", spec["platform"], SUITE / app)
                        pk(packager, "sign", "--key", suite_keys / "publisher.key", target / version)
                staged.append(app)
            except RuntimeError as error:
                report.append(f"FAIL stage {app} {key}: {error}")
        for version, name in ((V1, "suite-v1"), (V2, "suite-v2")):
            for app in staged:
                pk(packager, "registry", "add", registry, builds / app / version, "--proof", suite_keys / "proof.json", "--host")
            pk(packager, "registry", "build", registry, "--index-key", suite_keys / "index.key")
            pk(packager, "registry", "check", registry, "--root", (suite_keys / "root.pub").read_text().strip())
            if (folder / name).exists():
                shutil.rmtree(folder / name)
            shutil.copytree(registry, folder / name)
        report.append(f"ok   stage suite registry {key}: App Katalog and {len(staged)} apps at {V1} and {V2}: {' '.join(staged)}")
        # appkatalog.net's directory: no app, its listing of codemodify.net's (spec 2.4)
        directory = folder / "directory"
        shutil.rmtree(directory, ignore_errors=True)
        pk(packager, "registry", "init", directory, "appkatalog.net", "--url", base + "registry/", "--name", "appkatalog.net (first-time-user gate)")
        pk(packager, "registry", "keyring", directory, "--root", dir_keys / "root.key", "--index",
           (dir_keys / "index.pub").read_text().strip(), "--approval", (dir_keys / "approval.pub").read_text().strip())
        pk(packager, "registry", "directory-add", directory, base + "suite/", "--proof", proof, "--from", "file://" + str(folder / "suite-v1") + "/")
        pk(packager, "registry", "build", directory, "--index-key", dir_keys / "index.key")
        report.append(f"ok   stage directory {key}: appkatalog.net's lists codemodify.net's")
    (out / "stage.txt").write_text("\n".join(report) + "\n")
    print("\n".join(report))


# ---- run --------------------------------------------------------------------

def app_line(app, platform):
    """apps.txt's line: id|gui|tui|wui|daemon|syslibs, the programs by their
    files' names (as they run, from ~/.appkatalog/apps/<id>/<version>/)."""
    data = manifest(app)
    os_name = platform.split("/")[0]
    files = {}
    daemon = ""
    for command in data["commands"]:
        path = command.get("path", {})
        file = path.get(platform) or path.get(os_name) or ""
        base = Path(file.replace("\\", "/")).name
        if os_name == "windows":
            base = base.removesuffix(".exe")
        # the file, and the command's own name where it differs: a shim runs it under that name
        both = base if command["name"] == base else f"{base},{command['name']}"
        if command.get("ui"):
            files.setdefault(command["ui"], both)
        elif command["name"].endswith("d") and not daemon:
            daemon = both
    libs = data.get("system_libraries") or {}
    has = any(k == platform or k == os_name for k in libs)
    return f"{data['app']}|{files.get('gui', '')}|{files.get('tui', '')}|{files.get('wui', '')}|{daemon}|{1 if has else 0}"


def vm(*args, timeout=1800):
    return run([sys.executable, str(VMPY), *args], timeout=timeout)


def vm_sh(system, command, timeout=1800):
    return vm("run", system, "--", command, timeout=timeout)


def powershell(system, script, timeout=600):
    encoded = base64.b64encode(script.encode("utf-16-le")).decode()
    return vm_sh(system, f"powershell -NoProfile -NonInteractive -EncodedCommand {encoded}", timeout)


def bundle(out, system, apps):
    """What the system gets: the site (appkatalog's downloads for it and its
    registry; the suite registry V1 at site/suite), suite-v2, apps.txt, the
    tools."""
    if LIVE:
        return live_bundle(out, system, apps)
    spec = SYSTEMS[system]
    folder = out / "stage" / stage_key(system)
    release = folder / "ak" / AK_VERSION
    if not release.exists() or not (folder / "suite-v1").exists():
        raise RuntimeError(f"no staging for {system}: run stage first")
    target = out / "bundles" / system
    if target.exists():
        shutil.rmtree(target)
    site = target / "site"
    site.mkdir(parents=True)
    script = "appkatalog.sh" if spec["unix"] else "appkatalog.ps1"
    for name in (script, spec["package"]):
        for suffix in ("", ".sha256", ".ed25519"):
            if (release / "downloads" / (name + suffix)).exists():
                shutil.copy(release / "downloads" / (name + suffix), site / (name + suffix))
    shutil.copytree(folder / "directory", site / "registry")
    shutil.copytree(folder / "suite-v1", site / "suite")
    shutil.copytree(folder / "suite-v2", target / "suite-v2")
    staged = (out / "stage.txt").read_text() if (out / "stage.txt").exists() else ""
    lines = []
    for app in APPS:
        if apps and app not in apps:
            continue
        if not (folder / "builds" / app / V1).exists():
            continue
        lines.append(app_line(app, spec["platform"]))
    (target / "apps.txt").write_text("\n".join(lines) + "\n")
    (target / "suite-root.pub").write_text((out / "keys/suite/root.pub").read_text())
    (target / "v1.txt").write_text(V1 + "\n")
    (target / "v2.txt").write_text(V2 + "\n")
    os_name, arch = spec["platform"].split("/")
    tool = out / "tools" / f"{os_name}-{arch}" / ("ftu-run.exe" if os_name == "windows" else "ftu-run")
    shutil.copy(tool, target / tool.name)
    shutil.copy(HERE / "xwd2png.py", target / "xwd2png.py")
    shutil.copy(HERE / ("ftu-unix.sh" if spec["unix"] else "ftu-windows.ps1"), target)
    fat_bundle(out, system, target)
    return pack_bundle(out, system, target), staged


def pack_bundle(out, system, target):
    archive = out / "bundles" / f"{system}.tar"
    with tarfile.open(archive, "w") as tar:
        for child in sorted(target.iterdir()):
            tar.add(child, child.name)
    return archive


# --site-url's live site: {"site": URL, "suite": URL}, both without the last "/"
LIVE = {}


def live_bundle(out, system, apps):
    """bundle's --site-url form: no site in it, live.txt instead (the site's
    URL, the suite registry's, the OS package's name); the apps and their
    version from OUT/site-apps.json."""
    spec = SYSTEMS[system]
    published = json.loads((out / "site-apps.json").read_text())
    target = out / "bundles" / system
    if target.exists():
        shutil.rmtree(target)
    (target / "site").mkdir(parents=True)
    (target / "live.txt").write_text(f"{LIVE['site']}\n{LIVE['suite']}\n{spec['package']}\n")
    lines = [app_line(app, spec["platform"]) for app in APPS
             if app in published["platforms"].get(spec["platform"], []) and (not apps or app in apps)]
    (target / "apps.txt").write_text("\n".join(lines) + "\n")
    # the registry's root key: site-apps.json's (live.py's, the real keys' too), else OUT/keys' throwaway one
    root = published.get("suite_root") or (out / "keys/suite/root.pub").read_text().strip()
    (target / "suite-root.pub").write_text(root + "\n")
    (target / "v1.txt").write_text(published["version"] + "\n")
    (target / "v2.txt").write_text(published["version"] + "\n")
    os_name, arch = spec["platform"].split("/")
    tool = out / "tools" / f"{os_name}-{arch}" / ("ftu-run.exe" if os_name == "windows" else "ftu-run")
    shutil.copy(tool, target / tool.name)
    shutil.copy(HERE / "xwd2png.py", target / "xwd2png.py")
    shutil.copy(HERE / ("ftu-unix.sh" if spec["unix"] else "ftu-windows.ps1"), target)
    # the shared CEF's steps (the fat test app) only where the site carries the CEF runtime
    if published.get("cef"):
        fat_bundle(out, system, target)
    return pack_bundle(out, system, target), ""


def site_hook(system):
    """FTU_SITE_HOOK started for system, once its "ready" line is read."""
    hook = os.environ.get("FTU_SITE_HOOK", "")
    if not (LIVE and hook):
        return None
    import shlex
    helper = subprocess.Popen(shlex.split(hook) + [system], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, text=True)
    for line in helper.stdout:
        say(f"{system}: site hook: {line.strip()}")
        if line.strip() == "ready":
            return helper
    helper.wait()
    raise RuntimeError(f"FTU_SITE_HOOK ended (exit {helper.returncode}) before it was ready")


# the online preparation inside the snapshot: the library packages fetched
# into the package manager's cache (never installed), so that the command App
# Katalog gives installs offline
PREPARE = {
    "desk": "export DEBIAN_FRONTEND=noninteractive; apt-get update -q >/dev/null 2>&1; apt-get install -y -q --reinstall --download-only libmpv2 >/dev/null 2>&1; apt-get install -y -q --download-only yt-dlp >/dev/null 2>&1; ls /var/cache/apt/archives/libmpv2_*.deb",
    "arch": "pacman -Syw --noconfirm mpv >/dev/null 2>&1; ls /var/cache/pacman/pkg/mpv-*.pkg.tar.zst",
    "fbsd": "env ASSUME_ALWAYS_YES=yes pkg fetch -y -d mpv >/dev/null 2>&1; ls /var/cache/pkg/mpv-*.pkg",
}


def overlay(system):
    return VM_CACHE / "instances" / system / "overlay.qcow2"


def snapshot(system, action):
    flag = {"make": "-c", "restore": "-a", "drop": "-d"}[action]
    done = run(["qemu-img", "snapshot", flag, "ftu-gate", str(overlay(system))], timeout=1800)
    if done.returncode != 0 and action != "drop":
        raise RuntimeError(f"qemu-img snapshot {flag} {system}: {done.stderr.strip()[-300:]}")


def vm_state(system):
    for line in vm("list").stdout.splitlines():
        parts = line.split("\t")
        if parts and parts[0] == system:
            return parts[3] if len(parts) > 3 else ""
    return ""


def start(system, offline):
    done = run([str(CAPPED), "-m", "8G", sys.executable, str(VMPY), "start", system] + (["--offline"] if offline else []), timeout=1200)
    if done.returncode != 0:
        raise RuntimeError(f"vm.py start {system}: {(done.stdout + done.stderr).strip()[-300:]}")


def stop(system):
    vm("stop", system, timeout=900)


def inside(out, system, method, apps):
    """Under the system's lock (vm.py lock --no-start): the VM stopped, its
    overlay snapshotted; prepared online (packages fetched only), then
    offline for the gate; the results fetched; the snapshot restored."""
    spec = SYSTEMS[system]
    results = out / "results"
    results.mkdir(parents=True, exist_ok=True)
    log = results / f"{system}-{method}.txt"
    archive, _ = bundle(out, system, apps)
    was = vm_state(system)
    if was == "running":
        stop(system)
    snapshot(system, "make")
    helper = None
    try:
        lines = []
        if system in PREPARE:
            start(system, offline=False)
            prepared = vm_sh(system, PREPARE[system], timeout=1800)
            lines.append("note prepare: the library's package fetched online into the cache, not installed: "
                         + ("yes" if prepared.returncode == 0 else "no (the libmpv step may be notrun)"))
            stop(system)
        # the live site: online, unless a site hook stands in for the internet
        start(system, offline=not LIVE or bool(os.environ.get("FTU_SITE_HOOK")))
        helper = site_hook(system)
        if LIVE:
            lines.append(f"note site: the live site {LIVE['site']}/ (the apps' registry {LIVE['suite']}/)"
                         + (", through FTU_SITE_HOOK, the VM offline" if helper else ", the VM online"))
        root = spec["root"]
        if spec["unix"]:
            vm_sh(system, f"rm -rf {root} && mkdir -p {root}")
            pushed = vm("push", system, str(archive), f"{root}/bundle.tar")
            if pushed.returncode != 0:
                raise RuntimeError(f"push: {pushed.stderr.strip()[-300:]}")
            vm_sh(system, f"cd {root} && tar -xf bundle.tar && rm bundle.tar && chmod -R a+rX {root}")
            watch = os.environ.get("FTU_PROCWATCH", "")
            if watch and spec["platform"].startswith("linux/"):
                # a watcher outside the gate's process tree: every fork, exec and exit of the
                # programs Run starts (the kernel's process events), with their exit codes or signals
                vm_sh(system, "rm -rf /var/tmp/ak-ftu-watch && mkdir -p /var/tmp/ak-ftu-watch")
                vm("push", system, watch, "/var/tmp/ak-ftu-watch/procwatch")
                # (systemd-run: a background process of the ssh session would hold it open)
                started = vm_sh(system, "chmod 755 /var/tmp/ak-ftu-watch/procwatch && systemd-run --unit=ak-ftu-watch --quiet "
                                "/var/tmp/ak-ftu-watch/procwatch /var/tmp/ak-ftu-watch/procwatch.log '.appkatalog/|gnome-terminal|x-terminal-emulator|dbus-daemon' && sleep 1 && "
                                "cat /var/tmp/ak-ftu-watch/procwatch.log", timeout=120)
                say(f"{system} {method}: procwatch: {(started.stdout + started.stderr).strip()[-200:]}")
            say(f"{system} {method}: the gate runs (offline)")
            done = vm_sh(system, f"sh {root}/ftu-unix.sh {root} {method}", timeout=7200)
            if watch and spec["platform"].startswith("linux/"):
                vm_sh(system, f"cp /var/tmp/ak-ftu-watch/procwatch.log {root}/logs/procwatch.log; systemctl stop ak-ftu-watch; "
                      f"journalctl -b --no-pager -o short-precise 2>/dev/null | grep -iE 'gnome-terminal|dbus|vte|terminal' > {root}/logs/journal.txt", timeout=300)
            text = vm_sh(system, f"cat {root}/results.txt").stdout
            if "done" not in text.splitlines()[-1:]:
                text += f"FAIL gate {system}: ftu-unix.sh did not finish (exit {done.returncode}): {(done.stdout + done.stderr).strip()[-600:]}\n"
            fetched = vm_sh(system, f"cd {root} && tar -czf - shots logs left.txt 2>/dev/null | base64", timeout=1800)
        else:
            text, fetched = windows_gate(system, method, archive)
        shots = out / "shots" / f"{system}-{method}"
        if shots.exists():
            shutil.rmtree(shots)
        shots.mkdir(parents=True)
        if fetched.stdout.strip():
            data = base64.b64decode("".join(fetched.stdout.split()))
            (shots / "fetched.tar.gz").write_bytes(data)
            with tarfile.open(shots / "fetched.tar.gz") as tar:
                tar.extractall(shots, filter="data")
            (shots / "fetched.tar.gz").unlink()
        log.write_text("\n".join(lines) + ("\n" if lines else "") + text)
    finally:
        if helper:
            helper.terminate()
            helper.wait(timeout=60)
        stop(system)
        snapshot(system, "restore")
        snapshot(system, "drop")
        if was == "running":
            start(system, offline=False)


def windows_gate(system, method, archive):
    """ftu-windows.ps1 in Administrator's desktop session (a scheduled task,
    as e2e/release/check.py runs its part), waited for; its results and
    pictures fetched."""
    root = SYSTEMS[system]["root"]
    powershell(system, f"Remove-Item -Recurse -Force {root} -ErrorAction SilentlyContinue; New-Item -ItemType Directory {root} | Out-Null")
    pushed = vm("push", system, str(archive), "C:/ak-ftu/bundle.tar")
    if pushed.returncode != 0:
        raise RuntimeError(f"push: {pushed.stderr.strip()[-300:]}")
    vm_sh(system, f"cd /d {root} && tar -xf bundle.tar && del bundle.tar")
    task = "ftu-gate"
    script = f"""$ProgressPreference = 'SilentlyContinue'
$action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -ExecutionPolicy Bypass -File {root}\\ftu-windows.ps1 -Root {root} -Method {method}'
$principal = New-ScheduledTaskPrincipal -UserId 'Administrator' -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Hours 3)
Register-ScheduledTask -TaskName '{task}' -Action $action -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName '{task}'
'started'
"""
    started = powershell(system, script)
    if "started" not in started.stdout:
        return f"FAIL gate {system}: the task did not start: {(started.stdout + started.stderr).strip()[-400:]}\n", started
    say(f"{system} {method}: the gate runs in the desktop session (offline)")
    deadline = time.time() + 3 * 3600
    text = ""
    # the libmpv check asks for every copy of libmpv-2.dll to be taken away and put back,
    # which needs an administrator (Chocolatey's folder): done here over SSH
    folders = ["$env:LOCALAPPDATA\\Programs\\mpv.net", "$env:ProgramFiles\\mpv.net", "$env:ProgramData\\chocolatey\\lib\\mpvnet.portable\\tools"]
    listed = ",".join(f'"{f}"' for f in folders)
    hide = (f"$users = Get-ChildItem C:\\Users -Directory | ForEach-Object {{ \"$($_.FullName)\\AppData\\Local\\Programs\\mpv.net\" }}; "
            f"$all = @({listed}) + $users; foreach ($d in $all) {{ $f = Join-Path $d 'libmpv-2.dll'; if (Test-Path -LiteralPath $f) {{ Rename-Item -LiteralPath $f -NewName 'libmpv-2.dll.ftu-hidden'; $f }} }}")
    show = ("Get-ChildItem C:\\Users,C:\\ProgramData\\chocolatey,\"C:\\Program Files\\mpv.net\" -Recurse -Filter 'libmpv-2.dll.ftu-hidden' -ErrorAction SilentlyContinue -Depth 6 | "
            "ForEach-Object { Rename-Item -LiteralPath $_.FullName -NewName 'libmpv-2.dll'; $_.FullName }")
    changed, last = time.time(), ""
    while time.time() < deadline:
        time.sleep(20)
        for what, script in (("hide", hide), ("show", show)):
            if vm_sh(system, f"if exist {root}\\libs-{what}.req echo yes", timeout=120).stdout.strip() == "yes":
                done = powershell(system, script)
                powershell(system, f"Remove-Item {root}\\libs-{what}.req; Set-Content {root}\\libs-{what}.done @'\n{done.stdout.strip()}\n'@")
        text = vm_sh(system, f"type {root}\\results.txt", timeout=120).stdout
        if text.strip().endswith("done"):
            break
        if text != last:
            changed, last = time.time(), text
        elif time.time() - changed > STALL:
            # no step ended for STALL: what waits is told (the jobs, the processes, App
            # Katalog's logs kept), not 3 hours waited for blind (2026-11-29: an install
            # whose CLI polled a closed connection for ever, the daemon's log lost with
            # the snapshot)
            text += f"FAIL gate: ftu-windows.ps1 ended no step in {STALL // 60} minutes; stopped: {stalled_windows(system, root)}\n"
            break
    else:
        text += "FAIL gate: ftu-windows.ps1 did not end in 3 hours\n"
    powershell(system, f"Unregister-ScheduledTask -TaskName '{task}' -Confirm:$false")
    fetched = powershell(system, f"Set-Location {root}; $k = @('shots', 'left.txt') + @('stall' | Where-Object {{ Test-Path $_ }}); tar -czf shots.tgz @k 2>$null; [Convert]::ToBase64String([IO.File]::ReadAllBytes('{root}\\shots.tgz'))",
                         timeout=1800)
    return text.replace("\r\n", "\n"), fetched


# STALL: how long the Windows gate waits on one step (the longest, an app's
# install from the local HTTPS server, takes about 2 minutes)
STALL = 30 * 60


def stalled_windows(system, root):
    """When ftu-windows.ps1 ends no step: App Katalog's jobs, the programs
    running (appkatalog's, the apps', msiexec, the gate's) and App Katalog's
    logs copied into Root\\stall (fetched with the shots); the task's
    PowerShell is stopped. Returns a line for the results."""
    script = f"""$ProgressPreference = 'SilentlyContinue'
$s = '{root}\\stall'; New-Item -ItemType Directory -Force $s | Out-Null
$u = (Get-CimInstance Win32_UserProfile | Where-Object {{ $_.LocalPath -like '*\\Administrator' }} | Select-Object -First 1).LocalPath
$cli = Join-Path $u 'AppData\\Local\\Programs\\appkatalog\\bin\\appkatalog.exe'
if (Test-Path $cli) {{ & $cli jobs 2>&1 | Out-File -Encoding ascii (Join-Path $s 'jobs.txt') }}
Get-CimInstance Win32_Process | Where-Object {{ $_.Name -match 'appkatalog|ftu-run|msiexec|powershell' -or $_.ExecutablePath -like '*\\.appkatalog\\*' }} |
  ForEach-Object {{ "$($_.ProcessId) $($_.ParentProcessId) $($_.Name) $($_.CommandLine)" }} | Out-File -Encoding ascii (Join-Path $s 'processes.txt')
foreach ($d in @("$u\\.data\\appkatalog", "$u\\AppData\\Local\\appkatalog")) {{
  Get-ChildItem -LiteralPath $d -Recurse -Filter '*.log' -ErrorAction SilentlyContinue | ForEach-Object {{ Copy-Item -LiteralPath $_.FullName -Destination (Join-Path $s $_.Name) }} }}
Stop-ScheduledTask -TaskName 'ftu-gate' -ErrorAction SilentlyContinue
"jobs: $((Get-Content (Join-Path $s 'jobs.txt') -ErrorAction SilentlyContinue | Select-Object -Skip 1) -join ' | ')"
"""
    done = powershell(system, script, timeout=300)
    return " ".join(done.stdout.split())[-600:] + " (shots/stall: jobs, processes, App Katalog's logs)"


def mac_address():
    """The test Mac's address, from goframework's vm-tests.py (never printed)."""
    if os.environ.get("GOFRAMEWORK_MAC"):
        return os.environ["GOFRAMEWORK_MAC"]
    import re
    found = re.search(r'MAC = os.environ.get\("GOFRAMEWORK_MAC", "([^"]+)"\)', (TOOLS / "vm-tests.py").read_text())
    if not found:
        raise RuntimeError("no Mac address in vm-tests.py")
    return found.group(1)


def mac_gate(out, method, apps):
    """The Mac's part (ftu-mac.sh) under the Mac's lock: one method only
    (neither installs without sudo: ftu-mac.sh says so), in a scratch folder
    removed after."""
    # package: the .pkg read, its programs run from it (no sudo); pkg: the .pkg installed for the
    # whole machine and removed again (the owner's approval, 2026-11-28), sudo's password read from
    # this program's stdin and handed to the Mac's sudo -S on its stdin, never on a command line
    log = out / "results" / ("mac.txt" if method == "package" else "mac-pkg.txt")
    log.parent.mkdir(parents=True, exist_ok=True)
    if method not in ("package", "pkg"):
        return
    if "--inside-mac" not in sys.argv:
        # the Mac's lock held here (vm.py's hold, as pretry.py takes desk's), so that sudo's
        # password, read from this program's stdin, never leaves this process but for ssh's stdin
        import importlib.util
        loader = importlib.util.spec_from_file_location("gfvm", VMPY)
        gfvm = importlib.util.module_from_spec(loader)
        loader.loader.exec_module(gfvm)
        with gfvm.hold(["mac"], 7200, say=lambda text: say(text)):
            sys.argv.append("--inside-mac")
            mac_gate(out, method, apps)
        return
    password = sys.stdin.readline() if method == "pkg" else ""
    host = mac_address()
    ssh = ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=20", host]
    archive, _ = bundle(out, "mac", apps)
    root = SYSTEMS["mac"]["root"]
    shutil.copy(HERE / "ftu-mac.sh", out / "bundles" / "ftu-mac.sh")
    run(ssh + [f"rm -rf {root} && mkdir -p {root}"], timeout=120)
    for file, target in ((archive, f"{root}/bundle.tar"), (out / "bundles" / "ftu-mac.sh", f"{root}/ftu-mac.sh")):
        done = run(["scp", "-q", "-o", "BatchMode=yes", str(file), f"{host}:{target}"], timeout=1800)
        if done.returncode != 0:
            log.write_text("FAIL gate mac: copying to the Mac failed\n")
            return
    say("mac: the gate runs in a scratch folder")
    try:
        subprocess.run(ssh + [f"cd {root} && tar -xf bundle.tar && rm bundle.tar && sh ftu-mac.sh {root} {method} >ftu.log 2>&1"],
                       input=password, text=True, capture_output=True, timeout=7200)
        password = ""
        text = run(ssh + [f"cat {root}/results.txt"], timeout=120).stdout
        fetched = run(ssh + [f"cd {root} && tar -czf - shots 2>/dev/null | base64"], timeout=1800)
        shots = out / "shots" / "mac"
        shutil.rmtree(shots, ignore_errors=True)
        shots.mkdir(parents=True)
        if fetched.stdout.strip():
            (shots / "f.tgz").write_bytes(base64.b64decode("".join(fetched.stdout.split())))
            with tarfile.open(shots / "f.tgz") as tar:
                tar.extractall(shots, filter="data")
            (shots / "f.tgz").unlink()
        log.write_text(text)
    finally:
        # every process the round started, then the scratch folder
        run(ssh + [f"pkill -f '{root}/' ; sleep 1; pkill -9 -f '{root}/'; rm -rf {root}; test ! -e {root} && echo removed"], timeout=300)


def run_system(out, system, method, apps):
    if system == "mac":
        return mac_gate(out, method, apps)
    say(f"{system} {method}: waiting for its lock")
    lock = [str(CAPPED), "-m", "10G", sys.executable, str(VMPY), "lock", "--no-start", "--wait", "7200", system, "--",
            sys.executable, str(Path(__file__).resolve()), "run", "--out", str(out), "--inside", f"{system}:{method}"]
    if apps:
        lock += ["--apps", ",".join(apps)]
    if LIVE:
        lock += ["--site-url", LIVE["site"], "--suite-url", LIVE["suite"]]
    done = subprocess.run(lock, timeout=14400)
    log = out / "results" / f"{system}-{method}.txt"
    if done.returncode != 0 and not log.exists():
        log.parent.mkdir(parents=True, exist_ok=True)
        log.write_text(f"FAIL gate {system} {method}: vm.py lock exited {done.returncode}\n")


def summary(out):
    lines, failures = [], 0
    for name in ("build.txt", "stage.txt"):
        if (out / name).exists():
            for line in (out / name).read_text().splitlines():
                lines.append(f"host: {line}")
                failures += line.startswith("FAIL")
    for log in sorted((out / "results").glob("*.txt")) if (out / "results").exists() else []:
        for line in log.read_text().splitlines():
            if line.startswith(("ok ", "FAIL", "note", "notrun")):
                lines.append(f"{log.stem}: {line}")
                failures += line.startswith("FAIL")
    for what, why in NOT_RUN.items():
        lines.append(f"{what}: notrun {why}")
    (out / "summary.txt").write_text("\n".join(lines) + "\n")
    print("\n".join(lines))
    say(f"{failures} failed; results in {out}")
    return min(failures, 100)


# ---- main -------------------------------------------------------------------

def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("what", choices=["build", "stage", "run", "summary", "all"])
    parser.add_argument("--out", default=os.environ.get("FTU_OUT", str(REPO / "out" / "ftu")))
    parser.add_argument("--platforms", default=",".join(RUN_PLATFORMS))
    parser.add_argument("--native", action="store_true", help="build media-player-video's daemon on each system (build-native.py)")
    parser.add_argument("--systems", default="desk,arch,fbsd,w11,mac")
    parser.add_argument("--methods", default="package,script")
    parser.add_argument("--apps", default="", help="only these apps (default: all built)")
    parser.add_argument("--cef", help="the fat GUI's runtime for linux/amd64 (self-release.sh --cef)")
    parser.add_argument("--site-url", help="run: the live site (https), instead of the staged one")
    parser.add_argument("--suite-url", help="run, with --site-url: the apps' registry (the fallback when the directory does not list it)")
    parser.add_argument("--inside", help=argparse.SUPPRESS)
    parser.add_argument("--inside-mac", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if args.site_url:
        if not args.suite_url:
            parser.error("--site-url needs --suite-url")
        LIVE.update(site=args.site_url.rstrip("/"), suite=args.suite_url.rstrip("/"))
    out = Path(args.out).resolve()
    out.mkdir(parents=True, exist_ok=True)
    platforms = args.platforms.split(",")
    apps = [a for a in args.apps.split(",") if a]
    if args.inside:
        system, method = args.inside.split(":")
        inside(out, system, method, apps)
        return 0
    if args.what in ("build", "all"):
        build(out, platforms, args.native)
    if args.what in ("stage", "all"):
        stage(out, platforms, args.cef)
    if args.what in ("run", "all"):
        for system in args.systems.split(","):
            for method in args.methods.split(","):
                run_system(out, system, method, apps)
    if args.what in ("summary", "all", "run"):
        return summary(out)
    return 0


if __name__ == "__main__":
    sys.exit(main())
