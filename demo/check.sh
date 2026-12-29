#!/usr/bin/env bash
# Clicks through a finished demo in a real browser. Needs playwright-cli (npm install -g @playwright/cli).
# usage: demo/check.sh <address of the demo> [browser]
set -euo pipefail
site=${1:?usage: demo/check.sh <address> [browser]}
session="demo-$$"
pw() { playwright-cli "-s=$session" "$@"; }
trap 'pw close > /dev/null 2>&1 || true' EXIT

# expect <what> <expression>: waits until the expression is true in the page
expect() {
  for _ in $(seq 40); do
    if pw eval "() => Boolean($2)" 2>/dev/null | grep -qx true; then echo "ok   $1"; return; fi
    sleep 0.5
  done
  echo "FAIL $1"
  pw eval '() => location.href + " | " + document.body.innerText.slice(0, 300)' || true
  exit 1
}
click() { pw eval "() => { $1.click(); }" > /dev/null; }
open() { pw goto "$site$1" > /dev/null; }
heading='document.querySelector("h1")?.innerText'
link() { echo "[...document.querySelectorAll('main a')].find((a) => a instanceof HTMLAnchorElement && $1.test(a.href))"; }

pw open "$site/artemis" --browser="${2:-chromium}" > /dev/null
expect "the briefing loads" "$heading && document.body.innerText.includes('read-only demo')"
expect "nobody can start a run or review" "![...document.querySelectorAll('button')].some((b) => /^(run now|rebuild|dismiss|confirm|reject)/i.test(b.innerText))"
for view in insights findings map drift adrs bonus runs; do
  open "/artemis/$view"
  expect "$view loads" "$heading && !location.pathname.includes('missing') && window.next?.router"
done

open "/artemis/drift?pair=2025-04..2026-07"
expect "a link with a period shows that period" "location.search.includes('2025-04..2026-07') && $heading.startsWith('Changes between')"
open "/artemis?persona=engineer&since=t0"
expect "a link with a role and a date keeps both" "location.search.includes('persona=engineer') && location.search.includes('since=t0')"
open "/artemis/findings?detector=hub&band=medium"
expect "two filters work together" "location.search.includes('detector=hub') && location.search.includes('band=medium') && document.body.innerText.includes('match the filters')"
open "/artemis/findings?score=0.12..0.33"
expect "a filter the demo does not have leaves the address" "!location.search.includes('score') && document.body.innerText.includes('not part of the demo')"

open "/artemis/findings"
expect "the findings are listed" "$(link '/\/findings\/n_/')"
click "$(link '/\/findings\/n_/')"
expect "a click opens the finding" "/\/findings\/n_/.test(location.pathname) && $heading"
expect "the finding links to its note" "$(link '/\/notes\/n_/')"
click "$(link '/\/notes\/n_/')"
expect "a click opens the note" "/\/notes\/n_/.test(location.pathname) && $heading"
pw reload > /dev/null
expect "the note survives a reload" "/\/notes\/n_/.test(location.pathname) && window.next?.router && $heading"

saved="[...document.querySelectorAll('[role=dialog] button')].find((b) => b.innerText.includes('depend on each other in a cycle'))"
open "/artemis?desk=history"
expect "the saved questions are listed" "$saved"
click "$saved"
expect "a saved answer opens" "[...document.querySelectorAll('[role=dialog] h2, [role=dialog] h1')].some((h) => h.innerText.includes('Module cycles')) && document.querySelector('[role=dialog] main svg, [role=dialog] svg circle')"

open "/artemis/no-such-page"
expect "an unknown page says so" "$heading === 'Not part of the demo'"
