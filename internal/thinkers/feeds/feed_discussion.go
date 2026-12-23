package feeds

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const discussionsFile = "discussions.jsonl"

var (
	positiveReactions = setOf("THUMBS_UP", "HEART", "HOORAY", "ROCKET", "LAUGH")
	negativeReactions = setOf("THUMBS_DOWN", "CONFUSED")
)

// feedDiscussion writes the discussion of merged pull requests, from the file discussions.jsonl that "checky fetch"
// fills.
//
// It is a feeder of its own, like feed.pull_review (docs/adr/0242, 0280): the file changes on every fetch of the last 60
// days, and no other kind should run again for that. Two kinds come out of it (docs/adr/0315):
//
//   - github.discussion, one per pull request: counts of comments, reactions and emoji. Reactions live here and not on
//     the comment, so a new reaction never changes a comment note and never asks the model again.
//   - github.comment, only for the sampled comments of people: the cleaned text the tone question reads. No login, no
//     reaction. The sample of a quarter are the tone_sample_per_quarter comments that can be judged with the smallest
//     hash of their id, so a new comment in this quarter leaves the sample of a past quarter as it was.
//
// Bots are counted apart and never sampled. Comments on pull requests opened by bots are counted, not sampled:
// team.harmony leaves those pull requests out.
type feedDiscussion struct{}

func (feedDiscussion) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.discussion", Version: "1.0.0", Type: thinker.Feeder, Level: 0, Stage: 3, Frame: note.RepoFrame,
		Sources:  []string{"GitHub cache"},
		Produces: []string{"github.discussion", "github.comment"},
	}
}

func (feedDiscussion) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	hash, err := config.HashFiles(filepath.Join(rc.Repo.GitHubCache, discussionsFile))
	if err != nil {
		return nil, err
	}
	return struct {
		File   string `json:"file"`
		Sample int    `json:"sample"`
	}{hash, rc.Repo.Ranking.Harmony.ToneSamplePerQuarter}, nil
}

func (feedDiscussion) Run(ctx context.Context, rc *thinker.Run) error {
	folder := rc.Repo.GitHubCache
	if !anyExists(folder, discussionsFile) {
		rc.Logf("no %s in %s, run `checky fetch %s --what reviews,discussions` with a GitHub login; nothing to feed",
			discussionsFile, folder, rc.Repo.Name)
		return nil
	}
	path := filepath.Join(folder, discussionsFile)
	rows, err := readNumbered(path)
	if err != nil {
		return err
	}
	var counted []*discussion
	quarters := make(map[string][]candidate)
	gone := 0
	for _, numbered := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row discussionRow
		if err := json.Unmarshal(numbered.text, &row, lenient); err != nil {
			refuse(rc, "github.discussion", fmt.Sprintf("pr %d: %v", numbered.number, err))
			continue
		}
		if row.Missing { // GitHub no longer has it. The fetch keeps the row so it does not ask again
			gone++
			continue
		}
		if row.MergedAt == "" {
			refuse(rc, "github.discussion", fmt.Sprintf("pr %d has no merged_at", numbered.number))
			continue
		}
		d, candidates := row.count(numbered.number)
		counted = append(counted, d)
		if len(candidates) == 0 {
			continue
		}
		quarter, err := quarterOf(row.MergedAt)
		if err != nil {
			return fmt.Errorf("pr %d: %w", numbered.number, err)
		}
		quarters[quarter] = append(quarters[quarter], candidates...)
	}
	sampled := takeSamples(quarters, rc.Repo.Ranking.Harmony.ToneSamplePerQuarter)
	for _, d := range counted {
		if err := d.emit(rc); err != nil {
			return err
		}
	}
	line := fmt.Sprintf("%d discussions and %d sampled comments from %s", len(counted), sampled, path)
	if gone > 0 {
		line += fmt.Sprintf("; %d pull requests GitHub no longer has", gone)
	}
	rc.Logf("%s", line)
	return nil
}

func quarterOf(mergedAt string) (string, error) {
	merged, err := isotime.Parse(mergedAt)
	if err != nil {
		return "", err
	}
	return isotime.Quarter(merged), nil
}

type discussionRow struct {
	MergedAt   string       `json:"merged_at"`
	AuthorType string       `json:"author_type"`
	Reactions  reactions    `json:"reactions"`
	Complete   *bool        `json:"complete"`
	Missing    bool         `json:"missing"`
	Comments   []commentRow `json:"comments"`
}

type commentRow struct {
	ID         string    `json:"id"`
	Type       string    `json:"type"`
	Author     string    `json:"author"`
	AuthorType string    `json:"author_type"`
	CreatedAt  string    `json:"created_at"`
	Body       string    `json:"body"`
	Reactions  reactions `json:"reactions"`
}

// reactions are counted by how they read.
type reactions struct{ positive, negative, other int }

// UnmarshalJSONFrom reads an object of a count per reaction. Any other value has no reaction.
func (r *reactions) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	*r = reactions{}
	if dec.PeekKind() != jsontext.KindBeginObject {
		return dec.SkipValue()
	}
	var counts map[string]whole
	if err := json.UnmarshalDecode(dec, &counts); err != nil {
		return err
	}
	for name, count := range counts {
		switch {
		case count.value <= 0:
		case positiveReactions[name]:
			r.positive += count.value
		case negativeReactions[name]:
			r.negative += count.value
		default:
			r.other += count.value
		}
	}
	return nil
}

// discussion is a pull request with its counts and the comments of it that were sampled.
type discussion struct {
	counts  kind.PullDiscussion
	sampled []sampledComment
}

type sampledComment struct {
	row  commentRow
	text string
}

// candidate is a comment that may be sampled.
type candidate struct {
	sampledComment
	rank string // the hash of the id
	of   *discussion
}

// count returns the counts of a row, and the comments the tone question could read.
func (r discussionRow) count(number int) (*discussion, []candidate) {
	d := &discussion{counts: kind.PullDiscussion{
		Number: number, MergedAt: r.MergedAt, AuthorType: authorType(r.AuthorType),
		Complete:          r.Complete == nil || *r.Complete,
		ReactionsPositive: r.Reactions.positive, ReactionsNegative: r.Reactions.negative, ReactionsOther: r.Reactions.other,
	}}
	counts := &d.counts
	participants := make(map[string]bool)
	var candidates []candidate
	for _, comment := range r.Comments {
		if comment.AuthorType == kind.AuthorBot {
			counts.CommentsBots++
			continue
		}
		counts.CommentsPeople++
		if comment.Author != "" {
			participants[comment.Author] = true
		}
		counts.ReactionsPositive += comment.Reactions.positive
		counts.ReactionsNegative += comment.Reactions.negative
		counts.ReactionsOther += comment.Reactions.other
		words := withoutCode(comment.Body)
		positive, negative := countSigns(words)
		counts.EmojiPositive += positive
		counts.EmojiNegative += negative
		if counts.AuthorType == kind.AuthorBot || comment.ID == "" {
			continue
		}
		if text := anonymous(words); canBeJudged(text) {
			counts.CommentsEligible++
			candidates = append(candidates, candidate{sampledComment{comment, text}, sampleRank(comment.ID), d})
		}
	}
	counts.Participants = len(participants)
	return d, candidates
}

func sampleRank(commentID string) string {
	hash := sha256.Sum256([]byte(commentID))
	return hex.EncodeToString(hash[:])
}

// takeSamples hands the comments with the smallest ranks of every quarter to their discussions and returns how many.
func takeSamples(quarters map[string][]candidate, perQuarter int) int {
	taken := 0
	for _, quarter := range slices.Sorted(maps.Keys(quarters)) {
		candidates := quarters[quarter]
		slices.SortStableFunc(candidates, func(a, b candidate) int {
			return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.of.counts.Number, b.of.counts.Number))
		})
		for _, c := range candidates[:min(perQuarter, len(candidates))] {
			c.of.sampled = append(c.of.sampled, c.sampledComment)
			taken++
		}
	}
	return taken
}

func (d *discussion) emit(rc *thinker.Run) error {
	number := strconv.Itoa(d.counts.Number)
	d.counts.CommentsSampled = len(d.sampled)
	d.counts.URL = rc.Repo.URL() + "/pull/" + number
	about, locator := []note.Subject{note.About("pr", number)}, &note.Locator{URL: &d.counts.URL}
	if _, err := rc.Emit(note.Draft{
		Kind: "github.discussion", Summary: d.summary(), Subjects: about, Payload: d.counts, ValidFrom: d.counts.MergedAt,
		Locator: locator,
	}); err != nil {
		return err
	}
	slices.SortStableFunc(d.sampled, func(a, b sampledComment) int {
		return cmp.Or(cmp.Compare(a.row.CreatedAt, b.row.CreatedAt), cmp.Compare(a.row.ID, b.row.ID))
	})
	for _, comment := range d.sampled {
		typ, words := commentType(comment.row.Type)
		if _, err := rc.Emit(note.Draft{
			Kind: "github.comment", Summary: fmt.Sprintf("A sampled %s on pull request #%s.", words, number), Subjects: about,
			Payload: kind.PullComment{
				CommentID: comment.row.ID, Number: d.counts.Number, Type: typ, CreatedAt: comment.row.CreatedAt,
				MergedAt: d.counts.MergedAt, URL: d.counts.URL, Text: comment.text,
			},
			ValidFrom: cmp.Or(comment.row.CreatedAt, d.counts.MergedAt), Locator: locator,
		}); err != nil {
			return err
		}
	}
	return nil
}

// commentType returns the type of a comment and how a sentence names it. An unknown type is a plain comment.
func commentType(stated string) (typ, words string) {
	switch stated {
	case "review":
		return stated, "review text"
	case "inline":
		return stated, "inline review comment"
	}
	return "conversation", "comment"
}

func (d *discussion) summary() string {
	c := d.counts
	return fmt.Sprintf("Pull request #%d, merged on %s, drew %s of people and %s, with %d positive and %d negative signs.",
		c.Number, textutil.Truncate(c.MergedAt, 10), textutil.Count(c.CommentsPeople, "comment"),
		textutil.Count(c.CommentsBots, "bot comment"), c.ReactionsPositive+c.EmojiPositive, c.ReactionsNegative+c.EmojiNegative)
}
