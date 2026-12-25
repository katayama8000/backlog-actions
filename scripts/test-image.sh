#!/usr/bin/env bash
set -euo pipefail
image=${1:?image required}
docker run --rm --entrypoint act "$image" --version
id=$(docker run -d "$image" dashboard)
trap 'docker rm -f "$id" >/dev/null' EXIT
for attempt in {1..10}; do
  if docker exec "$id" backlog-actions healthcheck dashboard; then
    exit 0
  fi
  sleep 1
done
docker logs "$id"
exit 1
