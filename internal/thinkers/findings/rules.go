package findings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
)

const (
	maxRulePlaces = 10 // locations and target files of a violation
	maxRuleFiles  = 20
)

// detectorRules checks the dependency graph of a snapshot against the rules the repository states.
//
//   - allowed_access: other modules may use a module only through the listed sub-packages. Every production edge between
//     two files under modules_under whose target file lies outside these sub-packages of its module is a violation. Not
//     checked: targets in a module of exempt_modules (the module has no such rule) and target classes on the ignore list
//     of their module. This follows the architecture test of Artemis, which looks at the target only.
//   - forbidden_dependency: every production edge from a file of the module "from" to a file of the module "to".
//
// One finding per rule, source module and target module. The check works on the imports the resolver found, not on
// bytecode. Edges the resolver marked as heuristic count and are named as such. The subject starts with the source module,
// so rank.score takes reach and activity from the modules, and the measures count the violating imports only, so the
// confidence of the ranking is the share of them the resolver found through an import.
//
// At most max_candidates_per_detector findings are written per rule and snapshot, the largest first. The true numbers
// stand in one rule.check note per checked rule and snapshot (docs/adr/0155).
//
// A rule can rest on a decision: it names one in the field adr, or its source_path is the file of a decision. Such a rule
// is checked only while a decision with origin "documented" or "confirmed" stands behind it that is neither superseded nor
// rejected. A derived decision is a draft and never causes a violation (docs/adr/0061).
type detectorRules struct{}

func (detectorRules) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.rules", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 3,
		Frame:    note.SnapshotFrame,
		Consumes: slices.Concat(thinker.Needs("code.dependency_graph", "rule"), thinker.Optional("adr")),
		Produces: []string{"finding.candidate", "rule.check"},
	}
}

func (detectorRules) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return map[string]int{"cap": rc.Repo.Limits.MaxCandidatesPerDetector}, nil
}

func (detectorRules) Run(ctx context.Context, rc *thinker.Run) error {
	graphNote, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
	if err != nil || graphNote == nil {
		return err
	}
	graph, err := rc.Attachment[kind.FileGraph](graphNote.Note)
	if err != nil {
		return err
	}
	decisions, err := rc.Inputs[kind.ADR](ctx, "adr")
	if err != nil {
		return err
	}
	rules, err := rc.Inputs[kind.Rule](ctx, "rule")
	if err != nil {
		return err
	}
	slices.SortStableFunc(rules, func(a, b thinker.Note[kind.Rule]) int { return strings.Compare(a.Payload.RuleID, b.Payload.RuleID) })
	for _, rule := range rules {
		check := ruleCheck{rc: rc, graph: graphNote.ID, rule: rule}
		var found map[depgraph.Pair][]depgraph.Edge
		switch rule.Payload.Type {
		case kind.RuleAllowedAccess:
			found = accessViolations(graph, rule.Payload.Params)
		case kind.RuleForbiddenDependency:
			found = forbiddenEdges(graph, rule.Payload.Params)
		default:
			rc.Reject(note.Rejection{
				What: "rule", Reason: fmt.Sprintf("rule %s has the unknown type %s", rule.Payload.RuleID, rule.Payload.Type),
				Kind: "rule", Summary: rule.Summary,
			})
			continue
		}
		var binding bool
		if binding, check.decision = decisionBehind(rule.Payload, decisions); !binding {
			rc.Logf("rule %s is not checked: no documented or confirmed decision stands behind it", rule.Payload.RuleID)
			continue
		}
		if err := check.write(found); err != nil {
			return err
		}
	}
	return nil
}

// accessViolations returns the edges that enter a module outside its allowed sub-packages.
func accessViolations(graph kind.FileGraph, params kind.RuleParams) map[depgraph.Pair][]depgraph.Edge {
	prefix := strings.TrimRight(params.ModulesUnder, "/") + "/"
	exempt := make([]bool, len(graph.Modules))
	ignored := make([][]string, len(graph.Modules))
	for i, module := range graph.Modules {
		exempt[i] = slices.Contains(params.ExemptModules, module)
		ignored[i] = ignoredPaths(params.Ignored[module])
	}
	found := make(map[depgraph.Pair][]depgraph.Edge)
	for _, e := range graph.Edges {
		a, b := graph.FileModule[e.Src()], graph.FileModule[e.Dst()]
		if a < 0 || b < 0 || a == b || exempt[b] {
			continue
		}
		source, target := graph.Files[e.Src()], graph.Files[e.Dst()]
		inside, below := strings.CutPrefix(target, prefix)
		if !below || !strings.HasPrefix(source, prefix) {
			continue
		}
		parts := strings.Split(inside, "/") // module folder, sub-package, ..., file
		if len(parts) > 2 && slices.Contains(params.AllowedSubpackages, parts[1]) {
			continue
		}
		if slices.ContainsFunc(ignored[b], func(ending string) bool { return strings.HasSuffix(target, "/"+ending) }) {
			continue
		}
		pair := depgraph.Pair{Src: graph.Modules[a], Dst: graph.Modules[b]}
		found[pair] = append(found[pair], depgraph.Edge{Src: source, Dst: target, Line: e.Line(), Heuristic: e.Heuristic()})
	}
	return found
}

// ignoredPaths returns the path endings of the files that hold the given classes, sorted. A nested class lives in the file
// of its outer class.
func ignoredPaths(classes []string) []string {
	var paths []string
	for _, name := range classes {
		parts := strings.Split(name, ".")
		for {
			paths = append(paths, strings.Join(parts, "/")+".java")
			if len(parts) < 2 {
				break
			}
			if first, _ := utf8.DecodeRuneInString(parts[len(parts)-2]); !unicode.IsUpper(first) {
				break
			}
			parts = parts[:len(parts)-1]
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// forbiddenEdges returns the edges between the two modules of the rule, an empty map when there is none.
func forbiddenEdges(graph kind.FileGraph, params kind.RuleParams) map[depgraph.Pair][]depgraph.Edge {
	a, b := slices.Index(graph.Modules, params.From), slices.Index(graph.Modules, params.To)
	found := make(map[depgraph.Pair][]depgraph.Edge)
	if a < 0 || b < 0 {
		return found
	}
	pair := depgraph.Pair{Src: params.From, Dst: params.To}
	for _, e := range graph.Edges {
		if graph.FileModule[e.Src()] == a && graph.FileModule[e.Dst()] == b {
			found[pair] = append(found[pair], depgraph.Edge{
				Src: graph.Files[e.Src()], Dst: graph.Files[e.Dst()], Line: e.Line(), Heuristic: e.Heuristic(),
			})
		}
	}
	return found
}

// decisionBehind reports whether a rule may cause a violation, and the decision in force behind it, nil without one.
func decisionBehind(rule kind.Rule, decisions []thinker.Note[kind.ADR]) (binding bool, inForce *thinker.Note[kind.ADR]) {
	named := rule.ADR != nil && *rule.ADR != ""
	filed := rule.SourcePath != nil && *rule.SourcePath != ""
	known := false
	for i, d := range decisions {
		byID := named && d.Payload.ADRID == *rule.ADR
		byPath := filed && d.Payload.Path != nil && *d.Payload.Path == *rule.SourcePath
		if !byID && !byPath {
			continue
		}
		known = true
		if (d.Payload.Origin == "documented" || d.Payload.Origin == "confirmed") &&
			d.Payload.ADRStatus != "superseded" && d.Payload.ADRStatus != "rejected" {
			return true, &decisions[i]
		}
	}
	return !named && !known, nil
}

// ruleCheck writes what the check of one rule found at one snapshot.
type ruleCheck struct {
	rc       *thinker.Run
	graph    string // id of the note
	rule     thinker.Note[kind.Rule]
	decision *thinker.Note[kind.ADR] // nil: the rule names none
}

func (c ruleCheck) write(found map[depgraph.Pair][]depgraph.Edge) error {
	pairs := slices.SortedFunc(maps.Keys(found), func(a, b depgraph.Pair) int {
		return cmp.Or(cmp.Compare(len(found[b]), len(found[a])), a.Compare(b))
	})
	violations := 0
	for _, edges := range found {
		violations += len(edges)
	}
	limit := c.rc.Repo.Limits.MaxCandidatesPerDetector
	cut := ""
	if len(pairs) > limit {
		cut = fmt.Sprintf(", the %d largest are written", limit)
	}
	c.rc.Logf("rule %s at %s: %d module pairs with %d imports%s", c.rule.Payload.RuleID, c.rc.Frame.Label, len(pairs), violations, cut)
	if err := c.writeNumbers(violations, len(pairs), min(len(pairs), limit)); err != nil {
		return err
	}
	for _, pair := range pairs[:min(len(pairs), limit)] {
		edges := slices.SortedFunc(slices.Values(found[pair]), func(a, b depgraph.Edge) int {
			return cmp.Or(cmp.Compare(depgraph.Heuristics([]depgraph.Edge{a}), depgraph.Heuristics([]depgraph.Edge{b})),
				strings.Compare(a.Src, b.Src), cmp.Compare(a.Line, b.Line), strings.Compare(a.Dst, b.Dst))
		})
		if err := c.writeFinding(pair, edges); err != nil {
			return err
		}
	}
	return nil
}

func (c ruleCheck) sources() thinker.EmitOption {
	if c.decision == nil {
		return thinker.From(c.graph, c.rule.ID)
	}
	return thinker.From(c.graph, c.rule.ID, c.decision.ID)
}

// writeNumbers states the true numbers of the rule, also when the cap cut the findings or there are none.
func (c ruleCheck) writeNumbers(violations, pairs, written int) error {
	id, label := c.rule.Payload.RuleID, c.rc.Frame.Label
	summary := fmt.Sprintf("At %s no import breaks the rule %s.", label, id)
	if pairs > 0 {
		summary = fmt.Sprintf("At %s %s in %s %s the rule %s", label, textutil.Count(violations, "import"),
			textutil.Count(pairs, "module pair"), textutil.Plural(violations, "breaks", "break"), id)
		if written < pairs {
			summary += fmt.Sprintf("; the %d largest pairs are findings", written)
		}
		summary += "."
	}
	_, err := c.rc.Emit(c.rc.Draft("rule.check", summary, kind.RuleCheck{
		RuleID: id, Violations: violations, ModulePairs: pairs, FindingsWritten: written, Commit: c.rc.Frame.Commit,
	}, note.About("rule", id), note.About("repo", c.rc.Repo.Name)), c.sources())
	return err
}

func (c ruleCheck) writeFinding(pair depgraph.Pair, edges []depgraph.Edge) error {
	rule := c.rule.Payload
	targets := make(map[string]int)
	var sources []string
	for _, edge := range edges {
		targets[edge.Dst]++
		sources = append(sources, edge.Src)
	}
	slices.Sort(sources)
	sources = slices.Compact(sources)
	heuristic := depgraph.Heuristics(edges)
	title, summary := c.texts(pair, len(edges), len(sources), heuristic)
	details := kind.RuleViolationDetails{
		RuleID: rule.RuleID, RuleType: rule.Type, RuleTitle: rule.Title, Approximation: rule.Approximation, Targets: mostUsed(targets),
	}
	if c.decision != nil {
		details.Decision = &c.decision.Payload.ADRID
	}
	draft := c.rc.Draft("finding.candidate", summary, kind.FindingCandidate{
		Detector: kind.DetectorRuleViolation, Category: kind.CategoryArchitecture, Title: title, AnalysisStatus: kind.Analysed,
		Measures: kind.ObjectOf(kind.RuleViolationMeasures{
			Edges: len(edges), Files: len(sources), TargetFiles: len(targets), HeuristicEdges: heuristic,
			HeuristicShare: textutil.Round(float64(heuristic)/float64(len(edges)), 4), FileEdges: len(edges), HeuristicFileEdges: heuristic,
		}),
		Locations: ruleLocations(edges), GraphSelectors: []string{pair.Selector()}, Modules: []string{pair.Src, pair.Dst},
		Files: sources[:min(maxRuleFiles, len(sources))], Details: kind.ObjectOf(details), Commit: c.rc.Frame.Commit,
	}, note.About("module", pair.Src), note.About("module", pair.Dst), note.About("rule", rule.RuleID))
	draft.FindingKey = fmt.Sprintf("rule_violation:%s|%s|%s", rule.RuleID, pair.Src, pair.Dst)
	n, err := c.rc.Emit(draft, c.sources())
	if err != nil || n == nil {
		return err
	}
	c.rc.Relate(note.Relation{Src: n.ID, Dst: c.rule.ID, Type: note.Violates})
	if c.decision != nil {
		c.rc.Relate(note.Relation{Src: n.ID, Dst: c.decision.ID, Type: note.Violates})
	}
	c.rc.Relate(note.Relation{Src: n.ID, Dst: c.graph, Type: note.Evidence, Selector: pair.Selector()})
	return nil
}

func (c ruleCheck) texts(pair depgraph.Pair, edges, files, heuristic int) (title, summary string) {
	rule, label := c.rule.Payload, c.rc.Frame.Label
	imports := textutil.Count(edges, "import") + " in " + textutil.Count(files, "file")
	named := ""
	if heuristic > 0 {
		named = fmt.Sprintf(" (%d of them heuristic)", heuristic)
	}
	how := "the check works on imports"
	first, _, _ := strings.Cut(rule.Approximation, ". ")
	if approximation := strings.TrimRight(textutil.TrimSpace(first), "."); approximation != "" {
		how += " (" + approximation + ")"
	}
	if rule.Type == kind.RuleAllowedAccess {
		return fmt.Sprintf("%s uses %s outside its api: %s", pair.Src, pair.Dst, imports),
			fmt.Sprintf("At %s %s uses %s outside the packages %s with %s%s, against the rule %s; %s.", label, pair.Src, pair.Dst,
				textutil.Listing(rule.Params.AllowedSubpackages), imports, named, rule.RuleID, how)
	}
	return fmt.Sprintf("%s depends on %s, which the rule forbids", pair.Src, pair.Dst),
		fmt.Sprintf("At %s %s depends on %s with %s%s, which the rule %s forbids; %s.", label, pair.Src, pair.Dst, imports, named, rule.RuleID, how)
}

func ruleLocations(edges []depgraph.Edge) []kind.Location {
	var locations []kind.Location
	for _, edge := range edges[:min(maxRulePlaces, len(edges))] {
		role := "import of "
		if edge.Heuristic {
			role = "heuristic reference to "
		}
		locations = append(locations, kind.Location{Path: edge.Src, Start: edge.Line, End: edge.Line, Role: role + finding.Name(edge.Dst)})
	}
	return locations
}

// mostUsed returns the target files with the most violating imports.
func mostUsed(targets map[string]int) []kind.RuleTarget {
	var list []kind.RuleTarget
	for path, edges := range targets {
		list = append(list, kind.RuleTarget{Path: path, Edges: edges})
	}
	slices.SortFunc(list, func(a, b kind.RuleTarget) int {
		return cmp.Or(cmp.Compare(b.Edges, a.Edges), strings.Compare(a.Path, b.Path))
	})
	return list[:min(maxRulePlaces, len(list))]
}
