package export

import (
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
)

// policy says what the export leaves out. The export goes into a Git repository, so it holds what a view reads and not
// the whole board. Every rule is stated here, one per kind; docs/adr/0137 gives the reasons and the measured sizes. The
// manifest counts what each rule left out (not_exported). Nothing on the board changes.
//
// There are three sorts of frames. The last key snapshot is exported in full. An earlier key snapshot keeps its map, its
// metrics, its briefing and its whole ranking, and the detail of the findings a reader is led to. A light frame (a
// quarterly snapshot, or the step between two snapshots) keeps what a chart over time reads.
type policy struct {
	// sourcesPerNote: a note with more derived_from sources than this keeps a count instead of the links to sources of
	// kinds that are not exported on their own (omitted_sources on the note).
	sourcesPerNote int

	// lightKinds are the only kinds that light frames export, without attachments. A note of another kind that a chain
	// leads through is an envelope without payload.
	lightKinds []string
	// lightModuleMetrics are the module values of a light snapshot that a trend chart reads, beside every value of the
	// repository. The instability note holds fan-in and fan-out in its details. File tables are not exported.
	lightModuleMetrics []string
	// lightDriftTypes are the drift items of a light step: the events on the module graph, and unresolved API coverage.
	// The other items of a step come along when a changepoint names them.
	lightDriftTypes []string

	// driftItemsPerType is how many drift items of a key pair are exported per type, the largest ones. On Artemis 840
	// endpoints that were added, removed or got another path stand behind this limit. An item with a verdict or in a
	// changepoint comes along.
	driftItemsPerType int

	// findingsInDetail: finding.candidate and code.span are the detail of a finding (measures, locations, lines of code).
	// The last key snapshot has it for every finding. An earlier one has it for this many findings from the top of the
	// ranking and for those a briefing names. Every other finding there keeps its place in the ranking (finding.ranked),
	// and its candidate is an envelope.
	findingsInDetail int

	// attachmentOnlyLast are kinds whose attachment is exported for the last key snapshot only. The module graph with
	// its sample references is in the payload of every key snapshot, only the edges between files are not.
	attachmentOnlyLast []string

	// fieldsLeftOut are payload fields that no note of a kind has in the export; the note names them. The list of
	// changed files has up to 300 entries per commit, n_files stays.
	fieldsLeftOut map[string][]string

	// neverExported are the kinds with the audience BoardOnly. They are not exported even as an envelope, whatever relation
	// leads to them: comment text and who wrote what stay on the board (docs/adr/0315). A note that points to one counts it.
	neverExported []string
	// withoutSources are kinds none of whose sources is followed. team.harmony is a team figure made of review records
	// with logins. flow.facts holds points without identity, and a link to a review record would give each one a name.
	withoutSources []string
}

func defaultPolicy() policy {
	return policy{
		sourcesPerNote:     50,
		lightKinds:         []string{"repo.snapshot", metricValue, driftItem, "api.surface"},
		lightModuleMetrics: []string{"module.instability", "module.loc"},
		lightDriftTypes: []string{
			kind.DriftNewUsage, kind.DriftEdgeRemoved, kind.DriftCycleAdded, kind.DriftCycleRemoved, kind.DriftCycleMerged,
			kind.DriftCycleSplit, kind.DriftAPIPathUnresolved,
		},
		driftItemsPerType:  100,
		findingsInDetail:   20,
		attachmentOnlyLast: []string{dependencyGraph},
		fieldsLeftOut:      map[string][]string{"git.commit": {"files"}},
		neverExported:      boardOnly(),
		withoutSources:     []string{"team.harmony", "flow.facts"},
	}
}

func boardOnly() []string {
	var names []string
	for _, spec := range kind.All() {
		if spec.Audience == kind.BoardOnly {
			names = append(names, spec.Kind)
		}
	}
	return names
}

// The kinds with a rule of their own.
const (
	codeSpan         = "code.span"
	dependencyGraph  = "code.dependency_graph"
	driftItem        = "drift.item"
	findingCandidate = "finding.candidate"
	metricValue      = "metric.value"
)

// startsAlone reports whether the notes of a kind are exported without a relation that leads to them.
func (p policy) startsAlone(name string) bool {
	return !onlyLinked(name) && !slices.Contains(p.neverExported, name)
}

func onlyLinked(name string) bool {
	spec, known := kind.Lookup(name)
	return !known || spec.OnlyLinked
}
