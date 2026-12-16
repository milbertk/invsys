#!/usr/bin/env bash
# invsys — download the Go libraries, create go.sum, build and test (invsys #2).
#
# Use it the first time, and after any change to go.mod:
#   cd ~/projects/go/src/github.com/milbertk/invsys
#   bash devtools/invsys-deps.sh          # deps + build + vet + tests
#   bash devtools/invsys-deps.sh --run    # same, then starts invsys (go run .)
set -euo pipefail

cd "$(dirname "$0")/.."
echo "== invsys: $(pwd)"

if ! command -v go >/dev/null 2>&1; then
  echo "ERROR: Go is not installed or not in PATH." >&2
  exit 1
fi
echo "== $(go version)"

# Your milbertk libraries are public on GitHub, so the normal Go proxy works.
# If one day they become private, uncomment the next line:
# export GOPRIVATE=github.com/milbertk/*

echo "== 1/4 go mod tidy (downloads libraries, writes go.sum)"
go mod tidy

echo "== 2/4 go build"
go build -o invsys .

echo "== 3/4 go vet"
go vet ./...

echo "== 4/4 go test"
JWT_SECRET="${JWT_SECRET:-dev-test-secret}" go test ./...

echo "== OK: go.sum created, invsys builds and tests pass."
[ -f connection.json ] || echo "   Reminder: create connection.json (see connection.example.json)."
[ -f .env ] || echo "   Reminder: create .env (see .env.example)."

if [ "${1:-}" = "--run" ]; then
  echo "== Starting invsys (Ctrl+C to stop)"
  exec go run .
fi
