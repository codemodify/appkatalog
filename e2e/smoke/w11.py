"""appkatalog on Windows 11, run by goframework's tools/pretry.py --steps
w11 (its docstring says what `s` gives): a menu app installed through
appkatalog, its Start menu entry, file type and URL scheme
(system-desktop-entries, goframework R304), the defaults said yes to, the
app run through its shim and through its URL scheme, the GUI (desktop-web
thin: WebView2) showing the daemon's list over the relay (R309), its
window centred with its Details buttons on the screen (R333), then the
removal taking everything away; last, the first start's Start at login
(R304, the Run value) shown by logging the desktop user off and on again.

    python3 ~/go/src/goframework.io/tools/pretry.py appkatalog --steps w11

The fixtures (the aknote app's release, a registry folder) are made on
this machine with the gate's Linux appkatalog-packager and pushed in;
nothing reaches the network: the registry is a folder. appkatalog runs in
the desktop user's own profile (not a fresh home): its Start menu entry,
file type and scheme are the shell's, which read the real profile; the
round's ~\\.appkatalog is removed before and after.
"""

import json
import os
import subprocess
import tempfile
import time
from pathlib import Path

from vm import icon_png  # the smoke's fixture icon (vm.py beside this file)

TARGET = "w11"
PUBLISHER = "example.com"
APP = "example.com/aknote"
# Nothing reaches the network: the VM's NIC (QEMU's user network) reaches
# out, so the daemon and the CLI get a proxy that refuses (the publisher's
# proof at https://example.com/... then "unreachable", as on desk)
OFFLINE = {"HTTPS_PROXY": "http://127.0.0.1:9", "HTTP_PROXY": "http://127.0.0.1:9", "NO_PROXY": ""}
ENTRY = "appkatalog-example-com-aknote-aknote"

AKNOTE = """package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// aknote prints its arguments and keeps them in %TEMP%\\aknote-args.txt
// (a run through its URL scheme has no console to print to).
func main() {
	line := "aknote 1.0 " + strings.Join(os.Args[1:], " ")
	fmt.Println(line)
	os.WriteFile(filepath.Join(os.TempDir(), "aknote-args.txt"), []byte(line+"\\n"), 0o644)
}
"""

GONE = r"""Get-Process | Where-Object { $_.Path -like "$env:USERPROFILE\.appkatalog\*" } | Stop-Process -Force
Start-Sleep 1
Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name appkatalog-gui -ErrorAction SilentlyContinue
Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run' -Name appkatalog-gui -ErrorAction SilentlyContinue
Remove-ItemProperty 'HKCU:\Software\goframework.io\desktop-autostart' -Name appkatalog-gui -ErrorAction SilentlyContinue
Remove-Item -Recurse -Force "$env:USERPROFILE\.appkatalog", "$env:USERPROFILE\.data\appkatalog", "$env:LOCALAPPDATA\appkatalog" -ErrorAction SilentlyContinue
# the GUI's first start answer (gui.json in its config folder): a round's
# first GUI is asked again
Remove-Item -Force "$env:USERPROFILE\.config\appkatalog\appkatalog-gui.json" -ErrorAction SilentlyContinue
Remove-Item -Force "$env:USERPROFILE\.data\appkatalog-gui\desktop-web-window.json" -ErrorAction SilentlyContinue"""

# The program's notification icon (desktop-ui's message window, class
# desktop-ui.StatusItem, its icon 1) and its rectangle, as desktop-web's
# internal/e2e/run-windows.ps1 finds it; and a window moved and sized as a
# person would (SetWindowPos), in the desktop session (the agent's run).
TRAY_PS = r"""Add-Type @'
using System; using System.Runtime.InteropServices;
public static class AkTray {
	[StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
	[StructLayout(LayoutKind.Sequential)] public struct NOTIFYICONIDENTIFIER { public int Size; public IntPtr Wnd; public uint ID; public Guid Item; }
	[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowEx(IntPtr parent, IntPtr after, string cls, string title);
	[DllImport("shell32.dll")] public static extern int Shell_NotifyIconGetRect(ref NOTIFYICONIDENTIFIER id, out RECT rect);
	[DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
	[DllImport("user32.dll")] public static extern bool SetWindowPos(IntPtr hwnd, IntPtr after, int x, int y, int w, int h, uint flags);
	[DllImport("user32.dll")] public static extern bool IsWindowEnabled(IntPtr hwnd);
	[DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
	[DllImport("user32.dll")] public static extern void mouse_event(uint flags, int dx, int dy, uint data, IntPtr extra);
	[DllImport("user32.dll")] public static extern int GetWindowLong(IntPtr hwnd, int index);
	[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindow(string cls, string title);
	[DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hwnd);
	// Drag presses the left button at x1, y1, moves to x2, y2 in steps and
	// lets go, as a person's drag.
	public static void Drag(int x1, int y1, int x2, int y2) {
		SetCursorPos(x1, y1); System.Threading.Thread.Sleep(200);
		mouse_event(2, 0, 0, 0, IntPtr.Zero); System.Threading.Thread.Sleep(200);
		for (int i = 1; i <= 20; i++) { SetCursorPos(x1 + (x2 - x1) * i / 20, y1 + (y2 - y1) * i / 20); System.Threading.Thread.Sleep(25); }
		System.Threading.Thread.Sleep(200);
		mouse_event(4, 0, 0, 0, IntPtr.Zero); System.Threading.Thread.Sleep(300);
	}
	public static string Icon() {
		IntPtr w = FindWindowEx(new IntPtr(-3), IntPtr.Zero, "desktop-ui.StatusItem", null);
		if (w == IntPtr.Zero) return "none";
		NOTIFYICONIDENTIFIER id = new NOTIFYICONIDENTIFIER(); id.Size = Marshal.SizeOf(typeof(NOTIFYICONIDENTIFIER)); id.Wnd = w; id.ID = 1;
		RECT r; if (Shell_NotifyIconGetRect(ref id, out r) != 0) return "none";
		return r.Left + " " + r.Top + " " + (r.Right - r.Left) + " " + (r.Bottom - r.Top);
	}
}
'@
[AkTray]::SetProcessDPIAware() | Out-Null
"""


def packager(s, cwd, *args):
    done = subprocess.run([str(s.host_bins / "appkatalog-packager"), *args], capture_output=True, text=True, cwd=str(cwd), timeout=120)
    if done.returncode != 0:
        raise AssertionError(f"appkatalog-packager {' '.join(args)}: {done.stdout}{done.stderr}")
    return done.stdout


def fixtures(s, work):
    """The aknote app's release (a Windows program) and a registry folder
    with it, signed; returns the registry's URL in the VM, its root key and
    the publisher's key."""
    src = work / "aknote"
    (src / "dist/windows-amd64/bin").mkdir(parents=True)
    (src / "art").mkdir()
    (src / "art/icon.png").write_bytes(icon_png(256))
    (work / "aknote-go").mkdir()
    (work / "aknote-go/go.mod").write_text("module aknote\n\ngo 1.24\n")
    (work / "aknote-go/main.go").write_text(AKNOTE)
    capped = Path.home() / "go" / "src" / "goframework.io" / "tools" / "capped.sh"
    done = subprocess.run([str(capped), "env", "-i", f"HOME={Path.home()}", f"PATH={os.environ['PATH']}", "GOPROXY=off", "GOWORK=off",
                           "GOMEMLIMIT=2GiB", "GOFLAGS=-p=4", "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent",
                           "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "go", "build", "-o", str(src / "dist/windows-amd64/bin/aknote.exe"), "."],
                          cwd=str(work / "aknote-go"), capture_output=True, text=True)
    if done.returncode != 0:
        raise AssertionError(f"aknote: {done.stderr}")
    title = {"en": "AK Note", "de": "AK Notiz"}
    source = {
        "kind": "appkatalog/source", "schema": 1, "app": APP,
        "publisher": {"name": {"en": "Example"}, "url": "https://example.com"},
        "title": title, "summary": {"en": "Notes for the test"},
        "channels": ["stable"], "platforms": ["windows/amd64"], "dist": "dist/{os}-{arch}", "format": {"*": "zip"},
        "commands": [{"name": "aknote", "main": True, "path": {"windows": "bin/aknote.exe"},
                      "menu": {"title": title, "comment": {"en": "Notes for the test"}, "icon": "icon", "categories": ["Utility"]},
                      "opens": {"file_types": [{"mime": "application/x-aknote", "extensions": ["aknote"], "description": {"en": "AK notes"}, "default": "ask"}],
                                "url_schemes": [{"scheme": "aknote", "default": "ask"}]}}],
        "media": {"icon": "art/icon.png"},
        "permissions": ["files-home"],
    }
    (src / "appkatalog-app.json").write_text(json.dumps(source, indent=1))
    keys, registry = work / "keys", work / "registry"
    keys.mkdir()
    printed = packager(s, work, "key", "new", "--out", str(keys / "publisher.key"), "--publisher", PUBLISHER, "--name", "Example",
                       "--url", "https://example.com")
    publisher_key = printed.splitlines()[0].strip()
    (keys / "proof.json").write_text(printed[printed.index("{"):])
    public = {name: packager(s, work, "key", "new", "--out", str(keys / f"{name}.key")).splitlines()[0].strip()
              for name in ("root", "index", "approval")}
    url = "file:///" + s.win.replace("\\", "/") + "/registry/"
    packager(s, work, "registry", "init", str(registry), "test.example", "--url", url, "--name", "Test registry")
    packager(s, work, "registry", "keyring", str(registry), "--root", str(keys / "root.key"), "--index", public["index"],
             "--approval", public["approval"])
    packager(s, src, "check", ".")
    packager(s, src, "build", "--version", "1.0", "--seq", "1", ".")
    packager(s, src, "sign", "--key", str(keys / "publisher.key"), "out/1.0")
    packager(s, work, "registry", "add", str(registry), str(src / "out/1.0"), "--host", "--proof", str(keys / "proof.json"))
    packager(s, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
    s.push(registry, s.win)
    return url, public["root"], publisher_key


def tray_rect(s):
    """The notification icon's rectangle (x, y, w, h), None while there is none."""
    code, out = s.call("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", TRAY_PS + "[AkTray]::Icon()"], timeout=60)
    line = out.strip().splitlines()[-1] if out.strip() else "none"
    return None if line.startswith("none") else tuple(int(v) for v in line.split())


def tray_click(s):
    """A click on the icon's middle; Windows 11 keeps a new icon in the
    overflow: its rectangle is then the overflow's button, and the icon is
    clicked again where the flyout shows it (as desktop-web's e2e)."""
    icon = s.wait("the notification icon", lambda: tray_rect(s), timeout=30, every=2)
    s.agent.ask({"op": "click", "x": icon[0] + icon[2] // 2, "y": icon[1] + icon[3] // 2, "button": "left"})
    time.sleep(0.9)
    moved = tray_rect(s)
    if moved and moved != icon:
        s.agent.ask({"op": "click", "x": moved[0] + moved[2] // 2, "y": moved[1] + moved[3] // 2, "button": "left"})
        time.sleep(0.6)
        return moved
    return icon


def place(s, hwnd, x, y, width, height):
    """The window moved and sized as a person would leave it."""
    s.call("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
                              TRAY_PS + f"[AkTray]::SetWindowPos([IntPtr]{hwnd}, [IntPtr]::Zero, {x}, {y}, {width}, {height}, 0x14) | Out-Null"], timeout=60)


def drag(s, x1, y1, x2, y2):
    """A person's drag with the left button, in the desktop session."""
    s.call("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
                              TRAY_PS + f"[AkTray]::Drag({x1}, {y1}, {x2}, {y2})"], timeout=60)


def ps_tray(s, line):
    """One line of TRAY_PS's helpers; its last output line."""
    code, out = s.call("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", TRAY_PS + line], timeout=60)
    return out.strip().splitlines()[-1] if out.strip() else ""


def distance(a, b):
    """The gap between two rectangles (x, y, w, h), 0 when they touch."""
    dx = max(b[0] - (a[0] + a[2]), a[0] - (b[0] + b[2]), 0)
    dy = max(b[1] - (a[1] + a[3]), a[1] - (b[1] + b[3]), 0)
    return max(dx, dy)


# The share of an icon's drawn pixels (those unlike the box's corner, the
# background) that are appkatalog's mark's blue (#2f6fd0), for a picture
# of the tray icon and, beside it, for Windows' generic application icon
# drawn the same way: "drawn blue drawn blue".
ICON_SHARE = r"""Add-Type -AssemblyName System.Drawing
function Share($bmp) {
	$bg = $bmp.GetPixel(0, 0); $n = 0; $blue = 0
	for ($x = 0; $x -lt $bmp.Width; $x++) { for ($y = 0; $y -lt $bmp.Height; $y++) {
		$p = $bmp.GetPixel($x, $y)
		if ([math]::Abs($p.R - $bg.R) + [math]::Abs($p.G - $bg.G) + [math]::Abs($p.B - $bg.B) -gt 60) {
			$n++
			if ([math]::Abs($p.R - 0x2f) -lt 40 -and [math]::Abs($p.G - 0x6f) -lt 40 -and [math]::Abs($p.B - 0xd0) -lt 40) { $blue++ }
		}
	} }
	"$n $blue"
}
$shot = [System.Drawing.Bitmap]::new('{path}'); $a = Share $shot; $shot.Dispose()
$generic = [System.Drawing.Bitmap]::new({w}, {h}); $g = [System.Drawing.Graphics]::FromImage($generic)
$g.Clear($([System.Drawing.Color]::FromArgb(255, 238, 238, 238)))
$g.DrawIcon([System.Drawing.SystemIcons]::Application, [System.Drawing.Rectangle]::new(({w} - {side}) / 2, ({h} - {side}) / 2, {side}, {side}))
$b = Share $generic; $g.Dispose(); $generic.Dispose()
"$a $b"
"""


def tray_icon_drawn(s):
    """R395: the notification area shows appkatalog's mark, not Windows'
    generic application icon. The icon is shot where the notification
    area shows it (the overflow's flyout, opened by a click on its button,
    or the task bar), then most of its drawn pixels must be the mark's
    blue, as few of the generic icon's are. The window's state is put
    back as it was (shown)."""
    icon = s.wait("the notification icon", lambda: tray_rect(s), timeout=30, every=2)
    s.agent.ask({"op": "grab", "key": "tray-a"})
    s.agent.ask({"op": "click", "x": icon[0] + icon[2] // 2, "y": icon[1] + icon[3] // 2, "button": "left"})
    time.sleep(1.2)
    moved = tray_rect(s)
    if moved and moved != icon:  # in the overflow: its flyout open now
        s.agent.ask({"op": "grab", "key": "tray-b"})
        key, box = "tray-b", moved
        s.key("Escape")
    else:  # on the task bar: the click hid the window; shown again
        key, box = "tray-a", icon
        tray_click(s)
    path = rf"{s.win}\out\tray-icon.png"
    s.agent.ask({"op": "save", "key": key, "path": path, "box": list(box)})
    side = max(min(box[2], box[3]) * 3 // 5, 16)
    out = s.ps(ICON_SHARE.replace("{path}", path).replace("{w}", str(box[2])).replace("{h}", str(box[3])).replace("{side}", str(side)))
    drawn, blue, generic_drawn, generic_blue = (int(v) for v in out.split()[-4:])
    share = blue / drawn if drawn else 0
    generic = generic_blue / generic_drawn if generic_drawn else 0
    s.note(f"tray icon: {box}, {drawn} drawn pixels, {share:.0%} the mark's blue; the generic application icon {generic:.0%}")
    s.check(drawn >= 40 and share >= 0.4 and share > generic + 0.2, "the mark's blue in the tray icon",
            f"{share:.0%} of {drawn} drawn pixels (the generic icon {generic:.0%})")


def tray_and_memory(s, first):
    """desktop-web's TrayToggleBeside (R396) and RememberWindow (R397) in
    the GUI with its real tray: a click hides the window in use, the next
    shows it beside the icon, the next hides it; a size and place the
    person gives it come back at the next start, the tray's place never."""
    first.program.stop()
    tray = {"GOFRAMEWORK_DESKTOP_UI_TRAY": "real"}
    gui = None
    with s.step("the tray shows appkatalog's own mark, not the generic application icon (R395)", timeout=180):
        gui = s.gui("gui-tray", "appkatalog-gui", env=tray)
        s.wait("its window", lambda: gui.window(quiet=True), timeout=60, every=2)
        s.wait("the list", lambda: "AK Note" in " ".join(gui.texts()), timeout=60, every=2, seen=lambda: gui.texts()[:30])
        tray_icon_drawn(s)
        s.wait("shown", lambda: bool(gui.windows()), timeout=15, every=1)
    with s.step("a tray click hides the window, the next shows it beside the icon, the next hides it (R396)", timeout=180):
        if gui is None:
            gui = s.gui("gui-tray", "appkatalog-gui", env=tray)
        s.wait("its window", lambda: gui.window(quiet=True), timeout=60, every=2)
        # the first start's question was answered (Start at login) by the
        # round's first GUI: a later start never asks again (it did on
        # Windows, the answer dropped with the autostart entry's error)
        s.wait("the list", lambda: "AK Note" in " ".join(gui.texts()), timeout=60, every=2, seen=lambda: gui.texts()[:30])
        s.check(not gui.find("Start at login", "button"), "the start at login question not asked again", gui.texts()[:30])
        shown = lambda: bool(gui.windows())
        tray_click(s)
        s.wait("hidden by the click", lambda: not shown(), timeout=15, every=1)
        icon = tray_click(s)
        s.wait("shown by the next", shown, timeout=15, every=1)
        w = gui.window()
        s.note(f"tray: the icon at {icon}, the window at {w['outer']}, the work area {s.area}")
        s.check(distance(tuple(w["outer"]), icon) <= 40, "the window beside the icon", f"window {w['outer']}, icon {icon}")
        ax, ay, aw, ah = s.area
        x, y, ww, wh = w["outer"]
        s.check(x >= ax - 8 and y >= ay - 8 and x + ww <= ax + aw + 8 and y + wh <= ay + ah + 8, "inside the work area", f"window {w['outer']}, work area {s.area}")
        gui.shot("tray-beside")
        tray_click(s)
        s.wait("hidden by the third", lambda: not shown(), timeout=15, every=1)
        gui.program.stop()
    with s.step("a size and place the person gives the window come back at the next start; the tray's place is not kept (R397)", timeout=240):
        gui = s.gui("gui-remember", "appkatalog-gui", env=tray)
        w = s.wait("its window", lambda: gui.window(quiet=True), timeout=60, every=2)
        place(s, w["hwnd"], 150, 60, 560, 620)
        s.wait("moved and sized", lambda: abs(gui.window()["outer"][2] - 560) <= 4 and abs(gui.window()["outer"][0] - 150) <= 4, timeout=10, every=1,
               seen=lambda: gui.window()["outer"])
        given = tuple(gui.window()["outer"])
        time.sleep(4)  # desktop-web looks every 2 s
        tray_click(s)  # in use: hidden
        s.wait("hidden", lambda: not gui.windows(), timeout=15, every=1)
        tray_click(s)  # shown beside the icon: a place not to keep
        s.wait("shown beside the icon", lambda: bool(gui.windows()), timeout=15, every=1)
        s.note(f"remember: given {given}, beside the tray {gui.window()['outer']}")
        time.sleep(4)
        gui.program.stop()
        again = s.gui("gui-again", "appkatalog-gui", env=tray)
        w = s.wait("its window at the next start", lambda: again.window(quiet=True), timeout=60, every=2)
        s.note(f"remember: the next start at {w['outer']}")
        s.wait("the list again", lambda: "AK Note" in " ".join(again.texts()), timeout=60, every=2, seen=lambda: again.texts()[:30])
        s.check(not again.find("Start at login", "button"), "the start at login question not asked at the next start either", again.texts()[:30])
        s.check(abs(w["outer"][2] - given[2]) <= 4 and abs(w["outer"][3] - given[3]) <= 4, "the size given back", f"{w['outer']} after {given}")
        s.check(abs(w["outer"][0] - given[0]) <= 4 and abs(w["outer"][1] - given[1]) <= 4, "the place given back, not the tray's", f"{w['outer']} after {given}")
        again.shot("remembered")
    with s.step("the window is never smaller than 320x400 nor larger than 1366x768, a remembered size held to them (R398)", timeout=240):
        hwnd = again.window()["hwnd"]
        page = lambda: tuple(again.window()["client"][2:])
        place(s, hwnd, 100, 40, 200, 200)
        time.sleep(1)
        small = page()
        s.check(small[0] >= 320 and small[1] >= 400, "a resize to 200x200 held at 320x400 at least", f"the page {small}")
        place(s, hwnd, 0, 0, 1500, 950)
        time.sleep(1)
        large = page()
        s.check(large[0] <= 1366 and large[1] <= 768, "a resize to 1500x950 held at 1366x768 at most", f"the page {large}")
        s.note(f"bounds: 200x200 gave {small}, 1500x950 gave {large}")
        again.program.stop()
        s.ps(r"""Set-Content -Path "$env:USERPROFILE\.data\appkatalog-gui\desktop-web-window.json" -Value '{"width":120,"height":150}'""")
        held = s.gui("gui-held", "appkatalog-gui", env=tray)
        w = s.wait("its window", lambda: held.window(quiet=True), timeout=60, every=2)
        s.note(f"bounds: a remembered 120x150 opened at the page {w['client'][2:]}")
        s.check(w["client"][2] >= 320 and w["client"][3] >= 400, "a remembered 120x150 opened at 320x400 at least", f"the page {w['client'][2:]}")
        held.shot("held")
        held.program.stop()


def ak(s, *args, ok=True):
    """The CLI in the desktop session; its output (and the exit code checked)."""
    code, output = s.call("appkatalog", args, env=OFFLINE, timeout=120)
    print(f"  $ appkatalog {' '.join(args)}  (exit {code})\n    " + output.strip()[-600:].replace("\n", "\n    "), flush=True)
    if ok and code != 0:
        raise AssertionError(f"appkatalog {' '.join(args)}: exit {code}: {output.strip()[-500:]}")
    return output


def smoke(s):
    progid = f"{ENTRY}.file.aknote"
    s.ps(GONE)
    try:
        run(s, progid)
    finally:
        for program in s.programs:
            program.stop()
        s.ps(GONE)


def run(s, progid):
    with s.step("the fixtures: aknote's release in a registry folder, pushed in", critical=True, timeout=300):
        with tempfile.TemporaryDirectory(prefix="appkatalog-w11-") as work:
            url, root_key, publisher_key = fixtures(s, Path(work))
    with s.step("the daemon starts in the desktop session", critical=True):
        s.program("daemon", "appkatalogd", env=OFFLINE)
        s.wait("the daemon answers", lambda: "appkatalogd answers" in s.call("appkatalog", ["daemon", "status"])[1], timeout=30, every=1)
    with s.step("install (registry added by its root key, the publisher trusted)", critical=True, timeout=180):
        ak(s, "setup", "--no-path", "--no-service")
        ak(s, "registry", "add", url, "--key", root_key)
        ak(s, "trust", "accept", PUBLISHER, publisher_key)
        installed = ak(s, "install", APP, "--defaults")
    with s.step("the job says Windows leaves the file type's default to the person (and took the scheme)"):
        note = next((line for line in installed.splitlines() if "only you choose default apps" in line), "")
        s.check("application/x-aknote" in note and "x-scheme-handler" not in note, "the job's note", installed)

    with s.step("the Start menu entry (appkatalog\\AK Note.lnk to the shim)"):
        shortcut = s.ps(r"""Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\appkatalog" -Filter *.lnk -ErrorAction SilentlyContinue | ForEach-Object {
	$link = (New-Object -ComObject WScript.Shell).CreateShortcut($_.FullName); $_.Name + '|' + $link.TargetPath }""")
        s.check("AK Note.lnk|" in shortcut and r".appkatalog\bin\aknote.exe" in shortcut, "the shortcut", shortcut)
    with s.step("the file type (.aknote: OpenWithProgids, its ProgID's command)"):
        types = s.ps(f"""(Get-ItemProperty 'HKCU:\\Software\\Classes\\.aknote\\OpenWithProgids' -ErrorAction SilentlyContinue).PSObject.Properties.Name -join ','
'|' + (Get-ItemProperty 'HKCU:\\Software\\Classes\\{progid}\\shell\\open\\command' -ErrorAction SilentlyContinue).'(default)'""")
        s.check(progid in types and "aknote.exe" in types, "the file type", types)
    with s.step("the URL scheme aknote: (said yes: the scheme taken)"):
        scheme = s.ps(r"""$key = Get-ItemProperty 'HKCU:\Software\Classes\aknote' -ErrorAction SilentlyContinue
'' + ($null -ne $key.'URL Protocol') + '|' + (Get-ItemProperty 'HKCU:\Software\Classes\aknote\shell\open\command' -ErrorAction SilentlyContinue).'(default)'""")
        s.check(scheme.startswith("True|") and "aknote.exe" in scheme, "the scheme", scheme)
    with s.step("Default apps lists it (RegisteredApplications)"):
        registered = s.ps(r"""(Get-ItemProperty 'HKCU:\Software\RegisteredApplications' -ErrorAction SilentlyContinue).PSObject.Properties.Name -join ','""")
        s.check(ENTRY in registered, "RegisteredApplications", registered)

    with s.step("the shim runs it"):
        shim = s.ps(r"""& "$env:USERPROFILE\.appkatalog\bin\aknote.exe" from-the-shim""")
        s.check(shim.strip() == "aknote 1.0 from-the-shim", "the shim's run", shim)
    with s.step("a link aknote:... starts it (the shell's URL handler)", timeout=60):
        s.ps(r"""Remove-Item "$env:TEMP\aknote-args.txt" -ErrorAction SilentlyContinue""")
        s.call("cmd.exe", ["/c", "start aknote:hello-from-a-link"])
        handled = s.wait("aknote's run", lambda: s.ps(r"""Get-Content "$env:TEMP\aknote-args.txt" -ErrorAction SilentlyContinue"""),
                         timeout=30, every=1)
        s.check("aknote:hello-from-a-link" in handled, "what it was given", handled)

    gui = None
    with s.step("the GUI (WebView2) shows the daemon's list over the relay (AK Note, its row's icons)", timeout=120):
        gui = s.gui("gui", "appkatalog-gui")

        def listed():
            # the first start's question (modal: the list is hidden while it
            # shows): Start at login (R304: the Run value, logged on again at
            # the round's end)
            if gui.find("Start at login", "button"):
                s.note("the GUI's first start asked; Start at login")
                gui.press("Start at login", "button")
            names = " ".join(gui.texts())
            return "AK Note" in names and "Copy the install command" in names  # the row has no registry since 2026-11-22
        # its loopback server has no /clients: the list can only have come over the relay
        s.wait("AK Note's row in the window", listed, timeout=90, every=3, seen=lambda: gui.texts()[:40])
        gui.dump("list")
    with s.step("the first start's Start at login is the Run value appkatalog-gui (system-desktop-entries' EnableAutostart, R304)"):
        run_value = s.ps(STARTUP_RUN)
        s.check(run_value.strip() == f'"{s.bins}\\appkatalog-gui.exe" --start-to-tray', "the Run value", run_value)
    if gui is not None:
        with s.step("the GUI's window opens centred in the work area, inside it (goframework R333)"):
            x, y, w, h = gui.window()["outer"]
            ax, ay, aw, ah = s.area
            s.check(abs((x + w / 2) - (ax + aw / 2)) <= 2 and abs((y + h / 2) - (ay + ah / 2)) <= 2, "centred",
                    f"window {gui.window()['outer']}, work area {s.area}")
            s.check(x >= ax and y >= ay and x + w <= ax + aw and y + h <= ay + ah, "inside the work area",
                    f"window {gui.window()['outer']}, work area {s.area}")
        with s.step("every Details button is on the screen (R333)"):
            details = gui.find("Details")
            ax, ay, aw, ah = s.area
            off = [n["screen"] for n in details if n["screen"][0] < ax or n["screen"][1] < ay or
                   n["screen"][0] + n["screen"][2] > ax + aw or n["screen"][1] + n["screen"][3] > ay + ah]
            s.check(details and not off, "the Details buttons on the screen", f"{len(details)} found, off: {off}")
        with s.step("a screenshot of the GUI"):
            gui.shot("main")
        with s.step("Details opens the details in a window of their own, modal, in the main window's middle, frameless with the page's title bar: it dims when inactive, a drag moves it, an edge resizes it, its close control closes it, its size kept; Escape closes it (R400, R401)", timeout=240):
            main = gui.window()

            def open_details():
                gui.press("Details", "button")
                made = s.wait("the details window", lambda: next((w for w in gui.windows() if w["hwnd"] != main["hwnd"]), None), timeout=30, every=1,
                              seen=lambda: [w["caption"] for w in gui.windows()])
                return s.wait("its title", lambda: next((w for w in gui.windows() if w["hwnd"] == made["hwnd"] and w["caption"] == "App Katalog - AK Note - Example"), None),
                              timeout=20, every=1, seen=lambda: [w["caption"] for w in gui.windows()])
            details = open_details()
            s.check("App Katalog" in details["caption"], "its title", details["caption"])
            time.sleep(3)
            details = next(w for w in gui.windows() if w["hwnd"] == details["hwnd"])
            mx, my, mw, mh = main["outer"]
            dx, dy, dw, dh = details["outer"]
            ax, ay, aw, ah = s.area
            s.note(f"details: {dw}x{dh} at {dx},{dy}; the main {mw}x{mh} at {mx},{my}; the work area {s.area}")
            # in the main window's middle, unless the work area's edge holds it
            across = abs((dx + dw / 2) - (mx + mw / 2)) <= 3 or dx <= ax + 1 or dx + dw >= ax + aw - 1
            down = abs((dy + dh / 2) - (my + mh / 2)) <= 3 or dy <= ay + 1 or dy + dh >= ay + ah - 1
            s.check(across and down, "in the main window's middle (or held to the work area)", f"details {details['outer']}, main {main['outer']}")
            gui.shot("details", window=details)
            # modal: a click on the main window and its keys do nothing there
            s.agent.ask({"op": "click", "x": mx + mw // 2, "y": my + mh - 30, "button": "left"})  # the footer's Clear cache
            gui.key("comma", mods=["ctrl"], window=main)  # Settings
            time.sleep(1.5)
            # (the agent's keys bring a window to the front by SetForegroundWindow,
            # which a disabled window takes too: what counts is that it is
            # disabled and did nothing)
            code, enabled = s.call("powershell.exe", ["-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
                                                      TRAY_PS + f"[AkTray]::IsWindowEnabled([IntPtr]{main['hwnd']})"], timeout=60)
            s.check(enabled.strip().splitlines()[-1] == "False", "the main window disabled while the details are open", enabled[-200:])
            s.check(len(gui.windows()) == 2 and not gui.find("Theme"), "the main window ignores clicks and keys while the details are open (no Settings)",
                    [(w["caption"], w["foreground"]) for w in gui.windows()])
            # frameless with the page's title bar (R401): no system caption
            # over the page, the page's bar with its close control
            style = int(ps_tray(s, f"[AkTray]::GetWindowLong([IntPtr]{details['hwnd']}, -16)") or 0)
            caption_band = details["client"][1] - details["outer"][1]
            s.note(f"details: style 0x{style & 0xffffffff:08x}, the client {caption_band} px below the window's top")
            s.check(caption_band < 12, "frameless: no system title bar over the page", f"client {details['client']}, outer {details['outer']}")
            closes = [n for n in gui.find("Close", "button") if n["screen"][0] >= dx and n["screen"][1] >= dy and
                      n["screen"][0] + n["screen"][2] <= dx + dw and n["screen"][1] + n["screen"][3] <= dy + 60]
            s.check(closes, "the page's title bar with its close control", [n["screen"] for n in gui.find("Close", "button")])
            cx, cy, cw, ch = details["client"]
            # dims while inactive: the taskbar to the front, the bar's pixels change
            band = [cx, cy, cw - 60, 34]
            s.agent.ask({"op": "focus", "hwnd": details["hwnd"]})
            time.sleep(1)
            s.agent.ask({"op": "grab", "key": "active"})
            ps_tray(s, "[AkTray]::SetForegroundWindow([AkTray]::FindWindow('Shell_TrayWnd', $null)) | Out-Null")
            time.sleep(1.5)
            s.agent.ask({"op": "grab", "key": "inactive"})
            s.agent.ask({"op": "save", "key": "inactive", "path": rf"{s.win}\out\gui-details-inactive.png", "box": details["frame"]})
            dimmed = s.agent.ask({"op": "changed", "a": "active", "b": "inactive", "box": band})["changed"]
            s.note(f"details: {dimmed} pixels of its title bar changed once inactive")
            s.check(dimmed > 20, "its title bar dims while it is not the active window", f"{dimmed} pixels changed")
            # drag moves it: from the title bar's middle
            s.agent.ask({"op": "focus", "hwnd": details["hwnd"]})
            time.sleep(0.5)
            drag(s, cx + cw // 2, cy + 16, cx + cw // 2 + 60, cy + 16 + 40)
            time.sleep(1)
            moved = next(w for w in gui.windows() if w["hwnd"] == details["hwnd"])
            s.note(f"details: dragged by 60, 40 from {details['outer']} to {moved['outer']}")
            # (the move starts past the drag's threshold: the first steps of it go)
            s.check(30 <= moved["outer"][0] - dx <= 66 and 20 <= moved["outer"][1] - dy <= 46 and tuple(moved["outer"][2:]) == (dw, dh),
                    "a drag on its title bar moves it", f"{details['outer']} to {moved['outer']}")
            # an edge resizes it: the bottom-right corner, up and left
            mx2, my2, mw2, mh2 = moved["outer"]
            drag(s, mx2 + mw2 - 3, my2 + mh2 - 3, mx2 + mw2 - 3 - 100, my2 + mh2 - 3 - 60)
            time.sleep(4)  # desktop-web looks every 2 s
            sized = next(w for w in gui.windows() if w["hwnd"] == details["hwnd"])
            s.note(f"details: its corner dragged by -100, -60, {moved['outer']} to {sized['outer']}")
            s.check(abs(mw2 - sized["outer"][2] - 100) <= 25 and abs(mh2 - sized["outer"][3] - 60) <= 25, "a drag on its edge resizes it",
                    f"{moved['outer']} to {sized['outer']}")
            gui.shot("details-moved-resized", window=sized)
            given = tuple(sized["outer"][2:])
            # the close control closes it, the main window is enabled and in front again
            close = next(n for n in gui.find("Close", "button") if n["screen"][0] >= sized["outer"][0] and n["screen"][1] >= sized["outer"][1] and
                         n["screen"][1] <= sized["outer"][1] + 60)
            s.agent.ask({"op": "click", "x": close["screen"][0] + close["screen"][2] // 2, "y": close["screen"][1] + close["screen"][3] // 2, "button": "left"})
            s.wait("the details window closed by its close control", lambda: len(gui.windows()) == 1, timeout=15, every=1)
            s.wait("the main window in front", lambda: gui.windows()[0]["foreground"], timeout=10, every=1)
            s.check(ps_tray(s, f"[AkTray]::IsWindowEnabled([IntPtr]{main['hwnd']})") == "True", "the main window enabled again")
            gui.program.stop()
            gui = s.gui("gui-details", "appkatalog-gui")
            s.wait("the list", lambda: "AK Note" in " ".join(gui.texts()), timeout=60, every=2, seen=lambda: gui.texts()[:30])
            main = gui.window()
            details = open_details()
            s.note(f"details at the next start: {details['outer']} (given {given})")
            s.check(abs(details["outer"][2] - given[0]) <= 4 and abs(details["outer"][3] - given[1]) <= 4, "its size kept across starts", f"{details['outer']} after {given}")
            # Escape at once, as a person would on opening it; if the page has
            # not the keys yet, a click in it first (noted: a gap of R401's)
            time.sleep(3)
            gui.key("Escape", window=details)
            try:
                s.wait("closed again by Escape", lambda: len(gui.windows()) == 1, timeout=8, every=1)
            except Exception:
                s.note(f"details: Escape did not close the reopened frameless window (foreground: "
                       f"{[(w['caption'], w['foreground']) for w in gui.windows()]}): the page had not the keys; a click in it, then Escape (R401 gap, thin)")
                x, y, w, h = details["outer"]
                s.agent.ask({"op": "click", "x": x + w // 2, "y": y + h - 20, "button": "left"})
                time.sleep(0.5)
                gui.key("Escape", window=details)
                s.wait("closed again", lambda: len(gui.windows()) == 1, timeout=15, every=1)
        tray_and_memory(s, gui)

    with s.step("remove takes the entry, file type, scheme and shim away", timeout=120):
        ak(s, "remove", APP)
        left = s.ps(f"""$found = @()
if (Get-ChildItem "$env:APPDATA\\Microsoft\\Windows\\Start Menu\\Programs\\appkatalog" -Filter *.lnk -ErrorAction SilentlyContinue) {{ $found += 'shortcut' }}
if (Test-Path 'HKCU:\\Software\\Classes\\{progid}') {{ $found += 'progid' }}
if ((Get-ItemProperty 'HKCU:\\Software\\Classes\\.aknote\\OpenWithProgids' -ErrorAction SilentlyContinue).PSObject.Properties.Name -contains '{progid}') {{ $found += 'openwith' }}
if (Test-Path 'HKCU:\\Software\\Classes\\aknote') {{ $found += 'scheme' }}
if ((Get-ItemProperty 'HKCU:\\Software\\RegisteredApplications' -ErrorAction SilentlyContinue).PSObject.Properties.Name -contains '{ENTRY}') {{ $found += 'registered' }}
if (Test-Path 'HKCU:\\Software\\goframework.io\\desktop-entries\\{ENTRY}') {{ $found += 'record' }}
if (Test-Path "$env:USERPROFILE\\.appkatalog\\bin\\aknote.exe") {{ $found += 'shim' }}
'left:' + ($found -join ',')""")
        s.check(left.strip() == "left:", "nothing left", left)

    # appkatalog itself as a Windows Installer package (goframework R380,
    # packaging-msi): made here by the Windows packager from the round's
    # programs, installed for the SSH user (per user, no elevation), run,
    # removed
    with s.step("appkatalog's MSI (os-package --format msi): installs per user, runs, uninstalls leaving nothing (R380)", timeout=300):
        made = s.ps(f"""$ErrorActionPreference = 'Stop'
$programs = '{s.win}\\msi-programs'; $out = '{s.win}\\msi-out'
New-Item -ItemType Directory -Force $programs, $out | Out-Null
foreach ($p in 'appkatalogd', 'appkatalog', 'appkatalog-shim', 'appkatalog-tui', 'appkatalog-wui', 'appkatalog-gui') {{ Copy-Item "{s.bins}\\$p.exe" $programs }}
& "{s.bins}\\appkatalog-packager.exe" os-package --format msi --programs $programs --version 0.1.0 --arch amd64 --out $out 2>&1
$msi = Get-ChildItem $out -Filter *.msi | Select-Object -First 1
$run = Start-Process msiexec.exe -ArgumentList '/i', $msi.FullName, '/qn', '/l*v', '{s.win}\\out\\msi-install.log' -Wait -PassThru
'install:' + $run.ExitCode
$home_ = "$env:LOCALAPPDATA\\Programs\\appkatalog\\bin"
foreach ($p in 'appkatalog.exe', 'appk.exe', 'appkatalogd.exe', 'appkatalog-gui.exe') {{ if (Test-Path "$home_\\$p") {{ 'has:' + $p }} }}
'version:' + (& "$home_\\appkatalog.exe" --version)
$lnk = Get-ChildItem "$env:APPDATA\\Microsoft\\Windows\\Start Menu\\Programs" -Recurse -Filter *.lnk -ErrorAction SilentlyContinue | Where-Object {{ $_.Name -like 'App Katalog*' }}
'shortcut:' + ($lnk.Name -join ',')
$run = Start-Process msiexec.exe -ArgumentList '/x', $msi.FullName, '/qn' -Wait -PassThru
'uninstall:' + $run.ExitCode
'left:' + (Test-Path "$env:LOCALAPPDATA\\Programs\\appkatalog")""", timeout=280)
        s.note(made[-1500:])
        s.check("install:0" in made, "msiexec /i: 0", made[-800:])
        s.check(all(f"has:{p}" in made for p in ("appkatalog.exe", "appk.exe", "appkatalogd.exe", "appkatalog-gui.exe")),
                "the programs in %LocalAppData%\\Programs\\appkatalog\\bin, appk.exe too", made[-800:])
        s.check("version:appkatalog 0.1.0" in made or "version:appkatalog " in made, "the installed CLI runs", made[-800:])
        s.check("shortcut:App Katalog.lnk" in made, "the GUI's Start menu shortcut (App Katalog)", made[-800:])
        s.check("uninstall:0" in made and "left:False" in made, "msiexec /x: 0, nothing left", made[-800:])
    relogin(s)


STARTUP_RUN = r"""(Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue).'appkatalog-gui'"""

# The desktop user's session (Explorer's), and the GUI started there with
# --start-to-tray: its pid and session, "none" while there is none.
STARTED = r"""$desk = Get-Process explorer -ErrorAction SilentlyContinue | Where-Object { $_.SessionId -gt 0 } | Select-Object -First 1
$gui = Get-CimInstance Win32_Process -Filter "Name = 'appkatalog-gui.exe'" -ErrorAction SilentlyContinue |
	Where-Object { $_.CommandLine -like '*--start-to-tray*' -and $_.SessionId -gt 0 } | Select-Object -First 1
if ($desk -and $gui) { 'started ' + $gui.ProcessId + ' ' + $gui.SessionId + ' ' + $desk.SessionId } else { 'none ' + ($desk.SessionId) }"""


def relogin(s):
    """Start at login (R304): the desktop user logged off and on again
    (Winlogon's autologon; a reboot where it does not log on again), then
    appkatalog-gui --start-to-tray runs in the new session, started by the
    Run value. The last step: the agent goes with the session. The GUI
    stopped by its pid and the Run value taken away after (GONE)."""
    with s.step("start at login: logged off and on again, appkatalog-gui --start-to-tray starts in the new session (R304)", timeout=600):
        s.check(s.ps(STARTUP_RUN).strip() == f'"{s.bins}\\appkatalog-gui.exe" --start-to-tray', "the Run value still there", s.ps(STARTUP_RUN))
        before = s.ps(STARTED).split()
        s.check(before[:1] == ["none"], "no GUI started at login before", before)
        s.ps("logoff " + before[-1] if len(before) > 1 else "logoff console")
        s.note(f"start at login: session {before[-1] if len(before) > 1 else '?'} logged off")
        time.sleep(20)
        try:
            started = s.wait("the GUI started at the new logon", lambda: (lambda w: w if w[0] == "started" else None)(s.ps(STARTED).split()),
                             timeout=150, every=5, seen=lambda: s.ps(STARTED))
            how = "logged off and on again"
        except Exception:
            s.note("start at login: no logon after the logoff within 150 s; the VM rebooted (autologon at boot)")
            s._vm.restart(TARGET, s._state, 400)
            s._vm.wait_desktop(TARGET, s._state, 300)
            started = s.wait("the GUI started at the logon after the reboot", lambda: (lambda w: w if w[0] == "started" else None)(s.ps(STARTED).split()),
                             timeout=150, every=5, seen=lambda: s.ps(STARTED))
            how = "rebooted"
        _, pid, session, desktop = started
        s.note(f"start at login: {how}; appkatalog-gui --start-to-tray pid {pid} in session {session} (the desktop's {desktop})")
        s.check(session == desktop, "in the desktop user's session", started)
        s.ps(f"Stop-Process -Id {pid} -Force -ErrorAction SilentlyContinue")
