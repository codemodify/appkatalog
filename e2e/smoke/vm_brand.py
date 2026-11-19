"""A branded edition in the desktop VM (the owner, 2026-11-19), called by
vm.py at the end of the smoke.

The edition is built for the gate with the brandtest tag (smoke.json's
acme-* programs): ACME Test Apps, baked from e2e/smoke/brand (test keys
only): its accent #c03030, its logo a red square, no "powered by", one
locked registry (acme.test, at the URL baked into its signed config:
file:///var/tmp/gf-pretry-appkatalog/out/brand/registry/, its root the
test root key), users adding none, key changes refused.

The registry is made here with that root key and holds a release of
hello; the person's daemon is stopped and the branded one started for a
home of its own: it adds and locks its registry, refuses another and its
removal, installs hello; the branded WUI shows the brand's name, accent,
About, Locked and no Add registry; the branded fat GUI draws the brand's
logo in its title bar.
"""

import json
import subprocess
from pathlib import Path

BRAND = Path(__file__).resolve().parent / "brand"
OUT = Path("/var/tmp/gf-pretry-appkatalog/out")
URL = f"file://{OUT}/brand/registry/"
PORT = 50146
APP = "example.com/hello"
LOGO = (192, 48, 48)


def logo_pixels(png):
    """How many pixels of the logo's red a screenshot holds."""
    from vm_gui import pixels
    import struct
    width, height, depth, kind = struct.unpack(">IIBB", png[16:26])
    channels = {2: 3, 6: 4}.get(kind)
    if depth != 8 or channels is None:
        return -1
    data, stride, count = pixels(png), width * channels + 1, 0
    previous = bytearray(stride - 1)
    for y in range(height):
        line = bytearray(data[y * stride + 1:(y + 1) * stride])
        mode = data[y * stride]
        for i in range(len(line)):  # undo the PNG row filters
            left = line[i - channels] if i >= channels else 0
            up = previous[i]
            corner = previous[i - channels] if i >= channels else 0
            if mode == 1:
                line[i] = (line[i] + left) & 0xff
            elif mode == 2:
                line[i] = (line[i] + up) & 0xff
            elif mode == 3:
                line[i] = (line[i] + (left + up) // 2) & 0xff
            elif mode == 4:
                p = left + up - corner
                pa, pb, pc = abs(p - left), abs(p - up), abs(p - corner)
                line[i] = (line[i] + (left if pa <= pb and pa <= pc else up if pb <= pc else corner)) & 0xff
        for x in range(0, len(line), channels):
            if tuple(line[x:x + 3]) == LOGO:
                count += 1
        previous = line
    return count


def smoke_brand(s, work, keys, release, packager, run, offline):
    home = s.home("acme")
    registry = OUT / "brand" / "registry"

    with s.step("brand: the edition's registry made with its root key, at the URL its config names", critical=True, timeout=180):
        s.check(s.out == OUT, "the smoke's folder is the one the brand's config names", str(s.out))
        public = {}
        for name in ("index", "approval"):
            public[name] = packager(s, work, "key", "new", "--out", str(keys / f"brand-{name}.key")).splitlines()[0].strip()
        registry.mkdir(parents=True, exist_ok=True)
        packager(s, work, "registry", "init", str(registry), "--id", "acme.test", "--url", URL, "--name", "ACME's apps")
        root_key = keys / "brand-root.key"  # the test key, 0600 as the packager asks (the copy into the VM loses the mode)
        root_key.write_bytes((BRAND / "root.key").read_bytes())
        root_key.chmod(0o600)
        packager(s, work, "registry", "keyring", str(registry), "--root", str(root_key),
                 "--index", public["index"], "--approval", public["approval"])
        packager(s, work, "registry", "add", str(registry), str(release(s, work, "5.0", 20)), "--host", "--proof", str(keys / "proof.json"))
        packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "brand-index.key"))

    with s.step("brand: the branded daemon adds and locks its registry, refuses another, installs hello", critical=True, timeout=180):
        for program in s.programs:  # the person's GUI and daemon use the session's runtime folder
            if program.name in ("gui", "daemon"):
                program.stop()
        s.program("acme-daemon", "acme-appkatalogd", home=home, env=offline)
        s.wait_file(s.session.runtime / "appkatalog" / "appkatalogd.sock")
        s.wait("its registry added", lambda: "acme.test" in run(s, home, ["acme-appkatalog", "registry", "list"]), timeout=60, every=1)
        refused = run(s, home, ["acme-appkatalog", "registry", "add", f"file://{work}/registry/"], code=None)
        s.check("only its own registries" in refused, "another registry refused", refused)
        kept = run(s, home, ["acme-appkatalog", "registry", "remove", "acme.test"], code=None)
        s.check("acme.test" in run(s, home, ["acme-appkatalog", "registry", "list"]), "its registry stays (locked)", kept)
        run(s, home, ["acme-appkatalog", "install", APP])
        s.check(APP in run(s, home, ["acme-appkatalog", "list", "--installed"]), "hello installed from the brand's registry")

    with s.step("brand: the WUI shows the brand: name, accent, About, Locked, no Add registry", timeout=180):
        s.program("acme-wui", "acme-appkatalog-wui", home=home, env=dict(offline, APPKATALOG_WUI_LISTEN=f"127.0.0.1:{PORT}"))
        s.wait_port(PORT)
        link = run(s, home, ["acme-appkatalog-wui", "link"], env={"APPKATALOG_WUI_LISTEN": f"127.0.0.1:{PORT}"}).strip().splitlines()[-1]
        page = s.browser().open(link, width=1366, height=768)
        page.wait("the brand's name", "document.getElementById('brand-name').textContent === 'ACME Test Apps'", timeout=30)
        accent = page.eval("getComputedStyle(document.documentElement).getPropertyValue('--brand-accent').trim()")
        s.check(accent == "#c03030", "the brand's accent", accent)
        s.check(page.eval("document.title.startsWith('ACME Test Apps')"), "the window's title", page.eval("document.title"))
        page.key(",", modifiers=2, code="Comma")  # Ctrl+, opens Settings
        page.wait("Settings", "document.body.textContent.includes('ACME IT')", timeout=15)
        text = page.eval("document.body.textContent")
        s.check("Locked" in text, "its registry Locked", text[-600:])
        s.check("Add registry" not in text, "no Add registry", text[-600:])
        s.check("Powered by appkatalog" not in text, "no credit")
        page.shot("brand-wui")

    with s.step("brand: the branded fat GUI draws the brand's logo in its title bar", timeout=180):
        from vm_gui import lay_out, settle
        program = lay_out(s, source="acme-appkatalog-gui", folder="acme-gui-run")
        gui = s.gui("gui", str(program), home=home, env=offline)  # its pictures gui-*.png, as vm_gui reads them
        picture = settle(s, gui, "brand", timeout=40)
        red = logo_pixels(picture)
        # the first start's question names the edition (the brand is known first)
        s.check(red >= 200, "the logo's red in the title bar (pixels)", str(red))
        s.check(gui.alive(), "the GUI runs")
