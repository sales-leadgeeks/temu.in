#!/usr/bin/env bash
# Rehearses production on this machine, from an empty server to a rollback, with
# throwaway settings and images built from this checkout. CI runs it on every
# change. It needs Docker and leaves nothing behind.
#
#   deploy/rehearse.sh              everything
#   KEEP=1 deploy/rehearse.sh       leaves the stack running afterwards
set -euo pipefail
export NO_PROXY='*' no_proxy='*' # everything it asks is on this machine
source_dir="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
port=18443
domain=rehearsal.example.com
export IMAGE_PREFIX=temu-rehearsal COMPOSE_PROJECT_NAME=temu-rehearsal
temu="$work/deploy/temu"

step() { printf '\n\033[1;36m### %s\033[0m\n' "$*"; }
fail() { printf '\033[1;31mFAILED: %s\033[0m\n' "$*" >&2; exit 1; }
# shellcheck disable=SC2329 # called by the trap
cleanup() {
  local result=$?
  [ -z "${watcher:-}" ] || kill "$watcher" 2>/dev/null || true
  if [ $result -ne 0 ] && [ -e "$work/deploy/.release/current" ]; then "$temu" compose logs --tail 40 backend web >&2 || true; fi
  if [ -z "${KEEP:-}" ]; then
    VERSION=any docker compose --project-directory "$work/deploy" --profile '*' down --volumes --remove-orphans >/dev/null 2>&1 || true
    rm -rf "$work"
  else
    echo "left running from $work"
  fi
  exit $result
}
trap cleanup EXIT

# get PATH [curl options]: asks the way a browser does.
get() { local path=$1; shift; curl --silent --insecure --max-time 10 --resolve "$domain:$port:127.0.0.1" --resolve "www.$domain:$port:127.0.0.1" "$@" "https://$domain:$port$path"; }
expect() { local what=$1 want=$2 got=$3; [[ "$got" == *"$want"* ]] || fail "$what: wanted \"$want\", got \"${got:0:400}\""; echo "ok: $what"; }
query() { "$temu" compose exec -T postgres psql -U postgres temu_in -Atc "$1" </dev/null; }
register() {
  local status
  status="$(get /api/auth/register -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "{\"email\":\"$1\",\"password\":\"lampu-kuning-42\",\"name\":\"Uji\"}")"
  [ "$status" = 200 ] || fail "registering $1: $status"
}

step "Images"
if [ -z "${SKIP_BUILD:-}" ]; then
  # shellcheck disable=SC2086 # BUILD_FLAGS may hold several
  {
    docker build --quiet ${BUILD_FLAGS:-} --tag "$IMAGE_PREFIX/backend:v1" "$source_dir/backend"
    docker build --quiet ${BUILD_FLAGS:-} --tag "$IMAGE_PREFIX/backup:v1" --target backup "$source_dir/backend"
    docker build --quiet ${BUILD_FLAGS:-} --tag "$IMAGE_PREFIX/web:v1" --build-arg VITE_RELEASE=v1 "$source_dir/frontend"
  }
fi
# The next version changes the database, as most do.
cp -R "$source_dir/backend" "$work/backend"
echo 'CREATE TABLE rehearsal (id INTEGER);' >"$work/backend/internal/database/migrations/900000_rehearsal.up.sql"
echo 'DROP TABLE rehearsal;' >"$work/backend/internal/database/migrations/900000_rehearsal.down.sql"
# shellcheck disable=SC2086
docker build --quiet ${BUILD_FLAGS:-} --tag "$IMAGE_PREFIX/backend:v2" "$work/backend"
for image in backend backup web; do
  [ $image = backend ] || docker tag "$IMAGE_PREFIX/$image:v1" "$IMAGE_PREFIX/$image:v2"
  docker tag "$IMAGE_PREFIX/$image:v1" "$IMAGE_PREFIX/$image:broken"
done
# A release whose API stops right after it starts.
printf 'FROM %s\nENTRYPOINT ["/bin/api", "healthcheck"]\n' "$IMAGE_PREFIX/backend:v1" | docker build --quiet --tag "$IMAGE_PREFIX/backend:broken" -

step "A new server"
cp -R "$source_dir/deploy" "$work/deploy"
rm -rf "$work/deploy/.env" "$work/deploy/.release"
"$temu" init "$domain"
"$temu" init "$domain" 2>/dev/null && fail "init replaced existing secrets"
expect "only the owner can read the secrets" 600 "$(stat -c %a "$work/deploy/.env")"
"$temu" keygen v1 >"$work/key.txt"
set_value() { sed -i "s|^$1=.*|$1=$2|" "$work/deploy/.env"; }
"$temu" deploy v1 >/dev/null 2>&1 && fail "installed with empty settings"
set_value HTTP_PORT 18080
set_value HTTPS_PORT $port
set_value GRAFANA_PORT 13000
set_value IMAGE_PREFIX $IMAGE_PREFIX
set_value BACKUP_RECIPIENT "$(grep '^age1' "$work/key.txt")"
set_value ADMIN_EMAIL admin@$domain
set_value ADMIN_PASSWORD kapal-merah-di-laut-9
set_value S3_ENDPOINT https://storage.$domain
set_value S3_BUCKET temu
set_value S3_ACCESS_KEY rehearsal
set_value S3_SECRET_KEY "$(openssl rand -hex 16)"
set_value EMAIL_PROVIDER smtp
set_value SUPPORT_EMAIL bantuan@$domain
set_value SMTP_HOST mail.$domain
set_value MIDTRANS_SERVER_KEY "$(openssl rand -hex 16)"
set_value MIDTRANS_SIGNATURE_KEY change-me
[ -z "${EDGE_IPV6:-}" ] || set_value EDGE_IPV6 "$EDGE_IPV6"
[ -z "${PROFILES+set}" ] || set_value COMPOSE_PROFILES "$PROFILES"
expect "a default secret is refused before anything starts" "MIDTRANS_SIGNATURE_KEY" "$("$temu" deploy v1 2>&1 || true)"
set_value MIDTRANS_SIGNATURE_KEY "$(openssl rand -hex 16)"

step "First installation"
"$temu" deploy v1
expect "health" '"status":"ok"' "$(get /api/health/ready)"
expect "plain HTTP leads to HTTPS" "https://$domain/p/x?a=1" "$(curl -s -o /dev/null -w '%{redirect_url}' -H "Host: $domain" 'http://127.0.0.1:18080/p/x?a=1')"
expect "www leads to the bare domain" "https://$domain/p/x?a=1" "$(curl -ks -o /dev/null -w '%{redirect_url}' --resolve "www.$domain:$port:127.0.0.1" "https://www.$domain:$port/p/x?a=1")"
headers="$(get / -D - -o /dev/null)"
expect "HSTS" "strict-transport-security: max-age=31536000" "$(tr '[:upper:]' '[:lower:]' <<<"$headers")"
expect "content security policy" "default-src 'self'; script-src 'self'" "$headers"
expect "HTTP/2" "HTTP/2 200" "$headers"
expect "link previews" 'og:image' "$(get / -A WhatsApp/2.0)"
expect "the picture of a link preview" 'image/png' "$(get /og.png -A WhatsApp/2.0 -o /dev/null -w '%{content_type}')"
curl -ks --tls-max 1.1 --resolve "$domain:$port:127.0.0.1" "https://$domain:$port/" -o /dev/null && fail "TLS 1.1 is accepted"
curl -s -o /dev/null -H "Host: $domain" 'http://127.0.0.1:18080/api/calendar/alamat-rahasia.ics'
get /api/calendar/alamat-rahasia.ics -o /dev/null
[[ "$("$temu" compose logs web)" != *alamat-rahasia* ]] || fail "a secret calendar address is in the log"
echo "ok: secret addresses are not logged"
get /api/features -H 'X-Forwarded-For: 198.51.100.77' -o /dev/null
logs="$("$temu" compose logs backend)"
expect "requests are logged" /api/features "$logs"
[[ "$logs" != *198.51.100.77* ]] || fail "a client can choose its own address"
echo "ok: clients cannot choose their address"
published="$(docker ps --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME" --format '{{.Label "com.docker.compose.service"}} {{.Ports}}' | grep -- '->' | cut -d' ' -f1 | sort -u | tr '\n' ' ')"
case "$published" in "web " | "grafana web ") ;; *) fail "published ports: $published" ;; esac
echo "ok: only Nginx is reachable from outside"
expect "the API is no superuser" f "$(query "SELECT rolsuper FROM pg_roles WHERE rolname = 'temu'")"
expect "the first admin exists" 1 "$(query "SELECT COUNT(*) FROM users WHERE role = 'admin'")"
expect "metrics are not public" '<!doctype html>' "$(get /metrics | tr '[:upper:]' '[:lower:]')"

step "Backup and restore"
register sebelum@$domain
"$temu" backup
name="$("$temu" backups | grep -o 'temu-.*\.age' | head -n 1)"
register sesudah@$domain
"$temu" restore "$name" </dev/null 2>/dev/null && fail "restored without the key"
"$temu" restore "$name" <"$work/key.txt"
expect "the restored database has the account of before" 1 "$(query "SELECT COUNT(*) FROM users WHERE email = 'sebelum@$domain'")"
expect "and not the one of after" 0 "$(query "SELECT COUNT(*) FROM users WHERE email = 'sesudah@$domain'")"
expect "the old database is kept" 1 "$(query "SELECT COUNT(*) FROM pg_database WHERE datname LIKE 'temu_in_before_%'")"

step "A new version, while customers use the site"
(
  while :; do
    status="$(get /api/categories -o /dev/null -w '%{http_code}' || true)"
    echo "$status"
    sleep 0.3 # below the rate limit
  done
) >"$work/statuses" &
watcher=$!
"$temu" deploy v2
expect "running version" "current:  v2" "$("$temu" status)"

step "A version that does not work"
expect "is given up" "broken was not installed. v2 is running" "$("$temu" deploy broken 2>&1 || true)"
expect "the site answers" '"status":"ok"' "$(get /api/health/ready)"

step "Going back"
docker tag "$IMAGE_PREFIX/backend:v1" "$IMAGE_PREFIX/backend:kept"
docker rmi "$IMAGE_PREFIX/backend:v1" >/dev/null
"$temu" rollback >/dev/null 2>&1 && fail "went back to a version whose image is gone"
expect "a rollback that cannot work changes nothing" "current:  v2" "$("$temu" status)"
docker tag "$IMAGE_PREFIX/backend:kept" "$IMAGE_PREFIX/backend:v1"
"$temu" rollback
expect "running version" "current:  v1" "$("$temu" status)"
expect "the newer schema stays" 900000 "$(query 'SELECT version FROM schema_migrations')"

step "Changing settings on the older version, with a new database password"
set_value DATABASE_PASSWORD "$(openssl rand -hex 32)"
"$temu" deploy
expect "running version" "current:  v1" "$("$temu" status)"
kill "$watcher"; wait "$watcher" 2>/dev/null || true; watcher=""
echo "answers during the four changes: $(sort "$work/statuses" | uniq -c | tr '\n' ' ')"
# The API is replaced without an error. Replacing Nginx closes the door for the
# blink in which the new container takes over the ports.
errors="$(grep -cv '^[02]00' "$work/statuses" || true)" closed="$(grep -c '^000' "$work/statuses" || true)"
[ "$errors" = 0 ] || fail "$errors requests got an error during the changes"
[ "$closed" -le 20 ] || fail "$closed requests found nobody during the changes"

step "A backup of the newer version, restored on the older one"
"$temu" restore "$("$temu" backups | grep -o 'temu-.*\.age' | head -n 1)" <"$work/key.txt"
expect "health" '"status":"ok"' "$(get /api/health/ready)"

if [ -n "$(docker ps --quiet --filter "name=^$COMPOSE_PROJECT_NAME-prometheus")" ]; then
  step "Monitoring"
  prometheus() { "$temu" compose exec -T prometheus wget -qO- "http://localhost:9090/api/v1/$1" </dev/null; }
  # Its current targets, not the "up" metric: that shows replaced containers for
  # another five minutes.
  seen=""
  for _ in $(seq 40); do
    seen="$(prometheus 'targets?state=active' | grep -o '"health":"[a-z]*"\|"scrapePool":"[a-z]*"' | cut -d'"' -f4 | sort | uniq -c | awk '{printf "%s=%s ", $2, $1}')"
    [ "$seen" != "api=2 backup=1 node=1 site=1 up=5 " ] || break
    sleep 3
  done
  [ "$seen" = "api=2 backup=1 node=1 site=1 up=5 " ] || fail "Prometheus reads $seen"
  echo "ok: Prometheus reads both replicas, the backup, the server and the site"
  expect "the probe reads the certificate" '"value"' "$(prometheus 'query?query=probe_ssl_earliest_cert_expiry')"
  expect "Alertmanager is connected" '"url":"http://alertmanager:9093' "$(prometheus alertmanagers)"
  password="$(sed -n 's/^GRAFANA_PASSWORD=//p' "$work/deploy/.env")"
  expect "the dashboard is loaded" '"uid":"temu"' "$(curl -s --retry 10 --retry-connrefused --user "admin:$password" http://127.0.0.1:13000/api/search)"
fi

step "Everything worked"
