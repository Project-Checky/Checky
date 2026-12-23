package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
)

// checkoutDirs are the folders of this checkout, with the data in a temporary folder.
func checkoutDirs(t *testing.T) Dirs {
	t.Helper()
	for _, name := range []string{"CHECKY_ROOT", "CHECKY_CONFIG", "CHECKY_REPOS", "CHECKY_BOARDS", "CHECKY_RESULTS_DIR", "CHECKY_LOG_FILE"} {
		t.Setenv(name, "")
	}
	t.Setenv("CHECKY_DATA", t.TempDir())
	dirs, err := DirsFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

func parse(t *testing.T, text string) *Repo {
	t.Helper()
	repo, err := checkoutDirs(t).ParseRepo([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestModulesOfTheRepoFiles(t *testing.T) {
	tests := []struct{ repo, path, module string }{
		// the Gradle project "share" existed from August 2024 to January 2025
		{"kafka", "share/src/main/java/org/apache/kafka/server/share/CachedSharePartition.java", "share"},
		{"kafka", "share-coordinator/src/main/java/org/apache/kafka/coordinator/share/ShareCoordinator.java", "share-coordinator"},
		// before October 2024 the server sits under a root that no module pattern covers
		{"artemis", "src/main/java/de/tum/in/www1/artemis/service/CourseService.java", ""},
		{"checky", "dashboard/src/app/[repo]/runs/cost/page.tsx", "page-runs"},
		{"checky", "dashboard/src/app/api/[repo]/status/route.ts", "api"},
		{"checky", "dashboard/src/app/layout.tsx", "app"},
		{"checky", "dashboard/src/components/views/PipelineCanvas.tsx", "components-views"},
		{"checky", "dashboard/src/components/Chip.tsx", "components"},
		{"checky", "dashboard/src/lib/pipeline.ts", "lib"},
		{"checky", "internal/thinkers/history/history.go", "thinkers-history"},
		{"checky", "internal/thinkers/shared/finding/finding.go", "thinkers-shared"},
		{"checky", "internal/board/board.go", "board"},
		{"checky", "cmd/checky/main.go", "cmd-checky"},
	}
	dirs := checkoutDirs(t)
	for _, test := range tests {
		repo, err := dirs.Repo(test.repo)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := repo.Layout.Module(test.path); got != test.module {
			t.Errorf("%s: module of %s is %q, want %q", test.repo, test.path, got, test.module)
		}
	}
}

func TestArtemisLightSnapshotsStartAfterThePackageRename(t *testing.T) {
	repo, err := checkoutDirs(t).Repo("artemis")
	if err != nil {
		t.Fatal(err)
	}
	if repo.QuarterlySince < "2024-10-01" {
		t.Errorf("light snapshots since %s", repo.QuarterlySince)
	}
}

func TestDefaultsOfARepoFile(t *testing.T) {
	dirs := checkoutDirs(t)
	repo, err := dirs.ParseRepo([]byte(`
name: shop
path: ${CHECKY_REPOS}/shop
cutoff:
snapshots: [{label: t0, before: 2025-03-01}, {label: prev, days_before_head: 0, key: no}]
source_roots: [{path: src, language: java}]
modules: [{pattern: "src/{module}/**"}]
`))
	if err != nil {
		t.Fatal(err)
	}
	if repo.DisplayName != "shop" || repo.DefaultRef != "HEAD" || repo.Cutoff != "2025-03-01" || repo.URL() != "" {
		t.Errorf("got %+v", repo)
	}
	paths := map[string]string{
		repo.Path:        filepath.Join(dirs.Data, "repos", "shop"),
		repo.GitHubCache: filepath.Join(dirs.Data, "github-cache", "shop"),
		repo.ReviewLog:   filepath.Join(dirs.Data, "reviews", "shop.jsonl"),
		repo.SARIF[0]:    filepath.Join(dirs.Data, "sarif", "shop.sarif"),
	}
	for got, want := range paths {
		if got != want {
			t.Errorf("path %s, want %s", got, want)
		}
	}
	t0, prev := repo.Snapshots[0], repo.Snapshots[1]
	if t0.Before != "2025-03-01" || t0.Light || t0.DaysBeforeHead != nil { // a date without quotes stays text
		t.Errorf("t0: %+v", t0)
	}
	if !prev.Light || prev.DaysBeforeHead == nil || *prev.DaysBeforeHead != 0 {
		t.Errorf("prev: %+v", prev)
	}
	moduleMap := repo.Layout.ModuleMap()
	if moduleMap.Patterns[0].Name != "{module}" || moduleMap.SourceRoots[0].Role != RoleProduction ||
		!slices.Equal(moduleMap.Languages, []string{"java"}) {
		t.Errorf("module map: %+v", moduleMap)
	}
	if len(repo.Personas) != 2 { // the shared ones
		t.Errorf("%d personas", len(repo.Personas))
	}
	if repo.Limits.JudgeTopN != 10 || !repo.Limits.ADRAsk || !slices.Equal(repo.Limits.ModelSnapshots, []string{"head"}) {
		t.Errorf("limits: %+v", repo.Limits)
	}
}

func TestLimitsOfARepoFile(t *testing.T) {
	repo := parse(t, "{name: a, path: ., limits: {judge_top_n: 0, triage_top_n: null, adr_ask: false, model_snapshots: [t0, head], own: x}}")
	limits := repo.Limits
	if limits.JudgeTopN != 0 || limits.TriageTopN != 40 || limits.ADRAsk || len(limits.ModelSnapshots) != 2 {
		t.Errorf("got %+v", limits)
	}
}

func TestPathsOfScannerReports(t *testing.T) {
	t.Setenv("OWN", "/own")
	dirs := checkoutDirs(t)
	repo, err := dirs.ParseRepo([]byte(`{name: a, path: "~/a", sarif: ["reports/b.sarif", "${OWN}/${NOT_SET_ANYWHERE}a.sarif"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dirs.Root, "reports", "b.sarif"), "/own/a.sarif"}; !slices.Equal(repo.SARIF, slices.Sorted(slices.Values(want))) {
		t.Errorf("got %q, want %q", repo.SARIF, want)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	if repo.Path != filepath.Join(home, "a") {
		t.Errorf("path %s", repo.Path)
	}
}

func TestRulesKeepWhatTheFileSays(t *testing.T) {
	repo := parse(t, `
name: a
path: .
rules:
  - &base {rule_id: r1, title: One, type: forbidden_dependency, strict: yes, since: 2025-03-01, params: {from: a, to: b, 1: x}}
  - {<<: *base, rule_id: r2, note: "yes"}
`)
	want := []string{
		`{"params":{"1":"x","from":"a","to":"b"},"rule_id":"r1","since":"2025-03-01","strict":true,"title":"One","type":"forbidden_dependency"}`,
		`{"note":"yes","params":{"1":"x","from":"a","to":"b"},"rule_id":"r2","since":"2025-03-01","strict":true,"title":"One","type":"forbidden_dependency"}`,
	}
	for i, rule := range repo.Rules {
		if string(rule) != want[i] {
			t.Errorf("rule %d:\ngot  %s\nwant %s", i, rule, want[i])
		}
	}
	spec, _ := kind.Lookup("rule")
	if _, err := spec.Normalize(repo.Rules[1]); err != nil {
		t.Errorf("rule 2 is no rule note: %v", err)
	}
}

func TestBrokenRepoFiles(t *testing.T) {
	tests := []struct{ name, text, want string }{
		{"empty", "", "path is missing"},
		{"folder in the name", "{name: a/b, path: .}", `"a/b" is not a plain folder name`},
		{"no label", "{name: a, path: ., snapshots: [{ref: main}]}", "snapshots[0]: label is missing"},
		{"no language", "{name: a, path: ., source_roots: [{path: src}]}", "source_roots[0]"},
		{"no pattern", "{name: a, path: ., modules: [{name: x}]}", "modules[0]: pattern is missing"},
		{"rule that is a word", "{name: a, path: ., rules: [r1]}", "rules[0]"},
		{"number as text", `{name: a, path: ., daily_light: "x"}`, "daily_light"},
		{"word as limit", "{name: a, path: ., limits: {judge_top_n: many}}", "limits"},
		{"no mapping", "[a]", "map"},
		{"threshold that is a word", "{name: a, path: ., ranking: {thresholds: {hub_percentile: high}}}", "hub_percentile"},
	}
	dirs := checkoutDirs(t)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := dirs.ParseRepo([]byte(test.text))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("error %v, want %q in it", err, test.want)
			}
		})
	}
	if _, err := dirs.Repo("unknown"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an unknown repo gives %v", err)
	}
}

func TestRankingOfARepoFile(t *testing.T) {
	shared := parse(t, "{name: a, path: .}").Ranking
	own := parse(t, `
name: a
path: .
ranking:
  min_factor: 0.2
  thresholds: {hub_percentile: 0.7}
  briefing: {trend_relative_to: {x: y}}
`).Ranking
	if shared.Thresholds.HubPercentile != 0.95 || shared.Severity["rule_violation"] != 1 || shared.Briefing.MaxPerDetector != 3 {
		t.Errorf("shared: %+v", shared)
	}
	if own.MinFactor != 0.2 || own.Thresholds.HubPercentile != 0.7 {
		t.Errorf("the changes are not there: %+v", own)
	}
	if own.Thresholds.HotspotPercentile != shared.Thresholds.HotspotPercentile || own.Briefing.AlarmTop != shared.Briefing.AlarmTop {
		t.Error("the numbers beside a change are gone")
	}
	if len(own.Briefing.TrendRelativeTo) != 1 {
		t.Errorf("a list below a group is replaced as a whole, got %v", own.Briefing.TrendRelativeTo)
	}
}

func TestRankingHoldsEveryNumberOfTheFile(t *testing.T) {
	dirs := checkoutDirs(t)
	fields, err := ReadYAML(filepath.Join(dirs.Config, "ranking.yaml"), map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := canon.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	got, err := canon.Marshal(parse(t, "{name: a, path: .}").Ranking)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestIncompleteRankingIsRefused(t *testing.T) {
	dirs := checkoutDirs(t)
	dirs.Config = t.TempDir()
	if err := os.WriteFile(filepath.Join(dirs.Config, "ranking.yaml"), []byte("thresholds: {hub_percentile: 0.9}"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := dirs.ParseRepo([]byte("{name: a, path: .}"))
	if err == nil || !strings.Contains(err.Error(), "thresholds.hotspot_percentile is missing") {
		t.Errorf("error %v", err)
	}
}
