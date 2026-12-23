package round_test

import (
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
)

// Two boards that start empty end with the same runs, notes and relations.
func TestTwoFullRoundsGiveTheSameBoard(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Setup.Now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	play := func(name string) *recordedtest.Recording {
		shop.Board = shop.Setup.Dirs.Board(name)
		shop.Round(t)
		recording, err := recordedtest.ReadBoard(t.Context(), shop.Read(t))
		if err != nil {
			t.Fatal(err)
		}
		return recording
	}
	first, second := play("one"), play("two")
	if len(first.Notes) == 0 || len(first.Runs) == 0 {
		t.Fatal("the board is empty")
	}
	if differences := recordedtest.Diff(first, second); len(differences) > 0 {
		t.Errorf("the second board differs:\n%s", recordedtest.Report(differences, 20))
	}
}
