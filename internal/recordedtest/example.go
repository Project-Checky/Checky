// Package recordedtest compares what Checky does with recorded rounds.
//
// The folder testdata of the checkout holds two example repositories and what complete rounds over them wrote, see
// testdata/README.md. A Recording is such a round, read from there or from a board. Play runs the rounds of a variant
// from an empty board, and Diff says where two recordings differ, in words for a reader.
//
// The package does not import the catalogue, because the tests of the thinkers use it: a caller passes the thinkers.
package recordedtest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
)

// Variant names a recorded course of rounds over an example repository.
type Variant string

// The variants. Shop has only Off and Fake.
const (
	Off     Variant = "off"     // one round without models
	Fake    Variant = "fake"    // one round with the fake models
	Round2  Variant = "round2"  // Fake, and a second round after the head has moved
	Refused Variant = "refused" // like Fake, but every seventh request is refused
	Resumed Variant = "resumed" // Refused, and a second round that refuses nothing
)

// Variants returns the recorded variants of each example repository.
func Variants() map[string][]Variant {
	return map[string][]Variant{"shop": {Off, Fake}, "bazaar": {Off, Fake, Round2, Refused, Resumed}}
}

// round is one round of a variant.
type round struct {
	recorded    Variant // the golden data that shows the board after this round
	mode        llm.Mode
	refuseEvery int
	moved       bool // the head and the cache are those of the second round
	now         time.Time
}

func (v Variant) rounds() ([]round, error) {
	first := round{recorded: v, mode: llm.ModeFake, now: clock(firstRound)}
	second := round{recorded: v, mode: llm.ModeFake, now: clock(secondRound)}
	const refuseEvery = 7
	switch v {
	case Off:
		first.mode = llm.ModeOff
		return []round{first}, nil
	case Fake:
		return []round{first}, nil
	case Refused:
		first.refuseEvery = refuseEvery
		return []round{first}, nil
	case Round2:
		first.recorded, second.moved = Fake, true
		return []round{first, second}, nil
	case Resumed:
		first.recorded, first.refuseEvery = Refused, refuseEvery
		return []round{first, second}, nil
	}
	return nil, fmt.Errorf("unknown variant %q", v)
}

// The times of the recorded rounds.
const (
	firstRound  = "2026-12-01T00:00:00Z"
	secondRound = "2026-12-02T00:00:00Z"
)

// Clock is a clock that stands still at the time all records of the last round of a variant carry.
func Clock(v Variant) func() time.Time {
	now := firstRound
	if v == Round2 || v == Resumed {
		now = secondRound
	}
	return func() time.Time { return clock(now) }
}

func clock(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err) // one of the constants above
	}
	return t
}

// Root returns the folder of the checkout.
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// ConfigDir returns the ranking, the personas and the models the recordings were made with. They are a copy of config/ from
// that time, so tuning a weight there changes no recording.
func ConfigDir() string { return filepath.Join(Root(), "testdata", "config") }

func testdata(example string) string { return filepath.Join(Root(), "testdata", example) }

// movedFolder holds the clones of the second round, inside of the folder with the clones.
const movedFolder = "round2"

// Clone unpacks an example repository into the folder clones, as OpenRepo expects it. moved is its state at the time
// of the second round, which only bazaar has.
func Clone(ctx context.Context, example, clones string, moved bool) error {
	target, branch := filepath.Join(clones, example), "main"
	if moved {
		target, branch = filepath.Join(clones, movedFolder, example), "round2"
	}
	commands := [][]string{{"clone", "--quiet", "--branch", branch, filepath.Join(testdata(example), "repo.bundle"), target}}
	if moved { // the branch the configuration names has moved
		commands = append(commands, []string{"-C", target, "checkout", "--quiet", "-B", "main", "origin/" + branch})
	}
	for _, args := range commands {
		command := exec.CommandContext(ctx, "git", args...)
		command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if output, err := command.CombinedOutput(); err != nil {
			return fmt.Errorf("clone %s: git %s: %w\n%s", example, strings.Join(args, " "), err, output)
		}
	}
	return nil
}

// CloneFor unpacks what the rounds of a variant read.
func CloneFor(ctx context.Context, example string, variant Variant, clones string) error {
	if err := Clone(ctx, example, clones, false); err != nil || variant != Round2 {
		return err
	}
	return Clone(ctx, example, clones, true)
}

// OpenRepo returns the configuration of an example repository over the clone that Clone made.
func OpenRepo(example, clones string, moved bool) (*config.Repo, error) {
	folder, cache := testdata(example), "cache"
	if moved {
		clones, cache = filepath.Join(clones, movedFolder), "cache-round2"
	}
	text, err := os.ReadFile(filepath.Join(folder, "config.yaml"))
	if err != nil {
		return nil, fmt.Errorf("example %s: %w", example, err)
	}
	paths := strings.NewReplacer("${CHECKY_REPOS}", clones, "${CHECKY_FIXTURE_CACHE}", filepath.Join(folder, cache))
	dirs := config.Dirs{Root: Root(), Config: ConfigDir(), Data: clones, Repos: clones}
	return dirs.ParseRepo([]byte(paths.Replace(string(text))))
}

// Env is an environment without a variable but the one that switches the kept answers off.
func Env(name string) string {
	if name == "CHECKY_LLM_CACHE" {
		return "off"
	}
	return ""
}
