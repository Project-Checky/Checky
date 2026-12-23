package status

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func read(t *testing.T, f *File) map[string]any {
	t.Helper()
	data, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func newFile(t *testing.T) *File {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "results", "shop.status.json"))
}

func TestFrequentProgressIsNotWrittenEveryTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFile(t)
		f.Update(func(s *State) { s.Step = 1 })
		f.UpdateSoon(func(s *State) { s.Step = 2 }) // a moment after the last write: kept, not written
		if got := read(t, f)["step"]; got != 1.0 {
			t.Errorf("step %v was written", got)
		}
		f.Update(func(s *State) { s.State = Idle })
		if got := read(t, f)["step"]; got != 2.0 {
			t.Errorf("step %v, want 2", got)
		}
		time.Sleep(writeEvery)
		f.UpdateSoon(func(s *State) { s.Step = 3 })
		if got := read(t, f)["step"]; got != 3.0 {
			t.Errorf("step %v, want 3", got)
		}
	})
}

func TestTheHeartbeatWritesWhileALongStepSaysNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFile(t)
		f.Update(func(s *State) { s.State = Running })
		first := read(t, f)["updated_at"]
		stop := f.KeepAlive(BeatEvery)
		time.Sleep(BeatEvery + time.Second)
		second := read(t, f)["updated_at"]
		if second == first {
			t.Error("a running round was not written again")
		}
		f.Update(func(s *State) { s.State = Idle })
		ended := read(t, f)["updated_at"]
		time.Sleep(2 * BeatEvery)
		if got := read(t, f)["updated_at"]; got != ended {
			t.Error("a round that ended was written again")
		}
		stop()
		stop()
	})
}

func TestFailLoadAndEvents(t *testing.T) {
	t.Parallel()
	f := newFile(t)
	f.Update(func(s *State) {
		s.State, s.Source, s.Interval, s.Current = Running, "watch", new(60), &Current{Thinker: "t"}
		for i := range eventsKept + 5 {
			s.AddEvent(Event{Notes: i})
		}
	})
	loaded := Load(f.path)
	loaded.Fail("it broke")
	got := read(t, loaded)
	if got["state"] != "failed" || got["error"] != "it broke" || got["current"] != nil || got["source"] != "watch" || got["interval"] != 60.0 {
		t.Errorf("got %v", got)
	}
	events, _ := got["events"].([]any)
	if last := loaded.State().Events[eventsKept-1]; len(events) != eventsKept || last.Notes != eventsKept+4 {
		t.Errorf("%d events, the last one is %+v", len(events), last)
	}
	if empty := Load(filepath.Join(t.TempDir(), "none")).State(); empty.State != "" {
		t.Errorf("a missing file gives %+v", empty)
	}
}

func TestANilFileWritesNothing(t *testing.T) {
	t.Parallel()
	var f *File
	f.Update(func(*State) { t.Error("called") })
	f.Fail("x")
	f.KeepAlive(time.Second)()
	if f.State().State != "" {
		t.Error("a nil file has a state")
	}
}

func TestAFileThatCannotBeWrittenIsNoError(t *testing.T) {
	t.Parallel()
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := New(filepath.Join(blocked, "shop.status.json"))
	f.Update(func(s *State) { s.Step = 1 })
	if f.State().Step != 1 {
		t.Error("the state was lost")
	}
}
