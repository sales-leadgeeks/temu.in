#!/usr/bin/env bash
# Build a local govulncheck database from the golang.org/x/vulndb module.
#
# For networks where https://vuln.go.dev is blocked but the Go module proxy is
# reachable. Prints the file:// URL to pass as GOVULNDB (or -db). The database
# is rebuilt only when the module has a newer version.
set -euo pipefail

out="${1:-${XDG_CACHE_HOME:-$HOME/.cache}/temu-vulndb}"
mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"
go mod init vulndb-fetch >/dev/null 2>&1
version="$(go list -m -f '{{.Version}}' golang.org/x/vulndb@latest)"
if [[ "$(cat "$out/VERSION" 2>/dev/null || true)" != "$version" ]]; then
  dir="$(go mod download -json "golang.org/x/vulndb@$version" | sed -n 's/^\t"Dir": "\(.*\)",$/\1/p')"
  rm -rf "$out/db"
  go run "golang.org/x/vulndb/cmd/indexdb@$version" -out "$out/db" -vulns "$dir/data/osv" >/dev/null 2>&1
  mkdir -p "$out/db/ID"
  cp "$dir"/data/osv/*.json "$out/db/ID/"
  chmod -R u+w "$out/db"
  echo "$version" >"$out/VERSION"
fi
echo "file://$out/db"
