package kind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

// HistoryChurn says how often the files of a snapshot changed. The rows are in the attachment, a ChurnTable.
type HistoryChurn struct {
	WindowFrom            string `json:"window_from" kind:"required"`
	WindowTo              string `json:"window_to" kind:"required"`
	Commits               int    `json:"commits" kind:"required"`
	Files                 int    `json:"files" kind:"required"`
	Commit                string `json:"commit" kind:"extra"`
	Files12M              int    `json:"files_12m" kind:"extra"`
	CutCommits            int    `json:"cut_commits" kind:"extra"` // commits whose file list was cut at 300 files
	FilesWithEarlierPaths int    `json:"files_with_earlier_paths" kind:"extra"`
}

// ChurnTable is the attachment of a history.churn note. Only files that exist in the snapshot have a row. The
// modules count the commits that touched their production code, at the current or an earlier path.
type ChurnTable struct {
	Files   map[string]FileChurn   `json:"files"`
	Modules map[string]ModuleChurn `json:"modules"`
}

// FileChurn counts the changes of one file. A rename is followed: the row also counts the commits to the earlier
// paths of the file.
type FileChurn struct {
	Commits           int      `json:"commits"`     // in the window
	Commits12M        int      `json:"commits_12m"` // in the twelve months before the snapshot
	Added             int      `json:"added"`
	Deleted           int      `json:"deleted"`
	Authors           int      `json:"authors"`
	LastChange        string   `json:"last_change"`
	EarlierPaths      []string `json:"earlier_paths,omitzero"`       // those with a counted commit, absent without one
	Commits12MEarlier *int     `json:"commits_12m_earlier,omitzero"` // the part of Commits12M at the earlier paths
}

// ModuleChurn counts the commits that touched one module.
type ModuleChurn struct {
	Commits    int `json:"commits"`
	Commits12M int `json:"commits_12m"`
}

// HistoryCochange says which files change together. The pairs are in the attachment, a CochangeTable.
//
// Commits with more than MaxFiles files do not count, and only production source files do.
type HistoryCochange struct {
	WindowFrom string `json:"window_from" kind:"required"`
	WindowTo   string `json:"window_to" kind:"required"`
	Pairs      int    `json:"pairs" kind:"required"`
	MinShared  int    `json:"min_shared" kind:"required"`
	Commit     string `json:"commit" kind:"extra"`
	PairsFound int    `json:"pairs_found" kind:"extra"` // before the cap
	Capped     bool   `json:"capped" kind:"extra"`
	MaxFiles   int    `json:"max_files" kind:"extra"` // the limit in use
}

// CochangeTable is the attachment of a history.cochange note: at most the 5000 strongest pairs, sorted by path.
type CochangeTable struct {
	Pairs []CochangePair `json:"pairs"`
}

// CochangePair is two files, A before B, with the commits that changed both. Share is that number by the commits
// of the less often changed file. It is stored as a list of four values.
type CochangePair struct {
	A, B   string
	Shared int
	Share  float64
}

// MarshalJSONTo writes the pair as a list.
func (p CochangePair) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, []any{p.A, p.B, p.Shared, p.Share})
}

// UnmarshalJSONFrom reads the list form of a pair.
func (p *CochangePair) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return decodeTuple(dec, &p.A, &p.B, &p.Shared, &p.Share)
}

// FileStat is a file with its added and deleted lines. It is stored as a list of three values.
type FileStat struct {
	Path           string
	Added, Deleted int
}

// MarshalJSONTo writes the file as a list.
func (s FileStat) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, []any{s.Path, s.Added, s.Deleted})
}

// UnmarshalJSONFrom reads the list form of a file.
func (s *FileStat) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	return decodeTuple(dec, &s.Path, &s.Added, &s.Deleted)
}

// decodeTuple reads a list with exactly one value per target.
func decodeTuple(dec *jsontext.Decoder, targets ...any) error {
	var values []jsontext.Value
	if err := json.UnmarshalDecode(dec, &values); err != nil {
		return err
	}
	if len(values) != len(targets) {
		return fmt.Errorf("a list of %d values, want %d", len(values), len(targets))
	}
	for i, target := range targets {
		if err := json.Unmarshal(values[i], target); err != nil {
			return fmt.Errorf("value %d of the list: %w", i, err)
		}
	}
	return nil
}

// HistoryOwnership says who changes which file. The rows are in the attachment, an OwnershipTable.
type HistoryOwnership struct {
	WindowFrom         string `json:"window_from" kind:"required"`
	WindowTo           string `json:"window_to" kind:"required"`
	Files              int    `json:"files" kind:"required"`
	Commit             string `json:"commit" kind:"extra"`
	Authors            int    `json:"authors" kind:"extra"` // in the window
	FilesWithOneAuthor int    `json:"files_with_one_author" kind:"extra"`
	FollowsRenames     bool   `json:"follows_renames" kind:"extra"`
}

// OwnershipTable is the attachment of a history.ownership note.
type OwnershipTable struct {
	Files map[string]FileOwnership `json:"files"`
}

// FileOwnership names the author with the most commits to a file. Author keys with the same most-used name are
// one author, and the commits to the earlier paths of a file count.
type FileOwnership struct {
	Authors      int     `json:"authors"`
	TopAuthor    string  `json:"top_author"`
	TopAuthorKey string  `json:"top_author_key"` // an e-mail hash
	TopCommits   int     `json:"top_commits"`
	Commits      int     `json:"commits"`
	TopShare     float64 `json:"top_share"`
	FirstChange  string  `json:"first_change"` // the first counted change in the window, at any of its paths
}

// MetricValue is one measured value.
//
// Scope "module" has the module as subject and the number in Value: module.fan_in, module.fan_out,
// module.instability, module.loc, module.files, module.in_cycle, module.complexity, module.churn_12m.
//
// Scope "repo" has the repository as subject: repo.modules, repo.module_edges, repo.cross_module_refs,
// repo.cycle_count, repo.file_cycle_count, repo.resolution_rate, repo.files, repo.loc.
//
// Scope "file_table" is one note per metric with a MetricRows as attachment, for production files only, and Value
// is the number of rows: file.fan_in, file.reach, file.complexity, file.loc, file.churn_12m, file.hotspot.
type MetricValue struct {
	Metric  string        `json:"metric" kind:"required"`
	Scope   string        `json:"scope" kind:"required" enum:"module|repo|file_table"`
	Value   *float64      `json:"value"`
	Unit    string        `json:"unit"`
	Details MetricDetails `json:"details" kind:"free"`
	Commit  string        `json:"commit" kind:"extra"`
}

// MetricDetails is what some metrics state next to their value. A field is nil for all others.
type MetricDetails struct {
	Ca                      *int  `json:"ca,omitzero"` // module.instability: incoming dependencies
	Ce                      *int  `json:"ce,omitzero"` // module.instability: outgoing dependencies
	Defined                 *bool `json:"defined,omitzero"`
	Sizes                   []int `json:"sizes,omitzero"` // repo.cycle_count, repo.file_cycle_count: the largest first
	UnmappedProductionFiles *int  `json:"unmapped_production_files,omitzero"`

	// Set for metrics of plugins only. For its own metrics Checky has this in code.
	Label       string `json:"label,omitzero"`
	Rising      string `json:"rising,omitzero"`       // Worse or Better: what a higher value means. "": neither
	Ratio       bool   `json:"ratio,omitzero"`        // the values of the modules do not add up
	NotCompared bool   `json:"not_compared,omitzero"` // it gets no drift items
}

// MetricRows is the attachment of a metric.value note with scope file_table: path -> value.
type MetricRows struct {
	Rows map[string]float64 `json:"rows"`
}

func historySpecs() []*Spec {
	return []*Spec{
		define[HistoryChurn](Spec{
			Kind: "history.churn", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 2,
			Description: "How often each file changed.",
		}),
		define[HistoryCochange](Spec{
			Kind: "history.cochange", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 2,
			Description: "Files that change together.",
		}),
		define[HistoryOwnership](Spec{
			Kind: "history.ownership", Audience: Public, Levels: []int{1}, TimeModel: State, Stage: 2,
			Description: "Who changes which file.",
		}),
		define[MetricValue](Spec{
			Kind: "metric.value", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 2,
			Description: "One metric of a module, the repo or all files.",
		}),
	}
}
