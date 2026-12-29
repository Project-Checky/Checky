#!/usr/bin/env bash
# Builds the demo for GitHub Pages: cleans the results, builds the dashboard, starts it and saves its pages. Calls no model.
# usage: demo/build.sh <output folder>   writes <output folder>/site and <output folder>/results
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p "${1:?usage: demo/build.sh <output folder>}"
out=$(cd "$1" && pwd)

export NEXT_PUBLIC_BASE_PATH=${NEXT_PUBLIC_BASE_PATH-/Checky}
export NEXT_PUBLIC_DEMO=1 NEXT_TELEMETRY_DISABLED=1 CHECKY_LLM_MODE=off CHECKY_AUTH=off
export CHECKY_RESULTS_DIR="$out/results"
read -ra repos <<< "${DEMO_REPOS:-artemis}"

rm -rf "$out/results"
node "$root/demo/clean.mjs" "$root/results" "$out/results" "${repos[@]}"
cd "$root/dashboard"
pnpm build

pids=()
trap 'kill "${pids[@]}" 2>/dev/null || true' EXIT
servers=()
for ((i = 0; i < ${DEMO_SERVERS:-3}; i++)); do
  port=$((${DEMO_PORT:-4741} + i))
  ./node_modules/.bin/next start -H 127.0.0.1 -p "$port" > "$out/server-$port.log" 2>&1 &
  pids+=($!)
  servers+=("http://127.0.0.1:$port")
done
for server in "${servers[@]}"; do
  curl -sf -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused "$server$NEXT_PUBLIC_BASE_PATH"
done
# A port that was taken answers too, but with another build.
for pid in "${pids[@]}"; do kill -0 "$pid"; done

node "$root/demo/record.mjs" "$(IFS=,; echo "${servers[*]}")" "$out/site"
