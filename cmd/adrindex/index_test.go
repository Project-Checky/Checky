package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestParse(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, file, text string
		want             record
	}{
		{
			"the usual form", "0007-a.md", "# 0007. Pure functions \n\n## Status\n\nAccepted. Refines 0003.\n\n## Date\n",
			record{7, "Pure functions", "Accepted. Refines 0003.", "0007-a.md"},
		},
		{"line ends of Windows", "0012-b.md", "# 12. Title\r\n## STATUS\r\nAccepted\r\n", record{12, "Title", "Accepted", "0012-b.md"}},
		{
			"the short form", "0345-d.md", "# 0345 A block, drawn\n\nStatus: accepted\nDate: 2026-11-29\n",
			record{345, "A block, drawn", "Accepted", "0345-d.md"},
		},
		{"no heading and no status", "0100-some-name.md", "Text\n", record{100, "0100-some-name", "unknown", "0100-some-name.md"}},
		{"a status without text", "1.md", "# 1. T\n## Status\n\n", record{1, "T", "unknown", "1.md"}},
		{"an empty file", "0002-c.md", "", record{2, "0002-c", "unknown", "0002-c.md"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, err := parse(test.file, test.text)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
	if _, err := parse("2nd-try.md", "Text"); err == nil {
		t.Error("a file without a number was accepted")
	}
}

func TestRunWritesTheRecordsByNumber(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	for name, text := range map[string]string{
		"0010-b.md": "# 0010. Later\n## Status\nAccepted\n",
		"0002-a.md": "# 0002. Earlier\n## Status\nSuperseded by 0010\n",
		"notes.md":  "# 0001. No record\n",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // the second time the index itself lies in the folder
		if err := run(folder); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(filepath.Join(folder, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	want := intro + "| 0002 | [Earlier](0002-a.md) | Superseded by 0010 |\n| 0010 | [Later](0010-b.md) | Accepted |\n"
	if diff := cmp.Diff(want, string(got)); diff != "" {
		t.Errorf("(- want, + got):\n%s", diff)
	}
	if err := run(filepath.Join(folder, "missing")); err == nil {
		t.Error("a missing folder is no error")
	}
}

func TestTheIndexInTheRepositoryIsUpToDate(t *testing.T) {
	t.Parallel()
	folder := filepath.Join("..", "..", "docs", "adr")
	records, err := readRecords(folder)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(folder, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(index(records), string(stored)); diff != "" {
		t.Errorf("run go run ./cmd/adrindex (- records, + docs/adr/README.md):\n%s", diff)
	}
}
