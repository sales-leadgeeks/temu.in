#!/usr/bin/env bash
# Fills a separate database with 100,000 bookings and measures the API on it.
# Needs the development stack (docker compose up -d --build). The API under test
# gets the limits of one replica in production.
#
#   scripts/load/run.sh           make the data if needed, then measure
#   scripts/load/run.sh data      only make the data again
#   RATE=200 DURATION=5m scripts/load/run.sh
#   KEEP=1 …                      leaves the API running on port 8081
set -euo pipefail
cd "$(dirname "$0")/../.."
database=temu_load
password=kata-sandi-lokal # of every development account
sql() { docker compose exec -T postgres psql -U postgres --set ON_ERROR_STOP=1 "$@"; }

if [ "${1:-}" = data ] || [ "$(sql -Atc "SELECT COUNT(*) FROM pg_database WHERE datname = '$database'")" = 0 ]; then
  docker rm --force temu-load >/dev/null 2>&1 || true
  sql -qc "DROP DATABASE IF EXISTS $database" -c "CREATE DATABASE $database"
  # Also brings the categories.
  docker compose run --rm -T -e "DATABASE_URL=postgres://postgres:postgres@postgres:5432/$database?sslmode=disable" --entrypoint /bin/migrate backend </dev/null
  hash="$(sql temu_in -Atc "SELECT password FROM users WHERE email = 'budi@temu.test'")"
  sql "$database" -q -v hash="$hash" <scripts/load/data.sql
fi
[ "${1:-}" != data ] || exit 0

docker rm --force temu-load >/dev/null 2>&1 || true
docker compose run --detach --no-deps --name temu-load --publish 127.0.0.1:8081:8080 \
  -e "DATABASE_URL=postgres://postgres:postgres@postgres:5432/$database?sslmode=disable" -e REDIS_URL=redis://redis:6379/1 \
  -e RATE_LIMIT_REQUESTS=100000000 -e LOG_LEVEL=error backend >/dev/null
docker update --cpus 1.5 --memory 512m --memory-swap 512m temu-load >/dev/null
[ -n "${KEEP:-}" ] || trap 'docker rm --force temu-load >/dev/null' EXIT
until curl -fso /dev/null --noproxy '*' http://127.0.0.1:8081/health/ready; do sleep 1; done
docker run --rm -i --network host -e "PASSWORD=$password" -e "RATE=${RATE:-100}" -e "DURATION=${DURATION:-2m}" -e NO_PROXY='*' grafana/k6:2.4.0 run --quiet - <scripts/load/requests.js
