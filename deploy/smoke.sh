#!/bin/bash
# Proves that deploy/compose.local.yaml works: builds the image, starts the dashboard and `checky watch` on the
# example repository of the tests, and checks that a new commit reaches the dashboard. CI runs it.
# From the repository root: deploy/smoke.sh. With CHECKY_SMOKE_BUILD=no it runs the image checky-local that
# is already there: CI builds it once and pushes that image.
set -euo pipefail

data="$(mktemp -d)"
export CHECKY_DATA="$data" CHECKY_WATCH=/data/shop.yaml CHECKY_LLM_MODE=fake CHECKY_INTERVAL=2 CHECKY_PORT=3917
compose=(docker compose -f deploy/compose.local.yaml)
trap '"${compose[@]}" logs --tail 40 watch || true; "${compose[@]}" down --volumes >/dev/null 2>&1 || true; rm -rf "$data" 2>/dev/null || true' EXIT

mkdir -p "$data/repos"
cp -R testdata/shop/cache "$data/repos/github-cache"
git clone -q -b main testdata/shop/repo.bundle "$data/repos/shop"
git -C "$data/repos/shop" remote remove origin  # the bundle is not in the container, so a fetch would fail
# shellcheck disable=SC2016  # these are the placeholders of the file, not variables of this script
sed 's#${CHECKY_REPOS}#/data/repos#; s#${CHECKY_FIXTURE_CACHE}#/data/repos/github-cache#; /^github:/d' testdata/shop/config.yaml > "$data/shop.yaml"
chmod -R a+rwX "$data"  # the container runs as another user

stamp() { curl -fsS "http://127.0.0.1:$CHECKY_PORT/api/shop/stamp" | sed 's/.*"generated_at":"\{0,1\}\([^"}]*\).*/\1/'; }
wait_for() {  # wait_for <seconds> <what> <command...>
  local left="$1" what="$2"; shift 2
  until "$@"; do
    left=$((left - 2)); [ "$left" -gt 0 ] || { echo "FAILED: $what"; exit 1; }
    sleep 2
  done
  echo "ok: $what"
}

build=(--build); [ "${CHECKY_SMOKE_BUILD:-yes}" = no ] && build=()
"${compose[@]}" up ${build[@]+"${build[@]}"} --detach --wait app
"${compose[@]}" up --detach watch
wait_for 120 "the watcher wrote the export" test -f "$data/results/shop/manifest.json"
wait_for 60 "the dashboard serves the repository" curl -fsS -o /dev/null "http://127.0.0.1:$CHECKY_PORT/shop"
first="$(stamp)"
[ -n "$first" ] && [ "$first" != null ] || { echo "FAILED: no stamp"; exit 1; }

file="$(find "$data/repos/shop" -name OrderService.java | head -1)"
echo "// one more line" >> "$file"
git -C "$data/repos/shop" -c user.name=smoke -c user.email=smoke@example.org commit -qam "Touch the order service"
changed() { [ "$(stamp)" != "$first" ]; }
wait_for 120 "a new commit gave a new export" changed

# A verdict in the running stack: the command of the image records it and makes the export show it.
decision() {  # decision <field>: the id or the origin of the first current derived or confirmed decision of the export
  node - "$data/results/shop/notes/adr.json" "$1" <<'JS'
// a replaced note stays in the export while another note still points to it: only current ones count
const [file, field] = process.argv.slice(2);
const { notes } = JSON.parse(require("node:fs").readFileSync(file, "utf8"));
const found = notes.filter((n) => n.current && n.payload.origin !== "documented").map((n) => n.payload);
found.sort((a, b) => (a.adr_id < b.adr_id ? -1 : 1));
console.log(found[0]?.[field] ?? "");
JS
}
draft="$(decision adr_id)"
[ -n "$draft" ] || { echo "FAILED: the export holds no derived decision to review"; exit 1; }
"${compose[@]}" exec -T app checky review /data/shop.yaml "$draft" --verdict=confirmed --reviewer=smoke --json \
  | tail -1 | grep -q '"error": null' || { echo "FAILED: checky review reported an error"; exit 1; }
confirmed() { [ "$(decision origin)" = confirmed ]; }
wait_for 60 "a verdict made the decision $draft confirmed in the export" confirmed
