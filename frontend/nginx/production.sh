#!/bin/sh
# Starts Nginx for production (deploy/compose.yaml).
set -eu
conf=/etc/nginx/production.conf
if [ ! -e /proc/net/if_inet6 ]; then # a server without IPv6
  sed '/listen \[::\]/d' "$conf" >/tmp/production.conf
  conf=/tmp/production.conf
fi
# Reads a renewed certificate within six hours. The certificate container renews
# it a month before it ends.
while sleep 21600; do nginx -c "$conf" -s reload; done &
exec nginx -c "$conf" -g 'daemon off;'
