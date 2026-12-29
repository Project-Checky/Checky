# Public deployment

https://checky.rocks runs the dashboard for the presentation ([ADR 0227](../docs/adr/0227-the-public-dashboard-runs-in-docker-behind-cloudflare.md),
[ADR 0228](../docs/adr/0228-a-password-per-role-and-a-24-hour-session-token.md)).

- Nothing is served before a login. There are three passwords: `read` sees every page, `ask` may also ask,
  `admin` may also save a question and sees every question. A login lasts 24 hours; "Log out" in the top bar of every page ends it.
- Each login sees its own typed questions and the saved ones. Asking is limited to one question per login every
  15 seconds and 12 per minute for all logins together; the model budget stops at 360 of 400 USD (`compose.yaml`).
- A merge to `main` does not deploy. Only a manual run of CI on `main` does: Actions, CI, "Run workflow" on `main`,
  or `gh workflow run ci.yml --ref main` ([ADR 0304](../docs/adr/0304-a-deploy-is-a-manual-run-of-ci-on-main.md)).
  In that run ([ADR 0271](../docs/adr/0271-ci-builds-the-image-once-and-deploys-it.md)) `.github/workflows/ci.yml` builds `deploy/Dockerfile` once, tests it, pushes it to
  `ghcr.io/project-checky/checky` and starts it on the server through the restricted user `checky-deploy`.
  The deploy fails when `/` answers without a login, so a wrong `CHECKY_AUTH` in `app.env` turns the job red.
- Without GitHub Actions, deploy from your own machine: `just deploy` builds the image of the commit that is checked
  out (linux/amd64), copies it to the server `patsvm` over SSH and starts it there, together with `compose.yaml` and
  `nginx.conf` of the same commit; the earlier files are kept as `*.bak-<time>`. It needs SSH with sudo on the host and
  a clean working tree. `just ship` runs the checks first, `just logs` shows the last lines of the containers
  ([ADR 0323](../docs/adr/0323-a-deploy-can-run-from-a-machine-of-the-team.md)). A deploy through CI changes only the
  image: after a change to `deploy/compose.yaml` or `deploy/nginx.conf`, use `just deploy`.
- On the server, `/opt/checky` holds `compose.yaml` and `nginx.conf` from `deploy/`, the root-only `app.env`
  (keys, `CHECKY_JWT_SECRET`, `CHECKY_PASSWORD_HASHES` from `dashboard/scripts/hash-password.mjs`) and `data/`
  (boards, export, usage log). Copy boards with `sqlite3 <board> ".backup <file>"`, not while a run writes.
- The container `watch` runs `checky watch artemis --fetch-interval 120` from the same image
  ([ADR 0243](../docs/adr/0243-the-watcher-is-a-container-of-the-same-image.md)): a new commit on the default branch
  of Artemis shows on the dashboard a few minutes later. It clones Artemis into `data/repos/artemis` on its
  first start; `data/repos` must be writable for uid 10001. Its model calls have a usage log of their own (`data/watch-usage.jsonl`) with 400 USD in all and
  400 USD per day, shared with the rounds an admin starts on the page "Runs and cost" and apart from the budget of
  the questions typed in the dashboard. A `GITHUB_TOKEN` in `app.env` lets it read pull
  requests and issues; without one the GitHub cache stays as it is. To watch another
  repository or fetch at another interval, change the defaults in the `command` line of `watch` in the
  `compose.yaml` on the server, not `image.env`: the deploy script writes that file again on every deploy. The new
  `compose.yaml` must be copied to the server by hand once.

To try the login locally: `CHECKY_AUTH=on CHECKY_COOKIE_SECURE=off CHECKY_JWT_SECRET=<32+ characters>
CHECKY_PASSWORD_HASHES=read:<hash>,ask:<hash>,admin:<hash> pnpm start` in `dashboard/`.
