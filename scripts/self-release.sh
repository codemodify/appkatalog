#!/bin/sh
# self-release.sh: appkatalog's own release pipeline, or a branded
# edition's, into a local staging folder (the owner, 2026-11-25; spec 1.1a;
# the readme's names). It is NOT a release: no tag, no upload, no push; the
# owner decides releases and puts the folder online.
#
#   sh scripts/self-release.sh --version 2026.11.25 --keys KEYS [options]
#   sh scripts/self-release.sh --version 2026.11.25 --keys KEYS --brand ACME \
#       --base-url https://downloads.example.com
#
# writes OUT/<version>/ (OUT: out/release by default):
#   downloads/   what the downloads site serves at its root (appkatalog's:
#                https://appkatalog.net/, the owner 2026-12-03; its app in its
#                publisher's registry, appkatalog.net's, the directory;
#                a brand's: --base-url), the owner's
#                names (2026-11-26): NAME-<os>-<arch>.<ext>, the latest version at
#                that fixed name (a plain copy: any static host), and its dated
#                copy NAME-<version>-<os>-<arch>.<ext> beside it; NAME is
#                appkatalog, a brand's ID (macos, not darwin, in the names):
#                  NAME-windows-{amd64,arm64}.msi        (per user)
#                  NAME-macos-{amd64,arm64}.pkg
#                  NAME-linux-{amd64,arm64}.deb, .rpm
#                  NAME-linux-{amd64,arm64}.pkg.tar.zst  (Arch)
#                  NAME-freebsd-{amd64,arm64}.pkg
#                  NAME.sh, NAME.ps1   the install scripts: they install the
#                                      matching OS package
#                each with FILE.sha256 and FILE.ed25519 (the publisher key's
#                signature: appkatalog-packager download-verify checks it)
#   registry/    what --registry-url serves: the publisher's registry with
#                the edition's own app (appkatalog.net/appkatalog and its CEF
#                runtime appkatalog.net/cef in appkatalog.net's registry, the directory; a
#                brand's self_app in the brand's), its self-update's, at
#                <version> (and every earlier version of --from's), signed;
#                the registry's files keep their versioned names
#   well-known/appkatalog.json   the publisher's proof file (appkatalog's:
#                https://appkatalog.net/.well-known/appkatalog.json)
#   programs/    the built programs, per platform (not served)
#   README.txt   where each folder goes, and the commands that check it
#
# KEYS holds the registry's keys: root.key and root.pub (its root key:
# kept offline), index.key, index.pub, approval.key, approval.pub. The
# publisher's keys, publisher.key (it signs the releases and the
# downloads), publisher.pub and proof.json (its proof file), are in
# --publisher-keys (default KEYS): for appkatalog's own edition both are
# make-real-keys.sh's codemodify.net/ folder. The directory (the plain
# edition: appkatalog.net's registry, only the discovery index of the
# publishers, hosting nothing; the owner, 2026-11-30) is baked into
# appkatalogd as its default registry and added by the install scripts:
# --directory-keys gives its root.pub (make-real-keys.sh's appkatalog.net/);
# without it the edition's own registry is baked instead. --new-keys
# makes throwaway ones in both first; the real keys are the owner's to make
# (README.txt has the commands). No key's secret part is ever printed.
#
# Options:
#   --version V         YYYY.MM.DD or YYYY.MM.DD.N (the owner's), or n.n.n
#   --keys DIR          the registry's keys (above)
#   --publisher-keys DIR  the publisher's keys (above; default --keys)
#   --new-keys          make throwaway keys in DIR first (refused if any is there)
#   --brand DIR         a brand folder (appkatalog-packager brand init/sign-config):
#                       its edition, its self_app, its locked registry (the
#                       signed config's first; its root key KEYS' root.pub)
#   --base-url URL      the downloads site (default https://appkatalog.net/;
#                       required with --brand); the scripts pull from it
#   --registry-url URL  the publisher's registry, the edition's own app in it
#                       (default https://appkatalog.net/registry/, the directory; a brand: its config's)
#   --directory-keys DIR  the plain edition's directory registry's keys (its
#                       root.pub): baked in and added by the scripts
#   --directory-url URL   its URL (default https://appkatalog.net/registry/)
#   --out DIR           default out/release
#   --platforms LIST    os/arch,... (default the 12: linux, freebsd, openbsd,
#                       netbsd, darwin, windows on amd64 and arm64)
#   --from DIR          an earlier OUT/<version>: its registry continues
#                       (its versions kept, this one added, seq the next); a
#                       registry only made (init, keyring) starts it
#   --cef DIR           the fat GUI's runtime for linux/amd64 (CEF's files with
#                       fat-native's libchromium_webview.so and cwv_helper, built
#                       on the oldest system to run it: desk's; and the CEF
#                       distribution's LICENSE.txt and CREDITS.html); without it
#                       linux has the thin GUI. The GUI ships without CEF (spec
#                       2.5, the owner 2026-11-30): CEF is a runtime of its own in
#                       the registry (CEF_APP, appkatalog-packager runtime cef,
#                       with its licences), which the edition's app requires on
#                       linux/amd64 and its daemon installs (main.GUIRuntime);
#                       the OS packages depend on CEF's system libraries
#   --cef-version V     the CEF runtime's version (default 156.0.28, CEF's own)
#   --cef-api N         its wrapper's API version, its link desktop-web/cef/N
#                       (default 6)
#   --mac-team ID       the Developer ID team that signs the macOS packages: the
#                       install script's pkgutil check (macOS without Homebrew's
#                       OpenSSL) then requires it
#   --no-packages       no OS packages
#   --published         build against the published goframework (GOWORK=off,
#                       the proxy on: go.mod's versions), as a release must;
#                       without it the workspace's (go.work, GOPROXY=off)
#
# The GUI: Linux the fat one (CEF) where --cef gives its runtime
# (linux/amd64, built with cgo on this machine, linux/amd64); linux/arm64
# (no CEF build here) and linux/amd64 without --cef the thin one
# (WebKitGTK 4.1); Windows and macOS the thin one (WebView2, WKWebView);
# the BSDs the thin one (WebKitGTK 4.1 from the system's packages). Every
# platform has it: an app's command is on every platform or none.
#
# Go through goframework's capped.sh, GOPROXY=off, the workspace's
# framework (go.work); --published: GOWORK=off, the proxy on.
set -eu

say() { printf 'self-release: %s\n' "$*"; }
fail() { printf 'self-release: error: %s\n' "$*" >&2; exit 1; }

REPO=$(cd "$(dirname "$0")/.." && pwd)
CAP=${CAPPED:-$HOME/go/src/goframework.io/tools/capped.sh}
VERSION= KEYS= PKEYS= NEWKEYS= OUT=$REPO/out/release FROM= CEF= PACKAGES=1 BRAND=
PLATFORMS="linux/amd64 linux/arm64 freebsd/amd64 freebsd/arm64 openbsd/amd64 openbsd/arm64 netbsd/amd64 netbsd/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64"
BASE_URL= REGISTRY_URL= MAC_TEAM= DKEYS= DIRECTORY_URL=https://appkatalog.net/registry/ CEF_VERSION=156.0.28 CEF_API=6
GOFW="GOPROXY=off"
while [ $# -gt 0 ]; do
	case $1 in
	--version) VERSION=$2; shift 2 ;;
	--keys) KEYS=$2; shift 2 ;;
	--publisher-keys) PKEYS=$2; shift 2 ;;
	--new-keys) NEWKEYS=1; shift ;;
	--brand) BRAND=$2; shift 2 ;;
	--base-url) BASE_URL=$2; shift 2 ;;
	--registry-url) REGISTRY_URL=$2; shift 2 ;;
	--directory-keys) DKEYS=$2; shift 2 ;;
	--directory-url) DIRECTORY_URL=$2; shift 2 ;;
	--out) OUT=$2; shift 2 ;;
	--platforms) PLATFORMS=$(printf '%s' "$2" | tr ',' ' '); shift 2 ;;
	--from) FROM=$2; shift 2 ;;
	--cef) CEF=$2; shift 2 ;;
	--cef-version) CEF_VERSION=$2; shift 2 ;;
	--cef-api) CEF_API=$2; shift 2 ;;
	--no-packages) PACKAGES=; shift ;;
	--mac-team) MAC_TEAM=$2; shift 2 ;;
	--published) GOFW="GOWORK=off GOPROXY=https://proxy.golang.org,direct"; shift ;;
	-h | --help) sed -n '2,/^set -eu/p' "$0" | sed '$d'; exit 0 ;;
	*) fail "unknown argument $1 (--help)" ;;
	esac
done
[ -n "$VERSION" ] || fail "missing --version"
[ -n "$KEYS" ] || fail "missing --keys DIR"
printf '%s' "$VERSION" | grep -Eq '^([0-9]{4}\.[0-9]{2}\.[0-9]{2}(\.[0-9]+)?|[0-9]+\.[0-9]+\.[0-9]+)$' ||
	fail "--version $VERSION: YYYY.MM.DD, YYYY.MM.DD.N or n.n.n"
if [ -n "$BRAND" ]; then
	BRAND=$(cd "$BRAND" && pwd)
	[ -f "$BRAND/brand.json" ] && [ -f "$BRAND/config.signed.json" ] || fail "--brand $BRAND: no brand.json and config.signed.json (appkatalog-packager brand init, sign-config)"
	[ -n "$BASE_URL" ] || fail "--brand: give --base-url, the brand's downloads site"
fi
BASE_URL=${BASE_URL:-https://appkatalog.net/}
case $BASE_URL in */) ;; *) BASE_URL=$BASE_URL/ ;; esac
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
R=$OUT/$VERSION
[ ! -e "$R" ] || fail "$R is there already: a version is staged once (remove it to stage it again)"
mkdir -p "$KEYS" "${PKEYS:-$KEYS}"
KEYS=$(cd "$KEYS" && pwd)
PKEYS=$(cd "${PKEYS:-$KEYS}" && pwd)
if [ -n "$FROM" ]; then
	FROM=$(cd "$FROM" && pwd)
	[ -f "$FROM/registry/registry.json" ] || fail "--from $FROM: no registry/ there"
fi
W=$R/work
D=$R/downloads
mkdir -p "$W" "$R/programs" "$D" "$R/registry" "$R/well-known"
LOG=$R/self-release.log
: >"$LOG"
say "staging $VERSION in $R (log: $LOG; the framework: $GOFW)"

SRC=$REPO
gob() { # os arch package out [tags [cgo]]: cgo only for the fat GUI, built for this machine
	# FreeBSD and NetBSD: system-native-dl's dl_std and -std, so a GUI there loads the GPU's
	# libraries without cgo (goframework R426; the owner, 2026-12-01)
	gtags=${5:-} gcf=
	case $1 in freebsd | netbsd) gtags=${gtags:+$gtags,}dl_std gcf=-gcflags=goframework.io/system-native-dl=-std ;; esac
	# shellcheck disable=SC2086 # GOFW is NAME=VALUE words on purpose
	(cd "$SRC" && "$CAP" env -i HOME="$HOME" PATH="$PATH" $GOFW GOMEMLIMIT=2GiB GOFLAGS=-p=4 \
		GOOS="$1" GOARCH="$2" CGO_ENABLED="${6:-0}" go build -trimpath ${gtags:+-tags "$gtags"} $gcf \
		-ldflags "-s -w -X main.Version=$VERSION ${GOB_X:-}" -o "$4" "$3") >>"$LOG" 2>&1 || fail "building $3 for $1/$2 (see $LOG)"
}

# ---- the packager itself, for this machine ---------------------------------
gob "$(go env GOOS)" "$(go env GOARCH)" ./packager "$W/appkatalog-packager"
K=$W/appkatalog-packager

# ---- the edition: appkatalog's, or a brand's ---------------------------------
json() { # file key: a top-level string member (brand.json's own, flat)
	sed -n "s/^[[:space:]]*\"$2\"[[:space:]]*:[[:space:]]*\"\\([^\"]*\\)\".*/\\1/p" "$1" | head -n 1
}
if [ -n "$BRAND" ]; then
	BRAND_ID=$(json "$BRAND/brand.json" id)
	APP=$(json "$BRAND/brand.json" self_app)
	[ -n "$APP" ] || fail "--brand: brand.json has no self_app: the edition would not update itself (spec 8.5)"
	EDITION=$(sed -n '/"name"/,/}/s/^[[:space:]]*"en"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$BRAND/brand.json" | head -n 1)
	# its locked registry: the signed config's first (the brand's ID, URL, root key)
	REGISTRY_ID=$(python3 -I -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["registries"][0]["id"])' "$BRAND/config.json")
	REGISTRY_URL=$(python3 -I -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["registries"][0]["url"])' "$BRAND/config.json")
	REGISTRY_ROOT=$(python3 -I -c 'import json,sys; r=json.load(open(sys.argv[1]))["registries"][0]["root"]; print(r["id"] + ":" + r["public"])' "$BRAND/config.json")
	say "a branded edition: $EDITION ($BRAND_ID), its app $APP, its registry $REGISTRY_ID $REGISTRY_URL"
	SRC=$W/branded-src
	"$K" brand bake "$BRAND" --source "$REPO" --into "$SRC" --out "$W/brand" >>"$LOG" 2>&1 || fail "brand bake (see $LOG)"
	# the edition's own packager: it allows the self_app's command names
	# (appkatalog, appk, ...: only an edition's own app may take them)
	gob "$(go env GOOS)" "$(go env GOARCH)" ./packager "$W/appkatalog-packager-branded"
	K=$W/appkatalog-packager-branded
else
	# App Katalog and its CEF runtime are published by appkatalog.net (the owner,
	# 2026-12-03), in appkatalog.net's registry, which is the directory too (a
	# listed registry's ID is its domain, and a directory cannot list its own
	# ID): the registry baked into appkatalogd holds App Katalog itself
	BRAND_ID= APP=appkatalog.net/appkatalog EDITION=appkatalog REGISTRY_ID=appkatalog.net REGISTRY_ROOT=
	PUBLISHER_NAME="App Katalog" REGISTRY_HOME=https://appkatalog.net
	REGISTRY_URL=${REGISTRY_URL:-https://appkatalog.net/registry/} # its publisher's registry, the directory
	[ -z "$DKEYS" ] || { [ -f "$DKEYS/root.pub" ] || fail "--directory-keys $DKEYS: no root.pub"; }
fi
case $REGISTRY_URL in */) ;; *) REGISTRY_URL=$REGISTRY_URL/ ;; esac
PUBLISHER_ID=${APP%%/*}
PUBLISHER_NAME=${PUBLISHER_NAME:-$EDITION}
REGISTRY_HOME=${REGISTRY_HOME:-https://$PUBLISHER_ID}
APP_NAME=${APP#*/}
# the downloads' names (the owner, 2026-11-26): NAME-<os>-<arch>.<ext>, the
# latest, at that fixed name; NAME-<version>-<os>-<arch>.<ext> its dated copy;
# NAME.sh, NAME.ps1. NAME is appkatalog, a brand's ID; its packages' name too
# (a brand's installs beside appkatalog's), its CLI /usr/bin/NAME
NAME=${BRAND_ID:-appkatalog}

# ---- the keys ----------------------------------------------------------------
if [ -n "$NEWKEYS" ]; then
	for f in "$PKEYS/publisher.key" "$PKEYS/proof.json" "$KEYS/root.key" "$KEYS/index.key" "$KEYS/approval.key"; do
		[ ! -e "$f" ] || fail "--new-keys: $f is there already"
	done
	(cd "$PKEYS" && umask 077 &&
		"$K" key new --out publisher.key --publisher "$PUBLISHER_ID" --name "$PUBLISHER_NAME" --url "https://$PUBLISHER_ID" >publisher.out &&
		sed -n '/^{/,$p' publisher.out >proof.json && head -n 1 publisher.out >publisher.pub && rm publisher.out) >>"$LOG" 2>&1 || fail "making the throwaway keys"
	(cd "$KEYS" && umask 077 &&
		"$K" key new --out root.key | head -n 1 >root.pub &&
		"$K" key new --out index.key | head -n 1 >index.pub &&
		"$K" key new --out approval.key | head -n 1 >approval.pub) >>"$LOG" 2>&1 || fail "making the throwaway keys"
	say "throwaway keys made in $KEYS (not the owner's: for staging and tests only)"
fi
for f in "$PKEYS/publisher.key" "$PKEYS/publisher.pub" "$PKEYS/proof.json" "$KEYS/root.key" "$KEYS/root.pub" "$KEYS/index.key" "$KEYS/index.pub"; do
	[ -f "$f" ] || fail "no $f (--keys: the registry's, --publisher-keys: the publisher's; --new-keys makes throwaway ones)"
done
PUBLISHER=$(head -n 1 "$PKEYS/publisher.pub")
ROOT=$(head -n 1 "$KEYS/root.pub")
INDEX=$(head -n 1 "$KEYS/index.pub")
APPROVAL=$(head -n 1 "$KEYS/approval.pub" 2>/dev/null || true)
# the registry baked into the plain edition's daemon and added by its install scripts: the
# directory where --directory-keys gives it, else the edition's own registry
DEFAULT_URL=$REGISTRY_URL DEFAULT_ROOT=$ROOT
if [ -n "$DKEYS" ] && [ -z "$BRAND" ]; then
	case $DIRECTORY_URL in */) ;; *) DIRECTORY_URL=$DIRECTORY_URL/ ;; esac
	DEFAULT_URL=$DIRECTORY_URL DEFAULT_ROOT=$(head -n 1 "$DKEYS/root.pub")
fi
if [ -n "$BRAND" ] && [ "$ROOT" != "$REGISTRY_ROOT" ]; then
	fail "--brand: the config's registry root key is not KEYS' root.pub: the registry would not verify"
fi

# the CEF runtime (spec 2.5): the publisher's, in the edition's registry
CEF_APP=$PUBLISHER_ID/cef
if [ -n "$CEF" ]; then
	CEF=$(cd "$CEF" && pwd)
	for f in libcef.so libchromium_webview.so cwv_helper LICENSE.txt CREDITS.html; do
		[ -f "$CEF/$f" ] || fail "--cef $CEF: no $f (CEF's files, fat-native's wrapper and helper, the distribution's LICENSE.txt and CREDITS.html: they ship with CEF)"
	done
fi

# os_name: the readme's name of an os (macos for darwin)
os_name() { if [ "$1" = darwin ]; then echo macos; else echo "$1"; fi; }

# ---- the programs, per platform ------------------------------------------------
SOURCE=$W/source
mkdir -p "$SOURCE"
platforms_json=
for p in $PLATFORMS; do
	os=${p%/*} arch=${p#*/} e=
	[ "$os" = windows ] && e=.exe
	bin=$SOURCE/dist/$os-$arch/bin
	mkdir -p "$bin"
	say "building for $os/$arch"
	for each in daemon:appkatalogd cli:appkatalog shim:appkatalog-shim tui:appkatalog-tui wui:appkatalog-wui; do
		GOB_X=
		# the plain edition's daemon knows the directory and follows it (spec 2.4): App Katalog's
		# own registry (codemodify.net's) is listed there, its self-update found through it
		[ "${each%%:*}" != daemon ] || [ -n "$BRAND" ] || GOB_X="-X main.DefaultRegistryURL=$DEFAULT_URL -X main.DefaultRegistryRoot=$DEFAULT_ROOT"
		# its desktop UI's runtime (spec 2.5): the daemon installs it where the GUI is fat
		[ "${each%%:*}" != daemon ] || [ "$os/$arch" != linux/amd64 ] || [ -z "$CEF" ] || GOB_X="${GOB_X:-} -X main.GUIRuntime=$CEF_APP@>=$CEF_VERSION"
		gob "$os" "$arch" "./${each%%:*}" "$bin/${each#*:}$e"
	done
	GOB_X=
	cp "$bin/appkatalog$e" "$bin/appk$e"
	case $os/$arch in
	linux/amd64)
		if [ -n "$CEF" ]; then
			[ "$(go env GOOS)/$(go env GOARCH)" = linux/amd64 ] || fail "the fat GUI (cgo) is built on linux/amd64"
			# the fat GUI, slim: CEF is the shared runtime (spec 2.5), never beside it
			gob "$os" "$arch" ./gui "$bin/appkatalog-gui" fat 1
		else
			say "linux/amd64: no --cef: the thin GUI (WebKitGTK)"
			gob "$os" "$arch" ./gui "$bin/appkatalog-gui" thin
		fi ;;
	linux/*) # no CEF build for it here: the thin GUI (WebKitGTK); a command is on every platform or none
		say "$os/$arch: the thin GUI (WebKitGTK; the fat GUI's runtime is built for linux/amd64 only)"
		gob "$os" "$arch" ./gui "$bin/appkatalog-gui" thin ;;
	*) gob "$os" "$arch" ./gui "$bin/appkatalog-gui$e" thin ;;
	esac
	platforms_json="$platforms_json\"$os/$arch\","
	mkdir -p "$R/programs/$os-$arch"
	cp -R "$bin/." "$R/programs/$os-$arch/"
done
platforms_json=${platforms_json%,}

# ---- the edition's own app: its source file ----------------------------------
# its commands are appkatalog's programs (format.AllowOwnApp: only this app may
# take the names appk and appkatalog*); the GUI where a platform has it
cmd() { # name main
	printf '{"name":"%s",%s"path":{"linux":"bin/%s","freebsd":"bin/%s","openbsd":"bin/%s","netbsd":"bin/%s","darwin":"bin/%s","windows":"bin/%s.exe"}}' \
		"$1" "${2:+\"main\":true,}" "$1" "$1" "$1" "$1" "$1" "$1"
}
gui_cmd=1
requires=
[ -z "$CEF" ] || requires='"requires": {"linux/amd64": [{"app": "'$CEF_APP'", "versions": ">='$CEF_VERSION'"}]},'
cat >"$SOURCE/appkatalog-app.json" <<EOF
{
  "kind": "appkatalog/source",
  "schema": 1,
  "app": "$APP",
  "publisher": {"name": {"en": "$PUBLISHER_NAME"}, "url": "https://$PUBLISHER_ID"},
  "title": {"en": "$EDITION"},
  "summary": {"en": "Find, install and update apps from signed registries"},
  "description": {"en": "$EDITION itself: the daemon, the command line (appkatalog and appk), the terminal UI, the web UI and the desktop UI. It updates itself from this registry."},
  "tags": ["system", "packages", "updates"],
  "license": {"spdx": "LicenseRef-The-Free-License", "url": "https://licenseplanet.net/the-free-license"},
  "links": {"source": "https://github.com/codemodify/appkatalog"},
  "channels": ["stable"],
  "platforms": [$platforms_json],
  "dist": "dist/{os}-{arch}",
  "format": {"*": "tar.xz", "windows": "zip"},
  $requires
  "commands": [$(cmd appkatalog main),$(cmd appk),$(cmd appkatalogd),$(cmd appkatalog-tui),$(cmd appkatalog-wui)${gui_cmd:+,$(cmd appkatalog-gui)}]
}
EOF

# ---- build and sign the release ------------------------------------------------
SEQ="--seq 1"
if [ -n "$FROM" ]; then
	cp -R "$FROM/registry/." "$R/registry/"
	SEQ="--registry $R/registry"
fi
(cd "$SOURCE" && "$K" check . && "$K" build --version "$VERSION" $SEQ . && "$K" sign --key "$PKEYS/publisher.key" "out/$VERSION" &&
	"$K" verify "out/$VERSION" --proof "$PKEYS/proof.json") >>"$LOG" 2>&1 || fail "the packager's build (see $LOG)"
say "built and signed $APP $VERSION"

# ---- the registry --------------------------------------------------------------
if [ -z "$FROM" ]; then
	"$K" registry init "$R/registry" "$REGISTRY_ID" --url "$REGISTRY_URL" --name "$EDITION" --home "$REGISTRY_HOME" >>"$LOG" 2>&1 ||
		fail "registry init (see $LOG)"
	"$K" registry keyring "$R/registry" --root "$KEYS/root.key" --index "$INDEX" ${APPROVAL:+--approval "$APPROVAL"} >>"$LOG" 2>&1 ||
		fail "registry keyring (see $LOG)"
fi
# the CEF runtime beside it, once per version (a --from registry may have it)
if [ -n "$CEF" ]; then
	have=$(python3 -I -c 'import json,sys
try: m=json.load(open(sys.argv[1]))
except OSError: print(""); sys.exit()
print(" ".join(v["release"]["version"] for v in m.get("versions", [])))' "$R/registry/apps/$PUBLISHER_ID/cef.json")
	case " $have " in
	*" $CEF_VERSION "*) say "registry: $CEF_APP $CEF_VERSION is there already" ;;
	*)
		CEF_SEQ="--seq 1"
		[ -z "$have" ] || CEF_SEQ="--registry $R/registry"
		("$K" runtime cef "$W/cef-src" --cef "$CEF" --api "$CEF_API" --app "$CEF_APP" --publisher "$PUBLISHER_NAME" &&
			"$K" build --version "$CEF_VERSION" $CEF_SEQ "$W/cef-src" && "$K" sign --key "$PKEYS/publisher.key" "$W/cef-src/out/$CEF_VERSION" &&
			"$K" verify "$W/cef-src/out/$CEF_VERSION" --proof "$PKEYS/proof.json" &&
			"$K" registry add "$R/registry" "$W/cef-src/out/$CEF_VERSION" --proof "$PKEYS/proof.json" --host) >>"$LOG" 2>&1 ||
			fail "the CEF runtime (see $LOG)"
		say "registry: the CEF runtime $CEF_APP $CEF_VERSION (link desktop-web/cef/$CEF_API) added" ;;
	esac
fi
("$K" registry add "$R/registry" "$SOURCE/out/$VERSION" --proof "$PKEYS/proof.json" --host &&
	"$K" registry build "$R/registry" --index-key "$KEYS/index.key" &&
	"$K" registry check "$R/registry" --root "$ROOT") >>"$LOG" 2>&1 || fail "the registry (see $LOG)"
cp "$PKEYS/proof.json" "$R/well-known/appkatalog.json"
say "registry $REGISTRY_ID: $APP $VERSION added and checked"

# ---- downloads/: the OS packages, latest and dated --------------------------------
# the install scripts install them (the owner, 2026-11-26); the archives stay in
# the registry (the self-update's), never here
if [ -n "$PACKAGES" ]; then
	for p in $PLATFORMS; do
		os=${p%/*} arch=${p#*/} e= formats= runtime= brand=
		case $os in
		linux) formats="deb rpm pacman" ;; # pacman: Arch's .pkg.tar.zst (goframework R403)
		freebsd) formats=freebsd ;;
		windows) formats=msi; e=.exe ;;
		darwin) formats=macos ;;
		*) continue ;; # OpenBSD, NetBSD: no package of their own (yet)
		esac
		progs=$W/package-programs-$os-$arch
		mkdir -p "$progs"
		for f in appkatalogd appkatalog appkatalog-shim appkatalog-tui appkatalog-wui appkatalog-gui; do
			[ ! -f "$SOURCE/dist/$os-$arch/bin/$f$e" ] || cp "$SOURCE/dist/$os-$arch/bin/$f$e" "$progs/"
		done
		# the fat GUI ships without CEF: the packages depend on what CEF needs of the system
		[ "$os/$arch" != linux/amd64 ] || [ -z "$CEF" ] || runtime="--shared-runtime $CEF"
		[ -z "$BRAND" ] || brand="--brand $BRAND"
		[ ! -d "$W/brand/icons" ] || brand="$brand --icons $W/brand/icons" # a brand with no logo: appkatalog's mark
		for f in $formats; do
			made=$W/package-$f-$os-$arch
			mkdir -p "$made"
			"$K" os-package --format "$f" --programs "$progs" $runtime $brand --version "$VERSION" --arch "$arch" --out "$made" >>"$LOG" 2>&1 ||
				fail "os-package --format $f for $os/$arch (see $LOG)"
			case $f in deb) ext=deb ;; rpm) ext=rpm ;; freebsd | macos) ext=pkg ;; msi) ext=msi ;; pacman) ext=pkg.tar.zst ;; esac
			set -- "$made"/*
			[ $# = 1 ] || fail "os-package --format $f wrote $# files"
			mv "$1" "$D/$NAME-$VERSION-$(os_name "$os")-$arch.$ext"
			cp "$D/$NAME-$VERSION-$(os_name "$os")-$arch.$ext" "$D/$NAME-$(os_name "$os")-$arch.$ext" # the latest: a plain copy (any static host)
		done
	done
fi

# ---- the install scripts, the version, URLs and keys written in ---------------------
PEM=$("$K" key pem --key "$PKEYS/publisher.key")
REGISTRY_KEY=$DEFAULT_ROOT
[ -z "$BRAND" ] || REGISTRY_KEY= # a brand's registry is baked in, locked: not added
sed -e "s|^VERSION_DEFAULT=.*|VERSION_DEFAULT='$VERSION'|" -e "s|^BASE_DEFAULT=.*|BASE_DEFAULT='$BASE_URL'|" \
	-e "s|^REGISTRY_DEFAULT=.*|REGISTRY_DEFAULT='$DEFAULT_URL'|" -e "s|^REGISTRY_KEY=.*|REGISTRY_KEY='$REGISTRY_KEY'|" \
	-e "s|^EDITION=.*|EDITION='$EDITION'|" -e "s|^NAME=.*|NAME='$NAME'|" \
	-e "s|^PUBLISHER_ID=.*|PUBLISHER_ID='$PUBLISHER_ID'|" -e "s|^PUBLISHER_KEY=.*|PUBLISHER_KEY='$PUBLISHER'|" \
	-e "s|^MAC_TEAM=''|MAC_TEAM='$MAC_TEAM'|" "$REPO/scripts/appkatalog.sh" |
	PEM=$PEM awk '/^PUBLISHER_PEM=/ { printf "PUBLISHER_PEM='"'"'%s'"'"'\n", ENVIRON["PEM"]; skip = 1; next } skip && /^-----END/ { skip = 0; next } !skip' >"$D/$NAME.sh"
sed -e "s|^\$VersionDefault = .*|\$VersionDefault = '$VERSION'|" -e "s|^\$BaseDefault = .*|\$BaseDefault = '$BASE_URL'|" \
	-e "s|^\$RegistryDefault = .*|\$RegistryDefault = '$DEFAULT_URL'|" -e "s|^\$RegistryKey = .*|\$RegistryKey = '$REGISTRY_KEY'|" \
	-e "s|^\$Edition = .*|\$Edition = '$EDITION'|" -e "s|^\$PackageName = .*|\$PackageName = '$NAME'|" \
	-e "s|^\$PublisherId = .*|\$PublisherId = '$PUBLISHER_ID'|" -e "s|^\$PublisherKey = .*|\$PublisherKey = '$PUBLISHER'|" "$REPO/scripts/appkatalog.ps1" >"$D/$NAME.ps1"
chmod 755 "$D/$NAME.sh"
for f in "$D"/*; do
	case $f in *.sha256 | *.ed25519) continue ;; esac
	"$K" download-sign "$f" --key "$PKEYS/publisher.key" >>"$LOG" 2>&1 || fail "download-sign $f (see $LOG)"
	"$K" download-verify "$f" --key "$PUBLISHER" >>"$LOG" 2>&1 || fail "download-verify $f (see $LOG)"
done

# ---- README.txt --------------------------------------------------------------------
cat >"$R/README.txt" <<EOF
$EDITION $VERSION, staged by scripts/self-release.sh (not released: the owner decides).

Where each folder goes:
  downloads/             $BASE_URL  (its root: the readme's flat names)
  registry/              $REGISTRY_URL
  well-known/appkatalog.json   https://$PUBLISHER_ID/.well-known/appkatalog.json

Install:
  curl -fsSL ${BASE_URL}$NAME.sh | sh
  irm ${BASE_URL}$NAME.ps1 | iex
or an OS package from downloads/ ($NAME-<os>-<arch>.msi, .pkg, .deb, .rpm).

On macOS the script checks the signature with Homebrew's OpenSSL when present,
else with macOS's own pkgutil --check-signature${MAC_TEAM:+ (Developer ID team $MAC_TEAM)}.

Check a download (the publisher key $PUBLISHER_ID $PUBLISHER):
  appkatalog-packager download-verify FILE --key $PUBLISHER
  (or: sha256sum -c FILE.sha256, and openssl as $NAME.sh does)

The registry: $REGISTRY_ID, root key $ROOT, the edition's own app in it (its self-update's)
  appkatalog registry add $REGISTRY_URL --key $ROOT   (a brand's edition has it baked in)
The registry baked into appkatalogd and added by the scripts: $DEFAULT_URL, root key $DEFAULT_ROOT
  (the plain edition: the directory, which lists $REGISTRY_ID's registry; publish $REGISTRY_ID's
  proof file naming it, and list it there: appkatalog-packager registry directory-add)

The keys used: the registry's $KEYS, the publisher's $PKEYS (throwaway unless
the owner's; scripts/make-real-keys.sh makes the real ones). Made once on an
offline machine (the secret files never leave it, never printed):
  appkatalog-packager key new --out publisher.key --publisher $PUBLISHER_ID --name $PUBLISHER_NAME --url https://$PUBLISHER_ID > publisher.out
  sed -n '/^{/,\$p' publisher.out > proof.json; head -n 1 publisher.out > publisher.pub
  appkatalog-packager key new --out root.key | head -n 1 > root.pub
  appkatalog-packager key new --out index.key | head -n 1 > index.pub
  appkatalog-packager key new --out approval.key | head -n 1 > approval.pub
EOF
rm -rf "$W"
say "staged: $R"
say "  downloads/: $(ls "$D" | grep -cv '\.sha256$\|\.ed25519$') files, each with .sha256 and .ed25519"
