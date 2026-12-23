package board

import (
	"context"
	"database/sql"
)

// limits is the value under metaLimits: for each run of a thinker with findings the cap it worked with. A nil cap is
// not known.
type limits struct {
	Runs map[string]*int `json:"runs"`
}

// RecordCap keeps the cap of findings per detector of a run that is skipped for an unchanged input. The cap is part
// of that input, so the configured one is the one the run had (docs/adr/0224). It writes only what is new: an idle
// round changes nothing on the board.
func (b *Board) RecordCap(ctx context.Context, runID string, limit int) error {
	var recorded limits
	if _, err := b.Meta(ctx, metaLimits, &recorded); err != nil {
		return err
	}
	if known := recorded.Runs[runID]; known != nil && *known == limit {
		return nil
	}
	return b.Update(ctx, func(tx *Tx) error { return tx.recordCap(ctx, runID, limit) })
}

func (tx *Tx) recordCap(ctx context.Context, runID string, limit int) error {
	var recorded limits
	if _, err := tx.Meta(ctx, metaLimits, &recorded); err != nil {
		return err
	}
	if known := recorded.Runs[runID]; known != nil && *known == limit {
		return nil
	}
	if recorded.Runs == nil {
		recorded.Runs = make(map[string]*int)
	}
	recorded.Runs[runID] = &limit
	return tx.SetMeta(ctx, metaLimits, recorded)
}

// FindingCaps returns the cap under which the current findings were written: frame key, then detector (the field
// "detector" of the payload), then the smallest cap of the runs that wrote them. A cap is nil when one of these runs
// has none recorded: a view then takes that detector for not complete. A detector without a finding in a frame has no
// entry. Frames restricts as in Query (docs/adr/0224, 0246).
func (r *Reader) FindingCaps(ctx context.Context, frames []string) (map[string]map[string]*int, error) {
	var recorded limits
	if _, err := r.Meta(ctx, metaLimits, &recorded); err != nil {
		return nil, err
	}
	written, err := r.findingWriters(ctx, frames)
	if err != nil {
		return nil, err
	}
	caps := make(map[string]map[string]*int)
	for _, w := range written {
		last, err := r.LastRun(ctx, w.thinker, w.frame)
		if err != nil {
			return nil, err
		}
		var limit *int
		if last != nil {
			limit = recorded.Runs[last.ID]
		}
		detectors := caps[w.frame]
		if detectors == nil {
			detectors = make(map[string]*int)
			caps[w.frame] = detectors
		}
		known, found := detectors[w.detector]
		switch {
		case !found || limit == nil:
			detectors[w.detector] = limit
		case known != nil && *limit < *known:
			detectors[w.detector] = limit
		}
	}
	return caps, nil
}

// findingWriter is a thinker that has a current finding of a detector in a frame.
type findingWriter struct {
	thinker, frame, detector string
}

func (r *Reader) findingWriters(ctx context.Context, frames []string) ([]findingWriter, error) {
	current, err := r.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	q := Query{Kind: "finding.candidate", Frames: frames}
	where, args := q.where()
	type finding struct {
		findingWriter

		id string
	}
	findings, err := collect(ctx, r.q, "detectors of the findings", func(rows *sql.Rows, f *finding) error {
		return rows.Scan(&f.id, &f.thinker, &f.frame, &f.detector)
	}, "SELECT n.id, n.thinker, n.frame, json_extract(n.payload, '$.detector') FROM notes n"+where, args...)
	seen := make(map[findingWriter]bool)
	var writers []findingWriter
	for _, f := range findings {
		if current.Has(f.id) && !seen[f.findingWriter] {
			seen[f.findingWriter] = true
			writers = append(writers, f.findingWriter)
		}
	}
	return writers, err
}
