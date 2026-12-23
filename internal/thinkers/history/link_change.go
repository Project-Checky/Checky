package history

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// linkChange writes one note per change as the team saw it: a pull request with its commits, or a lone commit.
//
// A commit belongs to a pull request when its merge first brings it to the default branch, or when its subject names a
// merged pull request or one that is not in the cache. A reference to an issue or an unmerged pull request keeps the
// commit as its own change. Pull requests, issues, CI runs and releases are optional: a clone alone gives changes from
// the commit messages. What the fields mean:
//   - title, labels and intent come from the pull request when it is on the board, else from the first commit.
//   - issue_numbers: numbers behind a closing keyword ("Fixes #12"), a plain "#12" when 12 is an issue on the board,
//     and issues on the board whose text names the pull request.
//   - external_refs: ticket keys of another tracker in title and text, for example "KAFKA-1234".
//   - merged_at: the merge date of the pull request, else the date of the last commit.
//   - ci: runs whose head commit is one of the commits. failed counts the conclusion "failure".
//   - release: the first release published at or after merged_at. That is a comparison of dates, it does not check
//     that the tag contains the commit.
//
// See docs/adr/0060.
type linkChange struct{}

func (linkChange) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "link.change", Version: "1.3.0", Type: thinker.Deterministic, Level: 1, Stage: 3,
		Frame:    note.RepoFrame,
		Consumes: slices.Concat(thinker.Needs("git.commit"), thinker.Optional("github.pull_request", "github.issue", "ci.run", "deploy.event")),
		Produces: []string{"change"},
	}
}

func (linkChange) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	head, err := rc.Git.ResolveCommit(ctx, rc.Repo.DefaultRef)
	if err != nil {
		return nil, err
	}
	return struct {
		Head    string               `json:"head"`
		Modules []kind.ModulePattern `json:"modules"`
	}{head, rc.Repo.Layout.ModuleMap().Patterns}, nil
}

func (linkChange) Run(ctx context.Context, rc *thinker.Run) error {
	sources, err := readChangeSources(ctx, rc)
	if err != nil {
		return err
	}
	owner, err := sources.pullsOfMerges(ctx, rc.Git)
	if err != nil {
		return err
	}
	linked, withPull := make([]linkedChange, 0, len(sources.commits)), 0
	b := changeBuilder{changeSources: sources, rc: rc, modules: make(map[string]string)}
	for number, commits := range sources.group(owner) {
		change, err := b.build(ctx, number, commits)
		if err != nil {
			return err
		}
		linked = append(linked, change)
		if change.payload.PRNumber != nil {
			withPull++
		}
	}
	slices.SortFunc(linked, func(a, b linkedChange) int {
		return cmp.Or(strings.Compare(a.payload.MergedAt, b.payload.MergedAt), strings.Compare(a.payload.ChangeID, b.payload.ChangeID))
	})
	for _, change := range linked {
		if err := change.emit(rc); err != nil {
			return err
		}
	}
	rc.Logf("%d changes: %d with a pull request number, %d lone commits", len(linked), withPull, len(linked)-withPull)
	return nil
}

type (
	commitNote = thinker.Note[kind.GitCommit]
	itemNote   = thinker.Note[kind.GithubItem]
)

// changeSources is what the changes are made from.
type changeSources struct {
	defaultRef    string
	commits       []commitNote
	pulls, issues map[int]itemNote
	namedByIssue  map[int][]int            // number -> issues whose text names it
	ci            map[string]kind.CICounts // by head commit
	releases      []release                // by date
}

type release struct {
	date, name string
}

func readChangeSources(ctx context.Context, rc *thinker.Run) (*changeSources, error) {
	s := &changeSources{defaultRef: rc.Repo.DefaultRef, namedByIssue: make(map[int][]int), ci: make(map[string]kind.CICounts)}
	var err error
	if s.commits, err = rc.Inputs[kind.GitCommit](ctx, "git.commit"); err != nil {
		return nil, err
	}
	if s.pulls, err = itemsByNumber(ctx, rc, "github.pull_request"); err != nil {
		return nil, err
	}
	if s.issues, err = itemsByNumber(ctx, rc, "github.issue"); err != nil {
		return nil, err
	}
	for _, number := range slices.Sorted(maps.Keys(s.issues)) {
		issue := s.issues[number].Payload
		named := mentionedNumbers(issue.Title + "\n" + issue.Body)
		slices.Sort(named)
		for _, other := range slices.Compact(named) {
			s.namedByIssue[other] = append(s.namedByIssue[other], number)
		}
	}
	runs, err := rc.Inputs[kind.CIRun](ctx, "ci.run")
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		counts := s.ci[run.Payload.HeadSHA]
		counts.Runs++
		if run.Payload.Conclusion == "failure" {
			counts.Failed++
		}
		s.ci[run.Payload.HeadSHA] = counts
	}
	events, err := rc.Inputs[kind.DeployEvent](ctx, "deploy.event")
	if err != nil {
		return nil, err
	}
	for _, event := range events {
		if event.Payload.Type == "release" {
			s.releases = append(s.releases, release{inUTC(event.Payload.CreatedAt), event.Payload.Name})
		}
	}
	slices.SortFunc(s.releases, func(a, b release) int {
		return cmp.Or(strings.Compare(a.date, b.date), strings.Compare(a.name, b.name))
	})
	return s, nil
}

func itemsByNumber(ctx context.Context, rc *thinker.Run, kindName string) (map[int]itemNote, error) {
	notes, err := rc.Inputs[kind.GithubItem](ctx, kindName)
	if err != nil {
		return nil, err
	}
	items := make(map[int]itemNote, len(notes))
	for _, n := range notes {
		items[n.Payload.Number] = n
	}
	return items, nil
}

// changeKey is a pull request number, or the hash of a lone commit when the number is 0.
type changeKey struct {
	number int
	commit string
}

// group returns the commits of every change, the oldest first. owner is the pull request that brought a commit in.
func (s *changeSources) group(owner map[string]int) map[changeKey][]commitNote {
	groups := make(map[changeKey][]commitNote)
	for _, commit := range s.commits {
		p := commit.Payload
		key := changeKey{number: owner[p.SHA]}
		if key.number == 0 && p.PRNumber != nil && s.isMergedOrUnknown(*p.PRNumber) {
			key.number = *p.PRNumber
		}
		if key.number == 0 {
			key.commit = p.SHA
		}
		groups[key] = append(groups[key], commit)
	}
	for _, commits := range groups {
		slices.SortFunc(commits, func(a, b commitNote) int {
			return cmp.Or(strings.Compare(a.Payload.AuthorDate, b.Payload.AuthorDate), strings.Compare(a.Payload.SHA, b.Payload.SHA))
		})
	}
	return groups
}

// isMergedOrUnknown reports whether the number in the subject of a commit names the pull request it came from.
func (s *changeSources) isMergedOrUnknown(number int) bool {
	if _, isIssue := s.issues[number]; isIssue {
		return false
	}
	pull, known := s.pulls[number]
	return !known || text(pull.Payload.MergedAt) != ""
}

// linkedChange is a change that is ready to be written.
type linkedChange struct {
	payload  kind.Change
	summary  string
	subjects []note.Subject
	commits  []string // ids of the notes
	related  []string // ids of the pull request and of the issues
}

func (c linkedChange) emit(rc *thinker.Run) error {
	draft := rc.Draft("change", c.summary, c.payload, c.subjects...)
	draft.ValidFrom = c.payload.MergedAt
	n, err := rc.Emit(draft, thinker.From(c.commits...))
	if err != nil || n == nil {
		return err
	}
	for _, target := range slices.Concat(c.related, c.commits) {
		rc.Relate(note.Relation{Src: n.ID, Dst: target, Type: note.RelatesTo})
	}
	return nil
}

type changeBuilder struct {
	*changeSources

	rc      *thinker.Run
	modules map[string]string // path -> module
}

func (b changeBuilder) build(ctx context.Context, key changeKey, commits []commitNote) (linkedChange, error) {
	first, last := commits[0].Payload, commits[len(commits)-1].Payload
	pull, hasPull := b.pulls[key.number]
	hasPull = hasPull && key.number != 0
	payload := kind.Change{
		ChangeID: "commit:" + textutil.Truncate(first.SHA, 12), Title: first.Subject, MergedAt: last.AuthorDate,
	}
	body := first.Body
	if key.number != 0 {
		payload.ChangeID, payload.PRNumber = "pr:"+strconv.Itoa(key.number), &key.number
		payload.Title = prSuffix.ReplaceAllString(first.Subject, "")
	}
	if hasPull {
		payload.Title, body = pull.Payload.Title, pull.Payload.Body
		payload.MergedAt = cmp.Or(text(pull.Payload.MergedAt), last.AuthorDate)
		payload.Labels = slices.Sorted(slices.Values(pull.Payload.Labels))
	}
	payload.MergedAt = inUTC(payload.MergedAt)
	payload.Intent = intentOf(payload.Title, body)
	payload.ExternalRefs = externalRefs(payload.Title + "\n" + body)
	payload.IssueNumbers = b.issuesOf(key.number, payload.Title+"\n"+body, first)
	payload.CI = b.ciOf(commits, pull, hasPull)
	if i, _ := slices.BinarySearchFunc(b.releases, payload.MergedAt, func(r release, at string) int {
		return strings.Compare(r.date, at)
	}); i < len(b.releases) {
		payload.Release = &b.releases[i].name
	}
	for _, commit := range commits {
		payload.Commits = append(payload.Commits, commit.Payload.SHA)
		payload.Authors = append(payload.Authors, commit.Payload.AuthorName)
	}
	slices.Sort(payload.Authors)
	payload.Authors = slices.Compact(payload.Authors)
	touched, err := b.touch(ctx, &payload, commits)
	if err != nil {
		return linkedChange{}, err
	}
	return b.describe(payload, touched, commits), nil
}

// issuesOf returns the issues a change belongs to, by number.
func (b changeBuilder) issuesOf(number int, message string, first kind.GitCommit) []int {
	issues := make(map[int]bool)
	for _, closed := range closedNumbers(message) {
		if _, isPull := b.pulls[closed]; !isPull {
			issues[closed] = true
		}
	}
	mentioned := mentionedNumbers(message)
	if number == 0 && first.PRNumber != nil {
		mentioned = append(mentioned, *first.PRNumber)
	}
	for _, other := range mentioned {
		if _, isIssue := b.issues[other]; isIssue {
			issues[other] = true
		}
	}
	if number != 0 {
		for _, issue := range b.namedByIssue[number] {
			issues[issue] = true
		}
		delete(issues, number)
	}
	return slices.Sorted(maps.Keys(issues))
}

func (b changeBuilder) ciOf(commits []commitNote, pull itemNote, hasPull bool) kind.CICounts {
	heads := make(map[string]bool, len(commits)+1)
	for _, commit := range commits {
		heads[commit.Payload.SHA] = true
	}
	if merge := text(pull.Payload.MergeCommitSHA); hasPull && merge != "" {
		heads[merge] = true
	}
	var total kind.CICounts
	for sha := range heads {
		total.Runs += b.ci[sha].Runs
		total.Failed += b.ci[sha].Failed
	}
	return total
}

// touch counts the files of the commits, each once, and returns the touched modules, those with the most files first.
func (b changeBuilder) touch(ctx context.Context, payload *kind.Change, commits []commitNote) ([]string, error) {
	seen, files := make(map[string]bool), make(map[string]int)
	for _, commit := range commits {
		paths, err := b.pathsOf(ctx, commit.Payload)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			if seen[path] {
				continue
			}
			seen[path] = true
			if module := b.moduleOf(path); module != "" {
				files[module]++
			}
		}
	}
	payload.Files, payload.Modules = len(seen), slices.Sorted(maps.Keys(files))
	return slices.SortedFunc(maps.Keys(files), func(a, b string) int {
		return cmp.Or(cmp.Compare(files[b], files[a]), strings.Compare(a, b))
	}), nil
}

// pathsOf returns the paths of a commit. The note of a large one lists only the first files.
func (b changeBuilder) pathsOf(ctx context.Context, commit kind.GitCommit) ([]string, error) {
	if commit.NFiles > len(commit.Files) {
		return b.rc.Git.ChangedPaths(ctx, commit.SHA)
	}
	paths := make([]string, len(commit.Files))
	for i, file := range commit.Files {
		paths[i] = file.Path
	}
	return paths, nil
}

func (b changeBuilder) moduleOf(path string) string {
	module, known := b.modules[path]
	if !known {
		module, _ = b.rc.Repo.Layout.Module(path)
		b.modules[path] = module
	}
	return module
}

const (
	modulesNamed = 5 // in the subject of a change
	authorsNamed = 3 // in its summary
)

// describe writes the summary and collects what the note is about. touched are the modules, the most changed first.
func (b changeBuilder) describe(payload kind.Change, touched []string, commits []commitNote) linkedChange {
	change := linkedChange{payload: payload, commits: thinker.IDs(commits)}
	named := touched[:min(modulesNamed, len(touched))]

	by := strings.Join(payload.Authors[:min(authorsNamed, len(payload.Authors))], ", ")
	if len(payload.Authors) > authorsNamed {
		by += " and others"
	}
	size := textutil.Count(payload.Files, "file")
	if len(named) > 0 {
		size += " in " + strings.Join(named, ", ")
	}
	if len(touched) > len(named) {
		size += fmt.Sprintf(" and %d more modules", len(touched)-len(named))
	}
	title, date := `"`+textutil.Short(payload.Title, 100)+`"`, day(payload.MergedAt)

	first := commits[0].Payload
	number := first.PRNumber
	if payload.PRNumber != nil {
		number = payload.PRNumber
		change.subjects = []note.Subject{note.About("pr", strconv.Itoa(*number))}
		change.summary = fmt.Sprintf("Pull request #%d %s by %s was merged on %s: %s, %s.", *number, title, by, date,
			textutil.Count(len(commits), "commit"), size)
	} else {
		change.subjects = []note.Subject{note.About("commit", first.SHA)}
		change.summary = fmt.Sprintf("Commit %s %s by %s on %s: %s.", textutil.Truncate(first.SHA, 10), title, by, date, size)
	}
	for _, module := range named {
		change.subjects = append(change.subjects, note.About("module", module))
	}

	if number != nil {
		if pull, known := b.pulls[*number]; known {
			change.related = append(change.related, pull.ID)
		}
	}
	for _, issue := range payload.IssueNumbers {
		if n, known := b.issues[issue]; known {
			change.related = append(change.related, n.ID)
		}
	}
	return change
}

// text returns the text p points to, "" for nil.
func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
