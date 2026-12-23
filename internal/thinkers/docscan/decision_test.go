package docscan

import (
	"strings"
	"testing"
)

func parsed(t *testing.T, text, stem string) decision {
	t.Helper()
	d, err := parseDecision(text, stem)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestParseDecisionForms(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, stem, text string
		want             decision
	}{
		{
			"Nygard", "0007-use-queues",
			"# 7. Use queues\n\nDate: 2023-02-01\n\n## Status\n\nSuperseded by ADR 9\n\n## Context\n\nc\n\n" +
				"## Decision\n\nd\n\n### Detail\n\nmore\n\n## Consequences\n\nq\n",
			decision{"Use queues", "superseded", "2023-02-01", "c", "d\n\n### Detail\n\nmore", "q"},
		},
		{
			"MADR", "0003",
			"---\nstatus: proposed\ndate: 2022-05-06\n---\n# ADR-0003: Pick a database\n\n## Context and Problem Statement\n\n" +
				"Which one?\n\n## Decision Drivers\n\nspeed\n\n## Decision Outcome\n\nPostgres.\n",
			decision{"Pick a database", "proposed", "2022-05-06", "Which one?", "Postgres.", ""},
		},
		{
			"a free text", "monorepo",
			"# Why we use a monorepo\n\nStatus: accepted\n\nWe started with several repos.\n\nThen we merged them.\n\nThird paragraph.\n",
			decision{"Why we use a monorepo", "accepted", "", "We started with several repos.", "Then we merged them.", ""},
		},
		{"no heading", "some-file_name", "no heading at all", decision{"some file name", "accepted", "", "no heading at all", "", ""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := parsed(t, tt.text, tt.stem); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDatesWithATimeAreInUTC(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"---\ndate: 2026-06-28T21:21:06+02:00\n---\n":             "2026-06-28T19:21:06Z",
		"## Date\n\n**2026-06-28T19:21:06.250000Z**\n":            "2026-06-28T19:21:06.250000Z",
		"---\ndate: 2026-6-28 21:21:06 +2\n---\n":                 "2026-06-28T19:21:06Z", // only YAML knows this form
		"---\ndate: soon\n---\n# T\n\nDate: 2026-06-28T19:99:06Z": "",
	} {
		if got := parsed(t, text, "decision").date; got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// A day that does not exist in the front matter fails the file, and with it the run.
func TestAFrontMatterWithAnImpossibleDate(t *testing.T) {
	t.Parallel()
	if d, err := parseDecision("---\ndate: 2024-13-45\n---\n# T\n", "t"); err == nil {
		t.Errorf("got %+v", d)
	}
	if d := parsed(t, "---\nstatus: [unclosed\n---\n# T\n", "t"); d.title != "T" { // no YAML: it is text
		t.Errorf("got %+v", d)
	}
}

func TestNormalStatus(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Accepted": "accepted", "**Proposed**": "proposed", "Superseded by [0004]": "superseded", "Deprecated": "superseded",
		"Rejected": "rejected", "": "accepted",
		// only the leading word counts
		"Accepted. Supersedes 0001": "accepted", "Accepted. Rejected options below": "accepted",
		"Accepted. Superseded in part by 0005": "accepted", "Supersedes 0001": "accepted", "**Superseded** by 0004": "superseded",
		"<strong>Rejected</strong>": "rejected",
	} {
		if got := normalStatus(text); got != want {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}

func TestTheCheckedEntryOfAStatusListIsTheStatus(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ section, want string }{
		{"- [x] Rejected", "rejected"},
		{"* [ ] Proposed", "proposed"},
		{"- [ ] Proposed\n- [ ] Accepted\n- [x] Rejected\n- [ ] Superseded", "rejected"},
		// a checked task that is no status word does not override the status above it
		{"Rejected\n\n- [x] Review completed", "rejected"},
		{"- [x] Accepted\n- [ ] Rejected", "accepted"},
		// the checked word may stand in Markdown emphasis
		{"- [ ] Accepted\n- [x] _Rejected_", "rejected"},
		{"- [ ] Accepted\n- [x] **Rejected**", "rejected"},
		{"- [ ] Accepted\n- [x] `Rejected`", "rejected"},
		{"- [ ] Accepted\n* [X] *Rejected*", "rejected"},
		// a word that only starts like a status word is none
		{"Rejected\n\n- [x] Acceptedness reviewed", "rejected"},
	} {
		if got := parsed(t, "# Use queues\n\n## Status\n\n"+tt.section+"\n", "queues").status; got != tt.want {
			t.Errorf("%q: got %s, want %s", tt.section, got, tt.want)
		}
	}
}

func TestALongSectionIsCut(t *testing.T) {
	t.Parallel()
	d := parsed(t, "## Context\n\n"+strings.Repeat("\u00fc", 3000), "x")
	if got := len([]rune(d.context)); got != maxSection {
		t.Errorf("got %d characters", got)
	}
}
