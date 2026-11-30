#!/bin/sh
# appkatalog's installer for Linux, FreeBSD and macOS (the owner, 2026-11-25
# and 2026-11-26; spec 1.1a):
#
#   curl -fsSL https://codemodify.net/appkatalog/appkatalog.sh | sh
#
# (a brand's, NAME.sh from its own downloads site, installs the brand's
# edition, its registry baked in and locked)
#
# It installs the OS package that matches this system, the latest, from the
# same site: NAME-<os>-<arch>.<ext>. Linux: the distribution's family from
# /etc/os-release, a .deb (apt, else dpkg) for Debian and Ubuntu and their
# kin, an .rpm (dnf, else rpm) for Fedora, RHEL, SUSE and theirs, a
# .pkg.tar.zst (pacman) for Arch and its kin; FreeBSD a .pkg (pkg); macOS a .pkg
# (installer). The package installs system-wide, so the script uses sudo when
# it is not root, and says so. OpenBSD and NetBSD have no package of their
# own yet: it says so and stops. It downloads over HTTPS (curl, wget or
# FreeBSD's fetch; never without checking the certificate), checks the
# package's SHA-256 and its Ed25519 signature with openssl (against the
# publisher key written below), before anything is installed. On macOS,
# Homebrew's OpenSSL is used when present (macOS's own is LibreSSL's, which
# can't); without one, HTTPS and macOS's own check of the package's
# signature (pkgutil --check-signature: valid, and the release's Developer
# ID team when it names one). Where nothing can check (OpenSSL before 1.1.1
# elsewhere; on macOS no OpenSSL and a failed pkgutil check) it stops,
# unless APPKATALOG_ALLOW_UNVERIFIED=1 asks for an install checked by the
# SHA-256 alone (said). Then, as the
# user, `NAME setup` (the user's service, PATH) and, for appkatalog's own
# edition, its registry added (its root key and publisher key pinned as
# below), so the edition updates itself from it: a newer copy in
# ~/.appkatalog, which the package's programs hand off to. Any error stops
# it; a setup that fails after the package went in takes the package out
# again when it was not there before. Run again, it upgrades or repairs.
#
# Variables (for tests, mirrors and offline installs):
#   APPKATALOG_BASE       the downloads site or folder, the files at its root
#                         (file:// or https://; http:// only for 127.0.0.1 or
#                         localhost; default below)
#   APPKATALOG_REGISTRY   the registry added (default below: the plain edition's
#                         directory, appkatalog.net's)
#   APPKATALOG_FORMAT     deb, rpm or pacman: this Linux's package as given
#   APPKATALOG_NO_DEPS    set: pacman installs without its dependencies (-dd: a
#                         machine that has them another way, or an offline test)
#   APPKATALOG_ALLOW_UNVERIFIED  set: where no openssl checks Ed25519, install
#                         all the same, checked by the SHA-256 alone (said)
#   APPKATALOG_NO_SERVICE set: no user service (setup --no-service)
#   APPKATALOG_NO_PATH    set: PATH left as it is (setup --no-path)
#   APPKATALOG_OS, APPKATALOG_ARCH, APPKATALOG_OS_RELEASE   this system as given (tests)
#
# POSIX sh: no bashisms (checked with dash and FreeBSD's sh).
set -eu

# ---- written by scripts/self-release.sh for each release ----------------
VERSION_DEFAULT='0.0.0'
BASE_DEFAULT='https://codemodify.net/appkatalog/'
REGISTRY_DEFAULT='https://appkatalog.net/registry/'
REGISTRY_KEY=''
EDITION='appkatalog'
NAME='appkatalog'
PUBLISHER_ID='codemodify.net'
PUBLISHER_KEY=''
MAC_TEAM='' # the Developer ID team that signs the macOS package (pkgutil's check), when the release names one
PUBLISHER_PEM='-----BEGIN PUBLIC KEY-----
-----END PUBLIC KEY-----'
# ---------------------------------------------------------------------------

say() { printf 'appkatalog: %s\n' "$*"; }
fail() { printf 'appkatalog: error: %s\n' "$*" >&2; exit 1; }

# platform prints "<os>-<arch>" for uname's answers (or APPKATALOG_OS/ARCH).
platform() {
	os=${APPKATALOG_OS:-$(uname -s)}
	arch=${APPKATALOG_ARCH:-$(uname -m)}
	case $os in
	Linux | linux) os=linux ;;
	FreeBSD | freebsd) os=freebsd ;;
	OpenBSD | openbsd) os=openbsd ;;
	NetBSD | netbsd) os=netbsd ;;
	Darwin | darwin | macos) os=macos ;; # the readme's name for macOS
	*) fail "this system ($os) has no $EDITION package: Linux, FreeBSD and macOS do (Windows: $NAME.ps1)" ;;
	esac
	case $arch in
	x86_64 | amd64 | x64) arch=amd64 ;;
	aarch64 | arm64 | evbarm | aarch64_be) arch=arm64 ;;
	*) fail "this processor ($arch) has no appkatalog: amd64 and arm64 do" ;;
	esac
	printf '%s-%s\n' "$os" "$arch"
}

# allowed says whether a URL may be fetched: https://, file://, and http://
# only to this machine.
allowed() {
	case $1 in
	https://* | file:///*) return 0 ;;
	http://127.0.0.1:* | http://127.0.0.1/* | http://localhost:* | http://localhost/*) return 0 ;;
	esac
	return 1
}

# fetch URL FILE: the URL's bytes into FILE, or fail.
fetch() {
	allowed "$1" || fail "$1: only https:// (or file://, or http:// to this machine) is fetched"
	case $1 in
	file://*)
		cp "${1#file://}" "$2" 2>/dev/null || fail "$1: not there"
		return 0 ;;
	esac
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 --proto '=https,http' -o "$2" "$1" || fail "downloading $1 (curl)"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1" || fail "downloading $1 (wget)"
	elif command -v fetch >/dev/null 2>&1; then # FreeBSD's
		fetch -q -o "$2" "$1" || fail "downloading $1 (fetch)"
	elif command -v ftp >/dev/null 2>&1 && [ "$(uname -s)" = OpenBSD ]; then # OpenBSD's ftp(1) speaks https
		ftp -M -V -o "$2" "$1" >/dev/null || fail "downloading $1 (ftp)"
	else
		fail "no curl, wget or fetch to download with"
	fi
}

# sha256 FILE prints the file's SHA-256 in lowercase hex.
sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	elif command -v sha256 >/dev/null 2>&1; then # the BSDs'
		sha256 -q "$1"
	elif command -v openssl >/dev/null 2>&1; then
		openssl dgst -sha256 -r "$1" | cut -d' ' -f1
	else
		fail "no sha256sum, shasum, sha256 or openssl to check the download with"
	fi
}

# find_openssl DIR sets OPENSSL to an openssl that checks Ed25519 signatures,
# by checking one: RFC 8032's test 2 (OpenSSL 1.1.1 and later do; OpenSSL
# 1.1.0 and older, and LibreSSL's pkeyutl, as macOS ships it, do not). On
# macOS Homebrew's OpenSSL first (the owner, 2026-11-26): /usr/bin/openssl
# is LibreSSL's. Fails (returns 1) when none can.
find_openssl() {
	OPENSSL=
	candidates=openssl
	[ "$os" != macos ] || candidates="${APPKATALOG_OPENSSL_CANDIDATES:-/opt/homebrew/opt/openssl@3/bin/openssl /usr/local/opt/openssl@3/bin/openssl /opt/homebrew/opt/openssl/bin/openssl /usr/local/opt/openssl/bin/openssl} openssl"
	printf '%s\n' '-----BEGIN PUBLIC KEY-----' 'MCowBQYDK2VwAyEAPUAXw+hDiVqStwqnTRt+vJyYLM8uxJaMwM1V8Sr0Zgw=' '-----END PUBLIC KEY-----' >"$1/rfc8032.pem"
	printf '%s' 'kqAJqfDUyrhyDoILX2QlQKKye1QWUD+Ps3YiI+vbadoIWsHkPhWZbkWPNhPQ8R2MOHsurrQwKu6wDSkWErsMAA==' >"$1/rfc8032.sig.b64"
	printf 'r' >"$1/rfc8032.msg" # its message: the one byte 0x72 (an empty one OpenSSL 3.0's pkeyutl won't read)
	for candidate in $candidates; do
		command -v "$candidate" >/dev/null 2>&1 || continue
		if "$candidate" base64 -d -A -in "$1/rfc8032.sig.b64" -out "$1/rfc8032.sig" 2>/dev/null &&
			"$candidate" pkeyutl -verify -pubin -inkey "$1/rfc8032.pem" -rawin -in "$1/rfc8032.msg" -sigfile "$1/rfc8032.sig" >/dev/null 2>&1; then
			OPENSSL=$candidate
			return 0
		fi
	done
	return 1
}

# pkg_signed FILE: macOS's own check of a package's signature (pkgutil
# --check-signature): signed, by a certificate macOS trusts, and when this
# release names one (MAC_TEAM), by that Developer ID team. Prints why not.
pkg_signed() {
	command -v pkgutil >/dev/null 2>&1 || { echo "no pkgutil"; return 1; }
	checked=$(pkgutil --check-signature "$1" 2>&1) || { echo "pkgutil: $(printf '%s' "$checked" | grep -m 1 'Status' || echo 'no valid signature')"; return 1; }
	printf '%s\n' "$checked" | grep -q '^ *Status: signed' || { echo "pkgutil: not signed"; return 1; }
	if [ -n "$MAC_TEAM" ] && ! printf '%s\n' "$checked" | grep -q "Developer ID Installer: .*($MAC_TEAM)"; then
		echo "pkgutil: not signed by the Developer ID team $MAC_TEAM"
		return 1
	fi
	return 0
}

# verify DIR NAME: DIR/NAME against DIR/NAME.sha256 and DIR/NAME.ed25519, or fail.
verify() {
	file=$1/$2
	want=$(cut -d' ' -f1 <"$file.sha256" | tr 'A-F' 'a-f')
	got=$(sha256 "$file")
	[ -n "$want" ] && [ "$want" = "$got" ] || fail "$2: its SHA-256 is $got, not $want: the download is damaged or not appkatalog's"
	if [ -z "$PUBLISHER_KEY" ]; then
		fail "this $NAME.sh has no publisher key: use one from a release"
	fi
	if find_openssl "$1"; then
		size=$(wc -c <"$file" | tr -d ' ')
		# the signed message (spec 3.4): the purpose, then the canonical record
		printf 'appkatalog/download/v1\n{"name":"%s","sha256":"%s","size":%s}' "$2" "$got" "$size" >"$1/message"
		printf '%s\n' "$PUBLISHER_PEM" >"$1/publisher.pem"
		"$OPENSSL" base64 -d -A -in "$file.ed25519" -out "$1/signature" 2>/dev/null || fail "$2: its signature is not base64"
		"$OPENSSL" pkeyutl -verify -pubin -inkey "$1/publisher.pem" -rawin -in "$1/message" -sigfile "$1/signature" >/dev/null 2>&1 ||
			fail "$2: its signature is not appkatalog's ($PUBLISHER_ID's key $PUBLISHER_KEY): not installed"
		say "$2: SHA-256 and signature checked ($PUBLISHER_ID)"
	elif [ "$os" = macos ] && why=$(pkg_signed "$file"); then
		# macOS without an openssl that can (the owner, 2026-11-26): HTTPS, then
		# macOS's own check of the package's signature
		say "$2: SHA-256 checked, and macOS's own check of the package's signature (pkgutil${MAC_TEAM:+, the Developer ID team $MAC_TEAM}): no openssl here checks the publisher's Ed25519 signature (brew install openssl adds one)"
	elif [ "$os" = macos ] && [ -z "${APPKATALOG_ALLOW_UNVERIFIED:-}" ]; then
		fail "$2's signature can't be checked: no openssl here checks Ed25519 (macOS's own is LibreSSL's: brew install openssl) and macOS's check of the package's signature failed ($why): not installed. Or, knowing the SHA-256 alone proves only that the file arrived whole, run it with APPKATALOG_ALLOW_UNVERIFIED=1."
	elif [ -n "${APPKATALOG_ALLOW_UNVERIFIED:-}" ]; then
		say "WARNING: no openssl here checks Ed25519 signatures, and APPKATALOG_ALLOW_UNVERIFIED is set: only the SHA-256 of $2 was checked, which proves the file arrived whole, not that it is $PUBLISHER_ID's."
	else
		fail "no openssl here checks Ed25519 signatures (OpenSSL 1.1.1 or later does; LibreSSL, as macOS ships it, and older OpenSSL do not), so $2's signature can't be checked: not installed. Install OpenSSL 1.1.1 or later (macOS: brew install openssl, then put it first on PATH) and run this again; or, knowing the SHA-256 alone proves only that the file arrived whole, run it with APPKATALOG_ALLOW_UNVERIFIED=1."
	fi
}

# family prints this Linux's package format, deb, rpm or pacman, from
# /etc/os-release (ID, then ID_LIKE), or fails.
family() {
	[ -z "${APPKATALOG_FORMAT:-}" ] || { echo "$APPKATALOG_FORMAT"; return 0; }
	release=${APPKATALOG_OS_RELEASE:-/etc/os-release}
	[ -f "$release" ] || release=/usr/lib/os-release
	[ -f "$release" ] || fail "no /etc/os-release: say which package this Linux takes with APPKATALOG_FORMAT=deb, rpm or pacman"
	ids=$(grep -E '^(ID|ID_LIKE)=' "$release" | sed 's/^[A-Z_]*=//' | tr -d "\"'" | tr '\n' ' ')
	for id in $ids; do
		case $id in
		debian | ubuntu | linuxmint | pop | raspbian | elementary | kali | devuan | neon) echo deb; return 0 ;;
		fedora | rhel | centos | rocky | almalinux | ol | amzn | suse | opensuse | opensuse-leap | opensuse-tumbleweed | sles | mageia | openmandriva) echo rpm; return 0 ;;
		arch | archarm | manjaro | endeavouros | garuda | artix) echo pacman; return 0 ;;
		esac
	done
	fail "this Linux ($ids) is not one appkatalog knows: say which package it takes with APPKATALOG_FORMAT=deb, rpm or pacman"
}

# as_root COMMAND...: the command as root: sudo when this is not root (said once)
SAID_SUDO=
as_root() {
	if [ "$(id -u)" = 0 ]; then
		"$@"
		return
	fi
	command -v sudo >/dev/null 2>&1 || fail "installing the package needs root: run this as root, or install sudo"
	[ -n "$SAID_SUDO" ] || say "the package installs for the whole system: sudo asks for your password to install it"
	SAID_SUDO=1
	sudo "$@"
}

main() {
	[ -n "${HOME:-}" ] && [ -d "$HOME" ] || fail "no home folder (HOME)"
	here=$(platform)
	os=${here%-*} arch=${here#*-}
	dl=$BASE_DEFAULT registry=$REGISTRY_DEFAULT
	if [ -n "${APPKATALOG_BASE:-}" ]; then
		dl=$APPKATALOG_BASE
	fi
	registry=${APPKATALOG_REGISTRY:-$registry}
	dl=${dl%/}/
	prefix=/usr
	case $os in
	linux)
		format=$(family)
		case $format in
		deb) ext=deb ;;
		rpm) ext=rpm ;;
		pacman) ext=pkg.tar.zst ;;
		*) fail "APPKATALOG_FORMAT=$format: deb, rpm or pacman" ;;
		esac ;;
	freebsd) format=freebsd ext=pkg prefix=/usr/local ;;
	macos) format=macos ext=pkg prefix=/usr/local ;;
	openbsd | netbsd) fail "$os has no $EDITION package yet: there is no package for it to install" ;;
	esac
	name=$NAME-$here.$ext
	say "installing $EDITION $VERSION_DEFAULT for $here ($name)"

	work=$(mktemp -d "${TMPDIR:-/tmp}/appkatalog-install.XXXXXX") || fail "no temporary folder"
	chmod 755 "$work" # the package manager (as root, or its _apt user) reads the package
	trap 'rm -rf "$work"' EXIT
	trap 'exit 1' INT TERM HUP
	for each in "$name" "$name.sha256" "$name.ed25519"; do
		fetch "$dl$each" "$work/$each"
	done
	verify "$work" "$name"
	chmod 644 "$work/$name"

	# the package: nothing is installed before it is checked
	installed_before=
	pkg_id=net.appkatalog.pkg.$(printf '%s' "$NAME" | tr _ -) # macOS: the package's identifier (os-package --format macos)
	fresh=
	[ -e "$HOME/.appkatalog" ] || [ -e "$HOME/.data/appkatalog" ] || fresh=1
	case $format in
	deb) ! dpkg-query -W -f '${Status}' "$NAME" 2>/dev/null | grep -q 'ok installed' || installed_before=1 ;; # (removed with its files left: not installed)
	rpm) ! rpm -q "$NAME" >/dev/null 2>&1 || installed_before=1 ;;
	pacman) ! pacman -Q "$NAME" >/dev/null 2>&1 || installed_before=1 ;;
	freebsd) ! pkg info -e "$NAME" 2>/dev/null || installed_before=1 ;;
	macos) ! pkgutil --pkg-info "$pkg_id" >/dev/null 2>&1 || installed_before=1 ;; # installer's receipt
	esac
	case $format in
	deb)
		if command -v apt-get >/dev/null 2>&1; then
			# waiting (5 minutes at most) while another holds dpkg's lock: unattended-upgrades does
			# for a while after a boot (an older apt ignores the option)
			as_root apt-get -o DPkg::Lock::Timeout=300 install -y --reinstall --allow-downgrades "$work/$name" || fail "apt-get could not install $name"
		else
			as_root dpkg -i "$work/$name" || fail "dpkg could not install $name"
		fi ;;
	rpm)
		if command -v dnf >/dev/null 2>&1; then
			as_root dnf install -y "$work/$name" || fail "dnf could not install $name"
		else
			as_root rpm -U --replacepkgs "$work/$name" || fail "rpm could not install $name"
		fi ;;
	pacman) as_root pacman -U --noconfirm ${APPKATALOG_NO_DEPS:+-dd} "$work/$name" || fail "pacman could not install $name" ;;
	freebsd) as_root pkg add -f "$work/$name" || fail "pkg could not install $name" ;;
	macos) as_root installer -pkg "$work/$name" -target / || fail "installer could not install $name" ;;
	esac
	cli=${APPKATALOG_PREFIX:-$prefix}/bin/$NAME # (APPKATALOG_PREFIX: the script's own tests)
	[ -x "$cli" ] || fail "the package installed no $cli"

	# as the user: setup, then the registry and the publisher's key (a brand's
	# edition has its registry baked in, locked)
	undo() {
		say "setup failed"
		if [ -z "$installed_before" ]; then
			"$cli" daemon stop >/dev/null 2>&1 || true
			"$prefix/bin/appkatalogd" uninstall >/dev/null 2>&1 || true
			[ -z "$fresh" ] || rm -rf "$HOME/.appkatalog" "$HOME/.data/appkatalog"
			say "taking the package out again"
			case $format in
			deb) as_root dpkg -r "$NAME" >/dev/null 2>&1 || true ;;
			rpm) as_root rpm -e "$NAME" >/dev/null 2>&1 || true ;;
			pacman) as_root pacman -R --noconfirm "$NAME" >/dev/null 2>&1 || true ;;
			freebsd) as_root pkg delete -y "$NAME" >/dev/null 2>&1 || true ;;
			macos) # installer removes nothing: the receipt's files, then the receipt
				pkgutil --only-files --files "$pkg_id" 2>/dev/null | sed 's|^|/|' | as_root xargs rm -f >/dev/null 2>&1 || true
				as_root pkgutil --forget "$pkg_id" >/dev/null 2>&1 || true ;;
			esac
		fi
		exit 1
	}
	"$cli" setup ${APPKATALOG_NO_PATH:+--no-path} ${APPKATALOG_NO_SERVICE:+--no-service} || undo
	[ -z "${APPKATALOG_NO_SERVICE:-}" ] || "$cli" daemon start >/dev/null 2>&1 || undo
	tries=0
	until "$cli" daemon status >/dev/null 2>&1; do
		tries=$((tries + 1))
		[ $tries -lt 30 ] || undo
		sleep 1
	done
	if [ -n "$REGISTRY_KEY" ] && ! "$cli" registry list 2>/dev/null | grep -qF "$registry"; then
		"$cli" registry add "$registry" --key "$REGISTRY_KEY" || undo
	fi
	"$cli" trust accept "$PUBLISHER_ID" "$PUBLISHER_KEY" >/dev/null 2>&1 || true
	say "$EDITION $VERSION_DEFAULT is installed ($cli); open a new terminal for its apps on PATH (~/.appkatalog/bin)"
}

# APPKATALOG_INSTALL_SOURCED=1: the functions only (the script's own tests)
[ -n "${APPKATALOG_INSTALL_SOURCED:-}" ] || main "$@"
