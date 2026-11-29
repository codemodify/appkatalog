#!/bin/sh
# make-real-keys.sh: make the owner's real App Katalog keys, once.
#
# Run it yourself, ideally on an offline machine. It makes two sets:
#   codemodify.net/  the one publisher key (it signs App Katalog's releases
#                    and downloads and the suite apps'), its proof file, and
#                    the codemodify.net registry's keys
#   appkatalog.net/  the appkatalog.net registry's keys only: appkatalog.net
#                    publishes nothing, it lists and hosts (the directory;
#                    the owner, 2026-11-29)
# holding:
#   publisher.key  publisher.pub  proof.json   codemodify.net only: signs releases and downloads
#   root.key       root.pub                    the registry's root: keep offline
#   index.key      index.pub                   signs the registry's index (weekly)
#   approval.key   approval.pub                curator approvals (optional)
#
# codemodify.net's proof.json lists github.com/codemodify as a further place
# (spec 3.2a: gold): publish the same file at
# https://codemodify.net/.well-known/appkatalog.json and as appkatalog.json
# in the repository github.com/codemodify/wellknown (default branch).
#
# The *.key files are the secret halves: they never leave your keeping and
# are never printed. Hand back only the *.pub files and proof.json.
#
# Usage: sh make-real-keys.sh OUT [PACKAGER]
#   OUT       a new folder (it must not exist yet)
#   PACKAGER  the appkatalog-packager program (default: the one on PATH)
# Build the packager from this repository with:
#   go build -o appkatalog-packager ./packager
set -eu

OUT=${1:?usage: sh make-real-keys.sh OUT [PACKAGER]}
K=${2:-appkatalog-packager}
command -v "$K" >/dev/null 2>&1 || { echo "make-real-keys: no $K (see Usage)" >&2; exit 1; }
[ ! -e "$OUT" ] || { echo "make-real-keys: $OUT is there already; it never overwrites keys" >&2; exit 1; }

umask 077
mkdir -p "$OUT"
case $K in /*) ;; */*) K=$(cd "$(dirname "$K")" && pwd)/$(basename "$K") ;; esac

make_set() { # domain, [publisher name, further places...]: a publisher key only with a name
	d=$OUT/$1
	domain=$1
	mkdir "$d"
	shift
	if [ $# -gt 0 ]; then
		name=$1
		shift
		also=
		for place in "$@"; do also="$also --also $place"; done
		# shellcheck disable=SC2086 # the places are split on purpose
		(cd "$d" &&
			"$K" key new --out publisher.key --publisher "$domain" --name "$name" --url "https://$domain" $also >publisher.out &&
			sed -n '/^{/,$p' publisher.out >proof.json && head -n 1 publisher.out >publisher.pub && rm publisher.out)
	fi
	(cd "$d" &&
		"$K" key new --out root.key | head -n 1 >root.pub &&
		"$K" key new --out index.key | head -n 1 >index.pub &&
		"$K" key new --out approval.key | head -n 1 >approval.pub)
	chmod 600 "$d"/*.key
	echo "made $d"
}

make_set codemodify.net codemodify github.com/codemodify
make_set appkatalog.net

cat <<EOF

Done. In $OUT:
  hand back (public): codemodify.net/publisher.pub codemodify.net/proof.json */root.pub */index.pub */approval.pub
  keep (secret):      codemodify.net/publisher.key */root.key */index.key */approval.key
    - root.key: offline, backed up (it rotates or revokes the others)
    - index.key: where the registry is built (it re-signs the index at least weekly)
    - publisher.key: where releases are built
codemodify.net/proof.json is served, the same file, at
  https://codemodify.net/.well-known/appkatalog.json and
  github.com/codemodify/wellknown: appkatalog.json (default branch).
Before submitting codemodify.net's registry to appkatalog.net's directory,
name it in that file: appkatalog-packager registry proof <its folder> --proof proof.json.
App Katalog's own release: sh scripts/self-release.sh --keys OUT/appkatalog.net --publisher-keys OUT/codemodify.net ...
EOF
