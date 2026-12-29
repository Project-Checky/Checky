#!/bin/bash
# Build the image on this machine and deploy it to the server, without GitHub Actions (docs/adr/0316).
#
#   deploy/local-deploy.sh build            build the image of the commit that is checked out
#   deploy/local-deploy.sh deploy [host]    build it, copy it to the server, and start it there
#
# The image goes to the server over SSH (docker save | docker load), not through the registry, so no
# registry token is needed. compose.yaml and nginx.conf of the same commit go along, so the limits and the
# proxy are those of the code; a deploy through CI changes only the image. Needs SSH with sudo on the host.
set -euo pipefail

readonly REPO=ghcr.io/project-checky/checky
readonly DIR=/opt/checky
readonly KEEP=3 # images of Checky the server keeps, the new one included

cd "$(git rev-parse --show-toplevel)"

say() { printf '\n== %s\n' "$*"; }

commit() {
  if [[ -n "$(git status --porcelain --untracked-files=no)" ]]; then
    echo "the working tree has changes that are not committed: an image must be one commit" >&2
    exit 1
  fi
  git rev-parse HEAD
}

build() {
  local sha
  sha="$(commit)"
  say "building $REPO:$sha for linux/amd64"
  docker buildx build --platform linux/amd64 -f deploy/Dockerfile -t "$REPO:$sha" --load .
}

deploy() {
  local host="${1:-patsvm}" sha image
  sha="$(commit)"
  image="$REPO:$sha"
  if ! git merge-base --is-ancestor HEAD origin/main 2>/dev/null; then
    echo "note: $sha is not on origin/main" >&2
  fi
  build

  say "copying the image to $host (about 370 MB)"
  docker save "$image" | gzip -1 | ssh "$host" 'gunzip | sudo docker load'
  scp -q deploy/compose.yaml "$host:/tmp/checky-compose.yaml"
  scp -q deploy/nginx.conf "$host:/tmp/checky-nginx.conf"

  say "starting $image on $host"
  # shellcheck disable=SC2087  # the variables are filled in here, on purpose
  ssh "$host" bash -s <<EOF
set -euo pipefail
cd $DIR
stamp=\$(date -u +%Y%m%dT%H%M%S)
# a round that runs is not cut: the watcher and a command of the page stop after it (stop_grace_period)
if sudo test -f data/results/artemis.status.json && sudo grep -q '"state": "running"' data/results/artemis.status.json; then
  echo "note: a round runs on the server; the watcher gets 60 seconds to stop it cleanly"
fi
nginx_changed=0
sudo cmp -s /tmp/checky-nginx.conf nginx.conf || nginx_changed=1
for f in compose.yaml nginx.conf; do sudo cp -p \$f \$f.bak-\$stamp; done
sudo install -o root -g root -m 0644 /tmp/checky-compose.yaml compose.yaml
sudo install -o root -g root -m 0644 /tmp/checky-nginx.conf nginx.conf
rm -f /tmp/checky-compose.yaml /tmp/checky-nginx.conf
printf 'CHECKY_IMAGE=%s\n' "$image" | sudo tee image.env.new >/dev/null
sudo mv image.env.new image.env
sudo docker compose --env-file image.env config --quiet
sudo docker compose --env-file image.env up -d --remove-orphans --wait --wait-timeout 180
# a single file mounted into a container keeps its old version: nginx must be made again to read a new one
if [ "\$nginx_changed" = 1 ]; then
  sudo docker compose --env-file image.env up -d --force-recreate --no-deps --wait nginx
fi
# ready means: the login page answers through nginx, and a request without a login is refused
for _ in \$(seq 1 30); do
  if curl -fsS -o /dev/null http://127.0.0.1:8090/login; then
    gate=\$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8090/)
    if [ "\$gate" != 401 ]; then
      echo "the dashboard answers \$gate without a login: check CHECKY_AUTH in app.env" >&2
      exit 1
    fi
    echo "deployed $image, the earlier files are kept as *.bak-\$stamp"
    # the disk is shared with other services: keep only the newest images of Checky
    sudo docker image ls $REPO --format '{{.CreatedAt}}|{{.Repository}}:{{.Tag}}' | sort -r | tail -n +$((KEEP + 1)) | cut -d'|' -f2 \
      | xargs -r sudo docker image rm >/dev/null 2>&1 || true
    exit 0
  fi
  sleep 2
done
echo "the dashboard did not answer within a minute after the deploy of $image" >&2
sudo docker compose --env-file image.env ps >&2
exit 1
EOF
}

case "${1:-}" in
  build) build ;;
  deploy) deploy "${2:-patsvm}" ;;
  *)
    echo "usage: $0 build | deploy [host]" >&2
    exit 2
    ;;
esac
