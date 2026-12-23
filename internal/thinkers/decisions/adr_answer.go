package decisions

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// retroAnswer is the answer of the model about one occasion.
type retroAnswer struct {
	Decisions []retroEntry `json:"decisions"`
	Features  []string     `json:"features,omitzero"` // changes that are a feature or product decision
	Repeats   []string     `json:"repeats,omitzero"`  // changes that only carry out a known decision
}

// retroEntry is one decision of an answer.
type retroEntry struct {
	Reason        string   `json:"reason"`
	Alternatives  string   `json:"alternatives"`
	ReasonSources []string `json:"reason_sources"`
	Title         string   `json:"title"`
	Kind          string   `json:"kind"`
	KindReason    string   `json:"kind_reason"`
	Context       string   `json:"context"`
	Decision      string   `json:"decision"`
	Consequences  string   `json:"consequences"`
	Sources       []string `json:"sources"`
	Continues     string   `json:"continues,omitzero"` // the id of a known decision
}

func (e retroEntry) texts() []string {
	return []string{e.Title, e.KindReason, e.Context, e.Decision, e.Reason, e.Alternatives, e.Consequences}
}

// draftEntry is an entry that can become a draft. Its lists of sources are sorted, each id once.
type draftEntry struct {
	retroEntry

	lead  *pastChange // the first change it cites, by merge date: it gives the draft its date and its id. nil: none
	cited []pastChange
}

// refusedEntry is an entry that cannot become a draft.
type refusedEntry struct {
	title, reason string
}

// verdict is what the checks make of an answer. An empty list of decisions is an answer.
type verdict struct {
	good    []draftEntry
	refused []refusedEntry
}

// draftChecker checks the answers to one request.
type draftChecker struct {
	changes []pastChange
	kinds   map[string]string // id of a note of the pack -> its kind
	refs    *evidence.Pack
}

func newDraftChecker(q *retroRequest) draftChecker {
	c := draftChecker{changes: q.changes, kinds: make(map[string]string), refs: evidence.NewDecisionPack(q.pack.notes)}
	for _, n := range q.pack.notes {
		c.kinds[n.ID] = n.Kind
	}
	return c
}

func (c draftChecker) check(answer retroAnswer) verdict {
	var v verdict
	leads := make(map[string]bool)
	for _, e := range answer.Decisions {
		entry := c.entryOf(e)
		problem := c.problem(entry)
		if problem == "" && entry.lead != nil && leads[entry.lead.ID] {
			problem = fmt.Sprintf("two decisions start from the same change %s: merge them, or cite different changes", entry.lead.ID)
		}
		if problem != "" {
			v.refused = append(v.refused, refusedEntry{e.Title, problem})
			continue
		}
		if entry.lead != nil {
			leads[entry.lead.ID] = true
		}
		v.good = append(v.good, entry)
	}
	return v
}

func (c draftChecker) entryOf(e retroEntry) draftEntry {
	e.Sources, e.ReasonSources = distinct(e.Sources), distinct(e.ReasonSources)
	entry := draftEntry{retroEntry: e}
	for _, change := range c.changes {
		if !slices.Contains(e.Sources, change.ID) {
			continue
		}
		entry.cited = append(entry.cited, change)
		if entry.lead == nil || compareMerged(change, *entry.lead) < 0 {
			entry.lead = &change
		}
	}
	return entry
}

// distinct returns the ids sorted, each once.
func distinct(ids []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(ids)))
}

// problem says why an entry cannot become a draft, or "". The last step is the check of the write gate.
func (c draftChecker) problem(e draftEntry) string {
	if len(e.Sources) == 0 {
		return "a decision names no sources"
	}
	for _, id := range distinct(slices.Concat(e.Sources, e.ReasonSources)) {
		if c.kinds[id] == "" {
			return fmt.Sprintf("cited note %s is not in the evidence pack", id)
		}
	}
	if len(c.changes) > 0 && e.lead == nil {
		return `a decision cites no note of kind change in "sources"`
	}
	if !slices.Contains(criteria(), e.Kind) || textutil.TrimSpace(e.KindReason) == "" {
		return `a decision does not say which of the four criteria it meets ("kind") and why ("kind_reason"): a choice that ` +
			`meets none is no entry`
	}
	if textutil.TrimSpace(e.Reason) != "" {
		if len(e.ReasonSources) == 0 {
			return `a decision gives a reason and names no note in "reason_sources"`
		}
		for _, id := range e.ReasonSources {
			if !canStateReason(c.kinds[id]) {
				return fmt.Sprintf(`note %s in "reason_sources" is no change, pull request or issue, so it states no reason`, id)
			}
		}
	}
	return cmp.Or(c.refs.CheckReferences(e.texts()...), c.refs.CheckCodeAndNames(e.texts()...))
}

func canStateReason(kindName string) bool {
	return kindName == "change" || kindName == "github.pull_request" || kindName == "github.issue"
}

// confidence says how much a draft rests on, from 0.4 to 1. It is computed from the sources, no model states it.
//
// 0.4 for a draft that passed the checks, plus 0.3 when a change, pull request or issue states the reason, plus 0.2
// when it rests on two changes or more, plus 0.1 when a measured difference backs it.
func (e draftEntry) confidence(pack []*note.Note) float64 {
	value := 0.4
	if textutil.TrimSpace(e.Reason) != "" && len(e.ReasonSources) > 0 {
		value += 0.3
	}
	if len(e.cited) >= 2 {
		value += 0.2
	}
	if e.citesDifference(pack) {
		value += 0.1
	}
	return textutil.Round(value, 2)
}

// citesDifference reports whether a measured difference of the module graph is among the sources.
func (e draftEntry) citesDifference(pack []*note.Note) bool {
	return slices.ContainsFunc(pack, func(n *note.Note) bool { return n.Kind == "drift.item" && slices.Contains(e.Sources, n.ID) })
}
