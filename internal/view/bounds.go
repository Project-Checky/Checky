package view

import (
	"context"
	"fmt"
	"regexp"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
)

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(?:T\d{2}:\d{2}:\d{2}Z)?$`)

// Bind writes the scope and the cutoff of a question into every query of the spec and returns the conflicts.
//
// The scope "type:ref" becomes where.subject and asOf becomes the bound "to" (the earlier one wins when the query has
// a bound). A query that names another subject is a conflict: it is left as it is and named (docs/adr/0183). An empty
// asOf is no cutoff.
func (s Spec) Bind(limit scope.Scope, asOf string) []string {
	var conflicts []string
	_, limited := limit.Subject()
	for b := range allBlocks(s.blocks(), "blocks") {
		query, ok := b.Value("query").(*Object)
		if !ok {
			continue
		}
		if limited {
			where, ok := query.Value("where").(*Object)
			if !ok {
				where = &Object{}
			}
			if stated, found := where.Lookup("subject"); found && stated != any(limit.String()) {
				conflicts = append(conflicts, fmt.Sprintf("%s.query.where: the question is about %s, the query reads %s", b.path, limit, shown(stated)))
				continue
			}
			where.Set("subject", limit.String())
			query.Set("where", where)
		}
		if asOf != "" && !bindEnd(query, asOf) {
			conflicts = append(conflicts, b.path+".query.to: the bound and cutoff must be valid dates")
		}
	}
	return conflicts
}

// bindEnd sets the bound of a query to the cutoff unless it has an earlier one. A bound that is no date is left to
// Validate. It returns false when one of the two is a date that does not exist.
func bindEnd(query *Object, asOf string) bool {
	bound := asOf
	if stated, found := query.Lookup("to"); found {
		text, ok := stated.(string)
		if !ok {
			return true
		}
		bound = text
	}
	if !datePattern.MatchString(bound) {
		return true
	}
	end, err := isotime.ParseEnd(bound)
	if err != nil {
		return false
	}
	cutoff, err := isotime.ParseEnd(asOf)
	if err != nil {
		return false
	}
	if end.After(cutoff) {
		bound = asOf
	}
	query.Set("to", bound)
	return true
}

// OutOfBounds returns what the view shows outside the scope or after the cutoff of its question (docs/adr/0183).
//
// Every named note must be about the subject of the scope and valid at asOf. With asOf a graph component needs a
// snapshot (or pair) that ends at the cutoff or before, because its default is the latest. With a module scope
// GraphFocus shows that module, ModuleMap highlights only it, and DiffGraph, which shows every module, is refused.
func (s Spec) OutOfBounds(ctx context.Context, b Board, frames []note.Frame, limit scope.Scope, asOf string) ([]string, error) {
	named, err := b.GetMany(ctx, s.NamedNotes())
	if err != nil {
		return nil, fmt.Errorf("notes of a view: %w", err)
	}
	var problems []string
	for _, n := range named {
		if !limit.Has(n) {
			problems = append(problems, fmt.Sprintf("note %s is not about %s", n.ID, limit))
		} else if After(n.ValidFrom, asOf) {
			problems = append(problems, fmt.Sprintf("note %s is from %s, after the cutoff %s", n.ID, upTo(n.ValidFrom, "2006-01-02"), asOf))
		}
	}
	subject, limited := limit.Subject()
	for b := range allBlocks(s.blocks(), "blocks") {
		if limited || asOf != "" {
			problems = append(problems, unboundTimeline(b)...)
		}
		if asOf != "" {
			problems = append(problems, lateGraph(b, frames, asOf)...)
		}
		if limited && subject.Type == "module" {
			problems = append(problems, otherModule(b, subject.Ref)...)
		}
	}
	return problems, nil
}

// After reports whether a time lies after a cutoff. A cutoff may be a day, which includes all of it. "": no cutoff.
func After(moment, cutoff string) bool {
	return cutoff != "" && upTo(moment, cutoff) > cutoff
}

func unboundTimeline(b block) []string {
	notes, _ := b.Value("notes").([]any)
	if b.Value("component") != any("AdrTimeline") || len(notes) > 0 {
		return nil
	}
	return []string{b.path + ": AdrTimeline needs decision note ids for a scope or cutoff"}
}

func lateGraph(b block, frames []note.Frame, asOf string) []string {
	prop, typ, ok := graphProp(b)
	if !ok {
		return nil
	}
	label, named := b.Value(prop).(string)
	date := ""
	for _, f := range frames {
		if named && !f.Light && f.Type == typ && f.Label == label {
			date = f.Date
		}
	}
	switch {
	case date == "":
		return []string{fmt.Sprintf("%s: %s needs a %s that ends at the cutoff %s or before, its default is the latest",
			b.path, b.Value("component"), typ, asOf)}
	case After(date, asOf):
		return []string{fmt.Sprintf("%s: %s is from %s, after the cutoff %s", b.path, label, upTo(date, "2006-01-02"), asOf)}
	}
	return nil
}

func otherModule(b block, module string) []string {
	switch b.Value("component") {
	case "GraphFocus":
		if b.Value("module") != any(module) {
			return []string{fmt.Sprintf("%s: the question is about the module %s, not %s", b.path, module, shown(b.Value("module")))}
		}
	case "ModuleMap":
		highlight, _ := b.Value("highlight").([]any)
		if len(highlight) != 1 || highlight[0] != any(module) {
			return []string{fmt.Sprintf("%s: ModuleMap must highlight only the module %s of the question", b.path, module)}
		}
	case "DiffGraph":
		return []string{fmt.Sprintf("%s: DiffGraph shows every module, the question is about %s only", b.path, module)}
	}
	return nil
}
