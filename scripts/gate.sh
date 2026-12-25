#!/usr/bin/env bash
# The full quality gate, exactly as CI runs it. The independent halves run in
# parallel; each writes to its own log, printed when it fails.
#
# Usage: scripts/gate.sh [backend] [frontend] [spec] [secrets] [e2e]   (default: all but e2e)
# Needs PostgreSQL for the integration tests (TEST_DATABASE_URL) and Docker for
# the secret scan.
set -uo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
export TEST_DATABASE_URL="${TEST_DATABASE_URL:-postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable}"
export REQUIRE_INTEGRATION=1
logs="$(mktemp -d)"
targets=("$@")
[[ ${#targets[@]} -eq 0 ]] && targets=(backend frontend spec secrets)

backend_static() (
  set -e
  cd "$root/backend"
  test -z "$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }
  go vet ./...
  go build ./...
)
backend_test() (
  set -e
  cd "$root/backend"
  go test -race -coverprofile=coverage.out -covermode=atomic ./...
  ./scripts/coverage-check.sh coverage.out
)
backend_vuln() (
  set -e
  cd "$root/backend"
  # Fall back to a local copy of the database where vuln.go.dev is blocked.
  if [[ -z "${GOVULNDB:-}" ]] && ! curl -sfo /dev/null --max-time 10 https://vuln.go.dev/index/db.json; then
    GOVULNDB="$("$root/scripts/vulndb.sh")"
  fi
  go run golang.org/x/vuln/cmd/govulncheck@latest ${GOVULNDB:+-db "$GOVULNDB"} ./...
)
frontend_static() (
  set -e
  cd "$root/frontend"
  npm audit --omit=dev --audit-level=high
  npm run gen:api
  git diff --exit-code -- src/api/schema.ts
  npm run lint
)
frontend_test() ( cd "$root/frontend" && npm test -- --run )
frontend_build() ( cd "$root/frontend" && npm run build )
spec() ( cd "$root" && npx --yes @redocly/cli@1 lint --config backend/openapi/redocly.yaml backend/openapi/openapi.yaml )
# The whole history and the working tree, with the version CI uses.
secrets() (
  set -e
  image="$(grep -om1 'zricethezav/gitleaks:[^ ]*' "$root/.github/workflows/security.yml")"
  scan() { docker run --rm -v "$root:/repo:ro" "$image" "$@" --config /repo/.gitleaks.toml --gitleaks-ignore-path /repo/.gitleaksignore --redact; }
  scan git /repo
  for dir in backend e2e/tests frontend/src frontend/nginx scripts deploy docs .github; do scan dir "/repo/$dir"; done
)
e2e() ( cd "$root/e2e" && npm test )

declare -A pids
start() { "$1" >"$logs/$1.log" 2>&1 & pids[$1]=$!; }
for t in "${targets[@]}"; do
  case "$t" in
    backend) start backend_static; start backend_test; start backend_vuln ;;
    frontend) start frontend_static; start frontend_test; start frontend_build ;;
    spec) start spec ;;
    secrets) start secrets ;;
    e2e) start e2e ;;
    *) echo "unknown target: $t" >&2; exit 2 ;;
  esac
done
failed=0
for name in "${!pids[@]}"; do
  if wait "${pids[$name]}"; then
    echo "ok    $name"
  else
    echo "FAIL  $name"
    tail -n "${GATE_LINES:-60}" "$logs/$name.log"
    failed=1
  fi
done
echo "logs: $logs"
exit $failed
