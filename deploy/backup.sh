#!/usr/bin/env bash
# Nightly backup (pattern from HyperMedia): PostgreSQL dump + uploaded media, ENCRYPTED with age, copied
# OFF this server (a backup on the same disk is not a backup), kept 14 days locally. The result is
# recorded for Sentinel's "backup" check, success or failure.
set -euo pipefail
cd "$(dirname "$0")"
set -a; source .env; set +a
COMPOSE=(docker compose -f compose.prod.yml --env-file .env)
STAMP="$(date +%Y%m%d-%H%M)"
mkdir -p backups
umask 077

report() { "${COMPOSE[@]}" exec -T api /app/admintool signal -name backup -ok="$1" -detail "$2" -value "${3:-0}" || true; }
trap 'report false "backup $STAMP failed at line $LINENO"' ERR

echo "==> Database dump (encrypted)"
"${COMPOSE[@]}" exec -T postgres pg_dump -U hyperlocall -d hyperlocall -Fc \
  | docker run --rm -i alpine/age -r "$BACKUP_AGE_RECIPIENT" > "backups/db-$STAMP.dump.age"

echo "==> Media files (encrypted)"
docker run --rm -v hyperlocall_media:/m:ro alpine tar czf - -C /m . \
  | docker run --rm -i alpine/age -r "$BACKUP_AGE_RECIPIENT" > "backups/media-$STAMP.tgz.age"

echo "==> Copying off-server to s3://$BACKUP_S3_BUCKET"
for f in "db-$STAMP.dump.age" "media-$STAMP.tgz.age"; do
  docker run --rm -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -v "$PWD/backups":/b:ro amazon/aws-cli \
    --endpoint-url "$BACKUP_S3_ENDPOINT" s3 cp "/b/$f" "s3://$BACKUP_S3_BUCKET/hyperlocall/$f"
done

find backups -name '*.age' -mtime +14 -delete
SIZE="$(stat -c %s "backups/db-$STAMP.dump.age")"
report true "backup $STAMP: database $((SIZE / 1048576)) MB, copied off-server" "$SIZE"
echo "Backup $STAMP complete."
