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

    with s.step("GUI: Enter opens the details in a window of their own, the page's title bar on it (R401); Right shows Versions; the owner blocked; Escape closes it, the main window has the focus again"):
        main_id = gui.window()["id"]
        gui.key("Return")
        details = s.wait("the details window", lambda: next((w for w in gui.windows() if w["id"] != main_id), None), timeout=30,
                         seen=lambda: [w["caption"] for w in gui.windows()])
        titled = s.wait("its title: the app's, App Katalog's", lambda: next((w for w in gui.windows() if w["id"] == details["id"] and w["caption"] == "App Katalog - Hello - Example"), None),
                        timeout=20, seen=lambda: [w["caption"] for w in gui.windows()])
        s.check("App Katalog" in titled["caption"], "its title", titled["caption"])
        s.note(f"gui: the details window {details['frame'][2]}x{details['frame'][3]}, the main {gui.window()['frame'][2]}x{gui.window()['frame'][3]}")
        in_details = lambda *keys, mods=(): (s.session.msg(f"[con_id={details['id']}] focus"), time.sleep(0.2),
                                              s.wtype_args([a for m in mods for a in ("-M", m)] + [a for k in keys for a in ("-k", k)] + [a for m in reversed(mods) for a in ("-m", m)]))
        time.sleep(3)  # its page connected, the details drawn
        gui.shot("details-overview", window=details)
        # frameless with the page's title bar (R401): under sway the keys
        # (Escape) and the owner's block are checked here, the bar's pointer
        # under KWin (kwin_details). Sway's Xwayland drops the first press
        # into a window just shown, moved or resized (desktop-web 07400d7: a
        # focusing click first, not a gap); CEF on Wayland keeps the
        # compositor's frame and sway tiles the child: R401's open items, noted
        frame, client = details["frame"], details["client"]
        s.note(f"gui: R401 under sway: the details window's frame {frame[2]}x{frame[3]}, its page {client[2]}x{client[3]} "
               f"({'sway draws a border round it' if frame[2:] != client[2:] else 'no border of sway'}); its title bar is the page's (gui-details-overview.png)")
        in_details("Right")
        time.sleep(1.5)
        gui.shot("details-versions", window=details)
        # the screenshots at their own sizes, one under the other, and the
        # status bar: back on Overview, Tab to its panel, End scrolls down
        in_details("Left")
        time.sleep(0.5)
        in_details("Tab")
        in_details("End")
        time.sleep(1)
        gui.shot("details-shots", window=details)
        in_details("Home")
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

    with s.step("GUI: the details' screenshots in Light and Dark, square and rounded corners: a soft shadow each (kept by Settings' Save)", timeout=240):
        main_id = gui.window()["id"]
        pictures = {}
        theme, rounded = "light", False
        order = ["light", "light-hi-contrast", "dark", "dark-hi-contrast"]
        for want_theme, want_rounded in (("light", True), ("dark", True), ("dark", False), ("light", False)):
            gui.key("comma", mods=["ctrl"])  # Settings: the focus on Theme's picked button
            time.sleep(1)
            steps = order.index(want_theme) - order.index(theme)
            for _ in range(abs(steps)):
                gui.key("Right" if steps > 0 else "Left")
                time.sleep(0.3)
            if want_rounded != rounded:
                gui.key("Tab")
                time.sleep(0.3)
                gui.key("Right" if want_rounded else "Left")
                time.sleep(0.3)
            # Save, the footer's last button: the dialog min(760, w-40) by min(680, h-40) in the window's middle
            width, height = gui.size()
            dw, dh = min(760, width - 40), min(680, height - 40)
            right, bottom = (width + dw) // 2, (height + dh) // 2
            # (twice apart: a dropped first press; once saved, the second falls on the list's empty end)
            for _ in range(2):
                gui.click(right - 15 - 26, bottom - 1 - 10 - 14)
                time.sleep(0.8)
            time.sleep(0.7)
            theme, rounded = want_theme, want_rounded
            name = f"{theme}-{'rounded' if rounded else 'square'}"
            # Hello's row (the list's first) picked and the list's focus, then Enter
            # (two clicks apart: sway's Xwayland may drop the first press; again if no window came)
            details = None
            for attempt in range(3):
                for _ in range(2):
                    gui.click(150, 118)
                    time.sleep(0.8)
                gui.key("Return")
                try:
                    details = s.wait(f"the details window ({name})", lambda: next((w for w in gui.windows() if w["id"] != main_id), None), timeout=12,
                                     seen=lambda: [w["caption"] for w in gui.windows()])
                    break
                except Exception:
                    gui.shot(f"no-details-{name}-{attempt + 1}")
                    s.note(f"gui: no details window after attempt {attempt + 1} ({name}): the row clicked again (gui-no-details-{name}-{attempt + 1}.png)")
            if details is None:
                raise AssertionError(f"no details window ({name}) after three attempts")
            time.sleep(3)
            s.session.msg(f"[con_id={details['id']}] focus")
            time.sleep(0.2)
            s.wtype_args(["-k", "Tab", "-k", "End"])
            time.sleep(1.5)
            gui.shot(f"details-shots-{name}", window=details)
            pictures[name] = pixels((s.out / f"gui-details-shots-{name}.png").read_bytes())
            s.session.msg(f"[con_id={details['id']}] focus")
            time.sleep(0.2)
            s.wtype_args(["-k", "Escape"])
            s.wait("the details closed", lambda: len(gui.windows()) == 1, timeout=15, seen=lambda: [w["caption"] for w in gui.windows()])
        # each look kept by Save and drawn: Dark unlike Light, rounded unlike square
        for a, b in (("light-rounded", "dark-rounded"), ("light-square", "dark-square"), ("light-square", "light-rounded"), ("dark-square", "dark-rounded")):
            s.check(pictures[a] != pictures[b], f"the details {a} unlike {b}")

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
# the session's variables, for the details window's checks driven from
# outside (kwin_details), until they are done
env | grep -E '^(DISPLAY|WAYLAND_DISPLAY|XDG_RUNTIME_DIR|DBUS_SESSION_BUS_ADDRESS|XAUTHORITY)=' > $out/env
echo done > $out/done
for i in $(seq 900); do [ -e $out/finish ] && break; sleep 1; done
"""


def xwd_png(data):
    """An xwd picture (32 bits a pixel, ZPixmap, as Xwayland's xwd -id
    gives) as a PNG; None for another kind."""
    head = struct.unpack(">25I", data[:100])
    size, form, width, height, order, bpp, line, ncolors = head[0], head[2], head[4], head[5], head[7], head[11], head[12], head[19]
    if form != 2 or bpp != 32:
        return None
    at = size + ncolors * 12
    rgba = bytearray()
    for y in range(height):
        row = data[at + y * line:at + y * line + width * 4]
        for x in range(0, width * 4, 4):
            b, g, r = (row[x], row[x + 1], row[x + 2]) if order == 0 else (row[x + 3], row[x + 2], row[x + 1])
            rgba += bytes((r, g, b, 255))
    return png_of(width, height, bytes(rgba))


# KWin's virtual screen: room for a window of 1366x768 at a device scale of 2
KWIN_SCREEN = (2800, 1600)


def xwd_rgb(data):
    """An xwd picture (32 bits a pixel, ZPixmap) as (width, height, pixel(x, y) -> (r, g, b))."""
    head = struct.unpack(">25I", data[:100])
    size, width, height, order, line, ncolors = head[0], head[4], head[5], head[7], head[12], head[19]
    at = size + ncolors * 12

    def pixel(x, y):
        p = data[at + y * line + x * 4:at + y * line + x * 4 + 4]
        return (p[2], p[1], p[0]) if order == 0 else (p[1], p[2], p[3])
    return width, height, pixel


def blue_in(data):
    """Whether an xwd picture (32 bits a pixel, BGRX) holds desktop-web's
    default border blue, #80a5d6, anywhere."""
    head = struct.unpack(">25I", data[:100])
    at = head[0] + head[19] * 12
    found = data.find(b"\xd6\xa5\x80", at)
    while found >= 0:
        if (found - at) % 4 == 0:
            return True
        found = data.find(b"\xd6\xa5\x80", found + 1)
    return False


def edges(picture, colour=None, depth=8):
    """How many pixels of colour (the frame's: its top-left corner's, the
    page's --window-border in the look kept) lie in from each edge (left,
    top, right, bottom) at the middle of that edge."""
    width, height, pixel = picture[:3]
    colour = colour or pixel(0, 0)
    near = lambda p: all(abs(a - b) <= 24 for a, b in zip(p, colour))
    runs = {}
    for name, points in (("left", [(x, height // 2) for x in range(depth)]),
                         ("top", [(width // 2, y) for y in range(depth)]),
                         ("right", [(width - 1 - x, height // 2) for x in range(depth)]),
                         ("bottom", [(width // 2, height - 1 - y) for y in range(depth)])):
        run = 0
        for point in points:
            if not near(pixel(*point)):
                break
            run += 1
        runs[name] = run
    return runs


def kwin_details(s, out, program, gui_env=None):
    """The details window under KWin on Xwayland (R401): frameless, the
    page's title bar; a drag on it moves it, its corner resizes it, its
    close control closes it, and its owner takes no input while it is
    open. Pointer and keys by desktop-web's wlpointer (KWin's fake input),
    windows read by xwininfo, pictures by xwd."""
    pointer = FAT / "wlpointer"
    if not pointer.exists() or not (out / "env").exists():
        s.note(f"kwin: no {'wlpointer' if not pointer.exists() else 'session variables'}: the details window not checked under KWin")
        return
    env = dict(os.environ)
    env.update(line.split("=", 1) for line in (out / "env").read_text().splitlines() if "=" in line)
    sh = lambda *args: subprocess.run(list(args), env=env, capture_output=True, text=True, timeout=60).stdout
    press = lambda *args: sh(str(pointer), "-extent", f"{KWIN_SCREEN[0]}x{KWIN_SCREEN[1]}", *map(str, args))

    def windows():
        """The program's top-level X windows with a title: {title: (id, x, y, w, h)}, viewable only."""
        found = {}
        for line in sh("xwininfo", "-root", "-tree").splitlines():
            parts = line.strip().split('"')
            if len(parts) < 3 or not parts[0].strip().startswith("0x") or "App Katalog" not in parts[1] or parts[1] in found:
                continue  # (the outermost of a title: listed first)
            wid = parts[0].strip().split()[0]
            info = sh("xwininfo", "-id", wid)
            if "IsViewable" not in info:
                continue
            get = lambda key: int(next(l.split(":")[1] for l in info.splitlines() if l.strip().startswith(key)))
            found[parts[1]] = (wid, get("Absolute upper-left X"), get("Absolute upper-left Y"), get("Width"), get("Height"))
        return found

    def shot(name, wid):
        raw = subprocess.run(["xwd", "-id", wid, "-silent"], env=env, capture_output=True, timeout=60).stdout
        png = xwd_png(raw) if raw else None
        if png:
            (s.out / f"gui-kwin-{name}.png").write_bytes(png)
        return png

    # (in smoke_gui_kwin's step, while the session lives)
    name = (out / "sni-name").read_text().strip() if (out / "sni-name").exists() else ""
    if not windows() and name:  # the tray's toggle left it hidden
        sh("busctl", "--user", "call", name, "/StatusNotifierItem", "org.kde.StatusNotifierItem", "Activate", "ii", "0", "0")
    main = s.wait("the main window", lambda: windows().get("App Katalog"), timeout=20, seen=windows)
    _, mx, my, mw, mh = main
    press("click", mx + 60, my + 16)  # the title bar's brand: the window active, the list's focus kept
    time.sleep(1)
    press("key", "Return")
    details = s.wait("the details window", lambda: next((v for k, v in windows().items() if k == "App Katalog - Hello - Example"), None), timeout=30, seen=windows)
    title = next(k for k, v in windows().items() if v == details)
    s.check("App Katalog" in title, "its title", title)
    time.sleep(3)
    wid, dx, dy, dw, dh = details
    s.note(f"kwin: the details {dw}x{dh} at {dx},{dy}; the main {mw}x{mh} at {mx},{my}")
    props = sh("xprop", "-id", wid, "_MOTIF_WM_HINTS", "WM_TRANSIENT_FOR", "_NET_WM_STATE", "_NET_FRAME_EXTENTS")
    s.note(f"kwin: the details window's {props.strip()!r}")
    s.check("_MOTIF_WM_HINTS(" in props and "WM_TRANSIENT_FOR(" in props, "frameless (Motif's hints), owned by the main window", props)
    shot("details", wid)
    # the owner blocked: a click on its list picks nothing
    before = shot("details-main-before", main[0])
    press("click", mx + mw // 2, my + mh // 2 + 60)
    time.sleep(1.5)
    after = shot("details-main-after", main[0])
    s.check(len(windows()) == 2 and before and after and alike(before, after), "the main window ignores a click while the details are open")
    # a drag on the title bar's middle moves it
    press("drag", dx + dw // 2, dy + 16, dx + dw // 2 + 60, dy + 16 + 40)
    time.sleep(1.5)
    moved = windows().get(title, details)
    s.note(f"kwin: dragged by 60, 40 from {details[1:]} to {moved[1:]}")
    # (the move starts past the drag's threshold: the first steps of it go)
    s.check(30 <= moved[1] - dx <= 68 and 20 <= moved[2] - dy <= 48, "a drag on its title bar moves it", f"{details[1:]} to {moved[1:]}")
    # its bottom-right corner resizes it
    _, x, y, w, h = moved
    press("drag", x + w - 3, y + h - 3, x + w - 103, y + h - 63)
    time.sleep(1.5)
    sized = windows().get(title, moved)
    s.note(f"kwin: its corner dragged by -100, -60: {moved[1:]} to {sized[1:]}")
    s.check(50 <= w - sized[3] <= 108 and 30 <= h - sized[4] <= 68, "a drag on its corner resizes it", f"{moved[1:]} to {sized[1:]}")
    shot("details-moved-resized", wid)
    # its close control (the bar's right end) closes it, the main stays
    _, x, y, w, h = sized
    press("click", x + w - 20, y + 16)
    s.wait("the details window closed by its close control", lambda: title not in windows(), timeout=15, seen=windows)
    s.check("App Katalog" in windows(), "the main window still there")
    shot("details-closed-main", main[0])

    # the frameless border on all four edges of both windows at device
    # scales 1, 1.25, 1.5 and 2 (the owner's HiDPI Plasma, 2026-11-25: its
    # right and bottom missing): the GUI again for each, its scale forced
    # as Plasma's Xft.dpi gives it (desktop-web's CWV_DEVICE_SCALE_FACTOR)
    if gui_env is None:
        return
    pid = (out / "pid").read_text().strip() if (out / "pid").exists() else ""
    if pid:
        with contextlib.suppress(OSError, ValueError):
            os.kill(int(pid), signal.SIGTERM)  # it alone: its group is KWin's
    s.wait("the session's GUI gone", lambda: not windows(), timeout=20, seen=windows)
    report, wrong = [], []

    def capture(wid, box):
        """The window's picture: xwd of it (rootless Xwayland has no root
        picture), padded to its box; why not, noted."""
        for _ in range(20):  # (BadMatch until the compositor has its buffer)
            done = subprocess.run(["xwd", "-id", wid, "-silent"], env=env, capture_output=True, timeout=60)
            if len(done.stdout) >= 100:
                break
            time.sleep(1)
        if len(done.stdout) < 100:
            info = subprocess.run(["xwininfo", "-id", wid], env=env, capture_output=True, text=True, timeout=60).stdout
            raise AssertionError(f"xwd of {wid}: exit {done.returncode} {done.stderr.decode(errors='replace')[-400:]!r}; {info[-600:]!r}")
        width, height, pixel = xwd_rgb(done.stdout)
        return width, height, pixel, xwd_png(done.stdout), done.stdout

    def bad_edges(name, scale, runs, picture):
        """What is wrong with a window's frame at a scale (R402): an edge
        under the configured 2 DIP, right or bottom other than left or top
        (or one pixel wider), desktop-web's default blue anywhere."""
        least = int(2 * float(scale))
        wrong = [f"{name}@{scale} {edge} {run} under {least}" for edge, run in runs.items() if run < least]
        wrong += [f"{name}@{scale} {edge} {runs[edge]} for {runs[other]}" for edge, other in (("right", "left"), ("bottom", "top"))
                  if runs[edge] not in (runs[other], runs[other] + 1)]
        if blue_in(picture[4]):
            wrong.append(f"{name}@{scale} the default blue (#80a5d6)")
        return wrong

    for scale in ("1", "1.25", "1.5", "2"):
        # (outside the results: they are fetched as a tar, which takes no absolute link)
        runtime = Path(f"/var/tmp/appkatalog-kwin-runtime-{os.getpid()}-{scale}")
        runtime.mkdir(mode=0o700, exist_ok=True)
        link = runtime / "appkatalog"
        if not link.exists():
            link.symlink_to(Path(gui_env["XDG_RUNTIME_DIR"]) / "appkatalog")
        launch = dict(gui_env)
        launch.update((k, v) for k, v in env.items() if k in ("DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS"))
        launch.update(XDG_RUNTIME_DIR=str(runtime), CWV_DEVICE_SCALE_FACTOR=scale)
        launch.pop("WAYLAND_DISPLAY", None)
        log = open(out / f"gui-{scale}.log", "wb")
        proc = subprocess.Popen([str(program)], env=launch, stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, start_new_session=True)
        log.close()
        try:
            main = s.wait(f"the main window at scale {scale}", lambda: windows().get("App Katalog"), timeout=60, seen=windows)
            time.sleep(4)
            main = windows()["App Katalog"]
            press("click", main[1] + main[3] // 4, main[2] + 8)  # active, in front
            time.sleep(2)
            picture = capture(main[0], main[1:])
            (s.out / f"gui-kwin-scale-{scale}-main.png").write_bytes(picture[3])
            runs = edges(picture)
            report.append(f"main@{scale} {main[3]}x{main[4]} {runs}")
            wrong += bad_edges("main", scale, runs, picture)
            _, mx, my, mw, mh = main
            press("click", mx + mw // 4, my + 8)  # the title bar: the window active, the list's focus kept
            time.sleep(1)
            press("key", "Return")
            details = s.wait(f"the details at scale {scale}", lambda: windows().get(title), timeout=30, seen=windows)
            time.sleep(4)
            details = windows()[title]
            picture = capture(details[0], details[1:])
            (s.out / f"gui-kwin-scale-{scale}-details.png").write_bytes(picture[3])
            druns = edges(picture)
            report.append(f"details@{scale} {details[3]}x{details[4]} {druns}")
            wrong += bad_edges("details", scale, druns, picture)
        finally:
            with contextlib.suppress(OSError):
                os.killpg(proc.pid, signal.SIGTERM)
            with contextlib.suppress(Exception):
                proc.wait(10)
            with contextlib.suppress(OSError):
                os.killpg(proc.pid, signal.SIGKILL)
        s.wait(f"its windows gone at scale {scale}", lambda: not windows(), timeout=20, seen=windows)
    s.note("kwin: the frameless border's pixels in from each edge: " + "; ".join(report))
    # desktop-web f72d3c9 (R402): every edge at least the configured
    # width at every scale, right and bottom as left and top or one pixel
    # wider, no default blue
    s.check(not wrong, "the frameless border on all four edges of both windows at scales 1, 1.25, 1.5 and 2 (R402)", f"wrong: {wrong}")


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


def smoke_gui_kwin(s, program, home=None):
    with s.step("GUI under KWin's Wayland with Plasma's variables: it starts, lives, on Xwayland with one frame (R384); the details window frameless with the page's title bar: a drag moves it, its corner resizes it, its close control closes it, its owner blocked (R401); the frameless border on all four edges at scales 1, 1.25, 1.5 and 2 (R402)", timeout=900):
        if subprocess.run(["sh", "-c", "command -v kwin_wayland"], capture_output=True).returncode != 0:
            s.note("kwin: no kwin_wayland in desk: not run")
            return
        out = s.out / "kwin"
        own = s.home("kwin", runtime=True)
        if home is not None:
            # the sway session's home (its daemon, its apps) with a runtime
            # folder of its own (desktop-web's instance), the daemon's
            # sockets linked into it
            own = type(own)(home.folder, own.runtime)
            link = own.runtime / "appkatalog"
            if not link.exists():
                link.symlink_to(s.session.runtime / "appkatalog")
        home = own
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
                                 "--no-global-shortcuts", "--socket", "wayland-ak", "--width", str(KWIN_SCREEN[0]), "--height", str(KWIN_SCREEN[1]),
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
            kwin_details(s, out, program, env)
        finally:
            with contextlib.suppress(OSError):
                (out / "finish").write_text("finish")
            with contextlib.suppress(OSError):
                os.killpg(kwin.pid, signal.SIGTERM)
            with contextlib.suppress(Exception):
                kwin.wait(10)
            with contextlib.suppress(OSError):
                os.killpg(kwin.pid, signal.SIGKILL)

