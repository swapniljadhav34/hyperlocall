#!/usr/bin/env bash
# Prepares an OSRM road network for the launch cities (run once, and monthly to refresh the map).
# Map data (c) OpenStreetMap contributors, ODbL: the apps must show this attribution.
#
#   ./deploy/osrm/prepare.sh [region] [network]
#     region:  Geofabrik India region (default western-zone = Maharashtra, Goa, Gujarat)
#     network: bike    (default) motorbikes - profiles/bike.lua; served by the osrm container
#              car     three-wheelers and mini trucks - profiles/car.lua (set OSRM_MOTOR_NETWORK=car
#                      in deploy/.env to serve it instead of bike)
#              bicycle optional bicycle network, served by the osrm-bicycle container
#                      (docker compose --profile bicycle up -d)
#
#   CITY_BBOXES  crop the region to the launch cities before building, so the network needs a small
#                part of the memory and time. One box per city, "west,south,east,north" in degrees,
#                separated by ";". Example (Pune and Mumbai):
#                CITY_BBOXES="73.70,18.40,74.05,18.70;72.77,18.89,73.05,19.30" ./deploy/osrm/prepare.sh
#                Leave it empty to build the whole region.
#   OSM_FILE     use this .osm.pbf (or .osm) file instead of downloading the region (offline use).
set -euo pipefail
# On Windows (Git Bash) MSYS rewrites arguments such as /data into Windows paths; docker must get
# them as written (other tools like curl still need the rewriting, so only docker is wrapped).
docker() { MSYS_NO_PATHCONV=1 command docker "$@"; }
cd "$(dirname "$0")"
REGION="${1:-western-zone}"
NETWORK="${2:-bike}"
BOXES="${CITY_BBOXES:-}"
case "$NETWORK" in bike|car|bicycle) ;; *) echo "network must be bike, car or bicycle" >&2; exit 1 ;; esac
case "$REGION" in *[!a-z0-9-]*) echo "region must be a Geofabrik name like western-zone" >&2; exit 1 ;; esac
# Each box is four decimal numbers; anything else is refused before it reaches a command line.
box='-?[0-9]{1,3}(\.[0-9]+)?'
if [ -n "$BOXES" ] && ! printf '%s' "$BOXES" | grep -Eq "^$box,$box,$box,$box(;$box,$box,$box,$box)*$"; then
  echo "CITY_BBOXES must be boxes like 73.70,18.40,74.05,18.70 separated by ;" >&2
  exit 1
fi
IMAGE=ghcr.io/project-osrm/osrm-backend:v6.0.0
# osmium comes from Debian's own package (official image), only when cropping.
CROP_IMAGE=debian:bookworm-slim
DATA="$PWD/data/$NETWORK"
mkdir -p "$DATA"

if [ -n "${OSM_FILE:-}" ]; then
  echo "==> Using the map file $OSM_FILE"
  ext="pbf"; case "$OSM_FILE" in *.osm) ext="xml" ;; esac
  cp "$OSM_FILE" "$DATA/full.osm.$ext"
else
  ext="pbf"
  echo "==> Downloading the $REGION extract from Geofabrik"
  curl -fL --retry 3 -o "$DATA/full.osm.pbf" "https://download.geofabrik.de/asia/india/$REGION-latest.osm.pbf"
fi

if [ -n "$BOXES" ]; then
  echo "==> Cropping to the city boxes: $BOXES"
  docker run --rm -e BOXES="$BOXES" -e EXT="$ext" -v "$DATA:/data" "$CROP_IMAGE" sh -c '
    set -e
    apt-get update -qq >/dev/null && apt-get install -y -qq osmium-tool >/dev/null
    i=0
    for b in $(echo "$BOXES" | tr ";" " "); do
      osmium extract --overwrite -s smart -b "$b" -o "/data/city$i.osm.pbf" "/data/full.osm.$EXT"
      i=$((i+1))
    done
    osmium merge --overwrite -o /data/region.osm.pbf /data/city*.osm.pbf
    rm -f /data/city*.osm.pbf'
  input=region.osm.pbf
else
  input="full.osm.$ext"
  [ "$ext" = "xml" ] && mv "$DATA/full.osm.xml" "$DATA/region.osm" && input=region.osm
  [ "$ext" = "pbf" ] && mv "$DATA/full.osm.pbf" "$DATA/region.osm.pbf" && input=region.osm.pbf
fi
rm -f "$DATA"/full.osm.*

# Our profiles sit next to OSRM's own (in /opt) so they can load car.lua and its libraries.
case "$NETWORK" in
  bike|car) profile="/opt/hl_$NETWORK.lua"; mount=(-v "$PWD/profiles/$NETWORK.lua:$profile:ro") ;;
  bicycle)  profile="/opt/bicycle.lua"; mount=() ;;
esac
echo "==> Building the $NETWORK network (MLD)"
docker run --rm -v "$DATA:/data" ${mount[@]+"${mount[@]}"} "$IMAGE" osrm-extract -p "$profile" "/data/$input"
docker run --rm -v "$DATA:/data" "$IMAGE" osrm-partition /data/region.osrm
docker run --rm -v "$DATA:/data" "$IMAGE" osrm-customize /data/region.osrm
echo "Done. Restart OSRM: docker compose -f deploy/compose.prod.yml restart osrm   (or osrm-bicycle)"
