#!/bin/sh
# Checks everything: formatting, the tests, and then people of all kinds who play
# in a real browser, on a laptop and on a phone. It prints what fails, and fails
# if anything does. "check.sh quick" leaves out the browser, and "check.sh browser"
# is a short part of it alone.
#
# The output of each step is in $LOGS (bin/logs). Only one can run at a time.
set -u
cd "$(dirname "$0")"
LOGS=${LOGS:-bin/logs}
mkdir -p "$LOGS" && rm -f "$LOGS"/*.log
bad=0

step() { # step NAME COMMAND...
	name=$1
	shift
	if "$@" >"$LOGS/$name.log" 2>&1; then
		echo "ok    $name"
	else
		echo "FAIL  $name"
		grep -E 'FAIL|never happened|canceled|panic|ERROR|^[^ ]+\.go:[0-9]+' "$LOGS/$name.log" | head -12 | cut -c1-300 | sed 's/^/      /'
		bad=1
	fi
}

format() {
	l=$(gofmt -l .)
	[ -z "$l" ] || { echo "$l" | sed 's/^/FAIL not formatted: /'; return 1; }
}

build() {
	GOOS=js GOARCH=wasm go build -ldflags="-s -w" -o web/ai.wasm ./cmd/ai-wasm &&
		rm -f web/wasm_exec.js && cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" web/wasm_exec.js &&
		go build -o bin/mtgweb ./cmd/server && go build -o bin/soak ./cmd/soak && (cd e2e && go vet . && go build -o ../bin/e2e .)
}

git log -1 --format='%h %s' 2>/dev/null
step format format
step build build # first, so that what is edited meanwhile does not get in
if [ "${1:-}" != browser ]; then
	step vet go vet ./...
	step tests go test -timeout 900s -count=1 ./...
fi
case ${1:-} in
quick) set -- ;;
browser) set -- people combat "-phone combat" ;;
*) set -- "" "-phone adventure" "-phone people" people long floors name "-phone table" combat "-phone combat" ;;
esac
for w; do
	step "browser$(echo " $w" | tr -d ' ')" ./bin/e2e $w
done
exit $bad
