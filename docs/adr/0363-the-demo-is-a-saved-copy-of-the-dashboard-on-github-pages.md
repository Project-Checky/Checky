# 0363. The demo is a saved copy of the dashboard on GitHub Pages

## Status
Accepted

## Date
2026-12-29

## Context
checky.rocks will be switched off. People should still be able to try the dashboard, but a server and model calls cost money.
GitHub Pages is free for public repositories, but it only serves files, and most of our pages are rendered on the server
from the query in the address.

## Decision
- CI starts the dashboard without a model, opens every page and saves the result (`demo/`). A small script in the browser
  answers the requests of Next.js from the saved files.
- The files are published by GitHub Actions on every push to `main`. The built site has about 420 MB, so it does not go into a
  branch.
- The demo shows Artemis, because its analysis has the most data.
- `NEXT_PUBLIC_DEMO` makes the dashboard read-only. Questions show their saved answers.
- E-mail addresses, unsaved questions and the names in "knowledge island" findings are removed first. Commit authors stay,
  because GitHub shows them too.

## Consequences
- The script depends on internals of Next.js, so an update can break it. CI clicks through the demo in every pull request.
- Not every combination of filters is saved. If one is missing, the page drops the filter and says so.
- The data is as old as `results/`. A new analysis shows after it is committed.
- Building the demo takes about 7 minutes in CI.

## Alternatives rejected
- A static export of Next.js: it builds, but filters, roles and periods change the address and not the page. Artemis alone has
  6 GB.
- A page with screenshots: simple, but nobody can try anything, and it gets old.
- A branch for the built site: the repository would grow with every push.
