#!/bin/bash
# The one command the deploy key may run (docs/adr/0227). Installed as /usr/local/sbin/checky-deploy,
# owned by root. The user checky-deploy calls it through sudo from the forced command of its SSH key:
#   restrict,command="sudo -n /usr/local/sbin/checky-deploy" ssh-ed25519 ...
# The command line is "deploy <40-hex commit> <GitHub user>". The registry token comes on stdin and
# is used for this pull only; no credential stays on the server.
set -euo pipefail

readonly DIR=/opt/checky
readonly REPO=ghcr.io/project-checky/checky

if [[ ! "${SSH_ORIGINAL_COMMAND:-}" =~ ^deploy\ ([0-9a-f]{40})\ ([A-Za-z0-9][A-Za-z0-9-]{0,38})$ ]]; then
  echo "usage: deploy <40-hex commit> <github user>" >&2
  exit 2
fi
sha="${BASH_REMATCH[1]}"
user="${BASH_REMATCH[2]}"
image="$REPO:$sha"

token="$(head -c 4096)"
DOCKER_CONFIG="$(mktemp -d)"
export DOCKER_CONFIG
trap 'rm -rf "$DOCKER_CONFIG"' EXIT
printf '%s' "$token" | docker login ghcr.io -u "$user" --password-stdin >/dev/null
docker pull --quiet "$image"
docker logout ghcr.io >/dev/null

cd "$DIR"
printf 'CHECKY_IMAGE=%s\n' "$image" > image.env.new
mv image.env.new image.env
docker compose --env-file image.env up -d --remove-orphans --wait --wait-timeout 120
# Ready means: the login page answers through nginx, as a visitor reaches it.
for _ in $(seq 1 30); do
  if curl -fsS -o /dev/null http://127.0.0.1:8090/login; then
    # The login gate must be on: a request without a session cookie is refused (docs/adr/0296).
    gate="$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8090/)"
    if [[ "$gate" != "401" ]]; then
      echo "the dashboard answers $gate without a login after the deploy of $image: check CHECKY_AUTH in app.env" >&2
      exit 1
    fi
    echo "deployed $image"
    exit 0
  fi
  sleep 2
done
echo "the login page does not answer through nginx after the deploy of $image" >&2
exit 1
