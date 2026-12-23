package board_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
)

// The test binary plays the other processes: it starts itself with this variable set to the name of the process and
// the number of its rounds, and the path of the board as argument.
const childVariable = "CHECKY_TEST_BOARD_PROCESS"

func TestMain(m *testing.M) {
	name := os.Getenv(childVariable)
	if name == "" {
		os.Exit(m.Run())
	}
	if err := ask(context.Background(), os.Args[len(os.Args)-1], name); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

const (
	questions = 15
	askers    = 3
)

// ask writes questions as checky ask does: each run of the thinker keeps the questions of the run before it, whoever
// wrote that. A second thinker of the process writes notes of its own in between.
func ask(ctx context.Context, path, name string) (err error) {
	b, err := board.Open(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	for i := range questions {
		text := name + strconv.Itoa(i)
		question := &note.Note{Kind: "question", Summary: "Question: " + text, Subjects: []note.Subject{note.About("repo", "shop")},
			TimeModel: "event", ValidFrom: startedAt, Status: note.Active, Payload: jsonText(`{"text":%q}`, text), Frame: "repo", Thinker: "ask.cli"}
		if question.ID, err = question.ComputeID(); err != nil {
			return err
		}
		err := b.Update(ctx, func(tx *board.Tx) error {
			before, err := tx.LastRun(ctx, "ask.cli", "repo")
			if err != nil {
				return err
			}
			run := start("ask.cli", text)
			question.RunID = run.ID
			if err := tx.StartRun(ctx, run); err != nil {
				return err
			}
			result := board.RunResult{RunID: run.ID, Status: board.Done, Notes: []*note.Note{question}}
			if before != nil {
				result.Kept = before.OutputIDs
			}
			return tx.FinishRun(ctx, result)
		})
		if err != nil {
			return err
		}
		run := start("t."+name, strconv.Itoa(i))
		if err := b.StartRun(ctx, run); err != nil {
			return err
		}
		own := *question
		own.Summary, own.RunID, own.Thinker = "Own: "+text, run.ID, run.Thinker
		if own.ID, err = own.ComputeID(); err != nil {
			return err
		}
		if err := b.FinishRun(ctx, board.RunResult{RunID: run.ID, Status: board.Done, Notes: []*note.Note{&own}}); err != nil {
			return err
		}
		if current, err := b.IsCurrent(ctx, question.ID); err != nil || !current {
			return fmt.Errorf("question %s is current: %t, %w", text, current, err)
		}
	}
	return nil
}

func TestSeveralProcessesWriteOneBoard(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	processes := make([]*exec.Cmd, askers)
	outputs := make([]bytes.Buffer, askers)
	for i := range processes {
		cmd := exec.CommandContext(t.Context(), must(os.Executable())(t), path)
		cmd.Env = append(os.Environ(), fmt.Sprintf("%s=p%d-", childVariable, i))
		cmd.Stderr = &outputs[i]
		check(t, cmd.Start())
		processes[i] = cmd
	}
	// this process works on the board at the same time
	check(t, ask(t.Context(), path, "here-"))
	for i, cmd := range processes {
		if err := cmd.Wait(); err != nil {
			t.Fatalf("process %d: %v\n%s", i, err, outputs[i].String())
		}
	}

	b := openBoard(t, path)
	last := must(b.LastRun(t.Context(), "ask.cli", "repo"))(t)
	if len(last.OutputIDs) != questions*(askers+1) {
		t.Errorf("%d questions are current, want %d", len(last.OutputIDs), questions*(askers+1))
	}
	var places []int
	for _, run := range must(b.Runs(t.Context()))(t) {
		places = append(places, run.Seq)
	}
	slices.Sort(places)
	if len(slices.Compact(places)) != 2*questions*(askers+1) {
		t.Errorf("runs share a place in the order: %v", places)
	}
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), nil)
}
