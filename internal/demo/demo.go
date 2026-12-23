// Package demo steps a demo through the real history of its clone.
//
// The repo file of a demo names a local branch as default_ref and the real ref as demo_upstream. A step moves the branch
// one commit forward on the first-parent line of the upstream and runs one round, so a reader sees what a new commit
// does: the head moves, the thinkers run, the pages change. A reset puts the branch some commits back. Both work on real
// commits, and git fetch never moves a local branch (docs/adr/0315).
package demo

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/config/logfile"
	"github.com/Project-Checky/Checky/internal/export"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Demo is a repository whose head follows another ref.
type Demo struct {
	setup round.Setup
	repo  *config.Repo
	git   *gitrepo.Repo
}

// Open returns the demo of a repository. A repo file that is no demo and a clone without the branch are errors.
func Open(ctx context.Context, setup round.Setup, repo *config.Repo) (*Demo, error) {
	if repo.DemoUpstream == "" {
		return nil, fmt.Errorf("%s is no demo: its repo file has no demo_upstream", repo.Name)
	}
	d := &Demo{setup: setup.WithDefaults(), repo: repo, git: gitrepo.New(repo.Path)}
	if _, err := d.output(ctx, "rev-parse", "--verify", d.ref()); err != nil {
		_, refused := errors.AsType[*exec.ExitError](err)
		if ctx.Err() != nil || !refused && !errors.Is(err, gitrepo.ErrNotRepository) {
			return nil, err
		}
		return nil, fmt.Errorf("the clone %[1]s has no branch %[2]s. Create it with: git -C %[1]s branch %[2]s %[3]s~10",
			repo.Path, repo.DefaultRef, repo.DemoUpstream)
	}
	return d, nil
}

// Step moves the branch one commit forward and runs one round. name is how the user calls the repository, for the
// command an error suggests.
func (d *Demo) Step(ctx context.Context, name string) error {
	ahead, err := d.output(ctx, "rev-list", "--first-parent", "--reverse", d.ref()+".."+d.repo.DemoUpstream)
	if err != nil {
		return err
	}
	commits := strings.Fields(ahead)
	if len(commits) == 0 {
		return fmt.Errorf("%s is at %s already: reset the demo with checky demo-reset %s", d.repo.DefaultRef, d.repo.DemoUpstream, name)
	}
	if err := d.move(ctx, commits[0], "moving the demo one commit forward"); err != nil {
		return err
	}
	d.setup.Say(fmt.Sprintf("%d more commits until %s", len(commits)-1, d.repo.DemoUpstream))
	return d.round(ctx)
}

// Reset puts the branch some commits behind the upstream, at most at the first one, and runs one round.
func (d *Demo) Reset(ctx context.Context, behind int) error {
	line, err := d.output(ctx, "rev-list", "--first-parent", d.repo.DemoUpstream)
	if err != nil {
		return err
	}
	commits := strings.Fields(line)
	if len(commits) == 0 || behind < 0 {
		return fmt.Errorf("%s has no commit %d behind it", d.repo.DemoUpstream, behind)
	}
	if err := d.move(ctx, commits[min(behind, len(commits)-1)], fmt.Sprintf("setting the demo %d commits back", behind)); err != nil {
		return err
	}
	return d.round(ctx)
}

func (d *Demo) ref() string { return "refs/heads/" + d.repo.DefaultRef }

func (d *Demo) output(ctx context.Context, args ...string) (string, error) {
	text, err := d.git.Output(ctx, args...)
	return strings.TrimSpace(text), err
}

// move points the branch at a commit and says so.
func (d *Demo) move(ctx context.Context, target, phase string) error {
	old, err := d.output(ctx, "rev-parse", d.ref())
	if err != nil {
		return err
	}
	status.Load(export.StatusPath(d.setup.Dirs.Results, d.repo.Name)).Update(func(s *status.State) {
		s.State, s.Source, s.Phase = status.Running, "demo", &phase
		s.Detail, s.Current, s.Events, s.Error = nil, nil, nil, nil
	})
	if _, err := d.output(ctx, "branch", "-f", d.repo.DefaultRef, target); err != nil {
		return err
	}
	subject, err := d.output(ctx, "log", "-1", "--format=%h %s", target)
	if err != nil {
		return err
	}
	from, to := textutil.Truncate(old, 12), textutil.Truncate(target, 12)
	d.setup.Say(fmt.Sprintf("%s: %s -> %s (%s)", d.repo.DefaultRef, from, to, subject))
	logfile.Part(d.setup.Log, "demo").Info(fmt.Sprintf("%s: demo %s moved from %s to %s: %s", d.repo.Name, d.repo.DefaultRef, from, to, subject))
	return nil
}

// round runs one round without a fetch.
func (d *Demo) round(ctx context.Context) error {
	gateway, err := d.setup.Gateway()
	if err != nil {
		return err
	}
	_, err = d.setup.Run(ctx, round.Cycle{Repo: d.repo, Board: d.setup.Dirs.Board(d.repo.Name), Gateway: gateway, Source: "demo"})
	if err != nil {
		d.setup.LogBroken("demo", d.repo.Name+": round of the demo broke", err)
	}
	return err
}
