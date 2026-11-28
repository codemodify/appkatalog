#!/bin/sh
# make-real-keys.sh: make the owner's real App Katalog keys, once.
#
# Run it yourself, ideally on an offline machine. It makes two sets:
#   appkatalog.net/  App Katalog's own publisher key and the appkatalog.net
#                    registry's keys
#   codemodify.net/  the suite apps' publisher key and the codemodify.net
#                    registry's keys
# each holding:
#   publisher.key  publisher.pub  proof.json   signs releases and downloads
#   root.key       root.pub                    the registry's root: keep offline
#   index.key      index.pub                   signs the registry's index (weekly)
#   approval.key   approval.pub                curator approvals (optional)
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

make_set() { # domain, edition name
	d=$OUT/$1
	mkdir "$d"
	(cd "$d" &&
		"$K" key new --out publisher.key --publisher "$1" --name "$2" --url "https://$1" >publisher.out &&
		sed -n '/^{/,$p' publisher.out >proof.json && head -n 1 publisher.out >publisher.pub && rm publisher.out &&
		"$K" key new --out root.key | head -n 1 >root.pub &&
		"$K" key new --out index.key | head -n 1 >index.pub &&
		"$K" key new --out approval.key | head -n 1 >approval.pub)
	chmod 600 "$d"/*.key
	echo "made $d"
}

make_set appkatalog.net appkatalog
make_set codemodify.net codemodify

cat <<EOF

Done. In $OUT:
  hand back (public): */publisher.pub */proof.json */root.pub */index.pub */approval.pub
  keep (secret):      */publisher.key */root.key */index.key */approval.key
    - root.key: offline, backed up (it rotates or revokes the others)
    - index.key: where the registry is built (it re-signs the index at least weekly)
    - publisher.key: where releases are built
proof.json is served at https://<domain>/.well-known/appkatalog.json.
EOF
