#!/usr/bin/env bash
# Cuts the launch area's map out of the free Protomaps OpenStreetMap build into one PMTiles file,
# and copies it with the label fonts to Cloudflare R2 (owner decision: self-hosted tiles on R2, read
# by the apps with HTTP range requests, so no tile server runs on the VPS). Run once, then monthly.
# Map data (c) OpenStreetMap contributors, ODbL: the apps show this credit (setting maps.attribution).
#
#   MAP_BBOX="73.70,18.40,74.05,18.70" ./deploy/maps/build_pmtiles.sh
#
#   MAP_BBOX          the area, "west,south,east,north" in degrees (for several cities give one box
#                     around all of them; the file grows with the area).
#   MAP_MAXZOOM       highest zoom kept (default 15; the apps over-zoom beyond it, street level is fine).
#   PMTILES_SOURCE    a full .pmtiles build to cut from (default: yesterday's daily build from
#                     build.protomaps.com). A local path works offline.
#   In deploy/.env:   MAPS_S3_BUCKET, MAPS_S3_ENDPOINT (R2's S3 address), AWS_ACCESS_KEY_ID,
#                     AWS_SECRET_ACCESS_KEY (an R2 token limited to that bucket), MAPS_PUBLIC_BASE
#                     (the bucket's public https address, e.g. https://tiles.example.in).
#
# Each run uploads a new dated file name: a phone that cached ranges of the old file never mixes them
# with the new one. At the end it prints the two addresses to paste into the console's Maps settings
# (maps.pmtiles_url and maps.glyphs_url). Old dated files can be deleted from R2 a week later.
# R2 CORS is needed only for the web admin console's map: allow GET and HEAD with the Range header
# from the console's address.
set -euo pipefail
# On Windows (Git Bash) MSYS rewrites arguments such as /data into Windows paths; docker must get
# them as written (other tools like curl still need the rewriting, so only docker is wrapped).
docker() { MSYS_NO_PATHCONV=1 command docker "$@"; }
cd "$(dirname "$0")"
set -a; [ -f ../.env ] && source ../.env; set +a

BOX="${MAP_BBOX:-}"
MAXZOOM="${MAP_MAXZOOM:-15}"
n='-?[0-9]{1,3}(\.[0-9]+)?'
if ! printf '%s' "$BOX" | grep -Eq "^$n,$n,$n,$n$"; then
  echo "MAP_BBOX must be one box like 73.70,18.40,74.05,18.70 (west,south,east,north)" >&2
  exit 1
fi
case "$MAXZOOM" in 1[0-5]|[0-9]) ;; *) echo "MAP_MAXZOOM must be 0-15" >&2; exit 1 ;; esac
for v in MAPS_S3_BUCKET MAPS_S3_ENDPOINT MAPS_PUBLIC_BASE AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY; do
  [ -n "${!v:-}" ] || { echo "$v is missing in deploy/.env" >&2; exit 1; }
done
case "$MAPS_PUBLIC_BASE" in https://*) ;; *) echo "MAPS_PUBLIC_BASE must start with https://" >&2; exit 1 ;; esac

STAMP="$(date -u +%Y%m%d)"
SOURCE="${PMTILES_SOURCE:-https://build.protomaps.com/$(date -u -d yesterday +%Y%m%d).pmtiles}"
DATA="$PWD/data"
OUT="city-$STAMP.pmtiles"
mkdir -p "$DATA/fonts"

echo "==> Cutting $BOX (zoom 0-$MAXZOOM) from $SOURCE"
# pmtiles extract reads only the needed parts of the source with range requests (no full download).
if [ -f "$SOURCE" ]; then
  docker run --rm -v "$DATA":/d -v "$(cd "$(dirname "$SOURCE")" && pwd)":/src:ro protomaps/go-pmtiles:v1.31.2 \
    extract "/src/$(basename "$SOURCE")" "/d/$OUT" --bbox="$BOX" --maxzoom="$MAXZOOM"
else
  docker run --rm -v "$DATA":/d protomaps/go-pmtiles:v1.31.2 extract "$SOURCE" "/d/$OUT" --bbox="$BOX" --maxzoom="$MAXZOOM"
fi
docker run --rm -v "$DATA":/d protomaps/go-pmtiles:v1.31.2 show "/d/$OUT" | head -20

echo "==> Label fonts (Noto Sans Regular glyph ranges, SIL Open Font Licence)"
FONT="Noto Sans Regular"
mkdir -p "$DATA/fonts/$FONT"
for start in $(seq 0 256 65280); do
  range="$start-$((start + 255))"
  file="$DATA/fonts/$FONT/$range.pbf"
  [ -s "$file" ] && continue
  # A range with no letters in this font does not exist upstream; that is fine.
  curl -fsSL "https://raw.githubusercontent.com/protomaps/basemaps-assets/main/fonts/Noto%20Sans%20Regular/$range.pbf" -o "$file" || rm -f "$file"
done

echo "==> Copying to s3://$MAPS_S3_BUCKET/maps/"
s3() { docker run --rm -e AWS_ACCESS_KEY_ID -e AWS_SECRET_ACCESS_KEY -v "$DATA":/d:ro amazon/aws-cli --endpoint-url "$MAPS_S3_ENDPOINT" s3 "$@"; }
s3 cp "/d/$OUT" "s3://$MAPS_S3_BUCKET/maps/$OUT" --content-type application/vnd.pmtiles --cache-control "public, max-age=31536000, immutable"
s3 sync "/d/fonts" "s3://$MAPS_S3_BUCKET/maps/fonts" --content-type application/x-protobuf --cache-control "public, max-age=2592000"

echo
echo "Done. In the console, Settings > Maps:"
echo "  maps.pmtiles_url = $MAPS_PUBLIC_BASE/maps/$OUT"
echo "  maps.glyphs_url  = $MAPS_PUBLIC_BASE/maps/fonts/{fontstack}/{range}.pbf"
