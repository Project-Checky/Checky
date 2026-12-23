package team

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// teamHarmony says how the team reviews and talks in pull requests, per calendar quarter, at team level.
//
// It is a ledger of signals, not a score (docs/adr/0314): a fast merge can be a rubber stamp and a change request can be
// care, so no signal alone has an agreed good direction and any weighting would be made up. Each signal states its value
// in the latest full quarter and its movement against the median of up to four full quarters before it. On top of them
// four themes (review spread, review depth, flow, tone) read several signals together by fixed rules into a short
// reading that may flag a concern or a positive, and a headline counts those flags. Only themes judge.
//
// The base is the pull requests opened by people that have a review record, as on the bonus page. Collaboration signals
// come from those records, and the ones about who reviews whom from the logins of github.review. Tone signals come from
// github.discussion (reactions and emoji, counted) and comment.tone (one answer of the decision model per sampled
// comment). No model takes part here. Without comment.tone notes the tone shares are not measured and say so.
//
// Logins are read to count people and pairs, and never written: the note holds no login, no name and no row per
// person. A quarter with fewer active people than the threshold states nothing, because in a very small team a team
// figure points at a person.
type teamHarmony struct{}

func (teamHarmony) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "team.harmony", Version: "1.0.0", Type: thinker.Deterministic, Level: 2, Stage: 5,
		Frame:    note.RepoFrame,
		Consumes: slices.Concat(thinker.Needs("change.review"), thinker.Optional("github.review", "github.discussion", "comment.tone")),
		Produces: []string{"team.harmony"},
	}
}

// Fingerprint holds the definitions too: they are in a file that the hash of the code does not cover.
func (teamHarmony) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return struct {
		HistorySince string              `json:"history_since"`
		Rules        config.HarmonyRules `json:"rules"`
		Definitions  definitions         `json:"definitions"`
	}{rc.Repo.HistorySince, rc.Repo.Ranking.Harmony, ledger}, nil
}

const (
	// baselineQuarters is how many full quarters before the latest one a signal is compared with.
	baselineQuarters = 4
	// sourceLimit is how many change.review notes the ledger names as its sources. The export lists no more.
	sourceLimit = 50
)

func (teamHarmony) Run(ctx context.Context, rc *thinker.Run) error {
	records, start, err := readRecords(ctx, rc)
	if err != nil {
		return err
	}
	if len(records) == 0 {
		rc.Logf("no pull request of a person with a review record since history_since, no note")
		return nil
	}
	sources, err := readActivity(ctx, rc, records)
	if err != nil {
		return err
	}
	rules, end := rc.Repo.Ranking.Harmony, records[len(records)-1].merged
	quarters := measureQuarters(records, sources, rules, start, end)
	full := slices.DeleteFunc(slices.Clone(quarters), func(q quarter) bool { return q.note.Partial })
	var latest *quarter
	if len(full) > 0 {
		latest = &full[len(full)-1]
	}
	reader := signalReader{rules: rules, full: full, latest: latest, hasLogins: len(sources.reviews) > 0, hasTone: len(sources.tones) > 0}

	coverage := sources.coverage(rules)
	coverage.PullRequests = len(records)
	payload := kind.TeamHarmony{
		WindowFrom: rc.Repo.HistorySince, WindowTo: isotime.FormatExact(end), Rule: ruleText(rules), Thresholds: thresholdsOf(rules),
		ToneModel: sources.toneModel(), Coverage: coverage,
	}
	for _, d := range ledger.Signals {
		payload.Signals = append(payload.Signals, reader.read(d))
	}
	for _, q := range quarters {
		payload.Quarters = append(payload.Quarters, q.note)
	}
	payload.Caveats = caveats(payload.Coverage, rules, latest != nil, reader.hasTone)
	payload.Themes = readThemes(payload.Signals)
	payload.Headline = headline(payload.Themes)

	draft := rc.Draft("team.harmony", harmonySummary(payload.Signals, latest), payload, note.About("repo", rc.Repo.Name))
	draft.ValidFrom = payload.WindowTo
	if _, err := rc.Emit(draft, thinker.From(sourcesOf(records, latest)...)); err != nil {
		return err
	}
	name := "none"
	if latest != nil {
		name = latest.note.Quarter
	}
	rc.Logf("%d quarters, latest full %s, %d judged comments", len(quarters), name, payload.Coverage.CommentsJudged)
	return nil
}

func harmonySummary(signals []kind.HarmonySignal, latest *quarter) string {
	if latest == nil {
		return "Team harmony has no full quarter yet, so no signal states a value."
	}
	moved := 0
	for _, s := range signals {
		if s.Movement == kind.MovementUp || s.Movement == kind.MovementDown {
			moved++
		}
	}
	return fmt.Sprintf("Team harmony in %s: %d of %d signals moved against the quarters before.", latest.note.Quarter, moved, len(signals))
}

// sourcesOf returns the ids of the records behind the latest full quarter, or of the first records when it has none.
func sourcesOf(records []record, latest *quarter) []string {
	empty := latest != nil && len(latest.records) == 0
	if latest != nil && !empty {
		records = latest.records
	}
	ids := make([]string, len(records))
	for i, r := range records {
		ids[i] = r.ID
	}
	if !empty {
		slices.Sort(ids)
	}
	return ids[:min(sourceLimit, len(ids))]
}

// record is how a pull request of a person was reviewed, with the time it was merged.
type record struct {
	thinker.Note[kind.ChangeReview]

	merged time.Time
}

// readRecords returns the pull requests of people since the start of the history, the oldest first, and that start.
func readRecords(ctx context.Context, rc *thinker.Run) (records []record, start time.Time, err error) {
	if start, err = isotime.Parse(rc.Repo.HistorySince); err != nil {
		return nil, start, fmt.Errorf("history_since: %w", err)
	}
	notes, err := rc.Inputs[kind.ChangeReview](ctx, "change.review")
	if err != nil {
		return nil, start, err
	}
	for _, n := range notes {
		if n.Payload.Bot {
			continue
		}
		merged, err := isotime.Parse(n.Payload.MergedAt)
		if err != nil {
			return nil, start, fmt.Errorf("merge date of %s: %w", n.Payload.ChangeID, err)
		}
		if !merged.Before(start) {
			records = append(records, record{n, merged})
		}
	}
	slices.SortFunc(records, func(a, b record) int {
		return cmp.Or(strings.Compare(a.Payload.MergedAt, b.Payload.MergedAt), strings.Compare(a.Payload.ChangeID, b.Payload.ChangeID))
	})
	return records, start, nil
}

// activity is what else is known about the pull requests of the records, by their number.
type activity struct {
	pulls       map[int]bool // of the records
	reviews     map[int]kind.PullReview
	discussions map[int]kind.PullDiscussion
	tones       map[int][]kind.CommentTone
}

func readActivity(ctx context.Context, rc *thinker.Run, records []record) (activity, error) {
	a := activity{
		pulls: make(map[int]bool, len(records)), reviews: make(map[int]kind.PullReview),
		discussions: make(map[int]kind.PullDiscussion), tones: make(map[int][]kind.CommentTone),
	}
	for _, r := range records {
		a.pulls[r.Payload.PRNumber] = true
	}
	reviews, err := rc.Inputs[kind.PullReview](ctx, "github.review")
	if err != nil {
		return a, err
	}
	for _, n := range reviews {
		a.reviews[n.Payload.Number] = n.Payload
	}
	discussions, err := rc.Inputs[kind.PullDiscussion](ctx, "github.discussion")
	if err != nil {
		return a, err
	}
	for _, n := range discussions {
		a.discussions[n.Payload.Number] = n.Payload
	}
	tones, err := rc.Inputs[kind.CommentTone](ctx, "comment.tone")
	if err != nil {
		return a, err
	}
	for _, n := range tones {
		if a.pulls[n.Payload.Number] {
			a.tones[n.Payload.Number] = append(a.tones[n.Payload.Number], n.Payload)
		}
	}
	return a, nil
}

// toneModel returns the model that judged the most comments, nil when none was asked.
func (a activity) toneModel() *string {
	answers := make(map[string]int)
	for _, tones := range a.tones {
		for _, tone := range tones {
			if tone.Model != "" {
				answers[tone.Model]++
			}
		}
	}
	if len(answers) == 0 {
		return nil
	}
	return new(slices.MinFunc(slices.Collect(maps.Keys(answers)), func(a, b string) int {
		return cmp.Or(cmp.Compare(answers[b], answers[a]), strings.Compare(a, b))
	}))
}

func (a activity) coverage(rules config.HarmonyRules) kind.HarmonyCoverage {
	var coverage kind.HarmonyCoverage
	for number := range a.pulls {
		if d, known := a.discussions[number]; known {
			coverage.WithDiscussion++
			coverage.Comments += d.CommentsPeople
			coverage.BotComments += d.CommentsBots
		}
		coverage.CommentsJudged += len(judged(a.tones[number], rules))
	}
	return coverage
}

// judged returns the answers that count: a tone other than unclear, with enough confidence.
func judged(tones []kind.CommentTone, rules config.HarmonyRules) []kind.CommentTone {
	var found []kind.CommentTone
	for _, t := range tones {
		confidence := 0.0
		if t.Confidence != nil {
			confidence = *t.Confidence
		}
		if (t.Tone == toneWarm || t.Tone == toneNeutral || t.Tone == toneTense) && confidence >= rules.ToneMinConfidence {
			found = append(found, t)
		}
	}
	return found
}

func thresholdsOf(rules config.HarmonyRules) kind.HarmonyThresholds {
	return kind.HarmonyThresholds{
		MinPeople: float64(rules.MinPeople), MinPullRequests: float64(rules.MinPullRequests), MinComments: float64(rules.MinComments),
		MinSigns: float64(rules.MinSigns), ToneMinConfidence: rules.ToneMinConfidence, LevelBand: rules.LevelBand,
		ToneSamplePerQuarter: float64(rules.ToneSamplePerQuarter), BaselineQuarters: baselineQuarters,
	}
}

func ruleText(rules config.HarmonyRules) string {
	return fmt.Sprintf("Calendar quarters by merge date, over the pull requests people opened that have a review record; a quarter "+
		"with fewer than %d active people states nothing. A value needs %d pull requests, %d positive or negative reactions and "+
		"emoji, or %d judged comments (confidence at least %s); the baseline is the median of up to %d full quarters before the "+
		"latest one, and a value within %s%% of it is level (on a baseline of zero, a value within %s of it).",
		rules.MinPeople, rules.MinPullRequests, rules.MinSigns, rules.MinComments, textutil.Short6(rules.ToneMinConfidence),
		baselineQuarters, textutil.Short6(rules.LevelBand*100), textutil.Short6(rules.LevelBand))
}

const (
	toneNotMeasured = "The tone of comments was not measured: no decision model answer is on the board."
	noFullQuarter   = "The window holds no full quarter yet."
)

func caveats(coverage kind.HarmonyCoverage, rules config.HarmonyRules, hasFullQuarter, hasTone bool) []string {
	tone := toneNotMeasured
	if hasTone {
		tone = fmt.Sprintf("The tone was judged for %d of %d comments, a sample of at most %d per quarter.", coverage.CommentsJudged,
			coverage.Comments, rules.ToneSamplePerQuarter)
	}
	found := []string{
		"These measures describe the review and comment activity GitHub recorded, not how the team feels.",
		"A tone is one model's reading of one comment, without the conversation around it.",
		tone,
		"Talks, chat and pair work leave no trace here.",
		"Reactions include people outside the team who read the pull request.",
		fmt.Sprintf("Pull requests opened by bots are left out, and a quarter with fewer than %d active people states no value.",
			rules.MinPeople),
	}
	if !hasFullQuarter {
		found = append(found, noFullQuarter)
	}
	return found
}
