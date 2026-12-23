package news

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// capGroup is what one cap covers: a detector, and for detector.rules one rule, since it writes up to the cap per rule.
type capGroup struct {
	detector, rule string
}

// groupOf reads the rule from the key of the finding: "rule_violation:<rule>|<source>|<target>".
func groupOf(detector, key string) capGroup {
	key, isRule := strings.CutPrefix(key, ruleKeyPrefix)
	if detector != kind.DetectorRuleViolation || !isRule {
		return capGroup{detector: detector}
	}
	rule, _, _ := strings.Cut(key, "|")
	return capGroup{detector: detector, rule: rule}
}

func compareGroups(a, b capGroup) int {
	return cmp.Or(cmp.Compare(a.detector, b.detector), cmp.Compare(a.rule, b.rule))
}

// notCompared reports whether a detector is left out: cycles are keyed by their member list, so one new member makes a "new"
// finding. The candidate about the structure covers them.
func notCompared(detector string) bool {
	return detector == kind.DetectorFileCycle || detector == kind.DetectorModuleCycle
}

type rankedFinding = thinker.Note[kind.FindingRanked]

// findings names single findings that are new or gone. It never states their number: it is capped per detector.
//
// A key that is missing at one snapshot says something only when the thinker that wrote the finding also wrote findings at
// that snapshot (docs/adr/0189). The scanner import, for example, looks at the newest snapshot only, so none of its
// findings is new.
//
// A detector at its cap at one snapshot may have dropped there what looks new or gone, so it is left out. The cap is the one
// it ran with at that snapshot, and no recorded cap counts as the cap, as in rank.score. A rule is left out on its own.
func (f *facts) findings(ctx context.Context) ([]kind.NewsCandidate, error) {
	caps, err := f.rc.Board.FindingCaps(ctx, f.ends[:])
	if err != nil {
		return nil, err
	}
	sides := f.comparableFindings()
	full := f.groupsAtCap(caps)
	groups := make(map[capGroup]bool) // group -> it can be compared
	for _, side := range sides {
		for _, n := range side {
			group := groupOf(n.Payload.Detector, n.Payload.FindingKey)
			groups[group] = !full[group] && !notCompared(group.detector)
		}
	}
	var byKey [2]map[string]rankedFinding
	for i, side := range sides {
		byKey[i] = make(map[string]rankedFinding)
		for _, n := range side {
			if groups[groupOf(n.Payload.Detector, n.Payload.FindingKey)] {
				byKey[i][n.Payload.FindingKey] = n
			}
		}
	}
	added := findingEntries(byKey[1], byKey[0], func(rank int) string { return fmt.Sprintf("New; rank %d now", rank) })
	gone := findingEntries(byKey[0], byKey[1], func(rank int) string { return fmt.Sprintf("Gone; it was rank %d on %s", rank, f.then) })
	if len(added) == 0 && len(gone) == 0 {
		return nil, nil
	}
	var compared, left []capGroup
	for group, comparable := range groups {
		switch {
		case comparable:
			compared = append(compared, group)
		case full[group]:
			left = append(left, group)
		}
	}
	slices.SortFunc(left, compareGroups)
	return []kind.NewsCandidate{newCandidate(kind.NewsCandidate{
		Type: kind.NewsFindings, Tier: 3, Roles: []string{roleEngineer}, Unusual: true, Value: new(float64(len(added))), Unit: "findings",
		Title: fmt.Sprintf("%s new since %s, %d %s gone",
			countOf(len(added), "finding is", "findings are"), f.then, len(gone), isOrAre(len(gone))),
		Facts: append([]string{comparedText(compared)}, f.leftOutText(left, caps)...), Entries: slices.Concat(added, gone),
	}, maxEntries)}, nil
}

// comparableFindings returns the analysed findings of each snapshot whose thinker wrote findings at both.
func (f *facts) comparableFindings() [2][]rankedFinding {
	writer := make(map[string]string, len(f.candidates)) // finding -> thinker
	for _, n := range f.candidates {
		writer[n.ID] = n.Thinker
	}
	var sides [2][]rankedFinding
	var wrote [2]map[string]bool
	for i, side := range f.ranked {
		wrote[i] = make(map[string]bool)
		for _, n := range side {
			if n.Payload.AnalysisStatus == kind.Analysed {
				sides[i] = append(sides[i], n)
				wrote[i][writer[n.Payload.Finding]] = true
			}
		}
	}
	for i := range sides {
		sides[i] = slices.DeleteFunc(sides[i], func(n rankedFinding) bool { return !wrote[1-i][writer[n.Payload.Finding]] })
	}
	return sides
}

// groupsAtCap returns the groups that reached the cap at one of the two snapshots. It counts the candidates, as the cap
// does.
func (f *facts) groupsAtCap(caps map[string]map[string]*int) map[capGroup]bool {
	full := make(map[capGroup]bool)
	for _, frame := range f.ends {
		written := make(map[capGroup]int)
		for _, n := range f.candidates {
			if n.Frame == frame {
				written[groupOf(n.Payload.Detector, n.FindingKey)]++
			}
		}
		for group, findings := range written {
			if limit := caps[frame][group.detector]; limit == nil || findings >= *limit {
				full[group] = true
			}
		}
	}
	return full
}

// findingEntries returns the findings that are in one snapshot and not in the other, by rank.
func findingEntries(in, notIn map[string]rankedFinding, detail func(rank int) string) []kind.NewsEntry {
	var found []rankedFinding
	for key, n := range in {
		if _, both := notIn[key]; !both {
			found = append(found, n)
		}
	}
	slices.SortFunc(found, func(a, b rankedFinding) int {
		return cmp.Or(cmp.Compare(a.Payload.Rank, b.Payload.Rank), cmp.Compare(a.ID, b.ID))
	})
	entries := make([]kind.NewsEntry, len(found))
	for i, n := range found {
		about := n.Subjects[0]
		if at := slices.IndexFunc(n.Subjects, func(s note.Subject) bool { return s.Type == "file" || s.Type == "module" }); at > 0 {
			about = n.Subjects[at]
		}
		entries[i] = kind.NewsEntry{
			Ref: about.Type + ":" + about.Ref, Note: &n.ID, Title: n.Payload.Title, Labels: []string{n.Payload.Detector},
			Modules: n.Refs("module"), Detail: detail(n.Payload.Rank),
		}
	}
	return entries
}

func comparedText(groups []capGroup) string {
	names := make(map[string]bool)
	for _, group := range groups {
		names[group.detector] = true
	}
	return fmt.Sprintf("%s compared: %s", count(len(names), "detector"), strings.Join(slices.Sorted(maps.Keys(names)), ", "))
}

// leftOutText names the groups at the cap, and the cap when it was the same everywhere.
func (f *facts) leftOutText(groups []capGroup, caps map[string]map[string]*int) []string {
	if len(groups) == 0 {
		return nil
	}
	limits := make(map[int]bool)
	per := "per detector"
	names := make([]string, len(groups))
	for i, group := range groups {
		for _, frame := range f.ends {
			if limit := caps[frame][group.detector]; limit != nil {
				limits[*limit] = true
			}
		}
		names[i] = group.detector
		if group.rule != "" {
			per = "per detector and rule"
			names[i] += " for the rule " + group.rule
		}
	}
	of := ""
	if len(limits) == 1 {
		for limit := range limits {
			of = " of " + count(limit, "finding")
		}
	}
	return []string{fmt.Sprintf("Not compared, at the limit%s %s: %s", of, per, strings.Join(names, ", "))}
}
