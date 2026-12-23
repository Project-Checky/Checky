package judgment

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// topicCluster groups the judgments and decisions of a snapshot under a few headings.
//
// One call per snapshot. The model gets every judgment (id, verdict, claim, modules) and every decision (id, title,
// decision, origin, modules) and returns at most six topics. Each topic names its members by note id. The answer schema
// of the call lists the ids of the pack as the only values of "members", at least one, so a topic cannot name another
// note (docs/adr/0186). Before the topics are emitted, title and description go through the checks of the write gate,
// also for a file with a line, a file path or a name that only code has and that stands without back-ticks
// (docs/adr/0181). When a check fails the model is asked once more with the reasons. A topic that fails again, or has an
// unknown dimension, is recorded as refused.
//
// On a snapshot that is not the newest, decisions dated after the snapshot are left out of the pack. Decisions are an
// optional input: a repository without any decision has topics of its judgments alone.
//
// Same input (the model is not asked again): the judgments and decisions of the pack are unchanged, and the thinker has
// the same version and the same models.
type topicCluster struct{}

func (topicCluster) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "topic.cluster", Version: "1.3.0", Type: thinker.LLM, Level: 4, Stage: 5,
		Frame: note.SnapshotFrame,
		// A repository without any decision, documented or derived, still has topics of its judgments (docs/adr/0195).
		Consumes:    slices.Concat(thinker.Needs("judgment"), thinker.Optional("adr")),
		Produces:    []string{"topic"},
		TokenBudget: 100_000,
		ModelUse: "Groups the judgments and decisions of a snapshot under at most six named headings. Grouping free text by " +
			"meaning has no fixed rule.",
	}
}

func (topicCluster) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return map[string][]string{"snapshots": rc.Repo.Limits.ModelSnapshots}, nil
}

const maxTopics = 6

func dimensions() []string {
	return []string{"architecture", "change_risk", "testing", "security", "decisions"}
}

// clusterPack is the notes the topics of a snapshot are made of.
type clusterPack struct {
	judgments []thinker.Note[kind.Judgment]
	decisions []thinker.Note[kind.ADR]
	notes     []*note.Note // both
}

// topicAnswer is the answer of the model.
type topicAnswer struct {
	Topics []topicEntry `json:"topics"`
}

type topicEntry struct {
	Title       string   `json:"title"`
	Members     []string `json:"members"`
	Dimension   string   `json:"dimension"`
	Description string   `json:"description"`
}

// checkedTopic is a topic with its members sorted, each once.
type checkedTopic struct {
	topicEntry

	problem string // why it cannot become a note, "" for none
}

func (topicCluster) Run(ctx context.Context, rc *thinker.Run) error {
	if !modelrun.InModelSnapshots(rc) {
		return nil
	}
	pack, err := readClusterPack(ctx, rc)
	if err != nil || len(pack.judgments) < 2 {
		return err
	}
	ids := make([]string, len(pack.notes))
	for i, n := range pack.notes {
		ids[i] = n.ID
	}
	key, err := modelrun.InputKey(rc, ids...)
	if err != nil {
		return err
	}
	kept, err := keepTopics(ctx, rc, ids, key)
	if err != nil {
		return err
	}
	if kept > 0 {
		rc.Logf("%d topics kept from an earlier run", kept)
		return nil
	}
	result, topics, err := pack.ask(ctx, rc.Models)
	if errors.Is(err, llm.ErrRefused) {
		rc.Reject(note.Rejection{What: "answer", Reason: err.Error(), Kind: "topic"})
		return nil
	}
	if err != nil {
		return err
	}
	written, refused := 0, 0
	for _, topic := range topics {
		if topic.problem != "" { // the other topics of the answer stay
			rc.Reject(note.Rejection{What: "note", Reason: "refused after one more request: " + topic.problem, Kind: "topic", Summary: topic.Title})
			refused++
			continue
		}
		n, err := rc.Emit(rc.Draft("topic", "Topic: "+topic.Title, kind.Topic{
			Title: topic.Title, Description: topic.Description, Members: topic.Members, Dimension: topic.Dimension,
			Model: result.Model, InputKey: key,
		}, pack.subjects(topic.Members, rc.Repo.Name)...), thinker.From(topic.Members...), thinker.WithPack(ids...))
		if err != nil {
			return err
		}
		if n == nil {
			refused++
			continue
		}
		written++
		for _, member := range topic.Members {
			rc.Relate(note.Relation{Src: n.ID, Dst: member, Type: note.RelatesTo})
		}
	}
	rc.Logf("%d topics written, %d refused before the gate", written, refused)
	return nil
}

func readClusterPack(ctx context.Context, rc *thinker.Run) (clusterPack, error) {
	var pack clusterPack
	var err error
	if pack.judgments, err = rc.InputsIn[kind.Judgment](ctx, "judgment", rc.Frame.Key); err != nil {
		return pack, err
	}
	if pack.decisions, err = rc.Inputs[kind.ADR](ctx, "adr"); err != nil {
		return pack, err
	}
	if rc.Frame.Date != "" && !isNewest(rc) {
		// a decision taken later cannot be part of the picture of an earlier snapshot
		pack.decisions = slices.DeleteFunc(pack.decisions, func(n thinker.Note[kind.ADR]) bool {
			date := n.ValidFrom
			if n.Payload.Date != nil && *n.Payload.Date != "" {
				date = *n.Payload.Date
			}
			return isLater(date, rc.Frame.Date)
		})
	}
	for _, n := range pack.judgments {
		pack.notes = append(pack.notes, n.Note)
	}
	for _, n := range pack.decisions {
		pack.notes = append(pack.notes, n.Note)
	}
	return pack, nil
}

// isNewest reports whether the frame is the last snapshot by date.
func isNewest(rc *thinker.Run) bool {
	snapshots := rc.Snapshots()
	slices.SortStableFunc(snapshots, func(a, b note.Frame) int { return strings.Compare(a.Date, b.Date) })
	return len(snapshots) == 0 || snapshots[len(snapshots)-1].Key == rc.Frame.Key
}

// isLater reports whether a decision dated when came after the snapshot. A date without a time counts by the day, a
// full timestamp by the instant: two snapshots of one day may lie minutes apart.
func isLater(when, snapshot string) bool {
	const day = len("2006-01-02")
	if len(when) <= day {
		return when > textutil.Truncate(snapshot, day)
	}
	date, err := isotime.Parse(when)
	taken, snapshotErr := isotime.Parse(snapshot)
	// a time without a zone against one with a zone, or no date at all: by the day
	if err != nil || snapshotErr != nil || hasZone(when) != hasZone(snapshot) {
		return textutil.Truncate(when, day) > textutil.Truncate(snapshot, day)
	}
	return date.After(taken)
}

// hasZone reports whether a timestamp says how far it is from UTC.
func hasZone(timestamp string) bool {
	const date = len("2006-01-02")
	return len(timestamp) > date && strings.ContainsAny(timestamp[date:], "Z+-")
}

// keepTopics keeps the topics an earlier run made of the same pack.
func keepTopics(ctx context.Context, rc *thinker.Run, pack []string, key string) (int, error) {
	old := make(map[string]*note.Note)
	var ids []string
	for _, member := range pack {
		found, err := modelrun.Earlier(ctx, rc, member, key)
		if err != nil {
			return 0, err
		}
		for _, n := range found {
			if old[n.ID] == nil {
				ids = append(ids, n.ID)
			}
			old[n.ID] = n
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := rc.Keep(old[id]); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

func (p clusterPack) ask(ctx context.Context, models *thinker.Models) (llm.Result, []checkedTopic, error) {
	entries, err := p.entries()
	if err != nil {
		return llm.Result{}, nil, err
	}
	user, err := prompt.JSON(map[string][]any{"notes": entries})
	if err != nil {
		return llm.Result{}, nil, err
	}
	known := evidence.NewPack(p.notes)
	var topics []checkedTopic
	checked, err := modelrun.AskChecked(ctx, func(ctx context.Context, extra string) (llm.Result, error) {
		return models.Claude(ctx, llm.ClaudeRequest{
			System: clusterSystem, User: user + extra, Schema: p.schema(), MaxTokens: 8000, Fake: p.fake,
		})
	}, func(answer topicAnswer) string {
		topics = p.check(answer, known)
		var problems []string
		for _, topic := range topics {
			if topic.problem != "" {
				problems = append(problems, `topic "`+textutil.Truncate(topic.Title, 80)+`": `+topic.problem)
			}
		}
		return strings.Join(problems, "; ")
	}, clusterAdvice)
	return checked.Result, topics, err
}

// entries returns what the model reads: one short entry per judgment and per decision.
func (p clusterPack) entries() ([]any, error) {
	var entries []any
	add := func(entry any) error {
		sent, err := prompt.Compact(entry)
		entries = append(entries, sent)
		return err
	}
	for _, n := range p.judgments {
		if err := add(struct {
			ID      string   `json:"id"`
			Kind    string   `json:"kind"`
			Verdict string   `json:"verdict"`
			Claim   string   `json:"claim"`
			Modules []string `json:"modules"`
		}{n.ID, n.Kind, n.Payload.Verdict, n.Payload.Claim, modelrun.Modules(n.Note)}); err != nil {
			return nil, err
		}
	}
	for _, n := range p.decisions {
		if err := add(struct {
			ID       string   `json:"id"`
			Kind     string   `json:"kind"`
			Title    string   `json:"title"`
			Decision string   `json:"decision"`
			Origin   string   `json:"origin"`
			Modules  []string `json:"modules"`
		}{n.ID, n.Kind, n.Payload.Title, n.Payload.Decision, n.Payload.Origin, modelrun.Modules(n.Note)}); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

// schema is the form of the answer. A member can only be the id of a note of this pack.
func (p clusterPack) schema() *jsonschema.Schema {
	members := jsonschema.Array(prompt.IDEnum(p.notes))
	members.MinItems = new(1)
	return jsonschema.Object(jsonschema.Prop("topics", jsonschema.Array(jsonschema.Object(
		jsonschema.Prop("title", jsonschema.Scalar("string")), jsonschema.Prop("description", jsonschema.Scalar("string")),
		jsonschema.Prop("members", members), jsonschema.Prop("dimension", jsonschema.Enum(dimensions()...)),
	))))
}

// check returns the topics of an answer that count, each with its problem.
func (p clusterPack) check(answer topicAnswer, known *evidence.Pack) []checkedTopic {
	var topics []checkedTopic
	for _, entry := range answer.Topics[:min(maxTopics, len(answer.Topics))] {
		entry.Members = slices.Compact(slices.Sorted(slices.Values(entry.Members)))
		topics = append(topics, checkedTopic{entry, p.problem(entry, known)})
	}
	return topics
}

// problem says why a topic cannot become a note, or "": the checks of the write gate, and citations of code in prose.
func (p clusterPack) problem(topic topicEntry, known *evidence.Pack) string {
	if len(topic.Members) == 0 {
		return "the topic has no members"
	}
	for _, member := range topic.Members {
		if !slices.ContainsFunc(p.notes, func(n *note.Note) bool { return n.ID == member }) {
			return fmt.Sprintf("member %s is not in the evidence pack", member)
		}
	}
	if !slices.Contains(dimensions(), topic.Dimension) {
		return "unknown dimension"
	}
	return cmp.Or(known.CheckReferences(topic.Title, topic.Description), known.CheckCodeAndNames(topic.Title, topic.Description))
}

// subjects returns the modules the members are about, or the repository when they are about none.
func (p clusterPack) subjects(members []string, repo string) []note.Subject {
	var modules []string
	for _, n := range p.notes {
		if slices.Contains(members, n.ID) {
			modules = append(modules, modelrun.Modules(n)...)
		}
	}
	if len(modules) == 0 {
		return []note.Subject{note.About("repo", repo)}
	}
	slices.Sort(modules)
	var subjects []note.Subject
	for _, module := range slices.Compact(modules) {
		subjects = append(subjects, note.About("module", module))
	}
	return subjects
}

// fake groups the judgments by their first module, the largest groups first, and puts the decisions into one topic.
func (p clusterPack) fake() any {
	groups := make(map[string][]string)
	var names []string
	for _, n := range p.judgments {
		name := "the repository"
		if modules := modelrun.Modules(n.Note); len(modules) > 0 {
			name = modules[0]
		}
		if groups[name] == nil {
			names = append(names, name)
		}
		groups[name] = append(groups[name], n.ID)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(groups[b]), len(groups[a])), strings.Compare(a, b))
	})
	var answer topicAnswer
	for _, name := range names[:min(maxTopics-1, len(names))] {
		answer.Topics = append(answer.Topics, topicEntry{
			Title: "Findings in " + name, Members: groups[name], Dimension: "architecture",
			Description: "These judgments are about " + name + ". Read them together before you change it.",
		})
	}
	if len(p.decisions) > 0 {
		answer.Topics = append(answer.Topics, topicEntry{
			Title: "Architecture decisions", Members: thinker.IDs(p.decisions[:min(20, len(p.decisions))]), Dimension: "decisions",
			Description: "These are the decisions on the board. Some are drafts derived from history.",
		})
	}
	return answer
}
