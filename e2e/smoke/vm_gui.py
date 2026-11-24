"""appkatalog-gui's part of the smoke in the desktop VM, called by vm.py.

appkatalog-gui is desktop-web's fat renderer (CEF): it runs beside CEF's
runtime and fat-native's wrapper, which goframework's
tools/desktop-web-fat.py setup and build lay out in desk at
/var/tmp/gfdwfat/run/ (run them first, under desk's lock). The GUI is
copied into a folder of its own with those files linked beside it, as
fat-native/scripts/package-linux.sh lays a program out.

When smoke_gui is called, appkatalogd runs for `home` with
example.com/hello and example.com/greet installed and nothing waiting.
It removes greet (so the list shows a row not installed: the owner's
three crosses), publishes hello 2.3, opens the GUI (its first start asks about
starting at login: No), checks its first window fits 1366x768 and draws
its own title bar (no system frame), then drives the page by its keys
alone (spec 6.8; the window is Chromium, read through the daemon and the
shims, pictured at each step): Ctrl+Enter updates hello (the picture
while it runs), Enter opens its details, Right shows Versions, Ctrl+,
opens Settings, Escape closes, and the window closes to the tray.
"""

import contextlib
import json
import os
import signal
import struct
import subprocess
import time
import zlib
from pathlib import Path

APP = "example.com/hello"
FAT = Path("/var/tmp/gfdwfat/run")


def _group(pid):
    """A process's group, None when gone."""
    try:
        return os.getpgid(int(pid))
    except (OSError, ValueError):
        return None


def grab(s, gui, name):
    """A picture of the window (its checks too): the PNG's bytes. The
    window is Chromium's, whose page AT-SPI does not read here: a step is
    seen by what it changes on the screen and on disk."""
    gui.shot(name)
    return (s.out / f"gui-{name}.png").read_bytes()


def pixels(png):
    """A PNG's image data, inflated (its rows as written: alike pictures
    give alike bytes)."""
    at, data = 8, b""
    while at < len(png):
        size, kind = struct.unpack(">I4s", png[at:at + 8])
        if kind == b"IDAT":
            data += png[at + 8:at + 8 + size]
        at += 12 + size
    return zlib.decompress(data)


def alike(a, b):
    """Two pictures that differ in under 1% of their bytes (a cursor, a
    caret, the compositor's rounding)."""
    x, y = pixels(a), pixels(b)
    if len(x) != len(y):
        return False
    differing = sum(1 for i in range(0, len(x), 7) if x[i] != y[i])
    return differing * 7 < len(x) // 100


def settle(s, gui, name, unlike=None, timeout=20):
    """The window's picture once it holds still (two pictures alike), and
    unlike the one given: what a key changed."""
    seen = []

    def still():
        seen.append(grab(s, gui, name))
        return len(seen) >= 2 and alike(seen[-1], seen[-2]) and (unlike is None or not alike(seen[-1], unlike))
    s.wait(f"the GUI's picture: {name}", still, timeout=timeout, every=0.5)
    return seen[-1]


def lay_out(s, source="appkatalog-gui", folder="appkatalog-gui-run"):
    """The GUI (source, a program the gate built) beside CEF's runtime and
    the wrapper, in folder beside the results; its path."""
    if not (FAT / "libchromium_webview.so").exists():
        raise AssertionError(f"no fat runtime in {FAT}: run goframework's tools/desktop-web-fat.py setup and build in desk first")
    folder = s.out.parent / folder  # beside the results: CEF's files are links
    folder.mkdir(parents=True, exist_ok=True)
    for entry in FAT.iterdir():
        if entry.name in ("e2e", "wlpointer"):
            continue
        target = folder / entry.name
        if not target.exists():
            os.symlink(entry.resolve() if entry.is_symlink() else entry, target)
    program = folder / "appkatalog-gui"
    program.write_bytes((s.bins / source).read_bytes())
    program.chmod(0o755)
    return program


def smoke_gui(s, home, work, publish, release, run, offline):
    gui = None
    shim = lambda: run(s, home, ["hello"]).strip()

    with s.step("GUI: hello 2.3 published; the window opens at its first size within 1366x768, its own title bar", critical=True, timeout=120):
        run(s, home, ["appkatalog", "remove", "example.com/greet", "--data"])
        publish(release(s, work, "2.3", 5))
        run(s, home, ["appkatalog", "registry", "refresh"])
        program = lay_out(s)
        gui = s.gui("gui", str(program), home=home, env=offline)
        width, height = gui.first
        s.check(width <= 1366 and height <= 768, "the first window fits 1366x768", f"{width}x{height}")
        # the owner (2026-11-23): narrow, Toolbox-like, about 440x640 at first
        s.check(400 <= width <= 480 and 600 <= height <= 680, "the first window about 440x640", f"{width}x{height}")
        # the page holding still (it may be there at once); the next step's
        # answer, kept by the page's server, says it is the page
        settle(s, gui, "first-start", timeout=40)
        w = gui.window()
        s.check(w["frame"][3] - w["client"][3] <= 2, "no title bar of the system's (the page draws its own)", f"frame {w['frame']} client {w['client']}")

    with s.step("GUI: no port: the page, its pictures and Open come from desktop-web itself (no other user reaches them)"):
        # every process of the GUI's group (CEF's helpers too): no TCP or
        # UDP socket listening, so no local user can ask it to Open
        group = os.getpgid(gui.program.proc.pid)
        pids = {p.name for p in Path("/proc").iterdir() if p.name.isdigit() and _group(p.name) == group}
        listening = subprocess.run(["ss", "-H", "-ltunp"], capture_output=True, text=True).stdout
        mine = [line for line in listening.splitlines() if any(f"pid={pid}," in line for pid in pids)]
        s.check(pids and not mine, "the GUI listens on no port", "\n".join(mine) or f"{len(pids)} processes")

    with s.step("GUI: the first start asks about starting at login; Escape says no"):
        gui.key("Escape")
        startup = home.folder / ".config/appkatalog/appkatalog-gui.json"
        s.wait("the answer kept", startup.exists, timeout=15)
        s.check('"asked":true' in startup.read_text().replace(" ", ""), "asked once", startup.read_text())
        s.check(not (home.folder / ".config/autostart/appkatalog-gui.desktop").exists(), "no autostart entry after no")
        listed = settle(s, gui, "list")

    with s.step("GUI: Ctrl+Enter updates the selected app (hello, its update first in the list)", timeout=120):
        gui.key("Return", mods=["ctrl"])
        s.wait("the shim runs 2.3", lambda: shim() == "hello 2.3", timeout=90, seen=shim)
        # the update changes under 1% of the picture (a version, a red
        # icon, the badge): not "unlike", but changed
        time.sleep(1)
        updated = settle(s, gui, "updated")
        s.check(pixels(updated) != pixels(listed), "the list changed after the update")

    with s.step("GUI: Enter opens the details in a window of their own; Right shows Versions; Escape closes it, the main window has the focus again"):
        main_id = gui.window()["id"]
        gui.key("Return")
        details = s.wait("the details window", lambda: next((w for w in gui.windows() if w["id"] != main_id), None), timeout=30,
                         seen=lambda: [w["caption"] for w in gui.windows()])
        titled = s.wait("its title: the app's, App Katalog's", lambda: next((w for w in gui.windows() if w["id"] == details["id"] and w["caption"].startswith("Hello")), None),
                        timeout=20, seen=lambda: [w["caption"] for w in gui.windows()])
        s.check("App Katalog" in titled["caption"], "its title", titled["caption"])
        s.note(f"gui: the details window {details['frame'][2]}x{details['frame'][3]}, the main {gui.window()['frame'][2]}x{gui.window()['frame'][3]}")
        in_details = lambda *keys, mods=(): (s.session.msg(f"[con_id={details['id']}] focus"), time.sleep(0.2),
                                              s.wtype_args([a for m in mods for a in ("-M", m)] + [a for k in keys for a in ("-k", k)] + [a for m in reversed(mods) for a in ("-m", m)]))
        time.sleep(3)  # its page connected, the details drawn
        gui.shot("details-overview", window=details)
        in_details("Right")
        time.sleep(1.5)
        gui.shot("details-versions", window=details)
        # the screenshots, one under the other: back on Overview, Tab
        # through the facts' links to the first, which the page scrolls to
        in_details("Left")
        time.sleep(0.5)
        for _ in range(6):
            in_details("Tab")
        time.sleep(1)
        gui.shot("details-shots", window=details)
        # modal (R400): the main window's keys do nothing while the details are open
        before = grab(s, gui, "details-main-before")
        s.session.msg(f"[con_id={main_id}] focus")
        time.sleep(0.3)
        s.wtype_args(["-M", "ctrl", "-k", "comma", "-m", "ctrl"])  # Settings
        time.sleep(1.5)
        s.check(len(gui.windows()) == 2 and alike(grab(s, gui, "details-main-after"), before), "the main window ignores its keys while the details are open")
        # its size, given (sway resizes the floating window), kept for the next opening
        s.session.msg(f"[con_id={details['id']}] resize set 600 520")
        time.sleep(3)  # desktop-web looks every 2 s
        given = tuple(next(w for w in gui.windows() if w["id"] == details["id"])["client"][2:])
        in_details("Escape")
        s.wait("the details window closed", lambda: len(gui.windows()) == 1, timeout=15, seen=lambda: [w["caption"] for w in gui.windows()])
        gui.key("Return")
        again = s.wait("the details window again", lambda: next((w for w in gui.windows() if w["id"] != main_id), None), timeout=30)
        time.sleep(1)
        again = next(w for w in gui.windows() if w["id"] == again["id"])
        s.note(f"gui: the details given {given}, opened again at {tuple(again['client'][2:])}")
        s.check(abs(again["client"][2] - given[0]) <= 8 and abs(again["client"][3] - given[1]) <= 8, "its size kept", f"{again['client']} after {given}")
        s.session.msg(f"[con_id={again['id']}] focus")
        time.sleep(0.2)
        s.wtype_args(["-k", "Escape"])
        s.wait("closed again", lambda: len(gui.windows()) == 1, timeout=15, seen=lambda: [w["caption"] for w in gui.windows()])

        def focused(node):
            if node.get("focused"):
                return node.get("id")
            for child in node.get("nodes", []) + node.get("floating_nodes", []):
                found = focused(child)
                if found:
                    return found
            return None
        s.wait("the main window focused again", lambda: focused(json.loads(s.session.msg("-t", "get_tree", "-r").stdout or "{}")) == main_id, timeout=10)
        closed = settle(s, gui, "details-closed")
        if not alike(closed, updated):
            s.note("gui: the list after the details differs from before them (a focus ring or a toast); see gui-details-closed.png")

    with s.step("GUI: Ctrl+, opens Settings; the four themes and two corners by the arrows; Escape puts it back"):
        # the focus opens on Theme's picked button (Light); the arrows pick
        # in a row, Tab goes to Corners (Square), Shift+Tab back
        gui.key("comma", mods=["ctrl"])
        last = settle(s, gui, "settings-light-square", unlike=updated)
        for theme in ("light-hi-contrast", "dark", "dark-hi-contrast"):
            gui.key("Right")
            last = settle(s, gui, f"settings-{theme}-square", unlike=last)
        gui.key("Tab")
        time.sleep(0.5)
        gui.key("Right")
        time.sleep(0.5)
        # the corners change under 1% of the picture: not "unlike", but changed
        square = last
        last = settle(s, gui, "settings-dark-hi-contrast-rounded")
        s.check(pixels(last) != pixels(square), "Rounded changed the picture (the corners)")
        gui.key("Tab", mods=["shift"])
        time.sleep(0.5)
        for theme in ("light", "light-hi-contrast", "dark"):
            gui.key("Right")
            last = settle(s, gui, f"settings-{theme}-rounded", unlike=last)
        gui.key("Escape")
        closed = settle(s, gui, "settings-closed", unlike=last)
        if not alike(closed, updated):
            s.note("gui: the list after Settings differs from before it (a focus ring or a toast); see gui-settings-closed.png")
        s.check(gui.alive(), "the GUI runs")

    with s.step("GUI: the main window at full width (1366x768), at 320 px with the selected row, and the size kept"):
        wide = gui.resize(1366, 768)
        settle(s, gui, "list-wide")
        s.note(f"gui: wide at {wide[0]}x{wide[1]}")
        narrow = gui.resize(320, 640)
        settle(s, gui, "list-320-selected")
        s.note(f"gui: narrow at {narrow[0]}x{narrow[1]}")
        # desktop-web's RememberWindow (R397) keeps it, looked at every 2 s
        kept = home.folder / ".data/desktop-web/appkatalog.invalid/desktop-web-window.json"
        s.wait("the size kept (desktop-web-window.json)", lambda: kept.exists() and "320" in kept.read_text(), timeout=10,
               seen=lambda: kept.read_text() if kept.exists() else "none")
        gui.resize(440, 640)
        off = settle(s, gui, "list-440")
        gui.key("i", mods=["ctrl"])  # the installed toggle (Ctrl+I): greet, not installed, goes
        settle(s, gui, "list-440-installed", unlike=off)
        gui.key("i", mods=["ctrl"])
        settle(s, gui, "list-440-all")

    with s.step("a remembered size outside 320x400..1366x768 is held to them at the start (R398)", timeout=120):
        gui.program.stop()
        for asked, name in (((150, 120), "small"), ((2000, 1400), "large")):
            kept.write_text(json.dumps({"width": asked[0], "height": asked[1]}))
            held = s.gui(f"gui-held-{name}", str(lay_out(s)), home=home, env=offline)
            width, height = held.first
            s.note(f"gui: a remembered {asked[0]}x{asked[1]} opened at {width}x{height}")
            s.check(320 <= width <= 1366 and 400 <= height <= 768, f"a remembered {asked[0]}x{asked[1]} held to 320x400..1366x768", f"{width}x{height}")
            time.sleep(2)
            held.shot(name)  # gui-held-<name>-<name>.png
            held.program.stop()

    return "2.3"


# A Plasma Wayland session's start of the fat GUI (goframework R384): KWin's
# virtual Wayland session with Xwayland, Plasma's variables
# (XDG_SESSION_TYPE=wayland, XDG_CURRENT_DESKTOP=KDE), no GDK_BACKEND and no
# CWV_OZONE_PLATFORM, as desktop-web's internal/e2e/kwin-session.sh starts
# programs: the frameless window goes to Xwayland, one frame (the page's),
# and the program lives on (it died with BadWindow before desktop-web
# 08f5756). Its own home and runtime folder, so the sway session's GUI is
# not the one asked.
KWIN_SESSION = """#!/bin/sh
out={out}
"{gui}" > $out/gui.log 2>&1 &
pid=$!
echo $pid > $out/pid
sleep 25
kill -0 $pid 2>/dev/null && echo alive > $out/alive
if command -v xwininfo >/dev/null; then
	xwininfo -root -tree > $out/tree.txt 2>&1
	for id in $(awk '/appkatalog/ {{print $1}}' $out/tree.txt); do
		echo "== $id"; xprop -id $id WM_NAME _MOTIF_WM_HINTS _NET_FRAME_EXTENTS 2>&1
	done > $out/props.txt
else
	echo "no xwininfo" > $out/tree.txt
fi
# the tray's icon as the program puts it on the bus (StatusNotifierItem's
# IconPixmap), what Plasma's tray draws from
name=$(busctl --user list --no-legend 2>/dev/null | awk '/StatusNotifierItem/ {{print $1; exit}}')
echo "$name" > $out/sni-name
if [ -n "$name" ]; then
	busctl --user --json=short get-property "$name" /StatusNotifierItem org.kde.StatusNotifierItem IconPixmap > $out/pixmap.json 2> $out/pixmap.err
fi
# the tray's click (StatusNotifierItem's Activate) toggles the window
# (desktop-web's TrayToggleBeside, R396): on Wayland no place to give it,
# so it is hidden, then shown where the desktop puts it, then hidden
viewable() {{
	for id in $(xwininfo -root -tree 2>/dev/null | awk '/appkatalog/ {{print $1}}'); do
		xwininfo -id $id 2>/dev/null | awk '/Map State/ {{print $3}}'
	done | grep -c IsViewable
}}
if [ -n "$name" ] && command -v xwininfo >/dev/null; then
	{{
		echo "before $(viewable)"
		for click in 1 2 3; do
			busctl --user call "$name" /StatusNotifierItem org.kde.StatusNotifierItem Activate ii 0 0 2>&1
			sleep 3
			echo "click$click $(viewable)"
		done
	}} > $out/toggle.txt 2>&1
fi
command -v plasmashell > $out/plasmashell 2>&1
echo done > $out/done
sleep 300
"""


def png_of(width, height, rgba):
    """A PNG of RGBA rows (bytes, 4 a pixel)."""
    raw = b"".join(b"\0" + rgba[y * width * 4:(y + 1) * width * 4] for y in range(height))
    chunk = lambda kind, data: struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


def tray_view(width, height, argb, size=22, zoom=8, panel=(0x31, 0x36, 0x3b)):
    """The pixmap as a tray of size pixels draws it (a box filter, Plasma
    scaling it smoothly), on a dark panel, each pixel zoom times: an RGBA
    PNG to look at."""
    out = bytearray()
    for y in range(size * zoom):
        for x in range(size * zoom):
            sx0, sy0 = (x // zoom) * width // size, (y // zoom) * height // size
            sx1, sy1 = max(sx0 + 1, (x // zoom + 1) * width // size), max(sy0 + 1, (y // zoom + 1) * height // size)
            acc, n = [0, 0, 0], 0
            for yy in range(sy0, sy1):
                for xx in range(sx0, sx1):
                    a, r, g, b = argb[(yy * width + xx) * 4:(yy * width + xx) * 4 + 4]
                    for i, c in enumerate((r, g, b)):
                        acc[i] += (c * a + panel[i] * (255 - a)) // 255
                    n += 1
            out += bytes(v // n for v in acc) + b"\xff"
    return png_of(size * zoom, size * zoom, bytes(out))


def tray_icon(s, out):
    """The tray's icon read off the bus in the KWin session: its sizes and
    its corner (no light tile round it: the blur the owner saw,
    2026-11-22), and pictures of it beside the results."""
    import json
    name = (out / "sni-name").read_text().strip() if (out / "sni-name").exists() else ""
    if not name or not (out / "pixmap.json").exists():
        s.note(f"kwin: no tray item on the bus ({name or 'none'}): the tray's icon not read")
        return
    data = json.loads((out / "pixmap.json").read_text())["data"]
    s.note(f"kwin: the tray's IconPixmap: {[(w, h) for w, h, _ in data]}; plasmashell: {(out / 'plasmashell').read_text().strip() or 'none'}")
    width, height, pixels = data[0]
    argb = bytes(pixels)
    rgba = b"".join(argb[i + 1:i + 4] + argb[i:i + 1] for i in range(0, len(argb), 4))
    (s.out / "gui-tray-pixmap.png").write_bytes(png_of(width, height, rgba))
    (s.out / "gui-tray-22.png").write_bytes(tray_view(width, height, argb))
    s.check(width == 32 and height == 32, "the tray's icon is 32 pixels, as appkatalog drew it (no resample)", f"{width}x{height}")
    s.check(argb[0] == 0, "no light tile round it (its corner clear)", f"corner alpha {argb[0]}")


def smoke_gui_kwin(s, program):
    with s.step("GUI under KWin's Wayland with Plasma's variables: it starts, lives, on Xwayland with one frame (R384)", timeout=180):
        if subprocess.run(["sh", "-c", "command -v kwin_wayland"], capture_output=True).returncode != 0:
            s.note("kwin: no kwin_wayland in desk: not run")
            return
        home = s.home("kwin", runtime=True)
        out = s.out / "kwin"
        out.mkdir(parents=True, exist_ok=True)
        script = out / "session.sh"
        script.write_text(KWIN_SESSION.format(out=out, gui=program))
        script.chmod(0o755)
        env = {key: value for key, value in os.environ.items()
               if key not in ("DISPLAY", "WAYLAND_DISPLAY", "GDK_BACKEND", "CWV_OZONE_PLATFORM", "DBUS_SESSION_BUS_ADDRESS",
                              "GOFRAMEWORK_DESKTOP_UI_TRAY")}
        env.update(home.env())
        env.update(XDG_SESSION_TYPE="wayland", XDG_CURRENT_DESKTOP="KDE", KWIN_WAYLAND_NO_PERMISSION_CHECKS="1", LANG="C.UTF-8",
                   HTTPS_PROXY="http://127.0.0.1:9", HTTP_PROXY="http://127.0.0.1:9", PATH=f"{s.bins}:/usr/bin:/bin")
        log = open(out / "kwin.log", "wb")
        kwin = subprocess.Popen(["dbus-run-session", "--", "kwin_wayland", "--virtual", "--xwayland", "--no-lockscreen",
                                 "--no-global-shortcuts", "--socket", "wayland-ak", "--width", "1366", "--height", "768",
                                 "--exit-with-session", str(script)], env=env, stdout=log, stderr=subprocess.STDOUT,
                                stdin=subprocess.DEVNULL, start_new_session=True)
        log.close()
        try:
            s.wait("the KWin session's checks", (out / "done").exists, timeout=120)
            gui_log = (out / "gui.log").read_text(errors="replace")
            s.check((out / "alive").exists(), "the GUI still runs after 25 s", gui_log[-800:])
            s.check("BadWindow" not in gui_log and "X Error" not in gui_log, "no X error", gui_log[-800:])
            tray_icon(s, out)
            toggle = (out / "toggle.txt").read_text() if (out / "toggle.txt").exists() else ""
            s.note(f"kwin: the tray's toggle: {toggle.strip()!r}")
            if toggle:
                seen = dict(line.split(" ", 1) for line in toggle.strip().splitlines() if " " in line)
                shown = lambda key: seen.get(key, "0").strip() not in ("", "0")
                s.check(shown("before") and not shown("click1") and shown("click2") and not shown("click3"),
                        "a tray click hides the window, the next shows it (where the desktop puts it), the next hides it (R396)", toggle)
            tree = (out / "tree.txt").read_text(errors="replace")
            if "no xwininfo" in tree:
                s.note("kwin: no xwininfo in desk: the window's server and frame not read")
                return
            props = (out / "props.txt").read_text(errors="replace") if (out / "props.txt").exists() else ""
            s.note(f"kwin: {props.strip()[:1200]}")
            s.check("== " in props, "its window is an X client (Xwayland)", tree[-800:])
            s.check("_MOTIF_WM_HINTS" in props and "not found" not in props.split("_MOTIF_WM_HINTS", 1)[1].splitlines()[0],
                    "Motif's hints on it: no frame of KWin's (the page draws its own)", props[:800])
        finally:
            with contextlib.suppress(OSError):
                os.killpg(kwin.pid, signal.SIGTERM)
            with contextlib.suppress(Exception):
                kwin.wait(10)
            with contextlib.suppress(OSError):
                os.killpg(kwin.pid, signal.SIGKILL)

