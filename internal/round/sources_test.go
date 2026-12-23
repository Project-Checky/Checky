package round

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/github"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// offline is a GitHub nobody can reach. It counts the requests.
type offline struct{ asked *int }

func (offline) Name() string { return "offline" }

func (o offline) Get(context.Context, string, url.Values) (*github.Response, error) {
	*o.asked++
	return nil, &github.APIError{Message: "no connection"}
}

func (o offline) GraphQL(context.Context, string, map[string]any) (*github.Response, error) {
	*o.asked++
	return nil, &github.APIError{Message: "no connection"}
}

// away returns sources without a network: the clone comes from another folder.
func away(cloneFrom string) (sources *Sources, asked *int) {
	asked = new(int)
	return origin{
		connect:  func(context.Context) github.Transport { return offline{asked} },
		cloneURL: func(string) string { return cloneFrom },
		log:      slog.New(slog.DiscardHandler),
	}.sources(), asked
}

func fetchAndListen(t *testing.T, source Source, repo *config.Repo) []string {
	t.Helper()
	var said []string
	if err := source.Fetch(t.Context(), repo, func(line string) { said = append(said, line) }); err != nil {
		t.Fatalf("%s: %v", source.Name, err)
	}
	return said
}

func resolve(t *testing.T, path, ref string) string {
	t.Helper()
	commit, err := gitrepo.New(path).ResolveCommit(t.Context(), ref)
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

func git(t *testing.T, args ...string) {
	t.Helper()
	args = append([]string{"-c", "user.name=Ada", "-c", "user.email=ada@example.com"}, args...)
	if out, err := exec.CommandContext(t.Context(), "git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %q: %v\n%s", args, err, out)
	}
}

func TestAMissingCloneIsMadeAndALaterFetchMovesTheRemoteRef(t *testing.T) {
	t.Parallel()
	origin := thinkertest.Repo(t, "shop")
	sources, _ := away(origin.Path)
	repo := *origin
	repo.Path = filepath.Join(t.TempDir(), "repos", "shop")

	said := fetchAndListen(t, sources.Clone, &repo)
	if want := []string{"no clone of shop in " + repo.Path + ", cloning example/shop"}; !slices.Equal(said, want) {
		t.Errorf("got %q, want %q", said, want)
	}
	if got, want := resolve(t, repo.Path, "origin/main"), resolve(t, origin.Path, "main"); got != want {
		t.Errorf("the clone has %s, want %s", got, want)
	}

	git(t, "-C", origin.Path, "commit", "--quiet", "--allow-empty", "--message", "one more")
	if said := fetchAndListen(t, sources.Clone, &repo); len(said) != 0 {
		t.Errorf("said %q", said)
	}
	if got, want := resolve(t, repo.Path, "origin/main"), resolve(t, origin.Path, "main"); got != want {
		t.Errorf("the clone has %s, want %s", got, want)
	}
}

func TestASourceThatIsAwayStopsNothing(t *testing.T) {
	t.Parallel()
	sources, asked := away("")
	repo := *thinkertest.Repo(t, "shop")
	for _, source := range []Source{sources.GitHub, sources.Reviews} {
		if said := fetchAndListen(t, source, &repo); len(said) != 1 || !strings.Contains(said[0], "cannot read the repository") {
			t.Errorf("%s said %q", source.Name, said)
		}
	}
	*asked, repo.GitHub, repo.Path = 0, "", filepath.Join(t.TempDir(), "nowhere")
	if said := fetchAndListen(t, sources.Clone, &repo); len(said) != 1 || !strings.HasPrefix(said[0], "git fetch failed, the clone of shop stays as it is: ") {
		t.Errorf("got %q", said)
	}
	for _, source := range []Source{sources.GitHub, sources.Reviews} { // without a GitHub name there is nothing to fetch
		if said := fetchAndListen(t, source, &repo); len(said) != 0 || *asked != 0 {
			t.Errorf("%s said %q after %d requests", source.Name, said, *asked)
		}
	}
}

func TestAStopEndsAFetchOfTheClone(t *testing.T) {
	t.Parallel()
	sources, _ := away("")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := sources.Clone.Fetch(ctx, thinkertest.Repo(t, "shop"), func(line string) { t.Errorf("said %q", line) })
	if _, stopped := errors.AsType[*runner.StoppedError](err); !stopped {
		t.Errorf("got %v", err)
	}
}

// The hourly fetch leaves the reviews to their own interval.
func TestTheEndpointsOfASource(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		slow bool
		want []string
	}{{false, []string{"pulls", "issues", "runs", "releases", "deployments"}}, {true, []string{"reviews", "discussions"}}} {
		if got := endpointsOf(tt.slow); !slices.Equal(got, tt.want) {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}
