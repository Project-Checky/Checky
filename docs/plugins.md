# Writing a plugin

A plugin adds your own findings and metrics to Checky. Findings are ranked together with the built-in ones. A plugin is a
separate program that Checky starts and talks to over gRPC. The Go module `github.com/Project-Checky/Checky/sdk` takes care
of that part, so you only write the analysis. Checky does not need to be rebuilt.

**Plugins are not sandboxed.** They run as the same user as Checky and can read whatever Checky can read, including the
model keys. Only install plugins you trust.

## A first plugin

The SDK is experimental and can change until its first release. Until then, point your plugin to a checkout of Checky:

```sh
mkdir acme && cd acme
go mod init example.com/acme
go mod edit -replace github.com/Project-Checky/Checky/sdk=/path/to/Checky/sdk
```

```go
package main

import (
	"context"
	"fmt"

	"github.com/Project-Checky/Checky/sdk"
)

func main() { sdk.Serve(plugin) }

var plugin = sdk.Plugin{Name: "acme", Thinkers: []sdk.Thinker{size{}}}

// size reports the largest production files of every analysed commit.
type size struct{}

func (size) Manifest() sdk.Manifest {
	return sdk.Manifest{
		ID: "acme.size", Version: "1.0.0", Frame: sdk.Snapshot,
		Consumes: []sdk.Input{sdk.Own("repo.snapshot")},
		Detectors: []sdk.Detector{{ID: "acme.large_file", Singular: "large file", Plural: "large files"}},
	}
}

func (size) Run(ctx context.Context, rc *sdk.Run) error {
	files, err := rc.Tree(ctx)
	if err != nil {
		return err
	}
	var found []sdk.Finding
	for _, f := range files {
		if f.Role != sdk.Production || f.Size < 100_000 {
			continue
		}
		found = append(found, sdk.Finding{
			Detector: "acme.large_file", Category: sdk.ChangeRisk, Title: "Large file", Strength: float64(f.Size),
			Summary: fmt.Sprintf("%s has %d bytes.", f.Path, f.Size), Files: []string{f.Path},
		})
	}
	return sdk.Refused(rc.ReportFindings(ctx, found))
}
```

```sh
go mod tidy
CGO_ENABLED=0 go build -trimpath -o acme .
```

Add it to `config/plugins.yaml` in Checky:

```yaml
plugins:
- name: acme
  command: [/opt/checky-plugins/acme]
```

Then check that Checky finds it, and run it:

```sh
bin/checky catalog | grep acme
bin/checky run kafka --llm off
```

`sdk/examples/todo` is a larger example, with settings, metrics and a test.

## plugins.yaml

| Field | Meaning |
|---|---|
| `name` | the same name as in the program. All ids, detectors and metrics of the plugin start with it, followed by a dot |
| `command` | the program and its arguments. A relative path to the program starts at the folder of `plugins.yaml` |
| `config` | settings for the plugin, any YAML. `Plugin.New` gets them as JSON |
| `env` | environment variables to pass on. Without this the plugin only gets `PATH`, `HOME`, `TMPDIR` and `LANG` |
| `sha256` | the hash of the program (`shasum -a 256`). Checky then refuses any other program. For a script this only covers the interpreter |

Set `CHECKY_PLUGINS` to use a different file. If Checky only found the file through the working folder, it ignores it and
prints a warning, because that folder could be someone else's repository. Set `CHECKY_PLUGINS` or `CHECKY_ROOT` in that case.

To pause a plugin without removing it, add its name to `features.yaml` ([features.md](features.md)).

If a plugin does not work, Checky skips it with a warning and runs everything else. After the next round it
is listed as not running on the page "Runs and cost", where admins also see the reason. A program that did not start is
tried again after ten minutes, or right away once you change it or its entry.

## The thinker

An analysis is called a thinker. Its frame decides how often it runs:

| Frame | One run per |
|---|---|
| `sdk.Snapshot` | analysed commit |
| `sdk.Pair` | pair of analysed commits. `rc.Frame.CommitFrom` is the earlier one |
| `sdk.Repo` | repository. There is no commit, so `Tree` and `Files` return an error |

Findings only work with `sdk.Snapshot`, because Checky ranks them per commit. Use the other two for metrics.

A thinker runs again when its input notes, its entry in `plugins.yaml`, the module layout or the program changes. The same
input has to give the same result, so avoid clocks, random numbers and the order of Go maps. Checky notices changes in the
program and in files passed as arguments. If your command is a wrapper that starts something else, raise `Version` yourself.

If a thinker reads anything else, such as a local file or a web service, add a method `Fingerprint(ctx, rc) (any, error)`
that returns a value which changes with it.

`Consumes` lists the kinds of notes a thinker reads. At least one must be required. A thinker cannot read a kind it also
writes, so if you read `metric.value`, report your metrics from a second thinker.

| | |
|---|---|
| `sdk.Own("repo.snapshot")` | required, only the notes about the commits of this run. Use this one if you read files |
| `sdk.Needs("code.dependency_graph")` | required, all notes of this kind |
| `sdk.Optional("change")` | read if there are any |

`bin/checky catalog` lists the kinds, and `internal/kind` has their fields. `repo.snapshot`, `git.commit`, `change`,
`code.dependency_graph` and `metric.value` are kept stable for plugins. The others can change in any version.

Plugins cannot read comments, questions, answers or personas, because findings are exported and these are not.

`Detectors` and `Metrics` declare what a thinker reports. Checky refuses anything else. A plugin can have up to 10 detectors
and 10 metrics.

- A detector needs a name in singular and plural. They are shown in the dashboard. `Severity` suggests a weight between 0
  and 1 for the ranking. The `severity` list in `config/ranking.yaml` overrides it. The default is 0.3.
- A metric needs a label and a type. Use `sdk.Count` for values that add up over the modules, such as lines, and `sdk.Ratio`
  for shares and averages. `Rising` says whether a higher value is better or worse. `NotCompared` leaves the metric out of
  the drift between snapshots.

| Call | Meaning |
|---|---|
| `sdk.Inputs[T](ctx, rc, kind)` | loops over the notes of a kind. `T` is your own struct with the fields you need |
| `sdk.Attachment[T](ctx, rc, note.ID)` | the large data of a note, for example the edges between files |
| `rc.Tree(ctx)` | lists the files of the commit with module, role and language |
| `rc.Files(ctx, paths...)` | loops over file contents. Pass all paths in one call. Files over 50 MiB have no content, and `Unreadable` says why |
| `rc.ReportFindings(ctx, found)` | reports all findings. Call it once per run. Checky keeps the strongest ones per detector |
| `rc.ReportMetrics(ctx, metrics...)` | reports numbers for a module or the repository |
| `rc.Logf`, `rc.Progress` | writes a log line, and shows how far a long run is. Printed output is dropped |

Checky can refuse single findings or metrics, for example if the summary is missing. You get those back with a reason.
Wrap the call in `sdk.Refused` to turn that into an error. If `Run` returns an error, everything it reported is dropped.

Checky uses the `Key` of a finding to recognise it in the next commit, so do not put line numbers in it. The default is the
list of files. If a detector reports two findings for the same file, give each its own key. The measures `file_edges` and
`heuristic_file_edges` are reserved.

If a run crashes or takes longer than `Timeout`, only that run fails.

## In the dashboard

Plugin results are shown together with the built-in ones:

| Result | Where |
|---|---|
| Findings | the findings page and the briefing |
| Metrics of a module | the page of that module |
| Metrics of the repository or of a pair | "More metrics" at the end of the page "Insights" |
| Whether each plugin works | the panel "Plugins" on the page "Runs and cost" |

## Tests

`sdktest` runs a thinker without Checky and refuses malformed reports the same way:

```go
func TestSize(t *testing.T) {
	report := sdktest.Run(t, plugin, "acme.size", sdktest.World{
		Files: map[string]sdktest.File{"shop/cart.go": {Module: "shop", Text: strings.Repeat("x", 200_000)}},
	})
	if report.Err != nil || len(report.Findings) != 1 {
		t.Errorf("got %v, %v", report.Findings, report.Err)
	}
}
```

It does not check the limit on findings or how the plugin fits in with the other thinkers. Run Checky for that.

## On a server

Build the plugin for Linux with `CGO_ENABLED=0`, put it into a folder together with `plugins.yaml`, and mount that folder in
`deploy/compose.yaml`. Both `app` and `watch` need it:

```yaml
    environment:
      CHECKY_PLUGINS: /plugins/plugins.yaml
    volumes:
      - ./plugins:/plugins:ro
```

## What a plugin cannot do yet

- Call a model
- Add its own kinds of notes
- Read the Git history, except through `git.commit` and `change` notes

The protocol is in `sdk/pluginv1/plugin.proto`. Only Go is supported for now.
