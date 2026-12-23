package judgment

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// judgeFinding lets a model judge the top findings of a snapshot from an evidence pack.
//
// The pack holds the candidate, the code spans the candidate points to, the dependency graph note, the triage note and
// the drift verdicts that share a module with the finding. The ranked notes only choose which findings are judged: the
// model reads no rank, so a finding that moves to another rank keeps its judgment, and the judgment is derived from the
// candidate (docs/adr/0246). Whole files and attachments are never sent. The answer is a judgment next to the finding.
// Rank and score stay as they are.
//
// What the model sees of a pack note (prompt.QuotableEntry): "quotable", the only texts a quote may be copied from,
// "payload", the fields as data, and "pointers", navigation data that is no text of the note (the selectors of graph
// edges). Every line of a quotable text stands in the text the write gate searches, so a quote copied from the request
// passes the gate.
//
// The caller decides what an answer is about. The answer schema of each call allows one value for "finding" (the
// candidate of that call) and the ids of that pack for the note of an evidence. Before a judgment is emitted the answer
// goes through the checks of the write gate: the finding is the one asked about, each quote stands word for word in the
// cited note, and each pull request number, commit and name in back-ticks occurs in the pack. When a check fails the
// model is asked once more with the reason. When the second answer fails too, it is recorded as refused. The finding
// stays with its facts.
//
// Same input (the model is not asked again): what was sent for the finding is the same, entry by entry and in the same
// order, and the thinker has the same version and the same model.
type judgeFinding struct{}

func (judgeFinding) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "judge.finding",
		// 1.3.0: no rank in the pack, verdicts that weigh the doubts (docs/adr/0246)
		// 1.4.0: the prompt names the size measures of a hotspot (docs/adr/0322)
		Version: "1.4.0", Type: thinker.LLM, Level: 3, Stage: 2,
		Frame:       note.SnapshotFrame,
		Consumes:    slices.Concat(thinker.Needs("finding.ranked", "code.span"), thinker.Optional("finding.triage", "drift.verdict")),
		Produces:    []string{"judgment"},
		TokenBudget: 300_000,
		ModelUse: "Reads the code and history behind each top finding and writes a judgment that quotes them. Whether a " +
			"finding is a real problem cannot be counted, it takes reading the code.",
	}
}

// Fingerprint holds the evidence relations of the candidates besides the limits. A pack follows them, and a relation is
// no note: when only a relation changes (another span, another selector of a graph edge), the input notes are the same.
func (judgeFinding) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	input := struct {
		TopN      int      `json:"top_n"`
		Snapshots []string `json:"snapshots"`
		Evidence  string   `json:"evidence,omitzero"`
	}{TopN: rc.Repo.Limits.JudgeTopN, Snapshots: rc.Repo.Limits.ModelSnapshots}
	if !modelrun.InModelSnapshots(rc) {
		return input, nil
	}
	ranking, err := modelrun.TopRanked(ctx, rc, rc.Repo.Limits.JudgeTopN)
	if err != nil {
		return nil, err
	}
	var evidence [][3]string
	for _, ranked := range ranking {
		relations, err := rc.Board.Outgoing(ctx, ranked.Payload.Finding, board.RelationQuery{Type: note.Evidence})
		if err != nil {
			return nil, err
		}
		for _, r := range relations {
			evidence = append(evidence, [3]string{r.Src, r.Dst, r.Selector})
		}
	}
	input.Evidence, err = canon.Hash(evidence, 32)
	return input, err
}

// judgeAnswer is the answer of the model.
type judgeAnswer struct {
	Finding    string             `json:"finding"`
	Verdict    string             `json:"verdict"`
	Claim      string             `json:"claim"`
	Impact     string             `json:"impact"`
	Action     string             `json:"action"`
	Confidence string             `json:"confidence"`
	Evidence   []kind.EvidenceRef `json:"evidence"`
}

func (judgeFinding) Run(ctx context.Context, rc *thinker.Run) error {
	if !modelrun.InModelSnapshots(rc) {
		return nil
	}
	top, err := topCandidates(ctx, rc, rc.Repo.Limits.JudgeTopN)
	if err != nil {
		return err
	}
	material, err := readMaterial(ctx, rc)
	if err != nil {
		return err
	}
	// keep first, then ask: a stop at one finding must not hide the judgments of the findings after it
	var missing []*judgeTask
	var asks []func(context.Context) (modelrun.Checked[judgeAnswer], error)
	for _, finding := range top {
		task, err := material.taskOf(ctx, rc, finding)
		if err != nil {
			return err
		}
		found, err := keepEarlier(ctx, rc, finding.candidate.ID, task.key)
		if err != nil {
			return err
		}
		if !found {
			missing = append(missing, task)
			asks = append(asks, func(ctx context.Context) (modelrun.Checked[judgeAnswer], error) { return task.ask(ctx, rc.Models) })
		}
	}
	// the findings are asked at the same time, and their judgments written in the order of the ranking
	done, asked, refused := 0, 0, 0
	for answer, err := range rc.Models.Together(ctx, asks) {
		task := missing[done]
		rc.Progress(done, len(missing))
		done++
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
			task.refuse(rc, err.Error())
			refused++
			continue
		}
		if err != nil {
			return err
		}
		asked++
		written, err := task.write(rc, answer)
		if err != nil {
			return err
		}
		if !written {
			refused++
		}
	}
	rc.Logf("%d findings judged, %d kept from an earlier run, %d answers refused before the gate", asked, len(top)-len(missing), refused)
	return nil
}

func (t *judgeTask) refuse(rc *thinker.Run, reason string) {
	rc.Reject(note.Rejection{What: "answer", Reason: reason, Kind: "judgment", Summary: t.ranked.Summary})
}

func (t *judgeTask) write(rc *thinker.Run, checked modelrun.Checked[judgeAnswer]) (written bool, err error) {
	if checked.Problem != "" { // the answer never becomes a judgment of this finding
		t.refuse(rc, "refused after one more request: "+checked.Problem)
		return false, nil
	}
	answer := checked.Answer
	cited := evidenceOf(answer)
	sources := append([]string{t.candidate.ID}, thinker.IDs(t.spans)...)
	n, err := rc.Emit(rc.Draft("judgment",
		textutil.Capitalize(strings.ReplaceAll(answer.Verdict, "_", " "))+": "+answer.Claim,
		kind.Judgment{
			Finding: t.candidate.ID, Verdict: answer.Verdict, Claim: answer.Claim, Impact: answer.Impact, Action: answer.Action,
			Confidence: answer.Confidence, Evidence: cited, Model: checked.Result.Model, InputKey: t.key,
		}, t.candidate.Subjects...), thinker.From(sources...), thinker.WithPack(t.packIDs()...))
	if err != nil || n == nil {
		return false, err
	}
	ids := make([]string, len(cited))
	for i, ref := range cited {
		ids[i] = ref.Note
	}
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		rc.Relate(note.Relation{Src: n.ID, Dst: id, Type: note.Evidence})
	}
	return true, nil
}
