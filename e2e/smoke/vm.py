"""appkatalog's smoke in the desktop VM (milestone 2: the CLI and the UIs).

A person's day with appkatalog, nothing reaching the internet (every
https request goes to a dead proxy): a publisher's keys, releases of two
fixture apps (hello: a shell script with a menu entry, an icon,
screenshots and a description; greet: a larger one) and a company's
static registry, all made with appkatalog-packager in the VM; the daemon
in a fresh home; the CLI (and appk) adding the registry by its root key,
installing with the keys the registry vouches for (the proof location is
out of reach), running the app through its shim, its menu entry and
icon; then the terminal UI (vm_tui.py: the update, details, make active,
Settings, Alt+X), the CLI's switch and folder pin, the web UI in
Chromium by its launch link (vm_wui.py: install with live progress,
Update, Update all, details, make active, Settings, the keys), the GUI
(vm_gui.py: desktop-web fat, its own title bar, the keys), the
attacks the daemon must refuse, the removal with the app's data, and
the store (vm_store.py: appkatalog-registry over TLS from a test CA,
publish, a curator's approve in Chromium, install, badge, yank), the
fleet (vm_fleet.py) and a branded edition (vm_brand.py: its locked
registry, the WUI and the GUI showing the brand).
"""

import json
import os
import struct
import subprocess
import sys
import zlib

PUBLISHER = "example.com"
# nothing reaches the internet: every http(s) request goes to a dead proxy
OFFLINE = {"HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": ""}
APP = "example.com/hello"


def run(s, home, args, cwd=None, code=0, env=None):
    """A program as the person runs it: the shims first on PATH; its
    output, or the step fails on another exit code."""
    environment = s._env(home, dict(OFFLINE, **(env or {})))
    environment["PATH"] = f"{home.folder}/.appkatalog/bin:{environment['PATH']}"
    program = args[0] if "/" in args[0] else (str(s.bins / args[0]) if (s.bins / args[0]).exists() else args[0])
    done = subprocess.run([program, *args[1:]], capture_output=True, text=True, env=environment,
                          cwd=str(cwd or home.folder), timeout=120)
    output = done.stdout + done.stderr
    s.note(f"$ {' '.join(args)}  (exit {done.returncode})\n{output.strip()[-600:]}")
    if code is not None and done.returncode != code:
        raise AssertionError(f"{' '.join(args)}: exit {done.returncode}, want {code}: {output[-500:]}")
    return output


def packager(s, work, *args):
    done = subprocess.run([str(s.bins / "appkatalog-packager"), *args], capture_output=True, text=True, cwd=str(work), timeout=120)
    if done.returncode != 0:
        raise AssertionError(f"appkatalog-packager {' '.join(args)}: exit {done.returncode}: {(done.stdout + done.stderr)[-500:]}")
    return done.stdout


def icon_png(size=64):
    """A red square, as a PNG."""
    raw = b"".join(b"\x00" + bytes((200, 60, 60, 255)) * size for _ in range(size))

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xffffffff)
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def shot_png(width, height, shade):
    """A picture of one blue-grey, as a PNG."""
    raw = b"".join(b"\x00" + bytes((shade, shade, 200, 255)) * width for _ in range(height))

    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xffffffff)
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def release(s, work, version, seq, name="hello", big=0):
    """Builds and signs a release of a fixture app (hello, or greet with
    big bytes of noise in it, so that its download takes a while); its
    out folder."""
    src = work / name
    (src / "dist/linux-amd64/bin").mkdir(parents=True, exist_ok=True)
    (src / "art").mkdir(exist_ok=True)
    (src / "art/icon.png").write_bytes(icon_png())
    script = src / f"dist/linux-amd64/bin/{name}"
    script.write_text(f'#!/bin/sh\necho "{name} {version} $*"\n')
    script.chmod(0o755)
    if big:
        (src / "dist/linux-amd64/share").mkdir(parents=True, exist_ok=True)
        (src / "dist/linux-amd64/share/noise").write_bytes(os.urandom(big))
    title = {"hello": {"en": "Hello", "de": "Hallo"}, "greet": {"en": "Greet"}}[name]
    source = {
        "kind": "appkatalog/source", "schema": 1, "app": f"{PUBLISHER}/{name}",
        "publisher": {"name": {"en": "Example"}, "url": "https://example.com"},
        "title": title, "summary": {"en": f"Says {name}"},
        "channels": ["stable", "beta"], "platforms": ["linux/amd64"], "dist": "dist/{os}-{arch}",
        "format": {"*": "tar.xz"},
        "commands": [{"name": name, "main": True, "path": {"linux": f"bin/{name}"},
                      "menu": {"title": title, "comment": {"en": f"Says {name}"},
                               "icon": "icon", "categories": ["Utility"]}}],
        "media": {"icon": "art/icon.png"},
        "permissions": ["files-home"],
        "data": {"*": [f"{{home}}/.config/{name}"]},
    }
    if name == "greet":
        # the first install's questions (spec 6.4)
        source["commands"][0]["opens"] = {"file_types": [{"mime": "application/x-greet", "extensions": ["greet"],
                                                          "description": {"en": "Greetings"}, "default": "ask"}]}
        source["commands"][0]["autostart"] = {"args": ["--quiet"], "ask": True}
        # no icon: the UIs draw its initials on a gradient its ID picks
        del source["media"]["icon"]
        del source["commands"][0]["menu"]["icon"]
    if name == "hello":
        shots = []
        # a small one, one the window's width, a large one: each at its own
        # size, the large made smaller to fit (the owner, 2026-11-25)
        for index, (shade, size) in enumerate(((70, (240, 150)), (150, (480, 300)), (210, (1600, 900)))):
            (src / f"art/shot-{index + 1}.png").write_bytes(shot_png(*size, shade))
            shots.append({"file": f"art/shot-{index + 1}.png", "caption": {"en": f"Screen {index + 1}"}})
        source["media"]["screenshots"] = shots
        source["description"] = {"en": "# Hello\n\nSays **hello** to whoever runs it.\n\n- one line\n- no dependencies\n\n[Home](https://example.com)"}
        source["permissions"] = ["network", "files-home"]
        # a licence of its own with its text's URL, and a link: the details
        # show "The Free License" and each URL with its open button
        source["license"] = {"spdx": "LicenseRef-The-Free-License", "url": "https://example.com/license"}
        source["links"] = {"source": "https://example.com/src/hello"}
        # a changelog for 2.1 and 2.2 alone: Versions shows an info icon
        # for those two, none for the others (the release's optional notes)
        (src / "CHANGELOG.md").write_text("# Changelog\n\n## 2.2\n\n- Says hello faster.\n\n## 2.1\n\n- Says hello in **bold**.\n")
        if version in ("2.1", "2.2"):
            source["notes"] = {"from": "CHANGELOG.md"}
    (src / "appkatalog-app.json").write_text(json.dumps(source, indent=1))
    packager(s, src, "check", ".")
    packager(s, src, "build", "--version", version, "--seq", str(seq), ".")
    packager(s, src, "sign", "--key", str(work / "keys/publisher.key"), f"out/{version}")
    return src / "out" / version


def publish(s, work, registry, keys, *outs, proof=None):
    """Adds releases to the registry and signs a new index."""
    for out in outs:
        args = ["registry", "add", str(registry), str(out), "--host"]
        if proof:
            args += ["--proof", str(proof)]
        packager(s, work, *args)
    packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))


def smoke(s):
    home = s.home("me")
    work = s.out / "work"
    keys = work / "keys"
    registry = work / "registry"
    url = f"file://{registry}/"
    publisher_key = root_key = ""

    with s.step("fixtures: keys, a release and a static registry made with appkatalog-packager", critical=True, timeout=180):
        keys.mkdir(parents=True, exist_ok=True)
        printed = packager(s, work, "key", "new", "--out", str(keys / "publisher.key"), "--publisher", PUBLISHER,
                           "--name", "Example", "--url", "https://example.com")
        publisher_key = printed.splitlines()[0].strip()
        (keys / "proof.json").write_text(printed[printed.index("{"):])
        public = {}
        for name in ("root", "index", "approval"):
            public[name] = packager(s, work, "key", "new", "--out", str(keys / f"{name}.key")).splitlines()[0].strip()
        root_key = public["root"]
        packager(s, work, "registry", "init", str(registry), "test.example", "--url", url, "--name", "Test registry")
        packager(s, work, "registry", "keyring", str(registry), "--root", str(keys / "root.key"),
                 "--index", public["index"], "--approval", public["approval"])
        publish(s, work, registry, keys, release(s, work, "1.0", 1), proof=keys / "proof.json")
        packager(s, work, "registry", "check", str(registry), "--root", root_key, "--files", "--proof", str(keys / "proof.json"))

    with s.step("the daemon starts", critical=True):
        s.program("daemon", "appkatalogd", home=home, env=OFFLINE)
        s.wait_file(s.session.runtime / "appkatalog" / "appkatalogd.sock")

    with s.step("the registry is added by its root key", critical=True):
        run(s, home, ["appkatalog", "registry", "add", url, "--key", root_key])
        listed = run(s, home, ["appk", "list"])
        s.check(APP in listed and "not installed" in listed, "the app listed, not installed", listed)

    with s.step("install (the publisher's keys as the registry vouches for them), then run through the shim", critical=True):
        installed = run(s, home, ["appkatalog", "install", "hello"])
        s.check("vouches for" in installed, "the registry's vouch used, said", installed)
        trust = run(s, home, ["appkatalog", "trust", "list"])
        s.check("vouched by test.example" in trust, "the pin says who vouched", trust)
        run(s, home, ["appkatalog", "trust", "accept", PUBLISHER, publisher_key])  # by hand: an extra, still accepted
        output = run(s, home, ["hello", "there"])
        s.check(output.strip() == "hello 1.0 there", "the shim runs 1.0", output)
        run(s, home, ["appkatalog", "install", APP], code=3)

    entry = home.folder / ".local/share/applications/appkatalog-example-com-hello-hello.desktop"
    with s.step("the menu entry and its icon"):
        text = entry.read_text()
        s.check(f'Exec={home.folder}/.appkatalog/bin/hello' in text, "Exec is the shim", text)
        s.check("Name=Hello" in text and "Name[de]=Hallo" in text, "the title and its translation", text)
        s.check("Icon=appkatalog-example-com-hello-hello" in text, "the icon named", text)
        for size in (16, 48, 64):  # system-desktop-entries makes none larger than the icon (the fixture's is 64)
            icon = home.folder / f".local/share/icons/hicolor/{size}x{size}/apps/appkatalog-example-com-hello-hello.png"
            s.check(icon.exists() and icon.read_bytes()[:8] == b"\x89PNG\r\n\x1a\n", f"the {size}px icon", str(icon))
        validate = subprocess.run(["sh", "-c", f"command -v desktop-file-validate >/dev/null && desktop-file-validate '{entry}' || true"],
                                  capture_output=True, text=True, timeout=30)
        s.check(validate.stdout.strip() == "" , "desktop-file-validate finds nothing", validate.stdout)

    with s.step("2.0 published: an update waits", critical=True):
        publish(s, work, registry, keys, release(s, work, "2.0", 2))
        run(s, home, ["appkatalog", "registry", "refresh"])
        updates = run(s, home, ["appkatalog", "list", "--updates"])
        s.check("2.0" in updates, "2.0 offered", updates)

    sys.path.insert(0, str(s.smoke))
    from vm_tui import smoke_tui
    from vm_wui import smoke_wui
    from vm_gui import smoke_gui
    from vm_store import smoke_store
    from vm_fleet import smoke_fleet
    smoke_tui(s, home, APP)

    with s.step("the CLI: a switch back and forth"):
        s.check(run(s, home, ["hello"]).strip() == "hello 2.0", "the shim runs 2.0")
        held = run(s, home, ["appkatalog", "use", APP, "1.0"])
        s.check("held" in held, "an older version holds updates", held)
        s.check(run(s, home, ["hello"]).strip() == "hello 1.0", "the shim runs 1.0 after the switch")
        run(s, home, ["appkatalog", "use", APP, "2.0"])
        run(s, home, ["appkatalog", "policy", APP, "notify"])
        s.check(run(s, home, ["hello"]).strip() == "hello 2.0", "the shim runs 2.0 again")

    with s.step("a folder pin picks 1.0 there, the active 2.0 elsewhere"):
        site = home.folder / "site"
        (site / "src").mkdir(parents=True, exist_ok=True)
        run(s, home, ["appkatalog", "pin", "hello", "1.0", str(site)])
        s.check(run(s, home, ["hello"], cwd=site / "src").strip() == "hello 1.0", "in the pinned folder: 1.0")
        s.check(run(s, home, ["hello"]).strip() == "hello 2.0", "elsewhere: 2.0")
        s.check(run(s, home, ["hello"], cwd=site, env={"APPKATALOG_PINS": "off"}).strip() == "hello 2.0", "APPKATALOG_PINS=off")
        pins = run(s, home, ["appkatalog", "pins"])
        s.check(str(site) in pins, "the pin listed", pins)
        run(s, home, ["appkatalog", "unpin", "hello", str(site)])
        s.check(not (site / ".appkatalog-pins").exists(), "the pin file gone after the last unpin")

    active = smoke_wui(s, home, work, registry, keys, lambda *outs: publish(s, work, registry, keys, *outs), release, run, OFFLINE)
    active = smoke_gui(s, home, work, lambda *outs: publish(s, work, registry, keys, *outs), release, run, OFFLINE) or active
    from vm_gui import lay_out, smoke_gui_kwin
    smoke_gui_kwin(s, lay_out(s, folder="appkatalog-gui-kwin"), home)

    with s.step("attacks refused: a rolled-back index, an archive not the one signed, a manifest not the one pinned"):
        old = (registry / "index.json").read_bytes()
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
        run(s, home, ["appkatalog", "registry", "refresh"])
        (registry / "index.json").write_bytes(old)
        rolled = run(s, home, ["appkatalog", "registry", "refresh"], code=1)
        s.check("rollback" in rolled, "the older index refused as a rollback", rolled)
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
        run(s, home, ["appkatalog", "registry", "refresh"])
        publish(s, work, registry, keys, release(s, work, "3.0", 30))
        run(s, home, ["appkatalog", "registry", "refresh"])
        archive = registry / "files/example.com/hello/3.0/hello-3.0-linux-amd64.tar.xz"
        data = bytearray(archive.read_bytes())
        data[len(data) // 2] ^= 0xFF
        archive.write_bytes(bytes(data))
        tampered = run(s, home, ["appkatalog", "install", f"{APP}@3.0"], code=4)
        s.check("signed" in tampered, "the archive refused", tampered)
        s.check(not (home.folder / ".appkatalog/apps/example.com/hello/3.0").exists(), "no 3.0 folder left")
        index = json.loads((registry / "index.json").read_text())
        pinned = registry / next(a for a in index["signed"]["apps"] if a["id"] == APP)["manifest"]["path"]
        good = pinned.read_bytes()
        pinned.write_bytes(good.replace(b'"bin/hello"', b'"bin/sh"'))
        run(s, home, ["appkatalog", "registry", "remove", "test.example"])
        added = run(s, home, ["appkatalog", "registry", "add", url, "--key", root_key], code=1)
        s.check("SHA-256" in added, "a manifest not matching the index's hash refused", added)
        pinned.write_bytes(good)
        run(s, home, ["appkatalog", "registry", "add", url, "--key", root_key])
        s.check(run(s, home, ["hello"]).strip() == f"hello {active}", "the installed app still runs", active)

    with s.step("remove a version, then the app and its data"):
        data_folder = home.folder / ".config/hello"
        data_folder.mkdir(parents=True, exist_ok=True)
        (data_folder / "settings").write_text("x")
        run(s, home, ["appkatalog", "remove", f"{APP}@1.0"])
        s.check(not (home.folder / ".appkatalog/apps/example.com/hello/1.0").exists(), "1.0's folder gone")
        run(s, home, ["appkatalog", "remove", APP, "--data"])
        # greet went before the GUI (vm_gui.py: a row not installed)
        for gone in (data_folder, entry, home.folder / ".appkatalog/bin/hello", home.folder / ".appkatalog/apps/example.com"):
            s.check(not gone.exists(), f"{gone} gone")
        listed = run(s, home, ["appkatalog", "list", "--installed", "--json"])
        s.check(json.loads(listed)["apps"] == [], "nothing installed", listed)

    store_root = smoke_store(s, work, keys, icon_png, run, OFFLINE)
    smoke_fleet(s, work, keys, run, OFFLINE, store_root, root_key)
    from vm_brand import smoke_brand
    smoke_brand(s, work, keys, release, packager, run, OFFLINE)
