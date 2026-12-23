package reviews

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"

	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Entry is one line of the review log.
//
// It holds the decision as the reviewer saw it (Draft), so a confirmed decision keeps that text when a later run would
// write another one, and Refs: the pull requests, issues and commits its sources stood for.
type Entry struct {
	ADRID        string  `json:"adr_id"`
	Verdict      string  `json:"verdict"` // one of Verdicts
	Reviewer     string  `json:"reviewer"`
	At           string  `json:"at"`
	Comment      string  `json:"comment"`
	Reason       *string `json:"reason,omitzero"`       // corrected only
	Alternatives *string `json:"alternatives,omitzero"` // corrected only
	Ground       string  `json:"ground,omitzero"`       // rejected only, one of Grounds

	// Read them with kind.DecodeObject as a kind.ADRDraft and a kind.ADRRefs.
	Draft kind.Object `json:"draft,omitzero"`
	Refs  kind.Object `json:"refs,omitzero"`
}

// Logged is an entry as it stands in the log.
type Logged struct {
	Entry

	Text jsontext.Value // the line, also with the fields this version does not know
}

// Verdicts returns the verdicts a reviewer can give. A withdrawn one takes the earlier verdicts back.
func Verdicts() []string {
	return []string{kind.ReviewConfirmed, kind.ReviewCorrected, kind.ReviewRejected, kind.ReviewWithdrawn}
}

// Accepts reports whether a decision holds after the verdict: it is frozen and may stand behind a rule.
func Accepts(verdict string) bool {
	return verdict == kind.ReviewConfirmed || verdict == kind.ReviewCorrected
}

// Grounds returns why a decision can be rejected, when the reviewer says so (docs/adr/0269).
func Grounds() []string { return []string{kind.GroundNotArchitecture} }

// Read returns the entries of a review log in the order of the file, none for a missing file. A line that is no review
// is skipped.
//
// A line ends at every line boundary of Unicode, so a verdict whose comment holds a U+2028 is two broken lines and does
// not count.
func Read(path string) ([]Logged, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the review log: %w", err)
	}
	var entries []Logged
	for _, line := range textutil.Lines(string(data)) {
		entry := Logged{Text: jsontext.Value(line)}
		if err := json.Unmarshal(entry.Text, &entry.Entry); err != nil {
			continue
		}
		if entry.ADRID != "" && slices.Contains(Verdicts(), entry.Verdict) {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// Append adds an entry at the end of a review log. Lines are never changed: the file is its own history.
func Append(path string, entry Entry) error { return jsonl.Append(path, entry) }

// InForce returns, for every decision with a verdict that holds, the index of its entry: the last one about the
// decision, unless that one is withdrawn.
func InForce(entries []Logged) map[string]int {
	holds := make(map[string]int)
	for i, entry := range entries {
		if entry.Verdict == kind.ReviewWithdrawn {
			delete(holds, entry.ADRID)
		} else {
			holds[entry.ADRID] = i
		}
	}
	return holds
}
