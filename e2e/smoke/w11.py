"""appkatalog on Windows 11, run by goframework's tools/pretry.py --steps
w11 (its docstring says what `s` gives): a menu app installed through
appkatalog, its Start menu entry, file type and URL scheme
(system-desktop-entries, goframework R304), the defaults said yes to, the
app run through its shim and through its URL scheme, the GUI (desktop-web
thin: WebView2) showing the daemon's list over the relay (R309), its
window centred with its Details buttons on the screen (R333), then the
removal taking everything away.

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

PUBLISHER = "example.com"
APP = "example.com/aknote"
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
Remove-Item -Recurse -Force "$env:USERPROFILE\.appkatalog", "$env:LOCALAPPDATA\appkatalog" -ErrorAction SilentlyContinue"""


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


def ak(s, *args, ok=True):
    """The CLI in the desktop session; its output (and the exit code checked)."""
    code, output = s.call("appkatalog", args, timeout=120)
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
        s.program("daemon", "appkatalogd")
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
            # the first start's question (modal: the list is hidden while it shows): No
            if gui.find("No", "button"):
                s.note("the GUI's first start asked; No")
                gui.press("No", "button")
            names = " ".join(gui.texts())
            return "AK Note" in names and "Copy the install command" in names  # the row has no registry since 2026-11-22
        # its loopback server has no /clients: the list can only have come over the relay
        s.wait("AK Note's row in the window", listed, timeout=90, every=3, seen=lambda: gui.texts()[:40])
        gui.dump("list")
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
