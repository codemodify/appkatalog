# ftu-windows.ps1 -Root C:\ak-ftu -Method package|script: the first-time-user
# gate's part in the Windows 11 VM, run by e2e/ftu/gate.py in the desktop
# user's session (a scheduled task), the VM offline and a snapshot of it
# restored after. Root holds what ftu-unix.sh's does: site\ (the MSI and
# appkatalog.ps1 at its root, appkatalog.net's directory at site\registry\,
# codemodify.net's registry V1 at site\suite\), suite-v2\, apps.txt
# (id|gui|tui|wui|daemon|syslibs), suite-root.pub, v2.txt, ftu-run.exe.
#
# package: the per-user MSI by msiexec (as a double-click runs it), then
# App Katalog from its Start menu shortcut (the GUI's first start); script:
# Get-Content appkatalog.ps1 | iex (as irm | iex runs it), pointed at the
# local site. Then each app, the update, the removals and the leftovers, as
# on Unix. Lines into Root\results.txt; pictures into Root\shots\; "done".
param([string]$Root, [string]$Method)
$ErrorActionPreference = 'Continue'
$ProgressPreference = 'SilentlyContinue'
$Results = Join-Path $Root 'results.txt'
$Shots = Join-Path $Root 'shots'
New-Item -ItemType Directory -Force $Shots | Out-Null
Set-Content -Path $Results -Value '' -Encoding ASCII
function Put([string]$line) { Add-Content -Path $Results -Value $line -Encoding ASCII }
function Ok([string]$what) { Put "ok   $what" }
function Bad([string]$what) { Put "FAIL $what" }
function Note([string]$what) { Put "note $what" }
function NotRun([string]$what) { Put "notrun $what" }
function Cut([string]$text, [int]$n = 400) { $t = ($text -replace '\s+', ' ').Trim(); if ($t.Length -gt $n) { $t.Substring(0, $n) } else { $t } }
function Check([string]$what, [scriptblock]$test) {
	try { $got = & $test; if ($got) { Ok $what } else { Bad $what } } catch { Bad "${what}: $($_.Exception.Message)" }
}
$Home_ = $env:USERPROFILE
$AkRoot = Join-Path $Home_ '.appkatalog'
$Folder = Join-Path $env:LOCALAPPDATA 'Programs\appkatalog'
$Cli = Join-Path $Folder 'bin\appkatalog.exe'
$Site = 'file:///' + ($Root -replace '\\', '/') + '/site'
$SuiteUrl = "$Site/suite"
# gate.py --site-url: the live site; Root\live.txt holds its URL, the apps' registry's URL and the
# MSI's name: the MSI and the script are downloaded from it, nothing of it is in Root
$Live = Test-Path -LiteralPath (Join-Path $Root 'live.txt')
if ($Live) { $l = @(Get-Content -LiteralPath (Join-Path $Root 'live.txt')); $Site = $l[0].Trim(); $SuiteUrl = $l[1].Trim() }
$Run = Join-Path $Root 'ftu-run.exe'
Add-Type -AssemblyName System.Drawing, System.Windows.Forms
function Shot([string]$name) {
	try {
		$b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
		$bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
		$g = [System.Drawing.Graphics]::FromImage($bmp)
		$g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
		$bmp.Save((Join-Path $Shots "$name.png"), [System.Drawing.Imaging.ImageFormat]::Png)
		$g.Dispose(); $bmp.Dispose()
	} catch { Note "shot ${name}: $($_.Exception.Message)" }
}
function Procs([string]$name) { Get-Process -Name $name -ErrorAction SilentlyContinue }
function WaitProc([string]$name, [int]$seconds) {
	for ($i = 0; $i -lt $seconds; $i++) { if (Procs $name) { return $true }; Start-Sleep -Seconds 1 }
	return [bool](Procs $name)
}
function Windowed([string]$name, [int]$seconds) {
	for ($i = 0; $i -lt $seconds; $i++) {
		$p = Procs $name | Where-Object { $_.MainWindowHandle -ne 0 }
		if ($p) { return ($p | Select-Object -First 1).MainWindowTitle }
		Start-Sleep -Seconds 1
	}
	return $null
}
# a fresh login's Path: the machine's and the user's, as Explorer gives a new program
function FreshPath { [Environment]::ExpandEnvironmentVariables([Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')) }
function Ak([string[]]$args_) {
	$env:Path = FreshPath
	$cli = if (Get-Command appkatalog.exe -ErrorAction SilentlyContinue) { 'appkatalog.exe' } else { $Cli }
	$out = & $cli @args_ 2>&1 | Out-String
	return @{ Out = $out; Code = $LASTEXITCODE }
}
# With sign-in on, webui's open hands the browser a page (Name-open.html in the app's runtime
# folder) that sends it on to the signed link, so that the link is on no command line: the page the
# user's alone, the link on Edge's command line nowhere, and the link taken once by the browser.
function OpenPage([string]$n) {
	$lines = @(Get-CimInstance Win32_Process -Filter "Name = 'msedge.exe'" -ErrorAction SilentlyContinue | ForEach-Object { $_.CommandLine })
	if ($lines -match '127\.0\.0\.1:\d+/?\?') { Bad "run ${n}: the signed link is on Edge's command line" } else { Ok "run ${n}: no signed link on Edge's command line" }
	$m = [regex]::Match(($lines -join "`n"), '([A-Za-z]:\\[^"\r\n]*-open\.html)')
	if (-not $m.Success) { Ok "run ${n}: Edge got the WUI's address (no open page: sign-in off)"; return }
	$page = $m.Groups[1].Value
	$others = @((Get-Acl -LiteralPath $page).Access | Where-Object { $_.AccessControlType -eq 'Allow' -and $_.IdentityReference.Value -notmatch "(\\$([regex]::Escape($env:USERNAME))|NT AUTHORITY\\SYSTEM|BUILTIN\\Administrators)$" } | ForEach-Object { $_.IdentityReference.Value })
	if ($others.Count -eq 0) { Ok "run ${n}: the open page is the person's alone (its access list: the user, SYSTEM, Administrators)" } else { Bad "run ${n}: others may read the open page: $($others -join ', ')" }
	$link = [regex]::Match((Get-Content -LiteralPath $page -Raw), 'url=(http://127\.0\.0\.1:\d+/[^"]*\?[^"]*)"').Groups[1].Value -replace '&amp;', '&'
	if (-not $link) { Bad "run ${n}: the open page sends the browser to no signed loopback link"; return }
	Ok "run ${n}: the open page sends Edge on to the WUI's signed link (loopback)"
	try { $code = [int](Invoke-WebRequest -UseBasicParsing -MaximumRedirection 0 -Uri $link -ErrorAction Stop).StatusCode } catch { $code = [int]$_.Exception.Response.StatusCode }
	if ($code -eq 401 -or $code -eq 403) { Ok "run ${n}: Edge signed in with the link, and only once: the link used again is refused (HTTP $code)" }
	else { Bad "run ${n}: the signed link used again answers HTTP ${code}: Edge never signed in with it" }
}
# Run as the desktop runs it: through Explorer (a .cmd it opens), so the app
# starts outside this scheduled task's job, as from a person's own App Katalog
function RunUI([string]$id, [string]$kind) {
	$name = 'run-' + ($id -replace '[^a-z0-9]', '-') + "-$kind"
	$cmd = Join-Path $Root "$name.cmd"
	$log = Join-Path $Root "$name.out"
	$done = Join-Path $Root "$name.code"
	Remove-Item $log, $done -ErrorAction SilentlyContinue
	Set-Content -Path $cmd -Encoding ASCII -Value "@echo off`r`n`"$Run`" $id $kind > `"$log`" 2>&1`r`necho %ERRORLEVEL% > `"$done`"`r`n"
	Start-Process -FilePath 'explorer.exe' -ArgumentList "`"$cmd`""
	for ($i = 0; $i -lt 60 -and -not (Test-Path $done); $i++) { Start-Sleep -Seconds 1 }
	$code = if (Test-Path $done) { [int]((Get-Content $done -Raw).Trim()) } else { 124 }
	$out = if (Test-Path $log) { Get-Content $log -Raw } else { 'no output (the .cmd did not run in 60 s)' }
	return @{ Out = "$out"; Code = $code }
}
# the baseline: files in the profile and the Start menu, the Run key, the user's Path, tasks
function Scan {
	$lines = @()
	foreach ($top in @($Home_, "$env:ProgramData\Microsoft\Windows\Start Menu")) {
		$lines += Get-ChildItem -LiteralPath $top -Recurse -Force -ErrorAction SilentlyContinue |
			Where-Object { $_.FullName -notmatch '\\AppData\\Local\\(Temp|Microsoft|Packages|D3DSCache|ConnectedDevicesPlatform|CrashDumps)\\|\\AppData\\Roaming\\Microsoft\\Windows\\Recent\\|\\NTUSER|ntuser\.|\\AppData\\Local\\Microsoft\\Edge|\\AppData\\LocalLow\\|UsrClass\.dat|\\ak-ftu\\' } |
			ForEach-Object { $_.FullName }
	}
	$runKey = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue
	if ($runKey) { $lines += $runKey.PSObject.Properties | Where-Object { $_.Name -notlike 'PS*' } | ForEach-Object { "run-key: $($_.Name)" } }
	$lines += ([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') | Where-Object { $_ } | ForEach-Object { "user-path: $_" }
	$lines += Get-ScheduledTask -ErrorAction SilentlyContinue | Where-Object { $_.TaskName -notlike 'ftu-*' } | ForEach-Object { "task: $($_.TaskPath)$($_.TaskName)" }
	$lines += Get-ChildItem 'HKCU:\Software\Classes' -ErrorAction SilentlyContinue | ForEach-Object { "class: $($_.PSChildName)" }
	return $lines | Sort-Object -Unique
}
# a fresh person: nothing of an earlier App Katalog in this user's profile (another tool's run in this
# VM outside a snapshot left e2e/release/check.py's state here once: its registries file:///C:/ak-release);
# taken away and said, so that the baseline and every step start from a first-time user
$earlier = @("$Home_\.appkatalog", "$Home_\.data\appkatalog", "$Home_\.config\appkatalog", (Join-Path $env:LOCALAPPDATA 'Programs\appkatalog')) | Where-Object { Test-Path -LiteralPath $_ }
$runValue = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name appkatalogd -ErrorAction SilentlyContinue
$pathOld = ([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') | Where-Object { $_ -like '*\.appkatalog\bin' -or $_ -like '*\Programs\appkatalog\bin' }
if ($earlier -or $runValue -or $pathOld) {
	Get-Process appkatalog* -ErrorAction SilentlyContinue | Stop-Process -Force
	Start-Sleep -Seconds 2
	foreach ($e in $earlier) { Remove-Item -LiteralPath $e -Recurse -Force -ErrorAction SilentlyContinue }
	Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name appkatalogd -ErrorAction SilentlyContinue
	$keep = ([Environment]::GetEnvironmentVariable('Path', 'User') -split ';') | Where-Object { $_ -and $pathOld -notcontains $_ }
	[Environment]::SetEnvironmentVariable('Path', ($keep -join ';'), 'User')
	Note "setup: an earlier App Katalog's state in this user's profile taken away ($((@($earlier) + @($(if ($runValue) { 'the Run value' })) + @($pathOld)) -join ', ')): not a first-time user before"
}
$Base = Scan

# ---- 1. App Katalog the way a person installs it ----
if ($Live) {
	New-Item -ItemType Directory -Force (Join-Path $Root 'site') | Out-Null
	foreach ($f in @($l[2].Trim(), 'appkatalog.ps1')) {
		Check "download $f from $Site/" { Invoke-WebRequest -UseBasicParsing -Uri "$Site/$f" -OutFile (Join-Path $Root "site\$f"); $true }
	}
}
if ($Method -eq 'package') {
	# the download warning first: the .msi as a browser saved it (Mark of the Web, ZoneId=3),
	# opened from Explorer; SmartScreen's words read through UI Automation, More info pressed,
	# Run anyway not; the dialog closed
	$dl = Join-Path $Root 'download\appkatalog-windows-amd64.msi'
	New-Item -ItemType Directory -Force (Split-Path $dl) | Out-Null
	Copy-Item -LiteralPath (Join-Path $Root 'site\appkatalog-windows-amd64.msi') -Destination $dl
	Set-Content -LiteralPath $dl -Stream Zone.Identifier -Value "[ZoneTransfer]`r`nZoneId=3`r`nHostUrl=https://appkatalog.net/appkatalog-windows-amd64.msi"
	Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
	function UiTexts([string]$label) {
		$root = [System.Windows.Automation.AutomationElement]::RootElement
		foreach ($w in $root.FindAll([System.Windows.Automation.TreeScope]::Children, [System.Windows.Automation.Condition]::TrueCondition)) {
			$p = (Get-Process -Id $w.Current.ProcessId -ErrorAction SilentlyContinue).ProcessName
			if ($p -in @('smartscreen', 'msiexec') -or $w.Current.Name -match 'protected|SmartScreen|Windows Installer|Open File') {
				$texts = @($w.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition) | ForEach-Object { $_.Current.Name } | Where-Object { $_ })
				Note "download warning (${label}): window '$($w.Current.Name)' ($p): $(Cut ($texts -join ' | ') 700)"
			}
		}
	}
	Start-Process -FilePath 'explorer.exe' -ArgumentList "`"$dl`""
	Start-Sleep -Seconds 12
	UiTexts 'opened'
	Shot 'download-warning-1'
	$more = [System.Windows.Automation.AutomationElement]::RootElement.FindFirst([System.Windows.Automation.TreeScope]::Descendants, (New-Object System.Windows.Automation.PropertyCondition([System.Windows.Automation.AutomationElement]::NameProperty, 'More info')))
	if ($more) {
		try { $more.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke() } catch { Note "More info: $($_.Exception.Message)" }
		Start-Sleep -Seconds 3
		UiTexts 'after More info'
		Shot 'download-warning-2'
	} else { Note 'download warning: no "More info" on screen' }
	Get-Process smartscreen -ErrorAction SilentlyContinue | Stop-Process -Force
	Get-Process msiexec -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowHandle -ne 0 } | Stop-Process -Force
	Remove-Item -LiteralPath (Split-Path $dl) -Recurse -Force -ErrorAction SilentlyContinue
	Start-Sleep -Seconds 2
	$msi = Join-Path $Root 'site\appkatalog-windows-amd64.msi'
	$p = Start-Process msiexec.exe -ArgumentList @('/i', "`"$msi`"", '/qn', '/l*v', (Join-Path $Root 'msi.log')) -Wait -PassThru
	Check "install appkatalog: the MSI (msiexec /i, per user, no elevation): exit $($p.ExitCode)" { $p.ExitCode -eq 0 }
	$lnk = Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Recurse -Filter '*.lnk' | Where-Object { $_.Name -like '*App Katalog*' -or $_.Name -like 'appkatalog*' } | Select-Object -First 1
	if ($lnk) {
		Ok "install appkatalog: its Start menu shortcut ($($lnk.Name))"
		Start-Process -FilePath $lnk.FullName | Out-Null
		$title = Windowed 'appkatalog-gui' 60
		if ($title) { Ok "install appkatalog: its first start (the shortcut): the window '$title'" } else { Bad 'install appkatalog: its first start: no App Katalog window in 60 s' }
		Start-Sleep -Seconds 3
		Shot 'appkatalog-first-start'
	} else { Bad 'install appkatalog: no Start menu shortcut' }
} elseif ($Live) {
	$out = & powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "irm '$Site/appkatalog.ps1' | iex; exit `$LASTEXITCODE" 2>&1 | Out-String
	Set-Content -Path (Join-Path $Root 'script-output.txt') -Value $out
	if ($out -match 'is installed') { Ok "install appkatalog: irm $Site/appkatalog.ps1 | iex" }
	else { Bad "install appkatalog: irm $Site/appkatalog.ps1 | iex: $(Cut $out 600)" }
} else {
	$out = & powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "`$env:APPKATALOG_BASE = '$Site/'; Get-Content '$Root\site\appkatalog.ps1' -Raw | iex; exit `$LASTEXITCODE" 2>&1 | Out-String
	Set-Content -Path (Join-Path $Root 'script-output.txt') -Value $out
	if ($out -match 'is installed') { Ok 'install appkatalog: Get-Content appkatalog.ps1 | iex (as irm | iex), pointed at the local site' }
	else { Bad "install appkatalog: Get-Content appkatalog.ps1 | iex (as irm | iex), pointed at the local site: $(Cut $out 600)" }
}
Check 'install appkatalog: appkatalog --version' { (Ak @('--version')).Code -eq 0 }
Check "install appkatalog: a new session finds appkatalog.exe on Path" { $env:Path = FreshPath; [bool](Get-Command appkatalog.exe -ErrorAction SilentlyContinue) }
$s = Ak @('daemon', 'status')
Check "install appkatalog: the daemon answers (appkatalog daemon status)$(if ($s.Code -ne 0) { ': ' + (Cut $s.Out 200) })" { $s.Code -eq 0 }
Check 'install appkatalog: a new session has .appkatalog\bin on Path' { (FreshPath) -like '*\.appkatalog\bin*' }
# nothing added by hand: the edition's own registry (baked in) lists codemodify.net's in its directory (spec 2.4)
$listed = $false
for ($i = 0; $i -lt 45 -and -not $listed; $i++) {
	if ($i % 15 -eq 7) { Ak @('registry', 'refresh') | Out-Null }
	$listed = (Ak @('registry', 'list')).Out -match 'codemodify\.net.*listed by'
	if (-not $listed) { Start-Sleep -Seconds 2 }
}
if ($listed) { Ok "registry: a fresh App Katalog has codemodify.net's registry through appkatalog.net's directory" }
else {
	Bad "registry: codemodify.net's registry not listed through the directory in 90 s: $(Cut (Ak @('registry', 'list')).Out 300)"
	$key = (Get-Content (Join-Path $Root 'suite-root.pub') -Raw).Trim()
	$r = Ak @('registry', 'add', "$SuiteUrl/", '--key', $key)
	Check "registry: the suite registry added by hand instead$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
}
Check 'registry: the suite apps are found (the merged search)' { (Ak @('list')).Out -like '*codemodify.net/*' }
# App Katalog's own things are not apps of its list (the owner, 2026-12-03): no appkatalog.net entry,
# the built-in registry not among the person's; About (self) has its version
$own = @(((Ak @('list')).Out -split "`r?`n") | Where-Object { $_ -match '^appkatalog\.net/' })
if ($own.Count -eq 0) { Ok 'own: appkatalog list shows nothing of appkatalog.net (App Katalog, its runtime)' } else { Bad "own: appkatalog list shows: $($own -join ' | ')" }
if ((Ak @('registry', 'list')).Out -match ' appkatalog\.net ') { Bad 'own: appkatalog registry list shows appkatalog.net' } else { Ok 'own: appkatalog registry list does not show appkatalog.net' }
if ((Ak @('registry', 'list', '--all')).Out -match 'appkatalog\.net.*built in') { Ok 'own: registry list --all shows it built in' } else { Bad 'own: registry list --all does not mark appkatalog.net built in' }
$selfv = (((Ak @('self')).Out -split "`r?`n") | Where-Object { $_ -match '^version\s+' } | Select-Object -First 1) -replace '^version\s+', ''
$akv = (((Ak @('--version')).Out).Trim() -split '\s+')[-1]
if ($selfv -and $selfv -eq $akv) { Ok "own: appkatalog self (About) says App Katalog $selfv" } else { Bad "own: appkatalog self says '$selfv', appkatalog --version '$akv'" }

# ---- 2. each app ----
$Apps = Get-Content (Join-Path $Root 'apps.txt') | Where-Object { $_ } | ForEach-Object {
	$f = $_ -split '\|' | ForEach-Object { ($_ -split ',')[0] }; @{ Id = $f[0]; Gui = $f[1]; Tui = $f[2]; Wui = $f[3]; Daemon = $f[4]; Libs = $f[5]; Name = ($f[0] -split '/')[1] }
}
function StopApp($a) { foreach ($p in @($a.Gui, $a.Tui, $a.Wui)) { if ($p) { Procs $p | Stop-Process -Force -ErrorAction SilentlyContinue } } }
foreach ($a in $Apps) {
	$n = $a.Name
	if ($a.Libs -eq '1') {
		# libmpv-2.dll: every copy in the folders the manifest names (mpv.net's per user and
		# per machine, Chocolatey's mpvnet.portable) taken away for the check, by the
		# gate over SSH (the person here is no administrator; winget needs the network)
		function LibsAsk([string]$what) {
			Remove-Item (Join-Path $Root "libs-$what.done") -ErrorAction SilentlyContinue
			Set-Content (Join-Path $Root "libs-$what.req") 'x'
			for ($i = 0; $i -lt 120; $i++) { if (Test-Path (Join-Path $Root "libs-$what.done")) { return (Get-Content (Join-Path $Root "libs-$what.done") -Raw) }; Start-Sleep -Seconds 1 }
			return ''
		}
		$hidden = @((LibsAsk 'hide') -split "`r?`n" | Where-Object { $_ -match 'libmpv' })
		$seen = @("$env:LOCALAPPDATA\Programs\mpv.net", "$env:ProgramFiles\mpv.net", "$env:ProgramData\chocolatey\lib\mpvnet.portable\tools", "$env:SystemRoot\System32") + ((FreshPath) -split ';' | Where-Object { $_ }) |
			Where-Object { Test-Path -LiteralPath (Join-Path $_ 'libmpv-2.dll') }
		Note "syslibs ${n}: hidden $($hidden.Count) copies; libmpv-2.dll still seen in: $(if ($seen) { ($seen -join '; ').Replace($Home_, '~') } else { 'none' })"
		$r = Ak @('install', $a.Id)
		if ($r.Code -ne 0 -and $r.Out -like '*winget install --exact --id mpv.net*') { Ok "syslibs ${n}: without libmpv the install is refused and says: winget install --exact --id mpv.net" }
		else { Bad "syslibs ${n}: without libmpv: exit $($r.Code), want a refusal with winget install --exact --id mpv.net: $(Cut $r.Out)" }
		if ($hidden.Count -gt 0) {
			LibsAsk 'show' | Out-Null
			Note "syslibs ${n}: mpv.net put back by hand (winget install needs the network; it was installed in this VM before)"
			$r = Ak @('install', $a.Id)
			Check "syslibs ${n}: Retry: the install passes once libmpv is there$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
		} else { NotRun "syslibs ${n}: no mpv.net in this VM to put back offline"; continue }
	} else {
		$r = Ak @('install', $a.Id)
		Check "install ${n}$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
	}
	if (-not (Test-Path (Join-Path $AkRoot ("apps\" + ($a.Id -replace '/', '\'))))) { Bad "install ${n}: no .appkatalog\apps\$($a.Id)"; continue }
	# each program installed says the version installed (v1.txt) to --version
	$want = (Get-Content (Join-Path $Root 'v1.txt') -TotalCount 1).Trim()
	foreach ($p in @($a.Daemon, $a.Tui, $a.Gui) | Where-Object { $_ }) {
		$exe = Join-Path $AkRoot ("apps\" + ($a.Id -replace '/', '\') + "\$want\bin\$p.exe")
		$got = try { ((& $exe --version 2>&1 | Out-String) -split "`r?`n" | Where-Object { $_ } | Select-Object -First 1) } catch { "$_" }
		if ("$got" -like "*$want*") { Ok "version ${n}: $p --version: $got" } else { Bad "version ${n}: $p --version says '$(Cut "$got" 200)', want $want" }
	}
	$r = RunUI $a.Id 'gui'
	Check "run ${n}: Run (Desktop)$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
	$title = Windowed $a.Gui 25
	if ($title -ne $null) { Ok "run ${n}: $($a.Gui) shows its window '$title'" } else { Bad "run ${n}: no window of $($a.Gui) in 25 s (running: $([bool](Procs $a.Gui)))" }
	Start-Sleep -Seconds 2
	Shot "$n-1-gui"
	if ($a.Daemon) { Check "run ${n}: its daemon $($a.Daemon) started with the GUI" { WaitProc $a.Daemon 20 } }
	if ($n -eq 'commander') {
		Start-Sleep -Seconds 5
		$sources = @(Get-CimInstance Win32_Process -Filter "Name = 'commander-plugins.exe'" -ErrorAction SilentlyContinue | ForEach-Object { ($_.CommandLine -split ' ')[-1] } | Sort-Object -Unique)
		if ($sources -match 'zip') { Ok "run commander: its archive and remote sources run (commander-plugins by name: $($sources -join ' '))" }
		else { Bad "run commander: no commander-plugins sources running (seen: '$($sources -join ' ')')" }
	}
	if ($a.Tui) {
		$r = RunUI $a.Id 'tui'
		Check "run ${n}: Run (Terminal)$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
		Check "run ${n}: $($a.Tui) is running in a terminal window" { WaitProc $a.Tui 15 }
		Start-Sleep -Seconds 3
		Shot "$n-2-tui"
	}
	if ($a.Wui) {
		$before = @(Procs 'msedge').Count
		$r = RunUI $a.Id 'wui'
		Check "run ${n}: Run (Web)$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
		Check "run ${n}: $($a.Wui) is serving" { WaitProc $a.Wui 15 }
		$edge = $false
		for ($i = 0; $i -lt 15 -and -not $edge; $i++) { Start-Sleep -Seconds 1; $edge = @(Procs 'msedge').Count -gt $before }
		$asked = if (Procs 'OpenWith') { '; Windows asks which app opens it (the Open with chooser)' } else { '' }
		if ($edge) { Ok "run ${n}: the browser (Edge) opened" } else { Bad "run ${n}: no browser opened in 15 s (Run's words: $(Cut $r.Out 200); default for http: $((Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\Shell\Associations\UrlAssociations\http\UserChoice' -ErrorAction SilentlyContinue).ProgId)$asked)" }
		Start-Sleep -Seconds 4
		Shot "$n-3-wui"
		if ($edge) { OpenPage $n }
		Procs 'msedge' | Stop-Process -Force -ErrorAction SilentlyContinue
	}
	StopApp $a
	Start-Sleep -Seconds 1
}

# ---- 3. update to V2 ----
if ($Live) { Note "update: the live site holds one version of each app: the update finds nothing newer, $((Get-Content (Join-Path $Root 'v2.txt') -TotalCount 1).Trim()) stays" }
else {
	Remove-Item -LiteralPath (Join-Path $Root 'site\suite') -Recurse -Force
	Copy-Item -LiteralPath (Join-Path $Root 'suite-v2') -Destination (Join-Path $Root 'site\suite') -Recurse
}
$r = Ak @('registry', 'refresh')
Check "update: the registry refreshed (V2 published)$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
$V2 = (Get-Content (Join-Path $Root 'v2.txt') -TotalCount 1).Trim()
foreach ($a in $Apps) {
	$n = $a.Name
	$appDir = Join-Path $AkRoot ("apps\" + ($a.Id -replace '/', '\'))
	if (-not (Test-Path $appDir)) { NotRun "update ${n}: not installed"; continue }
	$pass = Join-Path $Root 'vault-pass.txt'
	function SecretVault([string[]]$a) {
		$env:Path = FreshPath
		$o1 = Join-Path $Root 'sv-out.txt'; $o2 = Join-Path $Root 'sv-err.txt'; $in = Join-Path $Root 'sv-in.txt'
		Set-Content -Path $in -Value '' -NoNewline
		$exe = (Get-Command secretvault.exe -ErrorAction SilentlyContinue).Source
		if (-not $exe) { return @{ Out = 'secretvault.exe is not on Path'; Code = 127 } }
		# (named in full: 'sv' is PowerShell's alias of Set-Variable, and an alias wins over a function)
		# not -Wait: that waits for the secretvaultd it starts too; the handle taken at once, or ExitCode reads empty
		$p = Start-Process -FilePath $exe -ArgumentList ($a | ForEach-Object { '"' + $_ + '"' }) -PassThru -NoNewWindow -RedirectStandardOutput $o1 -RedirectStandardError $o2 -RedirectStandardInput $in
		$null = $p.Handle
		$ended = $p.WaitForExit(120000)
		if (-not $ended) { Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue }
		$text = ((Get-Content $o1 -Raw -ErrorAction SilentlyContinue) + ' ' + (Get-Content $o2 -Raw -ErrorAction SilentlyContinue)).Trim()
		$code = if ($ended) { $p.ExitCode } else { 124 }
		return @{ Out = "$text (exit $code$(if (-not $ended) { ', still running after 120 s' }))"; Code = $code }
	}
	if ($n -eq 'secretvault') {
		# the person's vault, with an item, before the update (the owner's first real user)
		Set-Content -Path $pass -Value 'ftu gate passphrase, not a secret' -Encoding ASCII -NoNewline
		$v = SecretVault @('init', '--passphrase-file', $pass)
		if ($v -isnot [hashtable]) { Note "update secretvault: init's helper gave $(if ($null -eq $v) { 'nothing' } else { $v.GetType().FullName + ': ' + (Cut ($v | Out-String)) })" }
		Note "update secretvault: after init, its programs: $((Get-CimInstance Win32_Process -Filter "Name like 'secretvault%'" | ForEach-Object { $_.Name + ' ' + $_.ExecutablePath }) -join '; '); the daemon's log: $(Cut ((Get-Content "$Home_\.data\secretvault\secretvaultd.log" -Tail 8 -ErrorAction SilentlyContinue) -join ' | ') 600); sv-out/err: $(Cut ((Get-Content (Join-Path $Root 'sv-out.txt'), (Join-Path $Root 'sv-err.txt') -ErrorAction SilentlyContinue) -join ' | '))"
		Check "update secretvault: a vault made before the update (secretvault init)$(if ($v.Code -ne 0) { ': ' + (Cut $v.Out) })" { $v.Code -eq 0 }
		$env:Path = FreshPath
		$o = 'ftu-item-42' | & secretvault.exe set --passphrase-file $pass ftu-item 2>&1 | Out-String
		Check "update secretvault: an item stored in it$(if ($LASTEXITCODE -ne 0) { ': ' + (Cut $o) })" { $LASTEXITCODE -eq 0 }
	}
	$r = Ak @('update', $a.Id)
	$active = Join-Path $appDir '.appkatalog\active'
	for ($i = 0; $i -lt 60; $i++) { if ((Test-Path $active) -and ((Get-Content $active -TotalCount 1).Trim() -eq $V2)) { break }; Start-Sleep -Seconds 1 }
	$got = if (Test-Path $active) { (Get-Content $active -TotalCount 1).Trim() } else { '' }
	if ($got -eq $V2) { Ok "update ${n}: $V2 active" } else { Bad "update ${n}: active '$got', want ${V2}: $(Cut $r.Out 300)" }
	if ($n -eq 'secretvault') {
		SecretVault @('lock', '--all') | Out-Null
		Procs $a.Daemon | Stop-Process -Force -ErrorAction SilentlyContinue
		Start-Sleep -Seconds 2
		$v = SecretVault @('get', '--passphrase-file', $pass, 'ftu-item')
		if ($v.Code -eq 0 -and $v.Out -match '^ftu-item-42 \(exit 0\)$') { Ok "update secretvault: after the update $V2 opens the vault, the item intact" } else { Bad "update secretvault: after the update the item reads: $(Cut $v.Out 200)" }
	}
	$r = RunUI $a.Id 'gui'
	$p = $null
	for ($i = 0; $i -lt 15 -and -not $p; $i++) { Start-Sleep -Seconds 1; $p = Procs $a.Gui | Where-Object { $_.Path -like "*\$V2\*" } }
	if ($p) { Ok "update ${n}: Run starts ${V2}'s $($a.Gui)" } else { Bad "update ${n}: no $($a.Gui) of $V2 running after Run: $(Cut $r.Out 200)" }
	StopApp $a
}

# ---- 4. uninstall each app ----
foreach ($a in $Apps) {
	$n = $a.Name
	$appDir = Join-Path $AkRoot ("apps\" + ($a.Id -replace '/', '\'))
	if (-not (Test-Path $appDir)) { NotRun "uninstall ${n}: not installed"; continue }
	StopApp $a
	if ($n -eq 'secretvault') {
		# as the UIs' Remove offers it: "Also delete its data" off; the CLI asks nothing
		$r = Ak @('remove', $a.Id)
		Check "uninstall secretvault: appkatalog remove (its data not asked for: the UIs' default)$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
		Start-Sleep -Seconds 2
		if (-not (Test-Path $appDir)) { Ok 'uninstall secretvault: its programs are gone' } else { Bad 'uninstall secretvault: its programs stay' }
		if (Test-Path "$Home_\.data\secretvault\vaults\default") { Ok "uninstall secretvault: the vault stays (.data\secretvault\vaults\default; .config\secretvault $(if (Test-Path "$Home_\.config\secretvault") { 'stays' } else { 'gone' }))" }
		else { Bad 'uninstall secretvault: the vault was deleted without --data' }
		Remove-Item -LiteralPath "$Home_\.data\secretvault", "$Home_\.config\secretvault", "$env:LOCALAPPDATA\secretvault" -Recurse -Force -ErrorAction SilentlyContinue
		Note 'uninstall secretvault: the kept vault, settings and its socket folder removed by the gate (the person kept them)'
	} else {
		$r = Ak @('remove', $a.Id, '--data')
		Check "uninstall ${n}: appkatalog remove --data$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
	}
	Start-Sleep -Seconds 2
	$left = @()
	if (Test-Path $appDir) { $left += ".appkatalog\apps\$($a.Id)" }
	$left += Get-ChildItem (Join-Path $AkRoot 'bin') -ErrorAction SilentlyContinue | Where-Object { $_.BaseName -in @($a.Gui, $a.Tui, $a.Wui, $a.Daemon) -or $_.BaseName -like "$n*" } | ForEach-Object { ".appkatalog\bin\$($_.Name)" }
	$left += Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu" -Recurse -ErrorAction SilentlyContinue | Where-Object { $_.Name -like "*$n*" } | ForEach-Object { $_.Name }
	$runKey = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -ErrorAction SilentlyContinue
	if ($runKey) { $left += $runKey.PSObject.Properties | Where-Object { "$($_.Value)" -like "*$n*" } | ForEach-Object { "run-key $($_.Name)" } }
	foreach ($d in @("$env:APPDATA\$n", "$env:LOCALAPPDATA\$n", "$Home_\.config\$n", "$Home_\.data\$n")) { if (Test-Path $d) { $left += $d.Replace($Home_, '~') } }
	$procs = Get-Process | Where-Object { $_.Path -and $_.Path -like "$appDir\*" }
	if ($procs) { $left += "running: $(@($procs).Count) process(es) from the removed app ($((@($procs) | ForEach-Object { $_.Name }) -join ','))" }
	if ($left.Count -eq 0) { Ok "uninstall ${n}: nothing left (folder, shims, Start menu, Run key, data, processes)" } else { Bad "uninstall ${n}: left: $($left -join '; ')" }
}

# the two publishers, once their apps were installed (a level is worked out at a publisher's first install; the owner, 2026-12-03): App Katalog and CEF appkatalog.net's, the suite codemodify.net's (gold)
if ($Live) {
	foreach ($pair in @(@('appkatalog.net/appkatalog', '^(green|gold|platinum)'), @('codemodify.net/secretvault', '^(gold|platinum)'))) {
		$info = (Ak @('info', $pair[0])).Out -split "`r?`n"
		$level = ($info | Where-Object { $_ -match '^level\s+' } | Select-Object -First 1) -replace '^level\s+', ''
		$who = ($info | Where-Object { $_ -match '^publisher\s+' } | Select-Object -First 1) -replace '^publisher\s+', ''
		if ($level -match $pair[1]) { Ok "publishers: $($pair[0]): publisher $who, level $level" }
		elseif ($pair[0] -like 'appkatalog.net/*' -and $who -like '*first-install*') { Note "publishers: $($pair[0]): no level: nothing of appkatalog.net installed here (its key pinned at a first install)" }
		else { Bad "publishers: $($pair[0]): level '$level', publisher '$who'" }
	}
}

# ---- 5. uninstall App Katalog ----
Procs 'appkatalog-gui' | Stop-Process -Force -ErrorAction SilentlyContinue
# start at login on, as the GUI's Startup does (ftu-run startup: the same Run value), and an older
# build's own value naming another folder (2026-12-03): uninstall takes every one starting App Katalog's GUI
$RunPath = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
$gui = (Get-Command appkatalog-gui.exe -ErrorAction SilentlyContinue).Source
if (-not $gui) { $gui = Join-Path $env:LOCALAPPDATA 'Programs\App Katalog\bin\appkatalog-gui.exe' }
$o = & $Run startup $gui 2>&1 | Out-String
Check "uninstall appkatalog: start at login turned on (the GUI's Startup)$(if ($LASTEXITCODE -ne 0) { ': ' + (Cut $o) })" { $LASTEXITCODE -eq 0 }
New-ItemProperty -Path $RunPath -Name 'App Katalog (an old build)' -Value '"C:\An Old Build\appkatalog-gui.exe" --start-to-tray' -PropertyType String -Force | Out-Null
function AkRunValues { $k = Get-ItemProperty $RunPath -ErrorAction SilentlyContinue; if ($k) { $k.PSObject.Properties | Where-Object { $_.Name -notlike 'PS*' -and "$($_.Value)" -match 'appkatalog-gui(\.exe)?' } | ForEach-Object { $_.Name } } }
Check "uninstall appkatalog: two start-at-login values before (the Startup's, an older build's): $((AkRunValues) -join ', ')" { @(AkRunValues).Count -ge 2 }
$r = Ak @('uninstall')
Check "uninstall appkatalog: appkatalog uninstall (the person's part: apps, the Run key, Path, folders)$(if ($r.Code -ne 0) { ': ' + (Cut $r.Out) })" { $r.Code -eq 0 }
$leftRun = @(AkRunValues)
if ($leftRun.Count -eq 0) { Ok 'uninstall appkatalog: no start at login left (the Startup''s Run value and an older build''s)' } else { Bad "uninstall appkatalog: start at login left: $($leftRun -join ', ')" }
$installer = New-Object -ComObject WindowsInstaller.Installer
$codes = foreach ($product in $installer.ProductsEx('', '', 7)) { $name = try { $product.InstallProperty('ProductName') } catch { '' }; if ($name -eq 'App Katalog') { $product.ProductCode() } }
if ($codes) {
	foreach ($code in @($codes)) { $p = Start-Process msiexec.exe -ArgumentList @('/x', $code, '/qn') -Wait -PassThru }
	Check "uninstall appkatalog: msiexec /x (Settings' Apps, Uninstall): exit $($p.ExitCode)" { $p.ExitCode -eq 0 }
} else { Bad 'uninstall appkatalog: no App Katalog product installed' }
Start-Sleep -Seconds 3
$After = Scan
$new = $After | Where-Object { $Base -notcontains $_ } | Where-Object { $_ -notmatch '\\AppData\\Local\\Temp|\\Desktop\\desktop.ini|ftu-|\\AppData\\Roaming\\Microsoft\\Windows\\(Recent|PowerShell)' }
# the user cache folder's shared desktop-ui colour cache (os.UserCacheDir: %LOCALAPPDATA% on Windows, ~/.cache elsewhere): said, not counted
$cache = @($new | Where-Object { $_ -match '\\AppData\\Local\\goframework-desktop-ui' })
if ($cache.Count) { Note "uninstall appkatalog: goframework desktop-ui's shared cache stays in %LOCALAPPDATA%\goframework-desktop-ui ($($cache.Count) paths), as ~/.cache's does elsewhere" }
$new = @($new | Where-Object { $_ -notmatch '\\AppData\\Local\\goframework-desktop-ui' -and $_ -notmatch '^run-key: MicrosoftEdgeAutoLaunch' })  # Edge's own, from the Browser step
Set-Content -Path (Join-Path $Root 'left.txt') -Value $new
if ($new) { Bad "uninstall appkatalog: left behind ($(@($new).Count)): $(Cut (($new | Select-Object -First 25 | ForEach-Object { $_.Replace($Home_, '~') }) -join '; ') 1500)" }
else { Ok 'uninstall appkatalog: nothing left (profile files, Start menu, Run key, Path, tasks, classes)' }
$procs = Get-Process | Where-Object { $_.Path -and ($_.Path -like "$AkRoot\*" -or $_.Path -like "$Folder\*") }
if ($procs) { Bad "uninstall appkatalog: processes left: $((@($procs) | ForEach-Object { $_.Name }) -join ', ')" } else { Ok 'uninstall appkatalog: no process of it left' }
Put 'done'
