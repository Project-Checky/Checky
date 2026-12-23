package config

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
)

type globVectors struct {
	Patterns []string    `json:"patterns"`
	Paths    []string    `json:"paths"`
	Matches  []globMatch `json:"matches"`
	Groups   []struct {
		Pattern string            `json:"pattern"`
		Path    string            `json:"path"`
		Groups  map[string]string `json:"groups"`
	} `json:"groups"`
	Roots []string `json:"roots"`
	Under []struct {
		Root string `json:"root"`
		Path string `json:"path"`
	} `json:"under"`
	Layouts []struct {
		Config string `json:"config"`
		Paths  []struct {
			Path     string `json:"path"`
			Module   string `json:"module"` // null reads as ""
			Group    string `json:"group"`
			Role     string `json:"role"`
			Language string `json:"language"`
		} `json:"paths"`
	} `json:"layouts"`
}

type globMatch struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
}

func readVectors(t *testing.T) globVectors {
	t.Helper()
	data, err := os.ReadFile("../../testdata/vectors/glob.json")
	if err != nil {
		t.Fatal(err)
	}
	var v globVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPatterns(t *testing.T) {
	v := readVectors(t)
	want := map[globMatch]bool{}
	for _, match := range v.Matches {
		want[match] = true
	}
	for _, pattern := range v.Patterns {
		compiled, err := compileGlob(pattern)
		if err != nil {
			t.Errorf("%q: %v", pattern, err)
			continue
		}
		for _, path := range v.Paths {
			if got := compiled.MatchString(path); got != want[globMatch{pattern, path}] {
				t.Errorf("%q matches %q: %v", pattern, path, got)
			}
		}
	}
}

func TestPatternCaptures(t *testing.T) {
	for _, row := range readVectors(t).Groups {
		pattern, err := compilePath(row.Pattern)
		if err != nil {
			t.Fatal(err)
		}
		match := pattern.expr.FindStringSubmatch(row.Path)
		if match == nil || len(pattern.captures) != len(row.Groups) {
			t.Errorf("%q on %q: %q", row.Pattern, row.Path, match)
			continue
		}
		for i, name := range pattern.captures {
			if match[i+1] != row.Groups[name] {
				t.Errorf("%q on %q: {%s} is %q, want %q", row.Pattern, row.Path, name, match[i+1], row.Groups[name])
			}
		}
	}
}

func TestShellPatternSets(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"[a-c].ts", "b.ts", true},
		{"[a-c].ts", "-.ts", false},
		{"[a-].ts", "-.ts", true},
		{"[--a].ts", "9.ts", true}, // a range that starts at the hyphen
		{"[c-a].ts", "b.ts", false},
		{"[!c-a].ts", "b.ts", true},
		{"[]a].ts", "].ts", true},
		{"[!]a].ts", "].ts", false},
		{"[^a].ts", "^.ts", true},
		{"[a", "[a", true},
		{`[\].ts`, `\.ts`, true},
		{"[[:a].ts", ":.ts", true},
		{"*.ts", "a\nb.ts", true},
	}
	for _, test := range tests {
		compiled, err := compileGlob(test.pattern)
		if err != nil {
			t.Errorf("%q: %v", test.pattern, err)
			continue
		}
		if got := compiled.MatchString(test.path); got != test.want {
			t.Errorf("%q matches %q: %v", test.pattern, test.path, got)
		}
	}
}

func TestSourceRoots(t *testing.T) {
	v := readVectors(t)
	type below struct{ root, path string }
	want := map[below]bool{}
	for _, row := range v.Under {
		want[below{row.Root, row.Path}] = true
	}
	for _, root := range v.Roots {
		layout, err := NewLayout(kind.ModuleMap{SourceRoots: []kind.SourceRoot{{Path: root, Role: RoleProduction}}})
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range v.Paths {
			if got := layout.Role(path) == RoleProduction; got != want[below{root, path}] {
				t.Errorf("%q is below %q: %v", path, root, got)
			}
		}
	}
}

func TestLayoutOfTheExamples(t *testing.T) {
	for _, example := range readVectors(t).Layouts {
		t.Run(filepath.Dir(example.Config), func(t *testing.T) {
			repo, err := checkoutDirs(t).Repo("../../testdata/" + example.Config)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range example.Paths {
				module, group := repo.Layout.Module(want.Path)
				got := []string{module, group, repo.Layout.Role(want.Path), repo.Layout.Language(want.Path)}
				if fmt.Sprint(got) != fmt.Sprint([]string{want.Module, want.Group, want.Role, want.Language}) {
					t.Errorf("%s: got %q, want %+v", want.Path, got, want)
				}
			}
		})
	}
}

func TestRoleOrder(t *testing.T) {
	layout, err := NewLayout(kind.ModuleMap{
		SourceRoots:  []kind.SourceRoot{{Path: "src", Role: RoleProduction}},
		Exclude:      []string{"src/x/**"},
		Generated:    []string{"src/x/**", "src/g/**"},
		TestPatterns: []string{"**/*.spec.ts"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"src/x/a.spec.ts": RoleOther, "src/g/a.spec.ts": RoleGenerated, "src/a.spec.ts": RoleTest,
		"src/a.ts": RoleProduction, "lib/a.ts": RoleOther, "src": RoleOther,
	} {
		if got := layout.Role(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

func TestLayoutRefusesAPatternWithOneNameTwice(t *testing.T) {
	if _, err := NewLayout(kind.ModuleMap{Patterns: []kind.ModulePattern{{Pattern: "{a}/{a}/**"}}}); err == nil {
		t.Error("no error")
	}
}
