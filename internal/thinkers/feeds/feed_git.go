package feeds

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	maxFilesPerCommit = 300
	maxBody           = 2000
	maxBodyRest       = 20000 // what is kept of a longer message after the body, so a credit at its end is not lost
)

// feedGit writes the commits of the default branch and the file tree of every snapshot.
//
// A thinker has one frame type, and this feeder writes two kinds. It runs in the frame repo and writes the repo.snapshot
// notes of all snapshot frames itself, so all of them sit in the frame repo. A thinker that needs "its" snapshot consumes
// Own("repo.snapshot"): it sees only the note with the commit of its frame, and a new head is no new input for an older
// snapshot. It names that note as the source of what it writes. See docs/adr/0030 and 0330.
//
// The e-mail of the author is stored only as a hash. Subject, body and trailers are stored as written, because later
// thinkers read markers in them.
type feedGit struct{}

func (feedGit) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.git", Version: "1.2.0", Type: thinker.Feeder, Level: 0, Stage: 1, Frame: note.RepoFrame,
		Sources:  []string{"git clone"},
		Produces: []string{"git.commit", "repo.snapshot"},
	}
}

func (feedGit) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	head, err := rc.Git.ResolveCommit(ctx, rc.Repo.DefaultRef)
	if err != nil {
		return nil, err
	}
	var snapshots [][2]string
	for _, frame := range rc.Snapshots() {
		snapshots = append(snapshots, [2]string{frame.Label, frame.Commit})
	}
	return struct {
		Head         string         `json:"head"`
		HistorySince string         `json:"history_since"`
		Snapshots    [][2]string    `json:"snapshots"`
		GitHub       string         `json:"github"`
		Files        kind.ModuleMap `json:"files"` // everything that shapes the language, role and module of a file
	}{head, rc.Repo.HistorySince, snapshots, rc.Repo.GitHub, rc.Repo.Layout.ModuleMap()}, nil
}

func (feedGit) Run(ctx context.Context, rc *thinker.Run) error {
	commits, err := rc.Git.Log(ctx, rc.Repo.DefaultRef, rc.Repo.HistorySince)
	if err != nil {
		return err
	}
	for _, commit := range commits {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := rc.Emit(commitNote(commit, rc.Repo)); err != nil {
			return err
		}
	}
	rc.Logf("%d commits since %s", len(commits), rc.Repo.HistorySince)
	files := fileFacts{layout: rc.Repo.Layout, known: make(map[string]fileFact)}
	for _, frame := range rc.Snapshots() {
		tree, err := rc.Git.Tree(ctx, frame.Commit)
		if err != nil {
			return err
		}
		if _, err := rc.Emit(snapshotNote(frame, tree, files, rc.Repo)); err != nil {
			return err
		}
	}
	return nil
}

func commitNote(commit gitrepo.Commit, repo *config.Repo) note.Draft {
	date := isotime.FromUnix(commit.AuthorTime)
	files := slices.SortedFunc(slices.Values(commit.Files), func(a, b gitrepo.FileStat) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Added, b.Added), cmp.Compare(a.Deleted, b.Deleted))
	})
	key := sha256.Sum256([]byte(strings.ToLower(textutil.TrimSpace(commit.AuthorEmail))))
	payload := kind.GitCommit{
		SHA: commit.SHA, AuthorName: commit.AuthorName, AuthorKey: hex.EncodeToString(key[:])[:16], AuthorDate: date,
		Subject: commit.Subject, Body: textutil.Truncate(commit.Body, maxBody),
		BodyRest: textutil.Slice(commit.Body, maxBody, maxBody+maxBodyRest),
		PRNumber: pullRequestOf(commit.Subject), Trailers: trailers(commit.Body),
		NFiles: len(files), IsMerge: len(commit.Parents) > 1,
	}
	var overflow []kind.FileStat
	for i, file := range files {
		if i < maxFilesPerCommit {
			payload.Files = append(payload.Files, kind.ChangedFile{Path: file.Path, Added: file.Added, Deleted: file.Deleted})
		} else {
			overflow = append(overflow, kind.FileStat{Path: file.Path, Added: file.Added, Deleted: file.Deleted})
		}
	}
	draft := note.Draft{
		Kind: "git.commit", Payload: payload, ValidFrom: date, Locator: commitLocator(repo, commit.SHA, "commit"),
		Subjects: []note.Subject{note.About("commit", commit.SHA)},
		Summary: fmt.Sprintf("Commit %s by %s on %s: %s", textutil.Truncate(commit.SHA, 10), commit.AuthorName, date[:10],
			textutil.Truncate(commit.Subject, 200)),
	}
	if payload.PRNumber != nil {
		draft.Subjects = append(draft.Subjects, note.About("pr", strconv.Itoa(*payload.PRNumber)))
	}
	if len(overflow) > 0 {
		draft.Attachment = kind.CommitFiles{Remaining: overflow}
	}
	return draft
}

var pullRequestMark = regexp.MustCompile(`\(#(\d+)\)`)

// pullRequestOf returns the number in the last "(#123)" of a subject, when no double quote follows it. Hadoop subjects go
// on after the number ("... (#9002). Contributed by X."). A quoted revert ('Revert "... (#123)"') names the pull request
// of another commit.
func pullRequestOf(subject string) *int {
	marks := pullRequestMark.FindAllStringSubmatchIndex(subject, -1)
	if len(marks) == 0 {
		return nil
	}
	last := marks[len(marks)-1]
	number, err := strconv.Atoi(subject[last[2]:last[3]])
	if err != nil || strings.Contains(subject[last[1]:], `"`) {
		return nil
	}
	return &number
}

// notSpace is one character that is no white space in the sense of textutil.IsSpace.
const notSpace = `[^\t-\r\x{1c}-\x{20}\x{85}\p{Z}]`

var (
	trailerLine   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*: ` + notSpace)
	byTrailerLine = regexp.MustCompile(`^(?i:[A-Za-z][A-Za-z-]*-by): ` + notSpace)
)

// trailers returns the trailer lines of a commit message: the last paragraph when every line of it is a trailer, plus
// every "...-by:" line anywhere, because a squash merge puts co-authors in the middle.
func trailers(body string) []string {
	lines := textutil.Lines(body)
	for i, line := range lines {
		lines[i] = textutil.TrimSpace(line)
	}
	end := len(lines)
	for end > 0 && lines[end-1] == "" {
		end--
	}
	start := end
	for start > 0 && lines[start-1] != "" {
		start--
	}
	var found []string
	if !slices.ContainsFunc(lines[start:end], func(line string) bool { return !trailerLine.MatchString(line) }) {
		found = slices.Clone(lines[start:end])
	}
	for _, line := range lines {
		if byTrailerLine.MatchString(line) && !slices.Contains(found, line) {
			found = append(found, line)
		}
	}
	return found
}

// fileFact is what the layout says about a path.
type fileFact struct {
	language, module *string
	role             string
}

// fileFacts remembers the facts of a path for the other snapshots, which share most of their files.
type fileFacts struct {
	layout *config.Layout
	known  map[string]fileFact
}

func (f fileFacts) of(path string) fileFact {
	fact, ok := f.known[path]
	if !ok {
		module, _ := f.layout.Module(path)
		fact = fileFact{language: optional(f.layout.Language(path)), module: optional(module), role: f.layout.Role(path)}
		f.known[path] = fact
	}
	return fact
}

func snapshotNote(frame note.Frame, tree []gitrepo.TreeEntry, facts fileFacts, repo *config.Repo) note.Draft {
	files := make([]kind.SnapshotFile, 0, len(tree))
	byLanguage, byRole := make(map[string]map[string]int), make(map[string]int)
	for _, entry := range tree {
		fact := facts.of(entry.Path)
		files = append(files, kind.SnapshotFile{
			Path: entry.Path, Blob: entry.Blob, Size: entry.Size, Language: fact.language, Role: fact.role, Module: fact.module,
		})
		byRole[fact.role]++
		if fact.language == nil {
			continue
		}
		stats := byLanguage[*fact.language]
		if stats == nil {
			stats = make(map[string]int)
			byLanguage[*fact.language] = stats
		}
		stats["files"]++
		stats["bytes"] += int(entry.Size)
		stats[fact.role]++
	}
	return note.Draft{
		Kind: "repo.snapshot", ValidFrom: frame.Date, Locator: commitLocator(repo, frame.Commit, "tree"),
		Subjects: []note.Subject{note.About("repo", repo.Name)},
		Payload: kind.RepoSnapshot{
			Label: frame.Label, Commit: frame.Commit, Date: frame.Date, Files: len(files), ByLanguage: byLanguage, ByRole: byRole,
		},
		Attachment: kind.SnapshotFiles{Files: files},
		Summary: fmt.Sprintf("File tree of %s at %s (%s, %s): %d files, %d production, %d test", repo.Name, frame.Label,
			textutil.Truncate(frame.Commit, 10), textutil.Truncate(frame.Date, 10), len(files), byRole[config.RoleProduction],
			byRole[config.RoleTest]),
	}
}

func commitLocator(repo *config.Repo, sha, page string) *note.Locator {
	locator := &note.Locator{Commit: sha}
	if repo.GitHub != "" {
		locator.URL = new(repo.URL() + "/" + page + "/" + sha)
	}
	return locator
}
