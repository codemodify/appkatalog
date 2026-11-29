# appkatalog's installer for Windows (the owner, 2026-11-25; spec 1.1a;
# the readme's names):
#
#   irm https://appkatalog.net/appkatalog.ps1 | iex
#
# (a brand's, NAME.ps1 from its own downloads site, installs the brand's
# edition, its registry baked in and locked)
#
# It installs the per-user MSI that matches this processor (amd64, arm64),
# the latest, from the same site: NAME-windows-<arch>.msi, through msiexec
# (no administrator needed). It downloads over HTTPS (TLS 1.2 or later),
# checks the MSI's SHA-256 always and its Ed25519 signature, in
# PowerShell itself (RFC 8032, below: no openssl needed), against the
# publisher key written below, before anything is installed: a signature
# that is not the publisher's stops it, every time. Then `appkatalog setup` (the
# user's service, Path) and, for appkatalog's own edition, its registry
# added (its root key and publisher key pinned as below), so the edition
# updates itself from it: a newer copy in .appkatalog, which the MSI's
# programs hand off to. Any error stops it; a setup that fails after the
# MSI went in takes the MSI out again when it was not there before. Run
# again, it upgrades or repairs.
#
# Variables (for tests, mirrors and offline installs):
#   APPKATALOG_BASE       the downloads site or folder: the files at its root, the
#                         registry at registry/ (file:///C:/... or https://;
#                         http:// only for 127.0.0.1 or localhost; default below)
#   APPKATALOG_REGISTRY   appkatalog's registry (default: BASE/registry/)
#   APPKATALOG_NO_SERVICE, APPKATALOG_NO_PATH   set: setup --no-service, --no-path
#   APPKATALOG_ARCH       this processor as given, not as found (tests)
#
# Windows PowerShell 5.1 and PowerShell 7: nothing newer than 5.1 is used.

# ---- written by scripts/self-release.sh for each release ----------------
$VersionDefault = '0.0.0'
$BaseDefault = 'https://appkatalog.net/'
$RegistryDefault = 'https://appkatalog.net/registry/'
$RegistryKey = ''
$Edition = 'appkatalog'
$PackageName = 'appkatalog'
$PublisherId = 'codemodify.net'
$PublisherKey = ''
# ---------------------------------------------------------------------------

# ---- Ed25519 verification (RFC 8032 5.1.7), in Windows PowerShell 5.1 alone:
# its .NET has no Ed25519, so the curve's arithmetic is written out here with
# System.Numerics.BigInteger and .NET's SHA-512, following RFC 8032's own
# reference code (section 6): extended coordinates, a point's addition, its
# multiplication by a scalar. Verification only, so constant time does not
# matter: nothing secret is handled.
Add-Type -AssemblyName System.Numerics
$Ed = @{}
$Ed.P = [Numerics.BigInteger]::Pow(2, 255) - 19
$Ed.L = [Numerics.BigInteger]::Pow(2, 252) + [Numerics.BigInteger]::Parse('27742317777372353535851937790883648493')
function Ed-Mod([Numerics.BigInteger]$a, [Numerics.BigInteger]$m = $Ed.P) { $r = $a % $m; if ($r.Sign -lt 0) { $r += $m }; $r }
function Ed-Inv([Numerics.BigInteger]$a) { [Numerics.BigInteger]::ModPow($a, $Ed.P - 2, $Ed.P) }
$Ed.D = Ed-Mod (-121665 * (Ed-Inv 121666))
$Ed.SqrtM1 = [Numerics.BigInteger]::ModPow(2, ($Ed.P - 1) / 4, $Ed.P)
# a little-endian byte string as a non-negative number
function Ed-Int([byte[]]$bytes) { [Numerics.BigInteger]::new([byte[]]($bytes + [byte]0)) }
function Ed-Add($a, $b) {
	$p = $Ed.P
	$x = Ed-Mod (($a[1] - $a[0]) * ($b[1] - $b[0]))
	$y = Ed-Mod (($a[1] + $a[0]) * ($b[1] + $b[0]))
	$c = Ed-Mod (2 * $a[3] * $b[3] * $Ed.D)
	$d = Ed-Mod (2 * $a[2] * $b[2])
	$e, $f, $g, $h = ($y - $x), ($d - $c), ($d + $c), ($y + $x)
	, @((Ed-Mod ($e * $f)), (Ed-Mod ($g * $h)), (Ed-Mod ($f * $g)), (Ed-Mod ($e * $h)))
}
function Ed-Mul([Numerics.BigInteger]$s, $point) {
	$q = @([Numerics.BigInteger]::Zero, [Numerics.BigInteger]::One, [Numerics.BigInteger]::One, [Numerics.BigInteger]::Zero)
	while ($s.Sign -gt 0) {
		if (-not $s.IsEven) { $q = Ed-Add $q $point }
		$point = Ed-Add $point $point
		$s = $s / 2
	}
	, $q
}
function Ed-Same($a, $b) {
	(Ed-Mod ($a[0] * $b[2] - $b[0] * $a[2])).IsZero -and (Ed-Mod ($a[1] * $b[2] - $b[1] * $a[2])).IsZero
}
# a point from its 32 bytes, or $null when they are none
function Ed-Point([byte[]]$bytes) {
	if ($bytes.Length -ne 32) { return $null }
	$copy = [byte[]]$bytes.Clone()
	$sign = ($copy[31] -shr 7) -band 1
	$copy[31] = $copy[31] -band 0x7f
	$y = Ed-Int $copy
	if ($y -ge $Ed.P) { return $null }
	$x2 = Ed-Mod (($y * $y - 1) * (Ed-Inv (Ed-Mod ($Ed.D * $y * $y + 1))))
	if ($x2.IsZero) { if ($sign -eq 1) { return $null }; return , @($x2, $y, [Numerics.BigInteger]::One, [Numerics.BigInteger]::Zero) }
	$x = [Numerics.BigInteger]::ModPow($x2, ($Ed.P + 3) / 8, $Ed.P)
	if (-not (Ed-Mod ($x * $x - $x2)).IsZero) { $x = Ed-Mod ($x * $Ed.SqrtM1) }
	if (-not (Ed-Mod ($x * $x - $x2)).IsZero) { return $null }
	if ([int]($x % 2) -ne $sign) { $x = $Ed.P - $x }
	, @($x, $y, [Numerics.BigInteger]::One, (Ed-Mod ($x * $y)))
}
$Ed.G = Ed-Point ([byte[]](0x58) + [byte[]](,0x66 * 31)) # the base point: y = 4/5, x even
# Test-Ed25519 is whether signature (64 bytes) is public's (32 bytes) over message.
function Test-Ed25519([byte[]]$public, [byte[]]$message, [byte[]]$signature) {
	if ($null -eq $message) { $message = [byte[]]@() } # (an empty message: no element, never a $null one)
	if ($null -eq $public -or $null -eq $signature -or $public.Length -ne 32 -or $signature.Length -ne 64) { return $false }
	$a = Ed-Point $public
	$r = Ed-Point ([byte[]]$signature[0..31])
	if ($null -eq $a -or $null -eq $r) { return $false }
	$s = Ed-Int ([byte[]]$signature[32..63])
	if ($s -ge $Ed.L) { return $false }
	$sha = [Security.Cryptography.SHA512]::Create()
	$hashed = New-Object byte[] (64 + $message.Length)
	[Array]::Copy($signature, 0, $hashed, 0, 32)
	[Array]::Copy($public, 0, $hashed, 32, 32)
	[Array]::Copy($message, 0, $hashed, 64, $message.Length)
	$h = Ed-Mod (Ed-Int $sha.ComputeHash($hashed)) $Ed.L
	Ed-Same (Ed-Mul $s $Ed.G) (Ed-Add $r (Ed-Mul $h $a))
}
# PublicKeyOf is a pinned key's 32 bytes: <id>:ed25519:<base64url>.
function PublicKeyOf([string]$key) {
	$text = ($key -split ':')[-1].Replace('-', '+').Replace('_', '/')
	while ($text.Length % 4) { $text += '=' }
	[Convert]::FromBase64String($text)
}

function Install-Appkatalog {
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue' # Invoke-WebRequest's bar is slow on 5.1

	function Say([string]$text) { Write-Host "appkatalog: $text" }
	function Fail([string]$text) { throw "appkatalog: error: $text" }

	function Get-Platform {
		$arch = $env:APPKATALOG_ARCH
		if (-not $arch) { $arch = $env:PROCESSOR_ARCHITEW6432 }
		if (-not $arch) { $arch = $env:PROCESSOR_ARCHITECTURE }
		switch -regex ($arch) {
			'^(AMD64|x64|amd64|x86_64)$' { return 'windows-amd64' }
			'^(ARM64|arm64|aarch64)$' { return 'windows-arm64' }
			default { Fail "this processor ($arch) has no appkatalog: amd64 and arm64 do" }
		}
	}

	function Test-Allowed([string]$url) {
		return ($url -match '^(https://|file:///)' -or $url -match '^http://(127\.0\.0\.1|localhost)([:/])')
	}

	function Get-File([string]$url, [string]$file) {
		if (-not (Test-Allowed $url)) { Fail "${url}: only https:// (or file://, or http:// to this machine) is fetched" }
		if ($url -like 'file:///*') {
			$path = ([Uri]$url).LocalPath
			if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { Fail "${url}: not there" }
			Copy-Item -LiteralPath $path -Destination $file
			return
		}
		try {
			[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
			Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $file
		} catch {
			Fail "downloading ${url}: $($_.Exception.Message)"
		}
	}

	function Test-Download([string]$folder, [string]$name) {
		$file = Join-Path $folder $name
		$want = ((Get-Content -LiteralPath "$file.sha256" -TotalCount 1) -split '\s+')[0].ToLowerInvariant()
		$got = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash.ToLowerInvariant()
		if (-not $want -or $want -ne $got) { Fail "${name}: its SHA-256 is $got, not ${want}: the download is damaged or not appkatalog's" }
		if (-not $PublisherKey) { Fail "this script has no publisher key: use one from a release" }
		$size = (Get-Item -LiteralPath $file).Length
		# the signed message (spec 3.4): the purpose, then the canonical record
		$message = [Text.Encoding]::UTF8.GetBytes("appkatalog/download/v1`n{""name"":""$name"",""sha256"":""$got"",""size"":$size}")
		$sig = "$(Get-Content -LiteralPath "$file.ed25519" -TotalCount 1 -ErrorAction SilentlyContinue)".Trim()
		try { $signature = [Convert]::FromBase64String($sig) } catch { Fail "${name}: its signature is not base64" }
		if (-not (Test-Ed25519 (PublicKeyOf $PublisherKey) $message $signature)) {
			Fail "${name}: its signature is not ${PublisherId}'s (its key $PublisherKey): not installed"
		}
		Say "${name}: SHA-256 and signature checked ($PublisherId)"
	}

	# Invoke-Program runs a program, its output to the console (not this
	# function's output), and returns its exit code alone.
	function Invoke-Program([string]$program, [string[]]$arguments) {
		& $program @arguments | Out-Host
		return $LASTEXITCODE
	}

	$platform = Get-Platform
	$version = $VersionDefault
	$dl = $BaseDefault
	$registry = $RegistryDefault
	if ($env:APPKATALOG_BASE) {
		$dl = $env:APPKATALOG_BASE
		$registry = $env:APPKATALOG_BASE.TrimEnd('/') + '/registry/'
	}
	if ($env:APPKATALOG_REGISTRY) { $registry = $env:APPKATALOG_REGISTRY }
	$dl = $dl.TrimEnd('/') + '/'
	# the owner's names (2026-11-26): NAME-windows-<arch>.msi, the latest
	$name = "$PackageName-$platform.msi"
	Say "installing $Edition $version for $platform ($name)"

	$work = Join-Path ([IO.Path]::GetTempPath()) ("appkatalog-install-" + [Guid]::NewGuid().ToString('N'))
	New-Item -ItemType Directory -Path $work | Out-Null
	try {
		foreach ($each in @($name, "$name.sha256", "$name.ed25519")) { Get-File "$dl$each" (Join-Path $work $each) }
		Test-Download $work $name

		# the MSI, per user: nothing is installed before it is checked
		$cli = Join-Path $env:LOCALAPPDATA "Programs\$PackageName\bin\appkatalog.exe"
		$before = Test-Path -LiteralPath $cli -PathType Leaf
		$fresh = -not (Test-Path -LiteralPath (Join-Path $env:USERPROFILE '.appkatalog')) -and -not (Test-Path -LiteralPath (Join-Path $env:USERPROFILE '.data\appkatalog'))
		if ($before) {
			# a running .exe can't be replaced: the edition's programs end first
			& $cli daemon stop *> $null
			$folder = Join-Path $env:LOCALAPPDATA "Programs\$PackageName"
			Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith($folder + '\', [StringComparison]::OrdinalIgnoreCase) } | Stop-Process -Force -ErrorAction SilentlyContinue
			Start-Sleep -Milliseconds 500
		}
		$log = Join-Path $work 'msiexec.log'
		$msi = Start-Process msiexec.exe -ArgumentList @('/i', "`"$(Join-Path $work $name)`"", '/qn', '/norestart', '/l*v', "`"$log`"") -Wait -PassThru
		if ($msi.ExitCode -ne 0 -and $msi.ExitCode -ne 3010) { Fail "msiexec could not install $name (exit $($msi.ExitCode))" }
		if (-not (Test-Path -LiteralPath $cli -PathType Leaf)) { Fail "the MSI installed no $cli" }
		$setup = @('setup')
		if ($env:APPKATALOG_NO_PATH) { $setup += '--no-path' }
		if ($env:APPKATALOG_NO_SERVICE) { $setup += '--no-service' }
		$ok = $false
		try {
			if ((Invoke-Program $cli $setup) -ne 0) { Fail 'appkatalog setup failed' }
			if ($env:APPKATALOG_NO_SERVICE) {
				if ((Invoke-Program $cli @('daemon', 'start')) -ne 0) { Fail 'appkatalog daemon start failed' }
			}
			$tries = 0
			while ((Invoke-Program $cli @('daemon', 'status')) -ne 0) {
				$tries++
				if ($tries -ge 30) { Fail 'the daemon did not answer' }
				Start-Sleep -Seconds 1
			}
			# appkatalog's registry, its root key and the publisher's key pinned
			# (a brand's edition has its registry baked in, locked)
			if ($RegistryKey) {
				$known = (& $cli registry list 2>$null) -join "`n"
				if (-not $known.Contains($registry)) {
					if ((Invoke-Program $cli @('registry', 'add', $registry, '--key', $RegistryKey)) -ne 0) { Fail "adding the registry $registry failed" }
				}
			}
			& $cli trust accept $PublisherId $PublisherKey *> $null
			$ok = $true
		} finally {
			if (-not $ok -and -not $before) {
				Say 'setup failed: taking the MSI out again'
				& $cli daemon stop *> $null
				& (Join-Path (Split-Path $cli) 'appkatalogd.exe') uninstall *> $null
				Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith((Join-Path $env:LOCALAPPDATA "Programs\$PackageName") + '\', [StringComparison]::OrdinalIgnoreCase) } | Stop-Process -Force -ErrorAction SilentlyContinue
				Start-Process msiexec.exe -ArgumentList @('/x', "`"$(Join-Path $work $name)`"", '/qn') -Wait | Out-Null
				if ($fresh) { Remove-Item -LiteralPath (Join-Path $env:USERPROFILE '.appkatalog'), (Join-Path $env:USERPROFILE '.data\appkatalog') -Recurse -Force -ErrorAction SilentlyContinue }
			}
		}
		Say "$Edition $version is installed ($cli); open a new terminal for its apps on Path (.appkatalog\bin)"
	} finally {
		Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
	}
}

# irm | iex runs this in the caller's session: an error is said, never exits
# the person's shell. APPKATALOG_INSTALL_SOURCED: the function only (tests).
if (-not $env:APPKATALOG_INSTALL_SOURCED) {
	try {
		Install-Appkatalog
	} catch {
		Write-Host $_.Exception.Message -ForegroundColor Red
		$global:LASTEXITCODE = 1
		if ($MyInvocation.InvocationName -and $MyInvocation.MyCommand.Path) { exit 1 } # run as a file: its exit code
	}
}
