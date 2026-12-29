# 0355. The core is one Go program with the thinkers compiled in

## Status
Accepted. Supersedes 0018. Supersedes in part 0007 and 0031. Refines 0316. Superseded in part by 0359.

## Date
2026-12-23

## Context

The core of Checky was written in Python during the hackathon (0018). It needed Python, `uv`, its packages and the
compiled parsers of tree-sitter on every machine and in the image. Parsing ran in worker processes, because one Python
process uses one processor. Payloads were dictionaries, so a wrong field showed when a thinker ran.

The product owner decided to move the core to Go, with the same behaviour, and to delete the Python version in the same
change. Two versions side by side would drift apart.

## Decision

- The core is one Go program, `cmd/checky`, built with Go 1.27. The dashboard stays as it is and starts this program.
- No cgo: `CGO_ENABLED=0` always. SQLite is `modernc.org/sqlite`, the parsers are `github.com/odvcencio/gotreesitter`,
  both pure Go. `internal/syntax` is the only package that imports the parser library, so another one changes one package.
- Thinkers are compiled in. Each topic is a package under `internal/thinkers/`. Its `Thinkers()` lists its thinkers, and
  `internal/catalog` lists the topics. No registration at start, no reflection, no plugins. To add a thinker: write the
  type, add it to that list, write a test (`docs/thinkers.md`).
- The manifest is a struct. A payload is a struct per kind in `internal/kind`.
- The code hash of a thinker (0316) covers the Go files of its topic and of the shared packages it uses. A change in one
  thinker therefore runs all thinkers of its topic again. Kept answers and input keys still save the paid calls.
- Parsing runs in goroutines of the same process, with a fixed number of parsers.
- Boards start anew. Go writes canonical JSON in its own form, so the content hashes behind the ids differ. The board
  has schema version 5, and a board of another version is refused. Nothing converts it. `checky rebuild` sets it aside and
  computes everything again. Kept model answers start anew too, so the first live round asks every model again. A board of
  the Python version cannot be restored any more.
- What stays: commands, options, exit codes, the JSON on stdout, the export, the repo files, the `CHECKY_`
  variables, the GitHub cache, the review log, the usage log, the texts of notes, the prompts and the schemas.

The layout in short:

| Path | Content |
|---|---|
| `cmd/checky`, `internal/cli` | the program and its commands |
| `internal/note`, `kind`, `canon` | the note, the payload structs, canonical JSON and ids |
| `internal/board`, `gate`, `runner`, `round` | storage, write gate, run loop, a round with its sources |
| `internal/thinker`, `thinkers`, `catalog` | the contract, the thinkers by topic with `shared` libraries, the list |
| `internal/llm`, `syntax`, `gitrepo`, `github` | the ways to the outside: models, parsers, Git, GitHub |
| `internal/view`, `retrieve`, `export`, `evidence` | views, search, export, the checks of model texts |

### Known differences to the Python version

Error texts are worded differently. Apart from that:

- JSON: A whole number has no `.0` in prompts and exports. Texts still say `3.0`.
- Parser: The TypeScript grammar is newer: `f<typeof import("x")>()` is no syntax error any more. The PHP grammar
  refuses constants named `true`, `false` or `VOID`. In files that are cut off in the middle, the last function can differ. A
  file the parser fails on counts as failed and costs only itself.
- Time: A time without a zone is UTC. Python took the zone of the machine in a few places.
- Configuration: A repo file is read as a whole and refused with one error, not later in a thinker. An empty folder
  variable counts as not set. Without `CHECKY_ROOT` the root is the checkout around the working folder.
- Input files: A cache row with a wrong type is refused alone. Payloads from files are not converted: the text "5" is no
  number.
- Board: Everything a finished run writes is one transaction. A failed `git log` or `git diff` is an error, not an empty
  history.
- Stops and limits: A stop and the time limit reach a thinker through its context, not in the middle of a statement. An
  open model request gets 30 seconds to finish. A time limit covers the whole request. Wrong budgets and parallel settings
  end a command at its start.
- Models: `ANTHROPIC_CUSTOM_HEADERS` has no effect. The keywords of an answer schema go out in one fixed order.
- Export: The first round after the change writes every export once more.
- Command line: A usage error is two plain lines. An error is one text without a traceback.

### Defects of the Python version that were kept

They were kept so that both versions could be compared note by note. Each one can be fixed on its own now. A fix changes
notes, so it needs a new version of the thinker.

- Two snapshot notes for one commit make every thinker fail that asks for the one note (`history.churn`, `api.surface`,
  `evidence.spans`). It happens after a demo reset on a short history.
- `feed.docs`: a front matter with a day that does not exist fails the whole run. A second file with the same content is read
  as the first one.
- `feed.scan`: a path that climbs above its base counts as a path of the repository.
- Git log: a path with quotes, tabs or backslashes keeps the quoted form of Git, while the tree has it plain. The characters
  U+001E and U+001F in a commit message break the record.
- Review log: a line ends at every line boundary of Unicode, so a comment with U+2028 loses its verdict.
- `link.change`: the release of a change is the first one dated after the merge, whether or not its tag holds the commit. A
  number after a closing keyword counts as an issue even when there is none.
- `resolve.imports`: an import of "." in the root folder does not find the index file. `parse.treesitter`: a relative PHP
  name counts from the namespace, also when a use clause renames its first part.
- `adr.retro` reads the kind `adr` without declaring it, so a new record of the team alone does not run it again.
  `answer.agent` does not see facts that are written later in the first round.
- `detector.structure`: two texts are clumsy ("1 files use it", "one of 1 reference").
- `verdict.balance`: a row that is not measured keeps the figure of the earlier snapshot.
- A view may give the `columns` of a table, or `x` and `y` of a chart, as a text or an empty list.
- GitHub: an API error while approvals are read throws the list of pull requests away. A rate limit before the first answer
  can leave an empty `discussions.jsonl`. A `gh` that cannot start ends the whole fetch.
- Commands: between the two renames of an export its folder is missing for a moment. `rebuild` lets go of the board lock for
  a moment before the first round. `demo-step` moves the branch before it opens the models. `review` reads the board without
  the open lock.

## How it was compared

- The Python version was recorded on two example repositories, with models off and with the fake models: every note, relation,
  attachment, model request, export file and the output of every command. The tests in Go compare with these files in
  `testdata/`.
- On Kafka and Artemis since December 2024 both versions ran two rounds and an idle one. Kafka has no difference. Artemis
  differs in the fields `syntax_errors` and `syntax_error_files` of `code.symbols`, by the newer TypeScript grammar.
- Not tested: live answers of Claude and Jev, a successful fetch from GitHub, and a full history since 2023.

## Consequences

- One file to build and to copy. The image holds no Python.
- A wrong field or a missing case is a compile error, not a failed run.
- A thinker cannot be added without a build.
- A wanted change of a thinker or of a command output fails the comparison with `testdata/`. The tests write these files again
  with `-update` (`testdata/README.md`). From then on they show what Go wrote, no longer what Python did.
- Older records name Python files and libraries. They stay as they are: they say what was true at their date.

## Alternatives rejected

- cgo with the original SQLite and tree-sitter: SQLite is faster that way, but it needs a C compiler for every target system.
- Thinkers as plugins or as separate programs: a second contract and a second build, and nobody outside the repository
  writes thinkers.
- Conversion of old boards: the ids are content hashes, so every note, relation and input key would need a new one.
- Go beside Python for a while: every change would have to be made twice.
