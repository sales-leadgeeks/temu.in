#!/bin/sh
# Alertmanager cannot read settings from the environment, so this writes its file.
set -eu
umask 077
{
  echo "route:"
  echo "  receiver: owner"
  echo "  group_by: [alertname]"
  echo "  group_wait: 30s"
  echo "  repeat_interval: 12h"
  echo "  routes:"
  echo "    - matchers: ['severity=\"page\"']"
  echo "      receiver: owner"
  echo "      repeat_interval: 2h"
  echo "receivers:"
  echo "  - name: owner"
  if [ -n "$ALERT_EMAIL_TO" ] && [ -n "$ALERT_SMTP_HOST" ]; then
    printf '%s' "$ALERT_SMTP_PASSWORD" >/tmp/password
    echo "    email_configs:"
    echo "      - to: '$ALERT_EMAIL_TO'"
    echo "        from: '$ALERT_EMAIL_FROM'"
    echo "        smarthost: '$ALERT_SMTP_HOST'"
    echo "        auth_username: '$ALERT_SMTP_USERNAME'"
    echo "        auth_password_file: /tmp/password"
    echo "        send_resolved: true"
  else
    echo "ALERT_EMAIL_TO or ALERT_SMTP_HOST is empty: alerts show in Grafana only" >&2
  fi
} >/tmp/alertmanager.yml
exec /bin/alertmanager --config.file=/tmp/alertmanager.yml --storage.path=/alertmanager --cluster.listen-address=
