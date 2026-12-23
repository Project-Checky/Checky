package decisions

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// read writes the drafts of one occasion from its answer, then its marker. Without a usable answer there is no marker,
// and the next run asks again. A draft joins the known decisions, for the occasions of the quarters after it.
func (r *retro) read(q *retroRequest, answer reply, err error) error {
	if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
		r.reject("answer", err.Error(), "Decisions about "+q.title()+".")
		return nil
	}
	if err != nil {
		return err
	}
	r.asked++
	for _, e := range answer.refused {
		r.reject("note", "refused after one more request: "+e.reason, e.title)
	}
	inputKey, err := modelrun.InputKey(r.rc, q.pack.ids()...)
	if err != nil {
		return err
	}
	w := occasionWriter{retroRequest: q, run: r, answer: answer, inputKey: inputKey}
	for _, entry := range answer.good {
		if err := w.writeDraft(entry); err != nil {
			return err
		}
	}
	// the marker comes last: it says this occasion is answered, so it is not paid again
	return w.writeMarker()
}

func (r *retro) reject(what, reason, summary string) {
	r.refused++
	r.rc.Reject(note.Rejection{What: what, Reason: reason, Kind: "adr", Summary: summary})
}

// occasionWriter writes what came back for one occasion.
type occasionWriter struct {
	*retroRequest

	run      *retro
	answer   reply
	inputKey string
	adrIDs   []string // of the answer, also those another occasion has written
	drafts   []string // ids of the notes written
}

func (w *occasionWriter) writeDraft(e draftEntry) error {
	id, date, change := "", "", kind.Null[string]()
	if e.lead != nil {
		id, date, change = e.lead.draftID(), e.lead.merged, kind.Some(e.lead.Payload.ChangeID)
	} else {
		hash, err := canon.Hash(w.key, 8)
		if err != nil {
			return err
		}
		id, date = "derived-"+hash, w.when
	}
	w.adrIDs = append(w.adrIDs, id)
	if w.run.written[id] {
		w.run.rc.Logf("%s is reviewed or already written from another occasion, this draft is left out", id)
		return nil
	}
	signals := w.signalsOf(e)
	moved, _ := signals.MovedGraph.Get()
	payload := kind.ADR{
		ADRID: id, Title: e.Title, Origin: kind.OriginDerived, ADRStatus: kind.ADRProposed, Date: &date,
		Kind: e.Kind, KindReason: e.KindReason, Context: e.Context, Decision: e.Decision, Reason: e.Reason,
		Alternatives: e.Alternatives, Consequences: e.Consequences, Signals: signals, KindUnsure: e.Kind == structure && !moved,
		Sources: e.Sources, ReasonSources: e.ReasonSources, Model: w.answer.result.Model,
		Occasion: w.key, Changepoint: kind.Null[string](), Change: change, InputKey: w.inputKey,
	}
	if slices.ContainsFunc(w.known, func(k knownEntry) bool { return k.ADR == e.Continues }) {
		payload.Continues = &e.Continues
	}
	if w.step != nil && w.step.changepoint != nil {
		payload.Changepoint = kind.Some(w.step.changepoint.ID)
	}
	n, err := w.run.rc.Emit(note.Draft{
		Kind: "adr", Summary: "Derived decision (draft): " + e.Title, Subjects: decisionSubjects(id, w.modulesOf(e)), Payload: payload,
		ValidFrom: date, Status: note.Proposed, Confidence: new(e.confidence(w.pack.notes)),
	}, thinker.From(w.restsOn(e)...), thinker.WithPack(w.pack.ids()...))
	if err != nil {
		return err
	}
	if n == nil {
		w.run.refused++
		return nil
	}
	w.run.written[id] = true
	w.drafts = append(w.drafts, n.ID)
	w.run.known = append(w.run.known, newKnown(thinker.Note[kind.ADR]{Note: n, Payload: payload}))
	relateEvidence(w.run.rc, n.ID, e.Sources, e.ReasonSources)
	return nil
}

func decisionSubjects(id string, modules []string) []note.Subject {
	subjects := []note.Subject{note.About("adr", id)}
	for _, module := range modules {
		subjects = append(subjects, note.About("module", module))
	}
	return subjects
}

// modulesOf returns the modules the cited changes touch. In a step only those of its differences count, or all of these
// when the changes touch none.
func (w *occasionWriter) modulesOf(e draftEntry) []string {
	var touched []string
	for _, c := range e.cited {
		touched = append(touched, c.Payload.Modules...)
	}
	touched = distinct(touched)
	if w.step == nil {
		return touched
	}
	shared := slices.DeleteFunc(touched, func(module string) bool { return !slices.Contains(w.step.modules, module) })
	if len(shared) == 0 {
		return w.step.modules
	}
	return shared
}

// signalsOf says what the cited changes did to the graph and to the build. It is measured, not asked for.
func (w *occasionWriter) signalsOf(e draftEntry) kind.ADRSignals {
	graph, build := kind.Null[bool](), false
	for _, c := range e.cited {
		m := w.measured[c.ID]
		build = build || m.BuildFiles
		if m.MovedGraph != nil {
			graph = kind.Some(graph.Or(false) || *m.MovedGraph)
		}
	}
	if e.citesDifference(w.pack.notes) {
		graph = kind.Some(true)
	}
	return kind.ADRSignals{MovedGraph: graph, BuildFiles: &build}
}

// A number a text cites and a commit hash. \b of RE2 knows ASCII only, so the start of a word is written out, and a hash
// is looked for among whole words.
var (
	citedNumber = regexp.MustCompile(`(?i)(?:#|(?:^|[^\p{L}\p{N}_])(?:PR|pull request|issue) )([0-9]+)`)
	wholeWord   = regexp.MustCompile(`[\p{L}\p{N}_]+`)
	commitHash  = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// restsOn returns what a draft is derived from: the notes it cites, the ones its text names by number, so a review can
// cite them later, and the measured differences of a step. Not every change of a batch.
func (w *occasionWriter) restsOn(e draftEntry) []string {
	text := strings.Join(e.texts(), " ")
	numbers := make(map[int]bool)
	for _, match := range citedNumber.FindAllStringSubmatch(text, -1) {
		if number, err := strconv.Atoi(match[1]); err == nil { // a number out of range names nothing
			numbers[number] = true
		}
	}
	hashes := slices.DeleteFunc(wholeWord.FindAllString(text, -1), func(word string) bool { return !commitHash.MatchString(word) })

	named := make(map[string]bool)
	for _, id := range slices.Concat(e.Sources, e.ReasonSources) {
		named[id] = true
	}
	for _, item := range slices.Concat(w.pack.pulls, w.pack.issues) {
		if numbers[item.Payload.Number] {
			named[item.ID] = true
		}
	}
	for _, c := range w.changes {
		p := c.Payload
		if (p.PRNumber != nil && numbers[*p.PRNumber]) ||
			slices.ContainsFunc(p.IssueNumbers, func(number int) bool { return numbers[number] }) ||
			slices.ContainsFunc(p.Commits, func(sha string) bool {
				return slices.ContainsFunc(hashes, func(hash string) bool { return strings.HasPrefix(sha, hash) })
			}) {
			named[c.ID] = true
		}
	}
	var ids []string
	for _, n := range w.pack.notes {
		if named[n.ID] || n.Kind == "drift.item" || n.Kind == "drift.changepoint" {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

func (w *occasionWriter) writeMarker() error {
	architecture := make(map[string]bool) // ids of change notes
	for _, entry := range w.answer.good {
		for _, c := range entry.cited {
			architecture[c.ID] = true
		}
	}
	// a change that only carries out a known decision is architecture too, it just gets no second draft
	for _, id := range w.answer.repeats {
		architecture[id] = true
	}
	marker := kind.ADROccasion{
		Occasion: w.sort(), Key: w.key, AskedBy: w.run.me, Classified: make(map[string]string), Decisions: len(w.answer.good),
		ADRIDs: slices.Sorted(slices.Values(w.adrIDs)), Drafts: w.drafts, Refused: len(w.answer.refused),
		Model: w.answer.result.Model, InputKey: w.inputKey,
	}
	for _, c := range w.own {
		sort := kind.SortNone
		switch {
		case architecture[c.ID]:
			sort = kind.SortArchitecture
		case slices.Contains(w.answer.features, c.ID):
			sort = kind.SortFeature
		}
		marker.Changes = append(marker.Changes, c.Payload.ChangeID)
		marker.Classified[c.Payload.ChangeID] = sort
	}
	slices.Sort(marker.Changes)
	if w.step != nil {
		marker.WindowFrom, marker.WindowTo = &w.step.frame.DateFrom, &w.step.frame.Date
	} else {
		marker.Period = &w.changes[0].quarter
	}
	var sources []string
	for _, n := range w.pack.notes {
		if n.Kind == "change" || n.Kind == "drift.item" {
			sources = append(sources, n.ID)
		}
	}
	n, err := w.run.rc.Emit(note.Draft{
		Kind:    "adr.occasion",
		Summary: "A model was asked once for decisions about " + w.title() + ": " + textutil.Count(len(w.answer.good), "decision") + ".",
		Payload: marker, Subjects: []note.Subject{note.About("repo", w.run.rc.Repo.Name)}, ValidFrom: w.when,
	}, thinker.From(sources...))
	if err != nil || n == nil {
		return err
	}
	w.run.markers = append(w.run.markers, marker)
	return nil
}

// relateEvidence links a decision to every note it cites.
func relateEvidence(rc *thinker.Run, id string, cited ...[]string) {
	for _, source := range distinct(slices.Concat(cited...)) {
		rc.Relate(note.Relation{Src: id, Dst: source, Type: note.Evidence})
	}
}
