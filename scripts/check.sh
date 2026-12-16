#!/bin/sh
# Runs every check a commit must pass. The pre-commit hook calls it, and
# people and agents run it by hand before finishing a change.
set -eu
cd "$(git rev-parse --show-toplevel)"

echo "check: go vet"
go vet ./...

# Also reports files gofmt would change (see .golangci.yml).
echo "check: golangci-lint"
go tool -modfile=tools/go.mod golangci-lint run ./...

echo "check: go test"
go test ./...

# The web checks need its packages; a checkout that never ran npm ci in web/
# skips them and says so.
if [ -d web/node_modules ]; then
	echo "check: web (oxfmt, oxlint, tsc, vitest)"
	npm --prefix web run --silent check
else
	echo "check: web skipped; run npm ci in web/ to check it"
fi

if [ -d forge/node_modules ]; then
	echo "check: forge (node --test)"
	npm --prefix forge test --silent
else
	echo "check: forge skipped; run npm ci in forge/ to check it"
fi
