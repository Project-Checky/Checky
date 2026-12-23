package quicktext

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	topFindings       = 5
	modulesPerFinding = 3
	defaultRole       = "cto"
)

// folderName is the name of a repository, never a path.
var folderName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

// exportFacts returns a few lines the dashboard shows anyway: the commit, the headline of the briefing and the top
// findings. They come from the export, never from the board. Anything missing or broken, such as an export that is
// being swapped or a repository without one, gives fewer lines.
func exportFacts(results, repo, role string) []string {
	if !folderName.MatchString(repo) || strings.Contains(repo, "..") {
		return nil
	}
	export := exportFolder(filepath.Join(results, repo))
	var manifest struct {
		Snapshots []snapshot `json:"snapshots"`
	}
	if !export.read("manifest.json", &manifest) {
		return nil
	}
	var facts []string
	head := snapshot{}
	if at := slices.IndexFunc(manifest.Snapshots, func(s snapshot) bool { return s.Label == "head" }); at >= 0 {
		head = manifest.Snapshots[at]
		facts = append(facts, fmt.Sprintf("Last analysed commit: %s of %s", textutil.Truncate(head.Commit, 12), textutil.Truncate(head.Date, 10)))
	}
	if headline := export.headline(cmp.Or(role, defaultRole)); headline != "" {
		facts = append(facts, "Briefing of the day, against the day before: "+headline)
	}
	if lines := export.findings(head.Frame); len(lines) > 0 {
		facts = append(facts, "Top findings, the first ones to fix:\n"+strings.Join(lines, "\n"))
	}
	return facts
}

type snapshot struct {
	Label  string `json:"label"`
	Frame  string `json:"frame"`
	Commit string `json:"commit"`
	Date   string `json:"date"`
}

// exportFolder is the export of one repository.
type exportFolder string

func (f exportFolder) read(name string, into any) bool {
	data, err := os.ReadFile(filepath.Join(string(f), name))
	return err == nil && json.Unmarshal(data, into) == nil
}

// notes are the notes of a kind that have a payload.
func notesOf[T any](f exportFolder, kind string) []T {
	var file struct {
		Notes []jsontext.Value `json:"notes"`
	}
	if !f.read(filepath.Join("notes", kind+".json"), &file) {
		return nil
	}
	var out []T
	for _, raw := range file.Notes {
		var payload struct {
			Payload jsontext.Value `json:"payload"`
		}
		var n T
		if json.Unmarshal(raw, &payload) == nil && payload.Payload.Kind() == jsontext.KindBeginObject && json.Unmarshal(raw, &n) == nil {
			out = append(out, n)
		}
	}
	return out
}

func (f exportFolder) headline(role string) string {
	type briefing struct {
		Payload struct {
			Role     string `json:"role"`
			Compare  string `json:"compare"`
			Headline string `json:"headline"`
		} `json:"payload"`
	}
	for _, b := range notesOf[briefing](f, "briefing.today") {
		if b.Payload.Role == role && b.Payload.Compare == "prev" {
			return b.Payload.Headline
		}
	}
	return ""
}

type rankedFinding struct {
	Frame   string `json:"frame"`
	Subject []struct {
		Type string `json:"type"`
		Ref  string `json:"ref"`
	} `json:"subject"`
	Payload struct {
		Rank  int     `json:"rank"`
		Title string  `json:"title"`
		Score float64 `json:"score"`
	} `json:"payload"`
}

func (f exportFolder) findings(frame string) []string {
	ranked := slices.DeleteFunc(notesOf[rankedFinding](f, "finding.ranked"), func(n rankedFinding) bool { return n.Frame != frame })
	place := func(n rankedFinding) int { return cmp.Or(n.Payload.Rank, math.MaxInt) } // one without a rank comes last
	slices.SortStableFunc(ranked, func(a, b rankedFinding) int { return cmp.Compare(place(a), place(b)) })
	var lines []string
	for _, n := range ranked[:min(topFindings, len(ranked))] {
		lines = append(lines, n.line())
	}
	return lines
}

func (n rankedFinding) line() string {
	var modules []string
	for _, subject := range n.Subject {
		if subject.Type == "module" {
			modules = append(modules, subject.Ref)
		}
	}
	line := fmt.Sprintf("%d. %s (score %s", n.Payload.Rank, n.Payload.Title, textutil.Fixed(n.Payload.Score, 2))
	if len(modules) == 0 {
		return line + ")"
	}
	line += "; modules " + strings.Join(modules[:min(modulesPerFinding, len(modules))], ", ")
	if more := len(modules) - modulesPerFinding; more > 0 {
		line += fmt.Sprintf(" and %d more", more)
	}
	return line + ")"
}
