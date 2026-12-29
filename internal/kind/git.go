package kind

// GitCommit is one commit on the default branch.
type GitCommit struct {
	SHA        string        `json:"sha" kind:"required"`
	AuthorName string        `json:"author_name" kind:"required"`
	AuthorKey  string        `json:"author_key" kind:"required"` // stable hash of the author e-mail, the e-mail itself is not stored
	AuthorDate string        `json:"author_date" kind:"required"`
	Subject    string        `json:"subject" kind:"required"`
	Body       string        `json:"body"`      // cut to 2000 characters
	BodyRest   string        `json:"body_rest"` // the text after those 2000 characters, up to 20000 more
	PRNumber   *int          `json:"pr_number"` // from the last "(#123)" of the subject that has no double quote after it
	Trailers   []string      `json:"trailers"`  // for example "Co-authored-by: ..."
	Files      []ChangedFile `json:"files"`     // at most 300 entries, the others are in the attachment
	NFiles     int           `json:"n_files"`   // real number of changed files
	IsMerge    bool          `json:"is_merge"`
}

// ChangedFile is a file of a commit with its line counts.
type ChangedFile struct {
	Path    string `json:"path" kind:"required"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

// CommitFiles is the attachment of a git.commit with more files than its payload holds.
type CommitFiles struct {
	Remaining []FileStat `json:"remaining_files"`
}

// RepoSnapshot is the file tree of the repository at one commit. The files are in the attachment, a SnapshotFiles.
type RepoSnapshot struct {
	Label      string                    `json:"label" kind:"required"`
	Commit     string                    `json:"commit" kind:"required"`
	Date       string                    `json:"date" kind:"required"`
	Files      int                       `json:"files" kind:"required"`
	ByLanguage map[string]map[string]int `json:"by_language"` // language -> "files", "bytes" and the number of files per role that occurs
	ByRole     map[string]int            `json:"by_role"`
}

// SnapshotFiles is the attachment of a repo.snapshot.
type SnapshotFiles struct {
	Files []SnapshotFile `json:"files"`
}

// SnapshotFile is one file of a snapshot.
type SnapshotFile struct {
	Path     string  `json:"path"`
	Blob     string  `json:"blob"`
	Size     int64   `json:"size"`
	Language *string `json:"language"`
	Role     string  `json:"role"`   // production | test | generated | other
	Module   *string `json:"module"` // nil when no pattern matches
}

// GithubItem is a pull request or an issue.
type GithubItem struct {
	Number         int      `json:"number" kind:"required"`
	Title          string   `json:"title" kind:"required"`
	Body           string   `json:"body"`      // cut to 4000 characters
	BodyRest       string   `json:"body_rest"` // pull requests only: the text after those 4000 characters
	Author         string   `json:"author"`
	AuthorType     string   `json:"author_type"` // User | Bot
	Labels         []string `json:"labels"`
	State          string   `json:"state"`
	CreatedAt      string   `json:"created_at"`
	ClosedAt       *string  `json:"closed_at"`
	MergedAt       *string  `json:"merged_at"`
	MergeCommitSHA *string  `json:"merge_commit_sha"` // pull requests only, and only when the pull request was merged
	Approved       *bool    `json:"approved"`         // merged pull requests only: approved at or before the merge. nil: the reviews were not read
	URL            string   `json:"url"`
}

func (p *GithubItem) setDefaults() { p.AuthorType = AuthorUser }

// The values of the author types.
const (
	AuthorUser = "User"
	AuthorBot  = "Bot"
)

// PullReview says how one merged pull request was reviewed (docs/adr/0280).
//
// It counts people only: a bot is no reviewer, its inline comments are in BotReviewComments. The author's own
// replies in review threads are not counted. Approvals and ChangesRequested count the latest approving or
// requesting review of each person. ReviewComments counts the inline comments of the latest 50 reviews:
// ReviewsComplete is false when there were more. Comments counts the conversation, bots included.
type PullReview struct {
	Number            int      `json:"number" kind:"required"`
	Author            string   `json:"author"`
	AuthorType        string   `json:"author_type"` // User | Bot
	MergedBy          *string  `json:"merged_by"`
	MergedByType      *string  `json:"merged_by_type"` // User | Bot, nil when unknown
	CreatedAt         string   `json:"created_at"`
	MergedAt          *string  `json:"merged_at"`
	Additions         int      `json:"additions"` // the whole pull request, tests and generated files included
	Deletions         int      `json:"deletions"`
	ChangedFiles      int      `json:"changed_files"`
	Approvals         int      `json:"approvals"`
	Approvers         []string `json:"approvers"`
	ChangesRequested  int      `json:"changes_requested"`
	Reviewers         []string `json:"reviewers"` // logins with a review, an approval or a change request
	ReviewComments    int      `json:"review_comments"`
	BotReviewComments int      `json:"bot_review_comments"`
	ReviewThreads     int      `json:"review_threads"`
	Comments          int      `json:"comments"`
	Reviews           int      `json:"reviews"`
	ReviewsComplete   bool     `json:"reviews_complete"`
	URL               string   `json:"url"`
}

func (p *PullReview) setDefaults() {
	p.AuthorType = AuthorUser
	p.ReviewsComplete = true
}

// PullDiscussion is the discussion of one merged pull request, counted (docs/adr/0315). It holds no login and no
// text: who wrote what stays in the cache file.
//
// Reactions are those of people and outside readers on the pull request and on the comments of people. Emoji are
// counted in the text of people, without code and quotes. CommentsEligible are comments of people with words that
// could be judged for tone, CommentsSampled those of them that are a github.comment note.
type PullDiscussion struct {
	Number            int    `json:"number" kind:"required"`
	MergedAt          string `json:"merged_at" kind:"required"`
	AuthorType        string `json:"author_type"` // User | Bot
	Complete          bool   `json:"complete"`    // false when GitHub held more comments than one query reads
	CommentsPeople    int    `json:"comments_people"`
	CommentsBots      int    `json:"comments_bots"`
	Participants      int    `json:"participants"`
	ReactionsPositive int    `json:"reactions_positive"`
	ReactionsNegative int    `json:"reactions_negative"`
	ReactionsOther    int    `json:"reactions_other"`
	EmojiPositive     int    `json:"emoji_positive"`
	EmojiNegative     int    `json:"emoji_negative"`
	CommentsEligible  int    `json:"comments_eligible"`
	CommentsSampled   int    `json:"comments_sampled"`
	URL               string `json:"url,omitzero" kind:"extra"`
}

func (p *PullDiscussion) setDefaults() {
	p.AuthorType = AuthorUser
	p.Complete = true
}

// PullComment is one comment of a person on a merged pull request, sampled for the tone question (docs/adr/0315).
//
// Text is cleaned: code, quoted lines and links are removed, and every "@login" reads "@someone". There is no
// author field, and no reaction: a new reaction must not change the note and ask the model again. The kind is
// never exported and never found by "checky ask".
type PullComment struct {
	CommentID string `json:"comment_id" kind:"required"`
	Number    int    `json:"number" kind:"required"`
	Type      string `json:"type" kind:"required"` // conversation | review | inline
	CreatedAt string `json:"created_at"`
	MergedAt  string `json:"merged_at" kind:"required"`
	URL       string `json:"url"`
	Text      string `json:"text" kind:"required"`
}

func gitSpecs() []*Spec {
	return []*Spec{
		define[GitCommit](Spec{
			Kind: "git.commit", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 1,
			Description:  "One commit on the default branch.",
			HalfLifeDays: 180, NeedsLocator: true, OnlyLinked: true,
		}),
		define[RepoSnapshot](Spec{
			Kind: "repo.snapshot", Audience: Public, Levels: []int{0}, TimeModel: State, Stage: 1,
			Description:  "The file tree of the repo at one commit.",
			NeedsLocator: true,
		}),
		define[GithubItem](Spec{
			Kind: "github.pull_request", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 1,
			Description:  "One pull request from the GitHub API.",
			HalfLifeDays: 365, NeedsLocator: true, OnlyLinked: true,
		}),
		define[GithubItem](Spec{
			Kind: "github.issue", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 1,
			Description:  "One issue from the GitHub API.",
			HalfLifeDays: 365, NeedsLocator: true, OnlyLinked: true,
		}),
		define[PullReview](Spec{
			Kind: "github.review", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 1,
			Description:  "How one merged pull request was reviewed.",
			HalfLifeDays: 365, NeedsLocator: true, OnlyLinked: true,
		}),
		define[PullDiscussion](Spec{
			Kind: "github.discussion", Audience: BoardOnly, Levels: []int{0}, TimeModel: Event, Stage: 1,
			Description:  "The discussion of one merged pull request, counted.",
			HalfLifeDays: 365, NeedsLocator: true, OnlyLinked: true,
		}),
		define[PullComment](Spec{
			Kind: "github.comment", Audience: BoardOnly, Levels: []int{0}, TimeModel: Event, Stage: 1,
			Description:  "One sampled comment on a merged pull request, cleaned.",
			HalfLifeDays: 365, NeedsLocator: true, OnlyLinked: true,
		}),
	}
}
