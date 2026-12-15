#!/bin/sh
# Downloads the Photon release and imports a JSON dump into the embedded
# OpenSearch database on first start, then serves the API.
#
# The /photon directory is a named volume, so the jar and photon_data survive
# container recreation. Delete that volume to force a clean re-import.
#
# A local dump can be mounted at PHOTON_LOCAL_DUMP. The local geo profile uses
# a small Nairobi fixture because Photon's hard-coded 30-second bulk timeout is
# too short for the full Kenya dump on a small Docker Desktop VM. If the local
# fixture is absent, the full dump is downloaded as a fallback.
set -eu

PHOTON_VERSION="${PHOTON_VERSION:-1.3.0}"
PHOTON_DUMP_URL="${PHOTON_DUMP_URL:-https://download1.graphhopper.com/public/africa/kenia/photon-dump-kenia-1.0-latest.jsonl.zst}"
PHOTON_LOCAL_DUMP="${PHOTON_LOCAL_DUMP:-/photon/dump/nairobi.jsonl.zst}"
PHOTON_JAVA_OPTS="${PHOTON_JAVA_OPTS:--Xmx1536m}"
PHOTON_IMPORT_OPTS="${PHOTON_IMPORT_OPTS:--j 2}"

JAR="/photon/photon-${PHOTON_VERSION}.jar"
DATA_DIR="/photon/photon_data"
JAR_URL="https://github.com/komoot/photon/releases/download/${PHOTON_VERSION}/photon-${PHOTON_VERSION}.jar"

if [ ! -f "$JAR" ]; then
  echo "Downloading Photon ${PHOTON_VERSION}..."
  curl -fL --retry 3 --retry-delay 2 -o "$JAR" "$JAR_URL"
fi

if [ ! -d "$DATA_DIR" ]; then
  if [ -f "$PHOTON_LOCAL_DUMP" ]; then
    DUMP="$PHOTON_LOCAL_DUMP"
    echo "Importing local Photon dump: $DUMP"
  else
    echo "Local Photon dump not found; downloading the full Kenya dump."
    echo "WARNING: the full dump may exceed Photon's 30-second bulk timeout."
    DUMP="$(mktemp /tmp/photon-dump.XXXXXX.jsonl.zst)"
    curl -fL --retry 3 --retry-delay 2 -o "$DUMP" "$PHOTON_DUMP_URL"
  fi

  case "$DUMP" in
    *.zst)
      # Photon reads the uncompressed JSONL stream from stdin.
      zstd -dc "$DUMP" | java $PHOTON_JAVA_OPTS -jar "$JAR" import $PHOTON_IMPORT_OPTS -import-file -
      ;;
    *)
      java $PHOTON_JAVA_OPTS -jar "$JAR" import $PHOTON_IMPORT_OPTS -import-file "$DUMP"
      ;;
  esac

  if [ "$DUMP" != "$PHOTON_LOCAL_DUMP" ]; then
    rm -f "$DUMP"
  fi
fi

echo "Starting Photon on 0.0.0.0:2322"
exec java $PHOTON_JAVA_OPTS -jar "$JAR" serve -listen-ip 0.0.0.0 -listen-port 2322
