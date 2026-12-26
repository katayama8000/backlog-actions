#!/bin/sh
# Run on the worker's Docker host, outside CI jobs.
set -eu
lock=${1:?usage: prepare.sh path/to/package-lock.json}
test -f "$lock"
ctx=$(mktemp -d)
trap 'rm -rf "$ctx"' EXIT
cp "$(dirname "$0")/prefetch.mjs" "$ctx/"
cat "$lock" > "$ctx/package-lock.json"
if command -v sha256sum >/dev/null; then
  sum=$(sha256sum "$ctx/package-lock.json")
else
  sum=$(shasum -a 256 "$ctx/package-lock.json")
fi
digest=${sum%% *}
docker build -t "offline.invalid/backlog-actions-npm:$digest" -f - "$ctx" <<'DOCKER'
# syntax=docker/dockerfile:1
FROM node:26.15.1-trixie-slim
ENV npm_config_cache=/opt/npm-cache npm_config_offline=true npm_config_audit=false
RUN --mount=type=bind,target=/seed node /seed/prefetch.mjs
DOCKER
printf 'JOB_NPM_CACHE_ID=%s\n' "$digest"
