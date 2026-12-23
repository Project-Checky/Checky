package round

import (
	"context"
	"errors"
	"fmt"

	"github.com/Project-Checky/Checky/internal/backup"
	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/config/logfile"
	"github.com/Project-Checky/Checky/internal/status"
)

const rebuildCommand = "rebuild"

// Rebuild sets the board of a repository aside and runs everything again from nothing. It returns the id of the backup,
// "" when there was no board.
//
// What stays is what Checky did not derive: the clone, the GitHub cache, the review log, which the new board reads
// again, and the usage log. The export stays until the new board writes its own, so the pages show the old analysis
// while the new one is built (docs/adr/0293).
func (s Setup) Rebuild(ctx context.Context, repo *config.Repo, fetch bool) (aside string, err error) {
	s = s.WithDefaults()
	gateway, err := s.Gateway()
	if err != nil {
		return "", err
	}
	log := logfile.Part(s.Log, "rebuild")
	file := s.startStatus(repo.Name, rebuildCommand, s.Sources.Clone.Phase)
	defer func() {
		if err != nil {
			s.LogBroken("rebuild", repo.Name+": rebuild broke", err)
			if ctx.Err() != nil { // wherever the stop came, a reader sees the same words
				err = Stopped(ctx)
			}
			s.fail(repo.Name, rebuildCommand, err)
		}
	}()
	// The fetch comes first: it takes minutes for a long history, and the board stays in place meanwhile. A watcher that
	// finds no board would start the analysis from zero itself, with its own budget.
	if fetch {
		if err := s.fetchAll(ctx, repo, file); err != nil {
			return "", err
		}
	}
	file.Update(func(state *status.State) { state.Phase, state.Detail = new("setting the board aside"), nil })
	path := s.Dirs.Board(repo.Name)
	if aside, err = s.setAside(ctx, repo.Name, path); err != nil {
		return "", err
	}
	if aside == "" {
		s.Say(repo.Name + " had no board")
	} else {
		s.Say(fmt.Sprintf("the board of %s is set aside as %s", repo.Name, aside))
	}
	log.Info(repo.Name+": rebuild: board set aside", "backup", aside)
	file.Update(func(state *status.State) { state.Phase = new("starting the analysis from zero") })
	s.Say(fmt.Sprintf("rebuilding %s with models %s", repo.Name, gateway.Mode()))
	_, err = s.Run(ctx, Cycle{Repo: repo, Board: path, Gateway: gateway, Source: rebuildCommand})
	return aside, err
}

// fetchAll updates every source, also the slow ones: a rebuild is the whole data (docs/adr/0342). It goes on without a
// source that breaks, with what is there. Only the end of ctx is an error.
func (s Setup) fetchAll(ctx context.Context, repo *config.Repo, file *status.File) error {
	defer file.KeepAlive(status.BeatEvery)()
	log := logfile.Part(s.Log, "rebuild")
	for _, source := range s.Sources.all() {
		log.Info(repo.Name + ": rebuild: " + source.Phase)
		err := s.fetch(ctx, repo, source, file)
		if ctx.Err() != nil {
			return Stopped(ctx)
		}
		if err != nil {
			log.Error(repo.Name+": rebuild: "+source.Name+" failed, going on with what is there", "error", err)
			s.Warn(fmt.Sprintf("%s failed, the rebuild goes on with what is there: %v", source.Name, err))
		}
	}
	return nil
}

func (s Setup) setAside(ctx context.Context, repo, path string) (id string, err error) {
	lock, err := board.Lock(ctx, path, Waiting(s.Warn, repo))
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	return backup.In(s.Dirs.Data, repo).SetAside(ctx, path, s.waitingForQuestions(repo))
}

func (s Setup) waitingForQuestions(repo string) func() {
	return func() { s.Warn("Waiting for questions on " + repo + ".") }
}

// Restore puts a board that was set aside back in place, sets the current one aside and writes the export. The error is a
// *backup.UnusableError when the backup is refused, and then nothing has moved.
func (s Setup) Restore(ctx context.Context, repo *config.Repo, id string) (err error) {
	s = s.WithDefaults()
	path := s.Dirs.Board(repo.Name)
	lock, err := board.Lock(ctx, path, Waiting(s.Warn, repo.Name))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	aside, err := backup.In(s.Dirs.Data, repo.Name).Restore(ctx, path, id, s.waitingForQuestions(repo.Name))
	if err != nil {
		return err
	}
	folder, err := s.exportRecorded(ctx, repo, path)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("restored %s, exported to %s", id, folder)
	if aside != "" {
		text += ". The board before is set aside as " + aside
	}
	s.Say(text)
	return nil
}

// exportRecorded writes the export with the frames the board has recorded.
func (s Setup) exportRecorded(ctx context.Context, repo *config.Repo, path string) (folder string, err error) {
	exporter, err := s.Exporter()
	if err != nil {
		return "", err
	}
	b, err := board.Open(ctx, path)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	return exporter.Export(ctx, repo, b, nil)
}
