#!/usr/bin/env bash
# Build and (re)start HyperLocall, then check health; if the new release is not healthy within two
# minutes, put the previous release back automatically (MASTER_PROMPT 5.13 item 6 and 5.15).
#   ./deploy/deploy.sh
set -euo pipefail
cd "$(dirname "$0")"
COMPOSE=(docker compose -f compose.prod.yml --env-file .env)

if [ ! -f .env ]; then echo "Missing deploy/.env - copy .env.example and fill it in."; exit 1; fi
if grep -q "CHANGE_ME" .env; then echo "deploy/.env still contains CHANGE_ME. Replace every one first."; exit 1; fi
ADMIN_IPS="$(grep -E '^ADMIN_ALLOWED_IPS=' .env | cut -d= -f2- || true)"
if [ -z "$ADMIN_IPS" ] || echo "$ADMIN_IPS" | grep -qE '(^| )0\.0\.0\.0/0( |$)|(^| )::/0( |$)'; then
  echo "WARNING: ADMIN_ALLOWED_IPS lets the whole internet reach the admin login. Set it to your office/VPN."
fi

echo "==> Updating code"
git -C .. pull --ff-only || echo "(not a git checkout, or local changes - using the files as they are)"

# The release currently running becomes "previous" so it can be put back.
if docker image inspect hyperlocall/api:current >/dev/null 2>&1; then
  docker tag hyperlocall/api:current hyperlocall/api:previous
fi

echo "==> Building"
RELEASE=current "${COMPOSE[@]}" build --pull api sentinel

echo "==> Starting"
RELEASE=current "${COMPOSE[@]}" up -d --remove-orphans

healthy() {
  # Ask the API through the private network (Caddy's image has wget; the API image has no shell).
  "${COMPOSE[@]}" exec -T caddy wget -q -O /dev/null -T 3 http://api:8080/readyz
}

echo "==> Waiting for the API to become healthy"
for _ in $(seq 1 40); do
  if healthy; then
    echo "API is healthy."
    docker image prune -f >/dev/null
    "${COMPOSE[@]}" ps
    exit 0
  fi
  sleep 3
done

echo "!!! The new release is not healthy. Rolling back to the previous one."
if docker image inspect hyperlocall/api:previous >/dev/null 2>&1; then
  docker tag hyperlocall/api:previous hyperlocall/api:current
  RELEASE=current "${COMPOSE[@]}" up -d --no-build api
  for _ in $(seq 1 40); do
    if healthy; then echo "Previous release is back and healthy."; exit 1; fi
    sleep 3
  done
fi
echo "!!! Rollback did not become healthy either. Look at: docker compose -f deploy/compose.prod.yml logs api"
exit 2
