"""appkatalog's smoke in the desktop VM (milestone 1: no UIs yet).

A person's day with appkatalog, nothing reaching the internet: a
publisher's keys, two releases of a fixture app (a shell script with a
menu entry and an icon) and a company's static registry, all made with
appkatalog-packager in the VM; the daemon in a fresh home; the CLI (and
its second name, appk) adding the registry by its root key, installing
with the keys the registry vouches for pinned (the proof location is out of
reach: every https request goes to a dead proxy), running the app
through its shim, finding its menu entry and icon,
updating, switching back and forth, pinning a version in a folder, then
the attacks it must refuse (a rolled-back index, an archive that is not
the one signed, a manifest that is not the one the index pins) and the
removal with the app's data.
"""

import json
import os
import struct
import subprocess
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


def release(s, work, version, seq):
    """Builds and signs a release of the fixture app; its out folder."""
    src = work / "hello"
    (src / "dist/linux-amd64/bin").mkdir(parents=True, exist_ok=True)
    (src / "art").mkdir(exist_ok=True)
    (src / "art/icon.png").write_bytes(icon_png())
    script = src / "dist/linux-amd64/bin/hello"
    script.write_text(f'#!/bin/sh\necho "hello {version} $*"\n')
    script.chmod(0o755)
    source = {
        "kind": "appkatalog/source", "schema": 1, "app": APP,
        "publisher": {"name": {"en": "Example"}, "url": "https://example.com"},
        "title": {"en": "Hello", "de": "Hallo"}, "summary": {"en": "Says hello"},
        "channels": ["stable", "beta"], "platforms": ["linux/amd64"], "dist": "dist/{os}-{arch}",
        "format": {"*": "tar.xz"},
        "commands": [{"name": "hello", "main": True, "path": {"linux": "bin/hello"},
                      "menu": {"title": {"en": "Hello", "de": "Hallo"}, "comment": {"en": "Says hello"},
                               "icon": "icon", "categories": ["Utility"]}}],
        "media": {"icon": "art/icon.png"},
        "permissions": ["files-home"],
        "data": {"*": ["{home}/.config/hello"]},
    }
    (src / "appkatalog-app.json").write_text(json.dumps(source, indent=1))
    packager(s, src, "check", ".")
    packager(s, src, "build", "--version", version, "--seq", str(seq), ".")
    packager(s, src, "sign", "--key", str(work / "keys/publisher.key"), f"out/{version}")
    return src / "out" / version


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
        packager(s, work, "registry", "init", str(registry), "--id", "test.example", "--url", url, "--name", "Test registry")
        packager(s, work, "registry", "keyring", str(registry), "--root", str(keys / "root.key"),
                 "--index", public["index"], "--approval", public["approval"])
        out = release(s, work, "1.0", 1)
        packager(s, work, "registry", "add", str(registry), str(out), "--proof", str(keys / "proof.json"), "--host")
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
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
        s.check(f'Exec="{home.folder}/.appkatalog/bin/hello"' in text, "Exec is the shim", text)
        s.check("Name=Hello" in text and "Name[de]=Hallo" in text, "the title and its translation", text)
        s.check("Icon=appkatalog-example-com-hello" in text, "the icon named", text)
        for size in (48, 64, 128, 256):
            icon = home.folder / f".local/share/icons/hicolor/{size}x{size}/apps/appkatalog-example-com-hello.png"
            s.check(icon.exists() and icon.read_bytes()[:8] == b"\x89PNG\r\n\x1a\n", f"the {size}px icon", str(icon))
        validate = subprocess.run(["sh", "-c", f"command -v desktop-file-validate >/dev/null && desktop-file-validate '{entry}' || true"],
                                  capture_output=True, text=True, timeout=30)
        s.check(validate.stdout.strip() == "" , "desktop-file-validate finds nothing", validate.stdout)

    with s.step("an update, then a switch back and forth"):
        out = release(s, work, "2.0", 2)
        packager(s, work, "registry", "add", str(registry), str(out), "--host")
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
        run(s, home, ["appkatalog", "registry", "refresh"])
        updates = run(s, home, ["appkatalog", "list", "--updates"])
        s.check("2.0" in updates, "2.0 offered", updates)
        run(s, home, ["appkatalog", "update", "--all"])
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
        run(s, home, ["appkatalog", "pin", "hello", "1.0", "--dir", str(site)])
        s.check(run(s, home, ["hello"], cwd=site / "src").strip() == "hello 1.0", "in the pinned folder: 1.0")
        s.check(run(s, home, ["hello"]).strip() == "hello 2.0", "elsewhere: 2.0")
        s.check(run(s, home, ["hello"], cwd=site, env={"APPKATALOG_PINS": "off"}).strip() == "hello 2.0", "APPKATALOG_PINS=off")
        pins = run(s, home, ["appkatalog", "pins"])
        s.check(str(site) in pins, "the pin listed", pins)
        run(s, home, ["appkatalog", "unpin", "hello", "--dir", str(site)])
        s.check(not (site / ".appkatalog-pins").exists(), "the pin file gone after the last unpin")

    with s.step("attacks refused: a rolled-back index, an archive not the one signed, a manifest not the one pinned"):
        old = (registry / "index.json").read_bytes()
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
        run(s, home, ["appkatalog", "registry", "refresh"])
        (registry / "index.json").write_bytes(old)
        rolled = run(s, home, ["appkatalog", "registry", "refresh"], code=1)
        s.check("rollback" in rolled, "the older index refused as a rollback", rolled)
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
        run(s, home, ["appkatalog", "registry", "refresh"])
        out = release(s, work, "3.0", 3)
        packager(s, work, "registry", "add", str(registry), str(out), "--host")
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
        run(s, home, ["appkatalog", "registry", "refresh"])
        archive = registry / "files/example.com/hello/3.0/hello-3.0-linux-amd64.tar.xz"
        data = bytearray(archive.read_bytes())
        data[len(data) // 2] ^= 0xFF
        archive.write_bytes(bytes(data))
        tampered = run(s, home, ["appkatalog", "install", f"{APP}@3.0"], code=4)
        s.check("signed" in tampered, "the archive refused", tampered)
        s.check(not (home.folder / ".appkatalog/apps/example.com/hello/3.0").exists(), "no 3.0 folder left")
        index = json.loads((registry / "index.json").read_text())
        pinned = registry / index["signed"]["apps"][0]["manifest"]["path"]
        good = pinned.read_bytes()
        pinned.write_bytes(good.replace(b'"bin/hello"', b'"bin/sh"'))
        run(s, home, ["appkatalog", "registry", "remove", "test.example"])
        added = run(s, home, ["appkatalog", "registry", "add", url, "--key", root_key], code=1)
        s.check("SHA-256" in added, "a manifest not matching the index's hash refused", added)
        pinned.write_bytes(good)
        run(s, home, ["appkatalog", "registry", "add", url, "--key", root_key])
        s.check(run(s, home, ["hello"]).strip() == "hello 2.0", "the installed app still runs")

    with s.step("remove a version, then the app and its data"):
        data_folder = home.folder / ".config/hello"
        data_folder.mkdir(parents=True, exist_ok=True)
        (data_folder / "settings").write_text("x")
        run(s, home, ["appkatalog", "remove", f"{APP}@1.0"])
        s.check(not (home.folder / ".appkatalog/apps/example.com/hello/1.0").exists(), "1.0's folder gone")
        run(s, home, ["appkatalog", "remove", APP, "--data"])
        for gone in (data_folder, entry, home.folder / ".appkatalog/bin/hello", home.folder / ".appkatalog/apps/example.com"):
            s.check(not gone.exists(), f"{gone} gone")
        listed = run(s, home, ["appkatalog", "list", "--installed", "--json"])
        s.check(json.loads(listed)["apps"] == [], "nothing installed", listed)
