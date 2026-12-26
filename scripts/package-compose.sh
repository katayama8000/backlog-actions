#!/usr/bin/env bash
# Run from the repository root. Only ship the listed templates, never local .env files.
set -euo pipefail
image=${1:?expected a GHCR image pinned by digest}
if [[ ! $image =~ ^ghcr\.io/[a-z0-9._-]+/[a-z0-9._-]+@sha256:[a-f0-9]{64}$ ]]; then
  echo "Expected ghcr.io/owner/repo@sha256:<digest>" >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root="$work/backlog-actions-compose"
dir=deploy/compose
mkdir -p "$root/$dir" "$root/docs"
cp Makefile LICENSE "$root/"
printf '%s\n' "$image" > "$root/RELEASE_IMAGE"
# The installation guide moves from deploy/compose to the bundle root.
sed 's|](README.md)|](deploy/compose/README.md)|g' "$dir/INSTALL.md" > "$root/README.md"
cp docs/WORKER.md "$root/docs/"
# Keep source references usable outside a Git checkout.
source_url="https://github.com/${GITHUB_REPOSITORY:-${image#ghcr.io/}}"
source_url="${source_url%@sha256:*}/blob/${GITHUB_SHA:-$(git rev-parse HEAD)}"
sed -E "s@\]\(\.\./@]($source_url/@g; s@\]\(([A-Z]+\.md)@]($source_url/docs/\1@g" \
  docs/PRODUCTION.md > "$root/docs/PRODUCTION.md"
mkdir "$root/$dir/packages"
cp "$dir/packages"/{Dockerfile,compose.yaml,proxy.go} "$root/$dir/packages/"
cp "$dir"/{README.md,server.env.example,worker.env.example} "$root/$dir/"
for role in server worker; do
  sed -e '/^    build: /d' -e "s|^    image: .*|    image: $image|" \
    "$dir/$role.yaml" > "$root/$dir/$role.yaml"
  config=$(DOCKER_GID=0 docker compose --env-file "$root/$dir/$role.env.example" \
    -f "$root/$dir/$role.yaml" config --format json)
  jq -e --arg image "$image" 'all(.services[]; .image == $image and (has("build") | not))' \
    <<<"$config" >/dev/null
done
tar -czf backlog-actions-compose.tar.gz -C "$work" backlog-actions-compose
