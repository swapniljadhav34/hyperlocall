#!/usr/bin/env bash
# Restore the LIVE database from an encrypted dump (emergencies only; practise with restore-test.sh):
#   ./deploy/restore.sh backups/db-20261202-0330.dump.age
set -euo pipefail
cd "$(dirname "$0")"
FILE="${1:?Usage: ./restore.sh <dump file .dump.age>}"
COMPOSE=(docker compose -f compose.prod.yml --env-file .env)
read -r -p "This REPLACES the live database with $FILE. Type RESTORE to continue: " answer
if [ "$answer" != "RESTORE" ]; then echo "Cancelled."; exit 1; fi
"${COMPOSE[@]}" stop api sentinel
docker run --rm -i -v "$PWD/secrets/backup.key":/key:ro alpine/age -d -i /key < "$FILE" \
  | "${COMPOSE[@]}" exec -T postgres pg_restore -U hyperlocall -d hyperlocall --clean --if-exists
"${COMPOSE[@]}" start api sentinel
echo "Restore complete."
