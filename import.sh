#!/bin/sh
# Takes over the cards and the adventure from a Forge checkout, and says which
# cards are new since the last commit and which are gone, of which there should
# be none.
#
#	./import.sh FORGE [ORACLE [DEFAULT]]
#
# ORACLE and DEFAULT are Scryfall's files oracle-cards.jsonl.gz and
# default-cards.jsonl.gz (scryfall.com/docs/api/bulk-data), for the pictures.
# Without them, the known ones are kept.
set -eu
cd "$(dirname "$0")"
forge=${1:?usage: import.sh FORGE [ORACLE [DEFAULT]]}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
names() { gunzip -c | grep '^Name:' | cut -c6- | LC_ALL=C sort -u; }
git show HEAD:data/cards.txt.gz | names >"$tmp/was"
go run ./cmd/forge-import -forge "$forge" ${2:+-scryfall "$2"} >"$tmp/log" 2>&1 || { tail -20 "$tmp/log" >&2; exit 1; }
# The decks are built from the cards that the first run embeds.
go run ./cmd/forge-import -forge "$forge" >"$tmp/log" 2>&1 || { tail -20 "$tmp/log" >&2; exit 1; }
[ -z "${3:-}" ] || go run ./cmd/art-import -scryfall "$3" | tail -1
grep 'fixes.txt' "$tmp/log" || true # a correction that Forge has made too
grep '^cards: ' "$tmp/log"
names <data/cards.txt.gz >"$tmp/now"
LC_ALL=C comm -13 "$tmp/was" "$tmp/now" | sed 's/^/new: /'
LC_ALL=C comm -23 "$tmp/was" "$tmp/now" | sed 's/^/GONE: /'
