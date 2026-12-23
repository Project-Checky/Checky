package recordedtest

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// paired is for how many missing notes of a run the closest new one is looked for: each look reads all new payloads.
const paired = 50

// diffNotes compares the output of two runs. Equal ids are looked at too: the id does not cover the level, the key of a
// finding and the attachment. renamed holds the id of the recorded note by the id of the new one that is taken for it.
func diffNotes(recorded, played *Recording, before, now Run) (out []string, renamed map[string]string) {
	renamed = make(map[string]string)
	missing, extra := without(before.OutputIDs, now.OutputIDs), without(now.OutputIDs, before.OutputIDs)
	for _, id := range before.OutputIDs {
		if slices.Contains(missing, id) {
			continue
		}
		if diff := diffNote(recorded, played, recorded.Notes[id], played.Notes[id]); diff != "" && len(out) < shown {
			out = append(out, fmt.Sprintf("note %s has its id, but not its content:\n%s", id, diff))
		}
	}
	if len(missing)+len(extra) == 0 {
		return out, renamed
	}
	out = append(out, fmt.Sprintf("notes: %d of %d missing, %d new", len(missing), len(before.OutputIDs), len(extra)))
	for i, id := range missing {
		want := recorded.Notes[id]
		found := ""
		if i < paired {
			found = closest(want, played.Notes, extra)
		}
		if found != "" {
			extra, renamed[found] = without(extra, []string{found}), id
		}
		title := fmt.Sprintf("missing %s %s %q", want.Kind, id, want.Summary)
		switch {
		case i == shown:
			out = append(out, fmt.Sprintf("notes: %d more are missing", len(missing)-shown))
		case i > shown:
		case found == "":
			out = append(out, title+", and nothing like it is new")
		default:
			out = append(out, title+", the closest new one:\n"+diffNote(recorded, played, want, played.Notes[found]))
		}
	}
	for _, id := range extra[:min(shown, len(extra))] {
		out = append(out, fmt.Sprintf("new %s %s %q", played.Notes[id].Kind, id, played.Notes[id].Summary))
	}
	return out, renamed
}

func diffNote(recorded, played *Recording, want, got *note.Note) string {
	diff := cmp.Diff(fields(want), fields(got))
	if want.Attachment == got.Attachment {
		return diff
	}
	before, now := recorded.Attachments[want.Attachment], played.Attachments[got.Attachment]
	return diff + "its attachment:\n" + diffJSON(before, now)
}

// fields returns a note as a difference reads best.
func fields(n *note.Note) map[string]any {
	data, err := json.Marshal(n.Export())
	if err != nil {
		return map[string]any{"unreadable": err.Error()}
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]any{"unreadable": err.Error()}
	}
	for _, name := range []string{"id", "recorded_at", "has_attachment"} { // follow from the others, or from the clock
		delete(out, name)
	}
	return out
}

// closest returns the id of the note among ids that says most of what want says, or "".
func closest(want *note.Note, notes map[string]*note.Note, ids []string) string {
	best, points := "", 1 // the same kind alone is no likeness
	for _, id := range ids {
		if likeness := alike(want, notes[id]); likeness > points {
			best, points = id, likeness
		}
	}
	return best
}

// alike counts what two notes have in common. What a note is about says more than how it says it.
func alike(a, b *note.Note) int {
	if a.Kind != b.Kind {
		return 0
	}
	points := 0
	for _, common := range []struct {
		equal  bool
		weight int
	}{
		{a.FindingKey != "" && a.FindingKey == b.FindingKey, 16},
		{slices.Equal(a.Subjects, b.Subjects), 8},
		{a.Summary == b.Summary, 7},
		{bytes.Equal(a.Payload, b.Payload), 6},
	} {
		if common.equal {
			points += common.weight
		}
	}
	return points + commonFields(a, b) + commonWords(a.Summary, b.Summary)
}

func commonFields(a, b *note.Note) int {
	var one, other map[string]any
	if json.Unmarshal(a.Payload, &one) != nil || json.Unmarshal(b.Payload, &other) != nil || len(one) == 0 {
		return 0
	}
	equal := 0
	for name, value := range one {
		if value != nil && reflect.DeepEqual(value, other[name]) {
			equal++
		}
	}
	return 6 * equal / len(one)
}

func commonWords(a, b string) int {
	words := strings.Fields(a)
	if len(words) == 0 {
		return 0
	}
	other := strings.Fields(b)
	equal := 0
	for _, word := range words {
		if slices.Contains(other, word) {
			equal++
		}
	}
	return 6 * equal / len(words)
}

// Report joins differences to one text, no longer than a reader wants.
func Report(differences []string, limit int) string {
	text := strings.Join(differences[:min(limit, len(differences))], "\n")
	if more := len(differences) - limit; more > 0 {
		text += fmt.Sprintf("\n... and %s", textutil.CountOf(more, "more difference", "more differences"))
	}
	return text
}
