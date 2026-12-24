#!/usr/bin/env bash
# Books and pays through a running development stack, then checks the emails.
# Usage: scripts/smoke.sh   (API, MIDTRANS and MAILPIT override the addresses)
set -euo pipefail
API="${API:-http://localhost:5173/api}"
MIDTRANS="${MIDTRANS:-http://localhost:8090}"
MAILPIT="${MAILPIT:-http://localhost:8025}"
json() { node -e 'const d=JSON.parse(require("fs").readFileSync(0,"utf8"));const v=(new Function("d","return "+process.argv[1]))(d);console.log(v===undefined?"":v)' "$1"; }
call() { local method=$1 path=$2; shift 2; curl -fsS -X "$method" -H 'Content-Type: application/json' "$@" "$API$path"; }

curl -fsS "$API/health/ready" | json 'd.status' | grep -qx ok
token="$(call POST /auth/login -d '{"email":"budi@temu.test","password":"kata-sandi-lokal"}' | json 'd.token')"
auth=(-H "Authorization: Bearer $token")
read -r provider <<<"$(call GET '/providers?search=Melati' | json 'd.providers[0].id')"
read -r service <<<"$(call GET "/providers/$provider/services" | json 'd.services.find(s=>s.price>0).id')"

slot=""
for offset in 5 6 7 8 9; do
  date="$(date -u -d "+$offset days" +%F)"
  slot="$(call GET "/providers/$provider/availability?serviceId=$service&date=$date" | json 'd.slots.length?JSON.stringify(d.slots[Math.floor(Math.random()*d.slots.length)]):""')"
  [[ -n "$slot" ]] && break
done
[[ -n "$slot" ]] || { echo "no free slot" >&2; exit 1; }

created="$(call POST /bookings "${auth[@]}" -d "{\"providerId\":\"$provider\",\"serviceId\":\"$service\",\"customerName\":\"Budi Santoso\",\"slot\":$slot}")"
booking="$(json 'd.booking.id' <<<"$created")"
order="$(json 'd.payment.order_id' <<<"$created")"
echo "booking $booking holds $slot, order $order"

curl -fsS -X POST -H 'Content-Type: application/json' -d '{"status":"settlement","payment_type":"qris"}' "$MIDTRANS/fake/orders/$order/outcome"
state="$(call GET "/bookings/$booking" "${auth[@]}" | json 'd.booking.status+"/"+d.booking.payment_status')"
echo "booking is $state"
[[ "$state" == confirmed/paid ]]

for _ in $(seq 1 20); do
  mails="$(curl -fsS "$MAILPIT/api/v1/messages?limit=50" | json 'd.messages.filter(m=>m.To.some(t=>t.Address==="budi@temu.test")).length')"
  [[ "$mails" -ge 2 ]] && break
  sleep 1
done
echo "$mails emails to the customer"
[[ "$mails" -ge 2 ]]
echo "smoke test passed"
