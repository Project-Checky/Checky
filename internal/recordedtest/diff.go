package recordedtest

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	// shown of one sort in one run: one mistake often changes every note.
	shown = 5
	// diffShown is how much of the difference between two large values helps.
	diffShown = 4000
)

// Diff returns every difference between a recorded and a played course of rounds, each as a text for a reader: "-" is
// recorded, "+" is played. The runs of standIns are not compared, only what they left, see StandIns.
func Diff(recorded, played *Recording, standIns ...string) []string {
	out := slices.Clone(played.Problems)
	if diff := gocmp.Diff(recorded.Frames, played.Frames); diff != "" {
		out = append(out, "frames of the analysis:\n"+diff)
	}
	out = append(out, diffOrder(recorded, played, standIns)...)
	out = append(out, DiffRuns(recorded, played, standIns...)...)
	out = append(out, diffReplaced(recorded, played)...)
	return append(out, DiffRequests(recorded.Requests, played.Requests)...)
}

// DiffRuns compares the runs of each thinker and frame one by one: how they ended, their notes, attachments, relations
// and refused items.
func DiffRuns(recorded, played *Recording, standIns ...string) []string {
	want, got := recorded.byWriter(), played.byWriter()
	var out []string
	for _, w := range writers(want, got) {
		title := w.thinker + " in " + w.frame
		if slices.Contains(standIns, w.thinker) {
			// a stand-in may run once more, because it does not know the scope of its inputs
			want[w], got[w] = currentOf(want[w]), currentOf(got[w])
		}
		if len(want[w]) != len(got[w]) {
			out = append(out, fmt.Sprintf("%s: %d recorded runs, %d now", title, len(want[w]), len(got[w])))
		}
		for i := range min(len(want[w]), len(got[w])) {
			before, now := want[w][i], got[w][i]
			if len(want[w]) > 1 {
				title = fmt.Sprintf("%s, run %d", w.thinker+" in "+w.frame, i+1)
			}
			if diff := gocmp.Diff(endOf(before), endOf(now), cmpopts.EquateEmpty()); diff != "" && !slices.Contains(standIns, w.thinker) {
				out = append(out, title+", the run:\n"+diff)
			}
			if before.Current && now.Current {
				out = append(out, prefixed(title, diffOutput(recorded, played, before, now))...)
			}
		}
	}
	return out
}

func prefixed(title string, texts []string) []string {
	for i := range texts {
		texts[i] = title + ", " + texts[i]
	}
	return texts
}

func (rec *Recording) byWriter() map[writer][]Run {
	runs := make(map[writer][]Run)
	for _, r := range rec.Runs {
		runs[r.writer()] = append(runs[r.writer()], r)
	}
	return runs
}

func writers(want, got map[writer][]Run) []writer {
	all := maps.Clone(want)
	maps.Copy(all, got)
	return slices.SortedFunc(maps.Keys(all), func(a, b writer) int {
		return strings.Compare(a.thinker+" "+a.frame, b.thinker+" "+b.frame)
	})
}

func currentOf(runs []Run) []Run {
	return slices.DeleteFunc(slices.Clone(runs), func(r Run) bool { return !r.Current })
}

// end is what is comparable of how a run ended. Its id and the hash of its input depend on the code.
type end struct {
	Status, Version, Type, StartedAt string
	Current                          bool
	Inputs, Outputs                  int
	Models, Model, Error             string
	Refused                          []note.Rejection
}

func endOf(r Run) end {
	firstLine, _, _ := strings.Cut(r.Error, "\n")
	return end{
		Status: string(r.Status), Version: r.Version, Type: r.Type, StartedAt: r.StartedAt, Current: r.Current, Inputs: r.InputCount,
		Outputs: r.Outputs, Models: r.Models, Model: r.Model, Error: firstLine, Refused: r.Rejected,
	}
}

// diffOrder compares in which order the runs were made.
func diffOrder(recorded, played *Recording, standIns []string) []string {
	order := func(rec *Recording) []writer {
		var all []writer
		for _, r := range rec.Runs {
			if !slices.Contains(standIns, r.Thinker) {
				all = append(all, r.writer())
			}
		}
		return all
	}
	want, got := order(recorded), order(played)
	for i := range min(len(want), len(got)) {
		if want[i] != got[i] {
			return []string{fmt.Sprintf("order of the runs: run %d was %s in %s, now it is %s in %s",
				i+1, want[i].thinker, want[i].frame, got[i].thinker, got[i].frame)}
		}
	}
	return nil // another number of runs is reported with their thinker
}

// diffReplaced compares the notes that no current run holds any more.
func diffReplaced(recorded, played *Recording) []string {
	want, got := recorded.replaced(), played.replaced()
	missing, extra := without(want, got), without(got, want)
	if len(missing)+len(extra) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("notes that are no longer current: %d missing, %d new\n%s", len(missing), len(extra),
		strings.Join(append(listed(recorded, "- ", missing), listed(played, "+ ", extra)...), "\n"))}
}

func listed(rec *Recording, sign string, ids []string) []string {
	var lines []string
	for _, id := range ids[:min(shown, len(ids))] {
		n := rec.Notes[id]
		lines = append(lines, fmt.Sprintf("%s%s %s of %s: %s", sign, id, n.Kind, n.Thinker, n.Summary))
	}
	return lines
}

func (rec *Recording) replaced() []string {
	current := make(map[string]bool)
	for _, r := range rec.Runs {
		if r.Current {
			for _, id := range r.OutputIDs {
				current[id] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(rec.Notes)), func(id string) bool { return current[id] })
}

// without returns the items of a that b lacks.
func without(a, b []string) []string {
	in := make(map[string]bool, len(b))
	for _, item := range b {
		in[item] = true
	}
	return slices.DeleteFunc(slices.Clone(a), func(item string) bool { return in[item] })
}

func diffOutput(recorded, played *Recording, before, now Run) []string {
	out, renamed := diffNotes(recorded, played, before, now)
	// a changed note has other relations because of its id alone: only what is left then is a difference of its own
	same := slices.Clone(now.Relations)
	for i, rel := range same {
		same[i].Src, same[i].Dst = cmp.Or(renamed[rel.Src], rel.Src), cmp.Or(renamed[rel.Dst], rel.Dst)
	}
	want, got := relationTexts(before.Relations), relationTexts(same)
	missing, extra := without(want, got), without(got, want)
	if len(missing)+len(extra) > 0 {
		lines := []string{fmt.Sprintf("relations: %d missing, %d new", len(missing), len(extra))}
		for _, rel := range missing[:min(shown, len(missing))] {
			lines = append(lines, "- "+rel)
		}
		for _, rel := range extra[:min(shown, len(extra))] {
			lines = append(lines, "+ "+rel)
		}
		out = append(out, strings.Join(lines, "\n"))
	}
	return out
}

func relationTexts(relations []note.Relation) []string {
	var out []string
	for _, rel := range relations {
		confidence := "without confidence"
		if rel.Confidence != nil {
			confidence = textutil.Float(*rel.Confidence)
		}
		out = append(out, strings.Join([]string{rel.Src, string(rel.Type), rel.Dst, rel.Selector, confidence}, " "))
	}
	slices.Sort(out)
	return out
}

// DiffRequests compares the requests of each thinker in their order.
func DiffRequests(recorded, played []Request) []string {
	byThinker := func(all []Request) map[string][]Request {
		sorted := make(map[string][]Request)
		for _, r := range all {
			sorted[r.Thinker] = append(sorted[r.Thinker], r)
		}
		return sorted
	}
	want, got := byThinker(recorded), byThinker(played)
	names := maps.Clone(want)
	maps.Copy(names, got)
	var out []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		found := 0
		if len(want[name]) != len(got[name]) {
			out = append(out, fmt.Sprintf("%s: %d recorded requests to the models, %d now", name, len(want[name]), len(got[name])))
		}
		for i := range min(len(want[name]), len(got[name])) {
			if diff := diffRequest(want[name][i], got[name][i]); diff != "" && found < shown {
				found++
				out = append(out, fmt.Sprintf("%s, request %d, recorded in %s:\n%s", name, i+1, want[name][i].Frame, diff))
			}
		}
	}
	return out
}

func diffRequest(want, got Request) string {
	before, err := want.inOneForm()
	if err != nil {
		return err.Error()
	}
	now, err := got.inOneForm()
	if err != nil {
		return err.Error()
	}
	if diff := gocmp.Diff(before, now); diff != "" {
		return textutil.Truncate(diff, diffShown)
	}
	answer, err := want.answerValue()
	if err != nil {
		return err.Error()
	}
	answered, err := got.answerValue()
	if err != nil {
		return err.Error()
	}
	if diff := gocmp.Diff(answer, answered); diff != "" {
		return "the same request, but another answer of the fake:\n" + textutil.Truncate(diff, diffShown)
	}
	return ""
}

func diffJSON(want, got []byte) string {
	return textutil.Truncate(gocmp.Diff(jsonValue(want), jsonValue(got)), diffShown)
}

func jsonValue(data []byte) any {
	if len(data) == 0 {
		return nil
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return "no JSON: " + err.Error()
	}
	return value
}
