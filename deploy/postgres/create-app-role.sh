#!/bin/bash
# Runs once, when the database folder is new. The API owns its database but is not
# a superuser: whoever gets hold of its password cannot leave this database.
set -euo pipefail
psql --set ON_ERROR_STOP=1 --username postgres --set password="$DATABASE_PASSWORD" <<'SQL'
CREATE ROLE temu LOGIN PASSWORD :'password';
CREATE DATABASE temu_in OWNER temu;
REVOKE ALL ON DATABASE temu_in FROM PUBLIC;
SQL
