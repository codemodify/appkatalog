#!/usr/bin/env python3
"""The self-release check (the owner, 2026-11-25): what scripts/self-release.sh
stages, installed and updated the way users will, in goframework's VMs with
no network (vm.py lock --offline), for appkatalog's own edition and for a
branded one.

    python3 e2e/release/check.py [--vms desk,fbsd,w11] [--editions plain,brand] [--out DIR] [--cef DIR]

On this machine: throwaway keys per edition; for the branded one a test
brand (ACME Release, acme-release: its self_app acme.example/acme-apps, its
registry locked, its config signed by a throwaway brand key); then two
releases per VM and edition, A and B (B continuing A's registry), each
staged for the folder the VM serves it from (desk and fbsd
file:///var/tmp/ak-release/<edition>/site/, w11
file:///C:/ak-release/<edition>/site/: the readme's flat downloads at its
root, the registry at site/registry/; the plain edition as the live layout
of 2026-11-30: site/registry/ codemodify.net's registry, App Katalog's own
app in it, its publisher codemodify.net, the proof naming it; site/directory/
appkatalog.net's directory registry, no app, listing it, baked into appkatalogd
and added by the scripts, so the self-update finds B through the directory),
with only the VM's platform (desk
linux/amd64 with the fat GUI, fbsd freebsd/amd64, w11 windows/amd64); and two
bad copies of A's package (one byte changed; signed by another key).

Each VM runs inside a qemu-img snapshot of its overlay (made before,
restored and dropped after, under its lock), so it is left as found. In
each VM, for each edition: A's site pushed; the install phase (a fresh
install as curl | sh or irm | iex would run it: the OS package, then setup;
the programs, the service, PATH, the registry, the GUI; the bad copies
refused, nothing installed; a repair); B's site in its place; the update phase (the daemon updates itself
to B, the package's programs hand off); the remove phase (the package
removed). e2e/release/vm-unix.sh and
vm-windows.ps1 are the checks. Results in OUT/<vm>-<edition>-<phase>.txt and
OUT/summary.txt; the exit code is the failures' count. Never prints key
material.
"""

import argparse
import base64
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
TOOLS = Path.home() / "go/src/goframework.io/tools"
VM = TOOLS / "vm.py"
CAPPED = TOOLS / "capped.sh"
A, B = "2026.11.25", "2026.11.25.1"
TARGETS = {
    "desk": {"platform": "linux/amd64", "root": "/var/tmp/ak-release", "url": "file:///var/tmp/ak-release", "unix": True, "file": "linux-amd64.deb"},
    "fbsd": {"platform": "freebsd/amd64", "root": "/var/tmp/ak-release", "url": "file:///var/tmp/ak-release", "unix": True, "file": "freebsd-amd64.pkg"},
    "arch": {"platform": "linux/amd64", "root": "/var/tmp/ak-release", "url": "file:///var/tmp/ak-release", "unix": True, "file": "linux-amd64.pkg.tar.zst",
             "stage_as": "desk"},  # the same platform and site as desk's: its stagings
    "w11": {"platform": "windows/amd64", "root": "C:\\ak-release", "url": "file:///C:/ak-release", "unix": False, "file": "windows-amd64.msi"},
}
# an edition: its own app, its packages', scripts' and CLI's name, its window's (and MSI product's) title
EDITIONS = {
    "plain": {"app": "codemodify.net/appkatalog", "package": "appkatalog", "title": "App Katalog"},
    "brand": {"app": "acme.example/acme-apps", "package": "acme-release", "title": "ACME Release"},
}


def say(text):
    print(f"check: {text}", flush=True)


def run(command, timeout=None, **kw):
    return subprocess.run(command, capture_output=True, text=True, errors="replace", timeout=timeout, **kw)


def vm_run(target, command, timeout=1800):
    return run([sys.executable, str(VM), "run", target, "--", command], timeout=timeout)


def vm_push(target, source, destination):
    done = run([sys.executable, str(VM), "push", target, str(source), destination], timeout=1800)
    if done.returncode != 0:
        raise RuntimeError(f"push to {target}: {done.stderr.strip()[-300:]}")


def powershell(target, script, timeout=600):
    encoded = base64.b64encode(script.encode("utf-16-le")).decode()
    return vm_run(target, f"powershell -NoProfile -NonInteractive -EncodedCommand {encoded}", timeout)


def base_url(target, edition):
    return f"{TARGETS[target]['url']}/{edition}/site/"


def make_keys(packager, keys, publisher, name):
    """Throwaway keys, as self-release.sh --new-keys makes them (their public
    parts in *.pub, the secret files 0600, nothing printed); publisher None:
    a registry's keys only (appkatalog.net's directory publishes nothing)."""
    if (keys / "root.key").exists() and (publisher is None or (keys / "publisher.key").exists()):
        return
    if keys.exists():
        shutil.rmtree(keys)
    keys.mkdir(parents=True)
    os.chmod(keys, 0o700)
    if publisher:
        made = run([packager, "key", "new", "--out", "publisher.key", "--publisher", publisher, "--name", name,
                    "--url", f"https://{publisher}"], cwd=keys)
        (keys / "publisher.pub").write_text(made.stdout.splitlines()[0] + "\n")
        (keys / "proof.json").write_text(made.stdout[made.stdout.index("{"):])
    for each in ("root", "index", "approval"):
        made = run([packager, "key", "new", "--out", f"{each}.key"], cwd=keys)
        (keys / f"{each}.pub").write_text(made.stdout.splitlines()[0] + "\n")


def make_brand(packager, out, target, keys):
    """The test brand for target: its registry at the target's brand site, locked,
    its root key the brand keys' root.pub; its config signed."""
    folder = out / "brands" / target
    if (folder / "config.signed.json").exists():
        return folder
    if folder.exists():
        shutil.rmtree(folder)
    folder.parent.mkdir(parents=True, exist_ok=True)
    brand_keys = out / "brand-key"
    if not (brand_keys / "brand.key").exists():
        brand_keys.mkdir(parents=True, exist_ok=True)
        made = run([packager, "key", "new", "--out", "brand.key"], cwd=brand_keys)
        (brand_keys / "brand.pub").write_text(made.stdout.splitlines()[0] + "\n")
    done = run([packager, "brand", "init", str(folder), "acme-release", "--name", "ACME Release",
                "--key", (brand_keys / "brand.pub").read_text().strip()])
    if done.returncode != 0:
        raise RuntimeError(f"brand init: {done.stderr[-300:]}")
    brand = json.loads((folder / "brand.json").read_text())
    brand["self_app"] = EDITIONS["brand"]["app"]
    shutil.copy(REPO / "e2e/smoke/brand/logo.png", folder / "logo.png")  # its icons in the packages
    brand["logo"] = "logo.png"
    (folder / "brand.json").write_text(json.dumps(brand, indent="\t") + "\n")
    root_id, root_public = (keys / "root.pub").read_text().strip().split(":", 1)
    config = json.loads((folder / "config.json").read_text())
    config["registries"] = [{"id": "acme.example", "url": base_url(target, "brand") + "registry/",
                             "root": {"id": root_id, "public": root_public}, "locked": True}]
    config["user_registries"] = False
    (folder / "config.json").write_text(json.dumps(config, indent="\t") + "\n")
    done = run([packager, "brand", "sign-config", str(folder), "--key", str(brand_keys / "brand.key")])
    if done.returncode != 0:
        raise RuntimeError(f"brand sign-config: {done.stderr[-300:]}")
    return folder


def stage(out, packager, target, edition, version, cef, previous=None):
    """scripts/self-release.sh for target's platform and site: OUT/<target>/<edition>/<version>."""
    spec = TARGETS[target]
    target = spec.get("stage_as", target)
    folder = out / target / edition
    if (folder / version).exists():
        return folder / version
    keys = out / f"keys-{edition}"
    base = base_url(target, edition)
    command = ["sh", str(REPO / "scripts/self-release.sh"), "--version", version, "--keys", str(keys), "--out", str(folder),
               "--platforms", spec["platform"], "--base-url", base]
    if edition == "brand":
        command += ["--brand", str(make_brand(packager, out, target, keys))]
    else:
        # codemodify.net's registry (keys-plain: its publisher key and its registry's) made first,
        # its proof naming it; the directory (appkatalog.net's, keys-directory) baked in
        publisher = plain_registry(out, packager, folder, keys, base)
        command += ["--publisher-keys", str(publisher), "--directory-keys", str(out / "keys-directory"),
                    "--directory-url", base + "directory/"]
        if not previous:
            command += ["--from", str(folder / "pre")]
    if spec["platform"] == "linux/amd64" and cef:
        command += ["--cef", str(cef)]
    if previous:
        command += ["--from", str(previous)]
    say(f"staging {edition} {version} for {target}")
    done = run(command, timeout=3600)
    (out / f"stage-{target}-{edition}-{version}.log").write_text(done.stdout + done.stderr)
    if done.returncode != 0:
        raise RuntimeError(f"self-release.sh for {target} {edition} {version}: {(done.stdout + done.stderr).strip()[-600:]}")
    return folder / version


def plain_registry(out, packager, folder, keys, base):
    """The plain edition's registry for a site, made once (init, keyring:
    codemodify.net's, at base/registry/), and the publisher's keys with the
    proof naming it (folder/publisher, self-release.sh's --publisher-keys)."""
    publisher = folder / "publisher"
    if (publisher / "proof.json").exists():
        return publisher
    for each in (folder / "pre", publisher):
        if each.exists():
            shutil.rmtree(each)
    folder.mkdir(parents=True, exist_ok=True)
    registry = folder / "pre" / "registry"
    for command in (["registry", "init", str(registry), "codemodify.net", "--url", base + "registry/", "--name", "codemodify (release check)"],
                    ["registry", "keyring", str(registry), "--root", str(keys / "root.key"), "--index", (keys / "index.pub").read_text().strip(),
                     "--approval", (keys / "approval.pub").read_text().strip()]):
        done = run([packager, *command])
        if done.returncode != 0:
            raise RuntimeError(f"registry {command[1]}: {(done.stdout + done.stderr).strip()[-300:]}")
    publisher.mkdir(mode=0o700)
    for name in ("publisher.key", "publisher.pub", "proof.json"):
        shutil.copy2(keys / name, publisher / name)
    done = run([packager, "registry", "proof", str(registry), "--proof", str(publisher / "proof.json")])
    if done.returncode != 0:
        raise RuntimeError(f"registry proof: {(done.stdout + done.stderr).strip()[-300:]}")
    return publisher


def directory(out, packager, release, base, into):
    """appkatalog.net's directory registry for a site (base/directory/): no
    app, its listing of the plain edition's registry (base/registry/), checked
    from release's copy."""
    keys = out / "keys-directory"
    if into.exists():
        shutil.rmtree(into)
    proof = release.parent / "publisher" / "proof.json"
    for command in (["registry", "init", str(into), "appkatalog.net", "--url", base + "directory/", "--name", "appkatalog.net (release check)"],
                    ["registry", "keyring", str(into), "--root", str(keys / "root.key"), "--index", (keys / "index.pub").read_text().strip(),
                     "--approval", (keys / "approval.pub").read_text().strip()],
                    ["registry", "directory-add", str(into), base + "registry/", "--proof", str(proof), "--from", f"file://{release / 'registry'}/"],
                    ["registry", "build", str(into), "--index-key", str(keys / "index.key")]):
        done = run([packager, *command])
        if done.returncode != 0:
            raise RuntimeError(f"the directory's registry {command[1]}: {(done.stdout + done.stderr).strip()[-300:]}")
    return into


def site(release, into, keep=None, listing=None):
    """A staged release as its site serves it: downloads/ at the root, registry/
    beside; of the downloads only those named in keep (the VM's script and
    package, latest names: the VM's disk is small), else all."""
    if into.exists():
        shutil.rmtree(into)
    if keep is None:
        shutil.copytree(release / "downloads", into)
    else:
        into.mkdir(parents=True)
        for name in keep:
            for suffix in ("", ".sha256", ".ed25519"):
                shutil.copy(release / "downloads" / (name + suffix), into / (name + suffix))
    shutil.copytree(release / "registry", into / "registry")
    shutil.copytree(release / "well-known", into / ".well-known")
    if listing:
        shutil.copytree(listing, into / "directory")


def bad_copies(release, packager, other_key, out, file_name):
    """site-bad/ (the package one byte changed, its .sha256 and .ed25519 as they
    were) and site-badsig/ (the package as it was, signed by another key)."""
    archive = release / "downloads" / file_name
    for name in ("site-bad", "site-badsig"):
        folder = out / name
        if folder.exists():
            shutil.rmtree(folder)
        folder.mkdir(parents=True)
        for suffix in ("", ".sha256", ".ed25519"):
            shutil.copy(str(archive) + suffix, folder / (archive.name + suffix))
    damaged = out / "site-bad" / archive.name
    data = bytearray(damaged.read_bytes())
    data[len(data) // 2] ^= 0xFF
    damaged.write_bytes(bytes(data))
    done = run([packager, "download-sign", str(out / "site-badsig" / archive.name), "--key", str(other_key)])
    if done.returncode != 0:
        raise RuntimeError(f"signing with another key: {done.stderr.strip()[-300:]}")


def tar_folder(folder, into):
    with tarfile.open(into, "w") as tar:
        for child in sorted(folder.iterdir()):
            tar.add(child, child.name)


def unix_phase(target, edition, phase, log):
    spec, ed = TARGETS[target], EDITIONS[edition]
    done = vm_run(target, f"sh {spec['root']}/vm-unix.sh {phase} {A} {B} {spec['root']}/{edition} {ed['app']} {ed['package']} '{ed['title']}'",
                  timeout=1800)
    log.write_text(done.stdout + done.stderr)


def windows_phase(target, edition, phase, log):
    """vm-windows.ps1 in Administrator's desktop session (a scheduled task,
    as goframework's vm-tests.py runs tests there), waited for."""
    spec, ed = TARGETS[target], EDITIONS[edition]
    here = f"{spec['root']}\\{edition}"
    task = f"ak-release-{edition}-{phase}"
    script = f"""$ProgressPreference = 'SilentlyContinue'
Remove-Item '{here}\\results-{phase}.txt' -ErrorAction SilentlyContinue
$action = New-ScheduledTaskAction -Execute 'powershell.exe' -Argument '-NoProfile -ExecutionPolicy Bypass -File {spec['root']}\\vm-windows.ps1 -Phase {phase} -A {A} -B {B} -Here {here} -App {ed['app']} -Package {ed['package']} -Title "{ed['title']}"'
$principal = New-ScheduledTaskPrincipal -UserId 'Administrator' -LogonType Interactive -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Hours 2)
Register-ScheduledTask -TaskName '{task}' -Action $action -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName '{task}'
'started'
"""
    started = powershell(target, script)
    if "started" not in started.stdout:
        log.write_text(f"FAIL the task did not start: {(started.stdout + started.stderr).strip()[-400:]}\n")
        return
    deadline = time.time() + 1500
    text = ""
    while time.time() < deadline:
        time.sleep(10)
        text = vm_run(target, f"type {here}\\results-{phase}.txt", timeout=120).stdout
        if text.strip().endswith("done"):
            break
    else:
        text += "FAIL the phase did not end in 25 minutes\n"
    powershell(target, f"Unregister-ScheduledTask -TaskName '{task}' -Confirm:$false")
    log.write_text(text)


def prepare(target, out, packager, editions, cef, other_key):
    """The stagings and the bundles the VM gets, per edition."""
    spec = TARGETS[target]
    for edition in editions:
        release_a = stage(out, packager, target, edition, A, cef)
        release_b = stage(out, packager, target, edition, B, cef, previous=release_a)
        bundle = out / "bundles" / target / edition
        if bundle.exists():
            shutil.rmtree(bundle)
        bundle.mkdir(parents=True)
        package = EDITIONS[edition]["package"]
        keep = [f"{package}.{'sh' if spec['unix'] else 'ps1'}", f"{package}-{spec['file']}"]
        listing = None
        if edition == "plain":
            base = base_url(spec.get("stage_as", target), edition)
            listing = directory(out, packager, release_a, base, release_a.parent / "directory")
        site(release_a, bundle / "site", keep, listing)
        bad_copies(release_a, packager, other_key, bundle, f"{EDITIONS[edition]['package']}-{spec['file']}")
        site(release_b, out / "bundles" / target / f"{edition}-site-b", keep, listing)
    shutil.copy(HERE / ("vm-unix.sh" if spec["unix"] else "vm-windows.ps1"), out / "bundles" / target)
    if not spec["unix"]:
        shutil.copy(HERE / "ed25519-test.ps1", out / "bundles" / target)


VM_CACHE = Path.home() / ".cache/goframework-vm"


def vm_snapshot(target, action):
    """qemu-img snapshot "release-check" of target's overlay (the VM stopped):
    made before the phases, restored and dropped after, so that nothing this
    check does stays in the VM (a Windows profile's App Katalog state, its
    registries file:///C:/ak-release, leaked into later gates once)."""
    flag = {"make": "-c", "restore": "-a", "drop": "-d"}[action]
    done = run(["qemu-img", "snapshot", flag, "release-check", str(VM_CACHE / "instances" / target / "overlay.qcow2")], timeout=1800)
    if done.returncode != 0 and action != "drop":
        raise RuntimeError(f"qemu-img snapshot {flag} {target}: {done.stderr.strip()[-300:]}")


def vm_running(target):
    for line in run([sys.executable, str(VM), "list"], timeout=120).stdout.splitlines():
        parts = line.split("\t")
        if parts and parts[0] == target:
            return len(parts) > 3 and parts[3] == "running"
    return False


def inside(target, out, editions):
    """Under the VM's lock (vm.py lock --no-start): the VM stopped, its overlay
    snapshotted, started offline for the phases, then stopped and the snapshot
    restored and dropped; left as found."""
    was = vm_running(target)
    if was:
        run([sys.executable, str(VM), "stop", target], timeout=900)
    vm_snapshot(target, "make")
    try:
        done = run([str(CAPPED), "-m", "8G", sys.executable, str(VM), "start", target, "--offline"], timeout=1200)
        if done.returncode != 0:
            raise RuntimeError(f"vm.py start {target} --offline: {(done.stdout + done.stderr).strip()[-300:]}")
        phases(target, out, editions)
    finally:
        run([sys.executable, str(VM), "stop", target], timeout=900)
        vm_snapshot(target, "restore")
        vm_snapshot(target, "drop")
        if was:
            run([str(CAPPED), "-m", "8G", sys.executable, str(VM), "start", target], timeout=1200)


def phases(target, out, editions):
    """The VM offline: push and run the phases."""
    spec = TARGETS[target]
    root = spec["root"]
    bundles = out / "bundles" / target
    if spec["unix"]:
        vm_run(target, f"rm -rf {root} && mkdir -p {root}")
        vm_push(target, bundles / "vm-unix.sh", f"{root}/vm-unix.sh")
    else:
        powershell(target, f"Remove-Item -Recurse -Force {root} -ErrorAction SilentlyContinue; New-Item -ItemType Directory {root} | Out-Null")
        vm_push(target, bundles / "vm-windows.ps1", "C:/ak-release/vm-windows.ps1")
        vm_push(target, bundles / "ed25519-test.ps1", "C:/ak-release/ed25519-test.ps1")
    for edition in editions:
        tar_folder(bundles / edition, out / f"bundle-{target}-{edition}.tar")
        tar_folder(bundles / f"{edition}-site-b", out / f"site-b-{target}-{edition}.tar")
        log = lambda phase: out / f"{target}-{edition}-{phase}.txt"
        if spec["unix"]:
            here = f"{root}/{edition}"
            vm_run(target, f"mkdir -p {here}")
            vm_push(target, out / f"bundle-{target}-{edition}.tar", f"{here}/bundle.tar")
            vm_run(target, f"cd {here} && tar -xf bundle.tar && rm bundle.tar && chmod -R a+rX {root}")
            unix_phase(target, edition, "install", log("install"))
            vm_push(target, out / f"site-b-{target}-{edition}.tar", f"{here}/site-b.tar")
            # B's site in A's place
            vm_run(target, f"cd {here} && mv site site-a && mkdir site && tar -xf site-b.tar -C site && rm site-b.tar && chmod -R a+rX {root}")
            unix_phase(target, edition, "update", log("update"))
            unix_phase(target, edition, "remove", log("remove"))
            # the edition's folders and the test users' copies go: the VMs' disks are small
            vm_run(target, f"rm -rf {here} /home/ak-*/.appkatalog /home/ak-*/.data/appkatalog /root/.appkatalog /root/.data/appkatalog")
        else:
            here = f"{root}\\{edition}"
            vm_run(target, f"mkdir {here}")
            vm_push(target, out / f"bundle-{target}-{edition}.tar", f"C:/ak-release/{edition}/bundle.tar")
            vm_run(target, f"cd /d {here} && tar -xf bundle.tar && del bundle.tar")
            windows_phase(target, edition, "install", log("install"))
            vm_push(target, out / f"site-b-{target}-{edition}.tar", f"C:/ak-release/{edition}/site-b.tar")
            vm_run(target, f"cd /d {here} && move site site-a && mkdir site && tar -xf site-b.tar -C site && del site-b.tar")
            windows_phase(target, edition, "update", log("update"))
            windows_phase(target, edition, "remove", log("remove"))


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--vms", default="desk,fbsd,w11")
    parser.add_argument("--editions", default="plain,brand")
    parser.add_argument("--out", default=str(REPO / "out" / "release-check"))
    parser.add_argument("--cef", help="the fat GUI's runtime for linux/amd64 (self-release.sh --cef)")
    parser.add_argument("--inside", help=argparse.SUPPRESS)
    args = parser.parse_args()
    out = Path(args.out).resolve()
    editions = args.editions.split(",")
    if args.inside:
        inside(args.inside, out, editions)
        return 0
    out.mkdir(parents=True, exist_ok=True)
    packager_dir = out / "packager"
    packager_dir.mkdir(exist_ok=True)
    packager = str(packager_dir / "appkatalog-packager")
    done = run([str(CAPPED), "env", "-i", f"HOME={Path.home()}", f"PATH={os.environ['PATH']}", "GOPROXY=off", "GOMEMLIMIT=2GiB",
                "GOFLAGS=-p=4", "go", "build", "-o", packager, "./packager"], cwd=REPO)
    if done.returncode != 0:
        raise RuntimeError(done.stderr[-500:])
    other = out / "other-key"
    if not (other / "other.key").exists():
        other.mkdir(exist_ok=True)
        run([packager, "key", "new", "--out", str(other / "other.key")])
    # the plain edition: App Katalog's publisher and its registry are codemodify.net's; appkatalog.net
    # is only the directory, its registry's keys alone (the owner, 2026-11-29/30)
    make_keys(packager, out / "keys-plain", "codemodify.net", "codemodify")
    make_keys(packager, out / "keys-directory", None, "")
    make_keys(packager, out / "keys-brand", "acme.example", "ACME Release")
    failures = 0
    lines = []
    for target in args.vms.split(","):
        results = []
        try:
            prepare(target, out, packager, editions, args.cef, other / "other.key")
            say(f"{target}: offline, under its lock")
            lock = [sys.executable, str(VM), "lock", "--no-start", "--wait", "3600", target, "--", sys.executable,
                    str(Path(__file__).resolve()), "--inside", target, "--out", str(out), "--editions", args.editions]
            done = subprocess.run([str(CAPPED), "-m", "10G", *lock], timeout=10800)
            for edition in editions:
                for phase in ("install", "update", "remove"):
                    log = out / f"{target}-{edition}-{phase}.txt"
                    if log.exists():
                        results.append((f"{target} {edition}", phase, log.read_text()))
            if done.returncode != 0 and not results:
                results.append((target, "lock", f"FAIL vm.py lock exited {done.returncode}\n"))
        except Exception as error:  # a stage or a push failed: said, the next VM goes on
            results.append((target, "setup", f"FAIL {error}\n"))
        for name, phase, text in results:
            for line in text.splitlines():
                if line.startswith(("ok ", "FAIL", "note")):
                    lines.append(f"{name} {phase}: {line}")
                    failures += line.startswith("FAIL")
    (out / "summary.txt").write_text("\n".join(lines) + "\n")
    print("\n".join(lines))
    say(f"{failures} failed; results in {out}")
    return min(failures, 100)


if __name__ == "__main__":
    sys.exit(main())
