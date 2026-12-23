package config

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// Repo is the configuration of one analysed repository, with every path resolved. A command that needs another
// limit works on a copy.
type Repo struct {
	Name        string // also a folder name in the results
	DisplayName string
	Path        string // the clone
	GitHub      string // "owner/name", empty when the repository is not on GitHub
	DefaultRef  string

	HistorySince   string // day the analysed history starts
	Cutoff         string // day of the before and after comparison
	Snapshots      []Snapshot
	QuarterlySince string // light snapshots at every quarter start since this day, empty: none
	DailyLight     int    // that many light snapshots, one per day before the day of DaysBeforeHead 0
	Compare        [][]string

	Layout *Layout

	// What the repository states by hand, as the file has it. The gate checks it when it becomes a note, so one
	// wrong rule is refused there and does not stop the others.
	Rules     []jsontext.Value
	Personas  []jsontext.Value // those of the repo file, else the shared ones
	Questions []jsontext.Value

	GitHubCache string   // folder with pulls.jsonl, issues.jsonl, runs.jsonl, releases.jsonl
	ReviewLog   string   // the verdicts humans gave on derived decisions
	SARIF       []string // reports of scanners, they need not exist

	// DemoUpstream marks a demo: DefaultRef is a local branch that demo-step moves along this ref, one commit a
	// time (docs/adr/0312).
	DemoUpstream string

	Limits  Limits
	Ranking Ranking
}

// Snapshot is a commit to analyse, named by exactly one of Commit, Before, DaysBeforeHead and Ref, in this order. With
// none of them it is the head of the default ref.
type Snapshot struct {
	Label  string
	Commit string
	Before string // the last commit before this day
	// DaysBeforeHead asks for the last commit before 00:00 UTC of the day of the head commit minus this many days.
	DaysBeforeHead *int
	Ref            string // resolved at every run
	Light          bool   // only metrics and drift are computed
}

// Limits bound the work of a round. They stand under "limits" in the repo file.
type Limits struct {
	JudgeTopN                int `json:"judge_top_n"`    // findings per snapshot a model judges
	TriageTopN               int `json:"triage_top_n"`   // findings per snapshot the decision model sorts first
	ClassifyTopN             int `json:"classify_top_n"` // drift items per pair the decision model sorts
	MaxCandidatesPerDetector int `json:"max_candidates_per_detector"`
	CochangeMaxFiles         int `json:"cochange_max_files"` // a larger commit says nothing about files that change together
	SpanMaxLines             int `json:"span_max_lines"`     // lines of a code span a model sees
	RelateMaxPairs           int `json:"relate_max_pairs"`   // pairs of decisions a model compares
	// ADRBudgetTokens is what one run of adr.retro may use. The default is enough for the first run over the history
	// of Artemis since 2023 (about 4 million tokens, 6 USD), so a rebuild ends in one round. The USD budget still
	// stops it (docs/adr/0266).
	ADRBudgetTokens int  `json:"adr_budget_tokens"`
	ADRAsk          bool `json:"adr_ask"` // false: adr.retro keeps what is answered and asks no new occasion
	// ModelSnapshots are the labels of the snapshots the model thinkers work on.
	ModelSnapshots []string `json:"model_snapshots"`
	ReviewApply    string   `json:"review_apply"` // later | now: when the thinkers behind a verdict run
}

func defaultLimits() Limits {
	return Limits{
		JudgeTopN: 10, TriageTopN: 40, ClassifyTopN: 40, MaxCandidatesPerDetector: 40, CochangeMaxFiles: 50,
		SpanMaxLines: 60, RelateMaxPairs: 1000, ADRBudgetTokens: 5_000_000, ADRAsk: true,
		ModelSnapshots: []string{"head"}, ReviewApply: "later",
	}
}

// URL is the page of the repository on GitHub, empty when it has none.
func (r *Repo) URL() string {
	if r.GitHub == "" {
		return ""
	}
	return "https://github.com/" + r.GitHub
}

// repoFile is a repo file as it is written.
type repoFile struct {
	Name           string            `json:"name"`
	DisplayName    string            `json:"display_name"`
	Path           *string           `json:"path"`
	GitHub         string            `json:"github"`
	DefaultRef     string            `json:"default_ref"`
	HistorySince   string            `json:"history_since"`
	Cutoff         string            `json:"cutoff"`
	Snapshots      []snapshotEntry   `json:"snapshots"`
	QuarterlySince string            `json:"quarterly_since"`
	DailyLight     int               `json:"daily_light"`
	Compare        [][]string        `json:"compare"`
	Languages      []string          `json:"languages"`
	SourceRoots    []sourceRootEntry `json:"source_roots"`
	Exclude        []string          `json:"exclude"`
	Generated      []string          `json:"generated"`
	TestPatterns   []string          `json:"test_patterns"`
	Modules        []moduleEntry     `json:"modules"`
	TypeScript     kind.TypeScript   `json:"typescript"`
	Rules          []jsontext.Value  `json:"rules"`
	Personas       []jsontext.Value  `json:"personas"`
	Questions      []jsontext.Value  `json:"questions"`
	Reviews        string            `json:"reviews"`
	GitHubCache    string            `json:"github_cache"`
	SARIF          []string          `json:"sarif"`
	Limits         map[string]any    `json:"limits"`
	DemoUpstream   string            `json:"demo_upstream"`
	Ranking        jsontext.Value    `json:"ranking"`
}

type snapshotEntry struct {
	Label          string `json:"label"`
	Ref            string `json:"ref"`
	Before         string `json:"before"`
	Commit         string `json:"commit"`
	DaysBeforeHead *int   `json:"days_before_head"`
	Key            *bool  `json:"key"`
}

type sourceRootEntry struct {
	Path     string  `json:"path"`
	Language string  `json:"language"`
	Role     *string `json:"role"`
}

type moduleEntry struct {
	Pattern string  `json:"pattern"`
	Name    *string `json:"name"`
	Group   string  `json:"group"`
}

// Repo loads the configuration of a repository. A name with a file extension is the path of a repo file, any other
// one is a file in the configuration folder.
func (d Dirs) Repo(nameOrPath string) (*Repo, error) {
	path := nameOrPath
	if filepath.Ext(strings.TrimLeft(filepath.Base(path), ".")) == "" {
		path = filepath.Join(d.Config, "repos", nameOrPath+".yaml")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the repo file: %w", err)
	}
	repo, err := d.ParseRepo(data)
	if err != nil {
		return nil, fmt.Errorf("repo file %s: %w", path, err)
	}
	return repo, nil
}

// ParseRepo reads the text of a repo file.
func (d Dirs) ParseRepo(data []byte) (*Repo, error) {
	fields, err := parseYAML(data)
	if err != nil {
		return nil, err
	}
	file, err := decode(fields, repoFile{
		DefaultRef: "HEAD", HistorySince: "2023-01-01", Cutoff: "2025-03-01",
		Compare: [][]string{{"t0", "head"}}, Languages: []string{"java"},
	})
	if err != nil {
		return nil, err
	}
	if err := file.validate(); err != nil {
		return nil, err
	}
	return d.resolve(&file)
}

var repoName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func (f *repoFile) validate() error {
	var errs []error
	if !repoName.MatchString(f.Name) {
		errs = append(errs, fmt.Errorf("name: %q is not a plain folder name", f.Name))
	}
	if f.Path == nil {
		errs = append(errs, errors.New("path is missing"))
	}
	for i, snapshot := range f.Snapshots {
		if snapshot.Label == "" {
			errs = append(errs, fmt.Errorf("snapshots[%d]: label is missing", i))
		}
	}
	for i, root := range f.SourceRoots {
		if root.Path == "" || root.Language == "" {
			errs = append(errs, fmt.Errorf("source_roots[%d]: path or language is missing", i))
		}
	}
	for i, module := range f.Modules {
		if module.Pattern == "" {
			errs = append(errs, fmt.Errorf("modules[%d]: pattern is missing", i))
		}
	}
	errs = append(errs, objects("rules", f.Rules), objects("personas", f.Personas), objects("questions", f.Questions))
	return errors.Join(errs...)
}

func (d Dirs) resolve(f *repoFile) (*Repo, error) {
	repo := &Repo{
		Name: f.Name, DisplayName: f.DisplayName, Path: d.expand(*f.Path), GitHub: f.GitHub, DefaultRef: f.DefaultRef,
		HistorySince: f.HistorySince, Cutoff: f.Cutoff, QuarterlySince: f.QuarterlySince, DailyLight: f.DailyLight,
		Compare: f.Compare, Rules: f.Rules, Personas: f.Personas, Questions: f.Questions, DemoUpstream: f.DemoUpstream,
		GitHubCache: filepath.Join(d.Data, "github-cache", f.Name),
		ReviewLog:   filepath.Join(d.Data, "reviews", f.Name+".jsonl"),
		SARIF:       []string{filepath.Join(d.Data, "sarif", f.Name+".sarif")},
	}
	if repo.DisplayName == "" {
		repo.DisplayName = repo.Name
	}
	if f.GitHubCache != "" {
		repo.GitHubCache = d.expand(f.GitHubCache)
	}
	if f.Reviews != "" {
		repo.ReviewLog = d.expand(f.Reviews)
	}
	if len(f.SARIF) > 0 {
		repo.SARIF = d.reports(f.SARIF)
	}
	for _, s := range f.Snapshots {
		repo.Snapshots = append(repo.Snapshots, Snapshot{
			Label: s.Label, Commit: s.Commit, Before: s.Before, DaysBeforeHead: s.DaysBeforeHead, Ref: s.Ref,
			Light: s.Key != nil && !*s.Key,
		})
	}
	var err error
	if repo.Layout, err = NewLayout(f.moduleMap()); err != nil {
		return nil, err
	}
	if repo.Limits, err = decode(f.Limits, defaultLimits()); err != nil {
		return nil, fmt.Errorf("limits: %w", err)
	}
	if repo.Ranking, err = d.ranking(f.Ranking); err != nil {
		return nil, err
	}
	if len(repo.Personas) == 0 {
		if repo.Personas, err = d.Personas(); err != nil {
			return nil, err
		}
	}
	return repo, nil
}

// reports resolves the paths of scanner reports, relative ones from the project root.
func (d Dirs) reports(paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		path = d.expand(path)
		if !filepath.IsAbs(path) {
			path = filepath.Join(d.Root, path)
		}
		out = append(out, path)
	}
	slices.Sort(out)
	return out
}

func (f *repoFile) moduleMap() kind.ModuleMap {
	m := kind.ModuleMap{
		Languages: f.Languages, Exclude: f.Exclude, Generated: f.Generated, TestPatterns: f.TestPatterns,
		TypeScript: f.TypeScript,
	}
	for _, entry := range f.Modules {
		m.Patterns = append(m.Patterns, kind.ModulePattern{
			Pattern: entry.Pattern, Name: valueOr(entry.Name, "{module}"), Group: entry.Group,
		})
	}
	for _, entry := range f.SourceRoots {
		m.SourceRoots = append(m.SourceRoots, kind.SourceRoot{
			Path: entry.Path, Language: entry.Language, Role: valueOr(entry.Role, RoleProduction),
		})
	}
	return m
}

func valueOr(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

// Personas are the shared reader roles of config/personas.yaml.
func (d Dirs) Personas() ([]jsontext.Value, error) {
	path := filepath.Join(d.Config, "personas.yaml")
	file, err := ReadYAML(path, struct {
		Personas []jsontext.Value `json:"personas"`
	}{})
	if err != nil {
		return nil, err
	}
	if err := objects("personas", file.Personas); err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return file.Personas, nil
}
