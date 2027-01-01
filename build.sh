#!/bin/sh
# Builds everything: the AI for the browser, then the server, which contains the
# page and the AI. Hosts such as Render run this; so does `make`.
set -eu
cd "$(dirname "$0")"

GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o web/ai.wasm ./cmd/ai-wasm
rm -f web/wasm_exec.js # Go's copy may be read-only
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/wasm_exec.js
# Without them the adventure is drawn with plain shapes. Where a token for our
# pictures is set, a build without any is a failure: the site stays as it is.
if ! go run ./cmd/sprites; then
	if [ -n "${ART_TOKEN:-}" ]; then
		echo "no sprites: giving up" >&2
		exit 1
	fi
	echo "building without sprites"
fi
go build -o bin/mtgweb ./cmd/server
