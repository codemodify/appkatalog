#!/usr/bin/env python3
"""appkatalog on Windows 11, in goframework's w11 VM (tools/vm.py), under
its lock: a menu app installed through appkatalog, its Start menu entry,
file type and URL scheme (system-desktop-entries, goframework R304), the
defaults said yes to, the app run through its shim and through its URL
scheme, the GUI (desktop-web thin: WebView2) showing the daemon's list
over the relay (R309), its window centred with its Details buttons on the
screen (R333), then the removal taking everything away.

    python3 e2e/smoke/w11.py [--out DIR] [--keep]

Built here (GOOS=windows) and packed into C:\\gf-tests-appkatalog; the
daemon and the GUI run in Administrator's desktop session (a scheduled
task), the CLI and the checks over SSH as the same user. Nothing reaches
the network: the registry is a folder. The VM is stopped after (unless
it was running) and the folders made are removed (unless --keep).
"""

import argparse
import base64
import fcntl
import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
FRAMEWORK = Path.home() / "go" / "src" / "goframework.io"
VM = FRAMEWORK / "tools" / "vm.py"
CAPPED = FRAMEWORK / "tools" / "capped.sh"
LOCKS = Path(os.environ.get("GOFRAMEWORK_VM_LOCKS",
                            "/tmp/claude-1000/-home-user-go-src-goframework-io/b45893d1-0de7-4321-8266-1cb6c605640a/scratchpad"))
TARGET = "w11"
WIN = r"C:\gf-tests-appkatalog"
PUBLISHER = "example.com"
APP = "example.com/aknote"
ENTRY = "appkatalog-example-com-aknote-aknote"

sys.dont_write_bytecode = True  # no __pycache__ beside the smoke
sys.path.insert(0, str(HERE))
from vm import icon_png  # noqa: E402  (the smoke's fixture icon)

results = []


def step(name, ok, detail=""):
    results.append((name, ok, detail))
    print(("ok   " if ok else "FAIL ") + name + ("" if ok else f": {detail[-800:]}"), flush=True)
    return ok


def go(*args, goos="linux", cwd=REPO, tags=""):
    env = ["env", "-i", f"HOME={Path.home()}", f"PATH={os.environ['PATH']}", "GOPROXY=off", "GOMEMLIMIT=2GiB", "GOFLAGS=-p=4",
           "DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent", f"GOOS={goos}", "GOARCH=amd64", "CGO_ENABLED=0"]
    if tags:
        args = (args[0], "-tags", tags, *args[1:])
    done = subprocess.run([str(CAPPED), *env, "go", *args], cwd=str(cwd), capture_output=True, text=True)
    if done.returncode != 0:
        raise SystemExit(f"go {' '.join(args)}: {done.stdout}{done.stderr}")


def vm(*args, check=False, timeout=900):
    done = subprocess.run([sys.executable, str(VM), *args], capture_output=True, text=True, errors="replace", timeout=timeout)
    if check and done.returncode != 0:
        raise SystemExit(f"vm.py {' '.join(args)}: {done.stdout}{done.stderr}")
    return done


def cmd(command, timeout=300):
    """A cmd.exe command over SSH (Administrator, session 0)."""
    return vm("run", TARGET, "--", command, timeout=timeout)


def ps(script, timeout=300):
    """A PowerShell script over SSH; its output."""
    encoded = base64.b64encode(("$ProgressPreference = 'SilentlyContinue'\n" + script).encode("utf-16-le")).decode()
    done = cmd(f"powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand {encoded}", timeout=timeout)
    return (done.stdout + done.stderr).strip()


def in_session(name, command):
    """Starts command (a cmd.exe line) in Administrator's desktop session, as
    a scheduled task; it goes on after this returns."""
    script = f"""$ErrorActionPreference = 'Stop'
$session = Get-Process explorer -IncludeUserName -ErrorAction SilentlyContinue | Where-Object {{ $_.SessionId -gt 0 -and $_.UserName -like '*\\Administrator' }}
if (-not $session) {{ 'no session'; exit 3 }}
$action = New-ScheduledTaskAction -Execute 'cmd.exe' -WorkingDirectory '{WIN}' -Argument '/c {command.replace("'", "''")}'
$principal = New-ScheduledTaskPrincipal -UserId 'Administrator' -LogonType Interactive -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -Priority 4 -ExecutionTimeLimit (New-TimeSpan -Hours 2)
Register-ScheduledTask -TaskName 'appkatalog-{name}' -Action $action -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName 'appkatalog-{name}'
'started'"""
    return ps(script)


def ak(*args, code=0):
    """The CLI over SSH."""
    quoted = " ".join(f'"{a}"' if " " in a else a for a in args)
    done = cmd(f"{WIN}\\bin\\appkatalog.exe {quoted}")
    output = (done.stdout + done.stderr).strip()
    print(f"  $ appkatalog {' '.join(args)}  (exit {done.returncode})\n    " + output[-600:].replace("\n", "\n    "), flush=True)
    if code is not None and done.returncode != code:
        raise AssertionError(f"appkatalog {' '.join(args)}: exit {done.returncode}: {output[-500:]}")
    return output


def packager(bins, work, *args):
    done = subprocess.run([str(bins / "appkatalog-packager"), *args], capture_output=True, text=True, cwd=str(work), timeout=120)
    if done.returncode != 0:
        raise SystemExit(f"appkatalog-packager {' '.join(args)}: {done.stdout}{done.stderr}")
    return done.stdout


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


def fixtures(work):
    """The Windows programs, the fixture app's release and a registry
    folder, made here; the packager is this machine's."""
    bins, win = work / "host", work / "pack" / "bin"
    bins.mkdir(parents=True)
    win.mkdir(parents=True)
    go("build", "-o", str(bins / "appkatalog-packager"), "./packager")
    for program, package, tags in (("appkatalogd", "./daemon", ""), ("appkatalog", "./cli", ""), ("appkatalog-shim", "./shim", ""), ("appkatalog-gui", "./gui", "thin")):
        go("build", "-o", str(win / f"{program}.exe"), package, goos="windows", tags=tags)
    src = work / "aknote"
    (src / "dist/windows-amd64/bin").mkdir(parents=True)
    (src / "art").mkdir()
    (src / "art/icon.png").write_bytes(icon_png(256))
    (work / "aknote-go").mkdir()
    (work / "aknote-go/go.mod").write_text("module aknote\n\ngo 1.24\n")
    (work / "aknote-go/main.go").write_text(AKNOTE)
    done = subprocess.run(["env", "-i", f"HOME={Path.home()}", f"PATH={os.environ['PATH']}", "GOPROXY=off", "GOWORK=off", "GOOS=windows",
                           "GOARCH=amd64", "CGO_ENABLED=0", "go", "build", "-o", str(src / "dist/windows-amd64/bin/aknote.exe"), "."],
                          cwd=str(work / "aknote-go"), capture_output=True, text=True)
    if done.returncode != 0:
        raise SystemExit(f"aknote: {done.stderr}")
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
    keys, registry = work / "keys", work / "pack" / "registry"
    keys.mkdir()
    printed = packager(bins, work, "key", "new", "--out", str(keys / "publisher.key"), "--publisher", PUBLISHER, "--name", "Example", "--url", "https://example.com")
    publisher_key = printed.splitlines()[0].strip()
    (keys / "proof.json").write_text(printed[printed.index("{"):])
    public = {name: packager(bins, work, "key", "new", "--out", str(keys / f"{name}.key")).splitlines()[0].strip() for name in ("root", "index", "approval")}
    url = "file:///" + WIN.replace("\\", "/") + "/registry/"
    packager(bins, work, "registry", "init", str(registry), "test.example", "--url", url, "--name", "Test registry")
    packager(bins, work, "registry", "keyring", str(registry), "--root", str(keys / "root.key"), "--index", public["index"], "--approval", public["approval"])
    packager(bins, src, "check", ".")
    packager(bins, src, "build", "--version", "1.0", "--seq", "1", ".")
    packager(bins, src, "sign", "--key", str(keys / "publisher.key"), "out/1.0")
    packager(bins, work, "registry", "add", str(registry), str(src / "out/1.0"), "--host", "--proof", str(keys / "proof.json"))
    packager(bins, work, "registry", "build", str(registry), "--index-key", str(keys / "index.key"))
    return url, public["root"], publisher_key


# Reads the GUI's window through UI Automation, in the desktop session (the
# page's accessibility tree, as WebView2 gives it): the window's title and
# whether the names asked for are in it; written to {out}.
UIA = r"""Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$found = @()
$root = [System.Windows.Automation.AutomationElement]::RootElement
$window = $root.FindAll([System.Windows.Automation.TreeScope]::Children, [System.Windows.Automation.Condition]::TrueCondition) |
	Where-Object { $_.Current.Name -like 'appkatalog*' -and $_.Current.ClassName -notlike 'ConsoleWindowClass' } | Select-Object -First 1
if ($window) {
	$found += 'window'
	# the first start's question (modal: the list is hidden while it shows): No
	$no = $window.FindFirst([System.Windows.Automation.TreeScope]::Descendants,
		(New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, 'No')))
	if ($no) {
		$found += 'asked'
		$no.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
		Start-Sleep -Seconds 2
	}
	$names = $window.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition) |
		ForEach-Object { $_.Current.Name }
	foreach ($name in @({names})) {
		if ($names | Where-Object { $_ -like "*$name*" }) { $found += $name }
	}
	# where the window opened (desktop-web centres it in the work area,
	# goframework R333) and whether every Details button is on the screen
	Add-Type -AssemblyName System.Windows.Forms
	$r = $window.Current.BoundingRectangle
	$wa = [System.Windows.Forms.Screen]::FromPoint((New-Object System.Drawing.Point([int]($r.X + $r.Width / 2), [int]($r.Y + $r.Height / 2)))).WorkingArea
	$found += "rect=$([int]$r.X),$([int]$r.Y),$([int]$r.Width),$([int]$r.Height)"
	$found += "area=$($wa.X),$($wa.Y),$($wa.Width),$($wa.Height)"
	$details = @($window.FindAll([System.Windows.Automation.TreeScope]::Descendants,
		(New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, 'Details'))))
	$off = @($details | Where-Object { $b = $_.Current.BoundingRectangle; $b.X -lt $wa.X -or $b.Y -lt $wa.Y -or $b.Right -gt $wa.Right -or $b.Bottom -gt $wa.Bottom })
	$found += "details=$($details.Count),off=$($off.Count)"
}
Set-Content -Path '{out}' -Value ($found -join '|')
"""


def read_window(names):
    """What UI Automation finds in the GUI's window: 'window|<name>|...'."""
    result = f"{WIN}\\uia.txt"
    script = UIA.replace("{out}", result).replace("{names}", ", ".join("'" + n.replace("'", "''") + "'" for n in names))
    ps(f"Remove-Item -Force '{result}' -ErrorAction SilentlyContinue; Set-Content -Path '{WIN}\\uia.ps1' -Value @'\n{script}\n'@")
    in_session("uia", f"start \"\" /min powershell -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File {WIN}\\uia.ps1")
    for _ in range(60):
        time.sleep(1)
        text = ps(f"if (Test-Path '{result}') {{ Get-Content '{result}' }}")
        if text and "CLIXML" not in text:
            return text.strip()
    return ""


SHOT = r"""Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$bounds = [System.Windows.Forms.SystemInformation]::VirtualScreen
$bitmap = New-Object System.Drawing.Bitmap $bounds.Width, $bounds.Height
[System.Drawing.Graphics]::FromImage($bitmap).CopyFromScreen($bounds.Location, [System.Drawing.Point]::Empty, $bounds.Size)
$bitmap.Save('{path}', [System.Drawing.Imaging.ImageFormat]::Png)
"""


def screenshot(out, name):
    """The desktop session's screen, saved in out."""
    path = f"{WIN}\\{name}.png"
    (Path(tempfile.gettempdir()) / "unused").touch(exist_ok=True)
    ps(f"Set-Content -Path '{WIN}\\shot.ps1' -Value @'\n{SHOT.replace('{path}', path)}\n'@")
    in_session("shot", f"start \"\" /min powershell -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File {WIN}\\shot.ps1")
    for _ in range(30):
        time.sleep(1)
        encoded = ps(f"if (Test-Path '{path}') {{ [Convert]::ToBase64String([IO.File]::ReadAllBytes('{path}')) }}", timeout=120)
        if encoded and not encoded.startswith("Test-Path"):
            try:
                (out / f"{name}.png").write_bytes(base64.b64decode(encoded))
                ps(f"Remove-Item -Force '{path}'")
                return out / f"{name}.png"
            except ValueError:
                pass
    return None


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--out", default=str(REPO / f"w11-{time.strftime('%Y%m%d-%H%M%S')}"))
    parser.add_argument("--keep", action="store_true", help="leave the VM's folders (and the VM running)")
    arguments = parser.parse_args()
    out = Path(arguments.out)
    out.mkdir(parents=True, exist_ok=True)
    work = Path(tempfile.mkdtemp(prefix="appkatalog-w11-"))
    lock = open(LOCKS / f"{TARGET}.lock", "w")
    print(f"waiting for {TARGET}'s lock", flush=True)
    fcntl.flock(lock, fcntl.LOCK_EX)
    was_running = "running" in next((line for line in vm("list").stdout.splitlines() if line.startswith(TARGET + "\t")), "")
    try:
        url, root_key, publisher_key = fixtures(work)
        archive = work / "appkatalog-w11.zip"
        with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as packed:
            for path in (work / "pack").rglob("*"):
                if path.is_file():
                    packed.write(path, path.relative_to(work / "pack"))
        if not was_running:
            vm("start", TARGET, check=True, timeout=1800)
        ps(f"Get-Process | Where-Object {{ $_.Path -like '{WIN}\\*' -or $_.Path -like \"$env:USERPROFILE\\.appkatalog\\*\" }} | Stop-Process -Force; "
           f"Remove-Item -Recurse -Force '{WIN}', \"$env:USERPROFILE\\.appkatalog\" -ErrorAction SilentlyContinue; New-Item -ItemType Directory '{WIN}' | Out-Null")
        vm("push", TARGET, str(archive), WIN + "\\", check=True)
        ps(f"Expand-Archive -Path '{WIN}\\appkatalog-w11.zip' -DestinationPath '{WIN}' -Force")
        run(out, url, root_key, publisher_key)
    finally:
        try:
            ps(f"Get-Process | Where-Object {{ $_.Path -like '{WIN}\\*' -or $_.Path -like \"$env:USERPROFILE\\.appkatalog\\*\" }} | Stop-Process -Force; "
               "Get-ScheduledTask -TaskName 'appkatalog-*' -ErrorAction SilentlyContinue | Unregister-ScheduledTask -Confirm:$false")
            if not arguments.keep:
                ps(f"Start-Sleep 2; Remove-Item -Recurse -Force '{WIN}', \"$env:USERPROFILE\\.appkatalog\", \"$env:LOCALAPPDATA\\appkatalog\" -ErrorAction SilentlyContinue")
                if not was_running:
                    vm("stop", TARGET)
        finally:
            fcntl.flock(lock, fcntl.LOCK_UN)
            shutil.rmtree(work, ignore_errors=True)
    (out / "summary.json").write_text(json.dumps([{"step": n, "ok": o, "detail": d} for n, o, d in results], indent=1))
    failed = [n for n, o, _ in results if not o]
    print(f"w11: {'PASS' if not failed else 'FAIL ' + ', '.join(failed)}; results in {out}")
    sys.exit(1 if failed else 0)


def run(out, url, root_key, publisher_key):
    started = in_session("daemon", f"{WIN}\\bin\\appkatalogd.exe > {WIN}\\appkatalogd.log 2>&1")
    if not step("the daemon starts in the desktop session", "started" in started, started):
        return
    for _ in range(30):
        time.sleep(1)
        if "appkatalogd answers" in ak("daemon", "status", code=None):
            break
    try:
        ak("setup", "--no-path", "--no-service")
        ak("registry", "add", url, "--key", root_key)
        ak("trust", "accept", PUBLISHER, publisher_key)
        installed = ak("install", APP, "--defaults")
        step("install", True)
    except AssertionError as error:
        step("install", False, str(error))
        print(ps(f"Get-Content '{WIN}\\appkatalogd.log' -Tail 40"))
        return
    note = next((line for line in installed.splitlines() if "only you choose default apps" in line), "")
    step("the job says Windows leaves the file type's default to the person (and took the scheme)",
         "application/x-aknote" in note and "x-scheme-handler" not in note, installed)

    shortcut = ps(r"""Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\appkatalog" -Filter *.lnk -ErrorAction SilentlyContinue | ForEach-Object {
	$link = (New-Object -ComObject WScript.Shell).CreateShortcut($_.FullName); $_.Name + '|' + $link.TargetPath }""")
    step("the Start menu entry (appkatalog\\AK Note.lnk to the shim)", "AK Note.lnk|" in shortcut and r".appkatalog\bin\aknote.exe" in shortcut, shortcut)
    progid = f"{ENTRY}.file.aknote"
    types = ps(f"""(Get-ItemProperty 'HKCU:\\Software\\Classes\\.aknote\\OpenWithProgids' -ErrorAction SilentlyContinue).PSObject.Properties.Name -join ','
'|' + (Get-ItemProperty 'HKCU:\\Software\\Classes\\{progid}\\shell\\open\\command' -ErrorAction SilentlyContinue).'(default)'""")
    step("the file type (.aknote: OpenWithProgids, its ProgID's command)", progid in types and r"aknote.exe" in types, types)
    scheme = ps(r"""$key = Get-ItemProperty 'HKCU:\Software\Classes\aknote' -ErrorAction SilentlyContinue
'' + ($null -ne $key.'URL Protocol') + '|' + (Get-ItemProperty 'HKCU:\Software\Classes\aknote\shell\open\command' -ErrorAction SilentlyContinue).'(default)'""")
    step("the URL scheme aknote: (said yes: the scheme taken)", scheme.startswith("True|") and "aknote.exe" in scheme, scheme)
    registered = ps(r"""(Get-ItemProperty 'HKCU:\Software\RegisteredApplications' -ErrorAction SilentlyContinue).PSObject.Properties.Name -join ','""")
    step("Default apps lists it (RegisteredApplications)", ENTRY in registered, registered)

    shim = ps(r"""& "$env:USERPROFILE\.appkatalog\bin\aknote.exe" from-the-shim""")
    step("the shim runs it", shim.strip() == "aknote 1.0 from-the-shim", shim)
    ps(r"""Remove-Item "$env:TEMP\aknote-args.txt" -ErrorAction SilentlyContinue""")
    in_session("url", "start aknote:hello-from-a-link")
    handled = ""
    for _ in range(20):
        time.sleep(1)
        handled = ps(r"""Get-Content "$env:TEMP\aknote-args.txt" -ErrorAction SilentlyContinue""")
        if handled:
            break
    step("a link aknote:... starts it (the shell's URL handler)", "aknote:hello-from-a-link" in handled, handled or "nothing ran")

    in_session("gui", f"start \"\" /min cmd /c \"{WIN}\\bin\\appkatalog-gui.exe > {WIN}\\gui.log 2>&1\"")
    seen = ""
    for _ in range(20):
        time.sleep(3)
        seen = read_window(["AK Note", "Test registry", "Details"])
        if "AK Note" in seen:
            break
    # its loopback server has no /clients: the list can only have come over the relay
    step("the GUI (WebView2) shows the daemon's list over the relay (AK Note, Test registry)",
         seen.startswith("window") and "AK Note" in seen and "Test registry" in seen,
         seen + "\n" + ps(f"Get-Content '{WIN}\\gui.log' -Tail 20 -ErrorAction SilentlyContinue"))
    fields = dict(part.split("=", 1) for part in seen.replace(",off=", "|off=").split("|") if "=" in part)
    try:
        x, y, w, h = (int(v) for v in fields["rect"].split(","))
        ax, ay, aw, ah = (int(v) for v in fields["area"].split(","))
        centred = abs((x + w / 2) - (ax + aw / 2)) <= 2 and abs((y + h / 2) - (ay + ah / 2)) <= 2 and x >= ax and y >= ay and x + w <= ax + aw and y + h <= ay + ah
    except (KeyError, ValueError):
        centred = False
    step("the GUI's window opens centred in the work area, inside it (goframework R333)", centred, seen)
    step("every Details button is on the screen (R333)", int(fields.get("details", "0")) > 0 and fields.get("off") == "0", seen)
    shot = screenshot(out, "gui")
    step("a screenshot of the GUI", shot is not None, "")

    ak("remove", APP)
    left = ps(f"""$found = @()
if (Get-ChildItem "$env:APPDATA\\Microsoft\\Windows\\Start Menu\\Programs\\appkatalog" -Filter *.lnk -ErrorAction SilentlyContinue) {{ $found += 'shortcut' }}
if (Test-Path 'HKCU:\\Software\\Classes\\{progid}') {{ $found += 'progid' }}
if ((Get-ItemProperty 'HKCU:\\Software\\Classes\\.aknote\\OpenWithProgids' -ErrorAction SilentlyContinue).PSObject.Properties.Name -contains '{progid}') {{ $found += 'openwith' }}
if (Test-Path 'HKCU:\\Software\\Classes\\aknote') {{ $found += 'scheme' }}
if ((Get-ItemProperty 'HKCU:\\Software\\RegisteredApplications' -ErrorAction SilentlyContinue).PSObject.Properties.Name -contains '{ENTRY}') {{ $found += 'registered' }}
if (Test-Path 'HKCU:\\Software\\goframework.io\\desktop-entries\\{ENTRY}') {{ $found += 'record' }}
if (Test-Path "$env:USERPROFILE\\.appkatalog\\bin\\aknote.exe") {{ $found += 'shim' }}
'left:' + ($found -join ',')""")
    step("remove takes the entry, file type, scheme and shim away", left.strip() == "left:", left)


if __name__ == "__main__":
    main()
