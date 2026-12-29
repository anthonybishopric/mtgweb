FORGE ?= ../forge
.PHONY: all run test import e2e soak

all:
	./build.sh

run: all
	./bin/mtgweb

test:
	go vet ./...
	go test ./...

# Rebuild the card and world data from a Forge checkout: make import FORGE=/path/to/forge
# SCRYFALL=oracle-cards.jsonl.gz also looks up card pictures (scryfall.com/docs/api/bulk-data).
# It runs twice because the decks are built from the cards that the first run embeds.
import:
	go run ./cmd/forge-import -forge "$(FORGE)" $(if $(SCRYFALL),-scryfall "$(SCRYFALL)") >/dev/null
	go run ./cmd/forge-import -forge "$(FORGE)"

# Play in a real browser (Chrome): make e2e, or make e2e ARGS=adventure
e2e: all
	go build -o bin/soak ./cmd/soak
	cd e2e && go build -o ../bin/e2e .
	./bin/e2e $(ARGS)

# Play against a running server and tell of slow answers and broken connections:
# make soak URL=https://mtgweb.example.com ARGS="-think 1s,20s,40s -for 10m"
URL ?= http://localhost:8080
soak:
	go run ./cmd/soak -url "$(URL)" $(ARGS)
