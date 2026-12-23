package decisions

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/driftitem"
)

// adrRetro writes drafts of architecture decisions nobody wrote down, from the history.
//
// A draft has an occasion. There are two sorts:
//   - a step: the time between two neighbouring snapshots, when the module graph changed in it. The model reads the
//     largest differences of the graph and the changes merged in the step that touch their modules.
//   - a batch: up to batchSize changes of one quarter, with the texts of their pull requests and issues, see batches.
//     Before the first snapshot there is no module graph, so there every draft rests on such texts.
//
// The oldest quarter is asked first, its occasions at the same time. With each request go the decisions already on
// record for the same modules or topics ("known"): records the team wrote, decisions a human confirmed and drafts of
// earlier quarters. A choice a known decision states gets no second draft, and a draft that extends or replaces a known
// decision names it in "continues". relate.adr always asks about such a pair.
//
// Only changes that triage.change sorted as "architecture" or "unclear" reach a model. The model decides again, with
// four criteria: structure, technology, convention, cross-cutting. A decision that meets none of them is a feature
// decision and gets no draft: the model lists such changes under "features", and the marker of the occasion keeps the
// sort of every change it read. So the page can say how many changes were checked and what they were.
//
// Each draft says what was decided, which of the four criteria it meets and why, the reason a change states (or none),
// the alternatives a change discusses (or none) and what the pack shows as consequences. Its date is the merge date of
// the first change it cites, and its id names that change ("derived-pr-123"), so the id stays the same in later runs.
// The confidence is computed, not asked for (entry.confidence). Two signals are measured, not asked for (signals). A
// draft of the kind "structure" without a measured change of the graph is marked as unsure.
//
// The result is a reasoned guess. It has origin "derived" and status "proposed", and never causes a rule violation. A
// human reviews a draft in the dashboard (checky review, the notes of feed.reviews):
//   - confirmed, or confirmed with a correction: the decision is frozen. It is written from the text the reviewer saw,
//     with origin "confirmed" and status "accepted", and no model is asked about it again. A correction stands next to
//     the model text, in the words of the reviewer.
//   - rejected: no draft with this id is written, and a change that would lead it is not asked about.
//
// A draft can name only notes of its pack as sources: the answer schema lists the ids of that pack (docs/adr/0186).
// Before a draft is emitted it goes through the checks of the write gate. When a check fails the model is asked once
// more with the reason. Of the second answer the drafts that pass are written and the others are recorded as refused.
//
// Every occasion is asked once. The answer leaves a marker (kind adr.occasion): which occasion, which changes the model
// read and what it made of each, and how many decisions it gave, also when it gave none. A change a marker names is put
// into no later batch, and a step with a marker is not asked again. A step that closes after its changes were read in
// batches reads them once more, and they stay with their batch markers. The markers come from the history of the board,
// so they hold when a run in between failed. A marker counts while the thinker has the same version and the same
// models. So the first run finds many occasions without a marker and later runs only new changes and new steps.
//
// There is no limit on the number of occasions. A run may use as many tokens as the limit adr_budget_tokens says. When
// they are used up the run is partial, and the next run goes on where it stopped. One note of the kind adr.coverage says
// how far the record is. See docs/adr/0064, 0120, 0231 to 0234, 0266 to 0268 and 0342.
type adrRetro struct{}

const retroID = "adr.retro"

func (adrRetro) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: retroID, Version: "4.0.0", Type: thinker.LLM, Level: 3, Stage: 3,
		Frame: note.RepoFrame,
		Consumes: slices.Concat(thinker.Needs("change", "change.triage"), thinker.Optional("drift.item", "drift.changepoint",
			"git.commit", "github.pull_request", "github.issue", "adr.review")),
		Produces:    []string{"adr", "adr.occasion", "adr.coverage"},
		TokenBudget: 5_000_000,     // the default of the limit adr_budget_tokens
		Timeout:     3 * time.Hour, // asks every occasion of the history: 20 minutes for 3 USD of tokens on Artemis
		ModelUse: "Drafts the architecture decisions nobody wrote down, from the pull requests and issues of the time. " +
			"What the team wanted is only in those texts, and a rule cannot read them.",
	}
}

// TokenBudget is a limit of the repository. CHECKY_ADR_BUDGET_TOKENS wins over it, for the first run over a long
// history. It is no part of the fingerprint: another budget is no other input, it only moves where a run stops.
func (adrRetro) TokenBudget(rc *thinker.Run) (int, error) {
	const name = "CHECKY_ADR_BUDGET_TOKENS"
	value := rc.Env(name)
	if value == "" {
		return rc.Repo.Limits.ADRBudgetTokens, nil
	}
	budget, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%s must be a whole number, not %q", name, value)
	}
	return budget, nil
}

// Fingerprint names the steps: a new snapshot closes one.
func (adrRetro) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	var keys []string
	for _, frame := range stepsOf(rc) {
		keys = append(keys, frame.Key)
	}
	return map[string][]string{"frames": keys}, nil
}

// stepsOf returns the steps between neighbouring snapshots. A relative snapshot (30 days before the head, the commit
// before it) is no step, as in drift.changepoint: it moves with the head and would split a step in two, so the record of
// decisions would change with every new commit (docs/adr/0251).
func stepsOf(rc *thinker.Run) []note.Frame {
	pairs := make(map[string]note.Frame)
	for _, frame := range rc.Frames {
		if frame.Type == note.PairFrame {
			pairs[frame.Key] = frame
		}
	}
	var steps []note.Frame
	previous := ""
	for _, snapshot := range rc.Snapshots() {
		if snapshot.Relative {
			continue
		}
		if step, found := pairs[note.PairKey(previous, snapshot.Commit)]; found && previous != "" {
			steps = append(steps, step)
		}
		previous = snapshot.Commit
	}
	return steps
}

func (adrRetro) Run(ctx context.Context, rc *thinker.Run) error {
	r, err := newRetro(ctx, rc)
	if err != nil {
		return err
	}
	err = r.work(ctx)
	// also when the budget ended the run: the page says how far the record is
	if coverageErr := r.writeCoverage(); err == nil {
		err = coverageErr
	}
	if err != nil {
		return err
	}
	rc.Logf("%d occasions asked, %d drafts written, %d kept from an earlier run, %d confirmed by a human, %d answers refused before the gate",
		r.asked, len(r.written)-r.kept-len(r.reviews), r.kept, r.frozen, r.refused)
	return nil
}

// retro is one run.
type retro struct {
	rc      *thinker.Run
	changes map[string]pastChange                     // by change id
	sorts   map[string]string                         // change id -> what triage.change said
	reviews map[string]thinker.Note[kind.ADRReview]   // decision id -> the verdict in force
	items   map[string][]thinker.Note[kind.DriftItem] // key of a step -> its differences of the module graph
	closed  []note.Frame                              // the steps that can be asked
	me      string                                    // the version of this thinker and the models: what a marker must be asked by
	markers []kind.ADROccasion                        // that count: the earlier ones in force and those of this run
	earlier []thinker.Note[kind.ADROccasion]          // the notes of the earlier ones
	covered map[string]bool                           // change ids the earlier markers name
	known   []knownDecision                           // on record: written by the team, confirmed, kept or written by this run
	written map[string]bool                           // decision ids of this run and reviewed ones: one change leads one draft

	compared             []note.Frame // steps with any measured difference: there the two snapshots were compared
	asked, kept, refused int
	frozen               int
}

func newRetro(ctx context.Context, rc *thinker.Run) (*retro, error) {
	r := &retro{rc: rc, written: make(map[string]bool), covered: make(map[string]bool)}
	for _, load := range []func(context.Context) error{r.readChanges, r.readReviews, r.readKnown, r.freezeConfirmed, r.readSteps, r.readMarkers} {
		if err := load(ctx); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *retro) readChanges(ctx context.Context) error {
	changes, err := r.rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return err
	}
	r.changes = make(map[string]pastChange, len(changes))
	for _, n := range changes {
		if r.changes[n.Payload.ChangeID], err = newPastChange(n); err != nil {
			return err
		}
	}
	triaged, err := r.rc.Inputs[kind.ChangeTriage](ctx, "change.triage")
	if err != nil {
		return err
	}
	r.sorts = make(map[string]string, len(triaged))
	for _, n := range triaged {
		if _, found := r.changes[n.Payload.ChangeID]; found {
			r.sorts[n.Payload.ChangeID] = n.Payload.Sort
		}
	}
	return nil
}

func (r *retro) readReviews(ctx context.Context) error {
	reviews, err := r.rc.Inputs[kind.ADRReview](ctx, "adr.review")
	if err != nil {
		return err
	}
	r.reviews = make(map[string]thinker.Note[kind.ADRReview])
	for _, n := range reviews {
		if n.Payload.InForce {
			r.reviews[n.Payload.ADRID] = n
			r.written[n.Payload.ADRID] = true
		}
	}
	return nil
}

func (r *retro) readSteps(ctx context.Context) error {
	items, err := r.rc.Inputs[kind.DriftItem](ctx, "drift.item")
	if err != nil {
		return err
	}
	r.items = make(map[string][]thinker.Note[kind.DriftItem])
	compared := make(map[string]bool)
	for _, item := range items {
		compared[item.Frame] = true
		if driftitem.AboutTheGraph(item.Payload) {
			r.items[item.Frame] = append(r.items[item.Frame], item)
		}
	}
	steps := stepsOf(r.rc)
	for _, step := range steps {
		if compared[step.Key] {
			r.compared = append(r.compared, step)
		}
	}
	// The last step ends at the newest snapshot, which moves with every commit: it is asked when a later snapshot closes
	// it. Until then its changes are read in batches. A repository with one step has only that.
	if len(steps) > 1 {
		steps = steps[:len(steps)-1]
	}
	for _, step := range steps {
		if len(r.items[step.Key]) > 0 {
			r.closed = append(r.closed, step)
		}
	}
	slices.SortStableFunc(r.closed, func(a, b note.Frame) int { return strings.Compare(a.Date, b.Date) })
	return nil
}

// work keeps what is answered, then asks the open occasions.
func (r *retro) work(ctx context.Context) error {
	if err := r.keepAnswered(ctx); err != nil { // keep first, then ask: a run that stops early loses nothing
		return err
	}
	occasions, err := r.openOccasions(ctx)
	if err != nil || len(occasions) == 0 {
		return err
	}
	if !r.rc.Repo.Limits.ADRAsk {
		// checky review applies a verdict: it must not pay for occasions the verdict has nothing to do with. The run is
		// partial, so the next checky run asks them.
		return llm.Errorf(llm.ErrBudgetExceeded, "this run asks no new occasion (adr_ask is off)")
	}
	signals, err := r.readSignals(ctx)
	if err != nil {
		return err
	}
	// The occasions of one quarter are asked at the same time, the quarters one after the other: a later quarter knows the
	// drafts of the earlier ones (docs/adr/0342). The drafts are written in the order of the occasions: which change leads
	// which draft depends on that order.
	for done := 0; done < len(occasions); {
		end := done + 1
		for end < len(occasions) && occasions[end].quarter == occasions[done].quarter {
			end++
		}
		if err := r.askWave(ctx, occasions, done, end, signals); err != nil {
			return err
		}
		done = end
	}
	return nil
}

// askWave asks the occasions from start to end, which are of one quarter.
func (r *retro) askWave(ctx context.Context, occasions []occasion, start, end int, signals *signals) error {
	requests, err := r.prepare(ctx, occasions[start:end], signals)
	if err != nil {
		return err
	}
	asks := make([]func(context.Context) (reply, error), len(requests))
	for i, request := range requests {
		asks[i] = func(ctx context.Context) (reply, error) { return request.ask(ctx, r.rc.Models) }
	}
	done := start
	for answer, err := range r.rc.Models.Together(ctx, asks) {
		r.rc.Progress(done, len(occasions))
		if err := r.read(requests[done-start], answer, err); err != nil {
			return err
		}
		done++
	}
	return nil
}
