# vm-windows.ps1 -Phase install|update|remove -A A -B B -Here DIR -App APP
# -Package NAME -Title TITLE: the self-release check's part in the Windows 11
# VM (e2e/release/check.py copies it to C:\ak-release and runs it in the
# desktop session, the VM offline). The staging folders, under Here
# (C:\ak-release\<edition>): site\ (the downloads site: the MSI and
# NAME.ps1 at its root, the registry at site\registry\), site-bad\ (the MSI
# one byte changed), site-badsig\ (the MSI signed by another key). App is
# the edition's own app, Package its MSI's and folder's name, Title its
# product's and window's name.
#
#   install   Administrator's edition taken away first; a damaged MSI and
#             another key's signature refused, nothing installed (the
#             signature checked in PowerShell, ed25519-test.ps1 on RFC 8032's
#             vectors too); then irm | iex
#             as the owner asked (Get-Content NAME.ps1 | iex, the files from
#             file://): the per-user MSI through msiexec, setup (the Run
#             key, Path), the registry, the GUI's window; run again, a repair
#   update    site\ now holds B: a refresh, the daemon updates itself to B
#             into .appkatalog, the MSI's programs (A) hand off to B
#   remove    the MSI removed (msiexec /x)
#
# Each check writes "ok <what>" or "FAIL <what>: <why>" to results-<phase>.txt.
param([string]$Phase, [string]$A, [string]$B, [string]$Here, [string]$App, [string]$Package, [string]$Title)
$ErrorActionPreference = 'Continue'
$ProgressPreference = 'SilentlyContinue'
$Results = Join-Path $Here "results-$Phase.txt"
Set-Content -Path $Results -Value '' -Encoding ASCII
function Ok([string]$what) { Add-Content -Path $Results -Value "ok   $what" -Encoding ASCII }
function Bad([string]$what) { Add-Content -Path $Results -Value "FAIL $what" -Encoding ASCII }
function Note([string]$what) { Add-Content -Path $Results -Value "note $what" -Encoding ASCII }
function Check([string]$what, [scriptblock]$test) {
	try {
		$got = & $test
		if ($got) { Ok $what } else { Bad "$what" }
	} catch { Bad "${what}: $($_.Exception.Message)" }
}
$Root = Join-Path $env:USERPROFILE '.appkatalog'
$Folder = Join-Path $env:LOCALAPPDATA "Programs\$Package"
$Cli = Join-Path $Folder 'bin\appkatalog.exe'
$Site = "file:///" + ($Here -replace '\\', '/') + "/site"
function Version([string]$program) { "$(& $program --version 2>$null | Select-Object -First 1)" }
function Install([hashtable]$envs) {
	$set = ($envs.GetEnumerator() | ForEach-Object { "`$env:$($_.Key) = '$($_.Value)'; " }) -join ''
	$out = & powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "$set Get-Content '$Here\site\$Package.ps1' -Raw | iex; exit `$LASTEXITCODE" 2>&1 | Out-String
	return @{ Out = $out; Code = $LASTEXITCODE }
}
# Products are the installed MSI products named Title, in any context (the
# per-user MSI's too), by Windows Installer's own list: their codes.
function Products {
	$installer = New-Object -ComObject WindowsInstaller.Installer
	foreach ($product in $installer.ProductsEx('', '', 7)) {
		$code = $product.ProductCode()
		$name = try { $product.InstallProperty('ProductName') } catch { '' }
		if ($name -eq $Title) { $code }
	}
}
function Installed { [bool](Products) }
function RemoveMsi {
	Get-Process | Where-Object { $_.Path -and ($_.Path.StartsWith($Folder + '\', [StringComparison]::OrdinalIgnoreCase) -or $_.Path.StartsWith($Root + '\', [StringComparison]::OrdinalIgnoreCase)) } | Stop-Process -Force -ErrorAction SilentlyContinue
	foreach ($code in @(Products)) { Start-Process msiexec.exe -ArgumentList @('/x', $code, '/qn') -Wait | Out-Null }
}
function TakeAway {
	RemoveMsi
	Start-Sleep -Seconds 1
	Remove-Item -LiteralPath $Root -Recurse -Force -ErrorAction SilentlyContinue
	$run = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
	(Get-Item $run).Property | Where-Object { $_ -like '*appkatalog*' } | ForEach-Object { Remove-ItemProperty -Path $run -Name $_ }
	$path = [Environment]::GetEnvironmentVariable('Path', 'User')
	if ($path) {
		$kept = ($path -split ';' | Where-Object { $_ -and $_ -notlike '*\.appkatalog\*' -and $_ -notlike "*\Programs\$Package\*" }) -join ';'
		[Environment]::SetEnvironmentVariable('Path', $kept, 'User')
	}
}

switch ($Phase) {
	'install' {
		TakeAway
		foreach ($each in @('bad', 'badsig')) {
			$r = Install @{ APPKATALOG_BASE = "file:///" + ($Here -replace '\\', '/') + "/site-$each/" }
			Add-Content -Path (Join-Path $Here "install-$each-output.txt") -Value $r.Out
			if ($r.Out -match 'is installed') { Bad "site-${each}: installed: $($r.Out)" }
			elseif (Installed) { Bad "site-${each}: refused, but the MSI installed" }
			elseif (Test-Path -LiteralPath $Root) { Bad "site-${each}: refused, but .appkatalog made" }
			else { Ok "site-$each refused, nothing installed ($((($r.Out -split "`n") | Where-Object { $_ -match 'error' } | Select-Object -First 1).Trim()))" }
		}
		# the script's own Ed25519 (pure PowerShell) on RFC 8032's vectors
		$tests = & powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path (Split-Path $Here) 'ed25519-test.ps1') -Script "$Here\site\$Package.ps1" 2>&1 | Out-String
		foreach ($line in ($tests -split "`r?`n")) { if ($line -match '^(ok|FAIL) ') { Add-Content -Path $Results -Value $line -Encoding ASCII } }
		if ($tests -notmatch 'ok   RFC 8032 test 3') { Bad "ed25519-test.ps1: $tests" }
		$r = Install @{}
		Add-Content -Path (Join-Path $Here 'install-output.txt') -Value $r.Out
		Check "$Package.ps1: a fresh install (Get-Content $Package.ps1 | iex, as irm | iex): the per-user MSI, then setup" { $r.Out -match 'is installed' }
		Check 'the MSI is installed (per user)' { Installed }
		Check 'the signature checked in PowerShell (no openssl.exe here)' { $r.Out -match 'SHA-256 and signature checked' }
		Check "the programs run: $Package's appkatalog.exe --version is $A" { (Version $Cli) -eq "appkatalog $A" }
		Check 'the daemon answers (appkatalog daemon status)' { & $Cli daemon status *> $null; $LASTEXITCODE -eq 0 }
		Check 'the user service: the Run key starts appkatalogd at login' {
			$run = Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run'
			[bool](($run.PSObject.Properties | Where-Object { "$($_.Value)" -like '*appkatalogd*' }))
		}
		Check "Path for new sessions: .appkatalog\bin and the MSI's bin" {
			$path = [Environment]::GetEnvironmentVariable('Path', 'User')
			$path -like '*\.appkatalog\bin*' -and $path -like "*\Programs\$Package\bin*"
		}
		Check 'the registry there (appkatalog registry list)' { ((& $Cli registry list) -join "`n") -like "*$Site/registry/*" }
		Check "the catalogue knows $App $A (appkatalog info)" { ((& $Cli info $App) -join "`n") -like "*$A*" }
		$gui = Join-Path $Folder 'bin\appkatalog-gui.exe'
		Check "the GUI starts (thin, WebView2): its window $Title" {
			Start-Process -FilePath $gui | Out-Null
			$seen = $false
			for ($i = 0; $i -lt 40 -and -not $seen; $i++) {
				Start-Sleep -Seconds 1
				$seen = [bool](Get-Process -Name 'appkatalog-gui' -ErrorAction SilentlyContinue | Where-Object { $_.MainWindowTitle -like "*$Title*" })
			}
			if (-not $seen) { Note "the GUI's windows: $((Get-Process -Name 'appkatalog-gui' -ErrorAction SilentlyContinue | ForEach-Object { "'$($_.MainWindowTitle)'" }) -join ', ')" }
			Get-Process -Name 'appkatalog-gui' -ErrorAction SilentlyContinue | Stop-Process -Force
			$seen
		}
		$r = Install @{}
		Check 'run again: a repair (the same version)' { $r.Out -match 'is installed' }
		Check 'after the repair the daemon answers' { & $Cli daemon status *> $null; $LASTEXITCODE -eq 0 }
	}
	'update' {
		$appFolder = $App -replace '/', '\'
		$active = Join-Path $Root "apps\$appFolder\.appkatalog\active"
		Check "a refresh sees $B (appkatalog registry refresh)" { & $Cli registry refresh *> $null; $LASTEXITCODE -eq 0 }
		for ($i = 0; $i -lt 120; $i++) {
			if ((Test-Path $active) -and ((Get-Content $active -TotalCount 1).Trim() -eq $B)) { break }
			Start-Sleep -Seconds 2
		}
		Check "the daemon installed $B itself (.appkatalog\apps\$appFolder, active $B)" { (Test-Path $active) -and ((Get-Content $active -TotalCount 1).Trim() -eq $B) }
		# on Windows the updated daemon ends (exit 75) and the next start is the new copy's
		Start-Sleep -Seconds 3
		& $Cli daemon status *> $null
		if ($LASTEXITCODE -ne 0) { & $Cli daemon start *> $null }
		for ($i = 0; $i -lt 30; $i++) { & $Cli daemon status *> $null; if ($LASTEXITCODE -eq 0) { break }; Start-Sleep -Seconds 1 }
		Check 'the daemon answers after updating itself' { & $Cli daemon status *> $null; $LASTEXITCODE -eq 0 }
		Check "the MSI's ($A) CLI hands off: appkatalog.exe --version says $B" { (Version $Cli) -eq "appkatalog $B" }
		Check "the running daemon is ${B}'s (its program in .appkatalog\apps\...\$B)" {
			[bool](Get-Process -Name 'appkatalogd' -ErrorAction SilentlyContinue | Where-Object { $_.Path -like "*\apps\$appFolder\$B\*" })
		}
	}
	'remove' {
		RemoveMsi
		Check 'msiexec /x removes the MSI' { -not (Installed) -and -not (Test-Path -LiteralPath $Cli) }
	}
}
Add-Content -Path $Results -Value 'done' -Encoding ASCII
