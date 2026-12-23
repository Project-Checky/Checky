# What the commands do

Transcripts of every command: arguments, exit code, output, and what changed on disk. They come from the first version
of Checky, which was written in Python; `testdata/README.md` says how to record one again. One file per
command, `checky.json` holds the program itself. One line of `cases` is one case. Models were off or fake, nothing was
fetched from the network.

## A case

| Field | Meaning |
| --- | --- |
| `name` | unique, starts with the command |
| `base` | the folder it starts from, see below |
| `repos` | repo files to add or replace: `from` an example, minus the keys of `drop`, plus those of `set`, with this `name` |
| `env` | variables for every command of the case |
| `gh` | true: a `gh` stands first in PATH that is logged in and answers every request with `404 Not Found` |
| `steps` | commands, and changes to the folder between them |

A step with `args` is a command, and `want` is what it did. More fields of such a step:

- `env`: variables for this command only.
- `hold`: lock files (flock) that another process holds while it runs: `exclusive` or `shared`.
- `when`: wait until this text is in `stderr` or `stdout`, or until the status file of a repo has these fields. Then
  `signal` is sent, or without one the locks are let go. Locks without `when` are held until the command ends.

Other steps: `write` (path -> text), `remove`, `rename` (from, to), `git` (run in `repos/`), `sql` (run on the
file `board`), `cache` (replaces `cache/` with this folder of `testdata/`).

Placeholders in arguments, variables and texts: `{work}` is the folder of the case, `{today}` the UTC day of the clock,
`{backup:shop:2}` the second name in `data/backup/shop`, sorted.

## The folder of a case

    config/          testdata/config, but repos/ holds only the example (testdata/<name>/config.yaml)
    repos/<name>     git clone -b main testdata/<name>/repo.bundle
    cache/           testdata/<name>/cache
    data/ results/   empty

| `base` | Example | |
| --- | --- | --- |
| `shop`, `bazaar` | the one of that name | no board |
| `local` | shop | no board, and no `github` in the repo file, so nothing is fetched from there |
| `<base>+board` | | after `checky run <example> --llm fake`, by the program under test |

Environment: `CHECKY_ROOT`, `CHECKY_CONFIG`, `CHECKY_DATA`, `CHECKY_RESULTS_DIR`, `CHECKY_REPOS` and
`CHECKY_FIXTURE_CACHE` name the folder and its parts, `CHECKY_ENV_FILE` a file that does not exist, `CHECKY_LLM_CACHE=off`,
`TZ=UTC`. No key, no user configuration of Git, no `gh` in PATH, and a dead proxy.

## A result

| Field of `want` | Meaning |
| --- | --- |
| `now` | the clock of the first recording, not in a step that was recorded again: one minute more per step. The base round had 2026-12-01T00:00:00Z |
| `exit` | exit code. 143 after SIGTERM, 130 after SIGINT |
| `stdout` | the lines. An item that is no text is JSON, as a value: one line, or the whole output |
| `stderr` | the lines, or `usage` and `error` of a usage error, or `exception` of an uncaught error |
| `help` | in place of `stdout`: the names in the help text. Its wording is free |
| `files` | new or changed files with a digest, empty for boards and locks. `x.att/` stands for the names in that folder |
| `removed` | files that are gone |
| `content` | the status file (its last 3 events as text), `index.json`, and the new lines of the review log |
| `boards` | per board the new or changed runs (only counts when there are more than 30) and the new notes per kind |
| `clones` | branches of a clone, when one moved |
| `log` | new lines of the log file, without those of the runner below WARNING |
| `ids` | the real ids behind `<note 1>` ..., with the clock `now` |

Masked: `<work>`, `<now>` (a time of a step), `<base>` (a time of the base round), `<today>`, `<seconds>`, `<run>`, `<code>`
(`export_code`), `<key>` (`input_key`), `<pid>`, `<backup 1>` and `<note 1>` in the order they appear. Only a note that no
golden round of `testdata/<name>/golden` has is masked: the ids of questions, answers and verdicts hold a time.

A digest is the first 12 digits of the SHA-256 of the masked file. JSON counts as a value: sorted keys, indent 1, no ASCII
escapes, 3.0 as 3, a masked note as `<note>`, and a list that names a masked note is sorted. The error text of a failed run
or round reads `<error>` in the digest of a manifest and a status file.

## What to compare, and how strictly

- Exit codes, JSON values and lines of `stdout`: equal. JSON has a blank behind each colon, `deploy/smoke.sh` and
  `deploy/local-deploy.sh` search for `"error": null` and `"state": "running"`.
- `error` that starts with `Invalid value:` or `Invalid value for --option:` comes from the command: the text after it is part
  of stderr. `Invalid value for '--option'`, `Missing`, `No such`, `Got unexpected` and `Option` are words of the option
  parser: only exit code 2 and an empty stdout count.
- `exception`: exit code 1 and some text on stderr.
- Behind `(` in the line of a failed run and of `its last attempt failed`, and behind `round failed:`, `the clone of ... stays as it is:` and `goes on with what is there:` stands an error text
  in the words of the first version, also in `error` of a failed status file.
- The log file is for people. It is here to show what is logged.

A step that was recorded again has neither `log` nor `ids`, and the lines of `stderr` also for a usage error.
