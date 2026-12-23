package review

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
)

// record appends the verdict to the review log. It reads the board and writes only the log. problem says why it could
// not.
func (r Reviewer) record(ctx context.Context, v Verdict) (problem string, err error) {
	earlier, err := reviews.Read(r.Repo.ReviewLog)
	if err != nil {
		return "", err
	}
	b, err := board.OpenReadOnly(ctx, r.Board)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	draft, refs, found, err := draftOf(ctx, b, v.ADRID, earlier)
	if err != nil {
		return "", err
	}
	if !found {
		return fmt.Sprintf("no derived decision %s on the board and none in the review log", v.ADRID), nil
	}
	entry := reviews.Entry{
		ADRID: v.ADRID, Verdict: v.Verdict, Reviewer: v.Reviewer, At: isotime.Format(r.Setup.Now()), Comment: v.Comment,
		Ground: v.Ground, Draft: draft, Refs: refs,
	}
	if v.Verdict == kind.ReviewCorrected {
		entry.Reason, entry.Alternatives = &v.Reason, &v.Alternatives
	}
	return "", reviews.Append(r.Repo.ReviewLog, entry)
}

// decision is an ADR of the board that a human can judge.
type decision struct {
	*note.Note
	kind.ADR
}

// eachDecision calls visit with the notes about one decision, sorted by id.
func eachDecision(ctx context.Context, b *board.Board, adrID string, visit func(decision)) error {
	notes, err := b.Notes(ctx, board.Query{Kind: "adr"})
	if err != nil {
		return err
	}
	for _, n := range notes {
		payload, err := note.PayloadOf[kind.ADR](n)
		if err != nil {
			return err
		}
		if payload.ADRID == adrID {
			visit(decision{Note: n, ADR: payload})
		}
	}
	return nil
}

// draftOf returns the decision as it stands now, and the references its sources vouch for. found is false when there is
// none.
//
// A decision that was rejected has no note. Its text and references come from the last review of it.
func draftOf(ctx context.Context, b *board.Board, adrID string, earlier []reviews.Logged) (draft, refs kind.Object, found bool, err error) {
	var last *reviews.Entry
	for _, entry := range earlier {
		if entry.ADRID == adrID && !empty(entry.Draft) {
			last = &entry.Entry
		}
	}
	var known kind.ADRRefs
	if last != nil {
		if known, err = kind.DecodeObject[kind.ADRRefs](last.Refs); err != nil {
			return draft, refs, false, fmt.Errorf("the last review of %s: %w", adrID, err)
		}
	}
	var current *decision
	err = eachDecision(ctx, b, adrID, func(d decision) {
		if d.Origin != kind.OriginDocumented {
			current = &d
		}
	})
	if err != nil {
		return draft, refs, false, err
	}
	if current == nil {
		if last == nil {
			return draft, refs, false, nil
		}
		return last.Draft, stated(last.Refs), true, nil
	}
	if known, err = current.references(ctx, b, known); err != nil {
		return draft, refs, false, err
	}
	return kind.ObjectOf(current.draft()), kind.ObjectOf(known), true, nil
}

// empty reports whether an object of the review log is missing, null or without a field.
func empty(o kind.Object) bool {
	fields, err := kind.DecodeObject[map[string]jsontext.Value](o)
	return err != nil || len(fields) == 0
}

// stated returns an object that is written as {} when it is empty: an Object of an entry that is zero is left out.
func stated(o kind.Object) kind.Object {
	if empty(o) {
		return kind.ObjectOf(struct{}{})
	}
	return o
}

func (d decision) draft() kind.ADRDraft {
	return kind.ADRDraft{
		Title: d.Title, Context: d.Context, Decision: d.Decision, Reason: d.Reason, Alternatives: d.Alternatives, Consequences: d.Consequences,
		Date: d.Date, Sources: d.Sources, ReasonSources: d.ReasonSources, Modules: slices.Sorted(slices.Values(d.Refs("module"))),
		Model: kind.Some(d.Model), Changepoint: kind.SomeOrNull(d.Changepoint.Pointer()), Change: kind.SomeOrNull(d.Change.Pointer()),
		Confidence: kind.SomeOrNull(d.Confidence), Kind: kind.Some(d.ADR.Kind), KindReason: kind.Some(d.KindReason),
		KindUnsure: kind.Some(d.KindUnsure), Signals: kind.Some(d.Signals),
	}
}

// references adds to known what the sources of the decision stand for. The text was checked against the whole pack, not
// only against the notes it lists as sources.
func (d decision) references(ctx context.Context, b *board.Board, known kind.ADRRefs) (kind.ADRRefs, error) {
	relations, err := b.Outgoing(ctx, d.ID, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		return known, err
	}
	ids := slices.Clone(d.Sources)
	for _, relation := range relations {
		ids = append(ids, relation.Dst)
	}
	slices.Sort(ids)
	notes, err := b.GetMany(ctx, slices.Compact(ids))
	if err != nil {
		return known, err
	}
	pack := evidence.NewPack(notes)
	return kind.ADRRefs{
		PRs: union(pack.PullRequests, known.PRs), Issues: union(pack.Issues, known.Issues), Commits: union(pack.Commits, known.Commits),
	}, nil
}

func union[T int | string](set map[T]bool, more []T) []T {
	all := slices.AppendSeq(slices.Clone(more), maps.Keys(set))
	slices.Sort(all)
	return slices.Compact(all)
}
