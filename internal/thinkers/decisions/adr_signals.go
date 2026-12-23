package decisions

import (
	"context"
	"regexp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// buildFile is a fixed list of file names that stands for "build files". A setting per repository can replace it when a
// build system is missed.
var buildFile = regexp.MustCompile(`(?:^|/)(?:pom\.xml|build\.gradle(?:\.kts)?|settings\.gradle(?:\.kts)?|gradle\.properties` +
	`|libs\.versions\.toml|package\.json|angular\.json|tsconfig[^/]*\.json|webpack[^/]*\.[cm]?js|vite\.config\.[cm]?[jt]s` +
	`|Dockerfile[^/]*|docker-compose[^/]*\.ya?ml|requirements[^/]*\.txt|pyproject\.toml|setup\.py|go\.mod|Cargo\.toml` +
	`|Makefile|CMakeLists\.txt|build\.xml|build\.sbt|Gemfile)$`)

// signals measures two things per change, without a model: did it move the module graph, did it touch build files.
type signals struct {
	paths map[string][]string // commit -> the files it changed
	steps []stepSignals
}

// stepSignals is where the module graph changed in one step.
type stepSignals struct {
	start, end string
	files      map[string]bool    // with a new import between modules
	edges      map[[2]string]bool // that appeared or went away, from and to
}

// commitPaths is the part of a git.commit that the signals need.
type commitPaths struct {
	SHA   string `json:"sha"`
	Files []struct {
		Path string `json:"path"`
	} `json:"files"`
}

// readSignals reads the commits, which are many: only a run that asks something needs them.
func (r *retro) readSignals(ctx context.Context) (*signals, error) {
	notes, err := r.rc.RawInputs(ctx, "git.commit")
	if err != nil {
		return nil, err
	}
	commits, err := thinker.AllAs[commitPaths](notes)
	if err != nil {
		return nil, err
	}
	return newSignals(r.compared, r.items, commits), nil
}

func newSignals(steps []note.Frame, items map[string][]thinker.Note[kind.DriftItem], commits []thinker.Note[commitPaths]) *signals {
	s := &signals{paths: make(map[string][]string, len(commits))}
	for _, commit := range commits {
		paths := make([]string, len(commit.Payload.Files))
		for i, file := range commit.Payload.Files {
			paths[i] = file.Path
		}
		s.paths[commit.Payload.SHA] = paths
	}
	for _, frame := range steps {
		step := stepSignals{start: frame.DateFrom, end: frame.Date, files: make(map[string]bool), edges: make(map[[2]string]bool)}
		for _, item := range items[frame.Key] {
			for _, location := range item.Payload.Locations {
				if location.Path != "" {
					step.files[location.Path] = true
				}
			}
			m := item.Payload.Measures
			if (item.Payload.Type == kind.DriftNewUsage || item.Payload.Type == kind.DriftEdgeRemoved) && m.Src != "" && m.Dst != "" {
				step.edges[[2]string{m.Src, m.Dst}] = true
			}
		}
		s.steps = append(s.steps, step)
	}
	return s
}

// measured is what the signals say about one change.
type measured struct {
	// MovedGraph: the change was merged in a step between two snapshots and it changed a file with a new import between
	// modules of that step, or it touched both modules of an edge that appeared or went away in it. nil when the change
	// was merged outside every compared step: there is no graph to compare, so nothing is measured.
	MovedGraph *bool `json:"moved_graph"`
	BuildFiles bool  `json:"build_files"`
}

func (s *signals) of(change pastChange) measured {
	var m measured
	modules := make(map[string]bool)
	for _, module := range change.Payload.Modules {
		modules[module] = true
	}
	for _, step := range s.steps {
		if change.merged <= step.start || change.merged > step.end {
			continue
		}
		moved := m.MovedGraph != nil && *m.MovedGraph
		m.MovedGraph = new(moved || s.touches(change, step.files) || step.connects(modules))
	}
	for _, sha := range change.Payload.Commits {
		for _, path := range s.paths[sha] {
			m.BuildFiles = m.BuildFiles || buildFile.MatchString(path)
		}
	}
	return m
}

func (s *signals) touches(change pastChange, files map[string]bool) bool {
	for _, sha := range change.Payload.Commits {
		for _, path := range s.paths[sha] {
			if files[path] {
				return true
			}
		}
	}
	return false
}

func (s stepSignals) connects(modules map[string]bool) bool {
	for edge := range s.edges {
		if modules[edge[0]] && modules[edge[1]] {
			return true
		}
	}
	return false
}
