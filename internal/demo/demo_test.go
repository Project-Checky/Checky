package demo_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/demo"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
)

// demoShop is the example repository with three more commits, and a demo of it two commits behind main.
func demoShop(t *testing.T) *roundtest.Shop {
	t.Helper()
	shop := roundtest.New(t)
	for _, step := range []string{"1", "2", "3"} {
		shop.Commit(t, "2026-11-2"+step, "Step "+step)
	}
	shop.Git(t, "branch", "demo", "main~2")
	shop.Repo.DefaultRef, shop.Repo.DemoUpstream = "demo", "main"
	shop.Repo.Snapshots = slices.Clone(shop.Repo.Snapshots)
	for i, s := range shop.Repo.Snapshots {
		if s.Ref == "main" {
			shop.Repo.Snapshots[i].Ref = "demo"
		}
	}
	return shop
}

func open(t *testing.T, shop *roundtest.Shop) *demo.Demo {
	t.Helper()
	d, err := demo.Open(t.Context(), shop.Setup, shop.Repo)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestAStepMovesTheDemoOneCommitAndRunsARound(t *testing.T) {
	t.Parallel()
	shop := demoShop(t)
	before := shop.Git(t, "rev-parse", "demo")
	d := open(t, shop)
	if err := d.Step(t.Context(), "shop"); err != nil {
		t.Fatal(err)
	}
	now := shop.Git(t, "rev-parse", "demo")
	if now != shop.Git(t, "rev-parse", "main~1") || shop.Git(t, "rev-parse", "demo~1") != before {
		t.Errorf("the demo moved from %s to %s", before, now)
	}
	said := shop.Said()
	if want := "demo: " + before[:12] + " -> " + now[:12] + " ("; !strings.HasPrefix(said[0], want) || !strings.HasSuffix(said[0], " Step 2)") {
		t.Errorf("said %q", said[0])
	}
	if said[1] != "1 more commits until main" {
		t.Errorf("said %q", said[1])
	}
	m := shop.Manifest(t)
	if !m.Demo || len(m.Rounds) != 1 || m.Rounds[0].Source != "demo" || m.Head() != now {
		t.Errorf("the manifest says %+v", m)
	}
	// one more step reaches main, and a third has nothing to take
	if err := d.Step(t.Context(), "shop"); err != nil {
		t.Fatal(err)
	}
	const want = "demo is at main already: reset the demo with checky demo-reset shop"
	if err := d.Step(t.Context(), "shop"); err == nil || err.Error() != want {
		t.Errorf("got %v", err)
	}
}

func TestAResetPutsTheDemoBack(t *testing.T) {
	t.Parallel()
	shop := demoShop(t)
	d := open(t, shop)
	if err := d.Reset(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	if got := shop.Git(t, "rev-parse", "demo"); got != shop.Git(t, "rev-parse", "main~3") || shop.Manifest(t).Head() != got {
		t.Errorf("the demo is at %s", got)
	}
	// more commits than there are: the first one of the line. Without models the branch has moved all the same.
	shop.Setup.Models = func(llm.Env) (llm.Gateway, error) { return nil, llm.Errorf(llm.ErrUnavailable, "no key") }
	err := open(t, shop).Reset(t.Context(), 1000)
	if _, none := errors.AsType[*round.NoModelsError](err); !none {
		t.Errorf("got %v", err)
	}
	line := strings.Fields(shop.Git(t, "rev-list", "--first-parent", "main"))
	if got := shop.Git(t, "rev-parse", "demo"); got != line[len(line)-1] {
		t.Errorf("the demo is at %s", got)
	}
}

func TestARepositoryThatIsNoDemoOrHasNoBranchIsRefused(t *testing.T) {
	t.Parallel()
	shop := demoShop(t)
	plain := *shop.Repo
	plain.DemoUpstream = ""
	shop.Git(t, "branch", "-D", "demo")
	path := shop.Repo.Path
	for _, tt := range []struct {
		repo *config.Repo
		want string
	}{
		{&plain, "shop is no demo: its repo file has no demo_upstream"},
		{shop.Repo, "the clone " + path + " has no branch demo. Create it with: git -C " + path + " branch demo main~10"},
	} {
		if _, err := demo.Open(t.Context(), shop.Setup, tt.repo); err == nil || err.Error() != tt.want {
			t.Errorf("got %v, want %s", err, tt.want)
		}
	}
}
