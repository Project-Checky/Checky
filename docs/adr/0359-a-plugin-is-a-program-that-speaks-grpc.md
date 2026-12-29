# 0359. A plugin is a program that speaks gRPC

## Status
Accepted. Supersedes in part 0355.

## Date
2026-12-29

## Context
0355 rejected plugins because nobody outside the repository wrote thinkers. Now users should be able to add their own
without rebuilding Checky. Other modules cannot import `internal/thinker`, and it exposes the board, the configuration,
Git and the models.

## Decision
- A plugin is a separate program. Checky starts it with `hashicorp/go-plugin` and both sides call each other over gRPC. The
  protocol is `sdk/pluginv1/plugin.proto`. It is experimental until the first release of the SDK. After that, version 1 can only be
  extended. The connection back to Checky uses the broker of go-plugin, so for now only Go is supported.
- Authors use the Go module `sdk`, which has its own `go.mod` and shares no types with `internal/`.
- Built-in thinkers stay compiled in. `internal/plugin` wraps plugin thinkers as `thinker.Thinker`, so the runner, the gate
  and the board did not change.
- Plugins are listed in `plugins.yaml`. If only the working folder leads to that file, it is ignored. It could belong to an
  analysed repository, and Checky would run its programs.
- A plugin can write `finding.candidate` and `metric.value`. All names start with the name of the plugin.
- A plugin declares its detectors and metrics, and Checky refuses reports of others. What it says about a metric is stored in
  the note, so readers such as `drift.diff` need no list of metrics. A metric says whether it is a count or a ratio, because
  only counts have a share of the total of all modules.
- Plugins cannot read comments, questions, answers or personas. Their findings are exported, and that text must not be.
- A plugin can name features of Checky it needs. An older version refuses it instead of ignoring half of its manifest.
- Findings need a snapshot frame, because they are ranked per commit. A thinker cannot read a kind it writes, or it would
  trigger itself again and again.
- The hash of the program and of files in its arguments is the code hash from 0316. The entry in the list, the limit on
  findings and the module map go into the fingerprint.
- A plugin that does not work is skipped with a warning. A crash or timeout only fails that run.

## Consequences
- Plugins are fully trusted. The checks catch mistakes, not attacks. Only listed environment variables are passed on, but a
  plugin can still get at the model keys if it wants to.
- Anything new a plugin should be able to do has to be added to the protocol and kept there.
- A new build of a plugin runs all its thinkers again.
- Checky now depends on gRPC and protobuf. The binary grows by about 9 MB with the build tag `grpcnotrace`.
- `go install ...@version` does not work for Checky as long as `go.mod` replaces `sdk` with the local folder.

## Alternatives rejected
- Plugins as Go packages in a custom build of Checky: the least code, but every user needs the Go toolchain and their own
  image, and a panic in a goroutine takes Checky down.
- WebAssembly with wazero: a real sandbox, but parsing and regular expressions were 55 to 70 times slower with time limits
  on, and plugins have no network. Worth another look if people want to share plugins with strangers.
- JSON over stdin and stdout: fewer dependencies and smaller plugins, but we would have to write the process handling,
  versioning and two-way calls ourselves.
- Go's `plugin` package: needs cgo and exactly the same compiler and dependencies on both sides.
- Model calls and new kinds of notes in the first version: a plugin would have to keep earlier answers to avoid paying twice,
  and the rules for privacy and export are still hard-coded per kind.
