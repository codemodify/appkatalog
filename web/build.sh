#!/bin/sh
# Builds the page into ../internal/page, which appkatalog-wui and
# appkatalog-gui embed: index.html as it is, src/main.ts bundled into
# app.js. Needs tsc and esbuild; goframework's TypeScript client is taken
# from the workspace ($GOFRAMEWORK, by default ~/go/src/goframework.io)
# until it is published. src/akapi.ts is generated from the Go API:
# go generate ./akapi. The page's own tests: node --test src/
set -eu
cd "$(dirname "$0")"
GOFRAMEWORK="${GOFRAMEWORK:-$HOME/go/src/goframework.io}"
client="$GOFRAMEWORK/app-client-typescript/src/index.ts"
[ -f "$client" ] || { echo "build.sh: no $client (set GOFRAMEWORK)" >&2; exit 1; }
tsc -p tsconfig.json
# No --sourcemap: the shipped page carries no source map.
esbuild src/main.ts --bundle --format=esm --target=es2022 \
	--alias:app-client-typescript="$client" \
	--minify \
	--outfile=../internal/page/app.js
cp index.html ../internal/page/index.html
