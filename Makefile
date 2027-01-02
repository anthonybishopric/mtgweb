FORGE ?= ../forge
.PHONY: all run test check import missing e2e soak

all:
	./build.sh

run: all
	./bin/mtgweb

test:
	go vet ./...
	go test ./...

# Everything, also in the browser; takes about half an hour. "make check QUICK=quick" leaves the browser out.
check:
	./check.sh $(QUICK)

# Take over the cards and the adventure from a Forge checkout: make import FORGE=/path/to/forge
# ORACLE=oracle-cards.jsonl.gz and DEFAULT=default-cards.jsonl.gz also look up pictures (scryfall.com/docs/api/bulk-data).
import:
	./import.sh "$(FORGE)" "$(ORACLE)" "$(DEFAULT)"

# Say why each card that is left out is; with ORACLE only those that are played, the most played first.
missing:
	@go run ./cmd/forge-import -forge "$(FORGE)" $(if $(ORACLE),-scryfall "$(ORACLE)") -world=false -out "$$(mktemp -d)" -why all | grep '^missing '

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
