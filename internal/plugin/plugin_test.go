package plugin

import (
	"context"
	jsonv1 "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"iter"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/sdk"
)

// asPlugin as the first argument makes the test binary behave as a plugin, so the tests start real processes without a
// build of their own.
const asPlugin = "as-plugin"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == asPlugin {
		sdk.Serve(testPlugin)
		return
	}
	os.Exit(m.Run())
}

type settings struct {
	Fault string `json:"fault"`
	File  string `json:"file"`  // where a test looks for what the plugin did
	Cycle bool   `json:"cycle"` // read what is made of the metrics
	Kind  string `json:"kind"`  // read this kind too
}

var testPlugin = sdk.Plugin{Name: "acme", New: func(config jsonv1.RawMessage) ([]sdk.Thinker, error) {
	var s settings
	if config != nil {
		if err := json.Unmarshal(config, &s); err != nil {
			return nil, err
		}
	}
	switch s.Fault {
	case "config":
		return nil, errors.New("the word is missing")
	case "start":
		if err := appendTo(s.File, "started\n"); err != nil {
			return nil, err
		}
		os.Exit(3)
	}
	return []sdk.Thinker{lines{s}, broken{s}}, nil
}}

func appendTo(path, text string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(text)
	return errors.Join(err, file.Close())
}

// lines measures every module and states a finding per file.
type lines struct{ settings }

func (l lines) Manifest() sdk.Manifest {
	m := sdk.Manifest{
		ID: "acme.lines", Version: "1", Frame: sdk.Snapshot, Consumes: []sdk.Input{sdk.Own("repo.snapshot")},
		Detectors: []sdk.Detector{{ID: "acme.long", Singular: "long file", Plural: "long files", Severity: 0.4}},
		Metrics:   []sdk.MetricInfo{{Name: "acme.files", Label: "Production files", Unit: "files", Type: sdk.Ratio, Rising: sdk.Worse}},
	}
	if l.Cycle {
		m.Consumes = append(m.Consumes, sdk.Optional("finding.ranked"))
	}
	if l.Kind != "" {
		m.Consumes = append(m.Consumes, sdk.Needs(l.Kind))
	}
	return m
}

func (lines) Run(ctx context.Context, rc *sdk.Run) error {
	fmt.Println("a stray print must not break the protocol")
	var snapshot string
	for n, err := range sdk.Inputs[struct {
		Commit string `json:"commit"`
	}](ctx, rc, "repo.snapshot") {
		if err != nil {
			return err
		}
		if n.Payload.Commit != rc.Frame.Commit {
			return fmt.Errorf("a snapshot of %s", n.Payload.Commit)
		}
		snapshot = n.ID
	}
	files, err := sdk.Attachment[struct {
		Files []any `json:"files"`
	}](ctx, rc, snapshot)
	if err != nil {
		return err
	}
	tree, err := rc.Tree(ctx)
	if err != nil {
		return err
	}
	var paths []string
	for _, f := range tree {
		if f.Role == sdk.Production && f.Module != "" {
			paths = append(paths, f.Path)
		}
	}
	var found []sdk.Finding
	for f, err := range rc.Files(ctx, paths...) {
		if err != nil {
			return err
		}
		count := strings.Count(string(f.Data), "\n")
		found = append(found, sdk.Finding{
			Detector: "acme.long", Category: sdk.ChangeRisk, Title: "Long", Summary: fmt.Sprintf("%s has %d lines.", f.Path, count),
			Strength: float64(count), Files: []string{f.Path}, Measures: map[string]any{"lines": count},
			Locations: []sdk.Location{{Path: f.Path, Start: 1, End: count, Shows: "the file"}}, From: []string{snapshot},
		})
	}
	foreign := sdk.Finding{Detector: "hotspot", Category: sdk.ChangeRisk, Title: "T", Summary: "S.", Files: []string{"a"}}
	refused, err := rc.ReportFindings(ctx, append(found, foreign, found[0]))
	if err != nil {
		return err
	}
	if len(refused) != 2 {
		return fmt.Errorf("refused %v", refused)
	}
	rc.Logf(ctx, "%d files, %v entries", len(paths), len(files.Files) > 0)
	return sdk.Refused(rc.ReportMetrics(ctx, sdk.Metric{
		Name: "acme.files", Value: float64(len(paths)), Summary: fmt.Sprintf("There are %d files.", len(paths)),
	}))
}

// broken misbehaves as the configuration says.
type broken struct{ settings }

func (b broken) Manifest() sdk.Manifest {
	timeout := time.Second
	if b.Fault == "unread-return" {
		timeout = time.Minute // this run ends by itself
	}
	return sdk.Manifest{
		ID: "acme.broken", Version: "1", Frame: sdk.Snapshot, Consumes: []sdk.Input{sdk.Own("repo.snapshot")},
		Metrics: []sdk.MetricInfo{{Name: "acme.x", Label: "X", Type: sdk.Count}}, Timeout: timeout,
	}
}

func (b broken) Fingerprint(ctx context.Context, rc *sdk.Run) (any, error) {
	switch b.Fault {
	case "fingerprint":
		return nil, errors.New("no source")
	case "fingerprint-reports":
		_, err := rc.ReportMetrics(ctx, sdk.Metric{Name: "acme.x", Summary: "S."})
		return nil, err
	}
	return b.Fault, nil
}

func (b broken) Run(ctx context.Context, rc *sdk.Run) error {
	switch b.Fault {
	case "error":
		return errors.New("no luck")
	case "panic":
		panic("no idea")
	case "goroutine":
		go func() { panic("no idea in a goroutine") }()
		<-ctx.Done()
	case "exit":
		os.Exit(3)
	case "wait":
		<-ctx.Done()
	case "spin":
		if err := appendTo(b.File, strconv.Itoa(os.Getpid())+"\n"); err != nil {
			return err
		}
		for { //nolint:staticcheck // a thinker that does not listen
		}
	case "unread", "unread-return": // a stream that does not end with the run, and that nobody reads
		tree, err := rc.Tree(ctx)
		if err != nil {
			return err
		}
		var paths []string
		for range 20_000 {
			paths = append(paths, tree[len(paths)%len(tree)].Path)
		}
		next, _ := iter.Pull2(rc.Files(context.Background(), paths...))
		_, _, _ = next()
		if b.Fault == "unread" {
			select {}
		}
	case "findings":
		_, err := rc.ReportFindings(ctx, nil)
		return err
	case "environment":
		return fmt.Errorf("HOME %t, secret %q, token %q", os.Getenv("HOME") != "", os.Getenv("ACME_SECRET"), os.Getenv("ACME_TOKEN"))
	}
	return nil
}

func self(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// writeList writes a plugins.yaml with this plugin.
func writeList(t *testing.T, s settings, more ...string) string {
	t.Helper()
	config, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plugins.yaml")
	text := fmt.Sprintf("plugins:\n- name: acme\n  command: [%q, %s]\n  config: %s\n", self(t), asPlugin, config)
	for _, line := range more {
		text += "  " + line + "\n"
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// load returns the thinkers of the plugin in a list, and the warnings.
func load(t *testing.T, o Options) (thinkers []thinker.Registered, warnings []string) {
	t.Helper()
	o.Warn = func(text string) { warnings = append(warnings, text) }
	all, _, err := Catalogue(catalog.All, o)(nil)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(r thinker.Registered) bool { return !strings.HasPrefix(r.Manifest.ID, "acme.") }), warnings
}

type result struct {
	report runner.Report
	board  *board.Board
	log    []string
}

func run(t *testing.T, s settings, more ...string) result {
	t.Helper()
	thinkers, warnings := load(t, Options{List: writeList(t, s, more...)})
	if len(warnings) > 0 || len(thinkers) != 2 {
		t.Fatalf("%d thinkers, warnings %q", len(thinkers), warnings)
	}
	repo := thinkertest.Repo(t, "shop")
	repo.Limits.MaxCandidatesPerDetector = 3
	b := thinkertest.NewBench(t, repo)
	var out result
	b.Say = func(line string) { out.log = append(out.log, line) }
	list := []thinker.Thinker{builtin(t, "feed.git")} // it writes the snapshots
	for _, r := range thinkers {
		list = append(list, r.Thinker)
	}
	out.report, out.board = b.Run(t, list...), b.Board
	return out
}

func builtin(t *testing.T, id string) thinker.Thinker {
	t.Helper()
	all, err := catalog.All()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(all, func(r thinker.Registered) bool { return r.Manifest.ID == id })
	return all[i].Thinker
}

func (r result) lines(id string) []runner.Line {
	return slices.DeleteFunc(slices.Clone(r.report.Lines), func(l runner.Line) bool { return l.Thinker != id })
}

func TestAPluginReportsThroughTheGate(t *testing.T) {
	t.Parallel()
	got := run(t, settings{})
	for _, line := range slices.Concat(got.lines("acme.lines"), got.lines("acme.broken")) {
		if line.Status != board.Done {
			t.Errorf("%+v", line)
		}
	}
	findings := thinkertest.Notes[kind.FindingCandidate](t, got.board, findingKind)
	if len(findings) != 6 { // the limit of three, at two snapshots
		t.Fatalf("%d findings, log:\n%s", len(findings), strings.Join(got.log, "\n"))
	}
	for _, f := range findings {
		if f.Payload.DetectorNames == nil || f.Payload.DetectorNames.Plural != "long files" || f.Payload.Severity == nil || *f.Payload.Severity != 0.4 {
			t.Errorf("the declaration is missing: %+v", f.Payload)
		}
		if f.Payload.Detector != "acme.long" || len(f.Payload.Modules) != 1 || f.Payload.Commit == "" || f.FindingKey != "acme.long:"+f.Payload.Files[0] {
			t.Errorf("%+v", f)
		}
		from, err := got.board.Outgoing(t.Context(), f.ID, board.RelationQuery{})
		if err != nil || len(from) != 2 { // derived from the snapshot, and it is the evidence
			t.Errorf("relations %+v, %v", from, err)
		}
	}
	if metrics := thinkertest.Notes[kind.MetricValue](t, got.board, metricKind); len(metrics) != 2 || *metrics[0].Payload.Value == 0 ||
		metrics[0].Payload.Unit != "files" || !reflect.DeepEqual(metrics[0].Payload.Details, kind.MetricDetails{Label: "Production files", Ratio: true, Rising: kind.Worse}) {
		t.Errorf("metrics %+v", metrics)
	}
	if line := got.lines("acme.lines")[0]; line.Rejected != 2 {
		t.Errorf("the refused findings are not on record: %+v", line)
	}
}

func TestAPluginThatFailsCostsOnlyItsRun(t *testing.T) {
	t.Parallel()
	for fault, reason := range map[string]string{
		"error": "no luck", "panic": "panic: no idea", "goroutine": "no idea in a goroutine", "exit": "the plugin ended",
		"wait": "timed out", "spin": "timed out", "unread": "timed out", "findings": "does not declare detectors",
		"fingerprint": "fingerprint: no source", "fingerprint-reports": "a fingerprint only reads",
		"environment": `HOME true, secret "", token ""`,
	} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			pids := filepath.Join(t.TempDir(), "pids")
			got := run(t, settings{Fault: fault, File: pids})
			lines := got.lines("acme.broken")
			if len(lines) != 2 {
				t.Fatalf("%d runs", len(lines))
			}
			for _, line := range lines {
				if line.Status != board.Failed || !strings.Contains(line.Error, reason) {
					t.Errorf("%+v", line)
				}
			}
			for _, line := range got.lines("acme.lines") { // the same process, or the one after it
				if line.Status != board.Done {
					t.Errorf("%+v", line)
				}
			}
			for _, pid := range started(t, pids) {
				if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
					t.Errorf("process %d is left: %v", pid, err)
				}
			}
		})
	}
}

func started(t *testing.T, path string) []int {
	t.Helper()
	text, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for _, field := range strings.Fields(string(text)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	return pids
}

func TestAPluginSeesOnlyTheNamedVariables(t *testing.T) {
	t.Setenv("ACME_SECRET", "s")
	t.Setenv("ACME_TOKEN", "t")
	got := run(t, settings{Fault: "environment"}, "env: [ACME_TOKEN]")
	if line := got.lines("acme.broken")[0]; !strings.Contains(line.Error, `secret "", token "t"`) {
		t.Errorf("%+v", line)
	}
}

func TestAPluginThatDoesNotFitIsLeftOut(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		settings settings
		more     string
		reason   string
	}{
		"configuration": {settings: settings{Fault: "config"}, reason: "the word is missing"},
		"cycle":         {settings: settings{Cycle: true}, reason: "cycle"},
		"own output":    {settings: settings{Kind: "metric.value"}, reason: "writes it too"},
		"unknown kind":  {settings: settings{Kind: "acme.kind"}, reason: `reads the kind "acme.kind"`},
		"private kind":  {settings: settings{Kind: "github.comment"}, reason: "plugins may not see"},
		"other program": {more: "sha256: '00'", reason: "not the one in the list"},
		"typing error":  {more: "sha265: '00'", reason: `unknown field "sha265"`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var more []string
			if c.more != "" {
				more = append(more, c.more)
			}
			thinkers, warnings := load(t, Options{List: writeList(t, c.settings, more...)})
			if len(thinkers) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], c.reason) {
				t.Errorf("%d thinkers, warnings %q", len(thinkers), warnings)
			}
		})
	}
}

func TestANameOfCheckyIsNotForAPlugin(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"rank", "cycle", "metric", "module", "ask", "hotspot"} {
		path := filepath.Join(t.TempDir(), "plugins.yaml")
		if err := os.WriteFile(path, []byte("plugins: [{name: "+name+", command: [/nothing]}]"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, warnings := load(t, Options{List: path}); len(warnings) != 1 || !strings.Contains(warnings[0], "the name is taken") {
			t.Errorf("%s: %q", name, warnings)
		}
	}
}

func TestTheProgramsOfAForeignListAreNotStarted(t *testing.T) {
	t.Parallel()
	trace := filepath.Join(t.TempDir(), "trace")
	o := Options{List: writeList(t, settings{Fault: "start", File: trace}), Foreign: true}
	if thinkers, warnings := load(t, o); len(thinkers) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], "CHECKY_PLUGINS") {
		t.Errorf("%d thinkers, warnings %q", len(thinkers), warnings)
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the program was started: %v", err)
	}
}

func TestAListThatIsNotUsedIsNotComplete(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]Options{
		"foreign": {List: writeList(t, settings{}), Foreign: true}, "missing": {List: filepath.Join(t.TempDir(), "typo.yaml"), Named: true},
	} {
		if names, complete, err := Names(o); err != nil || complete || len(names) != 0 {
			t.Errorf("%s: got %v, %t, %v", name, names, complete, err)
		}
	}
}

func TestAPluginThatIsSwitchedOffIsNotStarted(t *testing.T) {
	t.Parallel()
	trace := filepath.Join(t.TempDir(), "trace")
	o := Options{List: writeList(t, settings{Fault: "start", File: trace}), Warn: func(text string) { t.Error(text) }}
	if names, complete, err := Names(o); err != nil || !complete || !slices.Equal(names, []string{"acme"}) {
		t.Errorf("got %v, %v", names, err)
	}
	if _, _, err := Catalogue(catalog.All, o)([]string{"acme"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(trace); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the program was started: %v", err)
	}
}

func TestAProgramThatDoesNotStartIsRemembered(t *testing.T) {
	t.Parallel()
	trace := filepath.Join(t.TempDir(), "trace")
	o := Options{List: writeList(t, settings{Fault: "start", File: trace}), State: t.TempDir()}
	for range 2 { // each load stands for a process of its own
		if thinkers, warnings := load(t, o); len(thinkers) != 0 || len(warnings) != 1 {
			t.Errorf("%d thinkers, warnings %q", len(thinkers), warnings)
		}
	}
	text, err := os.ReadFile(trace)
	if err != nil || string(text) != "started\n" {
		t.Errorf("got %q, %v", text, err)
	}
}

func TestAStreamLeftOpenDoesNotHoldUpTheRound(t *testing.T) {
	t.Parallel()
	for _, line := range run(t, settings{Fault: "unread-return"}).lines("acme.broken") {
		if line.Status != board.Done {
			t.Errorf("%+v", line)
		}
	}
}

// The child of a script holds its output after the script is gone.
func TestAScriptWhoseChildHangsIsEnded(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	script := filepath.Join(folder, "hang.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 60\necho never\n"), 0o700); err != nil { //nolint:gosec // a program
		t.Fatal(err)
	}
	path := filepath.Join(folder, "plugins.yaml")
	if err := os.WriteFile(path, []byte("plugins: [{name: acme, command: [hang.sh]}]"), 0o600); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if _, warnings := load(t, Options{List: path}); len(warnings) != 1 || !strings.Contains(warnings[0], "did not start within") || time.Since(began) > startLimit+10*time.Second {
		t.Errorf("after %s: %q", time.Since(began), warnings)
	}
}

func TestAChangedScriptIsOtherCode(t *testing.T) {
	t.Parallel()
	script := filepath.Join(t.TempDir(), "plugin.py")
	codes := make(map[string]bool)
	for _, text := range []string{"one", "two"} {
		if err := os.WriteFile(script, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		program, code, err := codeOf(self(t), []string{"-u", script})
		if err != nil || program == code {
			t.Errorf("%s, %s, %v", program, code, err)
		}
		codes[code] = true
	}
	if len(codes) != 2 {
		t.Error("the same code for another script")
	}
}

func TestAPluginIsTriedAgainWhenItsVariableIsSet(t *testing.T) {
	d := &described{entry: entry{Name: "acme", Command: []string{"x"}, Env: []string{"ACME_LATE"}}}
	before := d.key()
	t.Setenv("ACME_LATE", "1")
	if d.key() == before {
		t.Error("the same key")
	}
}

func TestAMissingListThatSomebodyNamedIsAWarning(t *testing.T) {
	t.Parallel()
	if _, warnings := load(t, Options{List: filepath.Join(t.TempDir(), "typo.yaml"), Named: true}); len(warnings) != 1 {
		t.Errorf("warnings %q", warnings)
	}
}

func TestAMisspeltListIsAnError(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "plugins.yaml")
	if err := os.WriteFile(path, []byte("plugin: []"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Catalogue(catalog.All, Options{List: path})(nil); err == nil || !strings.Contains(err.Error(), `unknown field "plugin"`) {
		t.Errorf("got %v", err)
	}
}

func TestTheReasonIsWhatTheProgramSays(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"#!/bin/sh\necho starting >&2\necho 'license file not found' >&2\nexit 1\n": "it did not start: license file not found",
		"#!/bin/sh\nexit 1\n": "it did not start: ",
	} {
		folder := t.TempDir()
		if err := os.WriteFile(filepath.Join(folder, "p.sh"), []byte(text), 0o700); err != nil { //nolint:gosec // a program
			t.Fatal(err)
		}
		list := filepath.Join(folder, "plugins.yaml")
		if err := os.WriteFile(list, []byte("plugins: [{name: acme, command: [p.sh]}]"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, broken, err := Catalogue(catalog.All, Options{List: list})(nil)
		if err != nil || len(broken) != 1 || !strings.HasPrefix(broken[0].Reason, want) || strings.Contains(broken[0].Reason, "\n") {
			t.Errorf("got %q, %v", broken, err)
		}
	}
}

func TestABrokenPluginIsReturnedWithTheSameReasonEveryTime(t *testing.T) {
	t.Parallel()
	o := Options{List: writeList(t, settings{Fault: "start", File: filepath.Join(t.TempDir(), "trace")}), State: t.TempDir()}
	said := 0
	o.Warn = func(string) { said++ }
	load := Catalogue(catalog.All, o)
	var reasons []string
	for range 2 { // the second attempt only reads why the first one failed
		_, broken, err := load(nil)
		if err != nil || len(broken) != 1 || broken[0].Name != "acme" || broken[0].Reason == "" {
			t.Fatalf("got %+v, %v", broken, err)
		}
		reasons = append(reasons, broken[0].Reason)
	}
	if reasons[0] != reasons[1] || said != 1 {
		t.Errorf("got %q, said %d times", reasons, said)
	}
}

func TestNoListMeansNoPlugins(t *testing.T) {
	t.Parallel()
	for _, foreign := range []bool{false, true} {
		thinkers, warnings := load(t, Options{List: filepath.Join(t.TempDir(), "plugins.yaml"), Foreign: foreign})
		if len(thinkers) != 0 || len(warnings) != 0 {
			t.Errorf("%d thinkers, warnings %q", len(thinkers), warnings)
		}
	}
}

// A plugin started by hand says what it is instead of waiting for a connection.
func TestAPluginStartedByHandExplainsItself(t *testing.T) {
	t.Parallel()
	text, err := exec.CommandContext(t.Context(), self(t), asPlugin).CombinedOutput()
	if err == nil || !strings.Contains(string(text), "plugin") {
		t.Errorf("got %v: %s", err, text)
	}
}
