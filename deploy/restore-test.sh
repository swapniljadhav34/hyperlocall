#!/usr/bin/env bash
# Weekly restore test: restores the newest backup into a throw-away database (never the live one),
# checks it (migrations, tables, every ledger transaction balanced) and records the result for
# Sentinel's "restore_test" check. Needs the age PRIVATE key at deploy/secrets/backup.key (readable by
# root only); keep a second copy offline.
set -euo pipefail
cd "$(dirname "$0")"
set -a; source .env; set +a
COMPOSE=(docker compose -f compose.prod.yml --env-file .env)
report() { "${COMPOSE[@]}" exec -T api /app/admintool signal -name restore_test -ok="$1" -detail "$2" || true; }
trap 'report false "restore test failed at line $LINENO"; docker rm -f hl-restore-test >/dev/null 2>&1 || true' ERR

LATEST="$(ls -1t backups/db-*.dump.age | head -n1)"
echo "==> Restoring $LATEST into a throw-away database"
PASS="$(openssl rand -hex 16)"
docker run -d --name hl-restore-test --network hyperlocall_default -e POSTGRES_USER=restore -e POSTGRES_PASSWORD="$PASS" \
  -e POSTGRES_DB=restore_test --tmpfs /var/lib/postgresql/data postgis/postgis:16-3.4 >/dev/null
for _ in $(seq 1 60); do docker exec hl-restore-test pg_isready -U restore >/dev/null 2>&1 && break; sleep 2; done
docker run --rm -i -v "$PWD/secrets/backup.key":/key:ro alpine/age -d -i /key < "$LATEST" \
  | docker exec -i hl-restore-test pg_restore -U restore -d restore_test --no-owner --no-privileges

echo "==> Checking the restored copy"
"${COMPOSE[@]}" exec -T api /app/admintool restore-check -url "postgres://restore:$PASS@hl-restore-test:5432/restore_test?sslmode=disable"
docker rm -f hl-restore-test >/dev/null
report true "restored $(basename "$LATEST") and checked it"
echo "Restore test passed."
