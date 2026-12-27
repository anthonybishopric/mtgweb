FORGE ?= ../forge
.PHONY: all wasm run test import

all: wasm
	go build -o bin/mtgweb ./cmd/server

# The computer opponent, which runs in the browser.
wasm:
	GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o web/ai.wasm ./cmd/ai-wasm
	cp "$$(go env GOROOT)/lib/wasm/wasm_exec.js" web/wasm_exec.js

run: all
	./bin/mtgweb

test:
	go vet ./...
	go test ./...

# Rebuild the card and world data from a Forge checkout: make import FORGE=/path/to/forge
# It runs twice because the decks are built from the cards that the first run embeds.
import:
	go run ./cmd/forge-import -forge "$(FORGE)" >/dev/null
	go run ./cmd/forge-import -forge "$(FORGE)"
