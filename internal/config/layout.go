package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// The roles of a file.
const (
	RoleProduction = "production"
	RoleTest       = "test"
	RoleGenerated  = "generated"
	RoleOther      = "other"
)

// Layout says which module, role and language a file has. It is safe for concurrent use.
type Layout struct {
	source       kind.ModuleMap
	modules      []moduleMatcher
	roots        []rootMatcher
	exclude      []*regexp.Regexp
	generated    []*regexp.Regexp
	testPatterns []*regexp.Regexp
}

type moduleMatcher struct {
	pathPattern
	name, group string
}

type rootMatcher struct {
	below *regexp.Regexp
	role  string
}

// NewLayout compiles the patterns of a module map, from a repo file or from the note it became.
func NewLayout(m kind.ModuleMap) (*Layout, error) {
	layout := &Layout{source: m}
	for _, module := range m.Patterns {
		pattern, err := compilePath(module.Pattern)
		if err != nil {
			return nil, fmt.Errorf("modules: %w", err)
		}
		layout.modules = append(layout.modules, moduleMatcher{pattern, module.Name, module.Group})
	}
	for _, root := range m.SourceRoots {
		below, err := compileGlob(strings.TrimRight(root.Path, "/") + "/**")
		if err != nil {
			return nil, fmt.Errorf("source_roots: %w", err)
		}
		layout.roots = append(layout.roots, rootMatcher{below, root.Role})
	}
	for _, list := range []struct {
		name     string
		patterns []string
		compiled *[]*regexp.Regexp
	}{
		{"exclude", m.Exclude, &layout.exclude},
		{"generated", m.Generated, &layout.generated},
		{"test_patterns", m.TestPatterns, &layout.testPatterns},
	} {
		for _, pattern := range list.patterns {
			compiled, err := compileGlob(pattern)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", list.name, err)
			}
			*list.compiled = append(*list.compiled, compiled)
		}
	}
	return layout, nil
}

// ModuleMap returns what the layout was made from: the payload of the module map note. Everything that decides
// the module, the role and the language of a file is in it, so its hash says whether they can have changed.
func (l *Layout) ModuleMap() kind.ModuleMap {
	return l.source
}

// Module returns the module of a file and the group of that module, both empty when no pattern matches. The first
// pattern that matches wins.
func (l *Layout) Module(path string) (name, group string) {
	for _, module := range l.modules {
		match := module.expr.FindStringSubmatch(path)
		if match == nil {
			continue
		}
		name = module.name
		for i, capture := range module.captures {
			name = strings.ReplaceAll(name, "{"+capture+"}", match[i+1])
		}
		return name, module.group
	}
	return "", ""
}

// Role returns the role of a file. A source root may state a role of its own.
func (l *Layout) Role(path string) string {
	switch {
	case matchesAny(l.exclude, path):
		return RoleOther
	case matchesAny(l.generated, path):
		return RoleGenerated
	case matchesAny(l.testPatterns, path):
		return RoleTest
	}
	for _, root := range l.roots {
		if root.below.MatchString(path) {
			return root.role
		}
	}
	return RoleOther
}

// Language returns the language of a file, empty when the repository does not analyse it.
func (l *Layout) Language(path string) string {
	language := ""
	switch strings.ToLower(path[strings.LastIndexByte(path, '.')+1:]) {
	case "java":
		language = "java"
	case "ts", "tsx":
		language = "typescript"
	case "go":
		language = "go"
	case "php":
		language = "php"
	}
	if !strings.Contains(path, ".") || !slices.Contains(l.source.Languages, language) {
		return ""
	}
	return language
}

func matchesAny(patterns []*regexp.Regexp, path string) bool {
	return slices.ContainsFunc(patterns, func(p *regexp.Regexp) bool { return p.MatchString(path) })
}
